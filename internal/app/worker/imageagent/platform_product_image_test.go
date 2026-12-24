package imageagentworker

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

type productImageDefaultFixture struct {
	d.SharedCategoryReader
	qualification d.ModelQualification
	digest        string
}

func (f productImageDefaultFixture) ReadProductImageDefault(_ context.Context, org string) (d.ModelQualification, string, error) {
	q := f.qualification
	q.OrganizationID = org
	return q, f.digest, nil
}

type platformImageSecretFixture struct {
	secret credential.Secret
	reads  []string
}

type platformImageStopFixture struct{ stopped bool }

func (f *platformImageStopFixture) PlatformProductImageDispatchStopped(context.Context, imageagent.GenerationIntent) (bool, error) {
	return f.stopped, nil
}

func (f *platformImageSecretFixture) Resolve(_ context.Context, org, connection, reference string) (credential.Secret, error) {
	f.reads = append(f.reads, org)
	metadata := f.secret.Metadata
	if metadata.OrganizationID != org || metadata.ConnectionID != connection || metadata.Reference != reference {
		return credential.Secret{}, credential.ErrChanged
	}
	return f.secret, nil
}

func TestPlatformProductImageResolvesOnlyTheTrustedPlatformCredential(t *testing.T) {
	ctx := aiidentity.WithIdentity(syntheticGenerationContext(), aiidentity.Identity{TenantID: "org-1", UserID: "actor"})
	connection := aicapability.ScopedCommandID("uc-", "platform-image-fixture", credential.PlatformOwner, "admin", "test")
	m := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: "openai",
		Channel: credential.OfficialOpenAIChannel, Region: "global", Account: "fixture", BaseURL: credential.OfficialOpenAIBaseURL,
		Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	secrets := &platformImageSecretFixture{secret: credential.Secret{Metadata: m, APIKey: "synthetic-only"}}
	billing := flareWorkerBilling()
	reader := productImageDefaultFixture{digest: "frozen-platform-default", qualification: d.ModelQualification{
		Ready: true, CredentialOwner: credential.PlatformOwner, Category: d.ModelCategoryImage, Price: billing.OfficialTariff,
		Reference: d.ModelBindingReference{ID: d.PlatformProductImageDefaultBinding, Version: "published"},
		Image: &d.ImageProfile{ConnectionID: connection, Provider: "openai", Model: aicapability.FlareImageModel,
			Protocol: aicapability.FlareImageProtocol, EndpointDigest: m.EndpointDigest, CredentialReference: m.Reference,
			DeadlineSeconds: int64(time.Minute / time.Second), PriceVersion: billing.OfficialTariff.PriceVersion, Points: 300, Billing: billing},
	}}
	stop := &platformImageStopFixture{}
	factory := generationProviderFactory{current: reader, credentials: organizationCredentialAdmission{resolver: secrets}, platformStop: stop,
		price: config.ImageAgentGenerationConfig{Enabled: true, UnitVersion: aicapability.AIPointMicrounitV1, MaximumMicropoints: 300, PlatformDefaultProductImage: true}}
	selection := imageagent.ImageRouteSelection{BindingID: d.PlatformProductImageDefaultBinding, RevisionID: reader.digest}
	quotedConfig, quote, err := factory.resolve(ctx, &selection)
	require.NoError(t, err)
	require.Empty(t, quotedConfig.APIKey)
	require.Empty(t, secrets.reads)
	require.True(t, quote.ImageQuote().UsesPlatformProductImageDefault())
	require.False(t, quote.ImageQuote().UsesProviderUsage())
	wrong := selection
	wrong.RevisionID = "stale"
	_, _, err = factory.resolveForSend(ctx, &wrong)
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Empty(t, secrets.reads)
	factory.profile = synchronousEditProfile{}
	_, err = factory.prepare(ctx, imageagent.SlotExecutionInput{TargetPlatform: "shein", ImageSet: &imageagent.ImageSetPlan{Route: &selection}},
		func(context.Context, imageagent.GenerationSuccess) error { return nil })
	require.ErrorIs(t, err, imageagent.ErrImageRouteChanged)
	require.Empty(t, secrets.reads)
	owned := imageagent.SlotExecutionInput{TargetPlatform: "product", ImageSet: &imageagent.ImageSetPlan{
		Route: &selection, Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceOwnProduct, OwnProduct: true},
		Target: imageagent.ImageTarget{Platform: "product"},
	}}
	require.False(t, platformProductImagePurpose(owned, &selection))
	owned.ImageSet.Autonomous = &imageagent.AutonomousImageGrant{}
	require.True(t, platformProductImagePurpose(owned, &selection))
	config, send, err := factory.resolveForSend(ctx, &selection)
	require.NoError(t, err)
	require.Equal(t, quote, send)
	require.Equal(t, "synthetic-only", config.APIKey)
	require.Equal(t, []string{credential.PlatformOwner}, secrets.reads)
	stop.stopped = true
	_, _, err = factory.resolve(ctx, &selection)
	require.ErrorIs(t, err, imageagent.ErrReferenceImageBindingStopped)
	_, _, err = factory.resolveForSend(ctx, &selection)
	require.ErrorIs(t, err, imageagent.ErrReferenceImageBindingStopped)
	require.Equal(t, []string{credential.PlatformOwner}, secrets.reads)
}
