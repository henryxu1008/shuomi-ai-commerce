package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	ChatImageAllocationV1             = "chat-image-allocation-v1"
	chatImageModelContext             = int64(400_000)
	ChatImageAdapterPolicy            = "openai-mini-chat-vision-v1"
	ChatImagePromptVersion            = "ai-workbench-chat-images-v1"
	ChatImageAnswerVersion            = "ai-workbench-chat-image-answer-v1"
	MaximumChatImages                 = 4
	MaximumChatImageBytes             = 2 << 20
	MaximumChatImageWire              = 3 << 20
	MaximumProductPlanningImages      = 8
	ProductImagePlanningAllocationV1  = "product-image-planning-allocation-v1"
	ProductImagePlanningPromptVersion = "product-image-planning-v1"
	ProductImagePlanningSchemaVersion = "product-image-plan-v1"
)

const (
	ProductImageEvidenceSchemaVersion    = "product-image-plan-v2"
	GRSaiPublicProductImageAllocationV1  = "grsai-public-product-image-vision-allocation-v1"
	GRSaiPublicProductImagePromptVersion = "product-image-evidence-planning-v2"
	GRSaiPublicProductImageRiskScope     = "grsai-public-product-image-vision"
	GRSaiPublicProductImagePriceChannel  = "grsai-gemini-product-vision"
	GRSaiPublicProductImageAdapterPolicy = "grsai-gemini-public-product-vision-v1"
)

// ValidChatImages applies the group limit without relaxing any single image limit.
// Position matters: the caller must preserve the slice in the quote and on the wire.
func ValidChatImages(images []SingleImageInput) bool {
	return ValidMultiImageInput(OperationAIWorkbenchChatImages, images)
}

func MultiImageTextOperation(operation Operation) bool {
	return operation == OperationAIWorkbenchChatImages || operation == OperationProductImagePlanning
}

// ValidMultiImageInput checks the complete ordered input under its own purpose.
func ValidMultiImageInput(operation Operation, images []SingleImageInput) bool {
	limit := MaximumChatImages
	if operation == OperationProductImagePlanning {
		limit = MaximumProductPlanningImages
	} else if operation != OperationAIWorkbenchChatImages {
		return false
	}
	if len(images) == 0 || len(images) > limit {
		return false
	}
	total := 0
	for _, image := range images {
		if !image.Valid() {
			return false
		}
		total += image.ByteLength
	}
	return total <= MaximumChatImageBytes
}

func ChatImageProfileShape(p ModelProfile) bool {
	return p.ValidateShape() == nil && p.AdapterPolicyVersion == ChatImageAdapterPolicy &&
		p.ProviderID == "openai" && p.AdapterKind == "openai-compatible" && p.ModelID == SingleImageMiniModel &&
		p.BillingMode != ModelUsageOnly && p.UsageMappingVersion == "openai-text-v1" &&
		(p.ImagePromptTokenEstimate == 0 || p.ImagePromptTokenEstimate == SingleImagePromptTokenBound) &&
		p.MaximumPromptTokens > SingleImagePromptTokenBound
}

func ChatImageProfile(p ModelProfile) bool {
	return ChatImageProfileShape(p) && p.Validate() == nil &&
		p.OfficialTariff.UsageVersion == "openai-text-v1" && p.OfficialTariff.Channel == "openai-direct"
}

func (p ModelProfile) SupportsChatImageAllocation() bool {
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) && p.PromptVersion == ChatImagePromptVersion &&
		p.OutputSchemaVersion == ChatImageAnswerVersion && ChatImageProfile(p)
}

func (p ModelProfile) ProductImagePlanningProfileShape() bool {
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) && p.PromptVersion == ProductImagePlanningPromptVersion &&
		p.OutputSchemaVersion == ProductImagePlanningSchemaVersion && ChatImageProfileShape(p) && p.BillingMode == ModelPlatformPoints
}

func (p ModelProfile) SupportsProductImagePlanningAllocation() bool {
	return p.ProductImagePlanningProfileShape() && ChatImageProfile(p) && p.CNYRatesCoverUSDTariff()
}

func MultiImageAllocation(version string) bool {
	return version == ChatImageAllocationV1 || version == ProductImagePlanningAllocationV1 || version == ProductImageTrialAllocationV1 || version == GRSaiPublicProductImageAllocationV1
}

func quoteMultiImages(input TextInputIdentity, profileDigest string, envelope []byte, promptBound, wireBound int64) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	version := ChatImageAllocationV1
	eligible := p.SupportsChatImageAllocation()
	if input.Operation == OperationProductImagePlanning {
		version, eligible = ProductImagePlanningAllocationV1, p.SupportsProductImagePlanningAllocation()
	}
	if !eligible || !input.TaskBudget.ValidFor(p) {
		return TextQuote{}, ErrTextEnvelope
	}
	if !budget.validFixedAllocation(p, version) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	upper := min(p.MaximumCompletionTokens, chatImageModelContext-promptBound, budget.TokensRemaining-promptBound)
	output, cost, points, err := fitTextOutput(1, upper, promptBound, budget, p.CostFor, p.OfficialTariff.ReserveTextMicropoints)
	if err != nil {
		return TextQuote{}, err
	}
	effective := EffectiveTextBudget{ContextInputTokens: promptBound, BillableInputTokens: promptBound,
		OutputTokens: output, WireBytes: wireBound, MaximumMicropoints: points}
	hash, err := dynamicTextInputHash(version, envelope, budget, effective, TextEstimate{})
	if err != nil {
		return TextQuote{}, err
	}
	return TextQuote{BillingMode: p.BillingMode, InputHash: hash, ProfileDigest: profileDigest, Currency: p.Currency,
		MaximumTokens: promptBound + output, MaximumCostMicros: cost, EffectiveBudget: effective}, nil
}
