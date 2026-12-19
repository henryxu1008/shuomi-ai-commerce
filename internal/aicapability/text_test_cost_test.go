package aicapability

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTextTestCost(t *testing.T) {
	for _, tc := range []struct{ in, out, cached, rate, output, cacheRate, want int64 }{
		{128, 32, 0, 750_000, 4_500_000, 75_000, 240},
		{100, 10, 50, 750_000, 4_500_000, 75_000, 87},
		{2, 1, 1, 1, 1, 1, 1},
		{4096, 42, 0, 1_000_000, 2_000_000, 0, 4180},
	} {
		cost, ok := TextTestCost(tc.in, tc.out, tc.cached, tc.rate, tc.output, tc.cacheRate)
		require.True(t, ok)
		require.Equal(t, tc.want, cost)
	}
	for _, tc := range [][6]int64{{-1, 1, 0, 1, 1, 0}, {1, -1, 0, 1, 1, 0}, {1, 1, -1, 1, 1, 1}, {1, 1, 2, 1, 1, 1}, {1, 1, 0, 0, 1, 0}, {1, 1, 0, 1, 0, 0}, {1, 1, 0, 1, 1, -1}, {1, 1, 0, 1, 1, 2}, {math.MaxInt64, math.MaxInt64, 0, 1_000_000, 1_000_000, 1}} {
		_, ok := TextTestCost(tc[0], tc[1], tc[2], tc[3], tc[4], tc[5])
		require.False(t, ok)
	}
}
func TestTextTestIdentity(t *testing.T) {
	require.EqualValues(t, 10_000, TextTestLimit("openai", "new-model"))
	require.EqualValues(t, 240, TextTestLimit("openai", OpenAIFixedMiniDiagnosticModel))
	require.EqualValues(t, 240, TextTestLimit("openai", "gpt-5.4-mini"))
	require.EqualValues(t, 240, TextTestLimit("openai", "GPT-5.4-MINI-2027-01-02"))
	require.EqualValues(t, 70_000, TextTestLimit("bailian", "new-model"))
	require.Zero(t, TextTestLimit("other", "new-model"))
	require.Equal(t, OpenAITextProbeAccount, TextTestAccount("openai"))
	require.NotEmpty(t, TextTestAccount("bailian"))
	require.Empty(t, TextTestAccount("unknown"))
	require.NotEqual(t, TextTestInvocationID("first"), TextTestInvocationID("second"))
	require.NotEqual(t, OpenAITextProbeVersion, TextTestVersion)
	require.NotNil(t, PlatformVerificationEvidence{TextTest: &TextTestEvidence{}}.TextTest)
}
