package routeconfig

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// The per-account publication is independent of the immutable text model
// registration. Changing one grant does not invalidate unrelated choices.
const abilityPrefix = "ai.models.platform-abilities."

func ModelAbilityScope(conn string) Scope {
	return Scope{OrganizationID: cred.PlatformOwner, Capability: abilityPrefix + conn}
}

type ModelAbilityGrant struct {
	Model        string `json:"model"`
	Ability      string `json:"ability"`
	Organization string `json:"organization"`
	Proof        string `json:"proof"`
	Version      string `json:"version"`
}
type ModelAbilityPublication struct {
	ConnectionID string              `json:"connectionId"`
	Grants       []ModelAbilityGrant `json:"grants"`
}

func (p ModelAbilityPublication) Valid(conn string) bool {
	if p.ConnectionID != conn || !cred.IsRegisteredConnection(conn) || len(p.Grants) > 128 {
		return false
	}
	seen := map[[3]string]bool{}
	for _, g := range p.Grants {
		k := [3]string{g.Model, g.Ability, g.Organization}
		if seen[k] || !ai.ValidRegisteredPlatformTextModel(g.Model) || !ValidFact(g.Proof, 128) || !ValidFact(g.Version, 128) || g.Version == NoRevision || !cred.ValidID(g.Organization) || g.Organization == cred.PlatformOwner ||
			(g.Ability != "vision" && g.Ability != "generation" && g.Ability != "editing") {
			return false
		}
		seen[k] = true
	}
	return true
}
func (p ModelAbilityPublication) Allows(org, model, ability, proof string) bool {
	if !p.Valid(p.ConnectionID) {
		return false
	}
	for _, g := range p.Grants {
		if g.Organization == org && g.Model == model && g.Ability == ability && g.Proof == proof {
			return true
		}
	}
	return false
}
