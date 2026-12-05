package routeconfiguration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestBailianPurposeLimitsRequireCompleteEvidence(t *testing.T) {
	chat := aicapability.OperationAIWorkbenchChatPlan
	content := aicapability.OperationProductContentDecision
	evidence := BailianTextEvidence{
		StandardResponsesTextEvidence: StandardResponsesTextEvidence{
			ConnectionID:        aicapability.ScopedCommandID("uc-", "fixture", "platform", "actor", "qwen"),
			CredentialReference: "channel-credential-v1:fixture",
			Model:               credential.BailianResponsesModel,
			ServiceTier:         "default",
			Version:             "fixture-v1",
			Purposes:            []aicapability.Operation{chat, content},
			MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048,
		},
		EndpointDigest: strings.Repeat("a", 64),
	}
	for _, test := range []struct {
		name, limits string
		valid        bool
	}{
		{"common limits", "null", true},
		{"all purposes", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, true},
		{"missing purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400}]`, false},
		{"empty purpose set", "[]", false},
		{"duplicate purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2450,"maximumCompletionTokens":400}]`, false},
		{"undeclared purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"aiworkbench_chat_intent","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"above common input cap", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":8193,"maximumCompletionTokens":400},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"above common output cap", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":2049},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"below provider output minimum", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":15},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := evidence
			require.NoError(t, json.Unmarshal([]byte(`{"purposeLimits":`+test.limits+`}`), &row))
			err := ValidateBailianTextEvidence([]BailianTextEvidence{row})
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, d.ErrInvalid)
			}
		})
	}
	evidence.Purposes = []aicapability.Operation{chat, chat}
	require.ErrorIs(t, ValidateBailianTextEvidence([]BailianTextEvidence{evidence}), d.ErrInvalid)
}
