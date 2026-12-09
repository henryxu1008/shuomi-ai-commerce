package httpapi

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type workbenchInvocationReadFixture struct {
	ProductAgentInvocationLedger
	fact         aicapability.InvocationRecord
	err          error
	beforeReturn func()
}

func (l workbenchInvocationReadFixture) ReadModelInvocation(context.Context, string, string) (aicapability.InvocationRecord, error) {
	if l.beforeReturn != nil {
		l.beforeReturn()
	}
	return l.fact, l.err
}

func TestWorkbenchPlannerFailureRequiresAuthoritativeAbsenceForReclaim(t *testing.T) {
	for _, tc := range []struct {
		name      string
		readErr   error
		callErr   error
		remaining time.Duration
		want      aiworkbench.PlanningState
	}{
		{"absent within deadline", gorm.ErrRecordNotFound, governed.ErrOutcomeUnknown, time.Minute, aiworkbench.PlanningReadyToDispatch},
		{"absent after deadline", gorm.ErrRecordNotFound, governed.ErrOutcomeUnknown, -time.Second, aiworkbench.PlanningUnknown},
		{"read unavailable", errors.New("ledger unavailable"), governed.ErrOutcomeUnknown, time.Minute, aiworkbench.PlanningUnknown},
		{"known rejected before claim", gorm.ErrRecordNotFound, governed.ErrNotDispatched, time.Minute, aiworkbench.PlanningFailedBeforeDispatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := workbenchPlanner{agent: &productAgentApplication{config: ProductAgentDependencies{
				Ledger: workbenchInvocationReadFixture{err: tc.readErr},
			}}}
			command := aiworkbench.PlanningCommand{Scope: aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"},
				PlannerInvocationID: "frozen-invocation", Deadline: time.Now().Add(tc.remaining)}
			require.Equal(t, tc.want, p.FailureState(context.Background(), command, tc.callErr))
		})
	}
}

func TestChatImageFailureRequiresAbsenceReadAfterDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		command := aiworkbench.PlanningCommand{
			Scope:               aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"},
			PlannerInvocationID: "original-image-request", Deadline: time.Now().Add(time.Second),
			WorkScope: aiworkbench.WorkScope{ChatImages: []aiworkbench.ChatImage{{}}},
		}
		ledger := workbenchInvocationReadFixture{err: gorm.ErrRecordNotFound, beforeReturn: func() {
			time.Sleep(time.Until(command.Deadline) + time.Millisecond)
		}}
		planner := workbenchPlanner{agent: &productAgentApplication{config: ProductAgentDependencies{Ledger: ledger}}}
		require.Equal(t, aiworkbench.PlanningReadyToDispatch, planner.FailureState(context.Background(), command, governed.ErrNotDispatched))
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, planner.FailureState(context.Background(), command, governed.ErrNotDispatched))
	})
}
