package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestScopedWorkbenchContentProfileRestrictsNonThinkingSellingPoints(t *testing.T) {
	base := aicapability.ModelProfile{
		ProviderID: credential.BailianResponsesProvider, ModelID: credential.BailianResponsesModel,
		AdapterKind: "bailian-responses", AdapterPolicyVersion: aicapability.BailianMediumResponsesPolicy,
		PromptVersion: agentconfig.BailianContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion,
		BillingMode: aicapability.ModelPlatformPoints, MaximumPromptTokens: 8000, MaximumCompletionTokens: 500,
	}
	const current = agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion
	selection := aiworkbench.TaskSelection{
		Subject:    aiworkbench.Subject{Kind: "own_product"},
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
	}
	work := aiworkbench.WorkScope{TaskSelection: &selection}
	expected := base
	expected.PromptVersion, expected.AdapterPolicyVersion = current, aicapability.BailianProjectSellingPointsNonThinkingPolicy
	require.Equal(t, expected, scopedWorkbenchContentProfile(base, true, work, current))
	for _, count := range []int{1, 2} {
		prompt := agentconfig.BailianProjectSellingPointsPromptForCount(count)
		selected := scopedWorkbenchContentProfile(base, true, work, prompt)
		require.Equal(t, prompt, selected.PromptVersion)
		require.Equal(t, count, aicapability.BailianShortSellingPointsCount(selected.AdapterPolicyVersion))
		require.Equal(t, agentconfig.ScopedContentProfile(base), scopedWorkbenchContentProfile(base, false, work, prompt))
	}
	require.Equal(t, agentconfig.ScopedContentProfile(base), scopedWorkbenchContentProfile(base, false, work, current))
	for _, tc := range []struct {
		name   string
		change func(*aiworkbench.WorkScope, *aicapability.ModelProfile)
	}{
		{"acquired product", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) {
			w.TaskSelection.Subject.Kind = "acquisition"
		}},
		{"additional field", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) {
			w.TaskSelection.Parameters.Description = true
		}},
		{"template", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) { w.TemplateID = "template" }},
		{"knowledge", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) { w.KnowledgeBaseID = "knowledge" }},
		{"skill", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) {
			w.TextSkill = &aiworkbench.TextSkillSelection{}
		}},
		{"image", func(w *aiworkbench.WorkScope, _ *aicapability.ModelProfile) {
			w.ChatImages = []aiworkbench.ChatImage{{}}
		}},
		{"usage only", func(_ *aiworkbench.WorkScope, p *aicapability.ModelProfile) {
			p.BillingMode = aicapability.ModelUsageOnly
		}},
		{"other model", func(_ *aiworkbench.WorkScope, p *aicapability.ModelProfile) { p.ModelID = "other-model" }},
		{"other policy", func(_ *aiworkbench.WorkScope, p *aicapability.ModelProfile) { p.AdapterPolicyVersion = "other-policy" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changedSelection := selection
			changedWork, changedBase := aiworkbench.WorkScope{TaskSelection: &changedSelection}, base
			tc.change(&changedWork, &changedBase)
			require.Equal(t, agentconfig.ScopedContentProfile(changedBase), scopedWorkbenchContentProfile(changedBase, true, changedWork, current))
		})
	}
	// Confirmation reconstructs the persisted prompt version including the
	// wider locale range already allowed when v1 was frozen.
	selection.Parameters.TargetLanguage = "en-GB"
	expected.PromptVersion = agentconfig.BailianProjectSellingPointsPromptVersion
	expected.AdapterPolicyVersion = aicapability.BailianProjectSellingPointsPolicy
	require.Equal(t, expected, scopedWorkbenchContentProfile(base, true, work, expected.PromptVersion))
	require.Equal(t, expected, scopedWorkbenchContentProfile(base, true, work, current))
	short := agentconfig.BailianProjectSellingPointsPromptForCount(2)
	require.Equal(t, agentconfig.ScopedContentProfile(base), scopedWorkbenchContentProfile(base, true, work, short))
}
