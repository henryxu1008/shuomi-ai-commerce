package temporal

import (
	"context"
	"fmt"
	"sync"
	"time"

	sdkactivity "go.temporal.io/sdk/activity"
	sdkworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

const (
	imageCancellationTaskQueue     = "image-agent-organization-cancellation-v1"
	imageCancellationCapacityPatch = "image-agent-cancellation-capacity-v1"
)

type imageAgentWorkers struct {
	sdkworker.Worker
	cancellation     sdkworker.Worker
	stopCancellation sync.Once
}

func (w *imageAgentWorkers) Start() error {
	if err := w.cancellation.Start(); err != nil {
		return fmt.Errorf("start image cancellation activities: %w", err)
	}
	if err := w.Worker.Start(); err != nil {
		w.stopCancellation.Do(w.cancellation.Stop)
		return err
	}
	return nil
}

func (w *imageAgentWorkers) Run(interrupt <-chan interface{}) error {
	if err := w.cancellation.Start(); err != nil {
		return fmt.Errorf("start image cancellation activities: %w", err)
	}
	defer w.stopCancellation.Do(w.cancellation.Stop)
	return w.Worker.Run(interrupt)
}

func (w *imageAgentWorkers) Stop() {
	w.Worker.Stop()
	w.stopCancellation.Do(w.cancellation.Stop)
}

func registerCancellationActivities(registrar activityRegistrar, activities *Activities) {
	// The short worker cannot read remote output, settle capacity, or publish.
	local := &Activities{
		repository:          activities.repository,
		slotEffectsV3:       activities.slotEffectsV3,
		executionAuthorizer: activities.executionAuthorizer,
	}
	registrar.RegisterActivityWithOptions(func(ctx context.Context, in PersistPendingCommandActivityInput) error {
		if in.Receipt == nil || in.Receipt.Kind != signalCancel {
			return imageagent.ErrCommandBlocked
		}
		return local.PersistPendingCommand(ctx, in)
	}, sdkactivity.RegisterOptions{Name: activityPersistPendingCommand})
	registrar.RegisterActivityWithOptions(func(ctx context.Context, in PersistRunStateActivityInput) error {
		if in.Projection.Plan.Set == nil || !in.Projection.Plan.Set.Source.OwnProduct ||
			!(in.CurrentNode == "cancelled" && in.Projection.Status == imageagent.RunStatusCancelled) && !useCancellationRunState(in.CurrentNode, in.Projection.Status) {
			return imageagent.ErrCommandBlocked
		}
		return local.PersistRunState(ctx, in)
	}, sdkactivity.RegisterOptions{Name: activityPersistRunState})
	projection := localImageSetSlotProjection{
		activities:       local,
		canReadOutput:    activities.generationOutputRecovery != nil,
		canCloseCapacity: activities.generationRecovery != nil,
	}
	registrar.RegisterActivityWithOptions(projection.persist, sdkactivity.RegisterOptions{Name: activityPersistLocalImageSetSlot})
}

func imageCancellationActivityContext(ctx workflow.Context) workflow.Context {
	options := workflow.GetActivityOptions(ctx)
	options.TaskQueue = imageCancellationTaskQueue
	options.ScheduleToCloseTimeout = 6 * time.Minute
	return workflow.WithActivityOptions(ctx, options)
}

func useCancellationRunState(node string, status imageagent.RunStatus) bool {
	return node == "execute_slots" && status == imageagent.RunStatusExecuting ||
		node == "approve_results" && status == imageagent.RunStatusAwaitingFinalApproval ||
		(node == "retry_slot" || node == "lifecycle_deadline") && status == imageagent.RunStatusBlocked
}
