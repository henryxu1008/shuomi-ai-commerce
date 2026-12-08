//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestRecentProductHistoryConfirmsAndReplaysExactWindow(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	ctx := context.Background()
	scope := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "user-a"}
	conversation, _, err := store.Create(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	selection := &aiworkbench.TaskSelection{
		Subject:    aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "7", PublicationID: "saved-version"},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
	}
	input := aiworkbench.MessageInput{Content: "请用已选商品写英文描述。", TaskSelection: selection}
	ordinary := func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{MemberID: "member-a", InputHash: strings.Repeat("a", 64),
			ModelProfile: json.RawMessage(`{}`), Deadline: time.Now().Add(time.Minute)}, nil
	}
	for _, content := range []string{"不要宣称防漏。", "商品版本核对完毕。"} {
		prior := input
		prior.Content = content
		key := uuid.NewString()
		_, _, err := store.AppendUser(ctx, scope, conversation.ID, key, prior, ordinary)
		require.NoError(t, err)
		_, _, err = store.CompletePlan(ctx, scope, key, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: "已记录。"})
		require.NoError(t, err)
	}
	window := aiworkbench.ProductHistoryRange{Start: 3, End: 5}
	key := uuid.NewString()
	_, _, err = store.AppendUser(ctx, scope, conversation.ID, key, input, func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{ProductTaskContext: true, HistoryStartSequence: window.Start},
			&aiworkbench.RecentProductHistoryAvailable{Range: window}
	})
	var offer *aiworkbench.RecentProductHistoryAvailable
	var rejected *aiworkbench.MessageNotAcceptedError
	require.ErrorAs(t, err, &rejected)
	require.ErrorAs(t, err, &offer)
	require.Equal(t, window, offer.Range)
	_, err = store.GetCommand(ctx, scope, key)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)

	ready := func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		plan, err := ordinary(history, invocation)
		plan.ProductTaskContext = true
		plan.HistoryStartSequence = window.Start
		return plan, err
	}
	stale := aiworkbench.ProductHistoryRange{Start: 3, End: 6}
	input.RecentProductHistory = &stale
	_, _, err = store.AppendUser(ctx, scope, conversation.ID, uuid.NewString(), input, ready)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	input.RecentProductHistory = &window
	input.Content += "不要宣称防漏。"
	accepted, replay, err := store.AppendUser(ctx, scope, conversation.ID, key, input, ready)
	require.NoError(t, err)
	require.False(t, replay)
	require.True(t, accepted.WorkScope.ProductTaskContext)
	history, _, err := store.HistoryForCommand(ctx, scope, key)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, window.Start, history[0].Sequence)
	require.Equal(t, input.Content, history[2].Content)
	unchanged, replay, err := store.AppendUser(ctx, scope, conversation.ID, key, input, ready)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, accepted.PlannerInvocationID, unchanged.PlannerInvocationID)
	input.Content = "不同请求"
	_, _, err = store.AppendUser(ctx, scope, conversation.ID, key, input, ready)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
}
