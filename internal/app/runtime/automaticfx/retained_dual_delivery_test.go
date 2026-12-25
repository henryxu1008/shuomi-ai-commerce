package automaticfxruntime

import (
	"context"
	"fmt"
	"testing"

	enums "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
)

func TestRetainedDueAndTickSettleWithoutWritingPrices(t *testing.T) {
	for _, mode := range []string{"single fetch", "two fetches", "third fetch", "foreign activity", "attempt two", "unrelated completion", "unhandled result", "unknown failure", "price prepared", "late task", "timer added"} {
		t.Run(mode, func(t *testing.T) {
			f, pin := originalDueFixture(t)
			o, e := observeRetainedTick(context.Background(), f, fixtureNS, fixtureTickID, fixtureTickRun, fixtureCoordRun, pin, func(Intent) bool { return true })
			if e != nil {
				t.Fatal(e)
			}
			orig := append([]*history.HistoryEvent{}, f.events[CoordinatorID]...)
			completedFixture(f) // original tick's complete normal signal trace, only
			h := orig
			appendEvent := func(kind, attribute, body string) { h = append(h, event(t, len(h)+1, kind, attribute, body)) }
			task := func(id int) {
				appendEvent("WORKFLOW_TASK_STARTED", "workflowTaskStarted", fmt.Sprintf("{%q:%q}", "scheduledEventId", fmt.Sprint(id)))
				appendEvent("WORKFLOW_TASK_COMPLETED", "workflowTaskCompleted", fmt.Sprintf("{%q:%q,%q:%q}", "scheduledEventId", fmt.Sprint(id), "startedEventId", fmt.Sprint(len(h))))
			}
			newTask := func() {
				appendEvent("WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1,"taskQueue":{"name":"platform-fx-usd-v1"}}`)
				task(len(h))
			}
			sig := func() {
				appendEvent("WORKFLOW_EXECUTION_SIGNALED", "workflowExecutionSignaled", fmt.Sprintf(`{"signalName":%q,"externalWorkflowExecution":{"workflowId":%q,"runId":%q}}`, TickSignal, fixtureTickID, fixtureTickRun))
			}
			fetch := func() {
				id := len(h) + 1
				appendEvent("ACTIVITY_TASK_SCHEDULED", "activityTaskScheduled", fmt.Sprintf(`{"activityType":{"name":%q},"taskQueue":{"name":%q},"workflowTaskCompletedEventId":%q,"retryPolicy":{"maximumAttempts":1}}`, FetchActivity, TaskQueue, fmt.Sprint(id-1)))
				appendEvent("ACTIVITY_TASK_STARTED", "activityTaskStarted", fmt.Sprintf(`{"scheduledEventId":%q,"attempt":1}`, fmt.Sprint(id)))
				appendEvent("ACTIVITY_TASK_FAILED", "activityTaskFailed", fmt.Sprintf(`{"scheduledEventId":%q,"startedEventId":%q}`, fmt.Sprint(id), fmt.Sprint(id+1)))
				if mode != "unknown failure" {
					h[len(h)-1].GetActivityTaskFailedEventAttributes().Failure = unavailableFetch
				}
			}
			if mode == "two fetches" || mode == "third fetch" {
				task(len(orig))
				fetch()
				sig()
				newTask()
				fetch()
				newTask()
				if mode == "third fetch" {
					fetch()
					newTask()
				}
			} else {
				sig()
				task(len(orig))
				fetch()
				if mode != "unhandled result" {
					newTask()
				}
			}
			for _, ev := range h[len(orig):] {
				if a := ev.GetWorkflowExecutionSignaledEventAttributes(); a != nil {
					a.Input = ownerJSON(t, struct{}{})
				}
				if a := ev.GetActivityTaskScheduledEventAttributes(); a != nil {
					if mode == "foreign activity" {
						a.ActivityType.Name = "other"
					}
					if mode == "price prepared" {
						a.ActivityType.Name = PrepareActivity
					}
					if mode == "unrelated completion" {
						a.WorkflowTaskCompletedEventId--
					}
				}
				if a := ev.GetActivityTaskStartedEventAttributes(); a != nil && mode == "attempt two" {
					a.Attempt++
				}
			}
			if mode == "late task" {
				appendEvent("WORKFLOW_TASK_SCHEDULED", "workflowTaskScheduled", `{"attempt":1}`)
			}
			if mode == "timer added" {
				appendEvent("TIMER_STARTED", "timerStarted", `{"timerId":"unknown"}`)
			}
			f.events[CoordinatorID] = h
			f.desc[CoordinatorID].PendingWorkflowTask = nil
			f.desc[CoordinatorID].WorkflowExecutionInfo.Status = enums.WORKFLOW_EXECUTION_STATUS_RUNNING
			f.desc[CoordinatorID].WorkflowExecutionInfo.HistoryLength = int64(len(h))
			if e = o.VerifyDelivery(context.Background(), f); (mode == "single fetch" || mode == "two fetches") != (e == nil) {
				t.Fatalf("%v", e)
			}
		})
	}
}
