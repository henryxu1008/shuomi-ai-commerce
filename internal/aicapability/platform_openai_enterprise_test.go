package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPlatformOpenAIEnterpriseBudgets(t *testing.T) {
	p := testTextProfile()
	p.ProviderID, p.ModelID, p.AdapterKind, p.AdapterPolicyVersion = "openai", "future-text", "openai-responses", PlatformOpenAITextPolicy
	p.ConnectionID = ScopedCommandID("uc-", "conn", "platform", "actor", "scope")
	p.ClientName = PlatformTextBindingID(p.ConnectionID, p.ModelID)
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	p.EndpointIdentityDigest = hex.EncodeToString(endpoint[:])
	p.UsageMappingVersion, p.BillingMode, p.Currency = "openai-text-v1", ModelPlatformPoints, "USD"
	t0 := &p.OfficialTariff
	t0.Model, t0.Channel, t0.Currency, t0.CNYMicrosPerCurrencyUnit = p.ModelID, "openai-direct", "USD", 6706000
	t0.Rates = OfficialModelRates{InputText: 5_000_000, CachedInputText: 500_000, OutputText: 50_000_000}
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.CostPricingVersion = t0.Rates.InputText, t0.Rates.OutputText, t0.PriceVersion
	p.PlatformTextLimits = TextPurposeSpendLimits{MaximumCostMicros: 24000}
	require.True(t, p.PlatformOpenAIText())
	require.True(t, p.SupportsBoundedTextAllocation())
	require.False(t, p.PlatformMiniUSD())
	require.True(t, p.AcceptsPlainReplyHistory(p))
	i := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan, InvocationID: "iv", System: "system", Prompt: "prompt", Profile: p}
	for _, budget := range []TextBudgetRequest{{}, MiniTextBudget(p, 20000, 60000, 2, 50000000)} {
		i.Budget = budget
		q, e := QuoteText(i)
		require.NoError(t, e)
		require.GreaterOrEqual(t, q.EffectiveBudget.OutputTokens, int64(16))
		require.Less(t, q.EffectiveBudget.OutputTokens, p.MaximumCompletionTokens)
		require.True(t, p.PlatformTextLimits.Covers(q.MaximumCostMicros, q.EffectiveBudget.MaximumMicropoints))
	}
	i.Budget.CostMicrosRemaining = 100
	_, e := QuoteText(i)
	require.Error(t, e)
	i.Budget = TextBudgetRequest{}
	i.Operation = OperationProductSelectionDecision
	i.AgentRunID = "run"
	_, e = QuoteText(i)
	require.Error(t, e)
	i.Operation = OperationProductAgentDecision
	i.Profile.PromptVersion, i.Profile.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
	q, e := QuoteText(i)
	require.NoError(t, e)
	require.True(t, p.PlatformTextLimits.Covers(q.MaximumCostMicros, q.EffectiveBudget.MaximumMicropoints))
	for _, change := range []func(*TextInputIdentity){
		func(v *TextInputIdentity) { v.AgentRunID = "" },
		func(v *TextInputIdentity) { v.BusinessTaskID = "direct" },
		func(v *TextInputIdentity) { v.Profile.PromptVersion = "product-content-agent-v1" },
		func(v *TextInputIdentity) { v.Profile.OutputSchemaVersion = "product-content-action-v1" },
		func(v *TextInputIdentity) { v.Profile.ClientName = "um-" + v.Profile.ConnectionID },
		func(v *TextInputIdentity) { v.ModelPurpose = ContentTitle },
		func(v *TextInputIdentity) { v.Operation = OperationProductContentDecision },
		func(v *TextInputIdentity) { v.Profile.PlatformTextLimits.MaximumCostMicros = 1 },
		func(v *TextInputIdentity) { v.Profile.PlatformTextLimits.MaximumMicropoints = 1 },
	} {
		test := i
		change(&test)
		_, e = QuoteText(test)
		require.Error(t, e)
	}
	bad := p
	bad.OfficialTariff.WireModel = p.ModelID
	bad.OfficialTariff.Model = "gpt-5.4-mini"
	require.False(t, bad.PlatformOpenAIText())
	bad = p
	bad.OfficialTariff.Rates.InputText++
	require.False(t, bad.PlatformOpenAIText())
	bad = p
	bad.AdapterPolicyVersion = "another"
	require.Error(t, bad.Validate())
}
