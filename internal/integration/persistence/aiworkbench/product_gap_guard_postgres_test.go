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
	g := store.WithProductGapGuard(func(ctx context.Context, o aiworkbench.Scope, chat string, s aiworkbench.TaskSelection, locked *Store) error {
		pending, err := locked.HasOutstandingProductGapPlan(ctx, o, chat, s.Subject)
		if pending {
			return aiworkbench.ErrProposalStale
		}
		return err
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
