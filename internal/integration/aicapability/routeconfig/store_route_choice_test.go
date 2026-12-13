package routeconfiguration

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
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
