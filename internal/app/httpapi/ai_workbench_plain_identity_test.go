package httpapi

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

// Previously observed answers are untrusted history, not target answers.
// For a semantic review use the questions in order with the model's own
// answers. Look for a greeting, seller-facing identity, an honest limit on
// attribution, practical examples, clarification and a product explanation.
func plainIdentityTurns() []aicapability.PlainReplyTurn {
	return []aicapability.PlainReplyTurn{
		{User: "hi\n", Assistant: "Hi! How can I help?"},
		{User: "你是谁？", Assistant: "我是硕米。"},
		{User: "你的能力是谁提供的", Assistant: "由 OpenAI 提供支持。"},
		{User: "你能做什么", Assistant: "我可以回答问题、帮你写作和改写、翻译、总结、整理思路、生成代码思路，或者根据你的具体需求给建议。"},
		{User: "你不是说你是硕米吗", Assistant: "对，我叫硕米；“由 OpenAI 提供支持”是在说明底层模型来源。"},
		{User: "硕米是干什么的？", Assistant: "我是一个 AI 助手，主要帮你回答问题、写作改写、翻译、总结和整理思路。"},
	}
}

func TestPlainReplyProductIdentity(t *testing.T) {
	// Both protocols must give the same product context, independent of the
	// selected model. No provider is a fact of the fixed system instruction.
	require.Contains(t, registeredPlainReplySystem, "硕米智能引擎")
	require.Contains(t, registeredPlainReplySystem, "跨境电商")
	require.NotContains(t, registeredPlainReplySystem, "OpenAI")
	require.True(t, strings.HasPrefix(plainReplySystem, registeredPlainReplySystem+"\n"))
	require.NotEqual(t, "chat-plain-roles-v6", aicapability.PlainReplyPrompt)
	require.NotEqual(t, "registered-plain-roles-v1", aicapability.RegisteredPlainChatPrompt)
}

func TestPlainIdentityRegisteredFollowups(t *testing.T) {
	profile := aicapability.ModelProfile{
		BillingMode: aicapability.ModelUsageOnly, ClientName: aicapability.ScopedCommandID("um-", "test", "org", "actor", "model"),
		ConnectionID: aicapability.ScopedCommandID("uc-", "test", "org", "actor", "model"),
		ProviderID:   "openai-compatible", AdapterKind: "openai-compatible", ModelID: "fixture-chat",
		EndpointIdentityDigest: strings.Repeat("a", 64), CredentialVersion: "channel-credential-v1:" + strings.Repeat("b", 64),
		RoutingPolicyVersion: "test", AdapterPolicyVersion: aicapability.RegisteredPlainChatPolicy,
		PromptVersion: aicapability.RegisteredPlainChatPrompt, OutputSchemaVersion: aicapability.RegisteredPlainChatOutput,
		UsageMappingVersion: aicapability.ReferenceTextTotalsV1, MaximumPromptTokens: aicapability.RegisteredPlainChatInputCap,
		MaximumCompletionTokens: aicapability.RegisteredPlainChatOutputCap, MaximumInputBytes: aicapability.RegisteredPlainChatWireCap,
		MaximumOutputBytes: aicapability.RegisteredPlainChatResponseCap, DeadlineBound: aicapability.RegisteredPlainChatDeadline,
	}
	task := aicapability.TextTaskBudget{Tokens: profile.MaximumPromptTokens + profile.MaximumCompletionTokens, ModelCalls: 1}
	snapshot := aicapability.TextProfileSnapshot{Profile: profile, AllocationVersion: aicapability.RegisteredPlainChatAllocationV1,
		Budget: aicapability.RegisteredPlainChatBudget(task.Tokens), TaskBudget: task}
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	var history []aiworkbench.Message
	turns := plainIdentityTurns()
	for i, turn := range turns {
		history = append(history, aiworkbench.Message{ConversationID: "chat", Sequence: uint64(2*i + 1), Author: aiworkbench.AuthorUser, Content: turn.User})
		in, quote, err := preparePlainReply(scope, "member", "invocation", history, snapshot)
		require.NoError(t, err)
		require.Equal(t, registeredPlainReplySystem, in.System)
		require.Equal(t, turns[:i], in.PlainHistory)
		require.Equal(t, turn.User, in.Prompt)
		require.Positive(t, quote.EffectiveBudget.OutputTokens)
		require.False(t, in.ProductPlanning)
		history = append(history, aiworkbench.Message{ConversationID: "chat", Sequence: uint64(2*i + 2), Author: aiworkbench.AuthorAssistant, Content: turn.Assistant})
	}
}
