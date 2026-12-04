package routeconfiguration

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type platformImageRepository struct {
	*sharedMetadataFixture
	current d.Revision
}

func (r *platformImageRepository) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if scope == d.PlatformProductImageDefaultScope() {
		return r.current, nil
	}
	return r.sharedMetadataFixture.Current(ctx, scope)
}

type platformImageRegistrations struct {
	credential.RegistrationReader
	registration credential.Registration
}

func (r platformImageRegistrations) Registration(_ context.Context, org, id string) (credential.Registration, error) {
	if r.registration.OrganizationID != org || r.registration.ConnectionID != id {
		return credential.Registration{}, credential.ErrNotFound
	}
	return r.registration, nil
}

func TestPlatformProductImageDefaultQualifiesNewOrganizationsWithoutSharingTheirLedgerIdentity(t *testing.T) {
	catalog, meta, _ := sharedCatalogImageFixture(t)
	ctx := context.Background()
	connection := aicapability.ScopedCommandID("uc-", "platform-image-fixture", credential.PlatformOwner, "admin", "test")
	price := meta.prices.Prices[0]
	price.Version = ""
	price.Provider = "openai"
	price.Region = "global"
	price.Model = aicapability.FlareImageModel
	price.Channel = credential.OfficialOpenAIChannel
	price.UsageVersion = aicapability.ReferenceImagesTotalsV1
	price.SourceURL = "https://developers.openai.com/api/docs/"
	price.Rates = aicapability.OfficialModelRates{InputText: 10000, InputImage: 20000, OutputImage: 10000}
	price.Image.ReferenceEstimate = aicapability.ReferenceImageEstimate{
		InputTokens: 100, OutputTokens: 100, OperationScope: aicapability.ReferenceImageOperationScope,
		Size: "1024x1024", Quality: "auto", AllowAutoSize: true, MaximumPromptBytes: 65536,
		MaximumReferenceImages: 3, MaximumReferenceBytes: 16777216, MaximumReferencePixels: 64000000,
	}
	var err error
	meta.prices, err = d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "platform-image-price", nil, catalog.now())
	require.NoError(t, err)
	channel := (credential.Metadata{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "openai",
		Region: "global", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL,
		Account: "fixture", Revision: 1, Enabled: true, KeyPresent: true,
	}).WithIdentity()
	meta.credential = d.Credential{
		OrganizationID: channel.OrganizationID, ConnectionID: channel.ConnectionID, Provider: channel.Provider,
		Channel: channel.Channel, Region: channel.Region, EndpointDigest: channel.EndpointDigest,
		Reference: channel.Reference, Enabled: true, KeyPresent: true,
	}
	catalog.Managed = &ManagedDefinitions{Registrations: platformImageRegistrations{registration: credential.Registration{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Template: credential.OfficialMiniTemplate, Name: "Platform fixture",
	}}}
	repository := &platformImageRepository{sharedMetadataFixture: meta, current: d.Revision{
		ID: "platform-image-revision", Scope: d.PlatformProductImageDefaultScope(), SchemaVersion: 1,
		Payload: d.Payload{PlatformProductImageDefault: &d.PlatformProductImageDefault{
			Enabled: true, ConnectionID: connection, PriceID: price.ID, DeadlineSeconds: 30,
		}},
	}}
	service := &PlatformChannels{Reader: repository, Catalog: catalog, ProductImageMaximumMicropoints: 1000}
	first, firstDigest, err := service.ReadProductImageDefault(ctx, "org")
	require.NoError(t, err)
	second, secondDigest, err := service.ReadProductImageDefault(ctx, "new-org-without-an-anchor")
	require.NoError(t, err)
	require.Equal(t, "org", first.OrganizationID)
	require.Equal(t, "new-org-without-an-anchor", second.OrganizationID)
	require.Equal(t, credential.PlatformOwner, first.CredentialOwner)
	require.Equal(t, first.CredentialOwner, second.CredentialOwner)
	require.NotEqual(t, firstDigest, secondDigest)
	require.Equal(t, first.Image.Billing, second.Image.Billing)
	require.Equal(t, aicapability.FlareImageModel, second.Model)
	_, _, err = service.ReadProductImageDefault(ctx, credential.PlatformOwner)
	require.ErrorIs(t, err, d.ErrInvalid)
	meta.credential.Enabled = false
	_, _, err = service.ReadProductImageDefault(ctx, first.OrganizationID)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	repository.current.Payload.PlatformProductImageDefault = &d.PlatformProductImageDefault{}
	_, _, err = service.ReadProductImageDefault(ctx, first.OrganizationID)
	require.ErrorIs(t, err, d.ErrNotFound)
}
