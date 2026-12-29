package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	SingleImageMiniModel         = "gpt-5.4-mini-2026-03-17"
	SingleImageMiniAdapterPolicy = "openai-mini-vision-v1"
	SingleImageMiniMetering      = "openai-mini-image-high-v1"
	ImageAnalysisAllocationV1    = "image-analysis-allocation-v1"
	SingleImagePromptTokenBound  = int64(3001)
	MaximumSingleImageBytes      = 768 << 10
	MaximumSingleImageDimension  = 8192
	MaximumSingleImagePixels     = 16777216
)

// SingleImageInput is finite content identity, not an image or an authority.
// The original source/asset owner authorizes SelectionDigest; the final guarded
// transport must verify the actual in-memory bytes against ContentSHA256.
type SingleImageInput struct {
	SelectionDigest string
	ContentSHA256   string
	MediaType       string
	ByteLength      int
	Width, Height   int
}

func VisionTextOperation(operation Operation) bool {
	return operation == OperationProductImageAnalysis || operation == OperationOwnProductIntake || MultiImageTextOperation(operation)
}

func singleImageDigest(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func (i SingleImageInput) Valid() bool {
	return singleImageDigest(i.SelectionDigest) && singleImageDigest(i.ContentSHA256) &&
		(i.MediaType == "image/jpeg" || i.MediaType == "image/png") &&
		i.ByteLength > 0 && i.ByteLength <= MaximumSingleImageBytes &&
		i.Width > 0 && i.Width <= MaximumSingleImageDimension &&
		i.Height > 0 && i.Height <= MaximumSingleImageDimension &&
		int64(i.Width)*int64(i.Height) <= MaximumSingleImagePixels
}

// OfficialSingleImageAnalysisShape identifies the directly metered Mini transport.
func (p ModelProfile) OfficialSingleImageAnalysisShape() bool {
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return p.BillingMode != ModelUsageOnly && p.AdapterPolicyVersion == SingleImageMiniAdapterPolicy &&
		p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) && SingleImageProfileShape(p)
}

func (p ModelProfile) SupportsImageAnalysisAllocation() bool {
	return p.OfficialSingleImageAnalysisShape() && SingleImageProfile(p)
}

func quoteImageAnalysis(input TextInputIdentity, profileDigest string, envelope []byte, promptBound, wireBound int64) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	if !p.SupportsImageAnalysisAllocation() {
		return TextQuote{}, ErrTextEnvelope
	}
	nativeInput, nativeOutput, err := p.OfficialTariff.NativeCNYTextRates()
	if err != nil || p.Currency != "CNY" || p.InputMicrosPerMillion < nativeInput || p.OutputMicrosPerMillion < nativeOutput {
		return TextQuote{}, ErrTextProfile
	}
	if !budget.validFixedAllocation(p, ImageAnalysisAllocationV1) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	upper := min(p.MaximumCompletionTokens, chatImageModelContext-promptBound, budget.TokensRemaining-promptBound)
	output, cost, points, err := fitTextOutput(1, upper, promptBound, budget, p.CostFor, p.OfficialTariff.ReserveTextMicropoints)
	if err != nil {
		return TextQuote{}, err
	}
	effective := EffectiveTextBudget{ContextInputTokens: promptBound, BillableInputTokens: promptBound,
		OutputTokens: output, WireBytes: wireBound, MaximumMicropoints: points}
	total := promptBound + output
	// Freeze what this call may spend. A subsequent authoritative read can
	// reproduce it without access to the wallet balance seen during fitting.
	budget.TokensRemaining, budget.CostMicrosRemaining, budget.PointsRemaining = total, cost, points
	hash, err := dynamicTextInputHash(ImageAnalysisAllocationV1, envelope, budget, effective, TextEstimate{})
	if err != nil {
		return TextQuote{}, err
	}
	return TextQuote{BillingMode: p.BillingMode, Currency: p.Currency, InputHash: hash, ProfileDigest: profileDigest,
		MaximumTokens: total, MaximumCostMicros: cost, EffectiveBudget: effective}, nil
}

func SingleImageProfile(p ModelProfile) bool {
	if p.AdapterPolicyVersion == SharedProductVisionPolicy {
		return p.SharedProductVision()
	}
	return p.Validate() == nil && SingleImageProfileShape(p) &&
		(p.OfficialTariff.IsReferenceEstimate() || p.AdapterPolicyVersion == SingleImageMiniAdapterPolicy &&
			p.OfficialTariff.UsageVersion == "openai-text-v1" && p.OfficialTariff.Channel == "openai-direct")
}

func SingleImageProfileShape(p ModelProfile) bool {
	if p.ValidateShape() != nil || SingleImagePromptEstimate(p) <= 0 ||
		SingleImagePromptEstimate(p) >= p.MaximumPromptTokens {
		return false
	}
	switch p.AdapterPolicyVersion {
	case SharedProductVisionPolicy:
		return true // ValidateShape already checks the operation and protocol.
	case SingleImageMiniAdapterPolicy:
		return p.ProviderID == "openai" && p.AdapterKind == "openai-compatible" && p.ModelID == SingleImageMiniModel &&
			p.UsageMappingVersion == "openai-text-v1" &&
			(p.ImagePromptTokenEstimate == 0 || p.ImagePromptTokenEstimate == SingleImagePromptTokenBound)
	case EinoOpenAIImagePolicy:
		return p.AdapterKind == "openai-compatible" && p.UsageMappingVersion == "openai-text-v1"
	case EinoGeminiImagePolicy:
		return p.ProviderID == "google" && p.AdapterKind == "google-generate-content" && p.UsageMappingVersion == GeminiUsageMapping
	case EinoQwenImagePolicy:
		return p.ProviderID == "DASHSCOPE" && p.AdapterKind == "qwen-compatible" && p.UsageMappingVersion == QwenUsageMapping
	}
	return false
}
