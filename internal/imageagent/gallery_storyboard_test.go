package imageagent

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func storyboardFixture() GalleryStoryboardInput {
	return GalleryStoryboardInput{
		Scope: asset.GalleryScope{TenantID: "org", ActorID: "actor", MemberID: "member",
			ConversationID: uuid.NewString(), MessageID: uuid.NewString()},
		ProductKey: "product", PublicationID: "published", ProductVersion: 1, SKU: "same",
		Target: "product",
		Originals: []GalleryStoryboardOriginal{
			{ID: "cover", SHA256: strings.Repeat("a", 64), Common: true, Width: 1024, Height: 1024, SquarePNG: true},
			{ID: "room", SHA256: strings.Repeat("b", 64), Common: true, Width: 1280, Height: 1040},
			{ID: "detail", SHA256: strings.Repeat("c", 64), SKU: "same", Width: 1600, Height: 1400},
			{ID: "other-sku", SHA256: strings.Repeat("d", 64), SKU: "other"},
		},
	}
}

func TestGalleryStoryboardPlansFourCategoriesWithoutInventingFacts(t *testing.T) {
	tests := []struct {
		label, confirmed string
		family           GalleryStoryboardFamily
		scene            GalleryStoryboardAction
		detail           GalleryStoryboardAction
		detailCrop       bool
		visible          string
		facts            []GalleryStoryboardFact
		specs            []asset.GalleryFact
	}{
		{"footwear", "Slippers", StoryboardApparel, StoryboardGenerate, StoryboardCrop, true,
			"fit-and-structure", []GalleryStoryboardFact{{Key: "size", Value: "US 8", Verified: true}, {Key: "waterproof", Value: "yes", Verified: false}},
			[]asset.GalleryFact{{Label: "Size", Value: "US 8"}}},
		{"storage", "Home Storage", StoryboardStorage, StoryboardPad, StoryboardMissing, false,
			"open-closed", []GalleryStoryboardFact{{Key: "capacity", Value: "30 L", Verified: false}, {Key: "load", Value: "10 kg", Verified: false}, {Key: "width", Value: "42 cm", Verified: true}},
			[]asset.GalleryFact{{Label: "Width", Value: "42 cm"}}},
		{"accessory", "Cable Clips", StoryboardAccessory, StoryboardMissing, StoryboardCrop, true,
			"connector-or-clip", []GalleryStoryboardFact{{Key: "connector", Value: "USB-C", Verified: true}, {Key: "compatibility", Value: "Any MacBook", Verified: false}},
			[]asset.GalleryFact{{Label: "Connector", Value: "USB-C"}}},
		{"unknown", "Marketing Premium", StoryboardGeneric, StoryboardMissing, StoryboardMissing, false,
			"visible-details", []GalleryStoryboardFact{{Key: "capacity", Value: "30 L", Verified: true}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			in := storyboardFixture()
			in.Category = GalleryStoryboardCategory(tt.confirmed, "")
			in.Facts = tt.facts
			in.CoverID = "cover"
			in.Assessments = []GalleryStoryboardAssessment{
				{Purpose: "product_identity", OriginalID: "cover", Decision: "covered"},
				{Purpose: "key_benefits", OriginalID: "other-sku", Decision: "covered"},
				{Purpose: "product_overview", OriginalID: "cover", Decision: "recommend"},
			}
			use := GalleryStoryboardAssessment{Purpose: "usage_scene", OriginalID: "room", Decision: "recommend"}
			if tt.scene == StoryboardPad {
				use.Decision = "covered"
			}
			if tt.family == StoryboardAccessory {
				// An unshown connector angle or how it mates cannot be restaged.
				use.Decision = "photograph"
			}
			if tt.scene == StoryboardGenerate {
				use.OriginalID = "cover"
			}
			in.Assessments = append(in.Assessments, use)
			// Knowing a rectangle is not enough; a trusted same-file review
			// must confirm that it retains the original visible details.
			photo := GalleryStoryboardAssessment{Purpose: "detail_closeup", OriginalID: "detail", Decision: "recommend",
				Crop: &GalleryStoryboardCrop{Edit: asset.DeliveryEdit{Operation: asset.DeliveryCrop, X: 190, Y: 110, Side: 1100},
					Confirmed: tt.detailCrop, PreservesMarks: tt.detailCrop}}
			in.Assessments = append(in.Assessments, photo)
			got, err := BuildGalleryStoryboard(in)
			require.NoError(t, err)
			require.Equal(t, tt.family, got.Family)
			require.Equal(t, tt.visible, got.DetailFocus)
			require.Equal(t, StoryboardReuse, got.Slots[0].Action)
			require.Equal(t, tt.scene, got.Slots[1].Action)
			require.Equal(t, StoryboardMissing, got.Slots[2].Action, "never reuse from a different SKU")
			require.Empty(t, got.Slots[2].Original)
			require.Equal(t, tt.detail, got.Slots[3].Action)
			require.Equal(t, tt.specs, got.Slots[4].Facts)
			require.Equal(t, "In context", got.Slots[1].SuggestedTitle)
			require.Len(t, got.Digest, 64)
			require.Len(t, got.GenerationShots(), map[bool]int{true: 1}[tt.scene == StoryboardGenerate])
			for _, s := range got.GenerationShots() {
				require.Equal(t, "usage_scene", s.TaskID, "do not generate another cover, feature or spec for quota")
			}
		})
	}
}

func TestGalleryStoryboardKeepsFactsAndDecisionsBoundToExactProduct(t *testing.T) {
	in := storyboardFixture()
	in.CoverID = "cover"
	in.Category = GalleryStoryboardCategory("shoes", "home storage")
	require.Equal(t, StoryboardGeneric, in.Category)
	in.Assessments = []GalleryStoryboardAssessment{
		{Purpose: "product_identity", OriginalID: "cover", Decision: "covered"},
		{Purpose: "usage_scene", OriginalID: "no-such-image", Decision: "recommend"},
		{Purpose: "key_benefits", OriginalID: "detail", Decision: "unsure"},
		{Purpose: "detail_closeup", OriginalID: "detail", Decision: "recommend",
			Crop: &GalleryStoryboardCrop{Edit: asset.DeliveryEdit{Operation: asset.DeliveryCrop, X: 1000, Y: 50, Side: 1100}, Confirmed: true, PreservesMarks: true}},
	}
	before, err := BuildGalleryStoryboard(in)
	require.NoError(t, err)
	require.Empty(t, before.GenerationShots())
	require.Equal(t, []GalleryStoryboardAction{StoryboardReuse, StoryboardMissing, StoryboardMissing, StoryboardMissing, StoryboardMissing}, storyboardActions(before))
	in.Originals[0].SHA256 = strings.Repeat("e", 64)
	after, err := BuildGalleryStoryboard(in)
	require.NoError(t, err)
	require.NotEqual(t, before.Digest, after.Digest)
	in.Scope.MemberID = "other-member"
	other, err := BuildGalleryStoryboard(in)
	require.NoError(t, err)
	require.NotEqual(t, before.Digest, other.Digest)
	require.NotEqual(t, after.Digest, other.Digest)
	in.Assessments = append(in.Assessments, in.Assessments[0])
	_, err = BuildGalleryStoryboard(in)
	require.ErrorIs(t, err, ErrValidation)
}

func TestGalleryStoryboardNeverPublishesAConfirmedNumberWithAnotherFieldsUnits(t *testing.T) {
	in := storyboardFixture()
	in.Category, in.CoverID = StoryboardStorage, "cover"
	in.Facts = []GalleryStoryboardFact{
		{Key: "width", Value: "10 kg", Verified: true},
		{Key: "capacity", Value: "12 lb", Verified: true},
		{Key: "load", Value: "30 cm", Verified: true},
		{Key: "height", Value: "24 cm", Verified: true},
	}
	plan, err := BuildGalleryStoryboard(in)
	require.NoError(t, err)
	require.Equal(t, []asset.GalleryFact{{Label: "Height", Value: "24 cm"}}, plan.Slots[4].Facts)
	in.Facts = append(in.Facts, GalleryStoryboardFact{Key: "height", Value: "25 cm", Verified: true})
	plan, err = BuildGalleryStoryboard(in)
	require.NoError(t, err)
	require.Equal(t, StoryboardMissing, plan.Slots[4].Action, "conflicting confirmed dimensions are not guessed")
}

func storyboardActions(p GalleryStoryboard) []GalleryStoryboardAction {
	var out []GalleryStoryboardAction
	for _, slot := range p.Slots {
		out = append(out, slot.Action)
	}
	return out
}
