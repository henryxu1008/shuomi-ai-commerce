package routeconfig

import (
	"context"
	"errors"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

type editingCatalog interface {
	EditingImages(context.Context, string, bool) ([]AbilityImageOption, error)
	LockEditingImage(context.Context, CredentialReader, string, ModelBindingReference) (AbilityImageOption, error)
}

type manualImageCatalog interface {
	OwnedProductImageReader
	ManualProductImagesEnabled(string) bool
	ManualImagePlaceholder(string, ModelBindingReference) bool
	FollowsManualImage(string, ModelQualification, OwnedProductImageOption) bool
	VerifiedManualProductImage(string, credential.Registration, credential.Metadata) (OwnedProductImageOption, bool)
}

// ImageDefaultsEnabled identifies the scope where the editing purpose owns
// the enterprise default. The available models may change without changing ownership.
func (s *SharedModelService) ImageDefaultsEnabled(org string) bool {
	if s == nil || !s.PurposeSelectionOnly || org == "" || org == credential.PlatformOwner {
		return false
	}
	c, ok := s.Catalog.(manualImageCatalog)
	return ok && c.ManualProductImagesEnabled(org)
}

// Keep the stored category as a read-only source for previously inherited
// editing choices. Both preview and commit use the original snapshot.
func (s *SharedModelService) CheckSharedImage(org string, previous *SharedModelSelection, next ModelBindingReference) error {
	if !s.ImageDefaultsEnabled(org) {
		return nil
	}
	var original ModelBindingReference
	if previous != nil {
		original = previous.Image
	}
	if original != next {
		return ErrConflict
	}
	return nil
}

func manualOption(org string, o OwnedProductImageOption) (ModelOption, error) {
	ref := ModelBindingReference{ID: o.BindingID, Version: o.RevisionID}
	quote, err := sharedDigest(struct {
		Org, Purpose string
		Ref          ModelBindingReference
	}{org, ManualProductImagePurpose, ref})
	return ModelOption{Reference: ref, Category: ModelCategoryImage, Ready: true, Model: o.Model, Channel: o.Channel, ChannelName: o.ChannelName,
		Source: "enterprise", BillingMode: ai.ModelUsageOnly, Quote: quote}, err
}

func manualMatch(q ModelQualification, o OwnedProductImageOption) bool {
	i := q.Image
	return q.Ready && q.Category == ModelCategoryImage && q.Source != "platform" && q.CredentialOwner == "" && i != nil &&
		i.ConnectionID == o.ConnectionID && i.CredentialReference == o.CredentialVersion && i.EndpointDigest == o.EndpointDigest &&
		i.Model == o.Model && i.Provider == o.Provider && i.Protocol == o.Protocol && q.Channel == o.Channel
}

// A recommendation is only a preference between already admitted reference-image
// options. Never convert a default by model name or substitute a different revision.
func (s *SharedModelService) manualImageChoices(ctx context.Context, org string, choice SharedModelSelection, refresh bool) (ModelPurposeRow, []ModelOption, error) {
	var base ModelQualification
	if choice.Image.ID != "" {
		var err error
		base, err = s.qualify(ctx, org, ModelCategoryImage, choice.Image)
		if err != nil && !errors.Is(err, ErrNeedsConfiguration) && !errors.Is(err, ErrNotFound) {
			return ModelPurposeRow{}, nil, err
		}
	}
	return s.manualImageRows(ctx, org, choice, base, refresh)
}

func (s *SharedModelService) manualImageRows(ctx context.Context, org string, choice SharedModelSelection, base ModelQualification, refresh bool) (ModelPurposeRow, []ModelOption, error) {
	row := ModelPurposeRow{Purpose: ManualProductImagePurpose, Category: ModelCategoryImage}
	options := []ModelOption{}
	saved, specified := choice.ModelPurposes[row.Purpose]
	row.Specified = specified
	if specified {
		row.Current = &ModelOption{Category: row.Category, Reference: saved.Reference, Model: saved.Model, ChannelName: saved.ChannelName,
			Channel: "UNKNOWN", Reason: "OPEN_CONSUMER_MISSING"}
		if ImageBindingAbility(saved.Reference.ID) == "" {
			row.Current.Channel, row.Current.Source, row.Current.BillingMode = credential.OfficialOpenAIChannel, "enterprise", ai.ModelUsageOnly
		}
	}
	raw, err := s.ReadOwnedProductImages(ctx, org)
	if err != nil {
		return row, nil, err
	}
	c, enabled := s.Catalog.(manualImageCatalog)
	if !enabled || !c.ManualProductImagesEnabled(org) {
		return row, options, nil
	}
	for _, o := range raw {
		if o.Channel != credential.OfficialOpenAIChannel || o.Model != ai.FlareImageModel || o.Protocol != ai.FlareImageProtocol {
			continue
		}
		opt, e := manualOption(org, o)
		if e != nil {
			return row, nil, e
		}
		options = append(options, opt)
		opt.Quote = ""
		if choice.Image == opt.Reference || manualMatch(base, o) || c.FollowsManualImage(org, base, o) {
			row.Default = &opt
		}
		if specified && saved.Reference == opt.Reference {
			row.Current = &opt
		}
	}
	// Only an exact saved edit may preselect a metered route. A listing,
	// matching model name or generation grant cannot change the payer.
	if edits, ok := s.Catalog.(editingCatalog); ok {
		images, err := edits.EditingImages(ctx, org, refresh)
		if err != nil {
			return row, nil, err
		}
		for _, image := range images {
			opt, err := defaultImageOption(org, ManualProductImagePurpose, image)
			if err != nil {
				return row, nil, err
			}
			options = append(options, opt)
			if specified && saved.Reference == opt.Reference && saved.Model == opt.Model {
				opt.Quote = ""
				row.Current = &opt
			}
		}
	}
	if !specified {
		row.Current = row.Default
	}
	return row, options, nil
}

func (s *SharedModelService) ManualProductImagePreference(ctx context.Context, org string) (ModelBindingReference, error) {
	var none ModelBindingReference
	if s == nil || s.Repository == nil {
		return none, ErrUnavailable
	}
	c, ok := s.Catalog.(manualImageCatalog)
	if !ok || !c.ManualProductImagesEnabled(org) {
		return none, nil
	}
	choice, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return none, err
	}
	row, _, err := s.manualImageChoices(ctx, org, choice, false)
	if err != nil || row.Current == nil {
		return none, err
	}
	if !row.Current.Ready {
		return none, ErrNeedsConfiguration
	}
	return row.Current.Reference, nil
}

func (s *SharedModelService) lockManualImageChoice(ctx context.Context, tx CredentialReader, org string, input ModelPurposeInput) (PurposeSelection, error) {
	var none PurposeSelection
	c, ok := s.Catalog.(manualImageCatalog)
	if !ok || !c.ManualProductImagesEnabled(org) {
		return none, ErrNotFound
	}
	if ability := ImageBindingAbility(input.Reference.ID); ability != "" {
		edits, ok := s.Catalog.(editingCatalog)
		if ability != "editing" || !ok || tx == nil {
			return none, ErrNeedsConfiguration
		}
		row, err := edits.LockEditingImage(ctx, tx, org, *input.Reference)
		if err != nil {
			return none, err
		}
		return lockedImageSelection(org, input, row)
	}
	locker, ok := tx.(interface {
		LockRegisteredChatCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error)
	})
	if !ok {
		return none, ErrUnavailable
	}
	raw, err := c.ReadOwnedProductImages(ctx, org)
	if err != nil {
		return none, err
	}
	for _, o := range raw {
		if o.BindingID != input.Reference.ID || o.RevisionID != input.Reference.Version || o.Channel != credential.OfficialOpenAIChannel {
			continue
		}
		reg, m, e := locker.LockRegisteredChatCredential(ctx, org, o.ConnectionID)
		if e != nil {
			return none, e
		}
		verified, ok := c.VerifiedManualProductImage(org, reg, m)
		if !ok || verified != o {
			return none, ErrConflict
		}
		opt, e := manualOption(org, verified)
		if e != nil {
			return none, e
		}
		if input.Quote != opt.Quote {
			return none, ErrConflict
		}
		return PurposeSelection{Reference: opt.Reference, Model: opt.Model, ChannelName: opt.ChannelName}, nil
	}
	return none, ErrNeedsConfiguration
}
