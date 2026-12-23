//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMissingFieldSerializesDifferentKeysBeforeProposal(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	owner := aiworkbench.Scope{OrganizationID: "gap-org", ActorID: "actor"}
	general := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &general, nil)
	require.NoError(t, err)
	selection := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "p1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}}
	request := aiworkbench.MessageInput{CompleteMissing: true, Content: "Complete title", TaskSelection: &selection}
	g := store.WithProductGapGuard(func(ctx context.Context, o aiworkbench.Scope, chat string, sel aiworkbench.TaskSelection) ([]ProductGapSource, error) {
		return store.ProductGapSources(ctx, o, chat, sel.Subject)
	})
	prepare := func(h []aiworkbench.Message, id string) (aiworkbench.PreparedPlan, error) {
		p, err := testPlanPreparer(h, id)
		if err != nil {
			return p, err
		}
		p.ProductTaskContext = true
		p.HistoryStartSequence = h[0].Sequence
		p.FrozenScope = &aiworkbench.FrozenScope{Owner: owner, ConversationID: chat.ID, MemberID: p.MemberID, Scope: general, OwnTitleHistoryV1: aiworkbench.TitleHistoryDigest(&selection, h)}
		return p, nil
	}
	type result struct {
		c   aiworkbench.PlanningCommand
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			c, _, err := g.AppendUser(ctx, owner, chat.ID, uuid.NewString(), request, prepare)
			results <- result{c, err}
		}()
	}
	close(start)
	var accepted aiworkbench.PlanningCommand
	var rejections int
	for range 2 {
		r := <-results
		if errors.Is(r.err, aiworkbench.ErrProposalStale) {
			rejections++
			continue
		}
		require.NoError(t, r.err)
		accepted = r.c
	}
	require.Equal(t, 1, rejections)
	require.Equal(t, aiworkbench.PlanningReadyToDispatch, accepted.State)
	require.Empty(t, accepted.ProposalID)
	lookup := func(s aiworkbench.Subject, want bool) {
		t.Helper()
		pending, err := store.HasOutstandingProductGapPlan(ctx, owner, chat.ID, s)
		require.NoError(t, err)
		require.Equal(t, want, pending)
	}
	lookup(selection.Subject, true)
	other := selection.Subject
	other.CatalogVersion = "2"
	lookup(other, false)
	other = selection.Subject
	other.PublicationID = "p2"
	lookup(other, false)
	other = selection.Subject
	other.ID = uuid.NewString()
	lookup(other, false)
	unmarked := request
	unmarked.CompleteMissing = false
	_, _, err = g.ReplayCommand(ctx, owner, chat.ID, accepted.IdempotencyKey, unmarked)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	original, replay, err := store.AppendUser(ctx, owner, chat.ID, accepted.IdempotencyKey, request, prepare)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, accepted.UserMessageID, original.UserMessageID)
	_, err = store.FinalizePlanning(ctx, owner, accepted.IdempotencyKey, aiworkbench.PlanningUnknown)
	require.NoError(t, err)
	lookup(selection.Subject, true)
	_, _, err = g.AppendUser(ctx, owner, chat.ID, uuid.NewString(), request, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	messages, err := store.ListMessages(ctx, owner, chat.ID, 50)
	require.NoError(t, err)
	require.Len(t, messages, 1)

	// Ordinary content work uses the same owner. A known no-dispatch failure
	// does not block later missing-field work; an in-flight plan does.
	chat, _, err = store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &general, nil)
	require.NoError(t, err)
	ordinaryKey := uuid.NewString()
	normal, _, err := store.AppendUser(ctx, owner, chat.ID, ordinaryKey, unmarked, prepare)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanningReadyToDispatch, normal.State)
	_, _, err = g.ReplayCommand(ctx, owner, chat.ID, ordinaryKey, request)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	lookup(selection.Subject, true)
	_, _, err = g.AppendUser(ctx, owner, chat.ID, uuid.NewString(), request, prepare)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	_, err = store.FinalizePlanning(ctx, owner, ordinaryKey, aiworkbench.PlanningFailedBeforeDispatch)
	require.NoError(t, err)
	lookup(selection.Subject, false)
}

// A blocked external read must not occupy a Workbench connection, key or
// conversation lock. One pool slot makes accidental nesting observable.
func TestMissingFieldSlowPreflightDoesNotHoldWorkbenchLocks(t *testing.T) {
	db := workbenchDB(t)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	store, err := New(db)
	require.NoError(t, err)
	owner := aiworkbench.Scope{OrganizationID: "gap-org", ActorID: "actor"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	for _, scenario := range []string{"new-proposal", "same-key-after-refusal"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &business, nil)
			require.NoError(t, err)
			ordinary, _, prepare := listingCopyFixtureInput(t, owner, chat.ID, business)
			gap := ordinary
			gap.CompleteMissing = true
			key := uuid.NewString()
			entered, release := make(chan struct{}), make(chan struct{})
			slow := store.WithProductGapGuard(func(ctx context.Context, scope aiworkbench.Scope, id string, sel aiworkbench.TaskSelection) ([]ProductGapSource, error) {
				seen, err := store.ProductGapSources(ctx, scope, id, sel.Subject)
				if err != nil {
					return nil, err
				}
				close(entered)
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				if scenario == "same-key-after-refusal" {
					return nil, aiworkbench.ErrProposalStale
				}
				return seen, nil
			})
			type result struct {
				c      aiworkbench.PlanningCommand
				replay bool
				err    error
			}
			done := make(chan result, 1)
			go func() { c, r, e := slow.AppendUser(ctx, owner, chat.ID, key, gap, prepare); done <- result{c, r, e} }()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("preflight could not read over the one-connection pool")
			}
			var winner aiworkbench.PlanningCommand
			if scenario == "new-proposal" {
				winner, _, err = store.AppendUser(ctx, owner, chat.ID, uuid.NewString(), ordinary, prepare)
			} else {
				fast := store.WithProductGapGuard(func(ctx context.Context, scope aiworkbench.Scope, id string, sel aiworkbench.TaskSelection) ([]ProductGapSource, error) {
					return store.ProductGapSources(ctx, scope, id, sel.Subject)
				})
				winner, _, err = fast.AppendUser(ctx, owner, chat.ID, key, gap, prepare)
			}
			close(release)
			require.NoError(t, err)
			require.Equal(t, aiworkbench.PlanningComplete, winner.State)
			require.NotEmpty(t, winner.ProposalID)
			r := <-done
			if scenario == "new-proposal" {
				// The normal planner is already COMPLETE. Only checking the
				// current proposal set (not checking READY/UNKNOWN) catches it.
				require.ErrorIs(t, r.err, aiworkbench.ErrProposalStale)
				_, err := store.GetCommand(ctx, owner, key)
				require.ErrorIs(t, err, aiworkbench.ErrNotFound)
				before, err := store.ProductGapSources(ctx, owner, chat.ID, gap.TaskSelection.Subject)
				require.NoError(t, err)
				require.Len(t, before, 1)
				require.Nil(t, before[0].Task)
				execKey := uuid.NewString()
				taskInput, err := (&listingCopyFixtureExecution{permit: func() bool { return true }}).Prepare(ctx, before[0].Proposal, execKey)
				require.NoError(t, err)
				confirmed, _, err := store.Confirm(ctx, owner, chat.ID, winner.ProposalID, execKey, taskInput)
				require.NoError(t, err)
				after, err := store.ProductGapSources(ctx, owner, chat.ID, gap.TaskSelection.Subject)
				require.NoError(t, err)
				require.Len(t, after, 1)
				require.Equal(t, before[0].Proposal.ID, after[0].Proposal.ID)
				require.NotNil(t, after[0].Task)
				require.Equal(t, confirmed.ExecutionRequestKey, after[0].Task.ExecutionRequestKey)
				// Same cardinality, same proposal and digest, but no preflight may
				// substitute or omit the exact task that owns execution.
				match := func(seen []ProductGapSource) error {
					return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
						if _, err := store.lookupConversation(tx, owner, chat.ID, true); err != nil {
							return err
						}
						return store.matchProductGapSources(tx, owner, chat.ID, gap.TaskSelection.Subject, seen)
					})
				}
				require.ErrorIs(t, match(before), aiworkbench.ErrProposalStale)
				require.NoError(t, match(after))
			} else {
				require.NoError(t, r.err)
				require.True(t, r.replay)
				require.Equal(t, winner.ProposalID, r.c.ProposalID)
				require.Equal(t, winner.RequestFingerprint, r.c.RequestFingerprint)
			}
			messages, err := store.ListMessages(ctx, owner, chat.ID, 10)
			require.NoError(t, err)
			require.Len(t, messages, 2)
		})
	}
}
