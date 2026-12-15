package imageagent

import (
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestGalleryStageRequiresExactPreviewEvenForSingleRemainder(t *testing.T) {
	require.NoError(t, agentconfig.GalleryInput().Image.Validate())
	g := &GalleryStage{FirstKey: uuid.NewString(), FirstAction: uuid.NewString(), Shots: []ImageSetSlotOriginal{{TaskID: "structure", OriginalID: "p1"}, {TaskID: "detail_closeup", OriginalID: "p2"}}}
	input := PrepareImageSetInput{ContextKind: ImageSourceListing, Template: &agentconfig.TemplateRef{}, Text: &ImageTextSelection{Mode: "none"}, Route: &ImageRouteSelection{}, RequestID: g.FirstKey, Gallery: g, SelectedTaskIDs: []string{"structure"}, PerSlot: &ImageSetSlotReferences{Selections: g.Shots[:1]}}
	input.Target.Platform = "product"
	require.True(t, g.valid(input))
	input.PerSlot.Selections = g.Shots
	require.False(t, g.valid(input))
	input.PerSlot.Selections = g.Shots[1:]
	input.SelectedTaskIDs = []string{"detail_closeup"}
	input.RequestID = GalleryNext(g.FirstKey)
	require.False(t, g.valid(input))
	g.Preview = &GalleryPreview{}
	require.True(t, g.valid(input))
	require.NotEqual(t, g.FirstAction, g.action())
	input.RequestID = uuid.NewString()
	require.False(t, g.valid(input))
	input.RequestID = GalleryNext(g.FirstKey)
	input.PerSlot.Selections = []ImageSetSlotOriginal{{TaskID: "detail_closeup", OriginalID: "changed"}}
	require.False(t, g.valid(input))
}
