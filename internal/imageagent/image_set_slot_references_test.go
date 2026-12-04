package imageagent

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestImageSetReferenceSelectionKeepsOrderAndChecksEachColor(t *testing.T) {
	var refs ImageSetSlotReferences
	require.NoError(t, json.Unmarshal([]byte(`{"colorOption":"color","selections":[{"taskId":"main","color":"black","originalIds":["source-z","source-a"]}]}`), &refs))
	require.True(t, refs.valid())
	require.Equal(t, []string{"source-a", "source-z"}, refs.SourceIDs())
	require.True(t, refs.MatchesColors([]ImageColorOption{{Name: "color", Groups: []ImageColorGroup{
		{Value: "black", OriginalIDs: []string{"source-z", "source-a"}},
		{Value: "white", OriginalIDs: []string{"source-b"}},
	}}}))
	require.False(t, refs.MatchesColors([]ImageColorOption{{Name: "color", Groups: []ImageColorGroup{
		{Value: "black", OriginalIDs: []string{"source-z"}},
		{Value: "white", OriginalIDs: []string{"source-a", "source-b"}},
	}}}))
	frozen := FrozenImageSetSlotReferences(Plan{
		Set: &ImageSetPlan{PerSlotReferences: true, ColorImages: &ColorImageSelection{Option: "color"}},
		Slots: []Slot{{ID: "main", SourceAssetIDs: []string{"source-z", "source-a"},
			Recipe: &ImageSlotRecipe{Placement: ImagePlacement{Color: "black"}}}},
	})
	require.Equal(t, &refs, frozen)
}

func TestColorReworkRetainsOrderedReferencesFromSortedObservations(t *testing.T) {
	quote := ImageGenerationQuote{Provider: "openai", Model: aicapability.FlareImageModel, Protocol: aicapability.FlareImageProtocol,
		RouteReference: d.PlatformProductImageRouteReference("fixture")}
	z, a := ImageSourceObservation{AssetID: "z-main"}, ImageSourceObservation{AssetID: "a-detail"}
	source := ImageSourceBinding{OwnProduct: true}
	target := ImageTarget{Platform: "product"}
	product := ProductContextRef{ProductID: "product", Title: "Test product"}
	set := &ImageSetPlan{Source: source, Target: target}
	recipe := &ImageSlotRecipe{Purpose: "product_identity", Placement: ImagePlacement{Color: "black"},
		References: []ImageSourceObservation{z, a}, Quote: quote}
	recipe.Prompt = imageTextPrompt(product, "", recipe)
	rework := colorImageReworkPreparation{
		parent: RunProjection{Plan: Plan{Set: set}, AssetCatalog: AssetCatalog{ProductContext: product}},
		slot:   Slot{ID: "image", Recipe: recipe, SourceAssetIDs: []string{"z-main", "a-detail"}},
	}
	input := PrepareImageSetInput{ColorRework: &ColorImageReworkRequest{},
		PerSlot: &ImageSetSlotReferences{ColorOption: "color", Selections: []ImageSetSlotOriginal{{TaskID: "image", Color: "black", OriginalIDs: []string{"z-main", "a-detail"}}}}}
	resolved := ImageSetPreparation{Source: source, Target: target, Catalog: AssetCatalog{ProductContext: product},
		Observations: []ImageSourceObservation{a, z}}
	plan, err := rework.build(input, resolved, agentconfig.ImageConfigurationSnapshot{}, quote, nil, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"a-detail", "z-main"}, plan.SourceAssetIDs)
	require.Equal(t, []string{"z-main", "a-detail"}, plan.Slots[0].SourceAssetIDs)
	require.Equal(t, []ImageSourceObservation{z, a}, plan.Slots[0].Recipe.References)
	require.Equal(t, recipe.Prompt, plan.Slots[0].Recipe.Prompt)
}
