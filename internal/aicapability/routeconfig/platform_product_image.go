package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const platformProductImageDefaultCapability = "ai.models.platform-product-image-default"
const PlatformProductImagePlanningDefaultBinding = "platform-product-image-planning-default"
const PlatformProductImageDefaultBinding = "platform-product-image-default"
const PlatformGRSaiProductImageBinding = "platform-product-image-grsai"
const PlatformGRSaiAutoFillBinding = "platform-product-image-grsai-auto-fill"

func PlatformGRSaiProductImageRouteReference(connectionID string) string {
	digest := sha256.Sum256([]byte(connectionID))
	return PlatformGRSaiProductImageBinding + ":" + hex.EncodeToString(digest[:])
}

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

func IsPlatformProductImageBinding(binding string) bool {
	return binding == PlatformProductImageDefaultBinding || IsPlatformGRSaiImageBinding(binding)
}

func IsPlatformGRSaiImageBinding(binding string) bool {
	return binding == PlatformGRSaiProductImageBinding || binding == PlatformGRSaiAutoFillBinding
}

type PlatformGRSaiProductImageReader interface {
	ReadPlatformGRSaiProductImage(ctx context.Context, org string) (ModelQualification, string, error)
}

type PlatformGRSaiAutoFillReader interface {
	ReadPlatformGRSaiAutoFill(ctx context.Context, org string) (ModelQualification, string, error)
}

func PlatformGRSaiProductImageScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-product-image-grsai-option"}
}

func PlatformGRSaiAutoFillScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-product-image-grsai-auto-fill"}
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

func PlatformProductImagePlanningDefaultScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-product-image-planning-default"}
}

func (p Payload) PublishedProductImage(scope Scope) *PlatformProductImageDefault {
	switch scope {
	case PlatformProductImagePlanningDefaultScope():
		return p.PlatformProductImagePlanningDefault
	case PlatformGRSaiProductImageScope():
		return p.PlatformGRSaiProductImage
	case PlatformGRSaiAutoFillScope():
		return p.PlatformGRSaiAutoFill
	case PlatformProductImageDefaultScope():
		return p.PlatformProductImageDefault
	default:
		return nil
	}
}
