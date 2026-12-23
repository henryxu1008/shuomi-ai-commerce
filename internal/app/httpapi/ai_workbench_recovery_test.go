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
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

type workbenchInvocationReadFixture struct {
	ProductAgentInvocationLedger
	fact         aicapability.InvocationRecord
	err          error
	beforeReturn func(string, string)
}

func (l workbenchInvocationReadFixture) ReadModelInvocation(_ context.Context, org, id string) (aicapability.InvocationRecord, error) {
	if l.beforeReturn != nil {
		l.beforeReturn(org, id)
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
		ledger := workbenchInvocationReadFixture{err: gorm.ErrRecordNotFound, beforeReturn: func(string, string) {
			time.Sleep(time.Until(command.Deadline) + time.Millisecond)
		}}
		planner := workbenchPlanner{agent: &productAgentApplication{config: ProductAgentDependencies{Ledger: ledger}}}
		require.Equal(t, aiworkbench.PlanningReadyToDispatch, planner.FailureState(context.Background(), command, governed.ErrNotDispatched))
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, planner.FailureState(context.Background(), command, governed.ErrNotDispatched))
	})
}

// Old planning commands need not contain the quantity later inferred by the
// old model. Its original dispatch fact is authoritative even for that shape.
func TestRetiredSellingPointsPlannerReadsOnlyOriginalInvocation(t *testing.T) {
	raw, err := (aicapability.TextProfileSnapshot{Profile: managedAcquisitionProfile()}).Encode()
	require.NoError(t, err)
	command := aiworkbench.PlanningCommand{Scope: aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}, PlannerInvocationID: "original-plan", ModelProfile: raw, Deadline: time.Now().Add(time.Minute),
		FrozenScope: &aiworkbench.FrozenScope{Scope: aiworkbench.BusinessScope{Kind: "general"}},
		WorkScope: aiworkbench.WorkScope{TaskSelection: &aiworkbench.TaskSelection{
			Capability: aiworkbench.ContentTaskKind, Subject: aiworkbench.Subject{Kind: "own_product", ID: "19c72c82-7eee-4300-9982-0c1f65eecaea", CatalogVersion: "1", PublicationID: "pub"},
			Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
		}},
	}
	for _, tc := range []struct {
		name          string
		readErr, want error
	}{
		{"absent", gorm.ErrRecordNotFound, governed.ErrNotDispatched},
		{"existing", nil, governed.ErrOutcomeUnknown},
		{"inconclusive", errors.New("fixture reader unavailable"), governed.ErrOutcomeUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads := 0
			l := workbenchInvocationReadFixture{err: tc.readErr, beforeReturn: func(org, id string) {
				reads++
				require.Equal(t, command.Scope.OrganizationID, org)
				require.Equal(t, command.PlannerInvocationID, id)
			}}
			p := workbenchPlanner{agent: &productAgentApplication{config: ProductAgentDependencies{
				AllowedOrganizationIDs: []string{"org"}, platformTextSellingPoints: true, Ledger: l,
				PlatformChannels: &qualified.PlatformChannels{IsolatedPlatformTextTitle: &qualified.IsolatedPlatformTextTitle{}},
			}}}
			_, err := p.Decide(context.Background(), command, nil)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, 1, reads)
		})
	}
}
