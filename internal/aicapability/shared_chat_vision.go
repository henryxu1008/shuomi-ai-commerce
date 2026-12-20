package aicapability

// SharedChatVisionPolicy is a single, explicitly selected Chat question.
// None of the proposal, product planning or legacy multi-image policies use it.
const SharedChatVisionPolicy = "shared-chat-vision-v1"

func (p ModelProfile) sharedChatVisionShape() bool {
	owned := p.BillingMode == ModelUsageOnly
	if p.AdapterKind != "openai-compatible" || !ValidRegisteredPlatformTextModel(p.ModelID) ||
		!IsScopedCommandID("uc-", p.ConnectionID) || !validTextDigest(p.EndpointIdentityDigest) ||
		p.PromptVersion != ChatImagePromptVersion || p.OutputSchemaVersion != ChatImageAnswerVersion ||
		p.MaximumOutputBytes > 16<<10 || p.MaximumPromptTokens <= SingleImagePromptTokenBound ||
		p.MaximumCompletionTokens < 16 || p.MaximumCompletionTokens > 4096 ||
		p.ImagePromptTokenEstimate != 0 || p.OwnedTextEvidence != "" || p.OwnedTextSnapshot != "" ||
		owned && !IsScopedCommandID("um-vision-", p.ClientName) ||
		!owned && (!IsScopedCommandID("vision-", p.ClientName) || p.BillingMode != ModelPlatformPoints || p.Currency != "USD") {
		return false
	}
	switch p.ProviderID {
	case "openai":
		return p.UsageMappingVersion == "openai-text-v1" && p.OwnedInferenceDigest == "" && ValidRegisteredPlatformTextModel(p.VisionSnapshot)
	case "bailian":
		return p.UsageMappingVersion == ReferenceTextTotalsV1 && p.VisionSnapshot == "" && p.MaximumCompletionTokens >= 16+BailianPlainChatVerificationOutputTolerance &&
			(owned && validTextDigest(p.OwnedInferenceDigest) && p.OwnedInferenceDigest != p.EndpointIdentityDigest || !owned && p.OwnedInferenceDigest == "")
	}
	return false
}

func (p ModelProfile) SharedChatVision() bool {
	if p.AdapterPolicyVersion != SharedChatVisionPolicy || p.Validate() != nil {
		return false
	}
	if p.BillingMode == ModelUsageOnly {
		return true
	}
	t := p.OfficialTariff
	return t.UsageVersion == p.UsageMappingVersion && (p.ProviderID == "bailian" && t.Currency == "CNY" && t.Model == p.ModelID ||
		p.ProviderID == "openai" && t.Currency == "USD" && t.Model == p.VisionSnapshot && t.Rates.InputText == p.InputMicrosPerMillion && t.Rates.OutputText == p.OutputMicrosPerMillion)
}
