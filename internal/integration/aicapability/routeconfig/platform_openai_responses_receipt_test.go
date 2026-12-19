package routeconfiguration

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestOpenAIOriginalReceiptRetainsHistoricalResultWithoutCurrentQualification(t *testing.T) {
	fact := aicapability.InvocationRecord{Outcome: aicapability.InvocationSucceeded, UsageKnown: true, PromptTokens: 24, CompletionTokens: 2, TotalTokens: 26,
		FinishedAt: time.Now().Add(-8 * 24 * time.Hour)}
	historical, found, err := renderOpenAITextFact(PlatformOpenAITextProbeView{OriginalReceipt: true}, fact, nil, false)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, historical.OriginalReceipt)
	require.Equal(t, "verified", historical.Status)
	require.Equal(t, "OK", historical.Response)
	require.Nil(t, historical.Offer)
	shared, found, err := renderOpenAITextProbeFact(PlatformOpenAITextProbeView{}, fact, nil)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, "previous-evidence-expired", shared.Reason)
	require.Equal(t, "unavailable", shared.Status)
	require.Empty(t, shared.Response)
}
