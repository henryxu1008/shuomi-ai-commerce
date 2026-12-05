//go:build integration

package projectcenterpersistence

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/stretchr/testify/require"
)

func checkConfirmedProjectPlan(t *testing.T, ctx context.Context, store *Store) {
	require.True(t, store.PlansAvailable(ctx))
	scope := pc.Scope{OrganizationID: "plan-org", ActorID: "plan-actor"}
	service := pc.Service{
		Store: store, Plans: store,
		Authorize:          func(context.Context, pc.Scope, bool) error { return nil },
		AuthorizePlanDraft: func(context.Context, pc.Scope, string, string, bool) error { return nil },
	}
	fields := pc.Fields{Title: "杯子选品", Goal: "确认候选和证据", Kind: "PRODUCT_RESEARCH"}
	creation := pc.PlanCreation{
		DraftID: uuid.NewString(), ConversationID: uuid.NewString(),
		Plan: pc.Plan{Version: 1, Stages: []pc.PlanStage{{Title: "对比供货条件", Description: "核对同规格报价", Outcome: "对比表"}}, Unverified: []string{"在售价格"}},
	}
	var work sync.WaitGroup
	receipts := make([]pc.Receipt, 4)
	errs := make([]error, len(receipts))
	for i := range receipts {
		work.Go(func() {
			receipts[i], errs[i] = service.CreateFromPlan(ctx, scope, fields, nil, creation)
		})
	}
	work.Wait()
	for i := range receipts {
		require.NoError(t, errs[i])
		require.Equal(t, receipts[0].ID, receipts[i].ID)
	}
	id := receipts[0].ID
	got, err := service.ReadPlanReceipt(ctx, scope, creation.ConversationID, creation.DraftID)
	require.NoError(t, err)
	require.Equal(t, id, got.ID)
	require.True(t, got.Replayed)

	page, err := service.List(ctx, scope, pc.Query{Mode: "active"})
	require.NoError(t, err)
	require.Len(t, page.Projects, 1)
	require.True(t, page.Projects[0].PlanSaved)
	require.Nil(t, page.Projects[0].Plan)
	view, err := service.Get(ctx, scope, id)
	require.NoError(t, err)
	require.Equal(t, creation.Plan, *view.Plan)
	require.Zero(t, view.TaskTotal)
	require.Len(t, view.References, 1)
	require.Equal(t, "CONVERSATION", view.References[0].Kind)

	fields.Title = "试图覆盖"
	_, err = service.CreateFromPlan(ctx, scope, fields, nil, creation)
	require.ErrorIs(t, err, pc.ErrConflict)
	_, err = service.ReadPlanReceipt(ctx, pc.Scope{OrganizationID: "other-org", ActorID: scope.ActorID}, creation.ConversationID, creation.DraftID)
	require.ErrorIs(t, err, pc.ErrNotFound)
	_, err = service.ReadPlanReceipt(ctx, scope, uuid.NewString(), creation.DraftID)
	require.ErrorIs(t, err, pc.ErrNotFound)
}
