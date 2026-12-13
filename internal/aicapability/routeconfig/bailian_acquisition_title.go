package routeconfig

import (
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// BailianAcquisitionTitleBinding selects a single enterprise and the exact
// current RouteConfig revision. Omitting it leaves the new sender disabled.
type BailianAcquisitionTitleBinding struct {
	OrganizationID string `json:"organizationId"`
	Revision       string `json:"revision"`
}

func (b BailianAcquisitionTitleBinding) Valid() bool {
	return ValidFact(b.OrganizationID, 128) && b.OrganizationID != credential.PlatformOwner &&
		ValidFact(b.Revision, 128) && b.Revision != NoRevision
}

func BailianAcquisitionTitleScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-bailian-acquisition-title"}
}

// BailianAcquisitionTitleApproval is the original RouteConfig owner's
// qualified use. The scope specifies ordinary Chat and manual Review.
type BailianAcquisitionTitleApproval struct {
	Enabled        bool                                  `json:"enabled"`
	OrganizationID string                                `json:"organizationId"`
	Operation      aicapability.Operation                `json:"operation"`
	ContextKind    string                                `json:"contextKind"`
	TargetLanguage string                                `json:"targetLanguage"`
	TitleOnly      bool                                  `json:"titleOnly"`
	Profile        aicapability.ModelProfile             `json:"profile"`
	PriceID        string                                `json:"priceId"`
	Policy         aicapability.SharedPlatformSendPolicy `json:"sendPolicy"`
	ValidUntil     time.Time                             `json:"validUntil"`
}
