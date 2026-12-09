package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func chatImageQuoteInput(t *testing.T) TextInputIdentity {
	t.Helper()
	in := singleImageQuoteInput(t, nil)
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	wire["AgentRunID"] = ""
	wire["Operation"] = "aiworkbench_chat_image_question"
	wire["Profile"].(map[string]any)["AdapterPolicyVersion"] = "openai-mini-chat-vision-v1"
	wire["Profile"].(map[string]any)["MaximumInputBytes"] = 3 << 20
	wire["Profile"].(map[string]any)["MaximumPromptTokens"] = 30000
	second := map[string]any{"SelectionDigest": strings.Repeat("c", 64), "ContentSHA256": strings.Repeat("d", 64), "MediaType": "image/jpeg", "ByteLength": 512, "Width": 128, "Height": 64}
	wire["Images"] = []any{wire["Image"], second}
	delete(wire, "Image")
	raw, err = json.Marshal(wire)
	require.NoError(t, err)
	var group TextInputIdentity
	require.NoError(t, json.Unmarshal(raw, &group))
	return group
}

func TestChatImageQuoteBindsOrderAndReservesWholeGroup(t *testing.T) {
	in := chatImageQuoteInput(t)
	q, err := QuoteText(in)
	require.NoError(t, err)
	require.Greater(t, q.MaximumTokens-in.Profile.MaximumCompletionTokens, 2*SingleImagePromptTokenBound)

	in.Images[0], in.Images[1] = in.Images[1], in.Images[0]
	reordered, err := QuoteText(in)
	require.NoError(t, err)
	require.NotEqual(t, q.InputHash, reordered.InputHash)
	require.Equal(t, q.MaximumTokens, reordered.MaximumTokens)

	in.Profile.MaximumPromptTokens = q.MaximumTokens - in.Profile.MaximumCompletionTokens - 1
	_, err = QuoteText(in)
	require.ErrorIs(t, err, ErrTextInputLimit)
}

func TestChatImageQuoteRejectsPartialAdmission(t *testing.T) {
	for _, change := range []func(*TextInputIdentity){
		func(in *TextInputIdentity) { in.Operation = OperationProductImageAnalysis },
		func(in *TextInputIdentity) { in.Images = nil },
		func(in *TextInputIdentity) { in.Image = &in.Images[0] },
		func(in *TextInputIdentity) { in.AgentRunID = "foreign-product-run" },
		func(in *TextInputIdentity) { in.Profile.AdapterPolicyVersion = SingleImageMiniAdapterPolicy },
		func(in *TextInputIdentity) {
			in.Images = append(in.Images, in.Images...)
			in.Images = append(in.Images, in.Images[0])
		},
		func(in *TextInputIdentity) {
			in.Images = append(in.Images, in.Images[0])
			for i := range in.Images {
				in.Images[i].ByteLength = MaximumSingleImageBytes
			}
		},
	} {
		in := chatImageQuoteInput(t)
		change(&in)
		_, err := QuoteText(in)
		require.Error(t, err)
	}
}

func TestChatImagesQuoteFitsAuthorizedAnswerAndWireIndependently(t *testing.T) {
	in := chatImageQuoteInput(t)
	in.Profile.PromptVersion, in.Profile.OutputSchemaVersion = ChatImagePromptVersion, ChatImageAnswerVersion
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	in.Profile.EndpointIdentityDigest = hex.EncodeToString(endpoint[:])
	in.Images[0].ByteLength = 28000
	original, err := QuoteText(in)
	require.NoError(t, err)
	inputTokens := original.MaximumTokens - in.Profile.MaximumCompletionTokens
	const output = int64(3)
	require.Greater(t, in.Profile.MaximumCompletionTokens, output)
	cost, err := in.Profile.CostFor(inputTokens, output)
	require.NoError(t, err)
	points, err := in.Profile.OfficialTariff.ReserveTextMicropoints(inputTokens, output)
	require.NoError(t, err)
	in.TaskBudget = TextTaskBudget{Tokens: inputTokens + output, CostMicros: cost, ModelCalls: 1, Currency: in.Profile.Currency}
	in.Budget = TextBudgetRequest{AllocationVersion: ChatImageAllocationV1, TokensRemaining: in.TaskBudget.Tokens,
		CostMicrosRemaining: cost, PointsRemaining: points, ModelCallsRemaining: 1}
	quote, err := QuoteText(in)
	require.NoError(t, err)
	require.Equal(t, output, quote.EffectiveBudget.OutputTokens)
	require.Equal(t, inputTokens, quote.EffectiveBudget.BillableInputTokens)
	require.Greater(t, quote.EffectiveBudget.WireBytes, int64(in.Images[0].ByteLength))
}
