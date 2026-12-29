package routeconfig

import (
	"context"
	"errors"
	"sort"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

type TextChoiceInput struct {
	ExpectedRevision string                `json:"expectedRevision"`
	Reference        ModelBindingReference `json:"reference"`
	Quote            string                `json:"quote"`
}

type TextChoiceView struct {
	Revision string        `json:"revision"`
	Current  *ModelOption  `json:"current,omitempty"`
	Purposes []string      `json:"purposes,omitempty"`
	Options  []ModelOption `json:"options"`
}

func (q ModelQualification) TextChoiceToken() (string, error) {
	if q.Category != ModelCategoryText || !q.Ready {
		return "", ErrNeedsConfiguration
	}
	return sharedDigest(struct {
		Org     string
		Ref     ModelBindingReference
		Price   aicapability.OfficialModelTariff
		Profile string
	}{q.OrganizationID, q.Reference, q.Price, q.ProfileVersion})
}

func textOption(q ModelQualification) ModelOption {
	option := ModelOption{Category: q.Category, Reference: q.Reference, Channel: q.Channel, ChannelName: q.ChannelName, Model: q.Model, Source: q.Source, Ready: q.Ready, Reason: q.Reason}
	if q.Ready {
		if q.CommerceConfiguration != nil && q.Source == "enterprise" {
			option.ConfigurationOnly, option.BillingMode = true, aicapability.ModelUsageOnly
			return option
		}
		if q.Text != nil {
			option.BillingMode = q.Text.BillingMode
		}
		if q.Price.Valid() {
			option.Price = &q.Price
		}
		option.Quote, _ = q.TextChoiceToken()
	}
	return option
}

func readSharedSnapshot(ctx context.Context, reader CurrentReader, scope Scope) (SharedModelSelection, string, error) {
	r, err := reader.Current(ctx, scope)
	if errors.Is(err, ErrNotFound) {
		return SharedModelSelection{SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1}, NoRevision, nil
	}
	if err != nil {
		return SharedModelSelection{}, "", err
	}
	if r.Scope != scope || !validSharedRevision(r) || r.Payload.SharedModels.Validate() != nil {
		return SharedModelSelection{}, "", ErrInvalid
	}
	return *r.Payload.SharedModels, r.ID, nil
}

func (s *SharedModelService) TextChoices(ctx context.Context, org string) (TextChoiceView, error) {
	if s == nil || s.Repository == nil || s.Catalog == nil || !ValidFact(org, 128) {
		return TextChoiceView{}, ErrUnavailable
	}
	choice, version, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return TextChoiceView{}, err
	}
	result := TextChoiceView{Revision: version, Options: []ModelOption{}}
	if choice.Text.ID != "" {
		q, err := s.textDefault(ctx, org, choice.Text)
		if err != nil {
			return TextChoiceView{}, err
		}
		if q.Reason == "PLATFORM_ACCESS_WITHDRAWN" || q.Reason == "PLATFORM_BINDING_REPLACED" || q.Reason == "PLATFORM_CHANNEL_UNAVAILABLE" {
			q.ChannelName, q.Model = choice.TextChannelName, choice.TextModel
		}
		current := textOption(q)
		result.Current = &current
	}
	enabled := s.EnabledPurposes(org)
	purposes, _ := choice.choicePurposes(enabled)
	for _, p := range purposes {
		if retiredPlanningChoice(enabled, p) {
			continue
		}
		if p == string(aicapability.OperationCommerceGoalDecision) {
			separate, e := s.separateChat(ctx, org, choice)
			if e != nil {
				return TextChoiceView{}, e
			}
			if separate {
				continue
			}
		}
		if p == ProductTitlePurpose && choice.hasTitleOverrides() {
			// A single pre-existing title pin only protects its own consumer.
			for _, title := range []string{titleOptimization, aicapability.ContentTitle} {
				if _, specified := choice.modelChoice(title); !specified {
					result.Purposes = append(result.Purposes, title)
				}
			}
			continue
		}
		if generationPurpose(p) || p == ManualProductImagePurpose {
			continue
		}
		if _, specified := choice.modelChoice(p); !specified && purposeCategory(choiceOperation(p)) == ModelCategoryText {
			result.Purposes = append(result.Purposes, p)
		}
	}
	sort.Strings(result.Purposes)
	options, err := s.optionsForCategory(ctx, org, ModelCategoryText)
	if err != nil {
		return TextChoiceView{}, err
	}
	for _, option := range options {
		if option.Category != ModelCategoryText {
			continue
		}
		q, err := s.textDefault(ctx, org, option.Reference)
		if err != nil {
			return TextChoiceView{}, err
		}
		if q.Ready {
			result.Options = append(result.Options, textOption(q))
		}
	}
	return result, nil
}

func (s *SharedModelService) ChooseText(ctx context.Context, org, actor, key string, input TextChoiceInput) (Revision, error) {
	if s == nil || s.Repository == nil || !ValidFact(org, 128) || !ValidFact(actor, 128) || !ValidFact(key, 128) ||
		!ValidFact(input.ExpectedRevision, 128) || !validReference(input.Reference) || !ValidFact(input.Quote, 128) {
		return Revision{}, ErrInvalid
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	fingerprint, err := sharedDigest(struct {
		Operation string
		Scope     Scope
		Actor     string
		Input     TextChoiceInput
	}{"choose-text", scope, actor, input})
	if err != nil {
		return Revision{}, err
	}
	return s.Repository.Publish(ctx, Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: fingerprint, Input: Input{ExpectedRevision: input.ExpectedRevision}},
		func(tx CredentialReader, _ string) (Payload, error) {
			reader, ok := tx.(CurrentReader)
			if !ok {
				// The bound store supplies its scoped transaction reader.
				if tx != nil {
					return Payload{}, ErrUnavailable
				}
				reader = s.Repository
			}
			old, version, err := readSharedSnapshot(ctx, reader, scope)
			if err != nil {
				return Payload{}, err
			}
			if version != input.ExpectedRevision {
				return Payload{}, ErrConflict
			}
			if err := lockModelChoice(ctx, tx, org, input.Reference); err != nil {
				return Payload{}, err
			}
			qualified, err := s.textDefault(ctx, org, input.Reference)
			if err != nil {
				return Payload{}, err
			}
			token, err := qualified.TextChoiceToken()
			if err != nil {
				return Payload{}, err
			}
			if token != input.Quote {
				return Payload{}, ErrConflict
			}
			old.SchemaVersion, old.Text = 2, input.Reference
			old.TextChannelName, old.TextModel = qualified.ChannelName, qualified.Model
			return Payload{SharedModels: &old}, nil
		})
}

func lockModelChoice(ctx context.Context, tx CredentialReader, org string, ref ModelBindingReference) error {
	connection, owned := PlatformConnection(ref.ID), OwnedTextConnection(ref)
	if conn := CommerceActionConnection(ref); conn != "" {
		owned = conn
	}
	if conn := chatVisionConnection(ref); conn != "" {
		if aicapability.IsScopedCommandID("um-vision-", ref.ID) {
			owned = conn
		} else {
			connection = conn
		}
	}
	if connection != "" {
		locker, ok := tx.(interface {
			LockPlatformSelection(context.Context, string) error
		})
		if !ok {
			return ErrUnavailable
		}
		if err := locker.LockPlatformSelection(ctx, connection); err != nil {
			return err
		}
	}
	if conn := owned; conn != "" {
		locker, ok := tx.(interface {
			LockRegisteredChatCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error)
		})
		if !ok {
			return ErrUnavailable
		}
		reg, meta, err := locker.LockRegisteredChatCredential(ctx, org, conn)
		if err != nil {
			return err
		}
		if !meta.OwnedTextAccount() || meta.OrganizationID != org || meta.ConnectionID != conn || !reg.Matches(meta) {
			return ErrNeedsConfiguration
		}
		return nil
	}
	if IsManagedBindingID(ref.ID) {
		locker, ok := tx.(interface {
			LockManagedSelection(context.Context, string, string) error
		})
		if !ok {
			return ErrUnavailable
		}
		if err := locker.LockManagedSelection(ctx, org, ref.ID); err != nil {
			return err
		}
	}

	return nil
}

func (s *SharedModelService) optionsForCategory(ctx context.Context, org string, category ModelCategory) ([]ModelOption, error) {
	readOptions := s.Catalog.Options
	if textCatalog, ok := s.Catalog.(interface {
		TextOptions(context.Context, string) ([]ModelOption, error)
	}); ok && category == ModelCategoryText {
		readOptions = textCatalog.TextOptions
	}

	return readOptions(ctx, org)
}
