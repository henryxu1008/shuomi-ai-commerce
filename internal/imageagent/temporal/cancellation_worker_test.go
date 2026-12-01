package temporal

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	sdkactivity "go.temporal.io/sdk/activity"
	sdkconverter "go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/workflow"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

func TestImageCancellationPersistsReceiptAndStopsNewChildrenWhileProofIsPending(t *testing.T) {
	env := newWorkflowEnv(t)
	plan := sevenSlotPlan()
	plan.Slots = plan.Slots[:3]
	plan.Set = &imageagent.ImageSetPlan{Source: imageagent.ImageSourceBinding{OwnProduct: true}}
	input := manualWorkflowInput(plan)
	input.MaxConcurrentSlots = 2
	env.OnGetVersion(imageCancellationCapacityPatch, workflow.DefaultVersion, 1).Return(workflow.Version(1))
	var started []string
	env.SetOnChildWorkflowStartedListener(func(_ *workflow.Info, _ workflow.Context, args sdkconverter.EncodedValues) {
		var child SlotWorkflowV3Input
		require.NoError(t, args.Get(&child))
		started = append(started, child.Slot.ID)
	})
	var receiptAt, proofFinishedAt time.Time
	env.OnWorkflow(ImageSlotWorkflowV3, mock.Anything, mock.Anything).Return(func(ctx workflow.Context, in SlotWorkflowV3Input) (SlotWorkflowV3Result, error) {
		code := imageagent.SlotProviderOutcomeUnknownCode
		phase := imageagent.SlotEffectV3ProviderUnknown
		if in.Slot.ID == "slot-1" {
			if err := workflow.Sleep(ctx, time.Second); err != nil {
				return SlotWorkflowV3Result{}, err
			}
		} else {
			_ = workflow.Sleep(ctx, 30*time.Second)
			code, phase = imageagent.SlotProviderNotDispatchedCode, imageagent.SlotEffectV3ProviderNotDispatched
		}
		return SlotWorkflowV3Result{
			Published: imageagent.SlotEffectV3PublishedResult{SlotID: in.Slot.ID, Attempt: in.Attempt},
			Status:    imageagent.SlotStatusBlocked, ErrorCode: code, EffectPhase: phase,
		}, nil
	})
	env.RegisterActivityWithOptions(func(_ context.Context, in localImageSetSlotInput) (localImageSetSlotResult, error) {
		id := in.Slot.Result.Published.SlotID
		if id == "slot-1" && !in.VerificationFinished {
			return localImageSetSlotResult{NeedsProof: true}, nil
		}
		return localImageSetSlotResult{Slot: imageagent.SlotProjection{
			Slot:      imageagent.Slot{ID: id, Status: imageagent.SlotStatusBlocked},
			ErrorCode: imageagent.SlotProviderNotDispatchedCode,
			Closure:   &imageagent.ImageSlotClosure{UnitVersion: "ai-micropoint-v1", Kind: "not_dispatched"},
		}}, nil
	}, sdkactivity.RegisterOptions{Name: activityPersistLocalImageSetSlot})
	env.RegisterActivityWithOptions(func(context.Context, PersistSlotResultV3ActivityInput) ([]imageSetSlotProof, error) {
		return nil, nil
	}, sdkactivity.RegisterOptions{Name: activityVerifyImageSetSlotProof})
	env.OnActivity(activityPersistPendingCommand, mock.Anything, mock.MatchedBy(func(in PersistPendingCommandActivityInput) bool {
		return in.Receipt != nil && in.Receipt.ActionID == "cancel-while-verifying" && in.Receipt.Kind == signalCancel
	})).Run(func(mock.Arguments) { receiptAt = env.Now() }).Return(nil).Once()
	env.OnActivity(activityVerifyImageSetSlotProof, mock.Anything, mock.Anything).After(15*time.Second).Run(func(mock.Arguments) {
		proofFinishedAt = env.Now()
	}).Return([]imageSetSlotProof{{Kind: imageSetProofCapacity, Status: imageSetProofCapacityClosed}}, nil).Once()
	env.RegisterDelayedCallback(func() {
		requireWorkflowUpdate(t, env, signalCancel, CancelSignal{RunID: input.RunID, PlanRevision: plan.Revision, ActorID: "user-a", ActionID: "cancel-while-verifying"})
	}, 2*time.Second)

	env.ExecuteWorkflow(func(ctx workflow.Context) (WorkflowResult, error) {
		input.projectionExecutionID = workflow.GetInfo(ctx).WorkflowExecution.RunID
		return runImageAgentWorkflow(ctx, input)
	})
	require.NoError(t, env.GetWorkflowError())
	var result WorkflowResult
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, imageagent.RunStatusCancelled, result.Status)
	require.ElementsMatch(t, []string{"slot-1", "slot-2"}, started)
	require.False(t, proofFinishedAt.IsZero())
	require.False(t, receiptAt.IsZero())
	require.True(t, receiptAt.Before(proofFinishedAt), "cancellation must save the receipt while verification still waits")
	env.AssertExpectations(t)
}
