package aicapability

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRegisteredPlainChatQuoteDoesNotRequireAPredefinedModel(t *testing.T) {
	profile := ModelProfile{
		BillingMode: ModelUsageOnly, ClientName: ScopedCommandID("um-", "test-profile", "org", "actor", "model"), ProviderID: "openai-compatible", AdapterKind: "openai-compatible", ModelID: "fixture-registry/model-made-at-runtime:3.14",
		ConnectionID: ScopedCommandID("uc-", "test-connection", "org", "actor", "model"), EndpointIdentityDigest: strings.Repeat("a", 64), CredentialVersion: "channel-credential-v1:" + strings.Repeat("b", 64),
		RoutingPolicyVersion: "configuration-v2", AdapterPolicyVersion: RegisteredPlainChatPolicy, PromptVersion: RegisteredPlainChatPrompt, OutputSchemaVersion: RegisteredPlainChatOutput,
		UsageMappingVersion: ReferenceTextTotalsV1, MaximumPromptTokens: RegisteredPlainChatInputCap, MaximumCompletionTokens: RegisteredPlainChatOutputCap,
		MaximumInputBytes: RegisteredPlainChatWireCap, MaximumOutputBytes: RegisteredPlainChatResponseCap, DeadlineBound: RegisteredPlainChatDeadline,
	}
	task := TextTaskBudget{Tokens: RegisteredPlainChatInputCap + RegisteredPlainChatOutputCap, ModelCalls: 1}
	budget := RegisteredPlainChatBudget(task.Tokens)
	in := TextInputIdentity{OrganizationID: "owner", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan, ChatPlainReply: true,
		System: "ordinary conversation", Prompt: "What was the name?", PlainHistory: []PlainReplyTurn{{User: "My name is Allan.", Assistant: "Thanks, Allan."}}, Profile: profile, Budget: budget, TaskBudget: task}
	quote, err := QuoteText(in)
	require.NoError(t, err)
	require.False(t, profile.SupportsPlainReplyPreview())
	require.NotEmpty(t, quote.InputHash)
	require.EqualValues(t, 0, quote.MaximumCostMicros)
	require.Positive(t, quote.EffectiveBudget.OutputTokens)
	snap := TextProfileSnapshot{Profile: profile, AllocationVersion: RegisteredPlainChatAllocationV1, Budget: budget, TaskBudget: task}
	raw, err := snap.Encode()
	require.NoError(t, err)
	restored, err := DecodeTextProfileSnapshot(raw)
	require.NoError(t, err)
	require.Equal(t, profile, restored.Profile)
	// A completed turn can still be inspected. It grants no permission to
	// quote, freeze or resend that instruction, or inherit an unscoped key.
	old := bytes.Replace(raw, []byte(RegisteredPlainChatPrompt), []byte("registered-plain-roles-v1"), 1)
	frozen, err := DecodeTextProfileSnapshot(old)
	require.NoError(t, err)
	require.Equal(t, "registered-plain-roles-v1", frozen.Profile.PromptVersion)
	require.False(t, frozen.Profile.RegisteredPlainChatProfile())
	require.False(t, (ModelProfile{}).AcceptsPlainReplyHistory(frozen.Profile))
	require.False(t, profile.AcceptsPlainReplyHistory(frozen.Profile))
	_, err = frozen.Encode()
	require.ErrorIs(t, err, ErrTextProfile)
	stale := in
	stale.Profile = frozen.Profile
	_, err = QuoteText(stale)
	require.ErrorIs(t, err, ErrTextEnvelope)
	_, err = DecodeTextProfileSnapshot(bytes.Replace(old, []byte(profile.CredentialVersion), []byte("invalid"), 1))
	require.ErrorIs(t, err, ErrTextProfile)
	in.Operation = OperationProductContentDecision
	_, err = QuoteText(in)
	require.ErrorIs(t, err, ErrTextEnvelope)
	in.Operation = OperationAIWorkbenchChatPlan
	in.ChatPlainReply = false
	_, err = QuoteText(in)
	require.ErrorIs(t, err, ErrTextEnvelope)
	copied := profile
	copied.RoutingPolicyVersion = "new-config"
	require.Equal(t, profile.RegisteredPlainChatHistoryKey(), copied.RegisteredPlainChatHistoryKey())
	copied.CredentialVersion = "channel-credential-v1:" + strings.Repeat("c", 64)
	require.NotEqual(t, profile.RegisteredPlainChatHistoryKey(), copied.RegisteredPlainChatHistoryKey())
	require.Equal(t, RegisteredPlainChatDeadline, 20*time.Second)
}
