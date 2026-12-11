package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	GRSaiPublicProductImageInputTokens  = 16_384
	GRSaiPublicProductImageOutputTokens = 2_048
)

// GRSaiPublicProductImageProfile identifies the public use of the native
// protocol and its own effective platform price.
func (p ModelProfile) GRSaiPublicProductImageProfile() bool {
	endpoint := sha256.Sum256([]byte(GRSaiProductVisionEndpoint))
	t := p.OfficialTariff
	return p.AdapterKind == GRSaiProductVisionAdapter && p.AdapterPolicyVersion == GRSaiPublicProductImageAdapterPolicy &&
		p.ProviderID == "grsai" && p.ModelID == GRSaiProductVisionModel && p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) &&
		p.BillingMode == ModelPlatformPoints && p.PromptVersion == GRSaiPublicProductImagePromptVersion &&
		p.OutputSchemaVersion == ProductImageEvidenceSchemaVersion && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
		p.Currency == "CNY" && t.Currency == "CNY" && t.CNYMicrosPerCurrencyUnit == 1_000_000 &&
		t.Channel == GRSaiPublicProductImagePriceChannel && t.MatchesWireModel(p.ModelID) && t.IsReferenceEstimate() &&
		p.CostPricingVersion == t.PriceVersion && p.InputMicrosPerMillion == t.Rates.InputText && p.OutputMicrosPerMillion == t.Rates.OutputText &&
		p.MaximumPromptTokens == GRSaiPublicProductImageInputTokens && p.MaximumCompletionTokens == GRSaiPublicProductImageOutputTokens &&
		p.MaximumInputBytes == MaximumChatImageWire && p.Validate() == nil
}

func GRSaiPublicProductImageCapacity(p ModelProfile, risk TextEstimatePolicy, expires int64) TextCapacityEvidence {
	return TextCapacityEvidence{Version: GRSaiPublicProductImageAllocationV1, PriceVersion: p.OfficialTariff.PriceVersion,
		EndpointDigest: p.EndpointIdentityDigest, ValidUntil: expires,
		ContextTokens: GRSaiPublicProductImageInputTokens + GRSaiPublicProductImageOutputTokens,
		InputTokens:   GRSaiPublicProductImageInputTokens, OutputTokens: GRSaiPublicProductImageOutputTokens,
		WireBytes: int64(p.MaximumInputBytes), ContextFraming: 1024, OutputIncludesReasoning: true, EstimatePolicy: risk}
}

func (e TextCapacityEvidence) MatchesGRSaiProductImage(p ModelProfile) bool {
	risk := e.EstimatePolicy
	return p.GRSaiPublicProductImageProfile() && e.Valid() && risk.Scope == GRSaiPublicProductImageRiskScope &&
		risk.InputMarginBPS == 10_000 && risk.InputUsageMatchesCapacity &&
		e == GRSaiPublicProductImageCapacity(p, risk, e.ValidUntil)
}
