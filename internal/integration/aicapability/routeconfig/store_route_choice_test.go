package routeconfiguration

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestBailianStoreRoutePayerRejectsSameConnectionImagePlanning(t *testing.T) {
	platform := credential.PlatformOwner
	connection := aicapability.ScopedCommandID("uc-", "choice-payer-fixture", platform, "admin", "bailian")
	payer := storeRouteChoicePayer{
		connection: connection, account: "fixture-beijing",
		provider: credential.BailianResponsesProvider, channel: credential.BailianResponsesChannel,
	}
	metadata := &ownedImageCatalogFixture{
		row: credential.Registration{OrganizationID: platform, ConnectionID: connection, Template: credential.BailianResponsesTemplate},
		meta: credential.Metadata{OrganizationID: platform, ConnectionID: connection, Account: payer.account,
			Provider: payer.provider, Channel: payer.channel, Enabled: true, KeyPresent: true},
	}
	management, err := credential.NewManagement(metadata, nil, nil)
	require.NoError(t, err)
	repo := &visionPlanningRepository{sharedMetadataFixture: &sharedMetadataFixture{}}
	channels := &PlatformChannels{Reader: repo, Management: management.WithRegistrations(metadata, nil)}

	// The connection has no legacy TextModels publication. The image default
	// is a separate RouteConfig scope with its own current version.
	require.NoError(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer))
	repo.defaultRevision = d.Revision{
		Scope: d.PlatformProductImagePlanningDefaultScope(), ID: "current-vision", SchemaVersion: 1,
		Payload: d.Payload{PlatformProductImagePlanningDefault: &d.PlatformProductImageDefault{
			Enabled: true, ConnectionID: connection, PriceID: "vision-price", DeadlineSeconds: 40,
		}},
	}
	require.ErrorIs(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer), d.ErrNeedsConfiguration)

	repo.defaultRevision.Payload.PlatformProductImagePlanningDefault.ConnectionID =
		aicapability.ScopedCommandID("uc-", "choice-payer-fixture", platform, "admin", "other")
	require.NoError(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer))

	repo.defaultRevision.Payload.PlatformProductImagePlanningDefault = &d.PlatformProductImageDefault{}
	require.NoError(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer))

	repo.defaultRevision.Payload.PlatformProductImagePlanningDefault = nil
	require.ErrorIs(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer), d.ErrUnavailable)
}

type setupAliasFixture struct {
	credential.RegistrationReader
	rows     []credential.Registration
	metadata map[string]credential.Metadata
}

func (f *setupAliasFixture) Registrations(_ context.Context, org string) ([]credential.Registration, error) {
	if org != credential.PlatformOwner {
		return nil, credential.ErrNotFound
	}
	return f.rows, nil
}
func (f *setupAliasFixture) Metadata(_ context.Context, org, id string) (credential.Metadata, error) {
	m, ok := f.metadata[id]
	if !ok || m.OrganizationID != org {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return m, nil
}
func TestBailianSetupAliasDoesNotInterfereWithOriginalPayer(t *testing.T) {
	org := credential.PlatformOwner
	old := aicapability.ScopedCommandID("uc-", "choice-payer-fixture", org, "admin", "legacy")
	other := aicapability.ScopedCommandID("uc-", "choice-payer-fixture", org, "admin", "setup")
	shape := credential.Metadata{OrganizationID: org, Account: "same payer", Provider: credential.BailianResponsesProvider,
		Region: credential.BailianResponsesRegion, BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Enabled: true, KeyPresent: true, Revision: 1}
	m1, m2 := shape, shape
	m1.ConnectionID, m1.Channel = old, credential.BailianResponsesChannel
	m2.ConnectionID, m2.Channel = other, providerpreset.PlatformBailianTextSetup
	f := &setupAliasFixture{
		rows: []credential.Registration{{OrganizationID: org, ConnectionID: old, Template: credential.BailianResponsesTemplate},
			{OrganizationID: org, ConnectionID: other, Template: providerpreset.PlatformBailianTextSetup}},
		metadata: map[string]credential.Metadata{old: m1.WithIdentity(), other: m2.WithIdentity()},
	}
	m, e := credential.NewManagement(f, nil, nil)
	require.NoError(t, e)
	channels := &PlatformChannels{Reader: &visionPlanningRepository{sharedMetadataFixture: &sharedMetadataFixture{}}, Management: m.WithRegistrations(f, nil)}
	payer := storeRouteChoicePayer{connection: old, account: shape.Account, provider: m1.Provider, channel: m1.Channel}
	require.NoError(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer))
	f.rows[1].Template = credential.BailianResponsesTemplate
	m2.Channel = credential.BailianResponsesChannel
	f.metadata[other] = m2.WithIdentity()
	require.ErrorIs(t, channels.verifyStoreRouteChoicePayer(t.Context(), payer), d.ErrUnavailable,
		"still block actual executable aliases on the same account")
}
