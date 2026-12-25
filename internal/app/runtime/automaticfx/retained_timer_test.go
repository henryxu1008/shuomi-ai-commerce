package automaticfxruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	workflow "go.temporal.io/api/workflow/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func originalDueFixture(t *testing.T) (*coldReadFixture, int64) {
	t.Helper()
	f := fixtureRead(t)
	h := append([]*history.HistoryEvent{}, f.events[CoordinatorID]...)
	evt := func(kind, attr, body string) { h = append(h, event(t, len(h)+1, kind, attr, body)) }
	wft := func() {
		n := len(h) + 1
		evt("WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1,"taskQueue":{"name":"platform-fx-usd-v1"}}`)
		evt("WORKFLOW_TASK_STARTED", "workflowTaskStarted", fmt.Sprintf(`{"scheduledEventId":"%d"}`, n))
		evt("WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", fmt.Sprintf(`{"scheduledEventId":"%d","startedEventId":"%d"}`, n, n+1))
	}
	act := func(name string) {
		n := len(h) + 1
		evt("ACTIVITY_TASK_SCHEDULED", "activityTaskScheduled", fmt.Sprintf(`{"activityType":{"name":%q},"taskQueue":{"name":"platform-fx-usd-v1"},"retryPolicy":{"maximumAttempts":1},"workflowTaskCompletedEventId":"%d"}`, name, n-1))
		evt("ACTIVITY_TASK_STARTED", "activityTaskStarted", fmt.Sprintf(`{"scheduledEventId":"%d","attempt":1}`, n))
		evt("ACTIVITY_TASK_COMPLETED", "activityTaskCompleted", fmt.Sprintf(`{"scheduledEventId":"%d","startedEventId":"%d"}`, n, n+1))
	}
	evt("WORKFLOW_EXECUTION_SIGNALED", "workflowExecutionSignaled", `{"signalName":"platform-fx-tick-v1"}`)
	wft()
	act(FetchActivity)
	wft()
	act(PrepareActivity)
	wft()
	act(PublishActivity)
	wft()
	start := time.Date(2026, 1, 12, 3, 4, 5, 0, time.UTC)
	h[len(h)-2].EventTime = timestamppb.New(start)
	intent := Intent{Publish: true, Day: "2026-01-12", Input: d.PlatformPricesInput{FX: []d.PublishedFXRate{{Currency: "USD", RateDate: "2026-01-12", EffectiveUntil: start.Add(time.Hour)}}}}
	h[16].GetActivityTaskCompletedEventAttributes().Result = ownerJSON(t, intent)
	intent.Attempt = 1
	h[20].GetActivityTaskScheduledEventAttributes().Input = ownerJSON(t, intent)
	h[22].GetActivityTaskCompletedEventAttributes().Result = ownerJSON(t, PublishResult{})
	timer := int64(len(h) + 1)
	evt("TIMER_STARTED", "timerStarted", fmt.Sprintf(`{"timerId":"business-due","startToFireTimeout":"3600s","workflowTaskCompletedEventId":"%d"}`, timer-1))
	evt("TIMER_FIRED", "timerFired", fmt.Sprintf(`{"timerId":"business-due","startedEventId":"%d"}`, timer))
	h[len(h)-1].EventTime = timestamppb.New(start.Add(time.Hour))
	evt("WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1,"taskQueue":{"name":"instance-sticky","kind":"TASK_QUEUE_KIND_STICKY","normalName":"platform-fx-usd-v1"}}`)
	evt("WORKFLOW_TASK_TIMED_OUT", "workflowTaskTimedOut", fmt.Sprintf(`{"scheduledEventId":"%d","timeoutType":"TIMEOUT_TYPE_SCHEDULE_TO_START"}`, len(h)))
	evt("WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1,"taskQueue":{"name":"platform-fx-usd-v1","kind":"TASK_QUEUE_KIND_NORMAL"}}`)
	f.events[CoordinatorID] = h
	cd := f.desc[CoordinatorID]
	cd.WorkflowExecutionInfo.HistoryLength = int64(len(h))
	cd.PendingWorkflowTask = &workflow.PendingWorkflowTaskInfo{State: enums.PENDING_WORKFLOW_TASK_STATE_SCHEDULED, Attempt: 1, ScheduledTime: timestamppb.Now()}
	return f, timer
}
func TestRetainedDualTaskRequiresKnownPublicationAndNaturalTimer(t *testing.T) {
	for _, scenario := range []string{"valid", "single-task gate", "unverified immutable receipt", "wrong timer", "other workflow", "extra signal", "prepare did not publish", "wrong published input", "missing field", "external payload", "duplicate field", "not dispatched", "stale", "unknown timer", "wrong timer reference", "different deadline", "started sticky task", "different timeout", "foreign sticky normal", "wrong retry queue", "retry attempt", "new activity"} {
		t.Run(scenario, func(t *testing.T) {
			f, pin := originalDueFixture(t)
			h := f.events[CoordinatorID]
			switch scenario {
			case "single-task gate":
				pin = 0
			case "wrong timer":
				pin++
			case "other workflow":
				h[0].GetWorkflowExecutionStartedEventAttributes().OriginalExecutionRunId = "changed"
			case "extra signal":
				h[13].EventType = enums.EVENT_TYPE_WORKFLOW_EXECUTION_SIGNALED
			case "prepare did not publish":
				var i Intent
				json.Unmarshal(h[16].GetActivityTaskCompletedEventAttributes().GetResult().GetPayloads()[0].Data, &i)
				i.Publish = false
				h[16].GetActivityTaskCompletedEventAttributes().Result = ownerJSON(t, i)
			case "wrong published input":
				p := h[20].GetActivityTaskScheduledEventAttributes().GetInput().GetPayloads()[0]
				p.Data = []byte("{}")
			case "missing field":
				h[22].GetActivityTaskCompletedEventAttributes().GetResult().GetPayloads()[0].Data = []byte(`{"StaleSnapshot":false}`)
			case "external payload":
				h[22].GetActivityTaskCompletedEventAttributes().GetResult().Payloads[0].ExternalPayloads = []*common.Payload_ExternalPayloadDetails{{}}
			case "duplicate field":
				h[22].GetActivityTaskCompletedEventAttributes().GetResult().GetPayloads()[0].Data = []byte(`{"NotDispatched":true,"NotDispatched":false,"StaleSnapshot":false}`)
			case "not dispatched":
				h[22].GetActivityTaskCompletedEventAttributes().Result = ownerJSON(t, PublishResult{NotDispatched: true})
			case "stale":
				h[22].GetActivityTaskCompletedEventAttributes().Result = ownerJSON(t, PublishResult{StaleSnapshot: true})
			case "unknown timer":
				h[20].GetActivityTaskScheduledEventAttributes().ActivityType.Name = InspectActivity
			case "wrong timer reference":
				h[27].GetTimerFiredEventAttributes().StartedEventId--
			case "different deadline":
				h[26].GetTimerStartedEventAttributes().StartToFireTimeout.Seconds++
			case "started sticky task":
				h[29].GetWorkflowTaskTimedOutEventAttributes().StartedEventId = 30
			case "different timeout":
				h[29].GetWorkflowTaskTimedOutEventAttributes().TimeoutType = enums.TIMEOUT_TYPE_START_TO_CLOSE
			case "foreign sticky normal":
				h[28].GetWorkflowTaskScheduledEventAttributes().TaskQueue.NormalName = "foreign"
			case "wrong retry queue":
				h[30].GetWorkflowTaskScheduledEventAttributes().TaskQueue.Name = "other"
			case "retry attempt":
				h[30].GetWorkflowTaskScheduledEventAttributes().Attempt = 2
			case "new activity":
				f.desc[CoordinatorID].PendingActivities = []*workflow.PendingActivityInfo{{}}
			}
			o, err := observeRetainedTick(context.Background(), f, fixtureNS, fixtureTickID, fixtureTickRun, fixtureCoordRun, pin, func(i Intent) bool { return i.Publish && i.Attempt == 1 && scenario != "unverified immutable receipt" })
			if (scenario == "valid") != (err == nil && o != nil) {
				t.Fatalf("%s: %v", scenario, err)
			}
		})
	}
}
