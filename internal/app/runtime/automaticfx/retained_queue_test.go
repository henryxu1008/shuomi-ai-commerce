package automaticfxruntime

import (
	"context"
	"testing"
	"time"

	enums "go.temporal.io/api/enums/v1"
	schedule "go.temporal.io/api/schedule/v1"
	tq "go.temporal.io/api/taskqueue/v1"
	wf "go.temporal.io/api/workflow/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type queuesFixture struct {
	*coldReadFixture
	fault string
}

func (f queuesFixture) ListSchedules(_ context.Context, r *svc.ListSchedulesRequest, _ ...grpc.CallOption) (*svc.ListSchedulesResponse, error) {
	if r.GetNamespace() != fixtureNS {
		f.t.Fatal("scope")
	}
	res := &svc.ListSchedulesResponse{Schedules: []*schedule.ScheduleListEntry{{ScheduleId: ScheduleID}}}
	if f.fault == "extra schedule" {
		res.NextPageToken = []byte{1}
	}
	return res, nil
}
func (f queuesFixture) ListWorkflowExecutions(_ context.Context, r *svc.ListWorkflowExecutionsRequest, _ ...grpc.CallOption) (*svc.ListWorkflowExecutionsResponse, error) {
	if r.GetNamespace() != fixtureNS || r.GetQuery() != "ExecutionStatus = 'Running'" {
		f.t.Fatal("scope")
	}
	res := &svc.ListWorkflowExecutionsResponse{Executions: []*wf.WorkflowExecutionInfo{f.desc[CoordinatorID].WorkflowExecutionInfo, f.desc[fixtureTickID].WorkflowExecutionInfo}}
	if f.fault == "foreign run" {
		res.Executions = append(res.Executions, &wf.WorkflowExecutionInfo{})
	}
	if f.fault == "duplicate run" {
		res.Executions = append(res.Executions, res.Executions[0])
	}
	return res, nil
}
func (f queuesFixture) DescribeTaskQueue(_ context.Context, r *svc.DescribeTaskQueueRequest, _ ...grpc.CallOption) (*svc.DescribeTaskQueueResponse, error) {
	if r.GetNamespace() != fixtureNS || r.GetTaskQueue().GetKind() != enums.TASK_QUEUE_KIND_NORMAL || r.GetTaskQueue().GetName() != TaskQueue || !r.ReportStats {
		f.t.Fatal("scope")
	}
	n := int64(0)
	if r.TaskQueueType == enums.TASK_QUEUE_TYPE_WORKFLOW {
		n = 2
	}
	if f.fault == "extra activity backlog" && n == 0 {
		n = 1
	}
	if f.fault == "missing original task" && n == 2 {
		n = 1
	}
	res := &svc.DescribeTaskQueueResponse{Stats: &tq.TaskQueueStats{ApproximateBacklogCount: n}}
	if f.fault == "second worker" {
		res.Pollers = []*tq.PollerInfo{{Identity: "another"}}
	}
	if f.fault == "missing stats" {
		res.Stats = nil
	}
	if f.fault == "priority backlog" {
		res.StatsByPriorityKey = map[int32]*tq.TaskQueueStats{1: {ApproximateBacklogCount: 3}}
	}
	return res, nil
}
func TestRetainedQueueRequiresBothOriginalRunsAndExclusiveAdmission(t *testing.T) {
	for _, failure := range []string{"", "extra schedule", "foreign run", "duplicate run", "missing original task", "extra activity backlog", "second worker", "missing stats", "priority backlog", "imminent schedule", "buffered schedule", "paused"} {
		t.Run(failure, func(t *testing.T) {
			f, pin := originalDueFixture(t)
			switch failure {
			case "imminent schedule":
				f.schedule.Info.FutureActionTimes = []*timestamppb.Timestamp{timestamppb.New(time.Now())}
			case "buffered schedule":
				f.schedule.Info.BufferSize = 1
			case "paused":
				f.schedule.Schedule.State.Paused = true
			}
			task := RetainedFXTask{fixtureNS, fixtureTickID, fixtureTickRun, fixtureCoordRun, pin}
			err := task.isolatedQueues(context.Background(), queuesFixture{f, failure}, true, nil)
			if (failure == "") != (err == nil) {
				t.Fatalf("%v", err)
			}
		})
	}
}
