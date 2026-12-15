package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestSavedSceneReference(t *testing.T) {
	photo := collection.OwnIntakeImage{Hash: "one", Bytes: 24, URL: "https://example.org/1"}
	p := intake.Proposal{Photos: []intake.PhotoChoice{{ID: photo.Hash, Use: "common"}}}
	saved := []string{photo.URL}
	inputs := []collection.OwnIntakeImage{photo}
	require.True(t, sceneReference(p, photo, inputs, saved))
	require.False(t, sceneReference(p, photo, nil, saved))
	require.False(t, sceneReference(p, photo, inputs, []string{"https://example.org/changed"}))
	require.False(t, sceneReference(p, photo, inputs, []string{"other", photo.URL}))
	p.Photos[0].Use = "skip"
	require.False(t, sceneReference(p, photo, inputs, saved))
	p.Photos[0].Use = "common"
	p.Scene = &intake.SceneSuggestion{ID: "another"}
	require.False(t, sceneReference(p, photo, inputs, saved))
	p.Scene.ID = photo.Hash
	require.True(t, sceneReference(p, photo, inputs, []string{"other", photo.URL}))
}

func TestChatGalleryUsesOnlyMessageShotsAndSavedCommonPhotos(t *testing.T) {
	saved := &savedScene{PublicationID: "publication", Version: 3, PlanKey: "first", ConfirmKey: "confirm", Gallery: &savedGallery{Shots: []savedShot{
		{Purpose: "product_identity", Decision: "covered", Image: "main"},
		{Purpose: "usage_scene", Decision: "recommend", Image: "main"},
		{Purpose: "structure", Decision: "photograph"},
		{Purpose: "detail_closeup", Decision: "recommend", Image: "second"},
	}}}
	stage := &imageagent.GalleryStage{FirstKey: "first", FirstAction: "confirm", Shots: []imageagent.ImageSetSlotOriginal{
		{TaskID: "usage_scene", OriginalID: collection.StableID("org", "publication", "source-image", "main")},
		{TaskID: "detail_closeup", OriginalID: collection.StableID("org", "publication", "source-image", "second")},
	}}
	require.True(t, saved.matchesGallery("org", stage))
	stage.Shots[1].OriginalID = collection.StableID("org", "publication", "source-image", "variant")
	require.False(t, saved.matchesGallery("org", stage))
	stage.Shots = stage.Shots[:1]
	require.False(t, saved.matchesGallery("org", stage))
	stage.Shots[0].TaskID = "structure"
	require.False(t, saved.matchesGallery("org", stage))
}
