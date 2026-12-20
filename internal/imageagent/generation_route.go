package imageagent

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// Only complete, explicitly admitted routes may enter an immutable quote or intent.
func validGenerationRoute(provider, model, protocol string) bool {
	return GenerationRouteQuality(provider, model, protocol) != ""
}

// GenerationRouteQuality is the fixed quality of an admitted exact route.
// The existing quote and intent fields freeze this value without changing
// historical metadata serialization or allowing a client-selected quality.
func GenerationRouteQuality(provider, model, protocol string) string {
	if aicapability.PresetImageProvider(provider) && protocol == d.PresetImageProtocol && aicapability.ValidRegisteredPlatformTextModel(model) {
		return "low"
	}
	if provider == "openai" && protocol == d.OpenAIAbilityImageProtocol && aicapability.ValidRegisteredPlatformTextModel(model) {
		return "low"
	}
	if provider == "bailian" && protocol == d.AbilityImageProtocol && aicapability.ValidRegisteredPlatformTextModel(model) {
		return "auto"
	}
	if provider == "openai" && model == aicapability.FlareImageModel && protocol == aicapability.FlareImageProtocol {
		return "auto"
	}
	if provider == "grsai" && protocol == "grsai-json-sync-v1" {
		switch model {
		case "gpt-image-2-vip":
			return "medium"
		case "gpt-image-2.5":
			return "auto"
		}
	}
	if provider == "bailian" && protocol == "dashscope-image-sync-v1" && (model == "qwen-image-3.0" || model == "qwen-image-3.0-pro") {
		return "auto"
	}
	return ""
}

func validateGenerationRouteInput(m GenerationProviderMetadata, input SlotExecutionInput) error {
	if input.ImageSet != nil {
		if err := ValidateImageMethodDispatch(input.ImageSet.Method); err != nil {
			return err
		}
	}
	if m.Provider == "openai" && m.Model == aicapability.FlareImageModel && m.Protocol == aicapability.FlareImageProtocol {
		e := m.Billing.ReferenceEstimate
		if !m.ImageQuote().UsesOwnedFlare() && (e.Validate() != nil || !m.Billing.OfficialTariff.IsReferenceImageEstimate()) {
			return ErrBudgetQuoteUnavailable
		}
		prompt := ""
		if input.Artwork != nil {
			prompt = input.Artwork.Prompt
		} else if input.Slot.Recipe != nil {
			prompt = input.Slot.Recipe.Prompt
			if input.ImageMethodText != "" {
				var err error
				prompt, err = ComposeImageMethodPrompt(prompt, input.ImageMethodText)
				if err != nil {
					return err
				}
			}
			if m.ImageQuote().UsesOwnedFlare() {
				return validateOwnedFlareInput(m.ImageQuote(), prompt, input.Slot.Recipe.References)
			}
			if err := validateFlareImageReferences(e, input.Slot.Recipe.References); err != nil {
				return err
			}
		}
		if len(prompt) > e.MaximumPromptBytes {
			return ErrValidation
		}
		return nil
	}
	if m.Provider != "bailian" && !d.SynchronousImage(m.Protocol) {
		return nil
	}
	var prompt string
	if input.Artwork != nil {
		prompt = input.Artwork.Prompt
	} else if input.Slot.Recipe != nil {
		prompt = input.Slot.Recipe.Prompt
		if input.ImageMethodText != "" {
			var err error
			prompt, err = ComposeImageMethodPrompt(prompt, input.ImageMethodText)
			if err != nil {
				return err
			}
		}
		refs := input.Slot.Recipe.References
		if d.SynchronousImage(m.Protocol) {
			return validateOpenAIAbilityEdit(prompt, refs)
		}
		if len(refs) < 1 || len(refs) > 3 {
			return ErrValidation
		}
		var total int64
		for _, ref := range refs {
			total += ref.Bytes
			if ref.Bytes <= 0 || ref.Bytes > 10<<20 || total > 16<<20 || ref.Width < 1 || ref.Height < 1 || ref.Width > 8000 || ref.Height > 8000 || ref.Width > 10*ref.Height || ref.Height > 10*ref.Width || ref.MediaType != "image/png" && ref.MediaType != "image/jpeg" {
				return ErrValidation
			}
		}
	}
	if len(prompt) > 16<<10 || d.SynchronousImage(m.Protocol) && (len(prompt) == 0 || len(prompt) > 4096) {
		return ErrValidation
	}
	return nil
}

func validateOpenAIAbilityEdit(prompt string, refs []ImageSourceObservation) error {
	if len(prompt) == 0 || len(prompt) > 4096 || len(refs) != 1 || refs[0].MediaType != "image/jpeg" && refs[0].MediaType != "image/png" {
		return ErrValidation
	}
	return validateFlareLimits(1, 10<<20, 16<<20, refs)
}

func validateFlareImageReferences(estimate aicapability.ReferenceImageEstimate, refs []ImageSourceObservation) error {
	return validateFlareLimits(estimate.MaximumReferenceImages, estimate.MaximumReferenceBytes, estimate.MaximumReferencePixels, refs)
}

func validateOwnedFlareInput(q ImageGenerationQuote, prompt string, refs []ImageSourceObservation) error {
	p := aicapability.ManualFlareProfile(q.ProductImageReferenceLimit())
	if !q.Valid() || !q.UsesOwnedFlare() || len(prompt) > p.MaximumPromptBytes {
		return ErrValidation
	}
	for _, ref := range refs {
		if ref.MediaType != "image/jpeg" && ref.MediaType != "image/png" {
			return ErrValidation
		}
	}
	return validateFlareLimits(p.MaximumReferences, int64(p.MaximumBytes), int64(p.MaximumPixels), refs)
}
func validateFlareLimits(maxImages int, maxBytes, maxPixels int64, refs []ImageSourceObservation) error {
	if len(refs) < 1 || len(refs) > maxImages {
		return ErrValidation
	}
	var bytes, pixels int64
	for _, ref := range refs {
		if ref.Bytes <= 0 || ref.Bytes > maxBytes || ref.Width < 1 || ref.Width > 8192 || ref.Height < 1 || ref.Height > 8192 {
			return ErrValidation
		}
		bytes += ref.Bytes
		pixels += int64(ref.Width) * int64(ref.Height)
		if bytes > maxBytes || pixels > maxPixels {
			return ErrValidation
		}
	}
	return nil
}
