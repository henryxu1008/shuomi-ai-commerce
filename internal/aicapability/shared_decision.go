package aicapability

const (
	researchPrompt  = "market-research-prompt-v1"
	researchAction  = "market-research-action-v1"
	selectionPrompt = "product-selection-prompt-v1"
	selectionAction = "product-selection-action-v1"
)

// ClaimsSharedDecision also catches partially changed decision contracts.
// The legacy fixed owned decision has its own dedicated policy.
func (p ModelProfile) ClaimsSharedDecision(op Operation) bool {
	return (p.PlatformTextPolicy() || p.UsesSharedMiniPolicy()) &&
		(op == OperationProductResearchDecision || op == OperationProductSelectionDecision || p.PromptVersion == researchPrompt || p.OutputSchemaVersion == researchAction ||
			p.PromptVersion == selectionPrompt || p.OutputSchemaVersion == selectionAction)
}

// IsSharedDecision scopes the registered strict-output adapters to their
// decision contracts. It does not grant account or enterprise access.
func (p ModelProfile) IsSharedDecision(op Operation) bool {
	switch op {
	case OperationProductResearchDecision:
		if p.PromptVersion != researchPrompt || p.OutputSchemaVersion != researchAction {
			return false
		}
	case OperationProductSelectionDecision:
		if p.PromptVersion != selectionPrompt || p.OutputSchemaVersion != selectionAction {
			return false
		}
	default:
		return false
	}
	return p.ImagePromptTokenEstimate == 0 && p.MaximumCompletionTokens <= 4096 &&
		(p.PlatformMiniUSD() || (p.AdapterPolicyVersion == PlatformOpenAITextPolicy || p.AdapterPolicyVersion == PlatformBailianTextPolicy) && p.UnifiedEnterpriseText())
}
