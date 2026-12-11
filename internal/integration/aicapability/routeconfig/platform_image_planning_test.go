package routeconfiguration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestPlatformProductImagePlanningSharesOneDefaultAcrossEnterprises(t *testing.T) {
	catalog, meta, imageRef := sharedCatalogImageFixture(t)
	now := catalog.now()
	vision := aicapability.OperationProductImagePlanning
	connection := aicapability.ScopedCommandID("uc-", "product-image-planning-fixture", credential.PlatformOwner, "admin", "mini")
	catalog.Catalog, _ = NewCatalog(nil)
	priceID := "mini-vision-price"
	price := d.PublishedModelPrice{ID: priceID, Provider: "openai", Model: aicapability.SingleImageMiniModel, Region: "global",
		ServiceType: "standard-sync", Channel: credential.OfficialOpenAIChannel, Currency: "USD", UsageVersion: "openai-text-v1",
		Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}, SourceURL: "https://developers.openai.com/api/docs/",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}
	var err error
	meta.prices, err = d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price},
		FX: []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour), SourceURL: "https://www.chinamoney.com.cn/", RateDate: "2026-11-03"}}},
		"published-vision", nil, now)
	require.NoError(t, err)
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "openai",
		Region: "global", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL,
		Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	meta.credential = d.Credential{OrganizationID: m.OrganizationID, ConnectionID: m.ConnectionID, Provider: m.Provider,
		Region: m.Region, Channel: m.Channel, EndpointDigest: m.EndpointDigest, Reference: m.Reference, Enabled: true, KeyPresent: true}
	catalog.Managed = &ManagedDefinitions{Registrations: platformImageRegistrations{registration: credential.Registration{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Template: credential.OfficialMiniTemplate, Name: "Platform fixture",
	}}}
	payload, err := json.Marshal(map[string]any{
		"platformProductImagePlanningDefault": d.PlatformProductImageDefault{
			Enabled: true, ConnectionID: connection, PriceID: priceID, DeadlineSeconds: 40,
		},
	})
	require.NoError(t, err)
	scope := d.Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-product-image-planning-default"}
	repository := &visionPlanningRepository{sharedMetadataFixture: meta, defaultRevision: d.Revision{ID: "platform-vision-revision", Scope: scope, SchemaVersion: 1}}
	require.NoError(t, json.Unmarshal(payload, &repository.defaultRevision.Payload))
	catalog.Platform = &PlatformChannels{Catalog: catalog, Reader: repository}
	service := &d.SharedModelService{Repository: repository, Catalog: catalog}
	reader := SharedTextReader{Service: service}
	qualification, err := catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.NoError(t, err, qualification.Reason)
	first, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	second, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "new-enterprise", Operation: vision})
	require.NoError(t, err)
	require.True(t, first.Profile.SupportsProductImagePlanningAllocation())
	require.Equal(t, first.Profile.ClientName, second.Profile.ClientName)
	require.Equal(t, first.Profile.ConnectionID, second.Profile.ConnectionID)
	require.Equal(t, first.Profile.OfficialTariff, second.Profile.OfficialTariff)
	require.Equal(t, first.TextPurposeSpendLimits, second.TextPurposeSpendLimits)
	require.NotEqual(t, first.Profile.RoutingPolicyVersion, second.Profile.RoutingPolicyVersion)
	require.Equal(t, "org", qualification.OrganizationID)
	require.Equal(t, credential.PlatformOwner, first.CredentialOwner)
	require.Equal(t, connection, first.Profile.ConnectionID)
	require.Positive(t, first.TextPurposeSpendLimits.MaximumMicropoints)
	require.NotEqual(t, imageRef.ID, first.Profile.ClientName)

	repository.defaultRevision.ID = "replacement-revision"
	replaced, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "new-enterprise", Operation: vision})
	require.NoError(t, err)
	require.NotEqual(t, second.Profile.RoutingPolicyVersion, replaced.Profile.RoutingPolicyVersion)

	repository.defaultRevision.Payload = d.Payload{}
	require.NoError(t, json.Unmarshal([]byte(`{"platformProductImagePlanningDefault":{"enabled":false}}`), &repository.defaultRevision.Payload))
	stopped, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	require.False(t, stopped.Profile.SupportsProductImagePlanningAllocation())
}

func TestPlatformGRSaiProductImagePlanningSharesNativePriceAndRisk(t *testing.T) {
	catalog, meta, imageRef := sharedCatalogImageFixture(t)
	now := catalog.now()
	vision := aicapability.OperationProductImagePlanning
	connection := aicapability.ScopedCommandID("uc-", "product-image-planning-fixture", credential.PlatformOwner, "admin", "mini")
	catalog.Catalog, _ = NewCatalog(nil)
	priceID := "grsai-vision-price"
	price := d.PublishedModelPrice{ID: priceID, Provider: "grsai", Model: aicapability.GRSaiProductVisionModel, PlatformConnectionID: connection, Region: "global",
		ServiceType: "standard-sync", Channel: aicapability.GRSaiPublicProductImagePriceChannel, Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates: aicapability.OfficialModelRates{InputText: 600000, OutputText: 3500000}, SourceURL: "https://grsai.ai/models",
		VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}
	var err error
	meta.prices, err = d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}},
		"published-vision", nil, now)
	require.NoError(t, err)
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "grsai",
		Region: "global", Channel: credential.GRSaiResponsesChannel, BaseURL: credential.GRSaiResponsesBaseURL,
		Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	meta.credential = d.Credential{OrganizationID: m.OrganizationID, ConnectionID: m.ConnectionID, Provider: m.Provider,
		Region: m.Region, Channel: m.Channel, EndpointDigest: m.EndpointDigest, Reference: m.Reference, Enabled: true, KeyPresent: true}
	catalog.Managed = &ManagedDefinitions{Registrations: platformImageRegistrations{registration: credential.Registration{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Template: credential.GRSaiResponsesTemplate, Name: "Platform fixture",
	}}}
	payload, err := json.Marshal(map[string]any{
		"platformProductImagePlanningDefault": d.PlatformProductImageDefault{
			Enabled: true, ConnectionID: connection, PriceID: priceID, DeadlineSeconds: 40,
		},
	})
	require.NoError(t, err)
	scope := d.Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-product-image-planning-default"}
	repository := &visionPlanningRepository{sharedMetadataFixture: meta, defaultRevision: d.Revision{ID: "platform-vision-revision", Scope: scope, SchemaVersion: 1}}
	require.NoError(t, json.Unmarshal(payload, &repository.defaultRevision.Payload))
	catalog.Platform = &PlatformChannels{Catalog: catalog, Reader: repository}
	_, err = catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	catalog.Platform.GRSaiProductImageRiskPolicy = func(context.Context) (aicapability.TextEstimatePolicy, error) {
		return aicapability.TextEstimatePolicy{Version: "shared-vision-risk", Scope: aicapability.GRSaiPublicProductImageRiskScope,
			HoldMicropoints: 1_000_000, InputMarginBPS: 10_000, InputUsageMatchesCapacity: true}, nil
	}
	service := &d.SharedModelService{Repository: repository, Catalog: catalog}
	reader := SharedTextReader{Service: service}
	qualification, err := catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.NoError(t, err, qualification.Reason)
	first, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	second, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "new-enterprise", Operation: vision})
	require.NoError(t, err)
	require.True(t, first.Profile.GRSaiPublicProductImageProfile())
	require.Equal(t, first.Profile.ClientName, second.Profile.ClientName)
	require.Equal(t, first.Profile.ConnectionID, second.Profile.ConnectionID)
	require.Equal(t, first.Profile.OfficialTariff, second.Profile.OfficialTariff)
	require.True(t, first.TextCapacity.MatchesGRSaiProductImage(first.Profile))
	require.Equal(t, first.TextCapacity, second.TextCapacity)
	require.Equal(t, now.Add(time.Hour).Unix(), first.TextCapacity.ValidUntil)
	require.Equal(t, first.TextPurposeSpendLimits, second.TextPurposeSpendLimits)
	require.NotEqual(t, first.Profile.RoutingPolicyVersion, second.Profile.RoutingPolicyVersion)
	require.Equal(t, "org", qualification.OrganizationID)
	require.Equal(t, credential.PlatformOwner, first.CredentialOwner)
	require.Equal(t, connection, first.Profile.ConnectionID)
	require.Positive(t, first.TextPurposeSpendLimits.MaximumMicropoints)
	require.NotEqual(t, imageRef.ID, first.Profile.ClientName)

	repository.defaultRevision.ID = "replacement-revision"
	replaced, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "new-enterprise", Operation: vision})
	require.NoError(t, err)
	require.NotEqual(t, second.Profile.RoutingPolicyVersion, replaced.Profile.RoutingPolicyVersion)

	repository.defaultRevision.Payload = d.Payload{}
	require.NoError(t, json.Unmarshal([]byte(`{"platformProductImagePlanningDefault":{"enabled":false}}`), &repository.defaultRevision.Payload))
	stopped, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	require.False(t, stopped.Profile.GRSaiPublicProductImageProfile())
}

func TestPlatformBailianProductImagePlanningSharesOnePurposeAndConnectionBoundPrice(t *testing.T) {
	catalog, meta, _ := sharedCatalogImageFixture(t)
	now := catalog.now()
	vision := aicapability.OperationProductImagePlanning
	connection := aicapability.ScopedCommandID("uc-", "product-image-planning-fixture", credential.PlatformOwner, "admin", "bailian")
	catalog.Catalog, _ = NewCatalog(nil)
	price := d.PublishedModelPrice{ID: "bailian-vision-price", Provider: "qwen", Model: aicapability.BailianProductVisionModel,
		PlatformConnectionID: connection, Region: credential.BailianResponsesRegion, ServiceType: "standard-sync",
		Channel: aicapability.BailianProductVisionChannel, Currency: "CNY", UsageVersion: "openai-text-v1",
		Rates:     aicapability.OfficialModelRates{InputText: 800000, CachedInputText: 100000, OutputText: 2700000},
		SourceURL: "https://help.aliyun.com/zh/model-studio/qwen3-8-flash", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)}
	var err error
	meta.prices, err = d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "published-vision", nil, now)
	require.NoError(t, err)
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: credential.BailianResponsesProvider,
		Region: credential.BailianResponsesRegion, Channel: credential.BailianResponsesChannel,
		BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	meta.credential = d.Credential{OrganizationID: m.OrganizationID, ConnectionID: m.ConnectionID, Provider: m.Provider,
		Region: m.Region, Channel: m.Channel, EndpointDigest: m.EndpointDigest, Reference: m.Reference, Enabled: true, KeyPresent: true}
	credentials := &queryCredentials{row: m}
	catalog.Managed = &ManagedDefinitions{Metadata: credentials, Registrations: platformImageRegistrations{registration: credential.Registration{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Template: credential.BailianResponsesTemplate, Name: "Platform fixture",
	}}}
	repository := &visionPlanningRepository{sharedMetadataFixture: meta, defaultRevision: d.Revision{
		ID: "platform-vision-revision", Scope: d.PlatformProductImagePlanningDefaultScope(), SchemaVersion: 1,
		Payload: d.Payload{PlatformProductImagePlanningDefault: &d.PlatformProductImageDefault{
			Enabled: true, ConnectionID: connection, PriceID: price.ID, DeadlineSeconds: 40,
		}},
	}}
	catalog.Platform = &PlatformChannels{Catalog: catalog, Reader: repository}
	reader := SharedTextReader{Service: &d.SharedModelService{Repository: repository, Catalog: catalog}}
	q, err := catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.NoError(t, err, q.Reason)
	first, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	second, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "other-enterprise", Operation: vision})
	require.NoError(t, err)
	require.True(t, first.Profile.BailianProductVisionProfile())
	require.True(t, second.Profile.BailianProductVisionProfile())
	require.Equal(t, credential.PlatformOwner, first.CredentialOwner)
	require.Equal(t, first.Profile.OfficialTariff, second.Profile.OfficialTariff)
	require.Equal(t, first.Profile.CredentialVersion, second.Profile.CredentialVersion)
	require.NotEqual(t, first.Profile.RoutingPolicyVersion, second.Profile.RoutingPolicyVersion)
	require.Empty(t, first.TextCapacity)
	require.False(t, governed.ValidRouteProfile(first.Profile, aicapability.OperationAIWorkbenchChatImages))

	meta.prices.Prices[0].PlatformConnectionID = aicapability.ScopedCommandID("uc-", "wrong-connection", credential.PlatformOwner, "admin", "bailian")
	_, err = catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	meta.prices.Prices[0].PlatformConnectionID = connection
	credentials.row.Reference = "changed-while-qualifying"
	_, err = catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
}

type visionPlanningRepository struct {
	*sharedMetadataFixture
	defaultRevision d.Revision
}

func (r *visionPlanningRepository) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if scope == r.defaultRevision.Scope {
		return r.defaultRevision, nil
	}
	return r.sharedMetadataFixture.Current(ctx, scope)
}
