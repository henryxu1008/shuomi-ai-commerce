package aicapability

import "strings"

const (
	ProductTitleProfilePrompt      = "product-title-agent-v1"
	ProductTitleProfileOutput      = "product-title-action-v1"
	RegisteredCompatibleMiniPolicy = "registered-compatible-mini-v1"
)

func (p ModelProfile) UsesSharedMiniPolicy() bool {
	return p.AdapterPolicyVersion == OpenAIMiniTextPolicy || p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy
}

// HasProductTitleVersion also identifies partial, mismatched title profiles.
func (p ModelProfile) HasProductTitleVersion() bool {
	return p.PromptVersion == ProductTitleProfilePrompt || p.OutputSchemaVersion == ProductTitleProfileOutput
}

// SharedProductTitleShape checks the title protocol and the managed binding
// before the live price and credential are applied. It does not confer access.
func (p ModelProfile) SharedProductTitleShape() bool {
	if p.PromptVersion != ProductTitleProfilePrompt || p.OutputSchemaVersion != ProductTitleProfileOutput ||
		p.MaximumCompletionTokens > 4096 || !IsScopedCommandID("uc-", p.ConnectionID) || p.ValidateShape() != nil {
		return false
	}
	if p.PlatformTextPolicy() {
		return p.OwnedEnterpriseText() || p.PlatformOpenAIShape() || p.PlatformBailianShape() || p.PlatformPresetShape()
	}
	if p.BillingMode == ModelUsageOnly && IsScopedCommandID("um-", p.ClientName) {
		return p.OfficialMiniTextShape() || p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy &&
			p.ProviderID == "openai" && p.ModelID == SingleImageMiniModel && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
			validTextDigest(p.EndpointIdentityDigest)
	}
	return p.BillingMode == ModelPlatformPoints && p.Currency == "USD" && p.OfficialMiniTextShape() &&
		p.ClientName == "pm-"+strings.TrimPrefix(p.ConnectionID, "uc-")
}

// IsSharedProductTitle is for a fully qualified model. The managed reader
// still checks the current enterprise grant, credential and purpose limits.
func (p ModelProfile) IsSharedProductTitle() bool {
	return p.SharedProductTitleShape() && (p.BillingMode == ModelUsageOnly || p.PlatformMiniUSD() || p.PlatformEnterpriseText())
}
