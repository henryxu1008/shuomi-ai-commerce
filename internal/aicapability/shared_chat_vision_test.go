package aicapability

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSharedChatVisionIsExplicitSingleImageUsageOnly(t *testing.T) {
	in := chatImageQuoteInput(t)
	p := &in.Profile
	p.AdapterPolicyVersion = "shared-chat-vision-v1"
	p.ClientName = ScopedCommandID("um-vision-", "chat", "org", "acct", "future")
	p.ModelID, p.VisionSnapshot = "future", "future-version"
	p.ConnectionID = ScopedCommandID("uc-", "account", "org", "acct", "version")
	p.EndpointIdentityDigest = in.Images[0].SelectionDigest
	p.BillingMode = ModelUsageOnly
	p.OfficialTariff = OfficialModelTariff{}
	p.Currency, p.CostPricingVersion = "", ""
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.ImagePromptTokenEstimate = 0, 0, 0
	p.PromptVersion, p.OutputSchemaVersion = ChatImagePromptVersion, ChatImageAnswerVersion
	p.MaximumCompletionTokens, p.MaximumOutputBytes = 128, 16<<10
	p.MaximumPromptTokens = 16384
	in.Images = in.Images[1:]
	in.TaskBudget = TextTaskBudget{Tokens: 10000, ModelCalls: 1}
	in.Budget = TextBudgetRequest{AllocationVersion: ChatImageAllocationV1, TokensRemaining: 10000, ModelCallsRemaining: 1}
	q, err := QuoteText(in)
	require.NoError(t, err)
	require.Equal(t, ModelUsageOnly, q.BillingMode)
	require.Positive(t, q.MaximumTokens)
	require.Zero(t, q.MaximumCostMicros)
	require.Zero(t, q.EffectiveBudget.MaximumMicropoints)
	large := in
	large.Images = append([]SingleImageInput(nil), in.Images...)
	large.Images[0].Width, large.Images[0].Height = 2048, 2048
	_, err = QuoteText(large)
	require.Error(t, err, "low detail alone does not limit every model to the Mini image budget")
	_, err = (TextProfileSnapshot{Profile: *p, AllocationVersion: ChatImageAllocationV1, Budget: in.Budget, TaskBudget: in.TaskBudget}).Encode()
	require.NoError(t, err)
	for _, mutate := range []func(*TextInputIdentity){
		func(i *TextInputIdentity) { i.Images = append(i.Images, i.Images...) },
		func(i *TextInputIdentity) { i.Operation = OperationProductImagePlanning },
		func(i *TextInputIdentity) {
			i.Operation = OperationAIWorkbenchChatPlan
			i.Images = nil
			i.TaskBudget = TextTaskBudget{}
			i.Budget = TextBudgetRequest{}
		},
		func(i *TextInputIdentity) { i.Budget.PointsRemaining = 1 },
		func(i *TextInputIdentity) { i.Profile.ClientName = "um-other-purpose" },
		func(i *TextInputIdentity) { i.Profile.PromptVersion = IntakeProposalPrompt },
	} {
		changed := in
		mutate(&changed)
		_, err := QuoteText(changed)
		require.Error(t, err)
	}
}

func TestOwnedProductVisionOnlyForQualifiedSingleImage(t *testing.T) {
	for _, op := range []Operation{OperationProductImageAnalysis, OperationOwnProductIntake} {
		in := singleImageQuoteInput(t, nil)
		in.Operation = op
		p := &in.Profile
		p.AdapterPolicyVersion = SharedProductVisionPolicy
		p.ClientName = ScopedCommandID("um-vision-", "chat", "org", "acct", "future")
		p.ConnectionID = ScopedCommandID("uc-", "acct", "org", "acct", "version")
		p.EndpointIdentityDigest = in.Image.SelectionDigest
		p.ModelID, p.VisionSnapshot = "future", "future-version"
		p.BillingMode, p.OfficialTariff = ModelUsageOnly, OfficialModelTariff{}
		p.Currency, p.CostPricingVersion = "", ""
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.ImagePromptTokenEstimate = 0, 0, 0
		p.MaximumPromptTokens, p.MaximumCompletionTokens = 8192, 256
		p.PromptVersion, p.OutputSchemaVersion = ImageAnalysisPrompt, ImageAnalysisResult
		if op == OperationOwnProductIntake {
			p.PromptVersion, p.OutputSchemaVersion = OwnIntakeImagePrompt, OwnIntakeImageResult
		}
		p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "CNY", 90000
		q, err := QuoteText(in)
		require.NoError(t, err)
		require.Equal(t, ModelUsageOnly, q.BillingMode)
		require.Positive(t, q.MaximumTokens)
		require.Empty(t, q.Currency)
		require.Zero(t, q.MaximumCostMicros)
		require.Zero(t, q.EffectiveBudget.MaximumMicropoints)
		require.True(t, p.OwnedProductVisionWithin("CNY", 90000))
		require.False(t, p.OwnedProductVisionWithin("USD", 90000))
		require.False(t, p.OwnedProductVisionWithin("CNY", 89999))
		for _, mutate := range []func(*TextInputIdentity){
			func(x *TextInputIdentity) { x.Image = nil },
			func(x *TextInputIdentity) { x.AgentRunID = "" },
			func(x *TextInputIdentity) { x.Operation = OperationAIWorkbenchChatImages },
			func(x *TextInputIdentity) { x.Profile.DirectVisionMaxCostMicros = 0 },
			func(x *TextInputIdentity) { x.Profile.Currency = "CNY" },
			func(x *TextInputIdentity) { x.Budget.PointsRemaining = 1 },
			func(x *TextInputIdentity) {
				x.Profile.ClientName = ScopedCommandID("vision-", "chat", "org", "acct", "future")
			},
		} {
			bad := in
			mutate(&bad)
			_, err := QuoteText(bad)
			require.Error(t, err)
		}
	}
}
