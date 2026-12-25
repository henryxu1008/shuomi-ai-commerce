package automaticfxruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	schedule "go.temporal.io/api/schedule/v1"
	workflow "go.temporal.io/api/workflow/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const fixtureTickID = "platform-fx-tick-v1-2026-01-01T00:00:00Z"
const fixtureTickRun = "fixture-original-tick"
const fixtureCoordRun = "fixture-original-coordinator"
const fixtureNS = "isolated-retained"

type coldReadFixture struct {
	t            *testing.T
	schedule     *svc.DescribeScheduleResponse
	desc         map[string]*svc.DescribeWorkflowExecutionResponse
	events       map[string][]*history.HistoryEvent
	historyReads int
}

func (f *coldReadFixture) DescribeSchedule(_ context.Context, r *svc.DescribeScheduleRequest, _ ...grpc.CallOption) (*svc.DescribeScheduleResponse, error) {
	if r.GetNamespace() != fixtureNS || r.GetScheduleId() != ScheduleID {
		f.t.Fatal("unscoped schedule read")
	}
	return f.schedule, nil
}
func (f *coldReadFixture) DescribeWorkflowExecution(_ context.Context, r *svc.DescribeWorkflowExecutionRequest, _ ...grpc.CallOption) (*svc.DescribeWorkflowExecutionResponse, error) {
	d := f.desc[r.GetExecution().GetWorkflowId()]
	if r.GetNamespace() != fixtureNS || d == nil || r.GetExecution().GetRunId() == "" {
		f.t.Fatal("unscoped run read")
	}
	return d, nil
}
func (f *coldReadFixture) GetWorkflowExecutionHistory(_ context.Context, r *svc.GetWorkflowExecutionHistoryRequest, _ ...grpc.CallOption) (*svc.GetWorkflowExecutionHistoryResponse, error) {
	f.historyReads++
	d := f.desc[r.GetExecution().GetWorkflowId()]
	if d == nil || !sameFXRun(r.GetExecution(), d.GetWorkflowExecutionInfo().GetExecution().GetWorkflowId(), d.GetWorkflowExecutionInfo().GetExecution().GetRunId()) || r.GetNamespace() != fixtureNS || !r.GetSkipArchival() || r.GetWaitNewEvent() {
		f.t.Fatal("unscoped/long polling history read")
	}
	ev := f.events[r.GetExecution().GetWorkflowId()]
	if len(r.NextPageToken) == 0 {
		return &svc.GetWorkflowExecutionHistoryResponse{History: &history.History{Events: ev[:1]}, NextPageToken: []byte{1}}, nil
	}
	return &svc.GetWorkflowExecutionHistoryResponse{History: &history.History{Events: ev[1:]}}, nil
}

func event(t *testing.T, id int, kind, attr, body string) *history.HistoryEvent {
	t.Helper()
	e := &history.HistoryEvent{}
	b, err := json.Marshal(map[string]any{"eventId": fmt.Sprint(id), "eventType": "EVENT_TYPE_" + kind, attr + "EventAttributes": json.RawMessage(body)})
	if err != nil {
		t.Fatal(err)
	}
	if err := protojson.Unmarshal(b, e); err != nil {
		t.Fatal(err)
	}
	return e
}
func fixtureRead(t *testing.T) *coldReadFixture {
	s := preparedFixture()
	s.State.Paused = false
	s.State.Notes = "explicit verified initial activation"
	desc := func(id, run, kind string, n int64) *svc.DescribeWorkflowExecutionResponse {
		return &svc.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: &workflow.WorkflowExecutionInfo{Execution: &common.WorkflowExecution{WorkflowId: id, RunId: run}, Type: &common.WorkflowType{Name: kind}, TaskQueue: TaskQueue, Status: enums.WORKFLOW_EXECUTION_STATUS_RUNNING, HistoryLength: n}}
	}
	d := desc(fixtureTickID, fixtureTickRun, TickWorkflowName, 2)
	d.PendingWorkflowTask = &workflow.PendingWorkflowTaskInfo{State: enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED, Attempt: 1, ScheduledTime: timestamppb.Now()}
	f := &coldReadFixture{t: t, schedule: &svc.DescribeScheduleResponse{Schedule: s, Info: &schedule.ScheduleInfo{RunningWorkflows: []*common.WorkflowExecution{d.WorkflowExecutionInfo.Execution}, FutureActionTimes: []*timestamppb.Timestamp{timestamppb.New(time.Now().Add(time.Hour))}}}, desc: map[string]*svc.DescribeWorkflowExecutionResponse{fixtureTickID: d, CoordinatorID: desc(CoordinatorID, fixtureCoordRun, CoordinatorWorkflowName, 4)}, events: map[string][]*history.HistoryEvent{
		fixtureTickID: {event(t, 1, "WORKFLOW_EXECUTION_STARTED", "workflowExecutionStarted", fmt.Sprintf("{%q:%q,%q:%q,%q:%q,%q:1,%q:{%q:%q},%q:{%q:%q}}", "workflowId", fixtureTickID, "originalExecutionRunId", fixtureTickRun, "firstExecutionRunId", fixtureTickRun, "attempt", "workflowType", "name", TickWorkflowName, "taskQueue", "name", TaskQueue)),
			event(t, 2, "WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"taskQueue":{"name":"platform-fx-usd-v1"},"attempt":1}`)}}}
	f.events[CoordinatorID] = []*history.HistoryEvent{
		event(t, 1, "WORKFLOW_EXECUTION_STARTED", "workflowExecutionStarted", fmt.Sprintf("{%q:%q,%q:%q,%q:%q,%q:1,%q:{%q:%q},%q:{%q:%q}}", "workflowId", CoordinatorID, "originalExecutionRunId", fixtureCoordRun, "firstExecutionRunId", fixtureCoordRun, "attempt", "workflowType", "name", CoordinatorWorkflowName, "taskQueue", "name", TaskQueue)),
		event(t, 2, "WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1,"taskQueue":{"name":"platform-fx-usd-v1"}}`),
		event(t, 3, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"2"}`),
		event(t, 4, "WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", `{"scheduledEventId":"2","startedEventId":"3"}`)}
	f.events[CoordinatorID][0].GetWorkflowExecutionStartedEventAttributes().Input = ownerJSON(t, CoordinatorState{})
	return f
}

func ownerJSON(t *testing.T, value any) *common.Payloads {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return &common.Payloads{Payloads: []*common.Payload{{Metadata: map[string][]byte{"encoding": []byte("json/plain")}, Data: raw}}}
}
func (f *coldReadFixture) observed() (*RetainedTickObservation, error) {
	return ObserveRetainedTick(context.Background(), f, fixtureNS, fixtureTickID, fixtureTickRun, fixtureCoordRun)
}

func TestRetainedTickObservationDoesNotAdmitChangedState(t *testing.T) {
	f := fixtureRead(t)
	if _, err := f.observed(); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*coldReadFixture){
		"two running actions": func(f *coldReadFixture) {
			f.schedule.Info.RunningWorkflows = append(f.schedule.Info.RunningWorkflows, f.schedule.Info.RunningWorkflows[0])
		},
		"buffered": func(f *coldReadFixture) { f.schedule.Info.BufferSize = 1 },
		"pending coordinator task after cold restart": func(f *coldReadFixture) {
			c := f.desc[CoordinatorID]
			c.WorkflowExecutionInfo.HistoryLength = 31
			c.PendingWorkflowTask = &workflow.PendingWorkflowTaskInfo{State: enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED, Attempt: 1}
		},
		"pending coordinator activity": func(f *coldReadFixture) {
			f.desc[CoordinatorID].PendingActivities = []*workflow.PendingActivityInfo{{}}
		},
		"second tick attempt":   func(f *coldReadFixture) { f.desc[fixtureTickID].PendingWorkflowTask.Attempt = 2 },
		"started first attempt": func(f *coldReadFixture) { f.desc[fixtureTickID].PendingWorkflowTask.StartedTime = timestamppb.Now() },
		"reset despite same length": func(f *coldReadFixture) {
			f.events[fixtureTickID][0].GetWorkflowExecutionStartedEventAttributes().OriginalExecutionRunId = "prior"
		},
		"different scheduled history": func(f *coldReadFixture) {
			f.events[fixtureTickID][1].GetWorkflowTaskScheduledEventAttributes().TaskQueue.Name = "other"
		},
		"history id gap": func(f *coldReadFixture) { f.events[fixtureTickID][1].EventId = 3 },
		"changed after describe": func(f *coldReadFixture) {
			f.events[fixtureTickID] = append(f.events[fixtureTickID], event(t, 3, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"2"}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := fixtureRead(t)
			mut(f)
			if p, err := f.observed(); err == nil || p != nil {
				t.Fatal("returned evidence for changed state")
			}
		})
	}
}
func completedFixture(f *coldReadFixture) {
	t := f.t
	tick := f.desc[fixtureTickID]
	tick.PendingWorkflowTask = nil
	tick.WorkflowExecutionInfo.HistoryLength = 10
	tick.WorkflowExecutionInfo.Status = enums.WORKFLOW_EXECUTION_STATUS_COMPLETED
	f.events[fixtureTickID] = append(f.events[fixtureTickID],
		event(t, 3, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"2"}`),
		event(t, 4, "WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", `{"scheduledEventId":"2","startedEventId":"3"}`),
		event(t, 5, "SIGNAL_EXTERNAL_WORKFLOW_EXECUTION_INITIATED", "signalExternalWorkflowExecutionInitiated", `{"workflowTaskCompletedEventId":"4","namespace":"isolated-retained","workflowExecution":{"workflowId":"platform-fx-usd-coordinator-v1"},"signalName":"platform-fx-tick-v1"}`),
		event(t, 6, "EXTERNAL_WORKFLOW_EXECUTION_SIGNALED", "externalWorkflowExecutionSignaled", `{"initiatedEventId":"5","namespace":"isolated-retained","workflowExecution":{"workflowId":"platform-fx-usd-coordinator-v1"}}`),
		event(t, 7, "WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1}`),
		event(t, 8, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"7"}`),
		event(t, 9, "WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", `{"scheduledEventId":"7","startedEventId":"8"}`),
		event(t, 10, "WORKFLOW_EXECUTION_COMPLETED", "workflowExecutionCompleted", `{"workflowTaskCompletedEventId":"9"}`))
	h := []*history.HistoryEvent{}
	for i := 1; i <= 4; i++ {
		h = append(h, &history.HistoryEvent{EventId: int64(i)})
	}
	f.events[CoordinatorID] = append(h, event(t, 5, "WORKFLOW_EXECUTION_SIGNALED", "workflowExecutionSignaled", fmt.Sprintf(`{"signalName":"platform-fx-tick-v1","externalWorkflowExecution":{"workflowId":%q,"runId":%q}}`, fixtureTickID, fixtureTickRun)),
		event(t, 6, "WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1}`), event(t, 7, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"6"}`), event(t, 8, "WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", `{"scheduledEventId":"6","startedEventId":"7"}`))
	f.events[CoordinatorID] = append(f.events[CoordinatorID],
		event(t, 9, "ACTIVITY_TASK_SCHEDULED", "activityTaskScheduled", `{"activityType":{"name":"PlatformFXFetchV1"},"taskQueue":{"name":"platform-fx-usd-v1"},"retryPolicy":{"maximumAttempts":1},"workflowTaskCompletedEventId":"8"}`),
		event(t, 10, "ACTIVITY_TASK_STARTED", "activityTaskStarted", `{"scheduledEventId":"9","attempt":1}`),
		event(t, 11, "ACTIVITY_TASK_FAILED", "activityTaskFailed", `{"scheduledEventId":"9","startedEventId":"10"}`),
		event(t, 12, "WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1}`),
		event(t, 13, "WORKFLOW_TASK_STARTED", "workflowTaskStarted", `{"scheduledEventId":"12"}`), event(t, 14, "WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", `{"scheduledEventId":"12","startedEventId":"13"}`))
	f.events[fixtureTickID][4].GetSignalExternalWorkflowExecutionInitiatedEventAttributes().Input = ownerJSON(t, struct{}{})
	f.events[CoordinatorID][4].GetWorkflowExecutionSignaledEventAttributes().Input = ownerJSON(t, struct{}{})
	f.events[CoordinatorID][10].GetActivityTaskFailedEventAttributes().Failure = unavailableFetch
	f.desc[CoordinatorID].WorkflowExecutionInfo.HistoryLength = 14
}
func TestOriginalNaturalTickDelivery(t *testing.T) {
	for _, mut := range []string{"", "different tick recipient", "different sender", "different coordinator", "missing coordinator task", "extra tick command", "foreign later signal"} {
		t.Run(strings.ReplaceAll(mut, " ", "_"), func(t *testing.T) {
			f := fixtureRead(t)
			o, err := f.observed()
			if err != nil {
				t.Fatal(err)
			}
			completedFixture(f)
			switch mut {
			case "different tick recipient":
				f.events[fixtureTickID][4].GetSignalExternalWorkflowExecutionInitiatedEventAttributes().WorkflowExecution.RunId = "other"
			case "different sender":
				f.events[CoordinatorID][4].GetWorkflowExecutionSignaledEventAttributes().ExternalWorkflowExecution.RunId = "other"
			case "different coordinator":
				f.desc[CoordinatorID].WorkflowExecutionInfo.Execution.RunId = "other"
			case "missing coordinator task":
				f.events[CoordinatorID] = f.events[CoordinatorID][:5]
				f.desc[CoordinatorID].WorkflowExecutionInfo.HistoryLength = 5
			case "extra tick command":
				f.events[fixtureTickID][9] = &history.HistoryEvent{EventId: 10, EventType: enums.EVENT_TYPE_ACTIVITY_TASK_SCHEDULED}
			case "foreign later signal":
				f.events[CoordinatorID] = append(f.events[CoordinatorID], event(t, 15, "WORKFLOW_EXECUTION_SIGNALED", "workflowExecutionSignaled", `{"signalName":"other"}`))
				f.desc[CoordinatorID].WorkflowExecutionInfo.HistoryLength = 15
			}
			if e := o.VerifyDelivery(context.Background(), f); (mut == "") != (e == nil) {
				t.Fatalf("case %s: %v", mut, e)
			}
		})
	}
}
