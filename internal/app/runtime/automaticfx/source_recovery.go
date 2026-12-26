package automaticfxruntime

import (
	"context"
	"time"

	servicepb "go.temporal.io/api/workflowservice/v1"
)

const (
	sourceRecoverySignal = "platform-fx-recover-source-v1"
	recoveryInterval     = 15 * time.Minute
)

func recoveryDue(failedAt, now time.Time) bool {
	return !failedAt.IsZero() && !now.Before(failedAt.Add(recoveryInterval))
}

// Only normal serving starts this check. In particular the isolated restoration
// worker must finish its original task without initiating a new observation.
func (c Control) StartSourceRecovery(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(recoveryInterval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			check, stop := context.WithTimeout(ctx, 20*time.Second)
			c.recoverSource(check)
			stop()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (c Control) recoverSource(ctx context.Context) {
	if c.Client == nil || c.Namespace == "" {
		return
	}
	state, runID, err := readRunStatus(ctx, c.Client)
	if err != nil || state.StopRequested || state.State != "SOURCE_UNAVAILABLE" || !recoveryDue(state.CheckedAt, time.Now()) {
		return
	}
	desc, err := c.Client.WorkflowService().DescribeSchedule(ctx, &servicepb.DescribeScheduleRequest{Namespace: c.Namespace, ScheduleId: ScheduleID})
	if err != nil || desc == nil || !validStatusSchedule(desc.Schedule, state) {
		return
	}
	// An ambiguous acknowledgement is resolved by the next status read. Only
	// the same failed observation in this exact run can accept the signal.
	_ = c.Client.SignalWorkflow(ctx, CoordinatorID, runID, sourceRecoverySignal, state.CheckedAt)
}
