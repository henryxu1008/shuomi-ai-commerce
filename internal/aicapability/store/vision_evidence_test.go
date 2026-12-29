package store

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestVisionLedgerNativeBudgetAndCount(t *testing.T) {
	for _, rate := range []struct{ input, output, ceiling int64 }{{750_000, 4_500_000, 4096}, {10_000_000, 50_000_000, 840}} {
		f := textTestFixture()
		f.ModelID = "future-vision"
		f.MaximumPromptTokens = rate.ceiling
		p := f.PlatformVerification
		q := p.TextTest
		q.Ability, q.VisionSnapshot = "vision", f.ModelID
		q.InputMicros, q.OutputMicros = rate.input, rate.output
		validate := func() error {
			var ok bool
			q.WorstMicros, ok = ai.TextTestCost(f.MaximumPromptTokens, f.MaximumCompletionTokens, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
			require.True(t, ok)
			return validatePlatformProbeUsage(f)
		}
		require.NoError(t, validate())
		for _, delta := range []int64{-1, 1} {
			f.MaximumPromptTokens = rate.ceiling + delta
			require.Error(t, validate())
		}
		f.MaximumPromptTokens = rate.ceiling
		q.InputCount = rate.ceiling + 1
		require.Error(t, validate())
		q.InputCount = rate.ceiling
		require.NoError(t, validate())
		q.InputCount = 0
		p.Sent = true
		f.ErrorCode = "probe_unknown"
		require.Error(t, validate())
		p.Sent = false
		f.Outcome = ai.InvocationFailed
		f.FinishedAt = f.StartedAt.Add(time.Second)
		for _, reason := range []string{"input-count-unknown", "input-count-exceeded"} {
			f.ErrorCode = reason
			require.NoError(t, validate())
		}
	}
}
