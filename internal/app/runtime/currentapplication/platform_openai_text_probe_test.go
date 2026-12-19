package currentapplication

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type unusedProbeSecretReader struct{ t *testing.T }

func (s unusedProbeSecretReader) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	s.t.Fatal("mounting a historical probe must not read a key")
	return credential.Secret{}, credential.ErrUnavailable
}

func TestPlatformOpenAIProbeMountsHistoricalLedgerWithoutDispatch(t *testing.T) {
	cfg := &Config{ModelRoutePricing: &ModelRoutePricingConfig{}}
	ledger := &aistore.GormInvocationRecorder{}
	opened := 0
	open := func() (*aistore.GormInvocationRecorder, error) { opened++; return ledger, nil }
	probe, err := cfg.buildOpenAIPlatformTextProbe(nil, open)
	require.NoError(t, err)
	require.Nil(t, probe)
	require.Zero(t, opened)

	now := time.Unix(1_700_000_000, 0).UTC()
	const model = "fixed-receipt-model"
	g := &qualified.PlatformOpenAITextProbeGrant{
		Version: "historic-grant", ValidFrom: now, ValidUntil: now.Add(time.Hour), LimitUSDMicros: 100,
		Targets: []qualified.PlatformOpenAITextProbeTarget{{
			ConnectionID: "uc-11111111-1111-8111-8111-111111111111", CredentialRevision: 2,
			Model: model, BoundsProofVersion: "historically-configured", WireSHA: strings.Repeat("a", 64), MaximumInputTokens: 64, MaximumOutputTokens: 32,
			Price: aicapability.OpenAITextProbePrice{Reference: "retained-price", Version: "v1", Model: model, ServiceTier: "default",
				Source: "https://developers.openai.com/api/docs/pricing", ValidFrom: now, ValidUntil: now.Add(time.Hour),
				InputUSDMicros: 1_000_000, OutputUSDMicros: 1_000_000},
		}},
	}
	require.True(t, g.ValidForReceiptRead())
	cfg.ModelRoutePricing.OpenAIPlatformTextProbe = g
	require.False(t, cfg.hasOpenAIPlatformTextProbe())
	for _, tc := range []struct {
		name    string
		secrets credential.SecretReader
	}{
		{"without secret reader", nil}, {"secret reader belongs to other bound services", unusedProbeSecretReader{t}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := opened
			probe, err := cfg.buildOpenAIPlatformTextProbe(tc.secrets, open)
			require.NoError(t, err)
			require.NotNil(t, probe)
			require.Same(t, ledger, probe.Ledger)
			require.Equal(t, *g, probe.Grant)
			require.Nil(t, probe.Secrets)
			require.Nil(t, probe.Transport)
			require.Equal(t, b+1, opened)
		})
	}

	probe, err = cfg.prepareOpenAIPlatformTextProbe(t.Context(), nil, nil)
	require.ErrorContains(t, err, "filtered usage storage")
	require.Nil(t, probe)
	ledgerErr := errors.New("ledger fixture is not prepared")
	probe, err = cfg.buildOpenAIPlatformTextProbe(nil, func() (*aistore.GormInvocationRecorder, error) { return nil, ledgerErr })
	require.ErrorIs(t, err, ledgerErr)
	require.Nil(t, probe)
}
