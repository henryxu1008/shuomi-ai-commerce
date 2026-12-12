package routeconfig

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type imagePurposeFixture struct {
	sharedCatalogFixture
	pair ImagePurposePair
	open bool
}

func (f *imagePurposeFixture) QualifiedImagePurposePair(_ context.Context, org string) (ImagePurposePair, error) {
	if !f.open || org != "org-a" {
		return ImagePurposePair{}, ErrNeedsConfiguration
	}
	return f.pair, nil
}

func TestImagePurposeSelectionUsesCurrentPairAndPreservesOriginalCategory(t *testing.T) {
	ctx := t.Context()
	authorize := func(context.Context) error { return nil }
	repo := &sharedRepositoryFixture{}
	catalog := &imagePurposeFixture{open: true, pair: ImagePurposePair{
		Planning: ModelQualification{OrganizationID: "org-a", Reference: ModelBindingReference{ID: PlatformProductImagePlanningDefaultBinding, Version: "visual-v1"},
			Model: "vision-fixture", ChannelName: "vision channel", Ready: true, ProfileVersion: "visual-price-v1"},
		SingleFill: ModelQualification{OrganizationID: "org-a", Reference: ModelBindingReference{ID: PlatformGRSaiProductImageBinding, Version: "fill-v1"},
			Model: "fill-fixture", ChannelName: "fill channel", Ready: true, ProfileVersion: "fill-price-v1"},
	}}
	service := &SharedModelService{Repository: repo, Catalog: catalog}
	initial := sharedChoiceFixture()
	saved, err := service.Publish(ctx, "org-a", "actor", "categories", SharedModelInput{ExpectedRevision: NoRevision, Selection: initial})
	require.NoError(t, err)
	before, err := initial.CategoryDigest(ModelCategoryMultimodal)
	require.NoError(t, err)

	view, err := service.ImagePurposeChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Len(t, view.Choices, 2)
	require.Nil(t, view.Choices[0].Selected)
	require.NotNil(t, view.Choices[0].Option)
	other, err := service.ImagePurposeChoices(ctx, "org-b")
	require.NoError(t, err)
	require.Nil(t, other.Choices[0].Option)

	pick := view.Choices[0].Option.Reference
	in := ImagePurposeChoiceInput{Purpose: ProductImagePlanningPurpose, ExpectedRevision: saved.ID, Reference: &pick, Qualification: view.Choices[0].Qualification}
	_, err = service.ChooseImagePurpose(ctx, "org-b", "actor", "unavailable", in, authorize)
	require.ErrorIs(t, err, ErrConflict)
	catalog.pair.SingleFill.ProfileVersion = "fill-price-v2"
	_, err = service.ChooseImagePurpose(ctx, "org-a", "actor", "stale", in, authorize)
	require.ErrorIs(t, err, ErrConflict)
	view, err = service.ImagePurposeChoices(ctx, "org-a")
	require.NoError(t, err)
	in.Qualification = view.Choices[0].Qualification
	choice, err := service.ChooseImagePurpose(ctx, "org-a", "actor", "select-vision", in, authorize)
	require.NoError(t, err)
	require.Equal(t, ProductImagePlanningPurpose, choice.Payload.ImagePurposeCommand)
	after, err := choice.Payload.SharedModels.CategoryDigest(ModelCategoryMultimodal)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, initial.DefaultChannel, choice.Payload.SharedModels.DefaultChannel)
	require.Equal(t, pick, choice.Payload.SharedModels.ImagePurposes[ProductImagePlanningPurpose].Reference)
	require.NotContains(t, choice.Payload.SharedModels.ImagePurposes, ProductImageSingleFillPurpose)

	_, err = service.Publish(ctx, "org-a", "actor", "legacy-edit", SharedModelInput{ExpectedRevision: choice.ID, Selection: initial})
	require.NoError(t, err)
	require.Equal(t, pick, repo.current.Payload.SharedModels.ImagePurposes[ProductImagePlanningPurpose].Reference)
	_, err = service.ResolveImagePurposePair(ctx, "org-a")
	require.NoError(t, err)

	catalog.pair.Planning.Reference.Version = "visual-v2"
	view, err = service.ImagePurposeChoices(ctx, "org-a")
	require.NoError(t, err)
	require.Equal(t, pick, view.Choices[0].Selected.Reference)
	require.True(t, view.Choices[0].Unavailable)
	_, err = service.ResolveImagePurposePair(ctx, "org-a")
	require.ErrorIs(t, err, ErrNeedsConfiguration)

	cleared, err := service.ChooseImagePurpose(ctx, "org-a", "actor", "clear-vision", ImagePurposeChoiceInput{
		Purpose: ProductImagePlanningPurpose, ExpectedRevision: repo.current.ID, Clear: true,
	}, authorize)
	require.NoError(t, err)
	require.Empty(t, cleared.Payload.SharedModels.ImagePurposes)
	pair, err := service.ResolveImagePurposePair(ctx, "org-a")
	require.NoError(t, err)
	require.Equal(t, "visual-v2", pair.Planning.Reference.Version)
}
