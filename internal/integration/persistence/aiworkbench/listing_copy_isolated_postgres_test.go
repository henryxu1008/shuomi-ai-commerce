//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func installIsolatedListingCopyFixture(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, InstallListingCopyIntegrationFixture(db))
}

func listingCopyFixtureProfile(t *testing.T, selling bool) []byte {
	t.Helper()
	s, err := aicapability.DecodeTextProfileSnapshot(nativeContentExecutionProfile(t))
	require.NoError(t, err)
	p := &s.Profile
	p.ProviderID, p.ModelID, p.AdapterKind = credential.BailianResponsesProvider, credential.BailianResponsesModel, "bailian-responses"
	p.AdapterPolicyVersion, p.UsageMappingVersion = aicapability.BailianMediumResponsesPolicy, aicapability.ReferenceTextTotalsV1
	p.OfficialTariff.Model, p.OfficialTariff.Channel, p.OfficialTariff.UsageVersion = p.ModelID, credential.BailianResponsesChannel, p.UsageMappingVersion
	p.OfficialTariff.Currency, p.OfficialTariff.CNYMicrosPerCurrencyUnit = "CNY", 1_000_000
	p.PromptVersion, p.OutputSchemaVersion = agentconfig.NativeDescriptionPromptVersion, agentconfig.NativeDescriptionOutputSchemaVersion
	if selling {
		p.PromptVersion, p.OutputSchemaVersion = agentconfig.NativeSellingPointsPromptVersion, agentconfig.NativeSellingPointsOutputSchemaVersion
	}
	out, err := s.Encode()
	require.NoError(t, err)
	return out
}

func listingCopyFixtureInput(t *testing.T, owner aiworkbench.Scope, chat string, business aiworkbench.BusinessScope) (
	aiworkbench.MessageInput, listingCopyDraft, aiworkbench.PlanPreparer,
) {
	t.Helper()
	subject := aiworkbench.Subject{Kind: "own_product", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "frozen-publication"}
	count := 5
	points := aiworkbench.ExecutionProposal{
		Scope: owner, ConversationID: chat, Kind: aiworkbench.ContentTaskKind, GoalSummary: "Prepare selling points",
		ContextKind: subject.Kind, OperationID: subject.ID, CatalogVersion: subject.CatalogVersion, PublicationID: subject.PublicationID,
		ProductKey: "frozen-product", TargetPlatform: "product", AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion,
		ObservedAgentRevision: "fixture-agent-revision", ObservedModeRevision: "0", ObservedActivationEpoch: "fixture-epoch",
		ExecutionLimits: agent.Limits{Steps: 4, Runtime: time.Minute}, ExecutionModelProfile: listingCopyFixtureProfile(t, true),
		ContentSelection: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: count},
	}
	description := points
	description.GoalSummary = "Prepare description"
	description.ContentSelection = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	description.ExecutionModelProfile = listingCopyFixtureProfile(t, false)
	input := aiworkbench.MessageInput{Content: "Prepare the saved product listing copy.",
		TaskSelection: points.Selection(), RequestedSellingPointsCount: &count}
	draft := listingCopyDraft{SellingPointsCount: count, Items: [3]listingCopyItem{
		{Reference: "known-adopted-title"}, {Proposal: &points}, {Proposal: &description},
	}}
	prepare := func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		terminal := &aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, AssistantText: "Copy preparation", GoalSummary: points.GoalSummary, Proposal: &points}
		return aiworkbench.PreparedPlan{ProductTaskContext: true, MemberID: "member-a",
			FrozenScope:   &aiworkbench.FrozenScope{Owner: owner, MemberID: "member-a", ConversationID: chat, Scope: business},
			DirectContent: terminal}, nil
	}
	return input, draft, prepare
}

type listingCopyFixtureExecution struct {
	permit  func() bool
	started int
}

func (e *listingCopyFixtureExecution) AuthorizeReceipt(context.Context, aiworkbench.Scope) error {
	return nil
}

func (e *listingCopyFixtureExecution) Prepare(_ context.Context, p aiworkbench.ExecutionProposal, key string) (aiworkbench.PreparedTask, error) {
	if !e.permit() {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
	}
	ref := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: p.Digest}
	binding := agent.Binding{ContextKind: p.ContextKind, ContextID: p.OperationID, ProductKey: p.ProductKey,
		CatalogVersion: p.CatalogVersion, PublicationID: p.PublicationID, TargetPlatform: p.TargetPlatform}
	profile, err := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	request := agent.Request{Key: key, Binding: binding, ConfigurationSnapshotRef: ref, WorkbenchContextRef: p.WorkbenchContextRef,
		GoalSummary: p.GoalSummary, ContentSelection: p.ContentSelection, ManualReviewOnly: true,
		PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: profile.Profile.PromptVersion,
		RuntimeVersion: agent.RuntimeADKNativeContentV1, Limits: p.ExecutionLimits}
	raw, err := json.Marshal(request)
	return aiworkbench.PreparedTask{ProposalDigest: p.Digest, ConfigurationSnapshotRef: ref, ExecutionRequest: raw}, err
}

func (e *listingCopyFixtureExecution) Start(context.Context, aiworkbench.BusinessTask) error {
	if !e.permit() {
		return aiworkbench.ErrUnavailable
	}
	e.started++
	// The first fixture returns just after original T1, before any external send.
	return errors.New("isolated stop after committed task")
}

func TestIsolatedListingCopyOriginalTaskRecovery(t *testing.T) {
	ctx := t.Context()
	db := workbenchDB(t)
	installIsolatedListingCopyFixture(t, db)
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	ordinary, err := New(db)
	require.NoError(t, err)
	store := &Store{db: db, isolatedListingCopy: true}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &business, nil)
	require.NoError(t, err)
	key := uuid.NewString()
	input, draft, prepare := listingCopyFixtureInput(t, owner, chat.ID, business)

	_, _, err = ordinary.appendUser(ctx, owner, chat.ID, key, input, prepare, &draft)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	invalid := draft
	foreignVersion := *draft.Items[2].Proposal
	foreignVersion.CatalogVersion = "2"
	invalid.Items[2].Proposal = &foreignVersion
	_, _, err = store.appendUser(ctx, owner, chat.ID, key, input, prepare, &invalid)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	messages, err := store.ListMessages(ctx, owner, chat.ID, 10)
	require.NoError(t, err)
	require.Empty(t, messages)
	_, err = store.GetCommand(ctx, owner, key)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)

	original, replay, err := store.appendUser(ctx, owner, chat.ID, key, input, prepare, &draft)
	require.NoError(t, err)
	require.False(t, replay)
	plan, err := readListingCopyPlan(db, owner, chat.ID, key)
	require.NoError(t, err)
	require.Equal(t, "known-adopted-title", plan.Fields[0].Reference)
	require.Equal(t, original.ProposalID, plan.Fields[1].ProposalID)
	require.NotEmpty(t, plan.Fields[2].ProposalID)
	require.NotEqual(t, plan.Fields[1].ExecutionKey, plan.Fields[2].ExecutionKey)
	again, replay, err := store.appendUser(ctx, owner, chat.ID, key, input,
		func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
			t.Fatal("a replay must not prepare mutable data again")
			return aiworkbench.PreparedPlan{}, nil
		}, &draft)
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, original.AssistantMessageID, again.AssistantMessageID)
	changed := draft
	changed.Items[0].Reference = "different-original-title"
	_, _, err = store.appendUser(ctx, owner, chat.ID, key, input, prepare, &changed)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)

	var observed agent.Record
	allowed := true
	readers := listingCopyReaders{
		Authorize: func(_ context.Context, p aiworkbench.ExecutionProposal) error {
			if !allowed || p.Scope != owner || p.CatalogVersion != "1" {
				return aiworkbench.ErrUnavailable
			}
			return nil
		},
		Run: func(context.Context, agent.Scope, agent.Binding, string) (agent.Record, bool, error) {
			return observed, observed.State.RunID != "", nil
		},
	}
	advance := func(action string, continuation bool) (listingCopyClaim, error) {
		return store.claimListingCopy(ctx, owner, chat.ID, key, "member-a", action, continuation, readers)
	}
	_, err = store.claimListingCopy(ctx, owner, chat.ID, key, "another-member", uuid.NewString(), false, readers)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	_, err = advance(uuid.NewString(), true)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale, "no continue before confirmation")
	initialKey := uuid.NewString()
	type result struct {
		claim listingCopyClaim
		err   error
	}
	race := make(chan result, 2)
	var callers sync.WaitGroup
	for _, wantsContinue := range []bool{false, true} {
		callers.Go(func() {
			action := initialKey
			if wantsContinue {
				action = uuid.NewString()
			}
			c, err := advance(action, wantsContinue)
			race <- result{c, err}
		})
	}
	callers.Wait()
	for range 2 {
		r := <-race
		if r.err != nil {
			require.ErrorIs(t, r.err, aiworkbench.ErrProposalStale)
			continue
		}
		require.Equal(t, plan.Fields[1], r.claim.Field)
	}
	var claims int64
	require.NoError(t, db.Model(&listingCopyClaimRow{}).Where("command_key=? AND is_claim", key).Count(&claims).Error)
	require.EqualValues(t, 1, claims)
	pending, err := advance(initialKey, false)
	require.NoError(t, err)
	require.False(t, pending.MayCreate)

	// Reading the command and messages never crosses the original Task boundary.
	messages, err = store.ListMessages(ctx, owner, chat.ID, 10)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	_, found, err := store.LookupTask(ctx, owner, chat.ID, plan.Fields[1].ProposalID, plan.Fields[1].ExecutionKey)
	require.NoError(t, err)
	require.False(t, found)

	exec := &listingCopyFixtureExecution{permit: func() bool { return allowed }}
	service := aiworkbench.Service{Store: store, Execute: exec}
	// The already claimed field can use the original key after a process reset.
	recoveryKey := uuid.NewString()
	resumed, err := advance(recoveryKey, true)
	require.NoError(t, err)
	require.True(t, resumed.MayCreate)
	require.Equal(t, plan.Fields[1], resumed.Field)
	task, replay, err := service.Confirm(ctx, owner, chat.ID, resumed.Field.ProposalID, resumed.Field.ExecutionKey)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.False(t, replay)
	require.NotEmpty(t, task.ID)
	require.Equal(t, 1, exec.started)

	// No Task ID was written to the plan. A fresh store validates the original
	// T1 receipt rather than creating a replacement.
	store = &Store{db: db, isolatedListingCopy: true}
	service.Store = store
	recovered, err := advance(initialKey, false)
	require.NoError(t, err)
	require.False(t, recovered.MayCreate)
	require.Equal(t, &task, recovered.Task)
	require.Equal(t, task.ProposalDigest, plan.Fields[1].ProposalDigest)

	var request agent.Request
	require.NoError(t, json.Unmarshal(task.ExecutionRequest, &request))
	observed = agent.Record{State: agent.State{RunID: uuid.NewString(), Scope: agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID},
		Request: request, Phase: agent.Stopped, StopReason: agent.StopModelUnknown}}
	unknownActionKey := uuid.NewString()
	notSent, err := advance(unknownActionKey, true)
	require.NoError(t, err)
	require.False(t, notSent.MayCreate)
	require.Equal(t, task.ID, notSent.Task.ID)
	require.Equal(t, 1, exec.started)
	// A terminal first Run does not create the next Task, even after reopening.
	observed.State.Phase, observed.State.StopReason = agent.HumanReviewRequired, ""
	observed.State.Candidate.Changes = []reviewproposal.FieldChange{{Field: "selling_points", Value: `["A","B","C","D","E"]`}}
	noValidationKey := uuid.NewString()
	incomplete, err := advance(noValidationKey, true)
	require.NoError(t, err)
	require.False(t, incomplete.MayCreate, "a phase label alone must not let a second field start")
	require.Equal(t, task.ID, incomplete.Task.ID)
	observed.State.Validation = &agent.Validation{Valid: true, PolicyVersion: request.PolicyVersion}
	observed.State.PendingInvocationID = uuid.NewString()
	unsettled, err := advance(uuid.NewString(), true)
	require.NoError(t, err)
	require.False(t, unsettled.MayCreate)
	require.Equal(t, task.ID, unsettled.Task.ID)
	observed.State.PendingInvocationID = ""
	observed.State.Candidate.Changes[0].Field = "description"
	mismatched, err := advance(uuid.NewString(), true)
	require.NoError(t, err)
	require.False(t, mismatched.MayCreate)
	require.Equal(t, task.ID, mismatched.Task.ID)
	observed.State.Candidate.Changes[0].Field = "selling_points"
	require.NoError(t, db.Model(&listingCopyClaimRow{}).Where("command_key=? AND is_claim", key).Count(&claims).Error)
	require.EqualValues(t, 1, claims)
	for _, originalAction := range []string{recoveryKey, unknownActionKey, noValidationKey} {
		replayed, err := advance(originalAction, true)
		require.NoError(t, err)
		require.False(t, replayed.MayCreate, "a continue replay must not advance after the original task completes")
		require.Equal(t, plan.Fields[1], replayed.Field)
		require.Equal(t, task.ID, replayed.Task.ID)
	}
	_, found, err = store.LookupTask(ctx, owner, chat.ID, plan.Fields[2].ProposalID, plan.Fields[2].ExecutionKey)
	require.NoError(t, err)
	require.False(t, found)
	allowed = false
	_, err = advance(uuid.NewString(), true)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	allowed = true
	secondKey := uuid.NewString()
	next, err := advance(secondKey, true)
	require.NoError(t, err)
	require.True(t, next.MayCreate)
	require.Equal(t, plan.Fields[2], next.Field)
	secondTask, replay, err := service.Confirm(ctx, owner, chat.ID, next.Field.ProposalID, next.Field.ExecutionKey)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.False(t, replay)
	require.NotEqual(t, task.ID, secondTask.ID)
	readSecond, err := advance(secondKey, true)
	require.NoError(t, err)
	require.False(t, readSecond.MayCreate)
	require.Equal(t, secondTask.ID, readSecond.Task.ID)
	require.Equal(t, 2, exec.started)
	require.NoError(t, db.Model(&listingCopyClaimRow{}).Where("command_key=? AND is_claim", key).Count(&claims).Error)
	require.EqualValues(t, 2, claims)
	t.Log("one frozen plan, one claim and one original Task per generated field; interrupted creation, completed first Run, and UNKNOWN recovered with the original keys")

	// A later ordinary user message invalidates an uncreated field exactly as
	// it invalidates an ordinary single-field proposal.
	otherKey := uuid.NewString()
	_, _, err = store.appendUser(ctx, owner, chat.ID, otherKey, input, prepare, &draft)
	require.NoError(t, err)
	otherFirst, err := store.claimListingCopy(ctx, owner, chat.ID, otherKey, "member-a", uuid.NewString(), false, readers)
	require.NoError(t, err)
	otherTask, _, err := service.Confirm(ctx, owner, chat.ID, otherFirst.Field.ProposalID, otherFirst.Field.ExecutionKey)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.NoError(t, json.Unmarshal(otherTask.ExecutionRequest, &request))
	observed.State.Request = request
	newMessage := input
	newMessage.Content = "A newer ordinary request."
	_, _, err = ordinary.AppendUser(ctx, owner, chat.ID, uuid.NewString(), newMessage, prepare)
	require.NoError(t, err)
	_, err = store.claimListingCopy(ctx, owner, chat.ID, otherKey, "member-a", uuid.NewString(), true, readers)
	require.ErrorIs(t, err, aiworkbench.ErrRevisionMismatch)
	require.NoError(t, db.Model(&listingCopyClaimRow{}).Where("command_key=? AND is_claim", otherKey).Count(&claims).Error)
	require.EqualValues(t, 1, claims)

	singleKey := uuid.NewString()
	singleDraft := draft
	singleDraft.Items[1] = listingCopyItem{Reference: "original-pending-selling-points-review"}
	singleInput := input
	singleInput.TaskSelection = draft.Items[2].Proposal.Selection()
	singleInput.RequestedSellingPointsCount = nil
	singleCmd, _, err := store.appendUser(ctx, owner, chat.ID, singleKey, singleInput,
		func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
			result, err := prepare(history, invocation)
			result.DirectContent.Proposal = draft.Items[2].Proposal
			result.DirectContent.GoalSummary = draft.Items[2].Proposal.GoalSummary
			return result, err
		}, &singleDraft)
	require.NoError(t, err)
	single, err := readListingCopyPlan(db, owner, chat.ID, singleKey)
	require.NoError(t, err)
	require.Equal(t, "original-pending-selling-points-review", single.Fields[1].Reference)
	require.Empty(t, single.Fields[1].ExecutionKey)
	onlyMissing, err := store.claimListingCopy(ctx, owner, chat.ID, singleKey, "member-a", uuid.NewString(), false, readers)
	require.NoError(t, err)
	require.Equal(t, "description", onlyMissing.Field.Name)
	_, _, err = service.Confirm(ctx, owner, chat.ID, onlyMissing.Field.ProposalID, onlyMissing.Field.ExecutionKey)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable) // fixture stopped after its real T1
	assistant := []string{singleCmd.AssistantMessageID}
	sources, err := store.ChatReviewSources(ctx, owner, "member-a", chat.ID, assistant)
	require.NoError(t, err)
	require.Len(t, sources, 1)
	require.True(t, sources[0].SplitPlan)
	sources, err = ordinary.ChatReviewSources(ctx, owner, "member-a", chat.ID, assistant)
	require.NoError(t, err)
	require.Empty(t, sources, "a reopened ordinary reader cannot mistake the single missing split field for an ordinary command")
}

func TestMessageListingCandidatesGroupOriginalUsersBeforePageAndFieldFiltering(t *testing.T) {
	db := workbenchDB(t)
	installIsolatedListingCopyFixture(t, db)
	ctx := t.Context()
	store := &Store{db: db, isolatedListingCopy: true}
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	chat, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: "member-a"}, &business, nil)
	require.NoError(t, err)
	input, draft, prepare := listingCopyFixtureInput(t, owner, chat.ID, business)
	// 26 real split turns produce 52 candidates ahead of the valid turn. A
	// page-wide 50-row cap loses the valid turn and hides duplicates.
	var users []string
	for range 26 {
		cmd, _, err := store.appendUser(ctx, owner, chat.ID, uuid.NewString(), input, prepare, &draft)
		require.NoError(t, err)
		users = append(users, cmd.UserMessageID)
	}
	input.TaskSelection = draft.Items[2].Proposal.Selection()
	input.RequestedSellingPointsCount = nil
	cmd, _, err := store.AppendUser(ctx, owner, chat.ID, uuid.NewString(), input, func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		out, err := prepare(history, invocation)
		out.DirectContent.Proposal = draft.Items[2].Proposal
		out.DirectContent.GoalSummary = draft.Items[2].Proposal.GoalSummary
		return out, err
	})
	require.NoError(t, err)
	found, err := store.MessageListingProposals(ctx, owner, chat.ID, append(users, cmd.UserMessageID))
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, cmd.ProposalID, found[0].ID)
	require.Equal(t, cmd.AssistantMessageID, found[0].AssistantMessageID)
}
