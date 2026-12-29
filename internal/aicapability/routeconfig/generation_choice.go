package routeconfig

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// Configuration keys only. Editing and artwork never share a fallback.
const (
	GenerationDefault = "image.generation.default"
	ArtworkPurpose    = "pod.artwork.generate"
)

// ArtworkPurpose is retained solely for existing snapshots and receipts.
func generationPurpose(p string) bool { return p == GenerationDefault }

type generationCatalog interface {
	GenerationImages(context.Context, string, bool) ([]AbilityImageOption, error)
	LockGenerationImage(context.Context, CredentialReader, string, ModelBindingReference) (AbilityImageOption, error)
}

func (s *SharedModelService) generation(org string) generationCatalog {
	if s == nil || org == "" || org != s.ArtworkOrganization || org == cred.PlatformOwner {
		return nil
	}
	c, _ := s.Catalog.(generationCatalog)
	return c
}

func presetDefaultImage(o AbilityImageOption) bool {
	m, p := o.Credential, o.Profile
	if p.Protocol != PresetImageProtocol || m != m.WithIdentity() || m.Provider != p.Provider || p.EndpointDigest != m.EndpointDigest || o.BaseURL != m.BaseURL ||
		p.Billing.OfficialTariff.Channel != m.Channel || !p.Billing.ImageTerms(m.Provider, o.Ability).Matches(m.Provider, p.Model, o.Ability) {
		return false
	}
	if m.OwnedGRSaiImageAccount() {
		return true
	}
	profile, ok := providerpreset.PlatformTextProfile(m.Channel)
	return ok && profile.BaseURL() == o.BaseURL && profile.Region == m.Region && profile.BillingService == m.Provider && (m.OrganizationID == cred.PlatformOwner || m.OwnedTextAccount())
}

func generationOption(org string, o AbilityImageOption) (ModelOption, error) {
	return defaultImageOption(org, GenerationDefault, o)
}

func defaultImageOption(org, purpose string, o AbilityImageOption) (ModelOption, error) {
	var opt ModelOption
	if !(purpose == GenerationDefault && o.Ability == "generation" || purpose == ManualProductImagePurpose && o.Ability == "editing") {
		return opt, ErrNeedsConfiguration
	}
	profile := o.Profile
	ref := ModelBindingReference{ID: o.BindingID, Version: o.RevisionID}
	if !validReference(ref) || o.CredentialOwner != o.Credential.OrganizationID ||
		o.BindingID != AbilityImageBinding(o.Ability, o.CredentialOwner, profile.ConnectionID, profile.Model) || profile.ConfigurationVersion != ref.Version ||
		profile.Protocol != AbilityImageProtocol && !presetDefaultImage(o) && !(profile.Protocol == OpenAIAbilityImageProtocol && profile.Provider == "openai" && o.Credential.Channel == cred.OfficialOpenAIChannel && o.BaseURL == cred.OfficialOpenAIBaseURL) || profile.CredentialReference != o.Credential.Reference || profile.ConnectionID != o.Credential.ConnectionID ||
		!o.Credential.Enabled || !o.Credential.KeyPresent {
		return opt, ErrNeedsConfiguration
	}
	opt = ModelOption{Category: ModelCategoryImage, Reference: ref, Ready: true, Channel: o.Credential.Channel, ChannelName: o.ChannelName, Model: profile.Model}
	switch {
	case o.CredentialOwner == org && profile.Points == 0:
		opt.Source = "enterprise"
		opt.BillingMode = ai.ModelUsageOnly
	case o.CredentialOwner == cred.PlatformOwner && profile.Points > 0:
		opt.Source = "platform"
		opt.BillingMode = ai.ModelPlatformPoints
		opt.Price = &profile.Billing.OfficialTariff
	default:
		return ModelOption{}, ErrNeedsConfiguration
	}
	quote, err := sharedDigest([]any{org, purpose, opt})
	opt.Quote = quote
	return opt, err
}

// Resolve both the settings display and execution preselection against a
// caller-supplied set of currently eligible options. Never silently repin a
// stale saved revision, substitute an editing model or opt into platform fees.
func generationChoice(s SharedModelSelection, options []ModelOption) ModelPurposeRow {
	row := ModelPurposeRow{Purpose: GenerationDefault, Category: ModelCategoryImage}
	_, row.ArtworkNeedsConfirmation = s.ModelPurposes[ArtworkPurpose]
	lookup := func(saved PurposeSelection) *ModelOption {
		for _, o := range options {
			if saved.Reference == o.Reference && saved.Model == o.Model {
				o.Quote = ""
				return &o
			}
		}
		return &ModelOption{Category: ModelCategoryImage, Reference: saved.Reference, Model: saved.Model, ChannelName: saved.ChannelName, Channel: "UNKNOWN", Reason: "OPEN_CONSUMER_MISSING"}
	}
	for _, o := range options {
		if o.Source != "enterprise" || !o.Ready {
			continue
		}
		if row.Default != nil {
			row.Default = nil
			break
		}
		o.Quote = ""
		row.Default = &o
	}
	row.Current = row.Default
	if saved, ok := s.ModelPurposes[GenerationDefault]; ok {
		row.Current = lookup(saved)
		row.Specified = true
	}
	return row
}

// The execution owner has already admitted and priced these options. Only
// read the original choice snapshot; do not repeat discovery or price lookup.
func (s *SharedModelService) GenerationChoice(ctx context.Context, org string, options []ModelOption) (ModelPurposeRow, error) {
	if s.generation(org) == nil || s.Repository == nil {
		return ModelPurposeRow{}, ErrNeedsConfiguration
	}
	selection, _, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return ModelPurposeRow{}, err
	}
	row := generationChoice(selection, options)
	if row.ArtworkNeedsConfirmation {
		// Do not change the preselected account until an administrator resolves the old choice.
		row.Current = nil
	}
	return row, nil
}

func (s *SharedModelService) lockGenerationChoice(ctx context.Context, tx CredentialReader, org string, input ModelPurposeInput) (PurposeSelection, error) {
	var none PurposeSelection
	c := s.generation(org)
	if c == nil || tx == nil {
		return none, ErrUnavailable
	}
	row, err := c.LockGenerationImage(ctx, tx, org, *input.Reference)
	if err != nil {
		return none, err
	}
	return lockedImageSelection(org, input, row)
}

func lockedImageSelection(org string, input ModelPurposeInput, row AbilityImageOption) (PurposeSelection, error) {
	var none PurposeSelection
	opt, err := defaultImageOption(org, input.Purpose, row)
	if err != nil {
		return none, err
	}
	if opt.Reference != *input.Reference || opt.Quote != input.Quote {
		return none, ErrConflict
	}
	return PurposeSelection{Reference: opt.Reference, ChannelName: opt.ChannelName, Model: opt.Model}, nil
}
