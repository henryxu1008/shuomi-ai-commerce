package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	ChatImageAllocationV1  = "chat-image-allocation-v1"
	chatImageModelContext  = int64(400_000)
	ChatImageAdapterPolicy = "openai-mini-chat-vision-v1"
	ChatImagePromptVersion = "ai-workbench-chat-images-v1"
	ChatImageAnswerVersion = "ai-workbench-chat-image-answer-v1"
	MaximumChatImages      = 4
	MaximumChatImageBytes  = 2 << 20
	MaximumChatImageWire   = 3 << 20
)

// ValidChatImages applies the group limit without relaxing any single image limit.
// Position matters: the caller must preserve the slice in the quote and on the wire.
func ValidChatImages(images []SingleImageInput) bool {
	if len(images) == 0 || len(images) > MaximumChatImages {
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

func quoteChatImages(input TextInputIdentity, profileDigest string, envelope []byte, promptBound, wireBound int64) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	if !p.SupportsChatImageAllocation() || !input.TaskBudget.ValidFor(p) {
		return TextQuote{}, ErrTextEnvelope
	}
	if !budget.validFixedAllocation(p, ChatImageAllocationV1) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	upper := min(p.MaximumCompletionTokens, chatImageModelContext-promptBound, budget.TokensRemaining-promptBound)
	output, cost, points, err := fitTextOutput(1, upper, promptBound, budget, p.CostFor, p.OfficialTariff.ReserveTextMicropoints)
	if err != nil {
		return TextQuote{}, err
	}
	effective := EffectiveTextBudget{ContextInputTokens: promptBound, BillableInputTokens: promptBound,
		OutputTokens: output, WireBytes: wireBound, MaximumMicropoints: points}
	hash, err := dynamicTextInputHash(ChatImageAllocationV1, envelope, budget, effective, TextEstimate{})
	if err != nil {
		return TextQuote{}, err
	}
	return TextQuote{BillingMode: p.BillingMode, InputHash: hash, ProfileDigest: profileDigest, Currency: p.Currency,
		MaximumTokens: promptBound + output, MaximumCostMicros: cost, EffectiveBudget: effective}, nil
}
