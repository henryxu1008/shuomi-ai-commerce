//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestPlannedOwnTitleHistoryBoundaries(t *testing.T) {
	checkPlannedOwnHistoryBoundaries(t, reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true})
}

func TestPlannedOwnDescriptionHistoryBoundaries(t *testing.T) {
	checkPlannedOwnHistoryBoundaries(t, reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true})
}

func checkPlannedOwnHistoryBoundaries(t *testing.T, field reviewproposal.ContentSelection) {
	ctx := context.Background()
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	owner := aiworkbench.Scope{OrganizationID: "organization", ActorID: "actor"}
	scope := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &scope, nil)
	require.NoError(t, err)
	frozen := aiworkbench.FrozenScope{Owner: owner, ConversationID: chat.ID, MemberID: "member-a", Scope: scope}
	a := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "p1"}, Capability: aiworkbench.ContentTaskKind, Parameters: field}
	b := a
	b.Subject.ID = uuid.NewString()
	b.Subject.PublicationID = "p2"
	appendTurn := func(s aiworkbench.TaskSelection, text string) (aiworkbench.PlanningCommand, error) {
		t.Helper()
		in := aiworkbench.MessageInput{Content: text, TaskSelection: &s}
		prepare := func(h []aiworkbench.Message, id string) (aiworkbench.PreparedPlan, error) {
			plan, err := testPlanPreparer(h, id)
			snapshot := frozen
			if field.DescriptionOnly() {
				if len(h) > 50 {
					return aiworkbench.PreparedPlan{}, agent.ErrContentInputLimit
				}
				var size int
				for _, turn := range h {
					size += len(turn.Content)
				}
				if size > 64<<10 {
					return aiworkbench.PreparedPlan{}, agent.ErrContentInputLimit
				}
				snapshot.OwnDescriptionHistoryV1 = aiworkbench.TitleHistoryDigest(&s, h)
			} else {
				snapshot.OwnTitleHistoryV1 = aiworkbench.TitleHistoryDigest(&s, h)
			}
			plan.FrozenScope = &snapshot
			plan.ProductTaskContext = true
			plan.HistoryStartSequence = h[0].Sequence
			return plan, err
		}
		admitted := prepare
		if field.DescriptionOnly() {
			admitted = func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
				return aiworkbench.PreparedPlan{MemberID: frozen.MemberID, PrepareOwnDescription: prepare}, nil
			}
		}
		c, _, err := store.AppendUser(ctx, owner, chat.ID, uuid.NewString(), in, admitted)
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
		require.Equal(t, field.TitleOnly(), record.PlannedOwnTitle())
		require.Equal(t, want, context.UserRequirements)
	}
	turn(a, "old")
	require.NoError(t, store.OpenOwnIntake(ctx, owner, chat.ID, uuid.NewString()))
	first := turn(a, "no material claims")
	// A scoped command with both frozen columns missing is damaged, not an
	// earlier unscoped policy that permits starting a new segment.
	var original commandRow
	receipt := db.Model(&commandRow{}).Where("idempotency_key=?", first.IdempotencyKey)
	require.NoError(t, db.Where("idempotency_key=?", first.IdempotencyKey).Take(&original).Error)
	require.NoError(t, receipt.Updates(map[string]any{"frozen_scope": nil, "scope_digest": nil}).Error)
	_, err = appendTurn(a, "must not restart after losing the original scope")
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.NoError(t, receipt.Updates(map[string]any{"frozen_scope": string(original.FrozenScopeJSON), "scope_digest": *original.ScopeDigest}).Error)
	// The previous input digest ends at its user message. Verify the
	// separately committed reply before letting it reach the next planner.
	answer := db.Model(&messageRow{}).Where("id=?", first.AssistantMessageID)
	require.NoError(t, answer.Update("content", "different clarification").Error)
	_, err = appendTurn(a, "must not re-seal an altered clarification")
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.NoError(t, answer.Update("content", "Clarify the intended audience.").Error)
	// A modified selection must not masquerade as a legitimate switch.
	setSelection := func(s aiworkbench.TaskSelection) {
		work := first.WorkScope
		work.TaskSelection = &s
		raw, err := json.Marshal(work)
		require.NoError(t, err)
		require.NoError(t, db.Model(&commandRow{}).Where("idempotency_key=?", first.IdempotencyKey).Update("work_scope", string(raw)).Error)
	}
	setSelection(b)
	_, err = appendTurn(a, "do not start over silently")
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	setSelection(a)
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
	// Two admitted plans for different items may finish out of order.
	// Both must remain readable without extending either item's context.
	left, err := appendTurn(a, "first concurrent request")
	require.NoError(t, err)
	right, err := appendTurn(b, "other concurrent request")
	require.NoError(t, err)
	right = finish(right)
	left = finish(left)
	check(left, "new version", "pending", "first concurrent request")
	check(right, "other concurrent request")
	moveIntervening := func(sequence uint64) {
		require.NoError(t, db.Model(&messageRow{}).Where("id=?", right.AssistantMessageID).Update("sequence", sequence).Error)
	}
	moveIntervening(500)
	_, _, err = store.HistoryForCommand(ctx, owner, left.IdempotencyKey)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	moveIntervening(right.SourceSequence + 1)
	check(turn(a, "after overlapping replies"), "after overlapping replies")
	for range 6 {
		turn(b, strings.Repeat("x", 8000))
	}
	turn(b, strings.Repeat("y", 8000))
	turn(b, strings.Repeat("z", 8000))
	_, err = appendTurn(b, strings.Repeat("w", 8000))
	require.ErrorIs(t, err, agent.ErrContentInputLimit)
	check(second, "no material claims", "for adults")
}
