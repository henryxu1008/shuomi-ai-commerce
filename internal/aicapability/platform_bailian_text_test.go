package aicapability

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestPlatformBailianTextBoundedPurpose(t *testing.T) {
	p := testTextProfile()
	p.ProviderID, p.ModelID, p.AdapterPolicyVersion = "bailian", "future-compatible", PlatformBailianTextPolicy
	p.ConnectionID = ScopedCommandID("uc-", "conn", "platform", "actor", "scope")
	p.ClientName = PlatformTextBindingID(p.ConnectionID, p.ModelID)
	p.EndpointIdentityDigest = strings.Repeat("a", 64)
	p.UsageMappingVersion, p.BillingMode, p.Currency = ReferenceTextTotalsV1, ModelPlatformPoints, "USD"
	p.OfficialTariff.Channel, p.OfficialTariff.Model, p.OfficialTariff.UsageVersion = providerpreset.PlatformBailianTextSetup, p.ModelID, p.UsageMappingVersion
	require.True(t, p.PlatformBailianText())
	require.True(t, p.SupportsBoundedTextAllocation())
	require.False(t, p.SupportsMiniTextAllocation())
	require.True(t, p.AcceptsPlainReplyHistory(p))
	b := MiniTextBudget(p, 20000, 50000, 1, 10000000)
	i := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan, InvocationID: "invoke", System: "system", Prompt: "prompt", Profile: p, Budget: b}
	q, e := QuoteText(i)
	require.NoError(t, e)
	require.Positive(t, q.EffectiveBudget.MaximumMicropoints)
	i.AgentRunID = "run"
	i.Operation = OperationProductContentDecision
	_, e = QuoteText(i)
	require.NoError(t, e)
	i.AgentRunID = ""
	i.Operation = OperationAIWorkbenchStoreRoute
	_, e = QuoteText(i)
	require.Error(t, e)
	i.Operation = OperationAIWorkbenchChatPlan
	i.Budget = TextBudgetRequest{}
	q, e = QuoteText(i)
	require.NoError(t, e)
	require.Greater(t, q.MaximumTokens, p.MaximumCompletionTokens)
	require.Positive(t, q.MaximumCostMicros)
	i.ChatTextSkill = true
	_, e = QuoteText(i)
	require.Error(t, e)
	altered := p
	altered.ClientName = PlatformTextBindingID(p.ConnectionID, "another")
	require.False(t, altered.PlatformBailianText())
	altered = p
	altered.CredentialVersion = "new"
	require.False(t, p.AcceptsPlainReplyHistory(altered))
}
