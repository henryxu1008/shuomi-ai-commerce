package automaticfxruntime

import (
	"context"
	"errors"
	"strings"

	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
)

// Only read methods: unlike Control, this probe cannot start, signal or dispatch work.
type retainedTickReader interface {
	DescribeSchedule(context.Context, *svc.DescribeScheduleRequest, ...grpc.CallOption) (*svc.DescribeScheduleResponse, error)
	DescribeWorkflowExecution(context.Context, *svc.DescribeWorkflowExecutionRequest, ...grpc.CallOption) (*svc.DescribeWorkflowExecutionResponse, error)
	GetWorkflowExecutionHistory(context.Context, *svc.GetWorkflowExecutionHistoryRequest, ...grpc.CallOption) (*svc.GetWorkflowExecutionHistoryResponse, error)
}

// RetainedTickObservation identifies two exact runs at one point in time. It is
// not worker admission, an exclusive lease, proof of settlement or a release receipt.
type RetainedTickObservation struct {
	namespace         string
	tickID            string
	tickRun           string
	coordinatorRun    string
	coordinatorEvents int64
	originalDueTimer  int64
}

var errRetainedTick = errors.New("original FX tick history was not confirmed")

func sameFXRun(e *common.WorkflowExecution, id, run string) bool {
	return id != "" && run != "" && e.GetWorkflowId() == id && e.GetRunId() == run
}

func retainedRun(ctx context.Context, c retainedTickReader, ns, id, run, kind string, state enums.WorkflowExecutionStatus) (*svc.DescribeWorkflowExecutionResponse, error) {
	d, err := c.DescribeWorkflowExecution(ctx, &svc.DescribeWorkflowExecutionRequest{Namespace: ns, Execution: &common.WorkflowExecution{WorkflowId: id, RunId: run}})
	i := d.GetWorkflowExecutionInfo()
	if err != nil || !sameFXRun(i.GetExecution(), id, run) || i.GetType().GetName() != kind || i.GetTaskQueue() != TaskQueue || i.GetStatus() != state || len(d.GetPendingActivities()) != 0 || len(d.GetPendingChildren()) != 0 || len(d.GetPendingNexusOperations()) != 0 || len(d.GetCallbacks()) != 0 {
		return nil, errRetainedTick
	}
	return d, nil
}

// Bounded, non-blocking reads of the specified exact run. Never load archival
// history, accept raw/partial pages, or expose payloads in logs or evidence.
func retainedEvents(ctx context.Context, c retainedTickReader, ns, id, run string, limit int) ([]*history.HistoryEvent, error) {
	req := &svc.GetWorkflowExecutionHistoryRequest{Namespace: ns, Execution: &common.WorkflowExecution{WorkflowId: id, RunId: run}, MaximumPageSize: 64, SkipArchival: true}
	var events []*history.HistoryEvent
	for n := 0; n < 32; n++ {
		r, err := c.GetWorkflowExecutionHistory(ctx, req)
		if err != nil || r.GetHistory() == nil || r.GetArchived() || len(r.GetRawHistory()) != 0 {
			return nil, errRetainedTick
		}
		for _, e := range r.GetHistory().GetEvents() {
			if len(events) >= limit || e.GetEventId() != int64(len(events)+1) {
				return nil, errRetainedTick
			}
			events = append(events, e)
		}
		if len(r.GetNextPageToken()) == 0 {
			return events, nil
		}
		req.NextPageToken = r.GetNextPageToken()
	}
	return nil, errRetainedTick
}

func firstTickEvents(events []*history.HistoryEvent, id, run string) bool {
	if len(events) < 2 || events[0].GetEventType() != enums.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED || events[1].GetEventType() != enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED {
		return false
	}
	start := events[0].GetWorkflowExecutionStartedEventAttributes()
	task := events[1].GetWorkflowTaskScheduledEventAttributes()
	return start.GetWorkflowId() == id && start.GetOriginalExecutionRunId() == run && start.GetFirstExecutionRunId() == run && start.GetContinuedExecutionRunId() == "" && start.GetContinuedFailure() == nil && start.GetAttempt() == 1 && start.GetWorkflowType().GetName() == TickWorkflowName && start.GetTaskQueue().GetName() == TaskQueue &&
		start.GetParentWorkflowExecution() == nil && start.GetRetryPolicy() == nil && start.GetCronSchedule() == "" && len(start.GetInput().GetPayloads()) == 0 && len(start.GetCompletionCallbacks()) == 0 &&
		task.GetAttempt() == 1 && task.GetTaskQueue().GetName() == TaskQueue
}

// ObserveRetainedTick validates the schedule's original run and a caller-pinned
// coordinator. Caller-provided IDs must come from the original installation,
// not guessed from workflow names. This read never certifies the queue as idle.
func ObserveRetainedTick(ctx context.Context, c retainedTickReader, ns, tickID, tickRun, coordinatorRun string) (*RetainedTickObservation, error) {
	return observeRetainedTick(ctx, c, ns, tickID, tickRun, coordinatorRun, 0, nil)
}

func observeRetainedTick(ctx context.Context, c retainedTickReader, ns, tickID, tickRun, coordinatorRun string, dueTimer int64, receipt func(Intent) bool) (*RetainedTickObservation, error) {
	if ctx == nil || c == nil || ns == "" || !strings.HasPrefix(tickID, TickSignal+"-") || tickRun == "" || coordinatorRun == "" {
		return nil, errRetainedTick
	}
	s, err := c.DescribeSchedule(ctx, &svc.DescribeScheduleRequest{Namespace: ns, ScheduleId: ScheduleID})
	runs := s.GetInfo().GetRunningWorkflows()
	if err != nil || !validStatusSchedule(s.GetSchedule(), StatusSnapshot{}) || s.GetInfo().GetBufferSize() != 0 || len(runs) != 1 || !sameFXRun(runs[0], tickID, tickRun) {
		return nil, errRetainedTick
	}
	d, err := retainedRun(ctx, c, ns, tickID, tickRun, TickWorkflowName, enums.WORKFLOW_EXECUTION_STATUS_RUNNING)
	p := d.GetPendingWorkflowTask()
	if err != nil || d.GetWorkflowExecutionInfo().GetHistoryLength() != 2 || p.GetState() != enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED || p.GetAttempt() != 1 || !p.GetScheduledTime().IsValid() || p.GetStartedTime() != nil {
		return nil, errRetainedTick
	}
	coord, err := retainedRun(ctx, c, ns, CoordinatorID, coordinatorRun, CoordinatorWorkflowName, enums.WORKFLOW_EXECUTION_STATUS_RUNNING)
	if err != nil || (dueTimer == 0 && coord.GetPendingWorkflowTask() != nil) || (dueTimer != 0 && coord.GetPendingWorkflowTask() == nil) {
		return nil, errRetainedTick
	}
	count := coord.GetWorkflowExecutionInfo().GetHistoryLength()
	if count < 1 || count > 1024 {
		return nil, errRetainedTick
	}
	if dueTimer != 0 {
		p := coord.GetPendingWorkflowTask()
		if p.GetAttempt() != 1 || p.GetState() != enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED || !p.GetScheduledTime().IsValid() || p.GetStartedTime() != nil {
			return nil, errRetainedTick
		}
		ev, err := retainedEvents(ctx, c, ns, CoordinatorID, coordinatorRun, 1024)
		if err != nil || int64(len(ev)) != count || !knownOriginalCycle(ev, coordinatorRun) || !knownDueTask(ev, dueTimer, receipt) {
			return nil, errRetainedTick
		}
	}
	if dueTimer == 0 {
		ev, err := retainedEvents(ctx, c, ns, CoordinatorID, coordinatorRun, 4)
		if err != nil || int64(len(ev)) != count || !emptyInitialCoordinator(ev, coordinatorRun) {
			return nil, errRetainedTick
		}
	}
	ev, err := retainedEvents(ctx, c, ns, tickID, tickRun, 2)
	if err != nil || len(ev) != 2 || !firstTickEvents(ev, tickID, tickRun) {
		return nil, errRetainedTick
	}
	return &RetainedTickObservation{ns, tickID, tickRun, coordinatorRun, count, dueTimer}, nil
}

func workflowCompletion(e *history.HistoryEvent, scheduled, started int64) bool {
	a := e.GetWorkflowTaskCompletedEventAttributes()
	return e.GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_COMPLETED && a != nil && a.GetScheduledEventId() == scheduled && a.GetStartedEventId() == started
}

// The only allowed tick commands are SignalExternal and normal completion.
// The command intentionally specifies no RunID. Therefore the sender ack alone
// cannot prove delivery to the original coordinator; also check the receiver.
func (o *RetainedTickObservation) sentOnce(ev []*history.HistoryEvent) bool {
	if len(ev) != 10 || !firstTickEvents(ev, o.tickID, o.tickRun) {
		return false
	}
	want := []enums.EventType{enums.EVENT_TYPE_WORKFLOW_TASK_STARTED, enums.EVENT_TYPE_WORKFLOW_TASK_COMPLETED, enums.EVENT_TYPE_SIGNAL_EXTERNAL_WORKFLOW_EXECUTION_INITIATED, enums.EVENT_TYPE_EXTERNAL_WORKFLOW_EXECUTION_SIGNALED, enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED, enums.EVENT_TYPE_WORKFLOW_TASK_STARTED, enums.EVENT_TYPE_WORKFLOW_TASK_COMPLETED, enums.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED}
	for i, k := range want {
		if ev[i+2].GetEventType() != k {
			return false
		}
	}
	cmd := ev[4].GetSignalExternalWorkflowExecutionInitiatedEventAttributes()
	ack := ev[5].GetExternalWorkflowExecutionSignaledEventAttributes()
	end := ev[9].GetWorkflowExecutionCompletedEventAttributes()
	validTarget := func(e *common.WorkflowExecution) bool {
		return e.GetWorkflowId() == CoordinatorID && (e.GetRunId() == "" || e.GetRunId() == o.coordinatorRun)
	}
	return ev[2].GetWorkflowTaskStartedEventAttributes().GetScheduledEventId() == 2 && workflowCompletion(ev[3], 2, 3) &&
		cmd.GetWorkflowTaskCompletedEventId() == 4 && cmd.GetSignalName() == TickSignal && originalJSON(cmd.GetInput(), &struct{}{}) && cmd.GetNamespace() == o.namespace && !cmd.GetChildWorkflowOnly() && validTarget(cmd.GetWorkflowExecution()) &&
		ack.GetInitiatedEventId() == 5 && ack.GetNamespace() == o.namespace && validTarget(ack.GetWorkflowExecution()) &&
		ev[6].GetWorkflowTaskScheduledEventAttributes().GetAttempt() == 1 && ev[7].GetWorkflowTaskStartedEventAttributes().GetScheduledEventId() == 7 && workflowCompletion(ev[8], 7, 8) &&
		end.GetWorkflowTaskCompletedEventId() == 9 && end.GetNewExecutionRunId() == ""
}

// VerifyDelivery proves the original run completed normally and its signal was
// followed by a completed workflow task on the pinned coordinator run. It does
// not assert that an exchange rate was fetched/published or that it is safe to
// start services: settlement, queue isolation and all original guards are separate.
func (o *RetainedTickObservation) VerifyDelivery(ctx context.Context, c retainedTickReader) error {
	_, err := o.deliveryLength(ctx, c)
	return err
}

// History for an exact Temporal run is append-only. Both original run IDs,
// normal Tick termination, and the full accepted receiver history are checked
// here. Equal lengths across the same runs fence all post-query/stop events.
func (o *RetainedTickObservation) deliveryLength(ctx context.Context, c retainedTickReader) (int64, error) {
	if ctx == nil || c == nil || o == nil || o.coordinatorEvents <= 0 || o.coordinatorRun == "" {
		return 0, errRetainedTick
	}
	d, err := retainedRun(ctx, c, o.namespace, o.tickID, o.tickRun, TickWorkflowName, enums.WORKFLOW_EXECUTION_STATUS_COMPLETED)
	if err != nil || d.GetPendingWorkflowTask() != nil || d.GetWorkflowExecutionInfo().GetHistoryLength() != 10 {
		return 0, errRetainedTick
	}
	ev, err := retainedEvents(ctx, c, o.namespace, o.tickID, o.tickRun, 10)
	if err != nil || !o.sentOnce(ev) {
		return 0, errRetainedTick
	}
	coord, err := retainedRun(ctx, c, o.namespace, CoordinatorID, o.coordinatorRun, CoordinatorWorkflowName, enums.WORKFLOW_EXECUTION_STATUS_RUNNING)
	if err != nil || coord.GetPendingWorkflowTask() != nil {
		return 0, errRetainedTick
	}
	ev, err = retainedEvents(ctx, c, o.namespace, CoordinatorID, o.coordinatorRun, 1152)
	if err != nil || int64(len(ev)) != coord.GetWorkflowExecutionInfo().GetHistoryLength() || int64(len(ev)) <= o.coordinatorEvents {
		return 0, errRetainedTick
	}
	if !o.settledIsolatedHistory(ev[o.coordinatorEvents:]) {
		return 0, errRetainedTick
	}
	return int64(len(ev)), nil
}
