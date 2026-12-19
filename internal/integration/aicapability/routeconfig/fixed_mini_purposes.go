package routeconfiguration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// FixedMiniPurposes is deployment admission, never an enterprise grant or selection.
type FixedMiniPurposes struct {
	OrganizationID     string `json:"organizationId"`
	ConnectionID       string `json:"connectionId"`
	CredentialRevision int64  `json:"credentialRevision"`
	PriceID            string `json:"priceId"`
}

func (a FixedMiniPurposes) Valid() bool {
	return credential.ValidID(a.OrganizationID) && a.OrganizationID != credential.PlatformOwner && credential.IsRegisteredConnection(a.ConnectionID) && a.CredentialRevision > 0 && d.ValidFact(a.PriceID, 128)
}

// templates supplies one definition per active text consumer in capability order.
// Bind both spend limits together so planning and content freeze the same route.
func (a FixedMiniPurposes) restrict(r *modelDefinitions, reg credential.Registration, m credential.Metadata, p d.PlatformChannel) bool {
	if !a.Valid() || a.PriceID != p.PriceID || a.CredentialRevision != m.Revision || reg.Template != credential.OfficialMiniTemplate || !reg.Matches(m) || len(r.values) != 4 {
		return false
	}
	var selected []Definition
	for _, def := range r.values {
		profile := def.Text.ShapeProfile()
		switch ai.Operation(def.Scope.Capability) {
		case ai.OperationProductResearchDecision, ai.OperationProductSelectionDecision:
			if profile.AdapterPolicyVersion != ai.OwnedDecisionPolicy || profile.BillingMode != ai.ModelUsageOnly {
				return false
			}
		case ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision:
			if !profile.SupportsMiniTextAllocation() || profile.Currency != "USD" || profile.BillingMode == ai.ModelUsageOnly {
				return false
			}
			def.Text.AdmittedCredentialVersion = m.Reference
			selected = append(selected, def)
		default:
			return false
		}
	}
	if len(selected) != 2 {
		return false
	}
	raw, err := json.Marshal(struct {
		Scope       FixedMiniPurposes
		Definitions []Definition
	}{a, selected})
	if err != nil {
		return false
	}
	digest := sha256.Sum256(raw)
	for i := range selected {
		selected[i].BoundEvidenceVersion = hex.EncodeToString(digest[:])
	}
	r.fixedMiniPurposes, r.values = true, selected
	return true
}
