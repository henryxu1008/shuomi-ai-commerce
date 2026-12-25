package automaticfxruntime

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"
	enums "go.temporal.io/api/enums/v1"
	taskqueue "go.temporal.io/api/taskqueue/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
)

// This receipt is obtained by the locked, isolated host adapter from the
// original Temporal 1.31.2 AdminService.GetTaskQueueTasks, never from a
// caller-supplied count. The adapter repeats the full read at the nonce.
// The ordinary idle gate and the post-stop queue check do not accept it.
type RetainedFXQueueEvidence struct {
	Namespace, NamespaceID, ServerVersion, Fail                                string
	WorkflowPartitions, ActivityPartitions                                     int
	VersionRulesEmpty, BuildIDSetsEmpty, VersionRulesDisabled, BuildIDDisabled bool
	Partitions                                                                 []RetainedFXQueuePartition
	Rows                                                                       []RetainedFXQueueRow
	Complete                                                                   bool
}

type RetainedFXQueuePartition struct {
	Type, Name                                    string
	Index                                         int32
	Versions, Statuses, Pollers, V1Pages, Rows    int
	UnversionedOnly, NonFairNonDraining, AllPages bool
	Backlog                                       int64
}

type RetainedFXQueueRow struct {
	Type, Partition                string
	ID                             int64
	NamespaceID, WorkflowID, RunID string
	Scheduled                      int64
	Create, Expiry, SHA256         string
	HasVersionDirective            bool
	// Only absent or the original empty use-assignment-rules oneof is allowed.
	// The latter is safe here only with both legacy versioning APIs disabled,
	// the original unversioned partitions and no other versioned owner.
	Directive string
	TaskPass  int64
}

type retainedQueueEvidenceReader interface {
	retainedFXReader
	DescribeNamespace(context.Context, *svc.DescribeNamespaceRequest, ...grpc.CallOption) (*svc.DescribeNamespaceResponse, error)
	GetSystemInfo(context.Context, *svc.GetSystemInfoRequest, ...grpc.CallOption) (*svc.GetSystemInfoResponse, error)
	ListTaskQueuePartitions(context.Context, *svc.ListTaskQueuePartitionsRequest, ...grpc.CallOption) (*svc.ListTaskQueuePartitionsResponse, error)
}

func retainedPartitionName(i int32) string {
	if i == 0 {
		return TaskQueue
	}
	return fmt.Sprintf("/_sys/%s/%d", TaskQueue, i)
}

func (p *RetainedFXQueueEvidence) matches(ctx context.Context, c retainedFXReader, t RetainedFXTask) bool {
	// This is the one known two-task original history after the sticky timeout.
	// Do not turn an approximate count into permission for arbitrary backlog.
	r, ok := c.(retainedQueueEvidenceReader)
	if !ok || p == nil || t.OriginalDueTimerEvent <= 0 ||
		p.Namespace != t.Namespace || p.ServerVersion != "1.31.2" || p.Fail != "" || !p.Complete ||
		!p.VersionRulesDisabled || !p.BuildIDDisabled || p.VersionRulesEmpty || p.BuildIDSetsEmpty ||
		p.WorkflowPartitions != 4 || p.ActivityPartitions != 4 || len(p.Partitions) != 8 || len(p.Rows) != 3 {
		return false
	}
	uid, e := uuid.Parse(p.NamespaceID)
	if e != nil || uid == uuid.Nil || uid.String() != p.NamespaceID {
		return false
	}
	ns, e := r.DescribeNamespace(ctx, &svc.DescribeNamespaceRequest{Namespace: t.Namespace})
	if e != nil || ns.GetNamespaceInfo().GetId() != p.NamespaceID || ns.GetNamespaceInfo().GetName() != t.Namespace {
		return false
	}
	sys, e := r.GetSystemInfo(ctx, &svc.GetSystemInfoRequest{})
	if e != nil || sys.GetServerVersion() != p.ServerVersion {
		return false
	}
	list, e := r.ListTaskQueuePartitions(ctx, &svc.ListTaskQueuePartitionsRequest{Namespace: t.Namespace, TaskQueue: &taskqueue.TaskQueue{Name: TaskQueue, Kind: enums.TASK_QUEUE_KIND_NORMAL}})
	if e != nil {
		return false
	}
	for _, parts := range [][]*taskqueue.TaskQueuePartitionMetadata{list.GetWorkflowTaskQueuePartitions(), list.GetActivityTaskQueuePartitions()} {
		if len(parts) != 4 {
			return false
		}
		seen := map[string]bool{}
		for _, part := range parts {
			if part == nil || part.GetOwnerHostName() == "" || seen[part.GetKey()] {
				return false
			}
			seen[part.GetKey()] = true
		}
		for i := int32(0); i < 4; i++ {
			if !seen[retainedPartitionName(i)] {
				return false
			}
		}
	}
	wf, act := enums.TASK_QUEUE_TYPE_WORKFLOW.String(), enums.TASK_QUEUE_TYPE_ACTIVITY.String()
	counts := map[string]int{}
	for _, part := range p.Partitions {
		if (part.Type != wf && part.Type != act) || part.Index < 0 || part.Index >= 4 ||
			part.Name != retainedPartitionName(part.Index) || part.Versions != 1 || !part.UnversionedOnly || part.Statuses != 1 ||
			!part.NonFairNonDraining || part.Pollers != 0 || !part.AllPages || part.V1Pages < 1 || part.V1Pages > 16 ||
			part.Rows < 0 || part.Rows > 3 || part.Backlog != int64(part.Rows) || part.Type == act && part.Rows != 0 {
			return false
		}
		key := part.Type + " " + part.Name
		if _, ok := counts[key]; ok {
			return false
		}
		counts[key] = part.Rows
	}
	// Independently bind the past/current scheduled event IDs and expiry to
	// the current exact original history, not a claimed expired boolean.
	timer := t.OriginalDueTimerEvent
	if timer > 1000 {
		return false
	}
	events, e := retainedEvents(ctx, r, t.Namespace, CoordinatorID, t.CoordinatorRun, int(timer+4))
	if e != nil || int64(len(events)) != timer+4 {
		return false
	}
	old, miss, replacement := events[timer+1], events[timer+2], events[timer+3]
	a, b, d := old.GetWorkflowTaskScheduledEventAttributes(), miss.GetWorkflowTaskTimedOutEventAttributes(), replacement.GetWorkflowTaskScheduledEventAttributes()
	if old.GetEventType() != enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED || a.GetAttempt() != 1 || a.GetTaskQueue().GetKind() != enums.TASK_QUEUE_KIND_STICKY || a.GetTaskQueue().GetNormalName() != TaskQueue ||
		miss.GetEventType() != enums.EVENT_TYPE_WORKFLOW_TASK_TIMED_OUT || b.GetTimeoutType() != enums.TIMEOUT_TYPE_SCHEDULE_TO_START || b.GetScheduledEventId() != old.GetEventId() || b.GetStartedEventId() != 0 ||
		replacement.GetEventType() != enums.EVENT_TYPE_WORKFLOW_TASK_SCHEDULED || d.GetAttempt() != 1 || d.GetTaskQueue().GetKind() != enums.TASK_QUEUE_KIND_NORMAL || d.GetTaskQueue().GetName() != TaskQueue ||
		!old.GetEventTime().IsValid() || !miss.GetEventTime().IsValid() || !replacement.GetEventTime().IsValid() {
		return false
	}
	tick, e := retainedEvents(ctx, r, t.Namespace, t.TickID, t.TickRun, 2)
	if e != nil || len(tick) != 2 || !firstTickEvents(tick, t.TickID, t.TickRun) || !tick[1].GetEventTime().IsValid() {
		return false
	}
	seen := map[int64]bool{}
	ids := map[string]bool{}
	var liveTick, expired RetainedFXQueueRow
	for _, row := range p.Rows {
		key := row.Type + " " + row.Partition
		digest, err := hex.DecodeString(row.SHA256)
		created, te := time.Parse(time.RFC3339Nano, row.Create)
		id := fmt.Sprintf("%s/%d", key, row.ID)
		if row.Type != wf || row.NamespaceID != p.NamespaceID || counts[key] <= 0 || row.ID <= 0 || row.TaskPass != 0 || ids[id] || err != nil || len(digest) != 32 || te != nil || created.IsZero() || created.After(time.Now()) {
			return false
		}
		counts[key]--
		ids[id] = true
		// Logical key is distinct even if the physical queue has multiple partitions.
		var event int64
		switch {
		case row.WorkflowID == t.TickID && row.RunID == t.TickRun && row.Scheduled == 2:
			if row.Expiry != "" || created.Before(tick[1].GetEventTime().AsTime()) || !row.HasVersionDirective || row.Directive != "empty-use-assignment-rules" {
				return false
			}
			event = 0
			liveTick = row
		case row.WorkflowID == CoordinatorID && row.RunID == t.CoordinatorRun && row.Scheduled == old.GetEventId():
			expiry, err := time.Parse(time.RFC3339Nano, row.Expiry)
			if err != nil || row.HasVersionDirective || row.Directive != "absent" || created.Before(old.GetEventTime().AsTime()) || expiry.Sub(created) != 5*time.Second || expiry.Before(miss.GetEventTime().AsTime()) || !expiry.Before(time.Now()) {
				return false
			}
			event = 1
			expired = row
		case row.WorkflowID == CoordinatorID && row.RunID == t.CoordinatorRun && row.Scheduled == replacement.GetEventId():
			if row.Expiry != "" || row.HasVersionDirective || row.Directive != "absent" || created.Before(replacement.GetEventTime().AsTime()) {
				return false
			}
			event = 2
		default:
			return false
		}
		if seen[event] {
			return false
		}
		seen[event] = true
	}
	for _, n := range counts {
		if n != 0 {
			return false
		}
	}
	// The earlier live Tick prevents the same partition from acknowledging
	// and deleting the subsequently expired sticky row before the worker runs.
	return len(seen) == 3 && liveTick.Partition == expired.Partition && liveTick.ID < expired.ID
}
