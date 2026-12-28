package routeconfig

import (
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

type PlatformChannel struct {
	ConnectionID  string              `json:"connectionId"`
	PriceID       string              `json:"priceId"`
	Organizations []string            `json:"organizations"`
	TextModels    []PlatformTextModel `json:"textModels,omitempty"`
}

func (r PlatformChannel) Validate(connection string) error {
	if connection != r.ConnectionID || !credential.IsRegisteredConnection(connection) || len(r.Organizations) > 128 ||
		(r.PriceID != "" || len(r.Organizations) > 0) && !ValidFact(r.PriceID, 128) {
		return ErrInvalid
	}
	if len(r.TextModels) > maxPlatformTextModels || len(r.TextModels) != 0 && (r.PriceID != "" || len(r.Organizations) != 0) || !validPlatformOrganizations(r.Organizations) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, m := range r.TextModels {
		if m.Validate() != nil || !ValidFact(m.Version, 128) || !ValidFact(m.PublicationVersion, 128) || seen[m.Model] ||
			m.ProductPlanningContract != "" && m.ProductPlanningContract != aicapability.ProductPlanningSchemaVersion ||
			m.ProjectSellingPointsContract != "" && m.ProjectSellingPointsContract != aicapability.ProjectSellingPointsContractVersion {
			return ErrInvalid
		}
		seen[m.Model] = true
	}
	return nil
}

func validPlatformOrganizations(organizations []string) bool {
	if len(organizations) > 128 {
		return false
	}
	seen := map[string]bool{}
	for _, org := range organizations {
		if !ValidFact(org, 128) || org == credential.PlatformOwner || seen[org] {
			return false
		}
		seen[org] = true
	}
	return true
}
func PlatformConnection(binding string) string {
	if strings.HasPrefix(binding, "pmt-") {
		return aicapability.PlatformTextConnection(binding)
	}
	if !strings.HasPrefix(binding, "pm-") {
		return ""
	}
	connection := "uc-" + strings.TrimPrefix(binding, "pm-")
	if !credential.IsRegisteredConnection(connection) {
		return ""
	}
	return connection
}

func (r PlatformChannel) Reference() ModelBindingReference {
	digest, _ := sharedDigest(r.PriceID)
	return ModelBindingReference{ID: "pm-" + strings.TrimPrefix(r.ConnectionID, "uc-"), Version: digest}
}

func (r PlatformChannel) Allows(org string, ref ModelBindingReference) bool {
	if len(r.TextModels) == 0 {
		return ref == r.Reference() && slices.Contains(r.Organizations, org)
	}
	return slices.ContainsFunc(r.TextModels, func(model PlatformTextModel) bool {
		return ref == model.Reference(r.ConnectionID) && slices.Contains(model.Organizations, org)
	})
}

const platformRegisteredTextPrefix = "ai.models.platform-registered-text."

func PlatformRegisteredTextScope(connection string) Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: platformRegisteredTextPrefix + connection}
}

func PlatformChannelScope(connection string) Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-channel." + connection}
}
