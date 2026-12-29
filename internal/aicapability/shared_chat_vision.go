package aicapability

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const (
	SharedChatVisionPolicy    = "shared-chat-vision-v1"
	SharedProductVisionPolicy = "shared-product-vision-v1"
	ImageAnalysisPrompt       = "product-image-analysis-v1"
	ImageAnalysisResult       = "image-analysis-result-v1"
	OwnIntakeImagePrompt      = "own-product-intake-prompt-v3"
	OwnIntakeImageResult      = "own-product-intake-candidate-v3"
)

func SharedVisionPolicy(policy string) bool {
	return policy == SharedChatVisionPolicy || policy == SharedProductVisionPolicy
}

// A model choice never authorizes an operation. The consumer's exact prompt,
// result and identity must all agree with the proof at every invocation.
func VisionPurpose(prompt, schema string) Operation {
	switch {
	case prompt == ChatImagePromptVersion && schema == ChatImageAnswerVersion:
		return OperationAIWorkbenchChatImages
	case prompt == ImageAnalysisPrompt && schema == ImageAnalysisResult:
		return OperationProductImageAnalysis
	case prompt == OwnIntakeImagePrompt && schema == OwnIntakeImageResult:
		return OperationOwnProductIntake
	}
	return ""
}

func (p ModelProfile) sharedVisionShape() bool {
	owned := p.BillingMode == ModelUsageOnly
	op := VisionPurpose(p.PromptVersion, p.OutputSchemaVersion)
	if op == "" || (op == OperationAIWorkbenchChatImages) != (p.AdapterPolicyVersion == SharedChatVisionPolicy) ||
		!ValidRegisteredPlatformTextModel(p.ModelID) || !IsScopedCommandID("uc-", p.ConnectionID) || !validTextDigest(p.EndpointIdentityDigest) ||
		p.MaximumPromptTokens <= SingleImagePromptTokenBound || p.MaximumCompletionTokens < 16 || p.MaximumCompletionTokens > 4096 ||
		p.ImagePromptTokenEstimate != 0 || p.OwnedTextEvidence != "" || p.OwnedTextSnapshot != "" ||
		owned && (!IsScopedCommandID("um-vision-", p.ClientName) || op != OperationAIWorkbenchChatImages) ||
		!owned && (!IsScopedCommandID("vision-", p.ClientName) || p.BillingMode != ModelPlatformPoints) {
		return false
	}
	if op == OperationAIWorkbenchChatImages {
		if p.MaximumOutputBytes > 16<<10 || !owned && p.Currency != "USD" {
			return false
		}
	} else if p.Currency != "USD" && p.Currency != "CNY" || p.MaximumPromptTokens <= SingleImagePromptTokenBound+1024 {
		return false
	}
	switch p.ProviderID {
	case "openai":
		return p.AdapterKind == "openai-compatible" && p.UsageMappingVersion == "openai-text-v1" && p.OwnedInferenceDigest == "" && ValidRegisteredPlatformTextModel(p.VisionSnapshot)
	case "bailian":
		return p.AdapterKind == "openai-compatible" && p.UsageMappingVersion == ReferenceTextTotalsV1 && p.VisionSnapshot == "" && p.MaximumCompletionTokens >= 16+BailianPlainChatVerificationOutputTolerance &&
			(owned && validTextDigest(p.OwnedInferenceDigest) && p.OwnedInferenceDigest != p.EndpointIdentityDigest || !owned && p.OwnedInferenceDigest == "")
	}
	desc, ok := providerpreset.PlatformTextService(p.ProviderID)
	endpoint := sha256.Sum256([]byte(desc.BaseURL()))
	return ok && desc.SupportsVision() && p.AdapterKind == desc.Protocol && p.UsageMappingVersion == ReferenceTextTotalsV1 && p.VisionSnapshot == "" && p.OwnedInferenceDigest == "" && p.ThinkingMode == "" && p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:])
}

func (p ModelProfile) SharedChatVision() bool {
	return p.AdapterPolicyVersion == SharedChatVisionPolicy && p.validSharedVision()
}

func (p ModelProfile) SharedProductVision() bool {
	return p.AdapterPolicyVersion == SharedProductVisionPolicy && p.validSharedVision()
}

func (p ModelProfile) validSharedVision() bool {
	if p.Validate() != nil {
		return false
	}
	if p.BillingMode == ModelUsageOnly {
		return true
	}
	t := p.OfficialTariff
	if t.UsageVersion != p.UsageMappingVersion {
		return false
	}
	switch p.ProviderID {
	case "openai":
		if t.Channel != "openai-direct" || t.Currency != "USD" || t.Model != p.VisionSnapshot {
			return false
		}
	case "bailian":
		if t.Channel != providerpreset.PlatformBailianTextSetup || t.Currency != "CNY" || t.Model != p.ModelID || t.WireModel != "" {
			return false
		}
	default:
		desc, ok := providerpreset.PlatformTextProfile(t.Channel)
		if !ok || !desc.SupportsVision() || desc.BillingService != p.ProviderID || t.Currency != desc.Currency || t.Model != p.ModelID || t.WireModel != "" {
			return false
		}
	}
	if p.Currency == t.Currency {
		return t.Rates.InputText == p.InputMicrosPerMillion && t.Rates.OutputText == p.OutputMicrosPerMillion
	}
	if p.Currency == "CNY" {
		i, o, e := t.cnyTextRates()
		return e == nil && p.InputMicrosPerMillion >= i && p.OutputMicrosPerMillion >= o
	}
	// The current FX owner freezes the conservative USD cost of CNY channels.
	return p.Currency == "USD" && t.Currency == "CNY"
}

// Each protocol has a bounded single-image input. Keep the old 3001-token
// floor. Count native patches before any possible resizing discount.
func (p ModelProfile) visionTokens(i SingleImageInput) int64 {
	floor := SingleImagePromptEstimate(p)
	if !SharedVisionPolicy(p.AdapterPolicyVersion) {
		return floor
	}
	x, y := int64(i.Width), int64(i.Height)
	switch p.ProviderID {
	case "openai":
		// Low detail can still bill 32px patches. Round up the largest
		// documented multiplier (2.46) and ignore any resizing discount.
		// https://developers.openai.com/api/docs/guides/images-vision
		return max(floor, 3*((x+31)/32)*((y+31)/32)+1)
	case "anthropic":
		// https://platform.claude.com/docs/en/build-with-claude/vision
		return max(floor, ((x+27)/28)*((y+27)/28))
	case "google":
		// A 384px grid overcounts the standard 768px tiles for larger images.
		// https://ai.google.dev/gemini-api/docs/image-understanding
		return max(floor, 258*((x+383)/384)*((y+383)/384))
	default:
		return floor
	}
}

func (p ModelProfile) visionDimensions(image SingleImageInput) bool {
	if !SharedVisionPolicy(p.AdapterPolicyVersion) {
		return true
	}
	switch p.ProviderID {
	case "openai", "anthropic", "google":
		return true
	default:
		return int64(image.Width)*int64(image.Height) <= 1<<20
	}
}
