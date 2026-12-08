package aicapability

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProjectSellingPointsUsesOnlyBoundedPlanFormat(t *testing.T) {
	var wire struct {
		Format struct {
			Schema struct {
				Properties map[string]map[string]any
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(ProjectSellingPointsFormat(OperationAIWorkbenchChatPlan)), &wire))
	require.Equal(t, "string", wire.Format.Schema.Properties["question"]["type"])
	require.NotContains(t, wire.Format.Schema.Properties["question"], "minLength")
	require.NotContains(t, wire.Format.Schema.Properties, "text")

	current := ModelProfile{PromptVersion: ProjectSellingPointsBriefPlanPromptVersion, OutputSchemaVersion: ProjectSellingPointsPlanSchemaVersion}
	require.Equal(t, OperationAIWorkbenchChatPlan, current.ProjectSellingPointsOperation())
	for _, version := range []string{"v1", "v2"} {
		retired := ModelProfile{PromptVersion: "project-selling-points-plan-context-" + version, OutputSchemaVersion: "project-selling-points-plan-decision-" + version}
		require.True(t, retired.HasProjectSellingPointsVersion(), "retired requests must not enter ordinary planning")
		require.True(t, retired.IsRetiredProjectSellingPointsPlan(), "stored old receipts must be readable")
		require.Empty(t, retired.ProjectSellingPointsOperation(), "the retired schema cannot dispatch")
	}
}
