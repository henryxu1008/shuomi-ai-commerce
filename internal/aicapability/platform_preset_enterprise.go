package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// Preset text inherits spending limits from the selected consumer. The
// credential, network origin and settlement currency come from its own
// provider, never from that consumer's original model.
const PlatformPresetTextPolicy = providerpreset.PresetTextPolicy

func (p ModelProfile) PlatformPresetShape() bool {
	if p.AdapterPolicyVersion != PlatformPresetTextPolicy {
		return false
	}
	desc, ok := providerpreset.PlatformTextService(p.ProviderID)
	endpoint := sha256.Sum256([]byte(desc.BaseURL()))
	return ok && desc.Protocol == p.AdapterKind && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
		p.BillingMode == ModelPlatformPoints && p.Currency == "USD" && p.ImagePromptTokenEstimate == 0 &&
		ValidRegisteredPlatformTextModel(p.ModelID) && (p.AdapterKind != "google-generate-content" || !strings.ContainsAny(p.ModelID, "/:")) &&
		p.ThinkingMode == "" && p.ClientName != "" && p.ClientName == PlatformTextBindingID(p.ConnectionID, p.ModelID) &&
		p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) && p.MaximumCompletionTokens >= 16 &&
		p.PlatformTextLimits.MaximumCostMicros > 0 && p.PlatformTextLimits.MaximumMicropoints >= 0
}

func (p ModelProfile) PlatformPresetText() bool {
	if !p.PlatformPresetShape() {
		return false
	}
	t := p.OfficialTariff
	desc, ok := providerpreset.PlatformTextProfile(t.Channel)
	return ok && desc.BillingService == p.ProviderID && desc.Currency == t.Currency &&
		t.Model == p.ModelID && t.WireModel == "" && t.UsageVersion == ReferenceTextTotalsV1 &&
		t.Rates == (OfficialModelRates{InputText: t.Rates.InputText, OutputText: t.Rates.OutputText}) &&
		(t.Currency == "CNY" || p.CostPricingVersion == t.PriceVersion &&
			p.InputMicrosPerMillion == t.Rates.InputText && p.OutputMicrosPerMillion == t.Rates.OutputText) && p.Validate() == nil
}

func (p ModelProfile) PlatformTextPolicy() bool {
	return p.AdapterPolicyVersion == PlatformBailianTextPolicy || p.AdapterPolicyVersion == PlatformOpenAITextPolicy || p.AdapterPolicyVersion == PlatformPresetTextPolicy
}
