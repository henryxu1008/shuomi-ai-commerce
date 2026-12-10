package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestPlatformProductImagePlanningUsesExplicitPlatformPublication(t *testing.T) {
	catalog, meta, imageRef := sharedCatalogImageFixture(t)
	now := catalog.now()
	vision := aicapability.OperationProductImagePlanning
	connection := aicapability.ScopedCommandID("uc-", "product-image-planning-fixture", credential.PlatformOwner, "admin", "mini")
	profile := aicapability.ModelProfile{
		ClientName: "configured-vision", ConnectionID: connection, ProviderID: "openai", AdapterKind: "openai-compatible",
		ModelID: aicapability.SingleImageMiniModel, BillingMode: aicapability.ModelPlatformPoints,
		EndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL), CredentialVersion: "configured",
		RoutingPolicyVersion: "configured", AdapterPolicyVersion: aicapability.ChatImageAdapterPolicy,
		PromptVersion: aicapability.ProductImagePlanningPromptVersion, OutputSchemaVersion: aicapability.ProductImagePlanningSchemaVersion,
		UsageMappingVersion: "openai-text-v1", CostPricingVersion: "published", Currency: "CNY",
		InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 1_000_000, MaximumPromptTokens: 45_000,
		MaximumCompletionTokens: 6000, MaximumInputBytes: 3 << 20, MaximumOutputBytes: 32 << 10, DeadlineBound: 40 * time.Second,
	}
	release := d.PlatformChannel{ConnectionID: connection, PriceID: "mini-vision-price", Organizations: []string{"org"}}
	anchor := Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(vision)}, ConnectionID: connection,
		ConnectionProvider: "openai", Manufacturer: "openai", Region: "global", ServiceType: "standard-sync",
		Channel: credential.OfficialOpenAIChannel, PriceID: release.PriceID, ReferenceVersion: "configured",
		BoundEvidenceVersion: "ordered-openai-mini-bound-v1", MaximumCostMicros: 5_000_000, MaximumMicropoints: 88_000_000,
		Text: &governed.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest}}
	catalog.Catalog, _ = NewCatalog([]Definition{anchor})
	require.NotNil(t, catalog.Catalog)
	price := d.PublishedModelPrice{ID: release.PriceID, Provider: "openai", Model: profile.ModelID, Region: "global",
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
	repository := &visionPlanningRepository{sharedMetadataFixture: meta, release: release}
	catalog.Platform = &PlatformChannels{Catalog: catalog, Reader: repository}
	service := &d.SharedModelService{Repository: repository, Catalog: catalog}
	reader := SharedTextReader{Service: service}
	policy, err := reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	require.True(t, policy.Profile.SupportsProductImagePlanningAllocation())
	require.Equal(t, credential.PlatformOwner, policy.CredentialOwner)
	require.EqualValues(t, anchor.MaximumMicropoints, policy.TextPurposeSpendLimits.MaximumMicropoints)
	require.NotEqual(t, imageRef.ID, policy.Profile.ClientName)

	shapeOnly := Definition{Scope: anchor.Scope, Text: anchor.Text, MaximumCostMicros: anchor.MaximumCostMicros}
	_, err = NewCatalog([]Definition{shapeOnly, anchor})
	require.ErrorIs(t, err, d.ErrInvalid)
	_, err = NewCatalog([]Definition{anchor, shapeOnly})
	require.ErrorIs(t, err, d.ErrInvalid)
	previousCatalog := catalog.Catalog
	catalog.Catalog, err = NewCatalog([]Definition{shapeOnly})
	require.NoError(t, err)
	_, err = catalog.QualifyProductImagePlanning(t.Context(), "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	catalog.Catalog = previousCatalog

	repository.release.Organizations = []string{"foreign"}
	policy, err = reader.ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: "org", Operation: vision})
	require.NoError(t, err)
	require.False(t, policy.Profile.SupportsProductImagePlanningAllocation())
}

type visionPlanningRepository struct {
	*sharedMetadataFixture
	release d.PlatformChannel
}

func (r *visionPlanningRepository) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if scope == d.PlatformChannelScope(r.release.ConnectionID) {
		return d.Revision{ID: "platform-publication", Scope: scope, SchemaVersion: 1, Payload: d.Payload{PlatformChannel: &r.release}}, nil
	}
	return r.sharedMetadataFixture.Current(ctx, scope)
}
