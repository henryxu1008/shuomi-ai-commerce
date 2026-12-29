//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type responsesFixture struct {
	db           *gorm.DB
	postgresPort int
	prices       *d.PlatformPricesService
	service      *d.SharedModelService
	platform     *qualified.PlatformChannels
	channels     *channelstore.Store
	management   *credential.Management
	request      func(action, connection, key string, input any) (int, []byte)
	actor        authidentity.AuthenticatedIdentity
}

func newResponsesFixture(t *testing.T, extraOperations ...aicapability.Operation) responsesFixture {
	return newResponsesFixtureWithBudgets(t, nil, extraOperations...)
}

func newResponsesFixtureWithBudgets(t *testing.T, budgets map[aicapability.Operation]int64, extraOperations ...aicapability.Operation) responsesFixture {
	t.Helper()
	return newResponsesFixtureFor(t, "org-a", budgets, nil, false, extraOperations...)
}

func newResponsesFixtureFor(t *testing.T, org string, budgets map[aicapability.Operation]int64, anchors map[aicapability.Operation]governed.RoutePolicy, optionalProjectPlan bool, extraOperations ...aicapability.Operation) responsesFixture {
	t.Helper()
	ctx := context.Background()
	db, pg := commercialPostgres(t)
	require.NoError(t, installHTTPChannelFixture(db))
	require.NoError(t, routestore.InstallSchema(ctx, db))
	require.NoError(t, db.Exec(`CREATE ROLE product_agent_runtime NOLOGIN;
        CREATE ROLE title_credential_writer NOLOGIN;
        CREATE ROLE model_route_config_writer NOLOGIN`).Error)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := routestore.InstallManagedChannels(ctx, tx); err != nil {
			return err
		}
		if _, err := channelstore.EnableGRSaiResponsesRegistration(ctx, tx); err != nil {
			return err
		}
		require.False(t, channelstore.OpenAIResponsesRegistrationEnabled(ctx, tx))
		updated, err := channelstore.EnableOpenAIResponsesRegistration(ctx, tx)
		if err != nil {
			return err
		}
		require.True(t, updated)
		updated, err = channelstore.EnableOpenAIResponsesRegistration(ctx, tx)
		if err != nil {
			return err
		}
		require.False(t, updated)
		require.False(t, channelstore.BailianResponsesRegistrationEnabled(ctx, tx))
		updated, err = channelstore.EnableBailianResponsesRegistration(ctx, tx)
		if err != nil {
			return err
		}
		require.True(t, updated)
		updated, err = channelstore.EnableBailianResponsesRegistration(ctx, tx)
		require.False(t, updated)
		return err
	}))
	require.True(t, channelstore.GRSaiResponsesRegistrationEnabled(ctx, db))
	require.True(t, channelstore.GRSaiImageRegistrationEnabled(ctx, db))
	require.True(t, channelstore.OpenAIResponsesRegistrationEnabled(ctx, db))
	repo, err := routestore.New(db)
	require.NoError(t, err)
	channels := newHTTPChannelFixture(db).owner
	management, err := credential.NewManagement(channels, channels, nil)
	require.NoError(t, err)
	management = management.WithRegistrations(channels, channels)
	op := aicapability.OperationAIWorkbenchChatPlan
	anchor := governed.RoutePolicy{Profile: aicapability.ModelProfile{
		ClientName: "anchor", ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterKind: string(governed.AdapterOpenAICompatible),
		PromptVersion: "fixture-prompt", OutputSchemaVersion: "fixture-output", RoutingPolicyVersion: "fixture-route",
		AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1",
		Currency: "CNY", CostPricingVersion: "fixture-price", InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 1_000_000,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 1024, MaximumInputBytes: 16 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second,
	}, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL), AdmittedCredentialVersion: "fixture-reference"}
	definitions := []qualified.Definition{}
	for _, purpose := range append([]aicapability.Operation{op}, extraOperations...) {
		policy := anchor
		if purpose == aicapability.OperationProductResearchDecision || purpose == aicapability.OperationProductSelectionDecision {
			// Use a valid direct decision route as the source of the existing
			// limits. The shared Mini policy does not admit this legacy shape.
			policy.Profile.AdapterPolicyVersion = governed.DashScopeDeepSeekV41FlashNonThinkingPolicy
			policy.Profile.ProviderID, policy.Profile.ModelID = "DASHSCOPE", "deepseek-v4.1-flash"
			policy.Profile.UsageMappingVersion = "cost-usage"
		}
		if configured, ok := anchors[purpose]; ok {
			policy = configured
		}
		if purpose == aicapability.OperationAIWorkbenchSkillAuthoring {
			policy.Profile.MaximumCompletionTokens = 2048
		}
		budget := int64(10_000_000)
		if cap, ok := budgets[purpose]; ok {
			budget = cap
		}
		definition := qualified.Definition{Scope: d.Scope{OrganizationID: org, Capability: string(purpose)}, Text: &policy, MaximumCostMicros: 200_000, MaximumMicropoints: budget}
		if optionalProjectPlan && purpose == aicapability.OperationAIWorkbenchProjectPlan {
			definition.OptionalProjectPlan = true
			definition.ConnectionID, definition.PriceID, definition.ReferenceVersion = "fixture-plan-anchor", "fixture-plan-tariff", "fixture-plan-version"
		}
		definitions = append(definitions, definition)
	}
	catalog, err := qualified.NewCatalog(definitions)
	require.NoError(t, err)
	prices := &d.PlatformPricesService{Repository: repo}
	shared := &qualified.SharedCatalog{Catalog: catalog, Credentials: repo, Prices: prices,
		Managed: &qualified.ManagedDefinitions{Catalog: catalog, Bindings: repo, Registrations: channels, Metadata: channels}}
	platform := &qualified.PlatformChannels{Reader: repo, Writer: repo, Catalog: shared, Management: management, GRSaiResponsesRegistration: true, OpenAIResponsesRegistration: true}
	// Direct writer tests seed synthetic directory choices. The HTTP
	// module always supplies its own requester-bound check.
	platform.DirectorySelection = func(_, _ string, _ int64, model string) bool { return model != "" }
	shared.Platform = platform
	service := &d.SharedModelService{Repository: repo, Catalog: shared}

	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	handler := modelRoutePricingModule{authorizer: authorizer, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{Service: platform}}}
	actor := authidentity.AuthenticatedIdentity{UserID: "platform-actor", EffectiveMemberID: "platform-member", EffectiveOrganizationID: org, Roles: []string{"listingkit_admin", "platform_admin"}}
	request := func(action, connection, key string, input any) (int, []byte) {
		t.Helper()
		raw, err := json.Marshal(input)
		require.NoError(t, err)
		rr := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rr)
		c.Params = gin.Params{{Key: "id", Value: connection}}
		c.Request = httptest.NewRequest(http.MethodPost, "/platform-channels", strings.NewReader(string(raw)))
		c.Request.Header.Set("Content-Type", "application/json")
		handler.servePlatformChannel(c, actor, action, key, gin.H{})
		return rr.Code, rr.Body.Bytes()
	}
	return responsesFixture{db: db, postgresPort: pg.Port, prices: prices, service: service, platform: platform, channels: channels, management: management, request: request, actor: actor}
}

func TestPlatformBailianTextRequiresWorkspaceEvidenceAndConnectionPrice(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	chat, intent := aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchChatIntent
	content, skill := aicapability.OperationProductContentDecision, aicapability.OperationAIWorkbenchSkillAuthoring
	research := aicapability.OperationProductResearchDecision
	f := newResponsesFixtureWithBudgets(t, map[aicapability.Operation]int64{
		research: 0,
		chat:     3_612_189, content: 9_611_001, intent: 30_000_000, skill: 30_000_000,
	}, intent, content, skill, research)
	const (
		workspace = "https://fixture.cn-beijing.maas.aliyuncs.com"
		endpoint  = workspace + "/compatible-mode/v1"
		model     = credential.BailianResponsesModel
	)
	input := map[string]string{"expectedMemberId": f.actor.EffectiveMemberID, "name": "Qwen fixture",
		"template": credential.BailianResponsesTemplate, "baseUrl": workspace, "apiKey": "synthetic-bailian-key"}
	status, raw := f.request("create", "", uuid.NewString(), input)
	require.Equal(t, http.StatusConflict, status, string(raw))
	f.platform.BailianResponsesRegistration = true
	status, raw = f.request("create", "", uuid.NewString(), input)
	require.Equal(t, http.StatusOK, status, string(raw))
	require.NotContains(t, string(raw), "synthetic-bailian-key")
	var created struct {
		Result credential.RegistrationResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(raw, &created))
	connection := created.Result.Connection.ConnectionID
	metadata, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	require.Equal(t, endpoint, metadata.BaseURL)
	require.Equal(t, "cn-beijing", metadata.Region)

	price := d.PublishedModelPrice{ID: "bailian-price", PlatformConnectionID: connection, Provider: "qwen",
		Model: model, Channel: credential.BailianResponsesChannel, Region: "cn-beijing", ServiceType: "standard-sync",
		Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates:     aicapability.OfficialModelRates{InputText: 10_000_000, OutputText: 30_000_000},
		SourceURL: "https://help.aliyun.com/zh/model-studio/qwen4-max", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	prices := d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{price}}
	prices.Prices[0].Currency = "USD"
	_, err = f.prices.Publish(ctx, "platform", uuid.NewString(), prices)
	require.Error(t, err)
	prices.Prices[0] = price
	prices.Prices[0].PlatformConnectionID = ""
	_, err = f.prices.Publish(ctx, "platform", uuid.NewString(), prices)
	require.Error(t, err)
	prices.Prices[0].PlatformConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org-other", "actor", "other")
	snapshot, err := f.prices.Publish(ctx, "platform", uuid.NewString(), prices)
	require.NoError(t, err)

	expectedPublication := f.prepareModel(t, connection, d.NoRevision, model, "register")
	publish := func(model string, organizations []string) (int, []byte) {
		return f.request("publication", connection, uuid.NewString(), struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: f.actor.EffectiveMemberID, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: expectedPublication, Channel: d.PlatformChannel{ConnectionID: connection},
			TextModel: &d.PlatformTextModelInput{Model: model, PriceID: price.ID, Organizations: organizations},
		}})
	}
	status, raw = publish("qwen3.8-flash", nil)
	require.Equal(t, http.StatusBadRequest, status, string(raw))
	org := []string{"org-a"}
	status, raw = publish(model, org)
	require.Equal(t, http.StatusConflict, status, string(raw))
	evidence := qualified.BailianTextEvidence{
		StandardResponsesTextEvidence: qualified.StandardResponsesTextEvidence{
			ConnectionID: connection, CredentialReference: metadata.Reference, Model: model, ServiceTier: "default",
			Version: "isolated-bailian-v1", Purposes: []aicapability.Operation{chat, intent, content, skill, research},
			MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048,
		},
		EndpointDigest: governed.EndpointIdentityDigest(endpoint),
		PurposeLimits: []qualified.BailianTextPurposeLimit{
			{Operation: chat, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
			{Operation: intent, MaximumPromptTokens: 8192, MaximumCompletionTokens: 256},
			{Operation: content, MaximumPromptTokens: 8000, MaximumCompletionTokens: 500},
			{Operation: skill, MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048},
			{Operation: research, MaximumPromptTokens: 2000, MaximumCompletionTokens: 400},
		},
	}
	require.NoError(t, qualified.ValidateBailianTextEvidence([]qualified.BailianTextEvidence{evidence}))
	f.platform.BailianTextEvidence = []qualified.BailianTextEvidence{evidence}
	status, raw = publish(model, org)
	require.Equal(t, http.StatusConflict, status, string(raw), "another connection's price cannot apply")
	prices.ExpectedRevision, prices.Prices[0] = snapshot.ID, price
	_, err = f.prices.Publish(ctx, "platform", uuid.NewString(), prices)
	require.NoError(t, err)
	f.platform.BailianTextEvidence[0].EndpointDigest = governed.EndpointIdentityDigest(
		"https://other.cn-beijing.maas.aliyuncs.com/compatible-mode/v1")
	status, raw = publish(model, org)
	require.Equal(t, http.StatusConflict, status, string(raw), "the evidence must match this workspace")
	f.platform.BailianTextEvidence[0] = evidence
	f.platform.BailianTextEvidence[0].PurposeLimits = nil
	status, raw = publish(model, org)
	require.Equal(t, http.StatusConflict, status, "original cost and point limit still apply: %s", raw)
	f.platform.BailianTextEvidence[0].Purposes = []aicapability.Operation{chat, intent, content}
	f.platform.BailianTextEvidence[0].PurposeLimits = evidence.PurposeLimits[:3]
	status, raw = publish(model, org)
	require.Equal(t, http.StatusConflict, status, "one uncovered enabled purpose blocks publication: %s", raw)
	f.platform.BailianTextEvidence[0] = evidence
	status, raw = publish(model, org)
	require.Equal(t, http.StatusOK, status, string(raw))

	options, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	selected := options.Options[0]
	_, err = f.service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: selected.Reference, Quote: selected.Quote})
	require.NoError(t, err)
	other, err := f.service.TextChoices(ctx, "org-other")
	require.NoError(t, err)
	require.Empty(t, other.Options)
	resolver, err := governed.NewManagedOrganizationRouteResolver(f.channels, qualified.SharedTextReader{Service: f.service})
	require.NoError(t, err)
	_, err = resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: intent})
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	intentLimit := &f.platform.BailianTextEvidence[0].PurposeLimits[1]
	intentLimit.SkillCapacity = aicapability.TextCapacityEvidence{Version: "fixture-skill-intent", PriceVersion: selected.Price.PriceVersion,
		EndpointDigest: metadata.EndpointDigest, ValidUntil: time.Now().Add(time.Hour).Unix(), ContextTokens: 12000, InputTokens: intentLimit.MaximumPromptTokens, OutputTokens: intentLimit.MaximumCompletionTokens,
		WireBytes: 32 << 10, ContextFraming: 48, OutputIncludesReasoning: true,
		EstimatePolicy: aicapability.TextEstimatePolicy{Version: "fixture-risk-v1", Scope: "fixture-qwen-route", HoldMicropoints: 2_000_000, InputMarginBPS: 1000}}
	for _, limit := range evidence.PurposeLimits {
		route, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: limit.Operation})
		require.NoError(t, err)
		require.Equal(t, endpoint, route.Endpoint)
		require.Equal(t, credential.PlatformOwner, route.CredentialOwner)
		require.Equal(t, string(governed.AdapterBailianResponses), route.Profile.AdapterKind)
		require.EqualValues(t, 10_000_000, route.Profile.InputMicrosPerMillion)
		require.EqualValues(t, 30_000_000, route.Profile.OutputMicrosPerMillion)
		require.Equal(t, selected.Price.PriceVersion, route.Profile.CostPricingVersion)
		require.Equal(t, limit.MaximumPromptTokens, route.Profile.MaximumPromptTokens)
		require.Equal(t, limit.MaximumCompletionTokens, route.Profile.MaximumCompletionTokens)
		if limit.Operation == research {
			require.EqualValues(t, 3_200_000, route.TextPurposeSpendLimits.MaximumMicropoints)
		}
	}
	profileBefore, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat})
	require.NoError(t, err)
	f.platform.BailianTextEvidence[0].PurposeLimits[0].MaximumPromptTokens++
	profileAfter, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat})
	require.NoError(t, err)
	require.NotEqual(t, profileBefore.Profile.RoutingPolicyVersion, profileAfter.Profile.RoutingPolicyVersion, "changed effective bounds must invalidate a frozen execution binding")
	intentAfter, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: intent})
	require.NoError(t, err)
	require.EqualValues(t, 8192, intentAfter.Profile.MaximumPromptTokens)
	require.EqualValues(t, 256, intentAfter.Profile.MaximumCompletionTokens)
	f.platform.BailianTextEvidence[0].Version = "isolated-bailian-v2"
	versionAfter, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat})
	require.NoError(t, err)
	require.Equal(t, profileAfter.Profile.MaximumPromptTokens, versionAfter.Profile.MaximumPromptTokens)
	require.NotEqual(t, profileAfter.Profile.RoutingPolicyVersion, versionAfter.Profile.RoutingPolicyVersion)
	stageIdentity := func(op aicapability.Operation, prompt, schema string) aicapability.TextInputIdentity {
		return aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op,
			Profile: aicapability.ModelProfile{PromptVersion: prompt, OutputSchemaVersion: schema}}
	}
	planInput := stageIdentity(chat, aicapability.ProjectSellingPointsBriefPlanPromptVersion, aicapability.ProjectSellingPointsPlanSchemaVersion)
	contentInput := stageIdentity(content, aicapability.ProjectSellingPointsContentPromptVersion, aicapability.ProjectSellingPointsContentSchemaVersion)
	seed := func(mode, probeVersion string, capped *d.BailianVerificationSample) string {
		record := &d.BailianVerification{ConnectionID: connection, CredentialReference: metadata.Reference, EndpointDigest: metadata.EndpointDigest,
			Model: model, Mode: mode, Status: "verified", PriceID: price.ID, PriceVersion: selected.Price.PriceVersion,
			Normal: &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true, InputTokens: 50, OutputTokens: 30,
				RequestHash: strings.Repeat("a", 64)}, Capped: capped}
		scope := d.BailianShortTaskVerificationScope(connection, metadata.Reference)
		if operation, version := d.BailianSellingPointsProbe(mode); operation != "" {
			if probeVersion != "" {
				version = probeVersion
			}
			format := sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(operation)))
			record.ProbeVersion, record.SchemaSHA256 = version, hex.EncodeToString(format[:])
			scope = d.BailianSellingPointsVerificationScope(connection, metadata.Reference, version, record.SchemaSHA256, price.ID, record.PriceVersion)
		}
		revision, err := f.platform.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: "fixture", Key: "synthetic-probe",
			Fingerprint: "synthetic-probe", Input: d.Input{ExpectedRevision: d.NoRevision}},
			func(d.CredentialReader, string) (d.Payload, error) {
				return d.Payload{BailianVerification: record}, nil
			})
		require.NoError(t, err)
		return revision.ID
	}
	f.platform.VerificationSecrets = f.channels
	qwenEvidence := &f.platform.BailianTextEvidence[0]
	qwenEvidence.ShortTaskVerificationRevision = seed(d.BailianShortTaskVerificationMode, "", &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true})
	qwenEvidence.ProjectSellingPointsContract = aicapability.ProjectSellingPointsContractVersion
	refs := &qualified.BailianSellingPointsVerificationRefs{PlanningRevision: seed(d.BailianSellingPointsPlanVerificationMode, "", nil)}
	qwenEvidence.ProjectSellingPointsVerification = refs
	requireUnavailable := func() {
		for _, input := range []aicapability.TextInputIdentity{planInput, contentInput} {
			_, err := resolver.Resolve(ctx, input)
			require.ErrorIs(t, err, governed.ErrNotDispatched)
		}
	}
	requireUnavailable()
	refs.ContentRevision = seed(d.BailianSellingPointsContentVerificationMode, d.BailianSellingPointsContentFollowUpVersion, nil)
	publication, err := f.platform.Reader.Current(ctx, d.PlatformChannelScope(connection))
	require.NoError(t, err)
	expectedPublication = f.prepareModel(t, connection, publication.ID, model, "project-selling-points")
	status, raw = publish(model, org)
	require.Equal(t, http.StatusOK, status, string(raw))
	options, err = f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	selected = options.Options[0]
	_, err = f.service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: selected.Reference, Quote: selected.Quote})
	require.NoError(t, err)
	for _, input := range []aicapability.TextInputIdentity{planInput, contentInput} {
		admitted, err := resolver.Resolve(ctx, input)
		require.NoError(t, err)
		require.Equal(t, input.Operation, admitted.Profile.ProjectSellingPointsOperation())
		require.Equal(t, selected.Price.PriceVersion, admitted.Profile.CostPricingVersion)
	}
	retiredPlan := planInput
	retiredPlan.Profile.OutputSchemaVersion = "project-selling-points-plan-decision-v1"
	_, err = resolver.Resolve(ctx, retiredPlan)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	ordinaryInput := aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat}
	ordinaryBefore, err := resolver.Resolve(ctx, ordinaryInput)
	require.NoError(t, err)
	refs.ContentRevision = ""
	requireUnavailable()
	ordinaryAfter, err := resolver.Resolve(ctx, ordinaryInput)
	require.NoError(t, err)
	require.Equal(t, ordinaryBefore.Profile, ordinaryAfter.Profile)

	_, err = f.management.Publish(ctx, credential.PlatformOwner, "platform", connection, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: metadata.Revision, APIKey: "synthetic-bailian-rotated"})
	require.NoError(t, err)
	_, err = resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat})
	require.ErrorIs(t, err, governed.ErrNotDispatched)
}

func TestPlatformGRSaiTextSameChannelPublishesTwoModels(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	op := aicapability.OperationAIWorkbenchChatPlan
	f := newResponsesFixture(t, aicapability.OperationProductContentDecision)
	prices, service, platform, channels, management, request, actor := f.prices, f.service, f.platform, f.channels, f.management, f.request, f.actor
	status, body := request("create", "", uuid.NewString(), map[string]string{"expectedMemberId": actor.EffectiveMemberID,
		"name": "Synthetic GRSai", "template": credential.GRSaiResponsesTemplate, "apiKey": "synthetic-grsai-key"})
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), "synthetic-grsai-key")
	var created struct {
		Result credential.RegistrationResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	connection := created.Result.Connection.ConnectionID
	require.True(t, credential.IsRegisteredConnection(connection))
	metadata, err := channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)

	models := []string{"gpt-6.2-sol", "gpt-6.1-sol"}
	refs := []d.PublishedModelPrice{}
	for i, model := range models {
		refs = append(refs, d.PublishedModelPrice{ID: "price-" + model, Provider: "openai", Model: model, Channel: credential.GRSaiResponsesChannel,
			PlatformConnectionID: connection, Region: "global", ServiceType: "standard-sync", Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates:     aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: int64(i+2) * 1_000_000},
			SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)})
	}
	_, err = prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: refs})
	require.NoError(t, err)
	revision := f.prepareModel(t, connection, d.NoRevision, models[0], "register")
	var publicationKey string
	publish := func(model, price string, organizations []string) (int, []byte) {
		publicationKey = uuid.NewString()
		return request("publication", connection, publicationKey, struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: actor.EffectiveMemberID, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: revision, Channel: d.PlatformChannel{ConnectionID: connection}, TextModel: &d.PlatformTextModelInput{Model: model, PriceID: price, Organizations: organizations},
		}})
	}
	accept := func(code int, body []byte) {
		t.Helper()
		require.Equal(t, http.StatusOK, code, string(body))
		var value struct {
			Revision string `json:"revision"`
		}
		require.NoError(t, json.Unmarshal(body, &value))
		require.NotEmpty(t, value.Revision)
		revision = value.Revision
	}
	status, body = publish(models[0], refs[0].ID, []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(body))
	accept(publish(models[0], refs[0].ID, nil))
	options, err := service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Empty(t, options.Options)

	for _, model := range models {
		platform.TextEvidence = append(platform.TextEvidence, qualified.PlatformTextEvidence{
			ConnectionID: connection, CredentialReference: metadata.Reference, Model: model, Version: "isolated-fixture-v1",
			ProductPlanningContract: aicapability.ProductPlanningSchemaVersion,
			Purposes:                []aicapability.Operation{op, aicapability.OperationProductContentDecision}, MaximumPromptTokens: 8192, MaximumCompletionTokens: 1024,
			InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 4_000_000,
		})
	}
	require.NoError(t, qualified.ValidatePlatformTextEvidence(platform.TextEvidence))
	revision = f.prepareModel(t, connection, revision, models[0], "product-planning")
	status, body = publish(models[0], refs[0].ID, []string{"org-a"})
	accept(status, body)
	require.NotContains(t, string(body), "productPlanningContract")
	status, body = request("publication-receipt", connection, publicationKey, nil)
	require.Equal(t, http.StatusOK, status, string(body))
	require.NotContains(t, string(body), "productPlanningContract")
	status, body = request("list", "", "", nil)
	require.Equal(t, http.StatusOK, status, string(body))
	require.Contains(t, string(body), models[0])
	require.NotContains(t, string(body), "productPlanningContract")
	options, err = service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	first := options.Options[0]
	choice, err := service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: first.Reference, Quote: first.Quote})
	require.NoError(t, err)
	require.NotEmpty(t, choice.ID)

	revision = f.prepareModel(t, connection, revision, models[1], "register", "product-planning")
	status, body = publish(models[1], refs[0].ID, []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(body))
	accept(publish(models[1], refs[1].ID, []string{"org-a"}))
	options, err = service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 2)
	require.Contains(t, options.Options, first)
	require.Equal(t, first.Reference, options.Current.Reference)
	hidden, err := service.TextChoices(ctx, "org-other")
	require.NoError(t, err)
	require.Empty(t, hidden.Options)

	resolver, err := governed.NewManagedOrganizationRouteResolver(channels, qualified.SharedTextReader{Service: service})
	require.NoError(t, err)
	route, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op})
	require.NoError(t, err)
	require.Equal(t, models[0], route.Profile.ModelID)
	require.Equal(t, "synthetic-grsai-key", route.APIKey)
	require.Equal(t, first.Price.PriceVersion, route.Profile.OfficialTariff.PriceVersion)
	require.True(t, route.ProductPlanningReady)
	scoped := aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op, ProductPlanning: true}
	plan, err := resolver.Resolve(ctx, scoped)
	require.NoError(t, err)
	require.Equal(t, route.Profile.AdapterPolicyVersion, plan.Profile.AdapterPolicyVersion)
	require.Equal(t, route.Profile.OfficialTariff, plan.Profile.OfficialTariff)
	require.Equal(t, aicapability.ProductPlanningSchemaVersion, plan.Profile.OutputSchemaVersion)
	require.NotEqual(t, plan.Profile.OutputSchemaVersion, route.Profile.OutputSchemaVersion)
	scoped.Profile = plan.Profile
	frozen, err := resolver.Resolve(ctx, scoped)
	require.NoError(t, err)
	require.Equal(t, plan.Profile, frozen.Profile)
	var second d.ModelOption
	for _, option := range options.Options {
		if option.Model == models[1] {
			second = option
		}
	}
	require.NotEmpty(t, second.Reference.ID)
	require.NotEqual(t, first.Price.Rates.OutputText, second.Price.Rates.OutputText)
	changed, err := service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: second.Reference, Quote: second.Quote})
	require.NoError(t, err)
	route, err = resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op})
	require.NoError(t, err)
	require.Equal(t, models[1], route.Profile.ModelID)
	require.Equal(t, first.Price.Channel, route.Profile.OfficialTariff.Channel)
	require.Equal(t, second.Price.PriceVersion, route.Profile.OfficialTariff.PriceVersion)
	require.Equal(t, "synthetic-grsai-key", route.APIKey)
	_, err = service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: changed.ID, Reference: first.Reference, Quote: first.Quote})
	require.NoError(t, err)
	accept(publish(models[1], refs[1].ID, nil))
	options, err = service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Equal(t, first.Reference, options.Current.Reference)
	require.Len(t, options.Options, 1)

	_, err = management.Publish(ctx, credential.PlatformOwner, "platform", connection, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: metadata.Revision, APIKey: "synthetic-replacement-key"})
	require.NoError(t, err)
	_, err = resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: op})
	require.ErrorIs(t, err, governed.ErrNotDispatched)
}

func TestPlatformOfficialResponsesRequiresExactEvidenceAndPrice(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	chat, intent := aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchChatIntent
	selection := aicapability.OperationProductSelectionDecision
	f := newResponsesFixtureWithBudgets(t, map[aicapability.Operation]int64{selection: 0}, intent, selection)
	createInput := map[string]string{"expectedMemberId": f.actor.EffectiveMemberID, "name": "Official fixture", "template": credential.OpenAIResponsesTemplate, "apiKey": "synthetic-direct-key"}
	f.platform.OpenAIResponsesRegistration = false
	status, raw := f.request("create", "", uuid.NewString(), createInput)
	require.Equal(t, http.StatusConflict, status, string(raw))
	f.platform.OpenAIResponsesRegistration = true
	status, raw = f.request("create", "", uuid.NewString(), createInput)
	require.Equal(t, http.StatusOK, status, string(raw))
	require.NotContains(t, string(raw), "synthetic-direct-key")
	var result struct {
		Result credential.RegistrationResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	connection := result.Result.Connection.ConnectionID
	require.Equal(t, credential.OpenAIResponsesTemplate, result.Result.Registration.Template)
	metadata, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	require.Equal(t, credential.OfficialOpenAIBaseURL, metadata.BaseURL)

	model, publicationRevision := credential.OpenAIResponsesModel, d.NoRevision
	publish := func(model, priceID string, orgs []string) (int, []byte) {
		return f.request("publication", connection, uuid.NewString(), struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: f.actor.EffectiveMemberID, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: publicationRevision, Channel: d.PlatformChannel{ConnectionID: connection},
			TextModel: &d.PlatformTextModelInput{Model: model, PriceID: priceID, Organizations: orgs},
		}})
	}
	status, raw = publish("gpt-6.1-sol", "", nil)
	require.Equal(t, http.StatusBadRequest, status, string(raw), "fixed templates reject another model ID")
	status, raw = publish(model, "", nil)
	require.Equal(t, http.StatusConflict, status, string(raw), "the fixed model still needs registration")
	publicationRevision = f.prepareModel(t, connection, publicationRevision, model, "register")
	status, raw = publish(model, "", nil)
	require.Equal(t, http.StatusOK, status, string(raw))
	var receipt struct {
		Revision string `json:"revision"`
	}
	require.NoError(t, json.Unmarshal(raw, &receipt))
	publicationRevision = receipt.Revision
	evidence := qualified.OpenAITextEvidence{ConnectionID: connection, CredentialReference: metadata.Reference,
		Model: model, ServiceTier: "default", Version: "isolated-openai-v1", Purposes: []aicapability.Operation{chat},
		MaximumPromptTokens: 2048, MaximumCompletionTokens: 256}
	f.platform.OpenAITextEvidence = []qualified.OpenAITextEvidence{evidence}
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(raw), "all active purposes must qualify")
	evidence.Purposes = append(evidence.Purposes, intent, selection)
	evidence.ServiceTier = "priority"
	require.Error(t, qualified.ValidateOpenAITextEvidence([]qualified.OpenAITextEvidence{evidence}))
	f.platform.OpenAITextEvidence[0] = evidence
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(raw))
	evidence.ServiceTier = "default"
	f.platform.OpenAITextEvidence[0] = evidence
	require.NoError(t, qualified.ValidateOpenAITextEvidence(f.platform.OpenAITextEvidence))
	prices := []d.PublishedModelPrice{{ID: "official-price", Provider: "openai", Model: model, Channel: credential.OfficialOpenAIChannel,
		Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates:     aicapability.OfficialModelRates{InputText: 2_000_000, OutputText: 10_000_000},
		SourceURL: "https://developers.openai.com/api/docs/models/gpt-6.2-sol", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}}
	snapshot, err := f.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: prices})
	require.NoError(t, err)
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(raw), "a general reference price cannot qualify this connection")
	prices[0].PlatformConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "other-organization", "actor", "other-connection")
	snapshot, err = f.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: snapshot.ID, Prices: prices})
	require.NoError(t, err)
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(raw), "another connection's price cannot apply")
	prices[0].PlatformConnectionID = connection
	snapshot, err = f.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: snapshot.ID, Prices: prices})
	require.NoError(t, err)
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusConflict, status, string(raw), "USD price needs active FX")
	fx := d.PublishedFXRate{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_001, SourceURL: "https://www.chinamoney.com.cn/",
		RateDate: now.Format(time.DateOnly), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	_, err = f.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: snapshot.ID, Prices: prices, FX: []d.PublishedFXRate{fx}})
	require.NoError(t, err)
	status, raw = publish(model, "official-price", []string{"org-a"})
	require.Equal(t, http.StatusOK, status, string(raw))
	options, err := f.service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	selected := options.Options[0]
	_, err = f.service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: selected.Reference, Quote: selected.Quote})
	require.NoError(t, err)
	other, err := f.service.TextChoices(ctx, "org-other")
	require.NoError(t, err)
	require.Empty(t, other.Options)
	resolver, err := governed.NewManagedOrganizationRouteResolver(f.channels, qualified.SharedTextReader{Service: f.service})
	require.NoError(t, err)
	for _, purpose := range []aicapability.Operation{chat, intent, selection} {
		route, err := resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: purpose})
		require.NoError(t, err)
		require.Equal(t, credential.PlatformOwner, route.CredentialOwner)
		require.Equal(t, model, route.Profile.ModelID)
		require.Equal(t, credential.OfficialOpenAIBaseURL, route.Endpoint)
		require.Equal(t, string(governed.AdapterOpenAIResponses), route.Profile.AdapterKind)
		require.EqualValues(t, 14_000_002, route.Profile.InputMicrosPerMillion)
		require.EqualValues(t, 70_000_010, route.Profile.OutputMicrosPerMillion)
		require.Equal(t, selected.Price.PriceVersion, route.Profile.CostPricingVersion)
		require.Equal(t, selected.Price.FXVersion, route.Profile.OfficialTariff.FXVersion)
		if purpose == selection {
			points, err := selected.Price.ReserveTextMicropoints(2048, 256)
			require.NoError(t, err)
			require.Equal(t, points, route.TextPurposeSpendLimits.MaximumMicropoints)
		}
	}
	_, err = f.management.Publish(ctx, credential.PlatformOwner, "platform", connection, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: metadata.Revision, APIKey: "synthetic-direct-rotated"})
	require.NoError(t, err)
	_, err = resolver.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "org-a", Operation: chat})
	require.ErrorIs(t, err, governed.ErrNotDispatched)
}

func TestPlatformProviderRegistrationAddOnly(t *testing.T) {
	ctx := context.Background()
	f := newResponsesFixture(t)
	status, body := f.request("create", "", uuid.NewString(), map[string]string{"expectedMemberId": f.actor.EffectiveMemberID, "name": "Synthetic batch", "template": credential.GRSaiResponsesTemplate, "apiKey": "synthetic-key"})
	require.Equal(t, 200, status, string(body))
	var created struct {
		Result credential.RegistrationResult `json:"result"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	c := created.Result.Connection
	input := qualified.PlatformPublishInput{Channel: d.PlatformChannel{ConnectionID: c.ConnectionID}, ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: c.Revision, ModelAction: "register", CapabilityProfile: credential.GRSaiResponsesTemplate, TextModel: &d.PlatformTextModelInput{Model: "m.A", Organizations: []string{}}}
	allow := func(context.Context) bool { return true }
	key := uuid.NewString()
	write := func(k string) (d.Revision, error) {
		return f.platform.PublishModel(ctx, f.actor.UserID, k, input, allow)
	}
	_, err := f.platform.PublishModel(ctx, f.actor.UserID, key, input, func(context.Context) bool { return false })
	require.ErrorIs(t, err, qualified.ErrModelQueryForbidden)
	var gates int
	_, err = f.platform.PublishModel(ctx, f.actor.UserID, key, input, func(context.Context) bool { gates++; return gates < 3 })
	require.ErrorIs(t, err, qualified.ErrModelQueryForbidden)
	_, err = f.platform.Publish(ctx, f.actor.UserID, key, qualified.PlatformPublishInput{Channel: input.Channel, ExpectedRevision: d.NoRevision, TextModel: input.TextModel})
	require.ErrorIs(t, err, d.ErrConflict)
	first, err := write(key)
	require.NoError(t, err)
	require.Empty(t, first.Payload.PlatformChannel.TextModels[0].Organizations)
	replay, err := write(key)
	require.NoError(t, err)
	require.Equal(t, first.ID, replay.ID)
	input.TextModel.Model = "m.a"
	_, err = write(key)
	require.ErrorIs(t, err, d.ErrConflict)
	_, err = write(uuid.NewString())
	require.ErrorIs(t, err, d.ErrConflict)
	input.ExpectedRevision = first.ID
	input.CapabilityProfile = "arbitrary"
	_, err = write(uuid.NewString())
	require.ErrorIs(t, err, d.ErrInvalid)
	input.CapabilityProfile = credential.GRSaiResponsesTemplate
	input.ExpectedConnectionRevision++
	_, err = write(uuid.NewString())
	require.ErrorIs(t, err, d.ErrConflict)
	input.ExpectedConnectionRevision--
	second, err := write(uuid.NewString())
	require.NoError(t, err)
	require.Len(t, second.Payload.PlatformChannel.TextModels, 2)
	input.ExpectedRevision = second.ID
	input.TextModel.Model = "m.A"
	_, err = write(uuid.NewString())
	require.ErrorIs(t, err, d.ErrConflict)
	input.ModelAction = "configure"
	input.CapabilityProfile = "product-planning"
	_, err = write(uuid.NewString())
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	recovered, err := f.platform.Receipt(ctx, c.ConnectionID, f.actor.UserID, key)
	require.NoError(t, err)
	require.Equal(t, first.ID, recovered.ID)
	input.ModelAction = "register"
	input.CapabilityProfile = credential.GRSaiResponsesTemplate
	input.TextModel.Model = "third"
	results := make(chan error, 2)
	for range 2 {
		go func() { _, e := write(uuid.NewString()); results <- e }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, d.ErrConflict)

}

// Use the same add-only and evidence-backed commands as the settings screen.
func (f responsesFixture) prepareModel(t *testing.T, connection, revision, model string, actions ...string) string {
	t.Helper()
	ctx := context.Background()
	reg, err := f.channels.Registration(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	meta, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	for _, profile := range actions {
		action := "configure"
		if profile == "register" {
			action, profile = "register", reg.Template
		}
		saved, err := f.platform.PublishModel(ctx, f.actor.UserID, uuid.NewString(), qualified.PlatformPublishInput{ModelAction: action, CapabilityProfile: profile, ExpectedRevision: revision, ExpectedConnectionRevision: meta.Revision, Channel: d.PlatformChannel{ConnectionID: connection}, TextModel: &d.PlatformTextModelInput{Model: model}}, func(context.Context) bool { return true })
		require.NoError(t, err)
		revision = saved.ID
	}
	return revision
}
