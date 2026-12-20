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
const platformTextDescriptionCapability = "ai.models.platform-text-description"
const platformTextSellingPointsCapability = "ai.models.platform-text-selling-points"

func PlatformTextDefaultScope() Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: "ai.models.platform-text-default"}
}

func PlatformTextTitleScope(org string) Scope {
	return Scope{OrganizationID: org, Capability: platformTextTitleCapability}
}

func PlatformTextDescriptionScope(org string) Scope {
	return Scope{OrganizationID: org, Capability: platformTextDescriptionCapability}
}

func PlatformTextSellingPointsScope(org string) Scope {
	return Scope{OrganizationID: org, Capability: platformTextSellingPointsCapability}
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

// PlatformTextPurposeGrant binds one enterprise and purpose to a publication.
// Its RouteConfig scope determines the purpose.
type PlatformTextPurposeGrant struct {
	Enabled             bool                  `json:"enabled"`
	PublicationRevision string                `json:"publicationRevision"`
	Model               ModelBindingReference `json:"model"`
	ValidUntil          time.Time             `json:"validUntil"`
}

// PlatformTextTitleGrant retains the existing title publication type.
type PlatformTextTitleGrant = PlatformTextPurposeGrant

// ReadEnterprisePurposeChoice distinguishes an absent choice at its authoritative
// source from a read failure. Qualification happens only after this read.

func ReadEnterprisePurposeChoice(ctx context.Context, reader CurrentReader, catalog SharedModelCatalog, org, purpose string) (ModelBindingReference, error) {
	if purpose != "" && aicapability.PurposeOperation(purpose) != aicapability.OperationProductContentDecision {
		return ModelBindingReference{}, ErrInvalid
	}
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
	service := SharedModelService{Catalog: catalog}
	if service.titleConsumerClosed(org, purpose, *rev.Payload.SharedModels) || service.combinedBlocked(org, purpose, *rev.Payload.SharedModels) {
		return ModelBindingReference{}, ErrNeedsConfiguration
	}
	return rev.Payload.SharedModels.effective(purpose, ModelCategoryText).reference(ModelCategoryText)
}
