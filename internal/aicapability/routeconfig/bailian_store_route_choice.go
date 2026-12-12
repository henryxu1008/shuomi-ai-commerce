package routeconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// BailianStoreRouteChoiceApproval is the platform owner's current approval for
// System One on ordinary Chat /intent. A disabled revision withdraws it.
type BailianStoreRouteChoiceApproval struct {
	Enabled           bool                    `json:"enabled"`
	OrganizationID    string                  `json:"organizationId,omitempty"`
	Operation         aicapability.Operation  `json:"operation,omitempty"`
	Capability        aicapability.Capability `json:"capability,omitempty"`
	Model             string                  `json:"model,omitempty"`
	Region            string                  `json:"region,omitempty"`
	Adapter           string                  `json:"adapter,omitempty"`
	UsageVersion      string                  `json:"usageVersion,omitempty"`
	ConnectionID      string                  `json:"connectionId,omitempty"`
	CredentialVersion string                  `json:"credentialVersion,omitempty"`
	EndpointDigest    string                  `json:"endpointDigest,omitempty"`
	Account           string                  `json:"account,omitempty"`
	PriceID           string                  `json:"priceId,omitempty"`
	PriceVersion      string                  `json:"priceVersion,omitempty"`
	ValidUntil        time.Time               `json:"validUntil,omitempty"`
}

// StoreRouteChoiceApprovalVersion binds a published or previewed approval to its complete target.
func StoreRouteChoiceApprovalVersion(approval BailianStoreRouteChoiceApproval) string {
	approval.ValidUntil = approval.ValidUntil.UTC()
	facts, err := json.Marshal(approval)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(facts)
	return hex.EncodeToString(digest[:])
}

func BailianStoreRouteChoiceApprovalScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-bailian-store-route-choice"}
}

func (a BailianStoreRouteChoiceApproval) Valid() bool {
	if !a.Enabled {
		return a == (BailianStoreRouteChoiceApproval{})
	}
	digest, err := hex.DecodeString(a.EndpointDigest)
	return ValidFact(a.OrganizationID, 128) && a.OrganizationID != credential.PlatformOwner &&
		a.Operation == aicapability.OperationAIWorkbenchStoreRoute && a.Capability == aicapability.CapabilityDecision &&
		a.Model == aicapability.BailianSystemOneChoiceModel && a.Region == credential.BailianResponsesRegion &&
		a.Adapter == aicapability.BailianSystemOneChoiceAdapter && a.UsageVersion == aicapability.BailianSystemOneChoiceUsageV1 &&
		credential.IsRegisteredConnection(a.ConnectionID) && ValidFact(a.CredentialVersion, 128) &&
		err == nil && len(digest) == 32 && hex.EncodeToString(digest) == a.EndpointDigest &&
		ValidFact(a.Account, 128) && ValidFact(a.PriceID, 64) && ValidFact(a.PriceVersion, 128) && !a.ValidUntil.IsZero()
}
