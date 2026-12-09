//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

func TestProjectPlanClaimsOnlyOnceAndScopesItsReceipt(t *testing.T) {
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	ctx := context.Background()
	scope := aiworkbench.Scope{OrganizationID: "workbench-test", ActorID: "operator"}
	conversation, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member"}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	now := time.Now().UTC()
	draft := ProjectPlanDraft{
		ID: uuid.NewString(), OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, ConversationID: conversation.ID,
		MemberID: "member", State: PlanReady, InvocationID: uuid.NewString(), Requirement: "杯子选品",
		InputHash: "input", ProfileDigest: "profile", CreatedAt: now, ExpiresAt: now.Add(time.Minute), Deadline: now.Add(time.Minute),
	}
	saved, created, err := store.BeginProjectPlan(ctx, scope, draft)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, PlanReady, saved.State)
	named, err := store.Get(ctx, scope, conversation.ID)
	require.NoError(t, err)
	require.Equal(t, "杯子选品", named.Title)

	other := draft
	other.Requirement = "不同目标"
	_, _, err = store.BeginProjectPlan(ctx, scope, other)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	_, err = store.ProjectPlan(ctx, scope, conversation.ID, "member-replaced", draft.ID)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)

	var work sync.WaitGroup
	claims := make([]bool, 4)
	errs := make([]error, 4)
	for i := range claims {
		work.Go(func() {
			claims[i], errs[i] = store.ClaimProjectPlan(ctx, scope, draft)
		})
	}
	work.Wait()
	winners := 0
	for i, won := range claims {
		require.NoError(t, errs[i])
		if won {
			winners++
		}
	}
	require.Equal(t, 1, winners)

	output := `{"title":"杯子选品","goal":"核实价格","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"对比价格","description":"对照同规格"}]}}`
	final, err := store.FinishProjectPlan(ctx, scope, draft, PlanComplete, output)
	require.NoError(t, err)
	require.Equal(t, PlanComplete, final.State)
	require.Equal(t, output, final.Generated)
	final, err = store.FinishProjectPlan(ctx, scope, draft, PlanUnknown, "")
	require.NoError(t, err)
	require.Equal(t, PlanComplete, final.State)
	require.Equal(t, output, final.Generated)

	var later ProjectPlanDraft
	for offset := 1; offset <= 7; offset++ {
		later = draft
		later.ID, later.InvocationID = uuid.NewString(), uuid.NewString()
		later.CreatedAt = now.Add(time.Second * time.Duration((offset+1)/2))
		_, _, err := store.BeginProjectPlan(ctx, scope, later)
		require.NoError(t, err)
	}
	var seen []string
	for after := ""; ; {
		page, next, err := store.ProjectPlans(ctx, scope, conversation.ID, "member", after)
		require.NoError(t, err)
		require.NotEmpty(t, page)
		for _, plan := range page {
			seen = append(seen, plan.ID)
		}
		if next == "" {
			break
		}
		after = next
	}
	require.Len(t, seen, 8)
	require.Len(t, mapFromPlanIDs(seen), 8)
	require.Equal(t, draft.ID, seen[7])
	_, _, err = store.ProjectPlans(ctx, scope, conversation.ID, "member-replaced", later.ID)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
}

func mapFromPlanIDs(ids []string) map[string]bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	return seen
}
