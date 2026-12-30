package aiworkbench

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

func TestAuthorizedTaskReaderChecksIdentityAndExactRunBeforeReview(t *testing.T) {
	scope := Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	req := agent.Request{Key: "key-a", Binding: agent.Binding{ContextKind: "acquisition", ContextID: "operation-a", ProductKey: "product-a", TargetPlatform: "shein"}}
	raw, _ := json.Marshal(req)
	task := BusinessTask{Scope: scope, OperationID: req.Binding.ContextID, ProductKey: req.Binding.ProductKey, TargetPlatform: req.Binding.TargetPlatform, ExecutionRequestKey: req.Key, ExecutionRequest: raw}
	lookups, reviews := 0, 0
	reader := AuthorizedTaskProjectionReader{Authorize: func(context.Context, Scope) error { return ErrNotFound }, LookupRun: func(context.Context, agent.Scope, agent.Binding, string) (agent.Record, bool, error) {
		lookups++
		return agent.Record{State: agent.State{Scope: agent.Scope{OrganizationID: "org-a", ActorID: "other-actor"}, Request: req, Phase: agent.Running, Deadline: time.Now().Add(time.Hour)}}, true, nil
	}, ReadReview: func(context.Context, string) (TaskReviewState, bool, error) {
		reviews++
		return TaskReviewState{}, false, nil
	}}
	if _, err := reader.Read(context.Background(), scope, task); !errors.Is(err, ErrNotFound) || lookups != 0 || reviews != 0 {
		t.Fatal("owner facts read before authorization")
	}
	reader.Authorize = func(context.Context, Scope) error { return nil }
	if _, err := reader.Read(context.Background(), scope, task); !errors.Is(err, ErrUnavailable) || reviews != 0 {
		t.Fatalf("review read before exact run check: %v reads=%d", err, reviews)
	}
}

func TestTaskProjectionPreservesOnlyIdentifiedReviewOutage(t *testing.T) {
	scope := Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	req := agent.Request{Key: "key-a"}
	raw, _ := json.Marshal(req)
	task := BusinessTask{Scope: scope, ExecutionRequestKey: req.Key, ExecutionRequest: raw}
	for _, tc := range []struct{ read, want error }{
		{review.ErrAccessUnavailable, review.ErrAccessUnavailable},
		{review.ErrAccessCheckFailed, review.ErrAccessCheckFailed},
		{errors.Join(review.ErrAccessUnavailable, review.ErrForbidden), ErrUnavailable},
		{review.ErrUnavailable, ErrUnavailable},
		{review.ErrNotFound, ErrUnavailable},
		{context.DeadlineExceeded, context.DeadlineExceeded},
		{context.Canceled, context.Canceled},
	} {
		reader := AuthorizedTaskProjectionReader{
			Authorize: func(context.Context, Scope) error { return nil },
			LookupRun: func(context.Context, agent.Scope, agent.Binding, string) (agent.Record, bool, error) {
				return agent.Record{State: agent.State{Scope: agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, Request: req}}, true, nil
			},
			ReadReview: func(context.Context, string) (TaskReviewState, bool, error) { return TaskReviewState{}, false, tc.read },
		}
		got, err := reader.Read(context.Background(), scope, task)
		if err != tc.want || got.Run != nil || got.Review.ID != "" {
			t.Fatalf("read %v: disclosed run %v, err=%v", tc.read, got.Run != nil, err)
		}
	}
}
