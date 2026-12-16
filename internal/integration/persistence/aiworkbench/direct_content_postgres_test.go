//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"strings"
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
	"gorm.io/gorm"
)

func TestDirectContentReplyRollsBackAndReplaysOriginalProposal(t *testing.T) {
	ctx := context.Background()
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	require.True(t, store.CanChatTurns(ctx))
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	createKey := uuid.NewString()
	create := aiworkbench.CreateInput{MemberID: "member-a"}
	chat, _, err := store.CreateScoped(ctx, owner, createKey, create, &business, nil)
	require.NoError(t, err)

	const role = "ai_workbench_runtime"
	require.NoError(t, db.Exec("CREATE ROLE ai_workbench_runtime NOLOGIN").Error)
	require.NoError(t, GrantRuntime(db, role))
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape, ADD CONSTRAINT ai_workbench_command_shape "+priorChatTurnCommandShape).Error)
	require.True(t, store.CanChatTurns(ctx))
	require.False(t, store.CanPrepareDirectContent(ctx))
	const commandConstraint = "ai_workbench_command_shape"
	before := chatTurnConstraintOID(t, db, commandConstraint)
	turnInput := chatTurnInputConstraintOID(t, db)
	var original string
	require.NoError(t, db.Raw("SELECT to_jsonb(c)::text FROM ai_workbench.commands c WHERE idempotency_key=?", createKey).Scan(&original).Error)
	require.NotEmpty(t, original)
	target := chatTurnTestTarget(t, db)
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.True(t, store.CanPrepareDirectContent(ctx), "owner preparation enables the direct content branch on an installed V1/V2 layout")
	updated := chatTurnConstraintOID(t, db, commandConstraint)
	require.NotEqual(t, before, updated)
	require.Equal(t, turnInput, chatTurnInputConstraintOID(t, db))
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.Equal(t, updated, chatTurnConstraintOID(t, db, commandConstraint), "repeated preparation retains the current constraint")
	same, replay, err := store.CreateScoped(ctx, owner, createKey, create, &business, nil)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, chat.ID, same.ID)
	var current string
	require.NoError(t, db.Raw("SELECT to_jsonb(c)::text FROM ai_workbench.commands c WHERE idempotency_key=?", createKey).Scan(&current).Error)
	require.Equal(t, original, current)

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

	var accepted aiworkbench.PlanningCommand
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE ai_workbench_runtime").Error; err != nil {
			return err
		}
		var err error
		accepted, replay, err = (&Store{db: tx}).AppendUser(ctx, owner, chat.ID, key, input, prepare(count))
		return err
	}))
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

	// The previously deployed direct-content check still admits other purposes,
	// but cannot accept a title-history command until the explicit owner upgrade.
	require.NoError(t, db.Exec("ALTER TABLE ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape, ADD CONSTRAINT ai_workbench_command_shape "+directContentV1Shape).Error)
	require.True(t, store.CanChatTurns(ctx))
	require.True(t, store.CanPrepareDirectContent(ctx))
	require.False(t, store.CanPrepareTitleHistory(ctx))
	// The current intake-aware layout and its predecessor each have a matched
	// pair of message constraints. Reject a partial install before changing commands.
	const replaceKind = "ALTER TABLE ai_workbench.messages DROP CONSTRAINT messages_message_kind_check, ADD CONSTRAINT messages_message_kind_check "
	require.NoError(t, db.Exec(replaceKind+oldIntakeKindCheck).Error)
	require.False(t, store.CanChatTurns(ctx))
	require.ErrorIs(t, InstallChatTurnSchema(ctx, db, role, target), aiworkbench.ErrUnavailable)
	require.False(t, store.CanPrepareTitleHistory(ctx))
	require.NoError(t, db.Exec(replaceKind+intakeKindCheck).Error)
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.True(t, store.CanPrepareTitleHistory(ctx))
	updated = chatTurnConstraintOID(t, db, commandConstraint)
	require.NoError(t, InstallChatTurnSchema(ctx, db, role, target))
	require.Equal(t, updated, chatTurnConstraintOID(t, db, commandConstraint))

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

	t.Run("scoped copy revisions", func(t *testing.T) {
		// The preceding V1 proposal is real, but was prepared without a
		// history seal. It must still replay with only its original text.
		check := func(c aiworkbench.PlanningCommand, want ...string) {
			t.Helper()
			h, stored, e := store.HistoryForCommand(ctx, owner, c.IdempotencyKey)
			require.NoError(t, e)
			work, e := stored.ProductTaskContext(h)
			require.NoError(t, e)
			require.Equal(t, want, work.UserRequirements)
		}
		appendCopy := func(text string) (aiworkbench.PlanningCommand, error) {
			t.Helper()
			in := aiworkbench.MessageInput{Content: text, TaskSelection: &selection, RequestedSellingPointsCount: &count}
			plan := func(h []aiworkbench.Message, id string) (aiworkbench.PreparedPlan, error) {
				p, e := prepare(count)(h, id)
				p.QuoteDirectCopy = func(window []aiworkbench.Message) ([]byte, error) {
					require.NotEmpty(t, window)
					require.Equal(t, text, window[len(window)-1].Content)
					return p.DirectContent.Proposal.ExecutionModelProfile, nil
				}
				return p, e
			}
			c, _, e := store.AppendUser(ctx, owner, chat.ID, uuid.NewString(), in, plan)
			return c, e
		}
		turn := func(text string) aiworkbench.PlanningCommand {
			t.Helper()
			c, e := appendCopy(text)
			require.NoError(t, e)
			require.True(t, c.HasDirectCopyHistory())
			return c
		}
		one := turn("be concise")
		check(one, "be concise")
		two := turn("make the second point clearer")
		check(two, "be concise", "make the second point clearer")
		for _, m := range []struct{ id, original string }{{one.UserMessageID, "be concise"}, {one.AssistantMessageID, "Review proposal"}, {two.AssistantMessageID, "Review proposal"}} {
			set := func(content string) {
				require.NoError(t, db.Model(&messageRow{}).Where("id=?", m.id).Update("content", content).Error)
			}
			set("changed")
			_, _, e := store.HistoryForCommand(ctx, owner, two.IdempotencyKey)
			require.ErrorIs(t, e, aiworkbench.ErrUnavailable)
			_, e = appendCopy("reject altered turn")
			require.ErrorIs(t, e, aiworkbench.ErrUnavailable)
			set(m.original)
		}
		selection.Parameters.Title = true
		check(turn("add title"), "add title")
		selection.Parameters.TargetLanguage = "ja-JP"
		check(turn("Japanese"), "Japanese")
		count = 2
		check(turn("two points"), "two points")
		selection.Subject.CatalogVersion = "2"
		selection.Subject.PublicationID = "updated"
		check(turn("new version"), "new version")
		selection.Subject.ID = uuid.NewString()
		check(turn("another product"), "another product")
		check(two, "be concise", "make the second point clearer")
		check(accepted, input.Content)
		for range 8 {
			turn(strings.Repeat("z", 8000))
		}
		_, e := appendCopy(strings.Repeat("z", 8000))
		require.ErrorIs(t, e, agent.ErrContentInputLimit)
	})
}
