//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestPlannedOwnTitleHistoryBoundaries(t *testing.T) {
	ctx := context.Background()
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	owner := aiworkbench.Scope{OrganizationID: "organization", ActorID: "actor"}
	scope := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &scope, nil)
	require.NoError(t, err)
	frozen := aiworkbench.FrozenScope{Owner: owner, ConversationID: chat.ID, MemberID: "member-a", Scope: scope}
	a := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "p1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}}
	b := a
	b.Subject.ID = uuid.NewString()
	b.Subject.PublicationID = "p2"
	appendTurn := func(s aiworkbench.TaskSelection, text string) (aiworkbench.PlanningCommand, error) {
		t.Helper()
		in := aiworkbench.MessageInput{Content: text, TaskSelection: &s}
		c, _, err := store.AppendUser(ctx, owner, chat.ID, uuid.NewString(), in, func(h []aiworkbench.Message, id string) (aiworkbench.PreparedPlan, error) {
			plan, err := testPlanPreparer(h, id)
			snapshot := frozen
			snapshot.OwnTitleHistoryV1 = aiworkbench.TitleHistoryDigest(&s, h)
			plan.FrozenScope = &snapshot
			plan.ProductTaskContext = true
			plan.HistoryStartSequence = h[0].Sequence
			return plan, err
		})
		return c, err
	}
	finish := func(c aiworkbench.PlanningCommand) aiworkbench.PlanningCommand {
		t.Helper()
		done, _, err := store.CompletePlan(ctx, owner, c.IdempotencyKey, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: "Clarify the intended audience."})
		require.NoError(t, err)
		return done
	}
	turn := func(s aiworkbench.TaskSelection, text string) aiworkbench.PlanningCommand {
		t.Helper()
		c, err := appendTurn(s, text)
		require.NoError(t, err)
		return finish(c)
	}
	check := func(c aiworkbench.PlanningCommand, want ...string) {
		t.Helper()
		h, record, err := store.HistoryForCommand(ctx, owner, c.IdempotencyKey)
		require.NoError(t, err)
		context, err := record.ProductTaskContext(h)
		require.NoError(t, err)
		require.Equal(t, want, context.UserRequirements)
	}
	turn(a, "old")
	require.NoError(t, store.OpenOwnIntake(ctx, owner, chat.ID, uuid.NewString()))
	first := turn(a, "no material claims")
	second := turn(a, "for adults")
	check(second, "no material claims", "for adults")
	check(turn(b, "other item"), "other item")
	check(turn(a, "back to first"), "back to first")
	a.Subject.CatalogVersion = "2"
	a.Subject.PublicationID = "new-publication"
	check(turn(a, "new version"), "new version")
	check(second, "no material claims", "for adults")
	for _, tc := range []struct {
		id, field string
		bad, good any
	}{
		{first.UserMessageID, "content", "tampered", "no material claims"},
		{first.AssistantMessageID, "sequence", 500, first.SourceSequence + 1},
		{second.AssistantMessageID, "sequence", 500, second.SourceSequence + 1},
	} {
		set := func(v any) {
			require.NoError(t, db.Model(&messageRow{}).Where("id=?", tc.id).Update(tc.field, v).Error)
		}
		set(tc.bad)
		_, _, err := store.HistoryForCommand(ctx, owner, second.IdempotencyKey)
		require.ErrorIs(t, err, aiworkbench.ErrUnavailable, tc.field)
		set(tc.good)
	}
	pending, err := appendTurn(a, "pending")
	require.NoError(t, err)
	_, err = appendTurn(a, "cannot skip unresolved original")
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	finish(pending)
	for range 6 {
		turn(b, strings.Repeat("x", 8000))
	}
	turn(b, strings.Repeat("y", 8000))
	turn(b, strings.Repeat("z", 8000))
	_, err = appendTurn(b, strings.Repeat("w", 8000))
	require.ErrorIs(t, err, agent.ErrContentInputLimit)
	check(second, "no material claims", "for adults")
}
