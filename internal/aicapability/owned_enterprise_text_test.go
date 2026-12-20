package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOwnedEnterpriseTextQuote(t *testing.T) {
	p := testTextProfile()
	p.ProviderID, p.ModelID, p.AdapterKind, p.AdapterPolicyVersion = "openai", "future-model", "openai-responses", PlatformOpenAITextPolicy
	p.ConnectionID = ScopedCommandID("uc-", "conn", "org", "actor", "scope")
	p.ClientName = ScopedCommandID("um-", "binding", "org", "actor", "scope")
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	p.EndpointIdentityDigest = hex.EncodeToString(endpoint[:])
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	p.UsageMappingVersion, p.BillingMode, p.Currency = "openai-text-v1", ModelUsageOnly, ""
	p.CostPricingVersion, p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.OfficialTariff = "", 0, 0, OfficialModelTariff{}
	p.OwnedTextEvidence, p.OwnedTextSnapshot = "proof", "future-model-2026-12-18"
	i := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan, InvocationID: "iv", System: "system", Prompt: "prompt", Profile: p}
	q, err := QuoteText(i)
	require.NoError(t, err)
	require.Equal(t, ModelUsageOnly, q.BillingMode)
	require.Zero(t, q.Currency)
	require.Zero(t, q.MaximumCostMicros)
	require.Zero(t, q.EffectiveBudget.MaximumMicropoints)
	require.Equal(t, p.MaximumCompletionTokens, q.EffectiveBudget.OutputTokens)
	require.True(t, p.SupportsBoundedTextAllocation())
	require.False(t, p.PlatformEnterpriseText())
	require.True(t, p.AcceptsPlainReplyHistory(p))
	for _, change := range []func(*ModelProfile){
		func(v *ModelProfile) { v.OwnedTextEvidence = "" }, func(v *ModelProfile) { v.OwnedTextSnapshot = "" }, func(v *ModelProfile) { v.OwnedInferenceDigest = "another" },
		func(v *ModelProfile) { v.PlatformTextLimits.MaximumCostMicros = 1 }, func(v *ModelProfile) { v.Currency = "USD" }, func(v *ModelProfile) { v.ClientName = PlatformTextBindingID(v.ConnectionID, v.ModelID) },
		func(v *ModelProfile) { v.BillingMode = ModelPlatformPoints }, func(v *ModelProfile) { v.ProviderID = "bailian" }, func(v *ModelProfile) { v.AdapterKind = "openai-compatible" },
	} {
		changed := i
		change(&changed.Profile)
		_, err = QuoteText(changed)
		require.Error(t, err)
		require.False(t, p.AcceptsPlainReplyHistory(changed.Profile))
		require.False(t, changed.Profile.AcceptsPlainReplyHistory(p))
	}

	mini := p
	mini.ModelID, mini.AdapterKind, mini.AdapterPolicyVersion = SingleImageMiniModel, "openai-compatible", OpenAIMiniTextPolicy
	mini.OwnedTextEvidence, mini.OwnedTextSnapshot = "", ""
	require.True(t, mini.OwnedPlainMini())
	require.False(t, mini.SupportsPlainReplyPreview(), "planning is not an ordinary reply")
	plain := mini
	plain.PromptVersion, plain.OutputSchemaVersion = PlainReplyPrompt, PlainReplyOutput
	require.True(t, plain.SupportsPlainReplyPreview())
	for _, change := range []func(*ModelProfile){
		func(v *ModelProfile) { v.BillingMode = ModelPlatformPoints },
		func(v *ModelProfile) { v.PromptVersion = "chat-plain-roles-v6" },
		func(v *ModelProfile) { v.OutputSchemaVersion = RegisteredPlainChatOutput },
		func(v *ModelProfile) { v.CredentialVersion = "" },
		func(v *ModelProfile) { v.UsageMappingVersion = ReferenceTextTotalsV1 },
		func(v *ModelProfile) { v.EndpointIdentityDigest = "other" },
	} {
		invalid := plain
		change(&invalid)
		require.False(t, invalid.SupportsPlainReplyPreview())
	}
	unified := p
	unified.PromptVersion, unified.OutputSchemaVersion = PlainTextReplyPrompt, PlainReplyOutput
	require.False(t, unified.SupportsPlainReplyPreview())
	for _, change := range []func(*ModelProfile){
		func(v *ModelProfile) { v.OwnedTextEvidence = "expired" },
		func(v *ModelProfile) { v.OwnedTextSnapshot = SingleImageMiniModel },
		func(v *ModelProfile) { v.OwnedInferenceDigest = "stale" },
	} {
		invalid := mini
		change(&invalid)
		require.Error(t, invalid.Validate())
		require.False(t, invalid.OwnedPlainMini())
		require.False(t, invalid.SupportsBoundedTextAllocation())
		require.False(t, invalid.AcceptsPlainReplyHistory(mini))
		require.False(t, mini.AcceptsPlainReplyHistory(invalid))
	}
	old := p
	old.CredentialVersion = "fresh"
	require.False(t, p.AcceptsPlainReplyHistory(old))
	require.False(t, ModelProfile{}.AcceptsPlainReplyHistory(p))
	for _, n := range []int64{0, 1, 15, 16, 64} {
		i.Budget = MiniTextBudget(p, q.EffectiveBudget.ContextInputTokens+n, 1, 1, 1)
		got, err := QuoteText(i)
		if n < 16 {
			require.ErrorIs(t, err, ErrTextBudgetInsufficient)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, n, got.EffectiveBudget.OutputTokens)
		require.Equal(t, i.Budget.TokensRemaining, got.MaximumTokens)
	}
	for _, op := range []Operation{OperationProductResearchDecision, OperationProductSelectionDecision, OperationAIWorkbenchSkillAuthoring} {
		i.Operation = op
		_, err = QuoteText(i)
		require.Error(t, err)
	}
}
