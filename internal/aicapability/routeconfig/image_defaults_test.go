package routeconfig

import (
	"context"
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
