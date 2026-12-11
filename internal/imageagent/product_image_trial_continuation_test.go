package imageagent

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProductImageTrialContinuationUsesOnlyTheOriginalTaskKey(t *testing.T) {
	var scope ProductImageTrialScope
	require.NoError(t, json.Unmarshal([]byte(`{
		"OrganizationID":"company", "ActorID":"actor", "MemberID":"member",
		"ItemID":"10101010-1010-4010-8010-101010101010", "PublicationID":"edition",
		"SourceVersion":1, "TaskKey":"20202020-2020-4020-8020-202020202020", "ExpiresUnix":2000000000,
		"PriorPlanningTaskID":"30303030-3030-4030-8030-303030303030",
		"Goals":[{"id":"scene","group":"carousel","purpose":"usage_scene","brief":"Show the original product in use.",
			"generationApproved":true,"visibleRequirements":{"setting":{"expected":"studio","allowed":["studio","home"]}}}]
	}`), &scope))
	require.False(t, scope.Valid(), "a continuation cannot select a different idempotency key")
	scope.TaskKey = ProductImagePlanningContinuationKey(scope.PriorPlanningTaskID)
	require.True(t, scope.Valid())
}
