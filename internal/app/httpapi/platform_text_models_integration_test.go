//go:build integration

package httpapi

import (
	"context"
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
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlatformGRSaiTextSameChannelPublishesTwoModels(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	db, _ := commercialPostgres(t)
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
		_, err := channelstore.EnableGRSaiResponsesRegistration(ctx, tx)
		return err
	}))
	require.True(t, channelstore.GRSaiResponsesRegistrationEnabled(ctx, db))
	require.True(t, channelstore.GRSaiImageRegistrationEnabled(ctx, db))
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
	catalog, err := qualified.NewCatalog([]qualified.Definition{{Scope: d.Scope{OrganizationID: "org-a", Capability: string(op)}, Text: &anchor, MaximumCostMicros: 100000, MaximumMicropoints: 10000000}})
	require.NoError(t, err)
	prices := &d.PlatformPricesService{Repository: repo}
	shared := &qualified.SharedCatalog{Catalog: catalog, Credentials: repo, Prices: prices,
		Managed: &qualified.ManagedDefinitions{Catalog: catalog, Bindings: repo, Registrations: channels, Metadata: channels}}
	platform := &qualified.PlatformChannels{Reader: repo, Writer: repo, Catalog: shared, Management: management, GRSaiResponsesRegistration: true}
	shared.Platform = platform
	service := &d.SharedModelService{Repository: repo, Catalog: shared}

	handler := modelRoutePricingModule{services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{Service: platform}}}
	actor := authidentity.AuthenticatedIdentity{UserID: "platform-actor", EffectiveMemberID: "platform-member"}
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
	revision := d.NoRevision
	publish := func(model, price string, organizations []string) (int, []byte) {
		return request("publication", connection, uuid.NewString(), struct {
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
			Purposes: []aicapability.Operation{op}, MaximumPromptTokens: 8192, MaximumCompletionTokens: 1024,
			InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 4_000_000,
		})
	}
	require.NoError(t, qualified.ValidatePlatformTextEvidence(platform.TextEvidence))
	accept(publish(models[0], refs[0].ID, []string{"org-a"}))
	options, err = service.TextChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	first := options.Options[0]
	choice, err := service.ChooseText(ctx, "org-a", "enterprise-user", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: first.Reference, Quote: first.Quote})
	require.NoError(t, err)
	require.NotEmpty(t, choice.ID)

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
