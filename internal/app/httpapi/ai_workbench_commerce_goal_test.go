package httpapi

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

func TestCommerceGoalFailurePreservesUnknown(t *testing.T) {
	p := CommerceGoalProfile{RouteID: "offline", Revision: "v1", Limits: agent.Limits{Steps: 8, ModelCalls: 4, Tokens: 50, CostMicros: 1, Currency: "USD", Runtime: time.Minute}}
	raw, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	c := aiworkbench.PlanningCommand{ModelProfile: raw}
	cases := []struct {
		err  error
		want aiworkbench.PlanningState
	}{
		{governed.ErrNotDispatched, aiworkbench.PlanningFailedBeforeDispatch},
		{governed.ErrOutcomeUnknown, aiworkbench.PlanningUnknown},
		{errors.Join(governed.ErrNotDispatched, governed.ErrOutcomeUnknown), aiworkbench.PlanningUnknown},
		{context.DeadlineExceeded, aiworkbench.PlanningUnknown},
	}
	var planner workbenchPlanner
	for _, test := range cases {
		if got := planner.FailureState(context.Background(), c, test.err); got != test.want {
			t.Fatalf("%v: %s, want %s", test.err, got, test.want)
		}
	}
}

func TestCommerceGoalBoundProjectCannotWidenChat(t *testing.T) {
	const id = "c42423ae-ffc6-4023-8b65-9e120716cad3"
	f := &aiworkbench.FrozenScope{Scope: aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}}
	p := CommerceGoalProfile{}
	if got, ok := goalProject(f, p); !ok || got != "" {
		t.Fatal("general chat should discover under current grants")
	}
	p.ProjectID = id
	if got, ok := goalProject(f, p); !ok || got != id {
		t.Fatal("server-approved project was dropped")
	}
	f.Scope.Kind = "project"
	f.Scope.ProjectID = "ef751a7e-929e-4baf-aa65-3f2a901c454a"
	if _, ok := goalProject(f, p); ok {
		t.Fatal("conflicting project widened")
	}
	p.ProjectID = ""
	if got, ok := goalProject(f, p); !ok || got != f.Scope.ProjectID {
		t.Fatal("bound project was ignored")
	}
}
