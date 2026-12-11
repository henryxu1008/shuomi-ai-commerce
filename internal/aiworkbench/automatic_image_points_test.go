package aiworkbench

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBalanceImageAuthorizationHasNoClientAmount(t *testing.T) {
	var consent AutonomousImageConsent
	require.NoError(t, json.Unmarshal([]byte(`{"useAvailablePoints":true}`), &consent))
	require.True(t, consent.Valid(), "an automatic authorization must not require a user-entered amount")
	var mixed AutonomousImageConsent
	require.NoError(t, json.Unmarshal([]byte(`{"useAvailablePoints":true,"maximumMicropoints":"1000"}`), &mixed))
	require.False(t, mixed.Valid())
	require.True(t, (AutonomousImageConsent{MaximumMicropoints: 1000}).Valid())
}
