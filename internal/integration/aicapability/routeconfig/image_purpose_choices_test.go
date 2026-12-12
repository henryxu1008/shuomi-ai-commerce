package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type imagePurposeReadFixture map[d.Scope]d.Revision

func (f imagePurposeReadFixture) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	if revision, ok := f[scope]; ok {
		return revision, nil
	}
	return d.Revision{}, d.ErrNotFound
}

type imagePurposeChannelsFixture struct {
	credential.RegistrationReader
	rows map[string]credential.Metadata
}

func (f imagePurposeChannelsFixture) Registration(_ context.Context, org, id string) (credential.Registration, error) {
	row, ok := f.rows[id]
	if !ok || row.OrganizationID != org {
		return credential.Registration{}, credential.ErrNotFound
	}
	template := credential.PlatformGRSaiImageTemplate
	if row.Provider == credential.BailianResponsesProvider {
		template = credential.BailianResponsesTemplate
	}
	return credential.Registration{OrganizationID: org, ConnectionID: id, Template: template, Name: row.Provider}, nil
}

func (f imagePurposeChannelsFixture) Metadata(_ context.Context, org, id string) (credential.Metadata, error) {
	row, ok := f.rows[id]
	if !ok || row.OrganizationID != org {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return row, nil
}

func TestImagePurposePairRequiresExplicitTenantAccessAndExactPublishedPrices(t *testing.T) {
	ctx := t.Context()
	catalog, metadata, _ := sharedCatalogImageFixture(t)
	catalog.Catalog, _ = NewCatalog(nil)
	now := catalog.now()
	owner := credential.PlatformOwner
	visionID := aicapability.ScopedCommandID("uc-", "purpose-fixture", owner, "actor", "vision")
	fillID := aicapability.ScopedCommandID("uc-", "purpose-fixture", owner, "actor", "fill")
	vision := (credential.Metadata{OrganizationID: owner, ConnectionID: visionID, Provider: credential.BailianResponsesProvider,
		Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion,
		BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Account: "vision", Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	fill := (credential.Metadata{OrganizationID: owner, ConnectionID: fillID, Provider: "grsai", Channel: aicapability.GRSaiPlatformImageChannel,
		Region: "cn", BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Account: "fill", Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	channels := imagePurposeChannelsFixture{rows: map[string]credential.Metadata{visionID: vision, fillID: fill}}
	catalog.Managed = &ManagedDefinitions{Metadata: channels, Registrations: channels}
	metadata.credential = d.Credential{OrganizationID: vision.OrganizationID, ConnectionID: vision.ConnectionID, Provider: vision.Provider,
		Channel: vision.Channel, Region: vision.Region, EndpointDigest: vision.EndpointDigest, Reference: vision.Reference, Enabled: true, KeyPresent: true}
	prices := []d.PublishedModelPrice{
		{ID: "vision", Provider: "qwen", Model: aicapability.BailianProductVisionModel, PlatformConnectionID: visionID, Region: credential.BailianResponsesRegion,
			ServiceType: "standard-sync", Channel: aicapability.BailianProductVisionChannel, Currency: "CNY", UsageVersion: "openai-text-v1",
			Rates:     aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000},
			SourceURL: "https://help.aliyun.com/zh/model-studio/qwen3-8-flash", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)},
		{ID: "fill", Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel, PlatformConnectionID: fillID, Region: "cn",
			ServiceType: "image-async", Channel: aicapability.GRSaiPlatformImageChannel, Currency: "CNY", UsageVersion: aicapability.GRSaiImageCountV1,
			Image: &d.OfficialImagePriceScope{Width: 1024, Height: 1024, Quality: "auto"}, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000},
			SourceURL: "https://grsai.ai/models", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour)},
	}
	var err error
	metadata.prices, err = d.FreezePlatformPrices(d.PlatformPricesInput{Prices: prices}, "shared-prices", nil, now)
	require.NoError(t, err)
	visionScope, fillScope := d.PlatformProductImagePlanningDefaultScope(), d.PlatformGRSaiProductImageScope()
	repo := imagePurposeReadFixture{
		visionScope: {ID: "vision-v1", Scope: visionScope, SchemaVersion: 1, Payload: d.Payload{PlatformProductImagePlanningDefault: &d.PlatformProductImageDefault{Enabled: true, ConnectionID: visionID, PriceID: "vision", DeadlineSeconds: 40}}},
		fillScope:   {ID: "fill-v1", Scope: fillScope, SchemaVersion: 1, Payload: d.Payload{PlatformGRSaiProductImage: &d.PlatformProductImageDefault{Enabled: true, ConnectionID: fillID, PriceID: "fill", DeadlineSeconds: 120}}},
	}
	catalog.Platform = &PlatformChannels{Catalog: catalog, Reader: repo, PlatformGRSaiImageRegistration: true, ProductImageMaximumMicropoints: 20_000_000}
	_, err = catalog.QualifiedImagePurposePair(ctx, "org-a")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "public defaults are not authorization to make an explicit choice")
	catalog.ImagePurposeAccess = func(_ context.Context, org string, vision, fill d.ModelBindingReference) error {
		if org != "org-a" || vision.Version != "vision-v1" || fill.Version != "fill-v1" {
			return d.ErrNeedsConfiguration
		}
		return nil
	}

	pair, err := catalog.QualifiedImagePurposePair(ctx, "org-a")
	require.NoError(t, err)
	require.True(t, pair.Planning.Text.BailianProductVisionProfile())
	require.Equal(t, visionID, pair.Planning.Text.ConnectionID)
	require.Equal(t, fillID, pair.SingleFill.Image.ConnectionID)
	_, err = catalog.QualifiedImagePurposePair(ctx, "org-b")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	// An unrelated platform connection cannot supply the same visual price.
	metadata.prices.Prices[0].PlatformConnectionID = fillID
	_, err = catalog.QualifiedImagePurposePair(ctx, "org-a")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
}
