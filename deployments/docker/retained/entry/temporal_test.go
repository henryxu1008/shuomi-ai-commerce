package main

import (
	"context"
	"testing"

	taskqueue "go.temporal.io/api/taskqueue/v1"
	svc "go.temporal.io/api/workflowservice/v1"
	"google.golang.org/grpc"
)

type queueProbe struct {
	svc.WorkflowServiceClient
	count   int64
	unknown bool
	seen    int
}

func (q *queueProbe) DescribeTaskQueue(_ context.Context, request *svc.DescribeTaskQueueRequest, _ ...grpc.CallOption) (*svc.DescribeTaskQueueResponse, error) {
	q.seen++
	if !request.ReportStats || request.Namespace != "default" || request.TaskQueue.GetName() != "data-services-v1" {
		panic("missing scoped read-only queue query")
	}
	if q.unknown {
		return &svc.DescribeTaskQueueResponse{}, nil
	}
	return &svc.DescribeTaskQueueResponse{Stats: &taskqueue.TaskQueueStats{ApproximateBacklogCount: q.count}}, nil
}
func TestQueuePreflightFailsClosedForBusyOrUnavailableStats(t *testing.T) {
	for _, q := range []*queueProbe{{count: 1}, {unknown: true}} {
		if queuesClear(context.Background(), q, "default", "data-services-v1") == nil {
			t.Fatal("allowed unfinished or unverified queue")
		}
	}
	idle := &queueProbe{}
	if err := queuesClear(context.Background(), idle, "default", "data-services-v1"); err != nil || idle.seen != 2 {
		t.Fatalf("the idle workflow and activity queues must both be proved, got %d, %v", idle.seen, err)
	}
}
