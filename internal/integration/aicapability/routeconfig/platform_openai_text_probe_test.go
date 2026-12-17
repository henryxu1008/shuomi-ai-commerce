package routeconfiguration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestOpenAIProbeGrantCannotSelfCertifyInput(t *testing.T) {
	const model = "fixture-probe-output-A"
	wire, ok := governed.NewOpenAITextProbeWire(model, 32)
	require.True(t, ok)
	now := time.Now().UTC()
	grant := PlatformOpenAITextProbeGrant{
		Version: "fixture-policy", ValidFrom: now, ValidUntil: now.Add(time.Hour), LimitUSDMicros: 600,
		Targets: []PlatformOpenAITextProbeTarget{{
			ConnectionID: "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa", CredentialRevision: 1, Model: model, WireSHA: wire.Digest(),
			BoundsProofVersion: "synthetic-wire-bound-v1", MaximumOutputTokens: 32,
			Price: aicapability.OpenAITextProbePrice{Reference: "reference", Version: "v1", Model: model, ServiceTier: "default",
				Source: "https://developers.openai.com/api/docs/pricing", ValidFrom: now, ValidUntil: now.Add(time.Hour),
				InputUSDMicros: 1_000_000, OutputUSDMicros: 2_000_000},
		}},
	}
	// Even the exact fixture claim cannot create the server-side evidence from JSON.
	for _, input := range []int{1, 64, 128} {
		grant.Targets[0].MaximumInputTokens = input
		payload, err := json.Marshal(grant)
		require.NoError(t, err)
		var parsed PlatformOpenAITextProbeGrant
		require.NoError(t, json.Unmarshal(payload, &parsed))
		require.True(t, parsed.ValidForReceiptRead())
		require.False(t, parsed.Validate())
	}
}

func TestOpenAIProbeQuoteExpiryUsesEarliestApproval(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	early, later, last := now.Add(time.Hour), now.Add(2*time.Hour), now.Add(3*time.Hour)
	for _, tt := range [][3]time.Time{
		{early, later, last},
		{last, early, later},
		{later, last, early},
		{early, early, early},
	} {
		require.Equal(t, early, openAIProbeQuoteExpiry(tt[0], tt[1], tt[2]))
	}
}
