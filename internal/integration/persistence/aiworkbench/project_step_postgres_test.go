//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

func TestProjectStepConfirmationAndSealShareOriginalTaskBoundary(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	ctx := context.Background()
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	step := aiworkbench.ProjectStep{ProjectID: uuid.NewString(), RoundID: uuid.NewString(), StepID: uuid.NewString(), MemberID: "member-a", Version: 1}
	selection := aiworkbench.ScopeSelection{Kind: "project", ProjectID: step.ProjectID}
	fixed := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "project", ProjectID: step.ProjectID}
	create := aiworkbench.CreateInput{Selection: &selection, MemberID: step.MemberID}
	createKey := uuid.NewString()
	conversation, _, err := store.CreateProjectStep(ctx, owner, createKey, create, fixed, step)
	require.NoError(t, err)
	roundTrip, replay, err := store.CreateProjectStep(ctx, owner, createKey, create, fixed, step)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, conversation.ID, roundTrip.ID)
	otherStep := step
	otherStep.StepID = uuid.NewString()
	_, _, err = store.CreateProjectStep(ctx, owner, createKey, create, fixed, otherStep)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)

	makeProposal := func() aiworkbench.ExecutionProposal {
		t.Helper()
		key := uuid.NewString()
		plan, _, err := store.AppendUser(ctx, owner, conversation.ID, key,
			aiworkbench.MessageInput{Content: "Improve title", OperationID: "op-1", TargetPlatform: "shein"},
			func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
				prepared, err := testPlanPreparer(history, invocation)
				prepared.FrozenScope = &aiworkbench.FrozenScope{Owner: owner, ConversationID: conversation.ID,
					MemberID: step.MemberID, Scope: fixed, ProjectRevision: 1,
					ModelInput: aiworkbench.ScopeModelInput{ProjectTitle: "Project", ProjectGoal: "Improve title"}}
				return prepared, err
			})
		require.NoError(t, err)
		proposal := &aiworkbench.ExecutionProposal{Kind: "product.title.optimize", GoalSummary: "Improve title",
			OperationID: "op-1", ProductKey: "product-1", CatalogVersion: "1", PublicationID: "publication-1",
			TargetPlatform: "shein", AgentID: "product.title.agent", AgentVersion: "v1.0.0",
			ObservedAgentRevision: "revision-1", ObservedModeRevision: "0", ObservedActivationEpoch: "epoch-1",
			ExecutionModelProfile: []byte(`{"profile_id":"execution-v1"}`), WorkbenchContextRef: plan.ScopeRef()}
		completed, _, err := store.CompletePlan(ctx, owner, key, aiworkbench.PlanTerminal{
			AssistantText: "Review the proposed work", Mode: aiworkbench.PlanReady, GoalSummary: proposal.GoalSummary, Proposal: proposal})
		require.NoError(t, err)
		saved, err := store.GetProposal(ctx, owner, completed.ProposalID)
		require.NoError(t, err)
		return saved
	}
	first := makeProposal()
	key := uuid.NewString()
	prepared := preparedTaskFixture(t, first, key)
	admission := aiworkbench.ProjectStepConfirmation{Step: step, ConversationID: conversation.ID, ProposalID: first.ID, ProposalDigest: first.Digest, Key: key}
	_, _, err = store.Confirm(ctx, owner, conversation.ID, first.ID, key, prepared)
	require.ErrorIs(t, err, aiworkbench.ErrProjectStepApprovalRequired)
	other := aiworkbench.Scope{OrganizationID: "org-b", ActorID: owner.ActorID}
	_, err = store.SealProjectStep(ctx, other, admission)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	closed, err := store.SealProjectStep(ctx, owner, admission)
	require.NoError(t, err)
	require.True(t, closed.Sealed)
	require.Nil(t, closed.Task)
	read, err := store.SealProjectStep(ctx, owner, admission)
	require.NoError(t, err)
	require.Equal(t, closed, read)
	for _, attempt := range []string{key, uuid.NewString()} {
		late := admission
		late.Key = attempt
		_, _, err = store.Confirm(aiworkbench.WithProjectStepConfirmation(ctx, late), owner, conversation.ID, first.ID, attempt, preparedTaskFixture(t, first, attempt))
		require.ErrorIs(t, err, aiworkbench.ErrProjectStepSealed)
	}

	second := makeProposal()
	admission.Key, admission.ProposalID, admission.ProposalDigest = uuid.NewString(), second.ID, second.Digest
	task, replay, err := store.Confirm(aiworkbench.WithProjectStepConfirmation(ctx, admission), owner, conversation.ID, second.ID, admission.Key, preparedTaskFixture(t, second, admission.Key))
	require.NoError(t, err)
	require.False(t, replay)
	closed, err = store.SealProjectStep(ctx, owner, admission)
	require.NoError(t, err)
	require.False(t, closed.Sealed)
	require.NotNil(t, closed.Task)
	require.Equal(t, task.ID, closed.Task.ID)
	readback, replay, err := store.Confirm(ctx, owner, conversation.ID, second.ID, admission.Key, aiworkbench.PreparedTask{})
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, task.ID, readback.ID)
}
