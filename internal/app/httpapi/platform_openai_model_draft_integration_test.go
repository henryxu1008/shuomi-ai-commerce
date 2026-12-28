//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type failPlatformModelDraftReader struct {
	d.CurrentReader
	scope  d.Scope
	damage bool
}

func (f failPlatformModelDraftReader) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if scope != f.scope {
		return f.CurrentReader.Current(ctx, scope)
	}
	if f.damage {
		return d.Revision{Scope: scope, SchemaVersion: 1}, nil
	}
	return d.Revision{}, d.ErrUnavailable
}

func TestPlatformOfficialModelDraftKeepsExistingUsageAndAuthorization(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	// Match the legacy native Mini cost bounds and evidence instead of the
	// Responses fixture's cheap, unverified seed. No supplier is contacted.
	anchor := &governed.RoutePolicy{Profile: aicapability.ModelProfile{
		ClientName: "fixture-mini", ProviderID: "openai", ModelID: qualified.OpenAIQueryModel,
		AdapterKind: string(governed.AdapterOpenAICompatible), AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy,
		PromptVersion: "fixture-prompt", OutputSchemaVersion: "fixture-output", RoutingPolicyVersion: "fixture-route",
		UsageMappingVersion: "openai-text-v1", Currency: "CNY", CostPricingVersion: "fixture-cost",
		InputMicrosPerMillion: 6_000_000, OutputMicrosPerMillion: 32_000_000,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 1024, MaximumInputBytes: 16 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second,
	}, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL), AdmittedCredentialVersion: "fixture-reference"}
	catalog, err := qualified.NewCatalog([]qualified.Definition{{
		Scope: d.Scope{OrganizationID: "org-a", Capability: string(aicapability.OperationAIWorkbenchChatPlan)}, Text: anchor,
		BoundEvidenceVersion: "fixture-existing-mini-bound", MaximumCostMicros: 200_000, MaximumMicropoints: 30_000_000,
	}})
	require.NoError(t, err)
	f.platform.Catalog.Catalog, f.platform.Catalog.Managed.Catalog = catalog, catalog
	create := func(owner, name, template string) credential.ManagedConnection {
		t.Helper()
		out, err := f.management.CreateRegistration(ctx, owner, "fixture-operator", uuid.NewString(),
			credential.RegistrationInput{Template: template, Name: name, APIKey: "synthetic-no-outbound"})
		require.NoError(t, err)
		return out.Connection
	}
	platform := create(credential.PlatformOwner, "Same OpenAI account", credential.OfficialMiniTemplate)
	second := create(credential.PlatformOwner, "Another official account", credential.OfficialMiniTemplate)
	enterprise := create("org-a", "Enterprise's own account", credential.OfficialMiniTemplate)
	incompatible := create(credential.PlatformOwner, "Existing Responses account", credential.OpenAIResponsesTemplate)
	connection := platform.ConnectionID
	now := time.Now().UTC().Truncate(time.Second)
	price := d.PublishedModelPrice{ID: "fixture-mini-price", PlatformConnectionID: connection, Provider: "openai",
		Model: qualified.OpenAIQueryModel, Channel: credential.OfficialOpenAIChannel, Region: "global", ServiceType: "standard-sync",
		Currency: "USD", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 750_000, CachedInputText: 75_000, OutputText: 4_500_000},
		SourceURL: "https://developers.openai.com/api/docs/models/gpt-5.4-mini", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	fx := d.PublishedFXRate{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_001, SourceURL: "https://www.chinamoney.com.cn/",
		RateDate: now.Format(time.DateOnly), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	priceRev, err := f.prices.Publish(ctx, "fixture-operator", uuid.NewString(),
		d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{price}, FX: []d.PublishedFXRate{fx}})
	require.NoError(t, err)
	legacy := d.PlatformChannel{ConnectionID: connection, PriceID: price.ID, Organizations: []string{"org-a"}}
	legacyKey := uuid.NewString()
	old, err := f.platform.Publish(ctx, "actor", legacyKey, qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: legacy})
	require.NoError(t, err)
	choices, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, choices.Options, 1)
	require.True(t, choices.Options[0].Ready)
	require.Equal(t, legacy.Reference(), choices.Options[0].Reference)
	require.NotEmpty(t, choices.Options[0].Quote)
	_, err = f.service.ChooseText(ctx, "org-a", "fixture-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: choices.Revision, Reference: choices.Options[0].Reference, Quote: choices.Options[0].Quote})
	require.NoError(t, err)
	choices, err = f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.NotNil(t, choices.Current)
	otherChoices, err := f.service.TextChoices(ctx, "org-b")
	require.NoError(t, err)
	require.Empty(t, otherChoices.Options)
	initialCredential, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)

	const maintainer, project, member = "fixture-maintainer", "fixture-project", "fixture-member"
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: maintainer, ProjectID: project, Roles: []string{"platform_admin"}}
	loader := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	module := modelRoutePricingModule{authorizer: a, choices: newDirectoryChoices(),
		organizationResolver: workbenchcontext.NewResolver(loader, project, "v1", nil),
		services:             ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: maintainer, ProjectID: project}},
	}
	router := gin.New()
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	identity := authidentity.AuthenticatedIdentity{
		UserID: "actor", HomeOrganizationID: maintainer, EffectiveOrganizationID: maintainer, TenantID: maintainer,
		EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: time.Now().Add(time.Hour),
	}
	signed := func(id authidentity.AuthenticatedIdentity, method, path, key string, payload any) *httptest.ResponseRecorder {
		t.Helper()
		var body []byte
		if payload != nil {
			var err error
			body, err = json.Marshal(payload)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, modelRouteBase+path, bytes.NewReader(body))
		req = req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), id))
		req.Header.Set("Authorization", "Bearer fixture-maintainer-token")
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	type registerInput struct {
		qualified.PlatformPublishInput
		ExpectedMemberID string `json:"expectedMemberId"`
	}
	registration := func(id, model string, version int64) registerInput {
		return registerInput{ExpectedMemberID: member, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: version,
			Channel: d.PlatformChannel{ConnectionID: id, Organizations: []string{}}, ModelAction: "register", CapabilityProfile: qualified.OfficialOpenAIModelDraftProfile,
			TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}},
		}}
	}
	request := func(id, key string, input registerInput) *httptest.ResponseRecorder {
		t.Helper()
		return signed(identity, http.MethodPost, "/platform-channels/"+id+"/publish", key, input)
	}
	status := func(expected int, w *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, expected, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "synthetic-no-outbound")
	}
	exact := registration(connection, credential.OpenAIResponsesModel, platform.Revision)
	root := "/platform-channels/" + connection
	key := uuid.NewString()
	status(409, request(connection, key, exact))
	f.platform.OfficialOpenAIModelDraftConnection = connection
	head := signed(identity, http.MethodGet, "/platform-channels", "", nil)
	status(200, head)
	require.Contains(t, head.Body.String(), `"availableModel":"gpt-6.2-sol"`)
	require.Contains(t, head.Body.String(), old.ID)
	reader := f.platform.Reader
	for _, damage := range []bool{false, true} {
		f.platform.Reader = failPlatformModelDraftReader{CurrentReader: reader, scope: d.PlatformModelDraftScope(connection), damage: damage}
		partial := signed(identity, http.MethodGet, "/platform-channels", "", nil)
		status(200, partial)
		require.Contains(t, partial.Body.String(), old.ID)
		require.Contains(t, partial.Body.String(), second.ConnectionID)
		require.Contains(t, partial.Body.String(), `"modelDraft":{"unavailable":true}`)
		require.NotContains(t, partial.Body.String(), `"availableModel"`)
		original, err := f.service.TextChoices(ctx, "org-a")
		require.NoError(t, err)
		require.Equal(t, choices, original)
		status(503, request(connection, key, exact))
	}
	f.platform.Reader = reader
	status(409, request(second.ConnectionID, uuid.NewString(), registration(second.ConnectionID, credential.OpenAIResponsesModel, second.Revision)))
	status(409, request(enterprise.ConnectionID, uuid.NewString(), registration(enterprise.ConnectionID, credential.OpenAIResponsesModel, enterprise.Revision)))
	f.platform.OfficialOpenAIModelDraftConnection = incompatible.ConnectionID
	status(409, request(incompatible.ConnectionID, uuid.NewString(), registration(incompatible.ConnectionID, credential.OpenAIResponsesModel, incompatible.Revision)))
	f.platform.OfficialOpenAIModelDraftConnection = connection
	status(400, request(connection, uuid.NewString(), registration(connection, "arbitrary-new-model", platform.Revision)))
	status(409, request(connection, uuid.NewString(), registration(connection, credential.OpenAIResponsesModel, platform.Revision+1)))
	changed := exact
	changed.ExpectedMemberID = "forged-member"
	status(409, request(connection, uuid.NewString(), changed))
	changed = registration(connection, credential.OpenAIResponsesModel, platform.Revision)
	changed.TextModel.Organizations = []string{"org-b"}
	status(400, request(connection, uuid.NewString(), changed))
	changed.TextModel.Organizations = nil
	changed.TextModel.PriceID = "injected-price"
	status(400, request(connection, uuid.NewString(), changed))
	changed = exact
	changed.ModelAction = "configure"
	status(400, request(connection, uuid.NewString(), changed))
	foreign := identity
	foreign.HomeOrganizationID = "delegated-other-org"
	status(403, signed(foreign, http.MethodPost, root+"/publish", uuid.NewString(), exact))
	loader.grants = nil
	status(403, request(connection, uuid.NewString(), exact))
	loader.grants = []authidentity.OrganizationGrant{grant}

	var receipt struct {
		Revision string
		Result   d.PlatformModelDraft
	}
	start := make(chan struct{})
	concurrent := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { <-start; concurrent <- request(connection, key, exact) }()
	}
	close(start)
	result, retry := <-concurrent, <-concurrent
	status(200, result)
	status(200, retry)
	require.JSONEq(t, result.Body.String(), retry.Body.String())
	require.NoError(t, json.Unmarshal(result.Body.Bytes(), &receipt))
	require.True(t, receipt.Result.Valid(connection, receipt.Revision))
	require.NotContains(t, result.Body.String(), `"priceId"`)
	require.NotContains(t, result.Body.String(), `"organizations"`)
	changed = exact
	changed.ExpectedRevision = "another-revision"
	status(409, request(connection, key, changed))
	status(409, request(connection, uuid.NewString(), exact))
	recovered := signed(identity, http.MethodGet, root+"/model-draft-receipts/"+key, "", nil)
	status(200, recovered)
	require.JSONEq(t, result.Body.String(), recovered.Body.String())
	status(404, signed(identity, http.MethodGet, root+"/receipts/"+key, "", nil))
	status(404, signed(identity, http.MethodGet, root+"/model-draft-receipts/"+legacyKey, "", nil))
	forbidden := identity
	forbidden.UserID = "someone-else"
	status(404, signed(forbidden, http.MethodGet, root+"/model-draft-receipts/"+key, "", nil))

	freshList := signed(identity, http.MethodGet, "/platform-channels", "", nil)
	status(200, freshList)
	require.Contains(t, freshList.Body.String(), receipt.Revision)
	require.Contains(t, freshList.Body.String(), old.ID)
	require.NotContains(t, freshList.Body.String(), `"availableModel"`)
	unchanged, err := f.platform.Reader.Current(ctx, d.PlatformChannelScope(connection))
	require.NoError(t, err)
	require.Equal(t, old, unchanged)
	currentPrice, err := f.platform.Reader.Current(ctx, priceRev.Scope)
	require.NoError(t, err)
	require.Equal(t, priceRev.ID, currentPrice.ID)
	unchangedCredential, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	require.Equal(t, initialCredential, unchangedCredential)
	after, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Equal(t, choices, after)
	otherAfter, err := f.service.TextChoices(ctx, "org-b")
	require.NoError(t, err)
	require.Equal(t, otherChoices, otherAfter)
	forged := d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: receipt.Result.Model}, Version: receipt.Revision}
	qualification, err := f.platform.Catalog.QualifyModel(context.Background(), "org-a", d.ModelCategoryText, forged.Reference(connection))
	require.NoError(t, err)
	require.False(t, qualification.Ready)
	blockedPublish := qualified.PlatformPublishInput{ExpectedRevision: old.ID, Channel: d.PlatformChannel{ConnectionID: connection}, TextModel: &d.PlatformTextModelInput{Model: credential.OpenAIResponsesModel, PriceID: price.ID, Organizations: []string{"org-a"}}}
	_, err = f.platform.Publish(ctx, "actor", uuid.NewString(), blockedPublish)
	require.ErrorIs(t, err, d.ErrInvalid)

	f.exerciseAdditionalOfficialModels(t, ctx, module.choices.begin(identity, platformOpenAI, connection, initialCredential.Revision, 1), root, connection, member, initialCredential, old, priceRev, price, fx, choices, func(method, path, key string, input any) *httptest.ResponseRecorder {
		return signed(identity, method, path, key, input)
	})
	if os.Getenv("RUN_PLATFORM_REGISTERED_MODEL_BROWSER") == "1" {
		f.exerciseOfficialPlatformBrowser(t, module, identity, initialCredential, old, receipt.Revision)
	} else {
		current, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(connection))
		require.NoError(t, err)
		complete := exact
		complete.CapabilityProfile = credential.OpenAIResponsesTemplate
		complete.RegisteredText = true
		complete.ExpectedRevision = current.ID
		f.platform.OfficialOpenAIModelDraftConnection = second.ConnectionID
		status(409, request(connection, uuid.NewString(), complete))
		f.platform.OfficialOpenAIModelDraftConnection = connection
		completeKey := uuid.NewString()
		saved := request(connection, completeKey, complete)
		status(200, saved)
		require.JSONEq(t, saved.Body.String(), request(connection, completeKey, complete).Body.String())
		require.JSONEq(t, saved.Body.String(), signed(identity, http.MethodGet, root+"/registered-text-receipts/"+completeKey, "", nil).Body.String())
	}
	changedCredential, err := f.management.Publish(ctx, credential.PlatformOwner, "actor", connection, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: platform.Revision, APIKey: "synthetic-rotated-key"})
	require.NoError(t, err)
	require.Equal(t, platform.Revision+1, changedCredential.Connection.Revision)
	// Even when a newer credential has its own evidence, an earlier price/open
	// form must not silently apply to the replacement key.
	newMeta, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	stored, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(connection))
	require.NoError(t, err)
	for i := range f.platform.OpenAITextEvidence {
		f.platform.OpenAITextEvidence[i].CredentialReference = newMeta.Reference
	}
	priceAndAccess := registerInput{ExpectedMemberID: member, PlatformPublishInput: qualified.PlatformPublishInput{
		ExpectedRevision: stored.ID, ExpectedConnectionRevision: platform.Revision, RegisteredText: true, Channel: d.PlatformChannel{ConnectionID: connection},
		TextModel: &stored.Payload.PlatformChannel.TextModels[0].PlatformTextModelInput,
	}}
	status(409, request(connection, uuid.NewString(), priceAndAccess))
	priceAndAccess.ExpectedConnectionRevision = newMeta.Revision
	status(200, request(connection, uuid.NewString(), priceAndAccess))
	// The original key's receipt is still recoverable; stale new commands
	// cannot operate on the replacement credential version.
	status(409, request(connection, uuid.NewString(), exact))
	afterRotation := signed(identity, http.MethodGet, root+"/model-draft-receipts/"+key, "", nil)
	status(200, afterRotation)
	require.JSONEq(t, result.Body.String(), afterRotation.Body.String())
}

// This fixture replaces only directory facts; normal Gin still checks scope,
// the exact row/version, and permissions, and the same real persistence owner
// performs all registrations. The directory has no network access.
type platformBrowserDirectory struct {
	channelModelQuery
	owner, connection, name string
	revision                int64
	calls                   atomic.Int32
}

func (f *platformBrowserDirectory) DirectoryTarget(viewer, owner string, row credential.ManagedConnection) bool {
	return viewer == f.owner && owner == credential.PlatformOwner && row.ConnectionID == f.connection && row.Revision == f.revision
}
func (f *platformBrowserDirectory) InspectProvider(ctx context.Context, viewer, owner, connection string, revision int64, list bool, authorize func(context.Context) bool) (qualified.ProviderResult, error) {
	if !list || viewer != f.owner || owner != credential.PlatformOwner || connection != f.connection || revision != f.revision || !authorize(ctx) {
		return qualified.ProviderResult{}, qualified.ErrModelQueryForbidden
	}
	f.calls.Add(1)
	return qualified.ProviderResult{Status: "listed", CheckedAt: time.Now().UTC(), Models: []string{f.name, "gpt-5.4-nano-2026-03-17", qualified.OpenAIQueryModel, "gpt-image-2.6-flare"}}, nil
}

func (f responsesFixture) exerciseOfficialPlatformBrowser(t *testing.T, module modelRoutePricingModule, id authidentity.AuthenticatedIdentity, meta credential.Metadata, legacy d.Revision, oldDraftRevision string) {
	t.Helper()
	// The existing directory projects only recognized public model IDs.
	directory, manual := "gpt-4.1-2025-04-14", "gpt-5.4-nano-2026-03-17"
	stub := &platformBrowserDirectory{owner: id.EffectiveOrganizationID, connection: meta.ConnectionID, name: directory, revision: meta.Revision}
	module.services.ModelQuery = stub
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer actor" {
			c.AbortWithStatus(401)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	backend := httptest.NewServer(router)
	defer backend.Close()
	runModelSettingsBrowserFixture(t, backend.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
		"PLATFORM_MODELS_FIXTURE_CONNECTION="+meta.ConnectionID, "PLATFORM_MODELS_FIXTURE_MANUAL="+manual,
		"PLATFORM_MODELS_FIXTURE_DIRECTORY="+directory, "PLATFORM_MODELS_FIXTURE_REVISION="+strconv.FormatInt(meta.Revision, 10))
	require.EqualValues(t, 2, stub.calls.Load(), "one explicit directory load per viewport, no background fetch")
	ctx := t.Context()
	added, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(meta.ConnectionID))
	require.NoError(t, err)
	require.Len(t, added.Payload.PlatformChannel.TextModels, 5)
	for index, expected := range []string{credential.OpenAIResponsesModel, manual, directory} {
		row := added.Payload.PlatformChannel.TextModels[index+2]
		require.Equal(t, expected, row.Model)
		require.Empty(t, row.PriceID)
		require.Empty(t, row.Organizations)
	}
	current, err := f.platform.Reader.Current(ctx, legacy.Scope)
	require.NoError(t, err)
	require.Equal(t, legacy, current)
	draft, err := f.platform.Reader.Current(ctx, d.PlatformModelDraftScope(meta.ConnectionID))
	require.NoError(t, err)
	require.Equal(t, oldDraftRevision, draft.ID)
}

type platformRegisteredPointAuthorizer struct{}

func (platformRegisteredPointAuthorizer) AuthorizeModelInvocation(_ context.Context, fact aicapability.InvocationRecord) error {
	if fact.TenantID != "org-a" || fact.UserID != "fixture-user" || fact.MemberID != "fixture-enterprise-member" ||
		fact.BillingMode != aicapability.ModelPlatformPoints {
		return d.ErrConflict
	}
	return nil
}

func (f responsesFixture) exerciseAdditionalOfficialModels(t *testing.T, ctx context.Context, listed func(string, []string), root, connection, member string,
	meta credential.Metadata, legacy, oldPrices d.Revision, mini d.PublishedModelPrice, fx d.PublishedFXRate, before d.TextChoiceView,
	request func(method, path, key string, input any) *httptest.ResponseRecorder) {
	t.Helper()
	models := []string{"fixture/opaque-" + uuid.NewString(), "another-response." + uuid.NewString()}
	op := aicapability.OperationAIWorkbenchChatPlan
	read := func(path string) *httptest.ResponseRecorder { return request(http.MethodGet, path, "", nil) }
	check := func(code int, w *httptest.ResponseRecorder) {
		t.Helper()
		require.Equal(t, code, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), "synthetic-no-outbound")
	}
	type submission struct {
		qualified.PlatformPublishInput
		ExpectedMemberID string `json:"expectedMemberId"`
	}
	var receipt struct {
		Revision       string
		Result         d.PlatformChannel
		RegisteredText bool
	}
	revision := d.NoRevision
	post := func(key string, input submission) *httptest.ResponseRecorder {
		return request(http.MethodPost, root+"/publish", key, input)
	}
	input := func(model string) submission {
		return submission{ExpectedMemberID: member, PlatformPublishInput: qualified.PlatformPublishInput{
			RegisteredText: true, ExpectedRevision: revision, ExpectedConnectionRevision: meta.Revision,
			Channel: d.PlatformChannel{ConnectionID: connection}, ModelAction: "register", CapabilityProfile: credential.OpenAIResponsesTemplate,
			TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}},
		}}
	}
	oldDraft, err := f.platform.Reader.Current(ctx, d.PlatformModelDraftScope(connection))
	require.NoError(t, err)
	invalid := input(mini.Model)
	check(400, post(uuid.NewString(), invalid))
	invalid = input(models[0])
	invalid.ExpectedConnectionRevision++
	check(409, post(uuid.NewString(), invalid))
	invalid = input(models[0])
	invalid.TextModel.Organizations = []string{"org-a"}
	check(400, post(uuid.NewString(), invalid))
	check(409, post(uuid.NewString(), input(models[0])))
	listed("listed", models)
	check(409, post(uuid.NewString(), input("not-listed")))
	firstKey := ""
	for i, model := range models {
		wanted, key := input(model), uuid.NewString()
		w := post(key, wanted)
		check(200, w)
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &receipt))
		require.True(t, receipt.RegisteredText)
		require.Len(t, receipt.Result.TextModels, i+1)
		require.Equal(t, model, receipt.Result.TextModels[i].Model)
		require.Empty(t, receipt.Result.TextModels[i].PriceID)
		require.Empty(t, receipt.Result.TextModels[i].Organizations)
		require.JSONEq(t, w.Body.String(), post(key, wanted).Body.String())
		require.JSONEq(t, w.Body.String(), read(root+"/registered-text-receipts/"+key).Body.String())
		check(404, read(root+"/receipts/"+key))
		check(404, read(root+"/model-draft-receipts/"+key))
		if i == 0 {
			firstKey = key
		}
		revision = receipt.Revision
		check(409, post(uuid.NewString(), input(model)))
	}
	list := read("/platform-channels")
	check(200, list)
	require.Contains(t, list.Body.String(), legacy.ID)
	require.Contains(t, list.Body.String(), oldDraft.ID)
	for _, model := range models {
		require.Contains(t, list.Body.String(), model)
	}
	noQualification, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Equal(t, before, noQualification, "registering an ID adds no business eligibility and never changes Mini")
	oldReader := f.platform.Reader
	for _, damage := range []bool{false, true} {
		f.platform.Reader = failPlatformModelDraftReader{CurrentReader: oldReader, scope: d.PlatformRegisteredTextScope(connection), damage: damage}
		repairedView := read("/platform-channels")
		check(200, repairedView)
		require.Contains(t, repairedView.Body.String(), `"unavailable":true`)
		require.Contains(t, repairedView.Body.String(), legacy.ID)
		preserved, e := f.service.TextChoices(ctx, "org-a")
		require.NoError(t, e)
		require.Equal(t, before, preserved)
		check(200, read(root+"/registered-text-receipts/"+firstKey))
	}
	f.platform.Reader = oldReader
	open := func(model, price string, orgs []string) *httptest.ResponseRecorder {
		return post(uuid.NewString(), submission{ExpectedMemberID: member, PlatformPublishInput: qualified.PlatformPublishInput{
			RegisteredText: true, ExpectedRevision: revision, ExpectedConnectionRevision: meta.Revision, Channel: d.PlatformChannel{ConnectionID: connection},
			TextModel: &d.PlatformTextModelInput{Model: model, PriceID: price, Organizations: orgs},
		}})
	}
	check(409, open(models[0], "new-fixture-price-0", []string{"org-a"}))
	prices := []d.PublishedModelPrice{mini}
	for i, model := range models {
		p := mini
		p.ID, p.Model = "new-fixture-price-"+string(rune('0'+i)), model
		p.UsageVersion = aicapability.ReferenceTextTotalsV1
		p.Rates = aicapability.OfficialModelRates{InputText: 2_000_000 + int64(i)*1_000_000, OutputText: 10_000_000}
		prices = append(prices, p)
		f.platform.OpenAITextEvidence = append(f.platform.OpenAITextEvidence, qualified.OpenAITextEvidence{
			ConnectionID: connection, CredentialReference: meta.Reference, Model: model, ServiceTier: "default",
			OpenAIWirePolicy: governed.OpenAIRegisteredResponsesPolicy, Version: "external-fixture-proof",
			Purposes: []aicapability.Operation{op}, MaximumPromptTokens: 2048, MaximumCompletionTokens: 256,
		})
	}
	require.NoError(t, qualified.ValidateOpenAITextEvidence(f.platform.OpenAITextEvidence))
	_, err = f.prices.Publish(ctx, "fixture-operator", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: oldPrices.ID, Prices: prices, FX: []d.PublishedFXRate{fx}})
	require.NoError(t, err)
	check(409, open(models[0], prices[2].ID, nil))
	check(409, open(models[0], "nonexistent-price", nil))
	check(409, open(models[0], prices[2].ID, []string{"org-a"}))
	for i, model := range models {
		w := open(model, prices[i+1].ID, []string{"org-a"})
		check(200, w)
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &receipt))
		revision = receipt.Revision
	}
	currentLegacy, err := f.platform.Reader.Current(ctx, legacy.Scope)
	require.NoError(t, err)
	require.Equal(t, legacy, currentLegacy)
	stillDraft, err := f.platform.Reader.Current(ctx, oldDraft.Scope)
	require.NoError(t, err)
	require.Equal(t, oldDraft, stillDraft)
	other, err := f.service.TextChoices(ctx, "org-b")
	require.NoError(t, err)
	require.Empty(t, other.Options)
	resolver, err := governed.NewManagedOrganizationRouteResolver(f.channels, qualified.SharedTextReader{Service: f.service})
	require.NoError(t, err)
	routeMini, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op})
	require.NoError(t, err)
	require.Equal(t, mini.Model, routeMini.Profile.ModelID)

	// Exercise the original real invocation and point owners, with no externally addressed requests.
	require.NoError(t, aistore.AutoMigrateInvocationLedger(f.db))
	require.NoError(t, points.AutoMigrate(f.db))
	ledger := aistore.NewGormInvocationRecorder(f.db)
	auth := platformRegisteredPointAuthorizer{}
	pointRepo, err := points.NewGormModelInvocationRepository(f.db, points.TransactionConfig{}, ledger, auth)
	require.NoError(t, err)
	ledger.SetUsageSettler(pointRepo)
	memberLedger, err := points.NewGormMemberLimitRepository(f.db, points.TransactionConfig{})
	require.NoError(t, err)
	const useMember = "fixture-enterprise-member"
	_, err = memberLedger.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: "org-a", MemberID: useMember, ActorID: "fixture-operator", OperationID: "fixture-credit-limit", Target: 50_000_000})
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, f.db.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1','org-a','ai_point',50000000,0,0,0,?,?)", now, now).Error)
	var networkCalls atomic.Int32
	var selected atomic.Value
	stub := httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "api.openai.com", r.Host)
		require.Equal(t, "/v1/responses", r.URL.Path)
		require.Equal(t, "Bearer synthetic-no-outbound", r.Header.Get("Authorization"))
		var wire map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		model := selected.Load().(string)
		require.Equal(t, model, wire["model"])
		require.NotContains(t, wire, "reasoning")
		require.NotContains(t, wire, "tools")
		require.Equal(t, false, wire["store"])
		require.Equal(t, "default", wire["service_tier"])
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"id":"synthetic-receipt","model":"` + model + `","status":"completed","service_tier":"default","output":[{"id":"fixture","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"synthetic result","annotations":[]}]}],"usage":{"input_tokens":32,"output_tokens":64,"total_tokens":96}}`))
		require.NoError(t, err)
	}))
	defer stub.Close()
	endpoint, err := url.Parse(stub.URL)
	require.NoError(t, err)
	ex := governed.Executor{Ledger: ledger, Admission: governed.NewBoundedAdmission(), Resolve: resolver.Resolve,
		Authorize: func(_ context.Context, in aicapability.TextInputIdentity) error {
			if in.OrganizationID != "org-a" || in.ActorID != "fixture-user" || in.MemberID != useMember || in.Operation != op {
				return d.ErrConflict
			}
			return nil
		}, BaseTransport: acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, "https://api.openai.com/v1/responses", r.URL.String())
			networkCalls.Add(1)
			out := r.Clone(r.Context())
			out.Host, out.URL.Host = "api.openai.com", endpoint.Host
			return stub.Client().Transport.RoundTrip(out)
		})}
	for i, model := range models {
		options, err := f.service.TextChoices(ctx, "org-a")
		require.NoError(t, err)
		require.Len(t, options.Options, 3)
		var found d.ModelOption
		for _, option := range options.Options {
			if option.Model == model {
				found = option
			}
		}
		require.True(t, found.Ready)
		require.NotEmpty(t, found.Quote)
		_, err = f.service.ChooseText(ctx, "org-a", "fixture-user", uuid.NewString(), d.TextChoiceInput{ExpectedRevision: options.Revision, Reference: found.Reference, Quote: found.Quote})
		require.NoError(t, err)
		run := aicapability.TextInputIdentity{OrganizationID: "org-a", ActorID: "fixture-user", MemberID: useMember, Operation: op,
			InvocationID: uuid.NewString(), System: "fixture system", Prompt: "Separate synthetic invocation"}
		route, err := resolver.Resolve(ctx, run)
		require.NoError(t, err)
		require.Equal(t, model, route.Profile.ModelID)
		require.Equal(t, governed.OpenAIRegisteredResponsesPolicy, route.Profile.AdapterPolicyVersion)
		require.Equal(t, credential.PlatformOwner, route.CredentialOwner)
		require.Equal(t, found.Price.PriceVersion, route.Profile.OfficialTariff.PriceVersion)
		run.Profile = route.Profile
		quote, err := aicapability.QuoteText(run)
		require.NoError(t, err)
		selected.Store(model)
		output, err := ex.Generate(ctx, run, quote, nil)
		require.NoError(t, err)
		require.Equal(t, "synthetic result", output.Content)
		usage, err := ledger.ReadModelInvocation(ctx, "org-a", run.InvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationSucceeded, usage.Outcome)
		require.Equal(t, model, usage.ModelID)
		require.EqualValues(t, 96, usage.TotalTokens)
		require.Equal(t, aicapability.ModelPlatformPoints, usage.BillingMode)
		_, _ = ex.Generate(ctx, run, quote, nil)
		require.EqualValues(t, i+1, networkCalls.Load(), "no second network send after the invocation receipt")
	}
	var consumed, reserved int64
	row := f.db.Raw("SELECT consumed,reserved FROM saas_organization_resource_buckets WHERE organization_id='org-a' AND resource_type='ai_point'").Row()
	require.NoError(t, row.Scan(&consumed, &reserved))
	require.Positive(t, consumed)
	require.Zero(t, reserved)
}
