package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestExistingFillUsesOriginalPreviewAndRejectsOtherWritePaths(t *testing.T) {
	const taskID = "22222222-2222-4222-8222-222222222222"
	fill := &imageagent.ProductImageExistingFill{GoalID: "scene"}
	plan := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
		{GoalID: "cover", Action: "reuse", SourceID: "front"},
		{GoalID: "scene", Action: "check", ConfirmedGap: true},
	}}
	slots, messages := autonomousReviewSlots(plan, imageagent.RunProjection{}, taskID, fill)
	require.Empty(t, messages)
	require.Len(t, slots, 2)
	require.Equal(t, asset.DeliveryMaterial{SourceID: "front"}, slots[0].Material)
	require.Equal(t, asset.DeliveryMaterial{ExistingTaskID: taskID}, slots[1].Material)
	body := deliveryRequestBody{Slots: slots, ExistingTaskID: taskID}
	require.True(t, existingImagePreviewAllowed("delivery-preview", body))
	require.False(t, existingImagePreviewAllowed("delivery-confirm", body))
	body.ExistingTaskID = "11111111-1111-4111-8111-111111111111"
	require.False(t, existingImagePreviewAllowed("delivery-preview", body))
	body.ExistingTaskID = ""
	require.False(t, existingImagePreviewAllowed("delivery-preview", body))

	intent := aiworkbench.ImageTaskIntent{Autonomous: &aiworkbench.AutonomousImageExecution{ExistingFill: fill}}
	runtime := &autonomousImageRuntime{}
	_, err := runtime.startMissingImages(t.Context(), aiworkbench.BusinessTask{}, intent, aiworkbench.ImagePlanningReceipt{}, 0)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.False(t, runtime.planningRetryAvailable(t.Context(), aiworkbench.BusinessTask{}, intent))
	require.ErrorIs(t, runtime.runPlanning(t.Context(), aiworkbench.BusinessTask{}, intent, true), aiworkbench.ErrUnavailable)
}
