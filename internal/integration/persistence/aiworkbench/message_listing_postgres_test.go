//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMessageListingKeepsOriginalMessageAndRequests(t *testing.T) {
	db := workbenchDB(t)
	ctx := context.Background()
	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE "+role+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	require.NoError(t, GrantRuntime(db, role))

	store, err := New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	other, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	insert := func(conversation string, sequence uint64, author string) string {
		id := uuid.NewString()
		require.NoError(t, db.Create(&messageRow{
			ID: id, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
			ConversationID: conversation, Sequence: sequence, AuthorKind: author, Content: "请核对这件商品", Kind: "TEXT",
		}).Error)
		return id
	}
	first := insert(conversation.ID, 1, "USER")
	second := insert(conversation.ID, 2, "USER")
	reply := insert(conversation.ID, 3, "ASSISTANT")

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec("SET LOCAL ROLE "+role).Error)
		runtime, err := New(tx)
		require.NoError(t, err)
		const member = "member-a"
		selection := aiworkbench.MessageListingSelection{ItemID: uuid.NewString(), ItemVersion: 7, StoreID: uuid.NewString(), StoreVersion: 3}
		bindKey := uuid.NewString()
		firstBinding, created, err := runtime.BindMessageListing(ctx, scope, conversation.ID, first, member, bindKey, selection)
		require.NoError(t, err)
		require.True(t, created)
		same, created, err := runtime.BindMessageListing(ctx, scope, conversation.ID, first, member, bindKey, selection)
		require.NoError(t, err)
		require.False(t, created)
		require.Equal(t, firstBinding, same)

		changed := selection
		changed.ItemVersion++
		_, _, err = runtime.BindMessageListing(ctx, scope, conversation.ID, first, member, bindKey, changed)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		_, _, err = runtime.BindMessageListing(ctx, scope, conversation.ID, second, member, bindKey, selection)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		_, _, err = runtime.BindMessageListing(ctx, scope, other.ID, first, member, uuid.NewString(), selection)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		_, _, err = runtime.BindMessageListing(ctx, scope, conversation.ID, reply, member, uuid.NewString(), selection)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		secondBinding, created, err := runtime.BindMessageListing(ctx, scope, conversation.ID, second, member, uuid.NewString(), selection)
		require.NoError(t, err)
		require.True(t, created)
		require.NotEqual(t, firstBinding.RequestKey, secondBinding.RequestKey)

		stage, err := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingPublish, uuid.NewString(), map[string]string{"draft": "a"})
		require.NoError(t, err)
		frozen, won, err := runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, first, member, stage)
		require.NoError(t, err)
		require.True(t, won)
		require.Equal(t, stage, frozen)
		frozen, won, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, first, member, stage)
		require.NoError(t, err)
		require.False(t, won)
		require.Equal(t, stage, frozen)
		different, err := aiworkbench.NewMessageListingStage(stage.Kind, stage.Key, map[string]string{"draft": "b"})
		require.NoError(t, err)
		_, _, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, first, member, different)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		_, _, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, second, member, stage)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		secondStage := stage
		secondStage.Key = uuid.NewString()
		_, _, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, second, member, secondStage)
		require.NoError(t, err)

		refs, err := runtime.MessageListingsPage(ctx, scope, conversation.ID, member, []string{second, reply})
		require.NoError(t, err)
		require.Len(t, refs, 1)
		require.Equal(t, secondBinding.RequestKey, refs[second].RequestKey)
		require.Equal(t, []aiworkbench.MessageListingStage{secondStage}, refs[second].Stages)
		refs, err = runtime.MessageListingsPage(ctx, scope, conversation.ID, member, []string{first})
		require.NoError(t, err)
		require.Len(t, refs, 1)
		require.Equal(t, []aiworkbench.MessageListingStage{stage}, refs[first].Stages)
		refs, err = runtime.MessageListingsPage(ctx, scope, conversation.ID, "member-b", []string{first, second})
		require.NoError(t, err)
		require.Empty(t, refs)
		refs, err = runtime.MessageListingsPage(ctx, scope, other.ID, member, []string{first})
		require.NoError(t, err)
		require.Empty(t, refs)
		_, _, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, first, "member-b", stage)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		return nil
	}))

	type outcome struct {
		won bool
		err error
	}
	start := make(chan struct{})
	outcomes := make(chan outcome, 2)
	for i := range 2 {
		stage, err := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingDraft, uuid.NewString(), map[string]int{"choice": i})
		require.NoError(t, err)
		go func() {
			<-start
			var won bool
			err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec("SET LOCAL ROLE " + role).Error; err != nil {
					return err
				}
				runtime, err := New(tx)
				if err != nil {
					return err
				}
				_, won, err = runtime.FreezeMessageListingStage(ctx, scope, conversation.ID, first, "member-a", stage)
				return err
			})
			outcomes <- outcome{won: won, err: err}
		}()
	}
	close(start)
	results := []outcome{<-outcomes, <-outcomes}
	if !results[0].won {
		results[0], results[1] = results[1], results[0]
	}
	require.True(t, results[0].won)
	require.NoError(t, results[0].err)
	require.False(t, results[1].won)
	require.ErrorIs(t, results[1].err, aiworkbench.ErrIdempotencyConflict)
}
