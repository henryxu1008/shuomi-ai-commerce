package einomodel

import (
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// DashScopeDeepSeekV41FlashNonThinkingPolicy fixes the request semantics of
// this exact provider/model pair. ModelProfile includes this version in its
// digest and quote; changing it requires a new quote and route admission.
const DashScopeDeepSeekV41FlashNonThinkingPolicy = "dashscope-deepseek-v4.1-flash-nonthinking-v1"

func validFixedAdapterPolicy(adapter AdapterKind, provider, modelID, policy string) bool {
	if aicapability.SharedVisionPolicy(policy) {
		if provider != "openai" && provider != "bailian" {
			p, ok := providerpreset.PlatformTextService(provider)
			return ok && p.SupportsVision() && validPresetAdapter(adapter, provider, modelID)
		}
		return adapter == AdapterOpenAICompatible && aicapability.ValidRegisteredPlatformTextModel(modelID)
	}
	if adapter == AdapterGRSaiGenerateContent || (policy == GRSaiProductVisionPolicy || policy == aicapability.GRSaiPublicProductImageAdapterPolicy) {
		return adapter == AdapterGRSaiGenerateContent && provider == "grsai" && modelID == GRSaiProductVisionModel && (policy == GRSaiProductVisionPolicy || policy == aicapability.GRSaiPublicProductImageAdapterPolicy)
	}
	if adapter == AdapterGRSaiResponses || policy == GRSaiResponsesPolicy {
		return adapter == AdapterGRSaiResponses && provider == "grsai" && policy == GRSaiResponsesPolicy
	}
	if adapter == AdapterOpenAIResponses || OfficialOpenAIResponsesPolicy(policy) {
		return adapter == AdapterOpenAIResponses && provider == "openai" && (policy == OpenAIResponsesPolicy && modelID == credential.OpenAIResponsesModel ||
			policy == OpenAIRegisteredResponsesPolicy && aicapability.ValidRegisteredPlatformTextModel(modelID) ||
			policy == aicapability.PlatformOpenAITextPolicy && modelID != aicapability.OpenAIFixedMiniDiagnosticModel && aicapability.ValidRegisteredPlatformTextModel(modelID))
	}
	if policy == aicapability.PlatformOpenAITextPolicy {
		return false
	}
	bailianPolicy := IsBailianBusinessResponsesPolicy(policy) || bailianNonThinkingPolicy(policy) || policy == aicapability.BailianProjectSellingPointsPolicy
	if adapter == AdapterBailianResponses || bailianPolicy {
		return adapter == AdapterBailianResponses && provider == credential.BailianResponsesProvider &&
			modelID == credential.BailianResponsesModel && bailianPolicy
	}
	switch policy {
	case aicapability.PlatformPresetTextPolicy:
		return validPresetAdapter(adapter, provider, modelID)
	case aicapability.PlatformBailianTextPolicy:
		return adapter == AdapterOpenAICompatible && provider == credential.BailianResponsesProvider && aicapability.ValidRegisteredPlatformTextModel(modelID)
	case aicapability.RegisteredPlainResponsesPolicy:
		return adapter == AdapterOpenAICompatible && provider == "openai" && aicapability.ValidRegisteredPlainChatModel(modelID)
	case aicapability.RegisteredPlainChatPolicy:
		return adapter == AdapterOpenAICompatible && (provider == "openai" || provider == "openai-compatible") && aicapability.ValidRegisteredPlainChatModel(modelID)
	case aicapability.BailianProductVisionPolicy:
		return adapter == AdapterOpenAICompatible && provider == credential.BailianResponsesProvider && modelID == aicapability.BailianProductVisionModel
	case TitlePilotOpenAIAdapterPolicy, OpenAIMiniTextAdapterPolicy, OwnedDecisionPolicy, RegisteredCompatibleMiniPolicy, aicapability.ChatImageAdapterPolicy:
		return adapter == AdapterOpenAICompatible && provider == "openai" && modelID == aicapability.SingleImageMiniModel
	case aicapability.EinoGeminiTextPolicy, aicapability.EinoGeminiImagePolicy:
		return adapter == AdapterGoogleGenerateContent && provider == "google" && validGeminiModelID(modelID)
	case aicapability.EinoQwenTextPolicy, aicapability.EinoQwenImagePolicy:
		return adapter == AdapterQwenCompatible && provider == "DASHSCOPE"
	case aicapability.EinoClaudeTextPolicy:
		return adapter == AdapterClaudeNative && provider == "anthropic"
	case aicapability.EinoOpenAIImagePolicy:
		return adapter == AdapterOpenAICompatible
	}
	if adapter == AdapterGoogleGenerateContent || adapter == AdapterQwenCompatible || strings.HasPrefix(policy, "eino-") {
		return false
	}
	if policy == aicapability.SingleImageMiniAdapterPolicy {
		return adapter == AdapterOpenAICompatible && provider == "openai" && modelID == aicapability.SingleImageMiniModel
	}
	selectedModel := strings.EqualFold(provider, "DASHSCOPE") && modelID == "deepseek-v4.1-flash"
	if selectedModel || policy == DashScopeDeepSeekV41FlashNonThinkingPolicy {
		return selectedModel && provider == "DASHSCOPE" && adapter == AdapterOpenAICompatible && policy == DashScopeDeepSeekV41FlashNonThinkingPolicy
	}
	return true
}
