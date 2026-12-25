package automaticfxruntime

import (
	"context"
	"strings"
	"testing"
	"time"

	enums "go.temporal.io/api/enums/v1"
	namespace "go.temporal.io/api/namespace/v1"
	tq "go.temporal.io/api/taskqueue/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const evidenceNS = "11111111-1111-4111-8111-111111111111"

type expiredQueueFixture struct{ queuesFixture }

func (f expiredQueueFixture) DescribeNamespace(_ context.Context, req *svc.DescribeNamespaceRequest, _ ...grpc.CallOption) (*svc.DescribeNamespaceResponse, error) {
	return &svc.DescribeNamespaceResponse{NamespaceInfo: &namespace.NamespaceInfo{Id: evidenceNS, Name: fixtureNS}}, nil
}
func (f expiredQueueFixture) GetSystemInfo(context.Context, *svc.GetSystemInfoRequest, ...grpc.CallOption) (*svc.GetSystemInfoResponse, error) {
	return &svc.GetSystemInfoResponse{ServerVersion: "1.31.2"}, nil
}
func (f expiredQueueFixture) ListTaskQueuePartitions(context.Context, *svc.ListTaskQueuePartitionsRequest, ...grpc.CallOption) (*svc.ListTaskQueuePartitionsResponse, error) {
	parts := make([]*tq.TaskQueuePartitionMetadata, 4)
	for i := range parts {
		parts[i] = &tq.TaskQueuePartitionMetadata{Key: retainedPartitionName(int32(i)), OwnerHostName: "original"}
	}
	return &svc.ListTaskQueuePartitionsResponse{WorkflowTaskQueuePartitions: parts, ActivityTaskQueuePartitions: parts}, nil
}
func (f expiredQueueFixture) DescribeTaskQueue(ctx context.Context, req *svc.DescribeTaskQueueRequest, opts ...grpc.CallOption) (*svc.DescribeTaskQueueResponse, error) {
	result, e := f.queuesFixture.DescribeTaskQueue(ctx, req, opts...)
	if e == nil && result.GetStats() != nil && req.GetTaskQueueType() == enums.TASK_QUEUE_TYPE_WORKFLOW && result.GetStats().GetApproximateBacklogCount() == 2 {
		result.Stats.ApproximateBacklogCount = 3
		result.StatsByPriorityKey = map[int32]*tq.TaskQueueStats{1: {ApproximateBacklogCount: 3}}
	}
	return result, e
}
func expiredQueueProof(t *testing.T) (expiredQueueFixture, RetainedFXTask, *RetainedFXQueueEvidence) {
	f, pin := originalDueFixture(t)
	old := time.Now().UTC().Add(-time.Hour)
	miss := old.Add(4 * time.Second)
	h := f.events[CoordinatorID]
	h[pin+1].EventTime = timestamppb.New(old)
	h[pin+2].EventTime = timestamppb.New(miss)
	h[pin+3].EventTime = timestamppb.New(miss)
	f.events[fixtureTickID][1].EventTime = timestamppb.New(old.Add(-time.Hour))
	stamp := func(x time.Time) string { return x.Format(time.RFC3339Nano) }
	wf, act := enums.TASK_QUEUE_TYPE_WORKFLOW.String(), enums.TASK_QUEUE_TYPE_ACTIVITY.String()
	a := &RetainedFXQueueEvidence{Namespace: fixtureNS, NamespaceID: evidenceNS, ServerVersion: "1.31.2", WorkflowPartitions: 4, ActivityPartitions: 4, VersionRulesDisabled: true, BuildIDDisabled: true, Complete: true}
	for _, kind := range []string{wf, act} {
		for i := int32(0); i < 4; i++ {
			x := RetainedFXQueuePartition{Type: kind, Name: retainedPartitionName(i), Index: i, Versions: 1, Statuses: 1, V1Pages: 1, UnversionedOnly: true, NonFairNonDraining: true, AllPages: true}
			if kind == wf && i == 1 {
				x.Rows = 2
				x.Backlog = 2
				x.V1Pages = 2
			}
			if kind == wf && i == 2 {
				x.Rows = 1
				x.Backlog = 1
			}
			a.Partitions = append(a.Partitions, x)
		}
	}
	a.Rows = []RetainedFXQueueRow{
		{Type: wf, Partition: retainedPartitionName(1), ID: 100, NamespaceID: evidenceNS, WorkflowID: fixtureTickID, RunID: fixtureTickRun, Scheduled: 2, Create: stamp(old.Add(-time.Hour)), SHA256: strings.Repeat("a", 64), HasVersionDirective: true, Directive: "empty-use-assignment-rules"},
		{Type: wf, Partition: retainedPartitionName(1), ID: 101, NamespaceID: evidenceNS, WorkflowID: CoordinatorID, RunID: fixtureCoordRun, Scheduled: pin + 2, Create: stamp(old), Expiry: stamp(old.Add(5 * time.Second)), SHA256: strings.Repeat("b", 64), Directive: "absent"},
		{Type: wf, Partition: retainedPartitionName(2), ID: 102, NamespaceID: evidenceNS, WorkflowID: CoordinatorID, RunID: fixtureCoordRun, Scheduled: pin + 4, Create: stamp(miss), SHA256: strings.Repeat("c", 64), Directive: "absent"},
	}
	return expiredQueueFixture{queuesFixture{f, ""}}, RetainedFXTask{fixtureNS, fixtureTickID, fixtureTickRun, fixtureCoordRun, pin}, a
}
func TestOnlyOriginalExpiredTaskMayExplainThirdQueueRow(t *testing.T) {
	for _, tc := range []string{"ok", "missing", "wrong version", "wrong namespace", "unknown versions", "fair", "partial page", "extra activity", "missing partition", "other run", "extra task", "wrong event", "duplicate task", "swapped physical IDs", "different expired partition", "stale evidence count two", "wrong digest", "missing expiry", "future expiry", "wrong ttl", "wrong directive", "unexpected assigned owner", "started timeout", "other timeout", "wrong replacement", "other poller", "single live gate", "after stop"} {
		t.Run(tc, func(t *testing.T) {
			f, task, a := expiredQueueProof(t)
			before := true
			switch tc {
			case "missing":
				a = nil
			case "wrong version":
				a.ServerVersion = "1.31.3"
			case "wrong namespace":
				a.NamespaceID = fixtureTickRun
			case "unknown versions":
				a.Partitions[1].Versions = 2
			case "fair":
				a.Partitions[1].NonFairNonDraining = false
			case "partial page":
				a.Partitions[1].AllPages = false
			case "extra activity":
				a.Partitions[4].Rows = 1
				a.Partitions[4].Backlog = 1
			case "missing partition":
				a.Partitions = a.Partitions[:7]
			case "other run":
				a.Rows[1].RunID = fixtureTickRun
			case "extra task":
				a.Rows = append(a.Rows, a.Rows[2])
			case "wrong event":
				a.Rows[1].Scheduled++
			case "duplicate task":
				a.Rows[1].ID = a.Rows[0].ID
			case "swapped physical IDs":
				a.Rows[0].ID, a.Rows[1].ID = a.Rows[1].ID, a.Rows[0].ID
			case "different expired partition":
				a.Rows[1].Partition = retainedPartitionName(3)
				a.Partitions[1].Rows, a.Partitions[1].Backlog = 1, 1
				a.Partitions[3].Rows, a.Partitions[3].Backlog = 1, 1
			case "stale evidence count two":
				if err := task.isolatedQueues(context.Background(), f.queuesFixture, true, a); err == nil {
					t.Fatal("explicit stale evidence must not take ordinary two-task path")
				}
				return
			case "wrong digest":
				a.Rows[1].SHA256 = "not a digest"
			case "missing expiry":
				a.Rows[1].Expiry = ""
			case "future expiry":
				a.Rows[1].Expiry = time.Now().Add(time.Minute).Format(time.RFC3339Nano)
			case "wrong ttl":
				a.Rows[1].Expiry = time.Now().Add(-time.Minute).Format(time.RFC3339Nano)
			case "wrong directive":
				a.Rows[0].Directive = "assigned-build"
			case "unexpected assigned owner":
				a.Rows[1].HasVersionDirective = true
			case "started timeout":
				f.events[CoordinatorID][task.OriginalDueTimerEvent+2].GetWorkflowTaskTimedOutEventAttributes().StartedEventId = 3
			case "other timeout":
				f.events[CoordinatorID][task.OriginalDueTimerEvent+2].GetWorkflowTaskTimedOutEventAttributes().TimeoutType = enums.TIMEOUT_TYPE_START_TO_CLOSE
			case "wrong replacement":
				f.events[CoordinatorID][task.OriginalDueTimerEvent+3].GetWorkflowTaskScheduledEventAttributes().TaskQueue.Name = "foreign"
			case "other poller":
				f.fault = "second worker"
			case "single live gate":
				task.OriginalDueTimerEvent = 0
			case "after stop":
				before = false
			}
			err := task.isolatedQueues(context.Background(), f, before, a)
			if (err == nil) != (tc == "ok") {
				t.Fatalf("%s: %v", tc, err)
			}
		})
	}
}
