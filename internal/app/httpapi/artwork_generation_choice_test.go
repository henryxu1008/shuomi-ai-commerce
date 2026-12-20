package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"testing"
)

type localArtworkSnapshot struct {
	d.Repository
	selection d.SharedModelSelection
}

func (s *localArtworkSnapshot) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	return d.Revision{ID: "snapshot", SchemaVersion: 1, Scope: scope, Payload: d.Payload{SharedModels: &s.selection}}, nil
}
func TestLocalArtworkSelectionOnlyUsesEligibleSnapshot(t *testing.T) {
	repo := &localArtworkSnapshot{selection: d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1}}
	runtime := fullImageApplication{artworkModels: &d.SharedModelService{Repository: repo, Catalog: &qualified.SharedCatalog{}, ArtworkOrganization: "org"}}
	route := imageagent.ImageRouteSelection{BindingID: ai.ScopedCommandID("generation-", "test", "org", "channel", "image"), RevisionID: "version-one"}
	item := imageagent.ImageGenerationOption{Route: &route, Ability: "generation", UnitVersion: agentconfig.ProviderImageUsageUnit, Model: "image"}
	project := func() map[string]any {
		view, err := runtime.artworkModelView(t.Context(), "org", []imageagent.ImageGenerationOption{item}, true)
		require.NoError(t, err)
		require.Equal(t, false, view["defaultAvailable"])
		return view
	}
	require.Equal(t, "enterprise", project()["selectionSource"])
	require.Equal(t, route, project()["selected"])
	_, e := runtime.artworkModelView(t.Context(), "other", []imageagent.ImageGenerationOption{item}, true)
	require.Error(t, e)
	item.Points = 100
	item.UnitVersion = ai.AIPointMicrounitV1
	require.Nil(t, project()["selected"])
	require.NotContains(t, project(), "selectionSource", "a missing default is not a revoked model")
	repo.selection.ModelPurposes = map[string]d.PurposeSelection{d.ArtworkPurpose: {Reference: d.ModelBindingReference{ID: route.BindingID, Version: route.RevisionID}, Model: "image"}}
	require.Equal(t, "unavailable", project()["selectionSource"])
	require.Nil(t, project()["selected"])
	repo.selection.ModelPurposes[d.GenerationDefault] = repo.selection.ModelPurposes[d.ArtworkPurpose]
	delete(repo.selection.ModelPurposes, d.ArtworkPurpose)
	require.Equal(t, "enterprise", project()["selectionSource"])
	require.Equal(t, route, project()["selected"])
	route.RevisionID = "rotated"
	require.Nil(t, project()["selected"])
	require.Equal(t, "unavailable", project()["selectionSource"])
}
