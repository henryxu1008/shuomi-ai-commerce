package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

type PlatformProductImagePublishInput struct {
	ExpectedRevision string                        `json:"expectedRevision"`
	Default          d.PlatformProductImageDefault `json:"default"`
}

func (s *PlatformChannels) CurrentProductImageDefault(ctx context.Context) (d.Revision, error) {
	return s.currentProductImage(ctx, d.PlatformProductImageDefaultScope())
}

func (s *PlatformChannels) CurrentPlatformGRSaiProductImage(ctx context.Context) (d.Revision, error) {
	return s.currentProductImage(ctx, d.PlatformGRSaiProductImageScope())
}

func (s *PlatformChannels) CurrentPlatformGRSaiAutoFill(ctx context.Context) (d.Revision, error) {
	return s.currentProductImage(ctx, d.PlatformGRSaiAutoFillScope())
}

func (s *PlatformChannels) currentProductImage(ctx context.Context, scope d.Scope) (d.Revision, error) {
	if s == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	return currentProductImage(ctx, s.Reader, scope)
}

func currentProductImage(ctx context.Context, reader d.CurrentReader, scope d.Scope) (d.Revision, error) {
	if reader == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	r, err := reader.Current(ctx, scope)
	if err != nil {
		return d.Revision{}, err
	}
	if r.SchemaVersion != 1 || !d.ValidFact(r.ID, 128) || imagePublicationSelection(r, scope) == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	return r, nil
}

func imagePublicationSelection(r d.Revision, scope d.Scope) *d.PlatformProductImageDefault {
	p := r.Payload.PublishedProductImage(scope)
	if r.Scope != scope || p == nil {
		return nil
	}
	if scope == d.PlatformGRSaiAutoFillScope() && !p.Enabled {
		// Withdrawal retains the protected identity without retaining a price.
		if !credential.IsRegisteredConnection(p.ConnectionID) || p.PriceID != "" || p.DeadlineSeconds != 0 {
			return nil
		}
	} else if p.Validate() != nil {
		return nil
	}
	return p
}

func (s *PlatformChannels) PublishProductImageDefault(ctx context.Context, actor, key string, input PlatformProductImagePublishInput) (d.Revision, error) {
	return s.publishProductImage(ctx, actor, key, input, d.PlatformProductImageDefaultScope())
}

func (s *PlatformChannels) PublishPlatformGRSaiProductImage(ctx context.Context, actor, key string, input PlatformProductImagePublishInput) (d.Revision, error) {
	return s.publishProductImage(ctx, actor, key, input, d.PlatformGRSaiProductImageScope())
}

func (s *PlatformChannels) PublishPlatformGRSaiAutoFill(ctx context.Context, actor, key string, input PlatformProductImagePublishInput) (d.Revision, error) {
	return s.publishProductImage(ctx, actor, key, input, d.PlatformGRSaiAutoFillScope())
}

func (s *PlatformChannels) publishProductImage(ctx context.Context, actor, key string, input PlatformProductImagePublishInput, scope d.Scope) (d.Revision, error) {
	if input.Default.Validate() != nil || !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) || !d.ValidFact(input.ExpectedRevision, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	if s == nil || s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	raw, err := json.Marshal(struct {
		Actor string
		Input PlatformProductImagePublishInput
	}{actor, input})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	digest := sha256.Sum256(raw)
	return s.Writer.Publish(ctx, d.Command{
		Scope: scope, ActorID: actor, Key: key, Fingerprint: hex.EncodeToString(digest[:]),
		Input: d.Input{ExpectedRevision: input.ExpectedRevision},
	}, func(tx d.CredentialReader, revision string) (d.Payload, error) {
		selection := input.Default
		if scope == d.PlatformGRSaiAutoFillScope() {
			reader, ok := tx.(d.CurrentReader)
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			protected, err := storedGRSaiAutoFillConnection(ctx, reader)
			if err != nil {
				return d.Payload{}, err
			}
			switch {
			case !selection.Enabled && protected == "":
				return d.Payload{}, d.ErrNotFound
			case !selection.Enabled:
				selection.ConnectionID = protected
			case protected != "" && selection.ConnectionID != protected:
				return d.Payload{}, d.ErrConflict
			}
		}
		if selection.ConnectionID != "" {
			locker, ok := tx.(interface {
				LockPlatformSelection(context.Context, string) error
			})
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			if err := locker.LockPlatformSelection(ctx, selection.ConnectionID); err != nil {
				return d.Payload{}, err
			}
		}
		if selection.Enabled {
			qualify := s.qualifyProductImageDefault
			switch scope {
			case d.PlatformGRSaiProductImageScope():
				reader, ok := tx.(d.CurrentReader)
				if !ok {
					return d.Payload{}, d.ErrUnavailable
				}
				if err := s.checkManualGRSaiConnection(ctx, reader, selection.ConnectionID); err != nil {
					return d.Payload{}, err
				}
				qualify = s.qualifyManualGRSaiImagePublication
			case d.PlatformGRSaiAutoFillScope():
				reader, ok := tx.(d.CurrentReader)
				if !ok {
					return d.Payload{}, d.ErrUnavailable
				}
				manualScope := d.PlatformGRSaiProductImageScope()
				manual, err := currentProductImage(ctx, reader, manualScope)
				if err == nil {
					choice := manual.Payload.PublishedProductImage(manualScope)
					if choice.Enabled && choice.ConnectionID == selection.ConnectionID {
						return d.Payload{}, d.ErrConflict
					}
				} else if !errors.Is(err, d.ErrNotFound) {
					return d.Payload{}, err
				}
				qualify = s.qualifyPlatformGRSaiAutoFill
			case d.PlatformProductImagePlanningDefaultScope():
				qualify = s.qualifyProductImagePlanningDefault
			}
			if _, err := qualify(ctx, s.MaintainerOrganization, revision, selection); err != nil {
				return d.Payload{}, err
			}
		}
		switch scope {
		case d.PlatformGRSaiProductImageScope():
			return d.Payload{PlatformGRSaiProductImage: &input.Default}, nil
		case d.PlatformGRSaiAutoFillScope():
			return d.Payload{PlatformGRSaiAutoFill: &selection}, nil
		case d.PlatformProductImagePlanningDefaultScope():
			return d.Payload{PlatformProductImagePlanningDefault: &input.Default}, nil
		default:
			return d.Payload{PlatformProductImageDefault: &input.Default}, nil
		}
	})
}

func (s *PlatformChannels) ProductImageDefaultReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	return s.productImageReceipt(ctx, actor, key, d.PlatformProductImageDefaultScope())
}

func (s *PlatformChannels) PlatformGRSaiProductImageReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	return s.productImageReceipt(ctx, actor, key, d.PlatformGRSaiProductImageScope())
}

func (s *PlatformChannels) PlatformGRSaiAutoFillReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	return s.productImageReceipt(ctx, actor, key, d.PlatformGRSaiAutoFillScope())
}

func (s *PlatformChannels) productImageReceipt(ctx context.Context, actor, key string, scope d.Scope) (d.Revision, error) {
	if s == nil || s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	r, err := s.Writer.Receipt(ctx, scope, key)
	if err != nil {
		return d.Revision{}, err
	}
	if r.ActorID != actor || r.Key != key || imagePublicationSelection(r, scope) == nil {
		return d.Revision{}, d.ErrNotFound
	}
	return r, nil
}

// ReadProductImageDefault is configuration evidence for the dedicated own-product image consumer.
// Membership, purpose, source ownership and billing authorization are enforced by that consumer.
func (s *PlatformChannels) ReadProductImageDefault(ctx context.Context, org string) (d.ModelQualification, string, error) {
	if !d.ValidFact(org, 128) || org == credential.PlatformOwner {
		return d.ModelQualification{}, "", d.ErrInvalid
	}
	r, err := s.CurrentProductImageDefault(ctx)
	if err != nil {
		return d.ModelQualification{}, "", err
	}
	if !r.Payload.PlatformProductImageDefault.Enabled {
		return d.ModelQualification{}, "", d.ErrNotFound
	}
	q, err := s.qualifyProductImageDefault(ctx, org, r.ID, *r.Payload.PlatformProductImageDefault)
	if err != nil {
		return q, "", err
	}
	return q, q.ProfileVersion, nil
}

func (s *PlatformChannels) qualifyProductImageDefault(ctx context.Context, org, revision string, selection d.PlatformProductImageDefault) (d.ModelQualification, error) {
	if s.Catalog == nil || s.Catalog.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Registrations == nil ||
		s.Catalog.Credentials == nil || s.ProductImageMaximumMicropoints <= 0 {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	reg, err := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, selection.ConnectionID)
	if errors.Is(err, d.ErrNotFound) || errors.Is(err, credential.ErrNotFound) {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	if err != nil {
		return d.ModelQualification{}, err
	}
	if reg.Template != credential.OfficialMiniTemplate || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != selection.ConnectionID {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	metadata, err := s.Catalog.Credentials.Credential(ctx, credential.PlatformOwner, selection.ConnectionID)
	if err != nil {
		return d.ModelQualification{}, err
	}
	ref := d.ModelBindingReference{ID: d.PlatformProductImageDefaultBinding, Version: revision}
	def := Definition{
		Scope: d.Scope{OrganizationID: org, Capability: d.ImageCapability}, CredentialOwner: credential.PlatformOwner,
		ConnectionID: selection.ConnectionID, ConnectionProvider: "openai", Manufacturer: "openai", Region: "global",
		ServiceType: "image-sync", Channel: credential.OfficialOpenAIChannel, PriceID: selection.PriceID, ReferenceVersion: revision,
		Image: &ImageAdmission{
			DeadlineSeconds: selection.DeadlineSeconds, UnitVersion: aicapability.AIPointMicrounitV1,
			MaximumMicropoints: s.ProductImageMaximumMicropoints, ClientName: ref.ID, Provider: "openai", Model: aicapability.FlareImageModel,
			Endpoint: credential.OfficialOpenAIBaseURL, CredentialVersion: metadata.Reference,
		},
	}
	q, err := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryImage, ref, modelDefinitions{
		billingMode: aicapability.ModelPlatformPoints, owner: credential.PlatformOwner, label: reg.Name,
		publication: revision, values: []Definition{def},
	})
	if err != nil {
		return q, err
	}
	if !q.Ready || q.Image == nil || q.Image.CredentialReference != metadata.Reference {
		return q, d.ErrNeedsConfiguration
	}
	return q, nil
}
