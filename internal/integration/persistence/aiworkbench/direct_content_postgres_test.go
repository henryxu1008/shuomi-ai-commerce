//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestDirectContentReplyRollsBackAndReplaysOriginalProposal(t *testing.T) {
	ctx := context.Background()
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	require.True(t, store.CanChatTurns(ctx))
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &business, nil)
	require.NoError(t, err)

	selection := aiworkbench.TaskSelection{
		Subject:    aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "saved-version"},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
	}
	count := 5
	input := aiworkbench.MessageInput{Content: "Draft selling points for the saved product.", TaskSelection: &selection, RequestedSellingPointsCount: &count}
	frozen := &aiworkbench.FrozenScope{Owner: owner, ConversationID: chat.ID, MemberID: "member-a", Scope: business}
	prepare := func(proposedCount int) aiworkbench.PlanPreparer {
		return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
			selected := selection.Parameters
			selected.SellingPointsCount = proposedCount
			proposal := &aiworkbench.ExecutionProposal{
				Scope: owner, Kind: aiworkbench.ContentTaskKind, GoalSummary: "Draft selling points",
				ContextKind: selection.Subject.Kind, OperationID: selection.Subject.ID, CatalogVersion: selection.Subject.CatalogVersion,
				PublicationID: selection.Subject.PublicationID, ProductKey: "product-1", TargetPlatform: "product",
				ContentSelection: selected, AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion,
				ExecutionLimits:       agent.Limits{Steps: 4, ModelCalls: 1, Tokens: 4000, CostMicros: 5000, Currency: "USD", Runtime: time.Minute},
				ObservedAgentRevision: "revision-1", ObservedModeRevision: "0", ObservedActivationEpoch: "epoch-1",
				ExecutionModelProfile: []byte(`{"profile_id":"fixture-execution"}`),
			}
			terminal := &aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, AssistantText: "Review proposal", GoalSummary: proposal.GoalSummary, Proposal: proposal}
			return aiworkbench.PreparedPlan{ProductTaskContext: true, FrozenScope: frozen, MemberID: frozen.MemberID, DirectContent: terminal}, nil
		}
	}
	key := uuid.NewString()
	_, _, err = store.AppendUser(ctx, owner, chat.ID, key, input, prepare(2))
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	_, err = store.GetCommand(ctx, owner, key)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	messages, err := store.ListMessages(ctx, owner, chat.ID, 10)
	require.NoError(t, err)
	require.Empty(t, messages)

	accepted, replay, err := store.AppendUser(ctx, owner, chat.ID, key, input, prepare(count))
	require.NoError(t, err)
	require.False(t, replay)
	require.True(t, accepted.DirectContentAccepted())
	proposal, err := store.GetProposal(ctx, owner, accepted.ProposalID)
	require.NoError(t, err)
	require.True(t, accepted.MatchesDirectContentProposal(proposal))
	require.Equal(t, count, proposal.ContentSelection.SellingPointsCount)
	history, stored, err := store.HistoryForCommand(ctx, owner, key)
	require.NoError(t, err)
	work, err := stored.ProductTaskContext(history)
	require.NoError(t, err)
	require.Equal(t, []string{input.Content}, work.UserRequirements)

	afterLostResponse, replay, err := store.ReplayCommand(ctx, owner, chat.ID, key, input)
	require.NoError(t, err)
	require.True(t, replay)
	require.True(t, accepted.CommittedAt.Equal(*afterLostResponse.CommittedAt))
	require.Equal(t, accepted.UserMessageID, afterLostResponse.UserMessageID)
	require.Equal(t, accepted.AssistantMessageID, afterLostResponse.AssistantMessageID)
	require.Equal(t, accepted.ProposalID, afterLostResponse.ProposalID)
	require.Equal(t, accepted.TerminalDigest, afterLostResponse.TerminalDigest)
	changedCount := 2
	changed := input
	changed.RequestedSellingPointsCount = &changedCount
	_, _, err = store.ReplayCommand(ctx, owner, chat.ID, key, changed)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	_, err = store.FinalizePlanning(ctx, owner, key, aiworkbench.PlanningUnknown)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	messages, err = store.ListMessages(ctx, owner, chat.ID, 10)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	dependencies, err := store.ProductDependencies(ctx, owner, chat.ID, accepted.SourceSequence+1)
	require.NoError(t, err)
	require.Equal(t, []*aiworkbench.TaskSelection{&selection}, dependencies)
	_, err = store.StoreDependencies(ctx, owner, chat.ID, accepted.SourceSequence+1)
	require.NoError(t, err)
	configuration := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: accepted.TerminalDigest}
	confirmKey := uuid.NewString()
	request := agent.Request{
		Key: confirmKey, WorkbenchContextRef: proposal.WorkbenchContextRef, ContentSelection: proposal.ContentSelection,
		GoalSummary: proposal.GoalSummary, ConfigurationSnapshotRef: configuration, Limits: proposal.ExecutionLimits,
		PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ScopedContentPromptVersion,
		Binding: agent.Binding{ContextKind: proposal.ContextKind, ContextID: proposal.OperationID, ProductKey: proposal.ProductKey,
			CatalogVersion: proposal.CatalogVersion, PublicationID: proposal.PublicationID, TargetPlatform: proposal.TargetPlatform},
	}
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	prepared := aiworkbench.PreparedTask{ProposalDigest: proposal.Digest, ConfigurationSnapshotRef: configuration, ExecutionRequest: encoded}
	_, _, err = store.Confirm(ctx, owner, chat.ID, proposal.ID, confirmKey, prepared)
	require.Error(t, err, "direct confirmation must remain manual")
	request.ManualReviewOnly = true
	prepared.ExecutionRequest, err = json.Marshal(request)
	require.NoError(t, err)
	_, _, err = store.Confirm(ctx, owner, chat.ID, proposal.ID, confirmKey, prepared)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale, "a direct proposal cannot use the model-planned confirmation contract")
	request.BudgetVersion = aicapability.WorkbenchDirectContentBudgetVersion
	prepared.ExecutionRequest, err = json.Marshal(request)
	require.NoError(t, err)
	type confirmation struct {
		task   aiworkbench.BusinessTask
		replay bool
		err    error
	}
	results := make(chan confirmation, 2)
	var confirmationCalls sync.WaitGroup
	for range 2 {
		confirmationCalls.Go(func() {
			task, replay, err := store.Confirm(ctx, owner, chat.ID, proposal.ID, confirmKey, prepared)
			results <- confirmation{task: task, replay: replay, err: err}
		})
	}
	confirmationCalls.Wait()
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEmpty(t, first.task.ID)
	require.Equal(t, first.task.ID, second.task.ID)
	require.NotEqual(t, first.replay, second.replay)

	require.Error(t, db.Exec(`UPDATE ai_workbench.commands SET planner_invocation_id = ? WHERE idempotency_key = ?`,
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", key).Error)
}
