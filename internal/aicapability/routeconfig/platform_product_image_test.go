package routeconfig

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestPlatformProductImageDefaultUsesOnlyThePlatformScope(t *testing.T) {
	scope := PlatformProductImageDefaultScope()
	require.True(t, scope.Valid())
	require.Equal(t, credential.PlatformOwner, scope.OrganizationID)
	require.False(t, (Scope{OrganizationID: "enterprise-a", Capability: scope.Capability}).Valid())
	require.False(t, (Scope{OrganizationID: credential.PlatformOwner, Capability: ImageCapability}).Valid())
	selection := PlatformProductImageDefault{
		Enabled: true, ConnectionID: aicapability.ScopedCommandID("uc-", "platform-image-fixture", credential.PlatformOwner, "admin", "test"), PriceID: "platform-flare", DeadlineSeconds: 300,
	}
	require.NoError(t, selection.Validate())
	require.NoError(t, (PlatformProductImageDefault{}).Validate())
	selection.Enabled = false
	require.ErrorIs(t, selection.Validate(), ErrInvalid)
	selection.Enabled = true
	selection.PriceID = ""
	require.ErrorIs(t, selection.Validate(), ErrInvalid)
}
