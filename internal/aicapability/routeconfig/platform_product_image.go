package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const platformProductImageDefaultCapability = "ai.models.platform-product-image-default"
const PlatformProductImageDefaultBinding = "platform-product-image-default"

func PlatformProductImageRouteReference(connectionID string) string {
	digest := sha256.Sum256([]byte(connectionID))
	return PlatformProductImageDefaultBinding + ":" + hex.EncodeToString(digest[:])
}

func IsPlatformProductImageRouteReference(reference string) bool {
	digest, ok := strings.CutPrefix(reference, PlatformProductImageDefaultBinding+":")
	if !ok || len(digest) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

type ProductImageDefaultReader interface {
	ReadProductImageDefault(ctx context.Context, org string) (ModelQualification, string, error)
}

// PlatformProductImageDefault is the published default for product images only.
// A disabled publication explicitly withdraws the default without erasing its history.
type PlatformProductImageDefault struct {
	Enabled         bool   `json:"enabled"`
	ConnectionID    string `json:"connectionId,omitempty"`
	PriceID         string `json:"priceId,omitempty"`
	DeadlineSeconds int64  `json:"deadlineSeconds,omitempty"`
}

func PlatformProductImageDefaultScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: platformProductImageDefaultCapability}
}

func (r PlatformProductImageDefault) Validate() error {
	if !r.Enabled {
		if r != (PlatformProductImageDefault{}) {
			return ErrInvalid
		}
		return nil
	}
	if !credential.IsRegisteredConnection(r.ConnectionID) || !ValidFact(r.PriceID, 128) || r.DeadlineSeconds < 1 || r.DeadlineSeconds > 300 {
		return ErrInvalid
	}
	return nil
}
