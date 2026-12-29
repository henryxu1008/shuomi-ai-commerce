package routeconfig

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

type imageDefaultsCatalog struct {
	sharedCatalogFixture
	manualImageCatalog
}

func (*imageDefaultsCatalog) ManualProductImagesEnabled(org string) bool { return org == "org-a" }

func (*imageDefaultsCatalog) ReadOwnedProductImages(context.Context, string) ([]OwnedProductImageOption, error) {
	return nil, nil
}
func (*imageDefaultsCatalog) ManualImagePlaceholder(string, ModelBindingReference) bool { return false }

func TestImageDefaultsProtectOriginalSelection(t *testing.T) {
	const org = "org-a"
	ctx := t.Context()
	original := sharedChoiceFixture()
	original.SchemaVersion = 2
	original.Image = ModelBindingReference{ID: "old", Version: "retained"}
	original.ModelPurposes = map[string]PurposeSelection{
		ManualProductImagePurpose: {Reference: ModelBindingReference{ID: "edit", Version: "v3"}, Model: "editing"},
		GenerationDefault:         {Reference: ModelBindingReference{ID: "gen", Version: "v1"}, Model: "generation"},
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	repo := &sharedRepositoryFixture{current: Revision{ID: "prior", Scope: scope, SchemaVersion: 1, Payload: Payload{SharedModels: &original}}}
	svc := SharedModelService{Repository: repo, Catalog: &imageDefaultsCatalog{}, PurposeSelectionOnly: true}
	draft := original
	draft.ModelPurposes = nil
	draft.Multimodal = sharedChoiceFixture().Multimodal
	original.Multimodal = ModelBindingReference{}
	for _, ref := range []ModelBindingReference{sharedChoiceFixture().Image, {}, {ID: "old", Version: "changed"}} {
		draft.Image = ref
		_, err := svc.Publish(ctx, org, "actor", "change", SharedModelInput{ExpectedRevision: "prior", Selection: draft})
		require.ErrorIs(t, err, ErrConflict)
	}
	require.Zero(t, repo.commits)
	draft.Image = original.Image
	saved, err := svc.Publish(ctx, org, "actor", "vision", SharedModelInput{ExpectedRevision: "prior", Selection: draft})
	require.NoError(t, err)
	require.Equal(t, original.Image, saved.Payload.SharedModels.Image)
	require.Equal(t, original.ModelPurposes, saved.Payload.SharedModels.ModelPurposes)
	require.Equal(t, draft.Multimodal, saved.Payload.SharedModels.Multimodal)
}

func TestImageDefaultsFirstPublishAndOtherOrganizations(t *testing.T) {
	for _, tc := range []struct {
		org               string
		limited, rejected bool
	}{
		{"org-a", true, true}, {"org-b", true, false}, {"org-a", false, false},
	} {
		repo := &sharedRepositoryFixture{}
		svc := SharedModelService{Repository: repo, Catalog: &imageDefaultsCatalog{}, PurposeSelectionOnly: tc.limited}
		draft := sharedChoiceFixture()
		if tc.limited {
			draft = SharedModelSelection{SchemaVersion: 2, UnitVersion: draft.UnitVersion, Image: draft.Image}
		}
		_, err := svc.Publish(t.Context(), tc.org, "actor", "new", SharedModelInput{ExpectedRevision: NoRevision, Selection: draft})
		if tc.rejected {
			require.ErrorIs(t, err, ErrConflict)
			require.Zero(t, repo.commits)
		} else {
			require.NoError(t, err)
		}
	}
}

type editingDefaultsCatalog struct {
	imageDefaultsCatalog
	options []AbilityImageOption
	locked  AbilityImageOption
}

func (*editingDefaultsCatalog) ModelOperations(string) []ai.Operation { return nil }
func (c *editingDefaultsCatalog) EditingImages(context.Context, string, bool) ([]AbilityImageOption, error) {
	return c.options, nil
}
func (c *editingDefaultsCatalog) LockEditingImage(context.Context, CredentialReader, string, ModelBindingReference) (AbilityImageOption, error) {
	return c.locked, nil
}

func TestEditingDefaultsByExactAbilityAndOwner(t *testing.T) {
	const org = "org-a"
	for _, owner := range []string{org, cred.PlatformOwner} {
		t.Run(owner, func(t *testing.T) {
			ctx := t.Context()
			o := presetGenerationFixture(owner)
			o.Ability = "editing"
			o.BindingID = AbilityImageBinding("editing", owner, o.Profile.ConnectionID, o.Profile.Model)
			o.ChannelName = "channel"
			if owner == cred.PlatformOwner {
				o.Profile.Points = 13000000
			}
			cat := &editingDefaultsCatalog{options: []AbilityImageOption{o}, locked: o}
			repo := &generationRepositoryFixture{}
			s := SharedModelService{Repository: repo, Catalog: cat, PurposeSelectionOnly: true}
			v, err := s.ModelPurposes(ctx, org, ManualProductImagePurpose)
			require.NoError(t, err)
			require.Len(t, v.Options, 1)
			require.Nil(t, v.Rows[0].Current)
			opt := v.Options[0]
			require.Equal(t, o.BindingID, opt.Reference.ID)
			require.Equal(t, owner == org, opt.BillingMode == ai.ModelUsageOnly)
			require.Equal(t, owner == cred.PlatformOwner, opt.Price != nil)
			in := ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: ManualProductImagePurpose, Reference: &opt.Reference, Quote: opt.Quote}
			choose := func() error {
				_, err := s.ChooseModelPurpose(ctx, org, "actor", "choose", in, func(context.Context) error { return nil })
				return err
			}
			cat.locked = presetGenerationFixture(owner)
			require.Error(t, choose())
			cat.locked = o
			in.Quote = "stale"
			require.ErrorIs(t, choose(), ErrConflict)
			in.Quote = opt.Quote
			require.NoError(t, choose())
			ref, err := s.ManualProductImagePreference(ctx, org)
			require.NoError(t, err)
			require.Equal(t, opt.Reference, ref)
			cat.options = nil
			v, err = s.ModelPurposes(ctx, org, ManualProductImagePurpose)
			require.NoError(t, err)
			require.True(t, v.Rows[0].Specified)
			require.False(t, v.Rows[0].Current.Ready)
			require.Equal(t, opt.Reference, v.Rows[0].Current.Reference)
			ref, err = s.ManualProductImagePreference(ctx, org)
			require.ErrorIs(t, err, ErrNeedsConfiguration)
			require.Zero(t, ref)
		})
	}
}
