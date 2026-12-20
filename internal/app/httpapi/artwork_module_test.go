package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
	"net/http"
	"strings"
	"testing"
)

func TestPODArtworkRegistrationHasExactCreativeSchema(t *testing.T) {
	entries, err := (productAgentCatalog{}).ReadCatalog(context.Background())
	require.NoError(t, err)
	found := false
	for _, e := range entries {
		if e.Definition.ID == agentconfig.ArtworkAgentID {
			found = true
			require.Equal(t, agentconfig.ArtworkAgentVersion, e.Definition.Version)
			require.Equal(t, agentconfig.ArtworkParameterSchema, e.ParameterSchema)
		}
	}
	require.True(t, found, "POD must be independently configurable, not a product-image alias")
}

func TestPODArtworkRoutesAndCommandsKeepExactBoundaries(t *testing.T) {
	var starts int
	for _, route := range (fullImageModule{}).artworkRoutes() {
		require.NotContains(t, route.Path, "/prepare")
		require.NotContains(t, route.Path, "/confirm")
		if route.Path == artworkAgentBase+"/start" && route.Method == http.MethodPost {
			starts++
		}
		want := authz.PermissionImageAgentWrite
		if route.Method == http.MethodGet {
			want = authz.PermissionImageAgentRead
		}
		require.Equal(t, want, route.Permission)
	}
	require.Error(t, validateArtworkCommandBody("confirm", artworkCommandBody{PlanRevision: 1}))
	require.Equal(t, 1, starts)
	require.Error(t, validateArtworkCommandBody("cancel", artworkCommandBody{PlanRevision: 1, ResultDigest: strings.Repeat("c", 64)}))
	require.Error(t, validateArtworkHTTPRun("org", "actor", "member", "run", imageagent.RunProjection{}))
}

func TestPODArtworkResumeRequiresOriginalSaveKey(t *testing.T) {
	const original = "11111111-1111-4111-8111-111111111111"
	const replacement = "22222222-2222-4222-8222-222222222222"
	p := imageagent.RunProjection{}
	p.Run.ID = "33333333-3333-4333-8333-333333333333"
	p.Plan.Revision = 3
	p.PendingCommand = &imageagent.PendingCommandReceipt{ActionID: replacement, Kind: "approve_results", PlanRevision: p.Plan.Revision}
	var dispatched []string
	resume := func(_ context.Context, runID, actionID string) (imageagent.CommandAcknowledgement, error) {
		require.Equal(t, p.Run.ID, runID)
		dispatched = append(dispatched, actionID)
		return imageagent.CommandAcknowledgement{}, nil
	}

	err := resumeArtworkSave(context.Background(), p, original, resume)
	require.Empty(t, dispatched, "a stale tab cannot advance the replacement save")
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.NoError(t, resumeArtworkSave(context.Background(), p, replacement, resume))
	require.Equal(t, []string{replacement}, dispatched)
}
