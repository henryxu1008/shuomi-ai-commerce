package automaticfxruntime

import (
	"context"
	"errors"
	"time"

	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	taskqueue "go.temporal.io/api/taskqueue/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"google.golang.org/grpc"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	source "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/automaticfx"
)

// Pinned by the private installation adapter, not derived from the available
// queue. No endpoint, command, workflow type, signal, credentials or prices can
// be provided here.
type RetainedFXTask struct {
	Namespace, TickID, TickRun, CoordinatorRun string
	OriginalDueTimerEvent                      int64
}

// Stable identity only for this exact, claimed original run. An old poller
// entry may briefly outlive the stopped SDK worker; no other identity qualifies.
func (t RetainedFXTask) WorkerIdentity() string { return "retained-isolated-original-fx/" + t.TickRun }

type retainedFXReader interface {
	retainedTickReader
	ListSchedules(context.Context, *svc.ListSchedulesRequest, ...grpc.CallOption) (*svc.ListSchedulesResponse, error)
	ListWorkflowExecutions(context.Context, *svc.ListWorkflowExecutionsRequest, ...grpc.CallOption) (*svc.ListWorkflowExecutionsResponse, error)
	DescribeTaskQueue(context.Context, *svc.DescribeTaskQueueRequest, ...grpc.CallOption) (*svc.DescribeTaskQueueResponse, error)
}

var errRetainedVisibilityLag = errors.New("original completed FX run not yet reflected in visibility")

// Fixed diagnostic phases describe where an isolated attempt refused to
// certify success. They grant no retry/continuation and contain no error data.
type retainedFXStage uint8

const (
	retainedFXUnclassified retainedFXStage = iota
	retainedFXSettledDescribe
	retainedFXSettledHistory
	retainedFXSettledQuery
	retainedFXSettledCheck
	retainedFXHistoryRecheck
	retainedFXPostStopQueue
	retainedFXFinalPrice
)

func (s retainedFXStage) code() string {
	switch s {
	case retainedFXSettledDescribe:
		return "settled-describe"
	case retainedFXSettledHistory:
		return "settled-history"
	case retainedFXSettledQuery:
		return "settled-query"
	case retainedFXSettledCheck:
		return "settled-check"
	case retainedFXHistoryRecheck:
		return "history-recheck"
	case retainedFXPostStopQueue:
		return "post-stop-queue"
	case retainedFXFinalPrice:
		return "final-price"
	default:
		return "owner-prerequisite-or-unclassified"
	}
}

type retainedFXStageError struct {
	stage retainedFXStage
	cause error
}

func (e *retainedFXStageError) Error() string { return e.stage.code() }
func (e *retainedFXStageError) Unwrap() error { return e.cause }

func markRetainedFXStage(stage retainedFXStage, err error) error {
	if err == nil {
		return nil
	}
	var specific *retainedFXStageError
	if errors.As(err, &specific) && specific != nil {
		stage = specific.stage
	}
	return &retainedFXStageError{stage: stage, cause: err}
}

// RetainedFXFailureStage returns only a fixed phase, never a raw cause. An
// unclassified error still means UNKNOWN and is not safe to retry.
func RetainedFXFailureStage(err error) string {
	var specific *retainedFXStageError
	if errors.As(err, &specific) && specific != nil {
		return specific.stage.code()
	}
	return retainedFXUnclassified.code()
}

func (t RetainedFXTask) isolatedQueues(ctx context.Context, c retainedFXReader, before bool, evidence *RetainedFXQueueEvidence) error {
	schedules, e := c.ListSchedules(ctx, &svc.ListSchedulesRequest{Namespace: t.Namespace, MaximumPageSize: 2})
	if e != nil || len(schedules.GetNextPageToken()) != 0 || len(schedules.GetSchedules()) != 1 || schedules.GetSchedules()[0].GetScheduleId() != ScheduleID {
		return ErrControlUnknown
	}
	s, e := c.DescribeSchedule(ctx, &svc.DescribeScheduleRequest{Namespace: t.Namespace, ScheduleId: ScheduleID})
	future := s.GetInfo().GetFutureActionTimes()
	if e != nil || !validStatusSchedule(s.GetSchedule(), StatusSnapshot{}) || s.GetInfo().GetBufferSize() != 0 || len(future) == 0 || !future[0].IsValid() || !future[0].AsTime().After(time.Now().Add(3*time.Minute)) {
		return ErrControlUnknown
	}
	running := s.GetInfo().GetRunningWorkflows()
	if before && (len(running) != 1 || !sameFXRun(running[0], t.TickID, t.TickRun)) || len(running) > 1 || len(running) == 1 && !sameFXRun(running[0], t.TickID, t.TickRun) {
		return ErrControlUnknown
	}
	req := &svc.ListWorkflowExecutionsRequest{Namespace: t.Namespace, Query: "ExecutionStatus = 'Running'", PageSize: 5}
	seenTick, seenCoord := false, false
	var complete bool
	for pages := 0; pages < 8; pages++ {
		res, e := c.ListWorkflowExecutions(ctx, req)
		if e != nil || res == nil {
			return ErrControlUnknown
		}
		for _, i := range res.GetExecutions() {
			switch {
			case !seenCoord && sameFXRun(i.GetExecution(), CoordinatorID, t.CoordinatorRun) && i.GetType().GetName() == CoordinatorWorkflowName && i.GetTaskQueue() == TaskQueue:
				seenCoord = true
			case !seenTick && sameFXRun(i.GetExecution(), t.TickID, t.TickRun) && i.GetType().GetName() == TickWorkflowName && i.GetTaskQueue() == TaskQueue:
				seenTick = true
			default:
				return ErrControlUnknown
			}
		}
		if len(res.GetNextPageToken()) == 0 {
			complete = true
			break
		}
		req.NextPageToken = res.GetNextPageToken()
	}
	if !complete || !seenCoord || before && !seenTick {
		return ErrControlUnknown
	}
	lag := !before && (len(running) != 0 || seenTick)
	for _, kind := range []enums.TaskQueueType{enums.TASK_QUEUE_TYPE_WORKFLOW, enums.TASK_QUEUE_TYPE_ACTIVITY} {
		q, e := c.DescribeTaskQueue(ctx, &svc.DescribeTaskQueueRequest{Namespace: t.Namespace, TaskQueue: &taskqueue.TaskQueue{Name: TaskQueue, Kind: enums.TASK_QUEUE_KIND_NORMAL}, TaskQueueType: kind, ReportStats: true})
		if e != nil || q.GetStats() == nil || (before && len(q.GetPollers()) != 0) {
			return ErrControlUnknown
		}
		if !before {
			if len(q.GetPollers()) > 1 {
				return ErrControlUnknown
			}
			for _, poll := range q.GetPollers() {
				if poll.GetIdentity() != t.WorkerIdentity() {
					return ErrControlUnknown
				}
			}
		}
		max := int64(0)
		if before && kind == enums.TASK_QUEUE_TYPE_WORKFLOW {
			max = 1
			if t.OriginalDueTimerEvent > 0 {
				max = 2
			}
		}
		count := q.GetStats().GetApproximateBacklogCount()
		if before && kind == enums.TASK_QUEUE_TYPE_WORKFLOW && evidence != nil {
			// An explicit original expired-task receipt must still match the
			// live three-row queue. Never silently fall back on stale evidence.
			if max != 2 || count != 3 || !evidence.matches(ctx, c, t) {
				return ErrControlUnknown
			}
			max = count
		}
		if count != max {
			return ErrControlUnknown
		}
		for _, stat := range q.GetStatsByPriorityKey() {
			if stat == nil || stat.ApproximateBacklogCount < 0 || stat.ApproximateBacklogCount > max {
				return ErrControlUnknown
			}
		}
	}
	if lag {
		return errRetainedVisibilityLag
	}
	return nil
}

// NewOwnerWorker registers the same two workflows and four activities for
// both ordinary serving and the one-shot original owner; registration does
// not poll, fetch, bootstrap or publish.
func NewOwnerWorker(c client.Client, prices *d.PlatformPricesService) (worker.Worker, error) {
	if c == nil || prices == nil || prices.Repository == nil {
		return nil, d.ErrUnavailable
	}
	w := worker.New(c, TaskQueue, worker.Options{})
	if err := RegisterWorker(w, prices, nil); err != nil {
		return nil, err
	}
	return w, nil
}

type retainedExecution struct {
	isolated           func(context.Context, bool) error
	original           func(context.Context) (*RetainedTickObservation, error)
	revalidateAndClaim func(context.Context) error
	start              func() error
	stop               func()
	checkSettled       func(context.Context, *RetainedTickObservation) (int64, error)
	deliveryLength     func(context.Context, *RetainedTickObservation) (int64, error)
}

// Unknown is terminal for this single attempt. No retry of a worker start,
// no cancel/reset/signal/schedule action, no full server on error.
func (r retainedExecution) run(ctx context.Context) error {
	if err := r.isolated(ctx, true); err != nil {
		return err
	}
	o, err := r.original(ctx)
	if err != nil {
		return err
	}
	if err = r.revalidateAndClaim(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ErrControlUnknown
	}
	if err = r.isolated(ctx, true); err != nil {
		return err
	}
	confirmed, err := r.original(ctx)
	if err != nil || confirmed == nil || o == nil || *confirmed != *o {
		return ErrControlUnknown
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			r.stop()
		}
	}
	defer stop()
	if err = r.start(); err != nil {
		return ErrControlUnknown
	}
	t := time.NewTicker(125 * time.Millisecond)
	defer t.Stop()
	for {
		if ctx.Err() != nil {
			return ErrControlUnknown
		}
		length, err := r.checkSettled(ctx, o)
		if err != nil {
			return markRetainedFXStage(retainedFXSettledCheck, err)
		}
		if length > 0 {
			unchanged := func() error {
				now, e := r.deliveryLength(ctx, o)
				if e != nil || length != now {
					return markRetainedFXStage(retainedFXHistoryRecheck, ErrControlUnknown)
				}
				return nil
			}
			if err = unchanged(); err != nil {
				return err
			}
			stop() // even if schedule visibility lags, no worker remains polling
			for {
				err = r.isolated(ctx, false)
				if err == nil {
					return unchanged()
				}
				if !errors.Is(err, errRetainedVisibilityLag) {
					return markRetainedFXStage(retainedFXPostStopQueue, err)
				}
				select {
				case <-ctx.Done():
					return markRetainedFXStage(retainedFXPostStopQueue, ErrControlUnknown)
				case <-t.C:
				}
			}
		}
		select {
		case <-ctx.Done():
			return ErrControlUnknown
		case <-t.C:
		}
	}
}

// RunIsolatedRetainedOwner is the child-process portion only. A private
// installation adapter MUST keep the original release lock, stop all other
// task producers/pollers, enforce network isolation and record a one-shot
// receipt before poll. The caller must also verify original coordinator
// history/ledger settlement, all non-FX guards, immutable image/config and
// ownership in revalidateAndClaim, which may not be a mere poller test. The
// outer adapter verifies process exit and runs the full original idle check
// before certifying success. There is deliberately no ordinary startup flag.
func RunIsolatedRetainedOwner(ctx context.Context, c client.Client, prices *d.PlatformPricesService, task RetainedFXTask, evidence *RetainedFXQueueEvidence, revalidateAndClaim func(context.Context) error) error {
	if ctx == nil || c == nil || prices == nil || prices.Repository == nil || task.Namespace == "" || task.TickID == "" || task.TickRun == "" || task.CoordinatorRun == "" || revalidateAndClaim == nil {
		return ErrControlUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	before, err := prices.Current(ctx)
	if err != nil || before.ID == "" {
		return ErrControlUnknown
	}
	w, err := NewOwnerWorker(c, prices)
	if err != nil {
		return err
	}
	api := c.WorkflowService()
	r := retainedExecution{
		isolated: func(ctx context.Context, before bool) error { return task.isolatedQueues(ctx, api, before, evidence) },
		original: func(ctx context.Context) (*RetainedTickObservation, error) {
			return observeRetainedTick(ctx, api, task.Namespace, task.TickID, task.TickRun, task.CoordinatorRun, task.OriginalDueTimerEvent, func(i Intent) bool {
				_, err := source.InspectPublication(ctx, source.ServiceOwner{Service: prices}, i.Day, i.Attempt, i.Input)
				return err == nil
			})
		},
		revalidateAndClaim: revalidateAndClaim, start: w.Start, stop: w.Stop,
		deliveryLength: func(ctx context.Context, o *RetainedTickObservation) (int64, error) {
			return o.deliveryLength(ctx, api)
		},
		checkSettled: func(ctx context.Context, o *RetainedTickObservation) (int64, error) {
			d, e := api.DescribeWorkflowExecution(ctx, &svc.DescribeWorkflowExecutionRequest{Namespace: task.Namespace, Execution: &common.WorkflowExecution{WorkflowId: task.TickID, RunId: task.TickRun}})
			i := d.GetWorkflowExecutionInfo()
			if e != nil || !sameFXRun(i.GetExecution(), task.TickID, task.TickRun) || i.GetType().GetName() != TickWorkflowName || len(d.GetPendingActivities()) != 0 || len(d.GetPendingChildren()) != 0 || len(d.GetCallbacks()) != 0 || len(d.GetPendingNexusOperations()) != 0 || d.GetPendingWorkflowTask().GetAttempt() > 1 {
				return 0, markRetainedFXStage(retainedFXSettledDescribe, ErrControlUnknown)
			}
			coord, e := api.DescribeWorkflowExecution(ctx, &svc.DescribeWorkflowExecutionRequest{Namespace: task.Namespace, Execution: &common.WorkflowExecution{WorkflowId: CoordinatorID, RunId: task.CoordinatorRun}})
			ci := coord.GetWorkflowExecutionInfo()
			if e != nil || !sameFXRun(ci.GetExecution(), CoordinatorID, task.CoordinatorRun) || ci.GetStatus() != enums.WORKFLOW_EXECUTION_STATUS_RUNNING || len(coord.GetPendingChildren()) != 0 || len(coord.GetCallbacks()) != 0 || len(coord.GetPendingNexusOperations()) != 0 || coord.GetPendingWorkflowTask().GetAttempt() > 1 {
				return 0, markRetainedFXStage(retainedFXSettledDescribe, ErrControlUnknown)
			}
			for _, a := range coord.GetPendingActivities() {
				if a.GetActivityType().GetName() != FetchActivity || a.GetAttempt() != 1 {
					return 0, markRetainedFXStage(retainedFXSettledDescribe, ErrControlUnknown)
				}
			}
			switch i.GetStatus() {
			case enums.WORKFLOW_EXECUTION_STATUS_RUNNING:
				return 0, nil
			case enums.WORKFLOW_EXECUTION_STATUS_COMPLETED:
			default:
				return 0, markRetainedFXStage(retainedFXSettledDescribe, ErrControlUnknown)
			}
			if coord.GetPendingWorkflowTask() != nil || len(coord.GetPendingActivities()) != 0 || ci.GetHistoryLength() <= o.coordinatorEvents {
				return 0, nil
			}
			knownLength, e := o.deliveryLength(ctx, api)
			if e != nil {
				return 0, markRetainedFXStage(retainedFXSettledHistory, e)
			}
			q, e := c.QueryWorkflowWithOptions(ctx, &client.QueryWorkflowWithOptionsRequest{WorkflowID: CoordinatorID, RunID: task.CoordinatorRun, QueryType: "status", QueryRejectCondition: enums.QUERY_REJECT_CONDITION_NOT_OPEN})
			var status StatusSnapshot
			if e != nil || q == nil || q.QueryRejected != nil || q.QueryResult == nil || q.QueryResult.Get(&status) != nil || status.StopRequested {
				return 0, markRetainedFXStage(retainedFXSettledQuery, ErrControlUnknown)
			}
			// A publication or ambiguous outcome is not passive recovery under
			// network isolation. Never certify these as a successful dry run.
			switch status.State {
			case "SOURCE_UNAVAILABLE":
			default:
				return 0, markRetainedFXStage(retainedFXSettledQuery, errors.New("retained FX coordinator has not reached a known passive state"))
			}
			return knownLength, nil
		},
	}
	if err = r.run(ctx); err != nil {
		return err
	}
	after, err := prices.Current(ctx)
	if err != nil || before.ID != after.ID || before.Fingerprint != after.Fingerprint {
		return markRetainedFXStage(retainedFXFinalPrice, ErrControlUnknown)
	}
	return nil
}
