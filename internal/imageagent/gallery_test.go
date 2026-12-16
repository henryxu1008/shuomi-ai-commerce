package imageagent

import (
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/stretchr/testify/require"
)

func TestGalleryStageRequiresExactPreviewEvenForSingleRemainder(t *testing.T) {
	require.NoError(t, agentconfig.GalleryInput().Image.Validate())
	g := &GalleryStage{ConversationID: uuid.NewString(), MessageID: uuid.NewString(), FirstKey: uuid.NewString(), FirstAction: uuid.NewString(), Shots: []ImageSetSlotOriginal{{TaskID: "structure", OriginalID: "p1"}, {TaskID: "detail_closeup", OriginalID: "p2"}}}
	input := PrepareImageSetInput{ContextKind: ImageSourceListing, Template: &agentconfig.TemplateRef{}, Text: &ImageTextSelection{Mode: "none"}, Route: &ImageRouteSelection{}, RequestID: g.FirstKey, Gallery: g, SelectedTaskIDs: []string{"structure"}, PerSlot: &ImageSetSlotReferences{Selections: g.Shots[:1]}}
	input.Target.Platform = "product"
	require.True(t, g.valid(input))
	g.MessageID = ""
	require.False(t, g.valid(input))
	g.MessageID = uuid.NewString()
	input.Text.Mode = "reviewed"
	require.False(t, g.valid(input))
	input.Text.Mode = "none"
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

func TestGalleryRecipeRevisionBindsOriginalDispatch(t *testing.T) {
	intent := usageOnlyImageIntent()
	intent.PromptVersion = imageSetCompositionPromptV2
	older, err := NewGenerationFact(intent)
	require.NoError(t, err)
	intent.PromptVersion = galleryMarksPromptV1
	fresh, err := NewGenerationFact(intent)
	require.NoError(t, err)
	require.NotEqual(t, older.Fingerprint, fresh.Fingerprint)
	for _, fact := range []GenerationFact{older, fresh} {
		started, won, err := fact.BeginDispatch()
		require.NoError(t, err)
		require.True(t, won)
		unknown, err := started.MarkUnknown()
		require.NoError(t, err)
		_, won, err = unknown.BeginDispatch()
		require.NoError(t, err)
		require.False(t, won)
	}
}
