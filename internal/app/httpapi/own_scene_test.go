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

func TestChatGalleryExpansionCountsOnlyTheSavedOriginals(t *testing.T) {
	imgs := []collection.OwnIntakeImage{{Hash: "a", URL: "front"}, {Hash: "b", URL: "in use"}, {Hash: "c", URL: "detail"}}
	urls := []string{"front", "in use", "detail"}
	e := &intake.GalleryExpansion{Total: 8, Style: "自然光"}
	p := intake.Proposal{Gallery: map[string]intake.SceneAssessment{}, Expansion: e, SceneReview: &intake.SceneAssessment{Decision: "covered", SceneSuggestion: intake.SceneSuggestion{ID: "b", Value: "使用中"}}}
	for _, r := range []string{"structure", "product_identity", "key_benefits", "product_overview"} {
		p.Gallery[r] = intake.SceneAssessment{Decision: "covered", SceneSuggestion: intake.SceneSuggestion{ID: "a", Value: "正面"}}
	}
	p.Gallery["detail_closeup"] = intake.SceneAssessment{Decision: "photograph", SceneSuggestion: intake.SceneSuggestion{ID: "c", Value: "需补拍接缝"}}
	for _, img := range imgs {
		p.Photos = append(p.Photos, intake.PhotoChoice{ID: img.Hash, Use: "common"})
	}
	for _, v := range []string{"窗边", "门口", "床下", "沙发", "走廊"} {
		e.Frames = append(e.Frames, intake.GalleryFrame{ID: "c", Purpose: "usage_scene", Value: v})
	}
	key := func(k string) string { return k }
	g := savedGalleryPlan(p, imgs, imgs, urls, key)
	require.NotNil(t, g)
	require.Len(t, g.Shots, 5)
	require.Len(t, g.Assessment, 6)
	require.Equal(t, "photograph", g.Assessment[3].Decision)
	require.Nil(t, savedGalleryPlan(p, imgs, imgs, urls[1:], key))
	require.Nil(t, savedGalleryPlan(p, imgs[1:], imgs, urls, key))
	require.Nil(t, savedGalleryPlan(p, imgs, imgs, []string{"front", "detail", "detail"}, key))
	s := &savedScene{Gallery: g, PublicationID: "pub"}
	stage := &imageagent.GalleryStage{Expansion: g.Expansion}
	for _, shot := range g.Shots {
		require.Equal(t, "detail", shot.Image)
		stage.Shots = append(stage.Shots, imageagent.ImageSetSlotOriginal{TaskID: shot.Purpose, OriginalID: collection.StableID("org", "pub", "source-image", shot.Image)})
	}
	require.True(t, s.matchesGallery("org", stage))
	changed := *stage.Expansion
	changed.Style = "变动"
	stage.Expansion = &changed
	require.False(t, s.matchesGallery("org", stage))
	stage.Expansion = nil
	require.False(t, s.matchesGallery("org", stage))
}
