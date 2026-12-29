package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

const SharedModelCapability = "ai.models.enterprise"

type ModelCategory string

const (
	ModelCategoryText       ModelCategory = "text"
	ModelCategoryImage      ModelCategory = "image-generation"
	ModelCategoryMultimodal ModelCategory = "multimodal"
)

type ModelBindingReference struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// SharedModelSelection contains choices only. Mutable prices, FX and secrets
// belong to their original owners and are resolved again for each execution.
type SharedModelSelection struct {
	SchemaVersion   int                                    `json:"schemaVersion"`
	UnitVersion     string                                 `json:"unitVersion"`
	DefaultChannel  string                                 `json:"defaultChannel,omitempty"`
	Text            ModelBindingReference                  `json:"text,omitzero"`
	Image           ModelBindingReference                  `json:"image,omitzero"`
	Multimodal      ModelBindingReference                  `json:"multimodal,omitzero"`
	TextChannelName string                                 `json:"textChannelName,omitempty"`
	TextModel       string                                 `json:"textModel,omitempty"`
	ModelPurposes   map[string]PurposeSelection            `json:"modelPurposes,omitempty"`
	ImagePurposes   map[ImageModelPurpose]PurposeSelection `json:"imagePurposes,omitempty"`
}

func ValidModelChoicePurpose(p string) bool {
	return p == ProductTitlePurpose || generationPurpose(p) || p == ArtworkPurpose || p == ManualProductImagePurpose || choiceOperation(p) != ""
}
func (s SharedModelSelection) Validate() error {
	if _, unified := s.ModelPurposes[ProductTitlePurpose]; unified && s.hasTitleOverrides() {
		return ErrInvalid
	}
	if (s.SchemaVersion != 1 && s.SchemaVersion != 2) || s.UnitVersion != aicapability.AIPointMicrounitV1 || (s.SchemaVersion == 1 || s.DefaultChannel != "") && !ValidFact(s.DefaultChannel, 128) || len(s.TextChannelName) > 512 || len(s.TextModel) > 128 {
		return ErrInvalid
	}
	for _, ref := range []ModelBindingReference{s.Text, s.Image, s.Multimodal} {
		if CommerceActionConnection(ref) != "" {
			return ErrInvalid
		}
		if !(s.SchemaVersion == 2 && ref == (ModelBindingReference{})) && !validReference(ref) {
			return ErrInvalid
		}
	}
	for purpose, choice := range s.ModelPurposes {
		if CommerceActionConnection(choice.Reference) != "" && purpose != string(aicapability.OperationCommerceGoalDecision) {
			return ErrInvalid
		}
		if !ValidModelChoicePurpose(purpose) || !validReference(choice.Reference) || !ValidFact(choice.Model, 128) || len(choice.ChannelName) > 512 {
			return ErrInvalid
		}
	}
	for purpose, choice := range s.ImagePurposes {
		if CommerceActionConnection(choice.Reference) != "" {
			return ErrInvalid
		}
		if !purpose.Valid() || !validReference(choice.Reference) || !ValidFact(choice.Model, 128) || len(choice.ChannelName) > 512 {
			return ErrInvalid
		}
	}
	return nil
}

func validReference(ref ModelBindingReference) bool {
	return ValidFact(ref.ID, 64) && ValidFact(ref.Version, 128)
}

func (s SharedModelSelection) reference(category ModelCategory) (ModelBindingReference, error) {
	if s.Validate() != nil {
		return ModelBindingReference{}, ErrInvalid
	}
	switch category {
	case ModelCategoryText:
		return s.Text, nil
	case ModelCategoryImage:
		return s.Image, nil
	case ModelCategoryMultimodal:
		return s.Multimodal, nil
	default:
		return ModelBindingReference{}, ErrInvalid
	}
}

func sharedDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", ErrInvalid
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

func (s SharedModelSelection) CategoryDigest(category ModelCategory) (string, error) {
	ref, err := s.reference(category)
	if err != nil {
		return "", err
	}
	return sharedDigest(struct {
		SchemaVersion int
		Unit, Channel string
		Category      ModelCategory
		Reference     ModelBindingReference
	}{1, s.UnitVersion, s.DefaultChannel, category, ref})
}

// ModelQualification is a non-secret, use-time result from trusted admission.
// A concrete catalog must verify every opened consumer, current credentials,
// applicable price/FX and conservative bounds. The service never infers these
// from a model name, a saved choice or caller-provided readiness.
type ModelQualification struct {
	SourceVersion     string `json:"-"`
	CommerceFXMicros  int64  `json:"-"`
	CommerceFXVersion string `json:"-"`
	// Display-only default suggestion: no actual registered model has this identity.
	UnregisteredPlaceholder          bool                                         `json:"-"`
	CommerceConfiguration            *CommerceActionConfiguration                 `json:"-"`
	PlainChatReady                   bool                                         `json:"-"`
	CredentialOwner                  string                                       `json:"-"`
	Source                           string                                       `json:"source,omitempty"`
	ChannelName                      string                                       `json:"channelName,omitempty"`
	OrganizationID                   string                                       `json:"organizationId"`
	Category                         ModelCategory                                `json:"category"`
	Reference                        ModelBindingReference                        `json:"reference"`
	Channel                          string                                       `json:"channel"`
	Model                            string                                       `json:"model"`
	Ready                            bool                                         `json:"ready"`
	Reason                           string                                       `json:"reason"`
	BoundEvidenceVersion             string                                       `json:"boundEvidenceVersion"`
	ProfileVersion                   string                                       `json:"profileVersion"`
	Price                            aicapability.OfficialModelTariff             `json:"price"`
	Text                             *aicapability.ModelProfile                   `json:"-"`
	TextProfiles                     map[string]aicapability.ModelProfile         `json:"-"`
	TextCapacities                   map[string]aicapability.TextCapacityEvidence `json:"-"`
	ProductPlanningReady             bool                                         `json:"-"`
	StrictProductPlanningBounds      aicapability.PlanningTokenBounds             `json:"-"`
	ProjectSellingPointsPublished    bool                                         `json:"-"`
	ProjectSellingPointsProofVersion string                                       `json:"-"`
	ProjectSellingPointsReady        bool                                         `json:"-"`
	Image                            *ImageProfile                                `json:"-"`

	TextPurposeSpendLimits map[string]aicapability.TextPurposeSpendLimits `json:"-"`
}

type SharedCategoryReader interface {
	ReadCategory(context.Context, string, ModelCategory) (ModelQualification, string, error)
}

type ModelOption struct {
	SourceVersion     string                            `json:"sourceVersion,omitempty"`
	ConfigurationOnly bool                              `json:"configurationOnly,omitempty"`
	PlainChatReady    bool                              `json:"plainChatReady,omitempty"`
	BillingMode       aicapability.ModelBillingMode     `json:"billingMode,omitempty"`
	Source            string                            `json:"source,omitempty"`
	Quote             string                            `json:"quote,omitempty"`
	ChannelName       string                            `json:"channelName,omitempty"`
	Category          ModelCategory                     `json:"category"`
	Reference         ModelBindingReference             `json:"reference"`
	Channel           string                            `json:"channel"`
	Model             string                            `json:"model"`
	Ready             bool                              `json:"ready"`
	Reason            string                            `json:"reason,omitempty"`
	Price             *aicapability.OfficialModelTariff `json:"price,omitempty"`
}
type SharedModelOptions interface {
	Options(context.Context, string) ([]ModelOption, error)
}

type SharedModelCatalog interface {
	SharedModelOptions
	ValidateDefaultChannel(context.Context, string, string) error
	QualifyModel(context.Context, string, ModelCategory, ModelBindingReference) (ModelQualification, error)
}

type SharedModelPreview struct {
	Ready  bool                 `json:"ready"`
	Models []ModelQualification `json:"models"`
}

type SharedModelInput struct {
	VisionQuote      string               `json:"visionQuote,omitempty"`
	ExpectedRevision string               `json:"expectedRevision"`
	Selection        SharedModelSelection `json:"selection"`
}

// SharedModelService reuses the original revision/current transaction and
// receipt repository. It does not dispatch, grant permissions or mint resources.
// HTTP/runtime callers must first obtain verified identity and fresh authority.
type SharedModelService struct {
	ArtworkOrganization  string
	RegisteredChat       *RegisteredChatSettings
	Repository           Repository
	PurposeSelectionOnly bool
	Catalog              SharedModelCatalog
}

func (s *SharedModelService) qualify(ctx context.Context, org string, category ModelCategory, ref ModelBindingReference) (ModelQualification, error) {
	if s == nil || s.Catalog == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) {
		return ModelQualification{}, ErrUnavailable
	}
	if category == ModelCategoryMultimodal && chatVisionConnection(ref) != "" {
		return s.visionQualification(ctx, org, ref, false)
	}
	q, err := s.Catalog.QualifyModel(ctx, org, category, ref)
	return validateModelQualification(org, category, ref, q, err)
}

func validateModelQualification(org string, category ModelCategory, ref ModelBindingReference, q ModelQualification, err error) (ModelQualification, error) {
	if err != nil {
		return ModelQualification{}, err
	}
	if q.CommerceConfiguration != nil {
		return ModelQualification{}, ErrInvalid
	}
	if q.OrganizationID != org || q.Category != category || q.Reference != ref || !ValidFact(q.Channel, 128) || !ValidFact(q.Model, 128) {
		return ModelQualification{}, ErrInvalid
	}
	sharedVision := category == ModelCategoryMultimodal && q.Text != nil && q.Text.ClientName == ref.ID && (q.Text.SharedChatVision() || q.Text.SharedProductVision())
	usageOnly := (category == ModelCategoryText && IsManagedBindingID(ref.ID) || sharedVision) && q.Source == "enterprise" &&
		q.Text != nil && q.Text.BillingMode == aicapability.ModelUsageOnly && q.Price == (aicapability.OfficialModelTariff{})
	if q.Ready && (!ValidFact(q.ProfileVersion, 128) || !usageOnly && (q.Price.Validate() != nil || !q.Price.MatchesWireModel(q.Model) || q.Price.Channel != q.Channel || !q.Price.IsReferenceEstimate() && !q.Price.IsReferenceImageEstimate() && !ValidFact(q.BoundEvidenceVersion, 128))) {
		q.Ready, q.Reason = false, "DEPENDENCY_MISSING"
	}
	referenceVision := sharedVision || category == ModelCategoryMultimodal && q.Text != nil && aicapability.SingleImageProfile(*q.Text)
	if q.Ready && (q.Price.IsReferenceEstimate() && category != ModelCategoryText && !referenceVision || q.Price.IsReferenceImageEstimate() && category != ModelCategoryImage) {
		q.Ready, q.Reason = false, "METERING_MAPPING_NOT_ADMITTED"
	}
	if q.Ready {
		valid := false
		if category == ModelCategoryImage && q.Image != nil && q.Text == nil {
			n, e := q.Image.Billing.ReservationMicropoints(q.Model)
			valid = e == nil && n == q.Image.Points && q.Image.Model == q.Model && q.Image.Billing.OfficialTariff == q.Price && q.Image.PriceVersion == q.Price.PriceVersion
		} else if category != ModelCategoryImage && q.Text != nil && q.Image == nil {
			valid = q.Text.Validate() == nil && q.Text.ModelID == q.Model && q.Text.OfficialTariff == q.Price && (q.Text.BillingMode == aicapability.ModelUsageOnly) == usageOnly
		}
		if !valid {
			q.Ready, q.Reason = false, "CONSUMER_NOT_QUALIFIED"
		}
	}
	if q.Ready {
		q.Reason = ""
	} else if !ValidFact(q.Reason, 64) {
		q.Reason = "DEPENDENCY_MISSING"
	}
	return q, nil
}

func (s *SharedModelService) Preview(ctx context.Context, org string, selection SharedModelSelection) (SharedModelPreview, error) {
	return s.preview(ctx, org, selection, false)
}
func (s *SharedModelService) preview(ctx context.Context, org string, selection SharedModelSelection, refresh bool) (SharedModelPreview, error) {
	if selection.Validate() != nil {
		return SharedModelPreview{}, ErrInvalid
	}
	if s == nil || s.Catalog == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) {
		return SharedModelPreview{}, ErrUnavailable
	}
	if selection.DefaultChannel != "" {
		if err := s.Catalog.ValidateDefaultChannel(ctx, org, selection.DefaultChannel); err != nil {
			return SharedModelPreview{}, err
		}
	}
	out := SharedModelPreview{Ready: true, Models: make([]ModelQualification, 0, 3)}
	for _, category := range []ModelCategory{ModelCategoryText, ModelCategoryImage, ModelCategoryMultimodal} {
		ref, _ := selection.reference(category)
		if ref == (ModelBindingReference{}) {
			out.Ready = false
			continue
		}
		var q ModelQualification
		var err error
		if refresh && category == ModelCategoryText {
			q, err = s.textDefault(ctx, org, ref)
		} else if refresh && category == ModelCategoryMultimodal && chatVisionConnection(ref) != "" {
			q, err = s.visionQualification(ctx, org, ref, true)
		} else {
			q, err = s.qualify(ctx, org, category, ref)
		}
		if err != nil {
			return SharedModelPreview{}, err
		}
		out.Ready = out.Ready && q.Ready
		out.Models = append(out.Models, q)
	}
	return out, nil
}

func (s *SharedModelService) Publish(ctx context.Context, org, actor, key string, input SharedModelInput) (Revision, error) {
	if s == nil || s.Repository == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) || !ValidFact(actor, 128) || !ValidFact(key, 128) || !ValidFact(input.ExpectedRevision, 128) || input.Selection.Validate() != nil || len(input.Selection.ImagePurposes) != 0 || input.Selection.ModelPurposes != nil {
		return Revision{}, ErrInvalid
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	fingerprint, err := sharedDigest(struct {
		Scope Scope
		Actor string
		Input SharedModelInput
	}{scope, actor, input})
	if err != nil {
		return Revision{}, err
	}
	// Repository.Publish checks the original receipt before invoking build,
	// then commits one complete payload under its existing CAS transaction.
	cmd := Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: fingerprint, Input: Input{ExpectedRevision: input.ExpectedRevision}}
	return s.Repository.Publish(ctx, cmd, func(transaction CredentialReader, _ string) (Payload, error) {
		if s.Catalog == nil {
			return Payload{}, ErrUnavailable
		}
		restricted := s.PurposeSelectionOnly || input.Selection.SchemaVersion == 2
		var prior *SharedModelSelection
		reader, ok := transaction.(CurrentReader)
		if !ok && transaction == nil {
			reader, ok = s.Repository, true
		}
		if input.ExpectedRevision != NoRevision {
			if !ok {
				return Payload{}, ErrUnavailable
			}
			current, err := reader.Current(ctx, scope)
			if err != nil {
				return Payload{}, err
			}
			if current.Payload.SharedModels == nil || current.ID != input.ExpectedRevision {
				return Payload{}, ErrConflict
			}
			prior = current.Payload.SharedModels
			restricted = restricted || prior.SchemaVersion == 2
		}
		if err := s.CheckSharedImage(org, prior, input.Selection.Image); err != nil {
			return Payload{}, err
		}
		if restricted {
			if prior == nil && input.ExpectedRevision == NoRevision {
				prior = &SharedModelSelection{SchemaVersion: 2, UnitVersion: aicapability.AIPointMicrounitV1}
				if input.Selection.Image == (ModelBindingReference{}) && input.Selection.Multimodal == (ModelBindingReference{}) {
					return Payload{}, ErrInvalid
				}
			}
			if prior == nil || input.Selection.SchemaVersion != 2 || input.Selection.Text != prior.Text ||
				input.Selection.DefaultChannel != prior.DefaultChannel || input.Selection.TextChannelName != prior.TextChannelName ||
				input.Selection.TextModel != prior.TextModel {
				return Payload{}, ErrConflict
			}
		} else if PlatformConnection(input.Selection.Text.ID) != "" {
			return Payload{}, ErrInvalid
		}
		if !restricted && IsManagedBindingID(input.Selection.Text.ID) {
			if err := lockModelChoice(ctx, transaction, org, input.Selection.Text); err != nil {
				return Payload{}, err
			}
		}
		if input.changedVision(prior) {
			if err := lockModelChoice(ctx, transaction, org, input.Selection.Multimodal); err != nil {
				if errors.Is(err, ErrNeedsConfiguration) && input.VisionQuote != "" {
					return Payload{}, ErrConflict
				}
				return Payload{}, err
			}
		}
		options, err := s.Catalog.Options(ctx, org)
		if err != nil {
			return Payload{}, err
		}
		for _, category := range []ModelCategory{ModelCategoryText, ModelCategoryImage, ModelCategoryMultimodal} {
			ref, _ := input.Selection.reference(category)
			if restricted {
				original, err := prior.reference(category)
				if err != nil {
					return Payload{}, err
				}
				if original == ref {
					continue
				}
				if ref == (ModelBindingReference{}) || category == ModelCategoryText {
					return Payload{}, ErrInvalid
				}
			}
			if category == ModelCategoryMultimodal && chatVisionConnection(ref) != "" {
				// Validated by the fresh, locked projection below, never by enumeration alone.
				continue
			}
			found := false
			for _, option := range options {
				if option.Category == category && option.Reference == ref {
					if option.Reason == "MODEL_BINDING_DISABLED" || option.Reason == "CHANNEL_DISABLED" {
						reader, ok := transaction.(interface {
							Current(context.Context, Scope) (Revision, error)
						})
						if !ok {
							return Payload{}, ErrUnavailable
						}
						current, err := reader.Current(ctx, scope)
						if errors.Is(err, ErrNotFound) {
							return Payload{}, ErrNeedsConfiguration
						}
						if err != nil || current.Payload.SharedModels == nil {
							return Payload{}, ErrUnavailable
						}
						previous, err := current.Payload.SharedModels.reference(category)
						if err != nil || previous != ref {
							return Payload{}, ErrNeedsConfiguration
						}
					}
					found = true
					break
				}
			}
			if !found {
				return Payload{}, ErrNeedsConfiguration
			}
		}
		preview, err := s.Preview(ctx, org, input.Selection)
		if err == nil {
			err = input.CheckVision(prior, preview)
		}
		if err != nil {
			return Payload{}, err
		}
		// A complete valid choice snapshot is not execution admission. Each
		// consumer fresh-qualifies its own category in ReadCategory.
		selection := input.Selection
		if prior != nil {
			selection.ImagePurposes = prior.ImagePurposes
			selection.ModelPurposes = prior.ModelPurposes
		}
		return Payload{SharedModels: &selection}, nil
	})
}

// ReadCategory fresh-qualifies only the required category. Other category
// changes cannot silently replace this model or invalidate its unchanged choice.
// This remains configuration evidence, not a provider dispatch authorization.
func (s *SharedModelService) ReadCategory(ctx context.Context, org string, category ModelCategory) (ModelQualification, string, error) {
	return s.readCategory(ctx, org, category, "")
}

// ReadProductImagePlanning uses the platform publication bound to this
// purpose. It never changes the enterprise's general multimodal choice.
func (s *SharedModelService) ReadProductImagePlanning(ctx context.Context, org string) (ModelQualification, string, error) {
	if s == nil || !ValidFact(org, 128) {
		return ModelQualification{}, "", ErrUnavailable
	}
	catalog, ok := s.Catalog.(interface {
		QualifyProductImagePlanning(context.Context, string) (ModelQualification, error)
	})
	if !ok {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	q, err := catalog.QualifyProductImagePlanning(ctx, org)
	if err != nil {
		return q, "", err
	}
	if !q.Ready {
		return q, "", ErrNeedsConfiguration
	}
	q, err = validateModelQualification(org, ModelCategoryMultimodal, q.Reference, q, nil)
	return q, q.ProfileVersion, err
}

func (s *SharedModelService) ReadProjectPlan(ctx context.Context, org string) (ModelQualification, string, error) {
	return s.ReadModelPurpose(ctx, org, aicapability.OperationAIWorkbenchProjectPlan, "")
}

func (s *SharedModelService) readCategory(ctx context.Context, org string, category ModelCategory, purpose string) (ModelQualification, string, error) {
	if s == nil || s.Repository == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) {
		return ModelQualification{}, "", ErrUnavailable
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	r, err := s.Repository.Current(ctx, scope)
	if err != nil {
		return ModelQualification{}, "", err
	}
	p := r.Payload
	if r.Scope != scope || !validSharedRevision(r) {
		return ModelQualification{}, "", ErrInvalid
	}
	if s.contentChoiceBlocked(org, purpose, *p.SharedModels) {
		return ModelQualification{}, "", ErrNeedsConfiguration
	}
	// Never substitute a purpose-only reference into the generic category
	// selection, even temporarily. Its separate qualification is intentional.
	if chosen, explicit := p.SharedModels.modelChoice(purpose); purpose == string(aicapability.OperationCommerceGoalDecision) && explicit && CommerceActionConnection(chosen.Reference) != "" {
		if p.SharedModels.Validate() != nil {
			return ModelQualification{}, "", ErrInvalid
		}
		q, e := s.qualifyPurpose(ctx, org, purpose, chosen.Reference)
		if e != nil {
			return q, "", e
		}
		if !q.Ready {
			return q, "", ErrNeedsConfiguration
		}
		digest, e := purposeQuote(q, purpose)
		return q, digest, e
	}
	choice := p.SharedModels.effective(purpose, category)
	ref, err := choice.reference(category)
	if err != nil {
		return ModelQualification{}, "", err
	}
	if ref == (ModelBindingReference{}) {
		return ModelQualification{}, "", ErrNotFound
	}
	_, explicit := p.SharedModels.modelChoice(purpose)
	if purpose == string(aicapability.OperationCommerceGoalDecision) && !explicit {
		action, handled, e := s.defaultConversation(ctx, org, choice)
		if e != nil {
			return action, "", e
		}
		if handled {
			if !action.Ready || action.CommerceConfiguration == nil {
				return action, "", ErrNeedsConfiguration
			}
			digest, e := purposeQuote(action, purpose)
			return action, digest, e
		}
	}
	authorizedPurpose := purpose != "" && (explicit || purpose == string(aicapability.OperationCommerceGoalDecision))
	if !explicit && purpose != "" && category == ModelCategoryText && registeredText(ref) && slices.Contains(s.EnabledPurposes(org), purpose) {
		// A named, enabled consumer may use a scoped registration. Existing
		// general routes retain their own admission even outside this menu.
		authorizedPurpose = true
	}
	q, err := s.readPurposeBase(ctx, org, category, ref, authorizedPurpose, s.usesTitleScope(org, purpose))
	if err == nil && purpose != "" {
		q, err = s.forPurpose(ctx, org, aicapability.PurposeOperation(purpose), q)
	}
	if err != nil {
		return ModelQualification{}, "", err
	}
	if !q.Ready {
		return q, "", ErrNeedsConfiguration
	}
	if q.CommerceConfiguration != nil {
		if !explicit {
			return q, "", ErrNeedsConfiguration
		}
		digest, e := purposeQuote(q, purpose)
		return q, digest, e
	}
	digest, err := q.routeRevision(choice, category)
	return q, digest, err
}

// TextReplyRevision reconstructs the exact revision recorded by a successful
// execution. A different selected model does not invalidate the original
// model's reply, but a change in any bound fact does. It grants no access.
func (q ModelQualification) TextReplyRevision(ctx context.Context, reader CurrentReader) (string, error) {
	if !q.Ready || q.Category != ModelCategoryText || !ValidFact(q.OrganizationID, 128) {
		return "", ErrNeedsConfiguration
	}
	if q.CommerceConfiguration != nil {
		if _, err := validateCommerceActionConfiguration(q.OrganizationID, q.Reference, q); err != nil {
			return "", err
		}
		return purposeQuote(q, string(aicapability.OperationCommerceGoalDecision))
	}
	if reader == nil {
		return "", ErrUnavailable
	}
	choice, _, err := readSharedSnapshot(ctx, reader, Scope{OrganizationID: q.OrganizationID, Capability: SharedModelCapability})
	if err != nil {
		return "", err
	}
	choice.Text = q.Reference
	if err := choice.Validate(); err != nil {
		return "", err
	}
	return q.routeRevision(choice, ModelCategoryText)
}

func (q ModelQualification) routeRevision(choice SharedModelSelection, category ModelCategory) (string, error) {
	choiceDigest, _ := choice.CategoryDigest(category)
	priceDigest, _ := q.Price.Digest()
	return sharedDigest(struct {
		Organization, Choice, Price, Profile, Bound string
	}{q.OrganizationID, choiceDigest, priceDigest, q.ProfileVersion, q.BoundEvidenceVersion})
}

func (s *SharedModelService) Current(ctx context.Context, org string) (Revision, SharedModelPreview, error) {
	if s == nil || s.Repository == nil || !ValidFact(org, 128) {
		return Revision{}, SharedModelPreview{}, ErrUnavailable
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	r, err := s.Repository.Current(ctx, scope)
	if err != nil {
		return r, SharedModelPreview{}, err
	}
	p := r.Payload
	if r.Scope != scope || r.SchemaVersion != 1 || p.SharedModels == nil || p.PlatformPrices != nil || p.Image != nil || p.Text != nil || p.Optional || p.BindingID != "" || p.CredentialVersion != "" || p.Rates != (Rates{}) {
		return Revision{}, SharedModelPreview{}, ErrInvalid
	}
	preview, err := s.preview(ctx, org, *p.SharedModels, true)
	return r, preview, err
}

func validSharedRevision(r Revision) bool {
	p := r.Payload
	return r.SchemaVersion == 1 && p.SharedModels != nil && p.PlatformPrices == nil && p.PlatformChannel == nil && p.Text == nil && p.Image == nil && !p.Optional && p.BindingID == "" && p.CredentialVersion == "" && p.Rates == (Rates{})
}
