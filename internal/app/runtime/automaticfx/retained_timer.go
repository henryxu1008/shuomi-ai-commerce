package automaticfxruntime

import (
	"bytes"
	"encoding/json"
	"reflect"

	source "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/automaticfx"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/protobuf/proto"

	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
)

func originalJSON(p *common.Payloads, target any) bool {
	if len(p.GetPayloads()) != 1 {
		return false
	}
	v := p.Payloads[0]
	// The exact Go SDK default JSON converter serializes these owner structs.
	// Canonical round trip rejects unknown, duplicate or missing result fields.
	// Never print or retain payloads; only the resulting predicate is recorded.
	if len(v.GetExternalPayloads()) != 0 || string(v.GetMetadata()["encoding"]) != "json/plain" || len(v.GetMetadata()) != 1 || len(v.GetData()) > 1<<20 || json.Unmarshal(v.GetData(), target) != nil {
		return false
	}
	raw, err := json.Marshal(target)
	return err == nil && bytes.Equal(raw, v.GetData())
}

func validTaskPair(s, b, c *history.HistoryEvent) bool {
	return s.GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED && s.GetWorkflowTaskScheduledEventAttributes().GetAttempt() == 1 &&
		b.GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_STARTED && b.GetWorkflowTaskStartedEventAttributes().GetScheduledEventId() == s.GetEventId() &&
		workflowCompletion(c, s.GetEventId(), b.GetEventId())
}
func completedOwnerActivity(s, b, c *history.HistoryEvent, name string) bool {
	cfg := s.GetActivityTaskScheduledEventAttributes()
	return s.GetEventType() == enums.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED && cfg.GetActivityType().GetName() == name && cfg.GetTaskQueue().GetName() == TaskQueue && cfg.GetRetryPolicy().GetMaximumAttempts() == 1 &&
		b.GetEventType() == enums.EVENT_TYPE_ACTIVITY_TASK_STARTED && b.GetActivityTaskStartedEventAttributes().GetScheduledEventId() == s.GetEventId() && b.GetActivityTaskStartedEventAttributes().GetAttempt() == 1 &&
		c.GetEventType() == enums.EVENT_TYPE_ACTIVITY_TASK_COMPLETED && c.GetActivityTaskCompletedEventAttributes().GetScheduledEventId() == s.GetEventId() && c.GetActivityTaskCompletedEventAttributes().GetStartedEventId() == b.GetEventId()
}

// knownDueTask recognizes only the original published USD intent -> normal
// expiry timer -> unclaimed sticky queue schedule-to-start timeout -> one
// replacement normal-queue task. A five-minute UNKNOWN/Inspect timer does not
// have this history. Event numbers and installation dates are not policy.
func knownDueTask(events []*history.HistoryEvent, pinnedTimer int64, receipt func(Intent) bool) bool {
	if len(events) < 17 || pinnedTimer <= 0 || receipt == nil {
		return false
	}
	e := events[len(events)-17:]
	if !completedOwnerActivity(e[0], e[1], e[2], PrepareActivity) || !validTaskPair(e[3], e[4], e[5]) ||
		!completedOwnerActivity(e[6], e[7], e[8], PublishActivity) || e[6].GetActivityTaskScheduledEventAttributes().GetWorkflowTaskCompletedEventId() != e[5].GetEventId() ||
		!validTaskPair(e[9], e[10], e[11]) {
		return false
	}
	var prepared, published Intent
	var outcome PublishResult
	if !originalJSON(e[2].GetActivityTaskCompletedEventAttributes().GetResult(), &prepared) || !prepared.Publish || prepared.Attempt != 0 ||
		!originalJSON(e[6].GetActivityTaskScheduledEventAttributes().GetInput(), &published) || published.Attempt < 1 || published.Attempt > 100 ||
		!originalJSON(e[8].GetActivityTaskCompletedEventAttributes().GetResult(), &outcome) || outcome.NotDispatched || outcome.StaleSnapshot {
		return false
	}
	prepared.Attempt = published.Attempt
	matchingUSD := 0
	for _, rate := range published.Input.FX {
		if rate.Currency == "USD" && rate.RateDate == published.Day {
			matchingUSD++
		}
	}
	if matchingUSD != 1 {
		return false
	}
	due := dueForIntent(published)
	if !reflect.DeepEqual(prepared, published) || due.IsZero() {
		return false
	}
	start, fired := e[12].GetTimerStartedEventAttributes(), e[13].GetTimerFiredEventAttributes()
	if e[12].GetEventId() != pinnedTimer || e[12].GetEventType() != enums.EVENT_TYPE_TIMER_STARTED || e[13].GetEventType() != enums.EVENT_TYPE_TIMER_FIRED || start.GetTimerId() == "" || start.GetWorkflowTaskCompletedEventId() != e[11].GetEventId() ||
		fired.GetTimerId() != start.GetTimerId() || fired.GetStartedEventId() != e[12].GetEventId() || !start.GetStartToFireTimeout().IsValid() || !e[10].GetEventTime().IsValid() || !e[13].GetEventTime().IsValid() {
		return false
	}
	// Compute deadline from the workflow task's recorded start clock, not
	// machine time. A different expiry is not the same timer.
	duration := start.GetStartToFireTimeout().AsDuration()
	delta := e[10].GetEventTime().AsTime().Add(duration).Sub(due)
	if duration <= 0 || delta != 0 || e[13].GetEventTime().AsTime().Before(due) {
		return false
	}
	old, miss, repl := e[14].GetWorkflowTaskScheduledEventAttributes(), e[15].GetWorkflowTaskTimedOutEventAttributes(), e[16].GetWorkflowTaskScheduledEventAttributes()
	return e[14].GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED && old.GetAttempt() == 1 && old.GetTaskQueue().GetKind() == enums.TASK_QUEUE_KIND_STICKY && old.GetTaskQueue().GetName() != "" && old.GetTaskQueue().GetName() != TaskQueue && old.GetTaskQueue().GetNormalName() == TaskQueue &&
		e[15].GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_TIMED_OUT && miss.GetTimeoutType() == enums.TIMEOUT_TYPE_SCHEDULE_TO_START && miss.GetScheduledEventId() == e[14].GetEventId() && miss.GetStartedEventId() == 0 &&
		e[16].GetEventType() == enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED && repl.GetAttempt() == 1 && repl.GetTaskQueue().GetName() == TaskQueue && repl.GetTaskQueue().GetNormalName() == "" && (repl.GetTaskQueue().GetKind() == enums.TASK_QUEUE_KIND_NORMAL || repl.GetTaskQueue().GetKind() == enums.TASK_QUEUE_KIND_UNSPECIFIED) && receipt(published)
}

// Compare with the same SDK converter used by the original worker: a panic,
// an unknown provider outcome or any other Failed event is not a natural
// no-egress fetch result. The owner intentionally normalizes transport errors.
var unavailableFetch = temporal.NewDefaultFailureConverter(temporal.DefaultFailureConverterOptions{}).ErrorToFailure(source.ErrSourceUnavailable)

// With no pending coordinator task, the supported lane is deliberately
// narrow: first-run empty state and exactly one completed initial WFT. A
// pending-intent timer can otherwise look idle in DescribeWorkflowExecution.
func emptyInitialCoordinator(ev []*history.HistoryEvent, run string) bool {
	if len(ev) != 4 || ev[0].GetEventType() != enums.EVENT_TYPE_WORKFLOW_EXECUTION_STARTED || !validTaskPair(ev[1], ev[2], ev[3]) {
		return false
	}
	a := ev[0].GetWorkflowExecutionStartedEventAttributes()
	var state CoordinatorState
	return a.GetWorkflowId() == CoordinatorID && a.GetOriginalExecutionRunId() == run && a.GetFirstExecutionRunId() == run && a.GetContinuedExecutionRunId() == "" && a.GetAttempt() == 1 && a.GetParentWorkflowExecution() == nil && a.GetWorkflowType().GetName() == CoordinatorWorkflowName && a.GetTaskQueue().GetName() == TaskQueue && originalJSON(a.GetInput(), &state) && reflect.DeepEqual(state, CoordinatorState{})
}

// Only original WFTs, exact tick receipt, and bounded natural failed fetches
// are permitted after the checkpoint. Any prepare/publish/inspect, retry,
// timer, second sender, incomplete activity, or unexpected event fails closed.
func (o *RetainedTickObservation) settledIsolatedHistory(ev []*history.HistoryEvent) bool {
	type fetch struct{ started, ended int64 }
	fetches := map[int64]fetch{}
	var signal, scheduled, started, finalTask, lastFailure int64
	maxFetch := 1
	if o.originalDueTimer > 0 {
		scheduled = o.coordinatorEvents
		maxFetch = 2
	}
	consumed := false
	for _, e := range ev {
		switch e.GetEventType() {
		case enums.EVENT_TYPE_WORKFLOW_EXECUTION_SIGNALED:
			a := e.GetWorkflowExecutionSignaledEventAttributes()
			if signal != 0 || a.GetSignalName() != TickSignal || !originalJSON(a.GetInput(), &struct{}{}) || !sameFXRun(a.GetExternalWorkflowExecution(), o.tickID, o.tickRun) {
				return false
			}
			signal = e.GetEventId()
		case enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED:
			if scheduled != 0 || e.GetWorkflowTaskScheduledEventAttributes().GetAttempt() != 1 {
				return false
			}
			scheduled = e.GetEventId()
		case enums.EVENT_TYPE_WORKFLOW_TASK_STARTED:
			if scheduled == 0 || started != 0 || e.GetWorkflowTaskStartedEventAttributes().GetScheduledEventId() != scheduled {
				return false
			}
			started = e.GetEventId()
		case enums.EVENT_TYPE_WORKFLOW_TASK_COMPLETED:
			if scheduled == 0 || started == 0 || !workflowCompletion(e, scheduled, started) {
				return false
			}
			if signal > 0 && started > signal {
				consumed = true
			}
			finalTask = e.GetEventId()
			started, scheduled = 0, 0
		case enums.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED:
			a := e.GetActivityTaskScheduledEventAttributes()
			if finalTask == 0 || a.GetWorkflowTaskCompletedEventId() != finalTask || a.GetActivityType().GetName() != FetchActivity || a.GetTaskQueue().GetName() != TaskQueue || a.GetRetryPolicy().GetMaximumAttempts() != 1 || len(fetches) >= maxFetch {
				return false
			}
			fetches[e.GetEventId()] = fetch{}
		case enums.EVENT_TYPE_ACTIVITY_TASK_STARTED:
			a := e.GetActivityTaskStartedEventAttributes()
			f, ok := fetches[a.GetScheduledEventId()]
			if !ok || f.started != 0 || a.GetAttempt() != 1 {
				return false
			}
			f.started = e.GetEventId()
			fetches[a.GetScheduledEventId()] = f
		case enums.EVENT_TYPE_ACTIVITY_TASK_FAILED:
			a := e.GetActivityTaskFailedEventAttributes()
			f, ok := fetches[a.GetScheduledEventId()]
			if !ok || f.started == 0 || f.ended != 0 || a.GetStartedEventId() != f.started || !proto.Equal(a.GetFailure(), unavailableFetch) {
				return false
			}
			f.ended = e.GetEventId()
			lastFailure = f.ended
			fetches[a.GetScheduledEventId()] = f
		default:
			return false
		}
	}
	for _, f := range fetches {
		if f.ended == 0 {
			return false
		}
	}
	return consumed && scheduled == 0 && len(fetches) > 0 && finalTask > lastFailure
}

func knownOriginalCycle(ev []*history.HistoryEvent, run string) bool {
	// This lane only recognizes the first complete original fetch/prepare/
	// publish cycle. No earlier unknown publish, continue-as-new state,
	// alternate command, second signal or other pending timer is accepted.
	const prepareToReplacement = 17
	prefix := len(ev) - prepareToReplacement
	if prefix != 14 || !emptyInitialCoordinator(ev[:4], run) {
		return false
	}
	s := ev[4].GetWorkflowExecutionSignaledEventAttributes()
	if ev[4].GetEventType() != enums.EVENT_TYPE_WORKFLOW_EXECUTION_SIGNALED || s.GetSignalName() != TickSignal || !validTaskPair(ev[5], ev[6], ev[7]) ||
		!completedOwnerActivity(ev[8], ev[9], ev[10], FetchActivity) || ev[8].GetActivityTaskScheduledEventAttributes().GetWorkflowTaskCompletedEventId() != ev[7].GetEventId() ||
		!validTaskPair(ev[11], ev[12], ev[13]) || ev[14].GetActivityTaskScheduledEventAttributes().GetWorkflowTaskCompletedEventId() != ev[13].GetEventId() {
		return false
	}
	return true
}
