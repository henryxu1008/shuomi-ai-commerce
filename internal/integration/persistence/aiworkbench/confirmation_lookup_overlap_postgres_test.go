//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

type receiptLookupExecution struct {
	*competingExecution
	denied error
}

func (x *receiptLookupExecution) AuthorizeReceipt(context.Context, aiworkbench.Scope) error {
	return x.denied
}

// Stop just after the first READ COMMITTED lookup observed no request key.
// Commit before the reader can ask whether this proposal has a task.
func TestConfirmationReplayDuringInitialReceiptLookup(t *testing.T) {
	revoked := errors.New("receipt access revoked")
	for _, tc := range []struct {
		name    string
		wantErr error
	}{
		{"confirm", nil},
		{"receipt", nil},
		{"archived", nil},
		{"revoked", revoked},
		{"key_used_for_another_proposal", aiworkbench.ErrIdempotencyConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := New(workbenchDB(t))
			require.NoError(t, err)
			scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
			conversation, proposal := readyTaskFixture(t, store, scope)
			key := uuid.NewString()
			prepared := preparedTaskFixture(t, proposal, key)
			execute := &receiptLookupExecution{competingExecution: &competingExecution{
				entered: make(chan struct{}), release: make(chan struct{}), prepared: prepared,
			}}
			close(execute.release)
			service := aiworkbench.Service{Store: store, Execute: execute}
			read := service.ReadConfirmationReceipt
			if tc.name == "confirm" {
				read = service.Confirm
			}
			type readerContext struct{}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			observedMiss := make(chan struct{}, 1)
			committed := make(chan struct{})
			var once bool
			require.NoError(t, store.db.Callback().Query().After("gorm:query").Register("test:confirmation-key-miss", func(tx *gorm.DB) {
				if tx.Statement.Context.Value(readerContext{}) != true {
					return
				}
				if _, ok := tx.Statement.Dest.(*taskRow); !ok || !errors.Is(tx.Error, gorm.ErrRecordNotFound) || once {
					return
				}
				once = true
				observedMiss <- struct{}{}
				select {
				case <-committed:
				case <-ctx.Done():
					tx.AddError(ctx.Err())
				}
			}))
			type result struct {
				task   aiworkbench.BusinessTask
				replay bool
				err    error
			}
			done := make(chan result, 1)
			go func() {
				task, replay, err := read(context.WithValue(ctx, readerContext{}, true), scope, conversation.ID, proposal.ID, key)
				done <- result{task, replay, err}
			}()
			select {
			case <-observedMiss:
			case outcome := <-done:
				t.Fatalf("reader finished before the requested interleaving: %v", outcome.err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			winnerKey := key
			if tc.name == "key_used_for_another_proposal" {
				// The original key belongs to a different task. This proposal
				// also has a receipt, but it must not mask the key conflict.
				other, p := readyTaskFixture(t, store, scope)
				_, _, err := store.Confirm(ctx, scope, other.ID, p.ID, key, preparedTaskFixture(t, p, key))
				require.NoError(t, err)
				winnerKey = uuid.NewString()
				prepared = preparedTaskFixture(t, proposal, winnerKey)
			}
			winner, replay, err := store.Confirm(ctx, scope, conversation.ID, proposal.ID, winnerKey, prepared)
			require.NoError(t, err)
			require.False(t, replay)
			switch tc.name {
			case "archived":
				archived := true
				_, err := store.SetMetadata(ctx, scope, conversation.ID, conversation.MetadataRevision, aiworkbench.MetadataChange{Archived: &archived})
				require.NoError(t, err)
			case "revoked":
				execute.denied = revoked
			}
			close(committed)
			var outcome result
			select {
			case outcome = <-done:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			var count int64
			require.NoError(t, store.db.Model(&taskRow{}).Where("organization_id = ? AND owner_user_id = ? AND conversation_id = ?", scope.OrganizationID, scope.ActorID, conversation.ID).Count(&count).Error)
			require.EqualValues(t, 1, count)
			require.Zero(t, execute.prepares.Load(), "an existing receipt must bypass execution preflight")
			require.Zero(t, execute.starts.Load(), "the competing reader must never start work")
			if tc.wantErr != nil {
				require.ErrorIs(t, outcome.err, tc.wantErr)
				require.False(t, outcome.replay)
				require.Empty(t, outcome.task.ID)
				return
			}
			again, found, err := read(ctx, scope, conversation.ID, proposal.ID, key)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, winner.ID, again.ID)
			require.NoError(t, outcome.err, "same key committed during the first read; one row, no new starts, subsequent lookup already returned this task")
			require.True(t, outcome.replay)
			require.Equal(t, winner.ID, outcome.task.ID)
		})
	}
}
