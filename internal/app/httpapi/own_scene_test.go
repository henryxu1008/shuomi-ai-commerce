package httpapi

import (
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
