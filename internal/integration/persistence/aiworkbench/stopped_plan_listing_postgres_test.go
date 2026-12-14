//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestStoppedPlanRecheckAppendsOneMessageUnderRuntimeRole(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	require.NoError(t, GrantRuntime(db, "ai_workbench_runtime"))
	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "user"}
	const member = "member"
	c, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{}, &aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}, nil)
	require.NoError(t, err)
	reference := aiworkbench.ListingReference{ItemID: uuid.NewString(), StoreID: uuid.NewString(), PreparationID: uuid.NewString(), SourceID: uuid.NewString(), PlanID: uuid.NewString()}
	legacy, err := store.SaveListingReference(ctx, scope, c.ID, member, 0, reference)
	require.NoError(t, err)
	selection := aiworkbench.MessageListingSelection{ItemID: reference.ItemID, ItemVersion: 2, StoreID: reference.StoreID, StoreVersion: 4, SourceID: reference.SourceID,
		StoppedPlanID: reference.PlanID, StoppedPlanRevision: 3, StoppedPlanHash: strings.Repeat("a", 64), RecheckedApplyID: uuid.NewString()}

	type result struct {
		binding aiworkbench.MessageListingBinding
		err     error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	open := func(sel aiworkbench.MessageListingSelection) result {
		var out result
		out.err = db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL ROLE ai_workbench_runtime").Error; err != nil {
				return err
			}
			writer, err := New(tx)
			if err != nil {
				return err
			}
			out.binding, err = writer.OpenStoppedPlanListing(ctx, scope, c.ID, member, legacy, sel)
			return err
		})
		return out
	}
	for range 2 {
		go func() { <-start; done <- open(selection) }()
	}
	close(start)
	first, second := <-done, <-done
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, first.binding, second.binding)
	changed := selection
	changed.ItemVersion++
	require.ErrorIs(t, open(changed).err, aiworkbench.ErrIdempotencyConflict)
	history, err := store.ListMessages(ctx, scope, c.ID, 20)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, first.binding.MessageID, history[0].ID)
	retained, err := store.ReadListingReference(ctx, scope, c.ID, member)
	require.NoError(t, err)
	require.Equal(t, legacy, retained)
}
