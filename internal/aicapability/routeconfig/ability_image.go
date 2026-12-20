package routeconfig

import (
	"context"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const PresetImageProtocol = "provider-image-single-v1"

func SynchronousImage(protocol string) bool {
	return protocol == OpenAIAbilityImageProtocol || protocol == PresetImageProtocol
}

const OpenAIAbilityImageProtocol = "openai-ability-image-low-v1"
const AbilityImageProtocol = "dashscope-image-count-v1"

// Server-only projection. Only the binding and revision identify a user choice.
type AbilityImageOption struct {
	BindingID, RevisionID, Ability, CredentialOwner, BaseURL, ChannelName string
	Credential                                                            credential.Metadata
	Profile                                                               ImageProfile
}

type AbilityImageReader interface {
	ReadAbilityImages(context.Context, string) ([]AbilityImageOption, error)
}

func AbilityImageBinding(ability, owner, connection, model string) string {
	if (ability != "generation" && ability != "editing") || !credential.ValidID(owner) || !credential.IsRegisteredConnection(connection) || !ai.ValidRegisteredPlatformTextModel(model) {
		return ""
	}
	return ai.ScopedCommandID(ability+"-", AbilityImageProtocol, owner, connection, model)
}

func ImageBindingAbility(id string) string {
	for _, kind := range []string{"generation", "editing"} {
		if ai.IsScopedCommandID(kind+"-", id) {
			return kind
		}
	}
	return ""
}
