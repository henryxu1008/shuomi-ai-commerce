package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	ProductImageTrialAllocationV1      = "grsai-product-image-trial-allocation-v1"
	ProductImageObservationSchema      = "product-image-observations-v1"
	ProductImageObservationPrompt      = "product-image-observation-v1"
	GRSaiProductVisionAdapter          = "grsai-generate-content"
	GRSaiProductVisionPolicy           = "grsai-gemini-product-vision-trial-v1"
	GRSaiProductVisionModel            = "gemini-3.8-flash"
	GRSaiProductVisionEndpoint         = "https://grsaiapi.com"
	MaximumGRSaiProductVisionImages    = 7
	MaximumGRSaiProductVisionImageSide = 1000
	productImageTrialChannel           = "grsai-gemini-product-vision-trial"
	productImageTrialInput             = 16384
	productImageTrialOutput            = 2048
)

// ValidGRSaiProductVisionImages applies the qualified route limits to the
// complete ordered input, independently of any sample's original-image count.
func ValidGRSaiProductVisionImages(images []SingleImageInput) bool {
	if len(images) > MaximumGRSaiProductVisionImages || !ValidMultiImageInput(OperationProductImagePlanning, images) {
		return false
	}
	for _, image := range images {
		if image.Width > MaximumGRSaiProductVisionImageSide || image.Height > MaximumGRSaiProductVisionImageSide {
			return false
		}
	}
	return true
}

func (p ModelProfile) ProductImageTrialProfile() bool {
	digest := sha256.Sum256([]byte(GRSaiProductVisionEndpoint))
	t := p.OfficialTariff
	return p.AdapterKind == GRSaiProductVisionAdapter && p.AdapterPolicyVersion == GRSaiProductVisionPolicy &&
		p.ProviderID == "grsai" && p.ModelID == GRSaiProductVisionModel && p.EndpointIdentityDigest == hex.EncodeToString(digest[:]) &&
		p.BillingMode == ModelPlatformPoints && p.PromptVersion == ProductImageObservationPrompt &&
		p.OutputSchemaVersion == ProductImageObservationSchema && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
		p.Currency == "CNY" && t.Currency == "CNY" && t.CNYMicrosPerCurrencyUnit == 1_000_000 &&
		t.Channel == productImageTrialChannel && t.Model == p.ModelID && t.IsReferenceEstimate() &&
		p.MaximumPromptTokens == productImageTrialInput && p.MaximumCompletionTokens == productImageTrialOutput &&
		p.InputMicrosPerMillion == t.Rates.InputText && p.OutputMicrosPerMillion == t.Rates.OutputText &&
		p.Validate() == nil
}

func ProductImageTrialScope(org, task string) string {
	digest := sha256.Sum256([]byte("product-image-trial\x00" + org + "\x00" + task))
	return hex.EncodeToString(digest[:])
}

// ProductImageTrialCapacity freezes the internal test once its task and route
// expiry are known. The estimates are budgeting inputs, not provider limits.
func ProductImageTrialCapacity(p ModelProfile, org, task string, expires int64) TextCapacityEvidence {
	return TextCapacityEvidence{Version: ProductImageTrialAllocationV1, PriceVersion: p.OfficialTariff.PriceVersion,
		EndpointDigest: p.EndpointIdentityDigest, ValidUntil: expires, ContextTokens: productImageTrialInput + productImageTrialOutput,
		InputTokens: productImageTrialInput, OutputTokens: productImageTrialOutput, WireBytes: int64(p.MaximumInputBytes),
		ContextFraming: 1024, OutputIncludesReasoning: true,
		EstimatePolicy: TextEstimatePolicy{Version: ProductImageTrialAllocationV1, Scope: ProductImageTrialScope(org, task),
			HoldMicropoints: 1, InputMarginBPS: 10000, InputUsageMatchesCapacity: true}}
}

func quoteProductImageTrial(in TextInputIdentity, profileDigest string, envelope []byte, wireBytes int64) (TextQuote, error) {
	p, b := in.Profile, in.Budget
	if !p.ProductImageTrialProfile() || !ValidGRSaiProductVisionImages(in.Images) || !validTextDigest(in.TaskBinding) ||
		b.Capacity != ProductImageTrialCapacity(p, in.OrganizationID, in.BusinessTaskID, b.Capacity.ValidUntil) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	return quoteGRSaiEstimatedImagePlanning(in, profileDigest, envelope, wireBytes)
}

func quoteGRSaiEstimatedImagePlanning(in TextInputIdentity, profileDigest string, envelope []byte, wireBytes int64) (TextQuote, error) {
	p, b := in.Profile, in.Budget
	if !b.Capacity.Valid() || b.ModelCallsRemaining != 1 || b.MinimumOutput != 0 || b.DesiredOutput != 0 ||
		b.TokensRemaining < productImageTrialInput+productImageTrialOutput || wireBytes > b.Capacity.WireBytes {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	input, output := b.Capacity.InputTokens, b.Capacity.OutputTokens
	cost, err := p.CostFor(input, output)
	if err != nil || cost > b.CostMicrosRemaining {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	points, err := p.OfficialTariff.estimateTextMicropoints(input, output)
	if err != nil || points > b.PointsRemaining {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	prediction, err := p.OfficialTariff.estimateTextMicropoints(input/2, output)
	if err != nil {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	selected := EffectiveTextBudget{ContextInputTokens: input, BillableInputTokens: input, OutputTokens: output,
		WireBytes: b.Capacity.WireBytes, MaximumMicropoints: points}
	estimate := TextEstimate{AllocationVersion: b.AllocationVersion, Capacity: b.Capacity,
		EstimatedInput: input / 2, ReservedInput: input, OutputLimit: output, WireBytes: b.Capacity.WireBytes,
		EstimatedMicropoints: prediction, CustomerMicropoints: points}
	hash, err := dynamicTextInputHash(b.AllocationVersion, envelope, b, selected, estimate)
	if err != nil {
		return TextQuote{}, err
	}
	return TextQuote{BillingMode: p.BillingMode, InputHash: hash, ProfileDigest: profileDigest, Currency: p.Currency,
		MaximumTokens: input + output, MaximumCostMicros: cost, EffectiveBudget: selected, Estimate: estimate,
		ApprovalDigest: hash}, nil
}
