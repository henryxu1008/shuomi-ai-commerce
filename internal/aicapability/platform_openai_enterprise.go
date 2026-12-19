package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
)

const PlatformOpenAITextPolicy = "platform-openai-responses-text-v1"

func (p ModelProfile) PlatformOpenAIShape() bool {
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return p.AdapterPolicyVersion == PlatformOpenAITextPolicy && p.ProviderID == "openai" &&
		p.AdapterKind == "openai-responses" && p.UsageMappingVersion == "openai-text-v1" &&
		p.BillingMode == ModelPlatformPoints && p.Currency == "USD" && p.ImagePromptTokenEstimate == 0 &&
		ValidRegisteredPlatformTextModel(p.ModelID) && p.ModelID != OpenAIFixedMiniDiagnosticModel &&
		p.ClientName != "" && p.ClientName == PlatformTextBindingID(p.ConnectionID, p.ModelID) &&
		p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) && p.MaximumCompletionTokens >= 16 &&
		p.PlatformTextLimits.MaximumCostMicros > 0 && p.PlatformTextLimits.MaximumMicropoints >= 0
}

func (p ModelProfile) PlatformOpenAIText() bool {
	t := p.OfficialTariff
	return p.PlatformOpenAIShape() && t.Channel == "openai-direct" && t.Currency == "USD" &&
		t.UsageVersion == p.UsageMappingVersion && p.CostPricingVersion == t.PriceVersion &&
		t.Rates.InputText == p.InputMicrosPerMillion && t.Rates.OutputText == p.OutputMicrosPerMillion &&
		t.Rates == (OfficialModelRates{InputText: t.Rates.InputText, OutputText: t.Rates.OutputText, CachedInputText: t.Rates.CachedInputText}) &&
		ValidRegisteredPlatformTextModel(t.Model) && TextTestLimit("openai", t.Model) == TextTestLimit("openai", p.ModelID) &&
		(t.Model == p.ModelID && t.WireModel == "" || t.Model != p.ModelID && t.WireModel == p.ModelID) && p.Validate() == nil
}

func (p ModelProfile) PlatformEnterpriseText() bool {
	return p.PlatformOpenAIText() || p.PlatformBailianText() || p.PlatformPresetText()
}

// Constrain both fixed and variable quotes to the original consumer limits.
// A zero point ceiling leaves the normal resource reservation in charge.
func (p ModelProfile) platformTextBudget(b TextBudgetRequest, task TextTaskBudget) TextBudgetRequest {
	cap := p.PlatformTextLimits
	points := cap.MaximumMicropoints
	if points == 0 {
		points = math.MaxInt64
	}
	if b == (TextBudgetRequest{}) {
		b = MiniTextBudget(p, p.MaximumPromptTokens+p.MaximumCompletionTokens, cap.MaximumCostMicros, 1, points)
	}
	b.CostMicrosRemaining = min(b.CostMicrosRemaining, cap.MaximumCostMicros)
	b.PointsRemaining = min(b.PointsRemaining, points)
	if task != (TextTaskBudget{}) {
		b.CostMicrosRemaining = min(b.CostMicrosRemaining, task.CostMicros)
		b.TokensRemaining = min(b.TokensRemaining, task.Tokens)
	}
	return b
}
