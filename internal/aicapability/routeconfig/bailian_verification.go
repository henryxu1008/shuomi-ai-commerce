package routeconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const bailianVerificationPrefix = "ai.models.platform-bailian-verification."

func BailianVerificationScope(connection, reference string) Scope {
	identity, _ := json.Marshal([3]string{connection, reference, "qwen4-max-responses-probe-v1"})
	digest := sha256.Sum256(identity)
	return Scope{OrganizationID: credential.PlatformOwner, Capability: bailianVerificationPrefix + hex.EncodeToString(digest[:])}
}

// BailianVerification is server-owned operational evidence. It does not qualify a business purpose.
type BailianVerification struct {
	ConnectionID, CredentialReference, EndpointDigest, Model, PriceID, PriceVersion string
	Status                                                                          string
	Normal, Capped                                                                  *BailianVerificationSample
}

type BailianVerificationSample struct {
	Sent, Passed, UsageKnown  bool
	InputTokens, OutputTokens int
	RequestHash               string
	ReferenceCostMicros       int64
}
