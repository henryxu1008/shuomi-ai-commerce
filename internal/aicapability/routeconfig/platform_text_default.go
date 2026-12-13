package routeconfig

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const PlatformTextDefaultBinding = "platform-text-default"
const platformTextTitleCapability = "ai.models.platform-text-title"

func PlatformTextDefaultScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-text-default"}
}

func PlatformTextTitleScope(org string) Scope {
	return Scope{OrganizationID: org, Capability: platformTextTitleCapability}
}

// PlatformTextDefault publishes one shared text route. A disabled publication
// retains its connection identity so old readers cannot regain its credential.
// The consumer supplies the prompt and output schema.
type PlatformTextDefault struct {
	Enabled    bool                                  `json:"enabled"`
	Profile    aicapability.ModelProfile             `json:"profile"`
	PriceID    string                                `json:"priceId"`
	Policy     aicapability.SharedPlatformSendPolicy `json:"sendPolicy"`
	ValidUntil time.Time                             `json:"validUntil"`
}

func PlatformTextDefaultReference(revision string) ModelBindingReference {
	return ModelBindingReference{ID: PlatformTextDefaultBinding, Version: revision}
}

// PlatformTextTitleGrant applies only to its enterprise scope and publication.
// Disabling one enterprise leaves the shared model and other grants intact.
type PlatformTextTitleGrant struct {
	Enabled             bool                  `json:"enabled"`
	PublicationRevision string                `json:"publicationRevision"`
	Model               ModelBindingReference `json:"model"`
	ValidUntil          time.Time             `json:"validUntil"`
}

// ReadEnterpriseTextChoice distinguishes an absent choice at its authoritative
// source from a read failure. Qualification happens only after this read.
func ReadEnterpriseTextChoice(ctx context.Context, reader CurrentReader, org string) (ModelBindingReference, error) {
	if reader == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) || org == credential.PlatformOwner {
		return ModelBindingReference{}, ErrUnavailable
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	rev, err := reader.Current(ctx, scope)
	if errors.Is(err, ErrNotFound) {
		return ModelBindingReference{}, nil
	}
	if err != nil {
		return ModelBindingReference{}, err
	}
	if rev.Scope != scope || !validSharedRevision(rev) {
		return ModelBindingReference{}, ErrInvalid
	}
	return rev.Payload.SharedModels.reference(ModelCategoryText)
}
