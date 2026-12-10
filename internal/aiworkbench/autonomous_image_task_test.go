package aiworkbench

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

func TestImagePlanningReceiptUsesFrozenOutputVersion(t *testing.T) {
	digest := strings.Repeat("a", 64)
	goals := []imageagent.ProductImageGoal{{ID: "detail", Group: "detail", Purpose: "structure"}}
	basis := imageagent.ProductImagePlanningBasis{Goals: goals, Originals: []imageagent.PlanningOriginal{{ID: "source"}}}
	task := BusinessTask{ExecutionRequestDigest: digest}
	receipt := ImagePlanningReceipt{Version: ImagePlanningReceiptVersion, InputHash: digest, IntentHash: digest,
		Basis: basis, SourceContentSHA256: []string{digest}}
	legacy := imageagent.ProductImagePlan{Version: aicapability.ProductImagePlanningSchemaVersion,
		Slots: []imageagent.PlannedImageSlot{{GoalID: "detail", Action: "pad", SourceID: "source"}}}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	receipt.Output = string(raw)
	oldIntent := ImageTaskIntent{Autonomous: &AutonomousImageExecution{Goals: goals}}
	evidenceIntent := ImageTaskIntent{Autonomous: &AutonomousImageExecution{Goals: goals, PlanningOutputVersion: imageagent.ProductImageEvidencePlanVersion}}
	require.True(t, receipt.ValidFor(task, oldIntent))
	require.False(t, receipt.ValidFor(task, evidenceIntent))

	legacy.Version = imageagent.ProductImageEvidencePlanVersion
	legacy.Slots[0].Coverage = []imageagent.PlanningCoverage{{SourceID: "source", Fit: "pad"}}
	legacy.Slots[0].Reason = "The whole assembly is visible; only the frame needs to be extended."
	raw, err = json.Marshal(legacy)
	require.NoError(t, err)
	receipt.Output = string(raw)
	require.True(t, receipt.ValidFor(task, evidenceIntent))
	require.False(t, receipt.ValidFor(task, oldIntent))
}
