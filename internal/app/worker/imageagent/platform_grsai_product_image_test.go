package imageagentworker

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/shared/aiidentity"
	"github.com/stretchr/testify/require"
)

type platformGRSaiQualificationFixture struct {
	d.SharedCategoryReader
	qualification d.ModelQualification
}

func (f platformGRSaiQualificationFixture) ReadPlatformGRSaiProductImage(_ context.Context, org string) (d.ModelQualification, string, error) {
	q := f.qualification
	q.OrganizationID = org
	return q, q.ProfileVersion, nil
}

func TestPlatformGRSaiQuoteAndSendKeepThePlatformCredentialSeparate(t *testing.T) {
	ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
	connection := aicapability.ScopedCommandID("uc-", "platform-image-fixture", credential.PlatformOwner, "admin", "grsai")
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "grsai", Channel: aicapability.GRSaiPlatformImageChannel,
		Region: "cn", Account: "fixture", BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	secrets := &platformImageSecretFixture{secret: credential.Secret{Metadata: m, APIKey: "synthetic-only"}}
	const model = aicapability.GRSaiFlareProductImageModel
	const price = "grsai-price-fixture"
	const revision = "grsai-option-fixture"
	billing := imageagent.ImageBilling{
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, Model: model, Channel: aicapability.GRSaiPlatformImageChannel,
			Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, FXVersion: "cny", PriceVersion: price,
			UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}},
		UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1},
		BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
	}
	reader := platformGRSaiQualificationFixture{qualification: d.ModelQualification{Ready: true, CredentialOwner: credential.PlatformOwner,
		Category: d.ModelCategoryImage, Price: billing.OfficialTariff, ProfileVersion: revision,
		Reference: d.ModelBindingReference{ID: d.PlatformGRSaiProductImageBinding, Version: "published"},
		Image: &d.ImageProfile{ConnectionID: connection, Provider: "grsai", Model: model, Protocol: aicapability.GRSaiProductImageProtocol,
			EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference, ConfigurationVersion: revision,
			DeadlineSeconds: 30, PriceVersion: price, Points: 13_000_000, Billing: billing},
	}}
	factory := generationProviderFactory{current: reader, credentials: organizationCredentialAdmission{resolver: secrets},
		price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 15_000_000, PlatformDefaultProductImage: true}}
	selection := imageagent.ImageRouteSelection{BindingID: d.PlatformGRSaiProductImageBinding, RevisionID: revision}
	cfg, quote, err := factory.resolve(ctx, &selection)
	require.NoError(t, err)
	require.Empty(t, cfg.APIKey)
	require.Empty(t, secrets.reads)
	require.True(t, quote.ImageQuote().UsesPlatformGRSaiProductImage())
	require.EqualValues(t, 13_000_000, quote.Points)
	require.Equal(t, 3, quote.ImageQuote().ProductImageReferenceLimit())
	opaque := selection
	opaque.RevisionID = "stale"
	_, _, err = factory.resolveForSend(ctx, &opaque)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Empty(t, secrets.reads)
	cfg, original, err := factory.resolveForSend(ctx, &selection)
	require.NoError(t, err)
	require.Equal(t, "synthetic-only", cfg.APIKey)
	require.Equal(t, quote, original)
	require.Equal(t, []string{credential.PlatformOwner}, secrets.reads)
	secrets.secret.Metadata.Channel = credential.GRSaiImageChannel
	_, _, err = factory.resolveForSend(ctx, &selection)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
}
