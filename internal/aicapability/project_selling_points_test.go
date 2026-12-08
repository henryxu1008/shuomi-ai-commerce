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
	require.Equal(t, map[string]any{"type": "string", "minLength": float64(1), "maxLength": float64(ProductPlanningTextMaxRunes)}, wire.Format.Schema.Properties["text"])

	current := ModelProfile{PromptVersion: ProjectSellingPointsBriefPlanPromptVersion, OutputSchemaVersion: ProjectSellingPointsPlanSchemaVersion}
	require.Equal(t, OperationAIWorkbenchChatPlan, current.ProjectSellingPointsOperation())
	current.OutputSchemaVersion = "project-selling-points-plan-decision-v1"
	require.True(t, current.HasProjectSellingPointsVersion(), "retired requests must not enter ordinary planning")
	require.Empty(t, current.ProjectSellingPointsOperation(), "the retired schema cannot dispatch")
}
