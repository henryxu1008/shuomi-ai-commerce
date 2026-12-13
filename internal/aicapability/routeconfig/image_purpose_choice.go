package routeconfig

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

type ImageModelPurpose string

const (
	ProductImagePlanningPurpose   ImageModelPurpose = ImageModelPurpose(aicapability.OperationProductImagePlanning)
	ProductImageSingleFillPurpose ImageModelPurpose = "product.image.single-fill"
)

func (p ImageModelPurpose) Valid() bool {
	return p == ProductImagePlanningPurpose || p == ProductImageSingleFillPurpose
}

type ImagePurposeSelection struct {
	Reference   ModelBindingReference `json:"reference"`
	Model       string                `json:"model"`
	ChannelName string                `json:"channelName,omitempty"`
}

type ImagePurposePair struct {
	Planning   ModelQualification
	SingleFill ModelQualification
}

type ImagePurposeCatalog interface {
	QualifiedImagePurposePair(context.Context, string) (ImagePurposePair, error)
}

func (p ImagePurposePair) model(purpose ImageModelPurpose) ModelQualification {
	if purpose == ProductImagePlanningPurpose {
		return p.Planning
	}
	return p.SingleFill
}

func (p ImagePurposePair) matches(selected map[ImageModelPurpose]ImagePurposeSelection) bool {
	for purpose, selection := range selected {
		if p.model(purpose).Reference != selection.Reference {
			return false
		}
	}
	return true
}

func (p ImagePurposePair) token(org string, purpose ImageModelPurpose) (string, error) {
	return sharedDigest(struct {
		Organization string
		Purpose      ImageModelPurpose
		Planning     ModelBindingReference
		Fill         ModelBindingReference
		Profiles     [2]string
	}{org, purpose, p.Planning.Reference, p.SingleFill.Reference,
		[2]string{p.Planning.ProfileVersion, p.SingleFill.ProfileVersion}})
}

func (s *SharedModelService) qualifiedImagePurposePair(ctx context.Context, org string) (ImagePurposePair, error) {
	catalog, ok := s.Catalog.(ImagePurposeCatalog)
	if !ok {
		return ImagePurposePair{}, ErrNeedsConfiguration
	}
	pair, err := catalog.QualifiedImagePurposePair(ctx, org)
	if err != nil {
		return ImagePurposePair{}, err
	}
	if pair.Planning.Reference.ID != PlatformProductImagePlanningDefaultBinding || pair.SingleFill.Reference.ID != PlatformGRSaiProductImageBinding {
		return ImagePurposePair{}, ErrNeedsConfiguration
	}
	for _, q := range []ModelQualification{pair.Planning, pair.SingleFill} {
		if !q.Ready || q.OrganizationID != org || !validReference(q.Reference) ||
			!ValidFact(q.Model, 128) || !ValidFact(q.ProfileVersion, 128) || len(q.ChannelName) > 512 {
			return ImagePurposePair{}, ErrNeedsConfiguration
		}
	}
	return pair, nil
}

type ImagePurposeChoice struct {
	Purpose       ImageModelPurpose      `json:"purpose"`
	Selected      *ImagePurposeSelection `json:"selected,omitempty"`
	Option        *ImagePurposeSelection `json:"option,omitempty"`
	Qualification string                 `json:"qualification,omitempty"`
	Unavailable   bool                   `json:"unavailable"`
}

type ImagePurposeChoiceView struct {
	Revision string               `json:"revision"`
	Choices  []ImagePurposeChoice `json:"choices"`
}

func (s *SharedModelService) ImagePurposeChoices(ctx context.Context, org string) (ImagePurposeChoiceView, error) {
	if s == nil || s.Repository == nil || !ValidFact(org, 128) {
		return ImagePurposeChoiceView{}, ErrUnavailable
	}
	old, version, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return ImagePurposeChoiceView{}, err
	}
	pair, err := s.qualifiedImagePurposePair(ctx, org)
	available := err == nil
	if !available && !errors.Is(err, ErrNeedsConfiguration) && !errors.Is(err, ErrNotFound) {
		return ImagePurposeChoiceView{}, err
	}
	view := ImagePurposeChoiceView{Revision: version, Choices: make([]ImagePurposeChoice, 0, 2)}
	for _, purpose := range []ImageModelPurpose{ProductImagePlanningPurpose, ProductImageSingleFillPurpose} {
		q := pair.model(purpose)
		row := ImagePurposeChoice{Purpose: purpose, Unavailable: !available}
		if selection, ok := old.ImagePurposes[purpose]; ok {
			row.Selected = &selection
			row.Unavailable = row.Unavailable || !pair.matches(old.ImagePurposes)
		}
		if available {
			// Offer this change only when the other half of the exact pair remains usable.
			other := ProductImagePlanningPurpose
			if purpose == ProductImagePlanningPurpose {
				other = ProductImageSingleFillPurpose
			}
			if selected, ok := old.ImagePurposes[other]; !ok || selected.Reference == pair.model(other).Reference {
				row.Option = &ImagePurposeSelection{Reference: q.Reference, Model: q.Model, ChannelName: q.ChannelName}
				row.Qualification, err = pair.token(org, purpose)
				if err != nil {
					return ImagePurposeChoiceView{}, err
				}
			}
		}
		view.Choices = append(view.Choices, row)
	}
	return view, nil
}

type ImagePurposeChoiceInput struct {
	Purpose          ImageModelPurpose      `json:"purpose"`
	ExpectedRevision string                 `json:"expectedRevision"`
	Reference        *ModelBindingReference `json:"reference"`
	Qualification    string                 `json:"qualification,omitempty"`
	Clear            bool                   `json:"clear,omitempty"`
}

func (s *SharedModelService) ChooseImagePurpose(ctx context.Context, org, actor, key string, input ImagePurposeChoiceInput, authorize func(context.Context) error) (Revision, error) {
	if s == nil || s.Repository == nil || authorize == nil || !ValidFact(org, 128) || !ValidFact(actor, 128) ||
		!ValidFact(key, 128) || !ValidFact(input.ExpectedRevision, 128) || !input.Purpose.Valid() ||
		input.Clear != (input.Reference == nil) || (input.Clear && input.Qualification != "") ||
		(input.Reference != nil && (!validReference(*input.Reference) || !ValidFact(input.Qualification, 128))) {
		return Revision{}, ErrInvalid
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	fingerprint, err := sharedDigest(struct {
		Operation string
		Scope     Scope
		Actor     string
		Input     ImagePurposeChoiceInput
	}{"choose-image-purpose", scope, actor, input})
	if err != nil {
		return Revision{}, err
	}
	cmd := Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: fingerprint, Input: Input{ExpectedRevision: input.ExpectedRevision}, AuthorizeWrite: authorize}
	return s.Repository.Publish(ctx, cmd, func(tx CredentialReader, _ string) (Payload, error) {
		reader, ok := tx.(CurrentReader)
		if !ok {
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
		old.ImagePurposes = maps.Clone(old.ImagePurposes)
		if input.Reference == nil {
			if _, selected := old.ImagePurposes[input.Purpose]; !selected {
				return Payload{}, ErrNotFound
			}
			delete(old.ImagePurposes, input.Purpose)
		} else {
			pair, err := s.qualifyImagePurposeChange(ctx, tx, org, input)
			if err != nil {
				return Payload{}, err
			}
			if old.ImagePurposes == nil {
				old.ImagePurposes = make(map[ImageModelPurpose]ImagePurposeSelection, 2)
			}
			q := pair.model(input.Purpose)
			old.ImagePurposes[input.Purpose] = ImagePurposeSelection{Reference: q.Reference, Model: q.Model, ChannelName: q.ChannelName}
			if !pair.matches(old.ImagePurposes) {
				return Payload{}, ErrNeedsConfiguration
			}
		}

		return Payload{SharedModels: &old, ImagePurposeCommand: input.Purpose}, nil
	})
}

func (s *SharedModelService) qualifyImagePurposeChange(ctx context.Context, tx CredentialReader, org string, input ImagePurposeChoiceInput) (ImagePurposePair, error) {
	pair, err := s.qualifiedImagePurposePair(ctx, org)
	if err != nil {
		return ImagePurposePair{}, err
	}
	if tx != nil {
		locker, ok := tx.(interface {
			LockPlatformSelection(context.Context, string) error
		})
		if !ok || pair.Planning.Text == nil || pair.SingleFill.Image == nil {
			return ImagePurposePair{}, ErrUnavailable
		}
		connections := []string{pair.Planning.Text.ConnectionID, pair.SingleFill.Image.ConnectionID}
		slices.Sort(connections)
		for _, connection := range slices.Compact(connections) {
			if err := locker.LockPlatformSelection(ctx, connection); err != nil {
				return ImagePurposePair{}, err
			}
		}
		pair, err = s.qualifiedImagePurposePair(ctx, org)
		if err != nil {
			return ImagePurposePair{}, err
		}
	}
	token, err := pair.token(org, input.Purpose)
	if err != nil {
		return ImagePurposePair{}, err
	}
	if pair.model(input.Purpose).Reference != *input.Reference || token != input.Qualification {
		return ImagePurposePair{}, ErrConflict
	}
	return pair, nil
}

// HasImagePurposeSelections reads saved choices even when the consumer is
// unavailable. A caller must not treat such a selection as a current grant.
func (s *SharedModelService) HasImagePurposeSelections(ctx context.Context, org string) (bool, error) {
	if s == nil || s.Repository == nil || !ValidFact(org, 128) {
		return false, ErrUnavailable
	}
	old, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	return len(old.ImagePurposes) != 0, err
}

// ResolveImagePurposePair requires a currently qualified pair and preserves
// both explicitly saved selections and the platform's defaults.
func (s *SharedModelService) ResolveImagePurposePair(ctx context.Context, org string) (ImagePurposePair, error) {
	if s == nil || s.Repository == nil || !ValidFact(org, 128) {
		return ImagePurposePair{}, ErrUnavailable
	}
	old, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return ImagePurposePair{}, err
	}
	pair, err := s.qualifiedImagePurposePair(ctx, org)
	if err != nil {
		return ImagePurposePair{}, err
	}
	if !pair.matches(old.ImagePurposes) {
		return ImagePurposePair{}, ErrNeedsConfiguration
	}
	return pair, nil
}
