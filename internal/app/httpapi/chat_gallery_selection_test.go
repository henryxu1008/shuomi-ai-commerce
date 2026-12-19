package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestChatGallerySelectionOnlyExactSharedPhotosAndOneVersion(t *testing.T) {
	scene := &savedScene{ApprovalKey: "action", Gallery: &savedGallery{Originals: []string{"photo"}}, media: []collection.OwnIntakeImage{{URL: "photo", Bytes: 326, Hash: strings.Repeat("a", 64)}, {URL: "sku", Bytes: 198, Hash: strings.Repeat("b", 64)}}}
	g := &imageagent.GalleryStage{Shots: []imageagent.ImageSetSlotOriginal{{TaskID: "extra-1"}, {TaskID: "extra-2"}}, Preview: &imageagent.GalleryPreview{}}
	source := func(url string) asset.ImageSetChoice {
		return asset.ImageSetChoice{Kind: "source", SourceID: collection.StableID("org", "", "source-image", url), Presentation: asset.ImagePresentation{Group: "carousel", Order: 1}}
	}
	first := source("photo")
	generated := asset.ImageSetChoice{Kind: "generated", SlotID: "extra-1", Presentation: asset.ImagePresentation{Group: "carousel", Order: 2}}
	check := func(choices ...asset.ImageSetChoice) bool {
		cmd := asset.ImageSetCommand{ActionID: "action", Choices: choices}
		return scene.bindSelection("org", g, &cmd)
	}
	choices := []asset.ImageSetChoice{first, generated}
	require.True(t, check(choices...))
	require.Equal(t, "manual", choices[0].Kind)
	require.EqualValues(t, 326, choices[0].ManualMedia.Bytes)
	require.True(t, check(first))
	require.False(t, check(source("sku")))
	require.False(t, check(choices[0]))
	require.False(t, check(generated))
	different := generated
	different.Presentation.Order = 1
	different.RunID = "another"
	require.False(t, check(different, generated))
	g.Preview = nil
	require.False(t, check(first))
	g.Shots = g.Shots[:1]
	require.True(t, check(first))
	g.Redo = &imageagent.GalleryPreview{}
	require.False(t, check(first))
}
