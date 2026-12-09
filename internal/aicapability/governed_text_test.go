package aicapability

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func testTextProfile() ModelProfile {
	return ModelProfile{
		ClientName: "title", ProviderID: "synthetic-openai", AdapterKind: "openai-compatible",
		ModelID: "model-a", EndpointIdentityDigest: "endpoint-v1", CredentialVersion: "credential-v1",
		RoutingPolicyVersion: "route-v1", AdapterPolicyVersion: "adapter-v1",
		PromptVersion: "prompt-v1", OutputSchemaVersion: "schema-v1",
		UsageMappingVersion: "usage-v1", CostPricingVersion: "cost-v1", OfficialTariff: OfficialModelTariff{UnitVersion: AIPointMicrounitV1, PriceVersion: "points-v1", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model-a", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: OfficialModelRates{InputText: 10000, OutputText: 20000}}, Currency: "CNY", InputMicrosPerMillion: 300000, OutputMicrosPerMillion: 2000000,
		MaximumPromptTokens: 10000, MaximumCompletionTokens: 1000,
		MaximumInputBytes: 8192, MaximumOutputBytes: 16384, DeadlineBound: time.Minute,
	}
}

func TestModelProfileFreezesRouteCredentialAndPricing(t *testing.T) {
	profile := testTextProfile()
	require.NoError(t, profile.Validate())
	first, err := profile.Digest()
	require.NoError(t, err)
	for _, change := range []func(*ModelProfile){
		func(p *ModelProfile) { p.ProviderID = "other" },
		func(p *ModelProfile) { p.ModelID = "model-b"; p.OfficialTariff.Model = "model-b" },
		func(p *ModelProfile) { p.CredentialVersion = "credential-v2" },
		func(p *ModelProfile) { p.CostPricingVersion = "cost-v2" },
		func(p *ModelProfile) { p.PromptVersion = "prompt-v2" },
		func(p *ModelProfile) { p.OfficialTariff.PriceVersion = "points-v2" },
	} {
		changed := profile
		change(&changed)
		digest, err := changed.Digest()
		require.NoError(t, err)
		require.NotEqual(t, first, digest)
	}
	invalid := profile
	invalid.CredentialVersion = ""
	require.Error(t, invalid.Validate())
}

func TestGovernedTextQuoteBindsCompleteInputAndReservesCeiling(t *testing.T) {
	profile := testTextProfile()
	input := TextInputIdentity{
		OrganizationID: "org-a", ActorID: "user-a", MemberID: "member-a",
		Operation: OperationAIWorkbenchChatPlan, InvocationID: "invocation-a",
		System: "system", Prompt: "prompt", Profile: profile,
	}
	quote, err := QuoteText(input)
	require.NoError(t, err)
	require.Greater(t, quote.MaximumTokens, int64(1000))
	require.Less(t, quote.MaximumTokens, int64(11000))
	cost, err := profile.CostFor(quote.MaximumTokens-profile.MaximumCompletionTokens, profile.MaximumCompletionTokens)
	require.NoError(t, err)
	require.Equal(t, cost, quote.MaximumCostMicros)
	require.Greater(t, quote.MaximumCostMicros, int64(0))
	require.NotEmpty(t, quote.InputHash)
	changed := input
	changed.Profile.CredentialVersion = "credential-v2"
	other, err := QuoteText(changed)
	require.NoError(t, err)
	require.NotEqual(t, quote.InputHash, other.InputHash)
	changed = input
	changed.Prompt = "new prompt"
	other, err = QuoteText(changed)
	require.NoError(t, err)
	require.NotEqual(t, quote.InputHash, other.InputHash)
	changed = input
	changed.Profile.MaximumInputBytes = 1
	_, err = QuoteText(changed)
	require.Error(t, err)
}

func TestPlanningQuoteBindsFrozenTaskBudget(t *testing.T) {
	profile := testTextProfile()
	input := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan,
		System: "system", Prompt: "prompt", Profile: profile}
	original, err := QuoteText(input)
	require.NoError(t, err)
	input.TaskBudget = TextTaskBudget{Tokens: original.MaximumTokens, CostMicros: original.MaximumCostMicros, Currency: profile.Currency, ModelCalls: 2}
	frozen, err := QuoteText(input)
	require.NoError(t, err)
	require.NotEqual(t, original.InputHash, frozen.InputHash)
	require.Equal(t, original.MaximumTokens, frozen.MaximumTokens)
	input.TaskBudget.ModelCalls++
	changed, err := QuoteText(input)
	require.NoError(t, err)
	require.NotEqual(t, frozen.InputHash, changed.InputHash)
	input.TaskBudget.Tokens--
	_, err = QuoteText(input)
	require.ErrorIs(t, err, ErrTextBudgetInsufficient)
}

func TestChatTextSkillQuoteUsesModelInputWithinExistingProfile(t *testing.T) {
	profile := testTextProfile()
	profile.MaximumPromptTokens = 4096
	input := TextInputIdentity{
		OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan,
		System: strings.Repeat("system ", 60), Prompt: strings.Repeat("交接事项", 188), Profile: profile,
	}
	standard, err := QuoteText(input)
	require.NoError(t, err)
	input.ChatTextSkill = true
	alreadyAdmitted, err := QuoteText(input)
	require.NoError(t, err)
	require.Equal(t, standard, alreadyAdmitted, "preserve the existing quote for an admitted request")

	input.Prompt += strings.Repeat("未完成事项", 20)
	input.ChatTextSkill = false
	_, err = QuoteText(input)
	require.ErrorIs(t, err, ErrTextInputLimit)
	input.ChatTextSkill = true
	quote, err := QuoteText(input)
	require.NoError(t, err)
	require.LessOrEqual(t, quote.MaximumTokens, profile.MaximumPromptTokens+profile.MaximumCompletionTokens)
	require.NotEmpty(t, quote.InputHash)

	input.Prompt += strings.Repeat("超出上限", 200)
	_, err = QuoteText(input)
	require.ErrorIs(t, err, ErrTextInputLimit)
	require.ErrorIs(t, err, ErrTextEnvelope)

	input.ChatTextSkill = true
	input.Operation = OperationAIWorkbenchStoreRoute
	_, err = QuoteText(input)
	require.ErrorIs(t, err, ErrTextEnvelope)
	require.NotErrorIs(t, err, ErrTextInputLimit)
}

func TestStoreRouteQuoteUsesDistinctBoundedChatOperation(t *testing.T) {
	input := TextInputIdentity{OrganizationID: "org", ActorID: "user", MemberID: "member", Operation: Operation("aiworkbench_store_route"), InvocationID: "invocation", System: "route only", Prompt: "question", Profile: testTextProfile()}
	quote, err := QuoteText(input)
	require.NoError(t, err)
	input.Operation = OperationAIWorkbenchChatPlan
	planning, err := QuoteText(input)
	require.NoError(t, err)
	require.NotEqual(t, quote.InputHash, planning.InputHash)
	input.Operation = Operation("aiworkbench_store_route")
	input.AgentRunID = "should-not-be-present"
	_, err = QuoteText(input)
	require.Error(t, err)
}

func TestOwnedModelQuoteRequiresUsageContractAndNoTariff(t *testing.T) {
	profile := testTextProfile()
	profile.BillingMode = ModelUsageOnly
	profile.UsageMappingVersion = "openai-text-v1"
	profile.OfficialTariff = OfficialModelTariff{}
	profile.Currency, profile.CostPricingVersion = "", ""
	profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 0, 0
	input := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: OperationAIWorkbenchChatPlan, System: "system", Prompt: "prompt", Profile: profile}
	quote, err := QuoteText(input)
	require.NoError(t, err)
	require.Equal(t, ModelUsageOnly, quote.BillingMode)
	require.Positive(t, quote.MaximumTokens)
	require.Empty(t, quote.Currency)
	require.Zero(t, quote.MaximumCostMicros)
	input.ChatTextSkill = true
	textSkillQuote, err := QuoteText(input)
	require.NoError(t, err)
	require.Equal(t, quote, textSkillQuote)
	input.Operation = OperationAIWorkbenchStoreRoute
	_, err = QuoteText(input)
	require.ErrorIs(t, err, ErrTextEnvelope)
	input.Operation, input.ChatTextSkill = OperationAIWorkbenchChatPlan, false
	input.Profile.BillingMode = ""
	_, err = QuoteText(input)
	require.Error(t, err)
	input.Profile = profile
	input.Profile.UsageMappingVersion = "unknown"
	_, err = QuoteText(input)
	require.Error(t, err)
}

func TestModelProfileCostRoundsInputAndOutputSeparately(t *testing.T) {
	profile := testTextProfile()
	profile.InputMicrosPerMillion = 400000
	profile.OutputMicrosPerMillion = 400000
	cost, err := profile.CostFor(1, 1)
	require.NoError(t, err)
	require.Equal(t, int64(2), cost)
}

func TestContentDecisionQuoteUsesTheSameBoundedTextLedgerContract(t *testing.T) {
	input := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", AgentRunID: "run", Operation: Operation("product.content.decision"), System: "fixed content rules", Prompt: "frozen locale and fields", Profile: testTextProfile()}
	quote, err := QuoteText(input)
	require.NoError(t, err)
	require.Greater(t, quote.MaximumTokens, int64(0))
	require.Greater(t, quote.MaximumCostMicros, int64(0))
	require.True(t, SupportsObservedUsageFailure(input.Operation))
	changed := input
	changed.Operation = OperationProductAgentDecision
	other, err := QuoteText(changed)
	require.NoError(t, err)
	require.NotEqual(t, quote.InputHash, other.InputHash, "content cannot reuse a title invocation")
	input.AgentRunID = ""
	_, err = QuoteText(input)
	require.Error(t, err)
}

func TestListingMaterialsDecisionHasIndependentQuoteAndExistingUsageRules(t *testing.T) {
	in := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", AgentRunID: "run", Operation: OperationListingMaterialsDecision, System: "fixed platform material rules", Prompt: "exact saved draft and disclosed rules", Profile: testTextProfile()}
	quote, err := QuoteText(in)
	require.NoError(t, err)
	require.True(t, SupportsObservedUsageFailure(in.Operation))
	for _, operation := range []Operation{OperationProductAgentDecision, OperationProductContentDecision} {
		other := in
		other.Operation = operation
		changed, err := QuoteText(other)
		require.NoError(t, err)
		require.NotEqual(t, quote.InputHash, changed.InputHash)
	}
	in.AgentRunID = ""
	_, err = QuoteText(in)
	require.Error(t, err)
}

func TestSelectionDecisionUsesAnIndependentQuoteAndOriginalUsageRules(t *testing.T) {
	in := TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", AgentRunID: "run", Operation: Operation("product.selection.decision"), System: "fixed comparison rules", Prompt: "exact selected candidate facts", Profile: testTextProfile()}
	quote, err := QuoteText(in)
	require.NoError(t, err)
	require.True(t, SupportsObservedUsageFailure(in.Operation))
	for _, operation := range []Operation{OperationProductAgentDecision, OperationProductContentDecision, OperationListingMaterialsDecision} {
		other := in
		other.Operation = operation
		otherQuote, err := QuoteText(other)
		require.NoError(t, err)
		require.NotEqual(t, quote.InputHash, otherQuote.InputHash)
	}
	in.AgentRunID = ""
	_, err = QuoteText(in)
	require.Error(t, err)
}
