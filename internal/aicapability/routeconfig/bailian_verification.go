package routeconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const bailianVerificationPrefix = "ai.models.platform-bailian-verification."

const (
	BailianStandardProbeVersion            = "qwen4-max-responses-probe-v1"
	BailianShortTaskProbeVersion           = "qwen4-max-responses-no-thinking-probe-v1"
	BailianShortTaskVerificationMode       = "short-task"
	BailianProductPlanningVerificationMode = "product-planning"
	BailianProductPlanningProbeVersion     = "qwen4-max-responses-product-planning-probe-v1"
)

const (
	BailianSellingPointsPlanVerificationMode    = "project-selling-points-plan"
	BailianSellingPointsContentVerificationMode = "project-selling-points-content"
	BailianSellingPointsContentFollowUpVersion  = "qwen4-max-responses-project-selling-points-content-v2"
)

func BailianSellingPointsProbe(mode string) (aicapability.Operation, string) {
	switch mode {
	case BailianSellingPointsPlanVerificationMode:
		return aicapability.OperationAIWorkbenchChatPlan, "qwen4-max-responses-project-selling-points-plan-v4"
	case BailianSellingPointsContentVerificationMode:
		return aicapability.OperationProductContentDecision, "qwen4-max-responses-project-selling-points-content-v1"
	}
	return "", ""
}

func BailianSellingPointsVerificationScope(connection, credentialReference, probeVersion, schemaSHA, priceID, priceVersion string) Scope {
	identity, _ := json.Marshal([6]string{connection, credentialReference, probeVersion, schemaSHA, priceID, priceVersion})
	digest := sha256.Sum256(identity)
	return Scope{OrganizationID: credential.PlatformOwner, Capability: bailianVerificationPrefix + hex.EncodeToString(digest[:])}
}

func BailianVerificationReferenceScope(reference string) (Scope, bool) {
	scope := Scope{OrganizationID: credential.PlatformOwner, Capability: reference}
	return scope, strings.HasPrefix(reference, bailianVerificationPrefix) && scope.Valid()
}

func BailianVerificationScope(connection, reference string) Scope {
	return bailianVerificationScope(connection, reference, BailianStandardProbeVersion)
}

func BailianShortTaskVerificationScope(connection, reference string) Scope {
	return bailianVerificationScope(connection, reference, BailianShortTaskProbeVersion)
}

func BailianProductPlanningVerificationScope(connection, reference string) Scope {
	return bailianVerificationScope(connection, reference, BailianProductPlanningProbeVersion)
}

func bailianVerificationScope(connection, reference, contract string) Scope {
	identity, _ := json.Marshal([3]string{connection, reference, contract})
	digest := sha256.Sum256(identity)
	return Scope{OrganizationID: credential.PlatformOwner, Capability: bailianVerificationPrefix + hex.EncodeToString(digest[:])}
}

// BailianVerification is server-owned operational evidence. It does not qualify a business purpose.
type BailianVerification struct {
	ConnectionID, CredentialReference, EndpointDigest, Model, PriceID, PriceVersion string
	Status                                                                          string
	Mode                                                                            string                `json:"Mode,omitempty"`
	ProbeVersion                                                                    string                `json:"probeVersion,omitempty"`
	SchemaSHA256                                                                    string                `json:"schemaSha256,omitempty"`
	SharedAttempt                                                                   *BailianSharedAttempt `json:"sharedAttempt,omitempty"`
	Normal, Capped                                                                  *BailianVerificationSample
}

type BailianVerificationSample struct {
	Sent, Passed, UsageKnown  bool
	InputTokens, OutputTokens int
	RequestHash               string
	ReferenceCostMicros       int64
}

// BailianSharedAttempt freezes the original dispatch identity. A nil Pending
// allows the next eligible slot to compete only while the attempt is checking.
type BailianSharedAttempt struct {
	StartID, Account, DraftRevision, ShortRevision string
	PriceFrom, PriceUntil                          time.Time
	CredentialRevision                             int64
	Tariff                                         aicapability.OfficialModelTariff
	Pending                                        *BailianPendingProbe
}

type BailianPendingProbe struct {
	Slot                                                 int
	ClaimRevision, Organization, Actor, Member, WireHash string
}
