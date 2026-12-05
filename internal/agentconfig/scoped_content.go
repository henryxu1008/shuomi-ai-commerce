package agentconfig

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// IsShortDescriptionPilotPrompt also recognizes historical tasks for the
// no-resume guard. Only the current version can enter the model.
func IsShortDescriptionPilotPrompt(prompt string) bool {
	return prompt == ShortDescriptionPilotPromptVersion || prompt == "product-content-short-description-pilot-v1"
}

func ValidContentPrompt(prompt string, ref agent.WorkbenchContextRef) bool {
	return ref.Absent() && prompt == ContentPromptVersion ||
		ref.Valid() && (prompt == ScopedContentPromptVersion || prompt == ShortDescriptionPilotPromptVersion)
}

// ScopedContentProfile is the registered prompt variant of the currently
// admitted content route. Its model, prices and bounds remain those of that
// route. A scoped request must still prove its exact Workbench command.
func ScopedContentProfile(profile aicapability.ModelProfile) aicapability.ModelProfile {
	if profile.PromptVersion == ContentPromptVersion && profile.OutputSchemaVersion == ContentActionVersion {
		profile.PromptVersion = ScopedContentPromptVersion
	}
	return profile
}
