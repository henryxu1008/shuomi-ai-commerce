package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	common "go.temporal.io/api/common/v1"
	enums "go.temporal.io/api/enums/v1"
	taskqueue "go.temporal.io/api/taskqueue/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func queuesClear(ctx context.Context, client svc.WorkflowServiceClient, ns, name string) error {
	for _, kind := range []enums.TaskQueueType{enums.TASK_QUEUE_TYPE_WORKFLOW, enums.TASK_QUEUE_TYPE_ACTIVITY} {
		result, err := client.DescribeTaskQueue(ctx, &svc.DescribeTaskQueueRequest{
			Namespace: ns, TaskQueue: &taskqueue.TaskQueue{Name: name, Kind: enums.TASK_QUEUE_KIND_NORMAL},
			TaskQueueType: kind, ReportStats: true,
		})
		if err != nil || result.GetStats() == nil {
			return fmt.Errorf("%s queue metadata unavailable", name)
		}
		for _, stats := range result.GetStatsByPriorityKey() {
			if stats.GetApproximateBacklogCount() != 0 {
				return fmt.Errorf("%s queue has unfinished work", name)
			}
		}
		if result.GetStats().GetApproximateBacklogCount() != 0 {
			return fmt.Errorf("%s queue has unfinished work", name)
		}
	}
	return nil
}

// A precise read-only diagnosis, not admission. The normal entry always
// returns this error; a pending FX workflow never passes the serving gate.
var errOriginalFXPending = errors.New("FX schedule has imminent or pending work")

func checkTemporal(ctx context.Context, client svc.WorkflowServiceClient, defaultNS, fxNS string) error {
	if _, err := client.GetSystemInfo(ctx, &svc.GetSystemInfoRequest{}); err != nil {
		return errors.New("Temporal unavailable")
	}
	const fxSchedule = "platform-fx-usd-schedule-v1"
	const fxCoordinator = "platform-fx-usd-coordinator-v1"
	const fxQueue = "platform-fx-usd-v1"
	if err := queuesClear(ctx, client, defaultNS, "data-services-v1"); err != nil {
		return err
	}
	schedules, err := client.ListSchedules(ctx, &svc.ListSchedulesRequest{Namespace: defaultNS, MaximumPageSize: 10})
	if err != nil || len(schedules.GetSchedules()) != 0 || len(schedules.GetNextPageToken()) != 0 {
		return errors.New("Temporal default namespace schedule requires review")
	}
	ran, err := client.ListWorkflowExecutions(ctx, &svc.ListWorkflowExecutionsRequest{Namespace: defaultNS, Query: "ExecutionStatus = 'Running'", PageSize: 100})
	if err != nil || len(ran.GetNextPageToken()) > 0 {
		return errors.New("Temporal default workflow metadata unavailable")
	}
	for _, workflow := range ran.GetExecutions() {
		if workflow.GetType().GetName() != "ImageAgentOrganizationWorkflowV1" {
			return errors.New("Another Temporal workflow is running")
		}
	}

	schedules, err = client.ListSchedules(ctx, &svc.ListSchedulesRequest{Namespace: fxNS, MaximumPageSize: 10})
	if err != nil || len(schedules.GetNextPageToken()) != 0 || len(schedules.GetSchedules()) != 1 ||
		schedules.GetSchedules()[0].GetScheduleId() != fxSchedule {
		return errors.New("retained FX schedule changed")
	}
	schedule, err := client.DescribeSchedule(ctx, &svc.DescribeScheduleRequest{Namespace: fxNS, ScheduleId: fxSchedule})
	if err != nil {
		return errors.New("FX schedule metadata unavailable")
	}
	settings := schedule.GetSchedule()
	tick := settings.GetAction().GetStartWorkflow()
	info := schedule.GetInfo()
	future := info.GetFutureActionTimes()
	if tick.GetWorkflowId() != "platform-fx-tick-v1" || tick.GetWorkflowType().GetName() != "PlatformFXTickV1" ||
		tick.GetTaskQueue().GetName() != fxQueue ||
		(!settings.GetState().GetPaused() && (len(future) == 0 || !future[0].AsTime().After(time.Now().Add(3*time.Minute)))) {
		return errors.New("FX schedule has imminent or pending work")
	}
	if len(info.GetRunningWorkflows()) != 0 {
		if len(info.GetRunningWorkflows()) == 1 && !settings.GetState().GetPaused() && info.GetBufferSize() == 0 {
			return errOriginalFXPending
		}
		return errors.New("FX schedule has imminent or pending work")
	}
	ran, err = client.ListWorkflowExecutions(ctx, &svc.ListWorkflowExecutionsRequest{Namespace: fxNS, Query: "ExecutionStatus = 'Running'", PageSize: 10})
	if err != nil || len(ran.GetNextPageToken()) > 0 || len(ran.GetExecutions()) != 1 ||
		ran.GetExecutions()[0].GetExecution().GetWorkflowId() != fxCoordinator {
		return errors.New("FX workflow state requires review")
	}
	workflow, err := client.DescribeWorkflowExecution(ctx, &svc.DescribeWorkflowExecutionRequest{
		Namespace: fxNS, Execution: &common.WorkflowExecution{WorkflowId: fxCoordinator},
	})
	if err != nil || workflow.GetWorkflowExecutionInfo().GetStatus() != enums.WORKFLOW_EXECUTION_STATUS_RUNNING ||
		len(workflow.GetPendingActivities()) > 0 || len(workflow.GetPendingChildren()) > 0 ||
		workflow.GetPendingWorkflowTask() != nil || len(workflow.GetCallbacks()) > 0 || len(workflow.GetPendingNexusOperations()) > 0 {
		return errors.New("FX coordinator has queued or unverified work")
	}
	return queuesClear(ctx, client, fxNS, fxQueue)
}

func (a appPolicy) checkWorkload(ctx context.Context) error {
	c, err := a.loadApplication()
	if err != nil {
		return err
	}
	if err := c.checkDatabases(ctx, a); err != nil {
		return err
	}
	conn, err := grpc.NewClient(a.TemporalAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return errors.New("Temporal connection unavailable")
	}
	defer conn.Close()
	return checkTemporal(ctx, svc.NewWorkflowServiceClient(conn), a.TemporalNamespace, a.FXNamespace)
}
