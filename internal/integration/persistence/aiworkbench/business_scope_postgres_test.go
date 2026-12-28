//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestPlainReplyIsolatedFromOtherTurns(t *testing.T) {
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	ctx := context.Background()
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	scope := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	c, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &aiworkbench.ScopeSelection{Kind: "general"}, MemberID: "member-a"}, &scope, nil)
	require.NoError(t, err)
	// History is admitted only for decodable snapshots from the same route.
	// The generic planner fixture supplies an opaque placeholder.
	profile := aicapability.ModelProfile{
		BillingMode: aicapability.ModelUsageOnly, ClientName: aicapability.ScopedCommandID("um-", "test", "org-a", "actor-a", "model"),
		ConnectionID: aicapability.ScopedCommandID("uc-", "test", "org-a", "actor-a", "model"),
		ProviderID:   "openai-compatible", AdapterKind: "openai-compatible", ModelID: "fixture-chat",
		EndpointIdentityDigest: strings.Repeat("a", 64), CredentialVersion: "channel-credential-v1:" + strings.Repeat("b", 64),
		RoutingPolicyVersion: "test", AdapterPolicyVersion: aicapability.RegisteredPlainChatPolicy,
		PromptVersion: aicapability.RegisteredPlainChatPrompt, OutputSchemaVersion: aicapability.RegisteredPlainChatOutput,
		UsageMappingVersion: aicapability.ReferenceTextTotalsV1, MaximumPromptTokens: aicapability.RegisteredPlainChatInputCap,
		MaximumCompletionTokens: aicapability.RegisteredPlainChatOutputCap, MaximumInputBytes: aicapability.RegisteredPlainChatWireCap,
		MaximumOutputBytes: aicapability.RegisteredPlainChatResponseCap, DeadlineBound: aicapability.RegisteredPlainChatDeadline,
	}
	task := aicapability.TextTaskBudget{Tokens: profile.MaximumPromptTokens + profile.MaximumCompletionTokens, ModelCalls: 1}
	raw, err := (aicapability.TextProfileSnapshot{Profile: profile, AllocationVersion: aicapability.RegisteredPlainChatAllocationV1,
		Budget: aicapability.RegisteredPlainChatBudget(task.Tokens), TaskBudget: task}).Encode()
	require.NoError(t, err)
	send := func(text, member string, skill bool) aiworkbench.PlanningCommand {
		t.Helper()
		input := aiworkbench.MessageInput{PlainReply: aiworkbench.PlainReplyVersion, Content: text}
		if skill {
			input.PlainReply = ""
			input.TextSkill = &aiworkbench.TextSkillSelection{ID: uuid.NewString(), Version: 1, Digest: strings.Repeat("a", 64)}
		}
		key := uuid.NewString()
		cmd, replay, err := store.AppendUser(ctx, owner, c.ID, key, input, func(h []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
			p, err := testPlanPreparer(h, invocation)
			p.MemberID = member
			p.FrozenScope = &aiworkbench.FrozenScope{Owner: owner, ConversationID: c.ID, MemberID: member, Scope: scope}
			if !skill {
				p.ModelProfile = raw
				p.HistoryStartSequence = h[0].Sequence
			}
			return p, err
		})
		require.NoError(t, err)
		require.False(t, replay)
		_, found, err := store.ReplayCommand(ctx, owner, c.ID, key, input)
		require.NoError(t, err)
		require.True(t, found)
		input.Content += "!"
		_, _, err = store.ReplayCommand(ctx, owner, c.ID, key, input)
		require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
		return cmd
	}
	finish := func(cmd aiworkbench.PlanningCommand, text string, suggest bool) {
		t.Helper()
		r, _, err := store.CompletePlan(ctx, owner, cmd.IdempotencyKey, aiworkbench.PlanTerminal{AssistantText: text, Mode: aiworkbench.PlanClarify, ListingSuggested: suggest})
		require.NoError(t, err)
		require.Empty(t, r.ProposalID)
	}
	contents := func(cmd aiworkbench.PlanningCommand) []string {
		t.Helper()
		h, frozen, err := store.HistoryForCommand(ctx, owner, cmd.IdempotencyKey)
		require.NoError(t, err)
		require.True(t, frozen.PlainReplyCommand())
		require.Equal(t, cmd.UserMessageID, h[len(h)-1].ID)
		var result []string
		for _, m := range h {
			result = append(result, m.Content)
		}
		return result
	}
	const member = "member-a"
	old := send("hello", member, false)
	require.Equal(t, []string{"hello"}, contents(old))
	_, _, err = store.CompletePlan(ctx, owner, old.IdempotencyKey, aiworkbench.PlanTerminal{AssistantText: "invalid", Mode: aiworkbench.PlanClarify, GoalSummary: "do work"})
	require.Error(t, err)
	finish(old, "greeting", false)
	// Historical v1 fixture in an isolated DB, including its original request identity.
	prior := aiworkbench.MessageInput{PlainReply: aiworkbench.OriginalPlainReplyVersion, Content: "hello"}
	require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET work_scope=?::jsonb, request_fingerprint=? WHERE idempotency_key=?", `{"plain_reply":"chat-plain-reply-v1"}`, messageFingerprint(c.ID, prior), old.IdempotencyKey).Error)
	original, err := store.GetCommand(ctx, owner, old.IdempotencyKey)
	require.NoError(t, err)
	require.True(t, original.PlainReplyCommand())
	require.False(t, prior.ValidSelection())
	finish(send("skill", member, true), "not for chat", false)
	finish(send("private", "other-member", false), "do not include", false)
	late := send("pending", member, false)
	current := send("list it", member, false)
	finish(current, "check the product", true)
	t.Run("only delivered replies of the original member", func(t *testing.T) {
		for _, test := range []struct{ user, member string }{{late.UserMessageID, member}, {current.UserMessageID, "other-member"}} {
			cmd, input, terminal, e := store.VerifiedPlainReply(ctx, owner, c.ID, test.user, test.member)
			require.ErrorIs(t, e, aiworkbench.ErrUnavailable)
			require.Empty(t, cmd)
			require.Empty(t, input)
			require.Empty(t, terminal)
		}
		cmd, input, terminal, e := store.VerifiedPlainReply(ctx, owner, c.ID, current.UserMessageID, member)
		require.NoError(t, e)
		require.Equal(t, current.UserMessageID, cmd.UserMessageID)
		require.Equal(t, "list it", input)
		require.Equal(t, "check the product", terminal.AssistantText)
		require.True(t, terminal.ListingSuggested)
	})
	finish(late, aiworkbench.CommerceLongReplyContent, false)
	// Exact placeholder wording is valid ordinary text. Only the committed
	// terminal digest establishes whether a Chat reference was actually used.
	_, _, literal, e := store.VerifiedPlainReply(ctx, owner, c.ID, late.UserMessageID, member)
	require.NoError(t, e)
	require.Equal(t, aiworkbench.CommerceLongReplyContent, literal.AssistantText)
	require.False(t, literal.CommerceGoalRef)
	require.Equal(t, []string{"hello", "greeting", "list it"}, contents(current))
	next := send("now?", member, false)
	require.Equal(t, []string{"hello", "greeting", "pending", aiworkbench.CommerceLongReplyContent, "list it", "check the product", "now?"}, contents(next))
	ids := []string{old.UserMessageID, current.UserMessageID, late.UserMessageID, next.UserMessageID}
	hints, err := store.PlainSuggestions(ctx, owner, c.ID, member, ids)
	require.NoError(t, err)
	require.Equal(t, map[string]PlainHint{current.UserMessageID: {Listing: true}}, hints)
	t.Run("older role on migrated database", func(t *testing.T) {
		tx := db.Begin()
		require.NoError(t, tx.Error)
		defer tx.Rollback()
		require.NoError(t, tx.Exec("CREATE ROLE legacy_goal_read_fixture NOLOGIN").Error)
		require.NoError(t, tx.Exec("GRANT USAGE ON SCHEMA ai_workbench TO legacy_goal_read_fixture").Error)
		require.NoError(t, tx.Exec("GRANT SELECT ON ai_workbench.commands, ai_workbench.messages TO legacy_goal_read_fixture").Error)
		require.NoError(t, tx.Exec("SET LOCAL ROLE legacy_goal_read_fixture").Error)
		for _, id := range []string{old.UserMessageID, late.UserMessageID} {
			_, bound, err := optionalGoal(tx, owner, c.ID, id, member)
			require.NoError(t, err)
			require.False(t, bound)
		}
		for _, candidateMember := range []string{member, "other-member"} {
			_, bound, err := optionalGoal(tx, owner, c.ID, current.UserMessageID, candidateMember)
			require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
			require.False(t, bound)
		}
	})
	hints, err = store.PlainSuggestions(ctx, owner, c.ID, "other-member", ids)
	require.NoError(t, err)
	require.Empty(t, hints)
	revision := aiworkbench.PlanTerminal{AssistantText: "check the scope", Mode: aiworkbench.PlanClarify, RevisionHint: "point-2"}
	for _, bad := range []aiworkbench.PlanTerminal{{AssistantText: "bad", Mode: aiworkbench.PlanClarify, RevisionHint: "point-11"}, {AssistantText: "bad", Mode: aiworkbench.PlanClarify, ListingSuggested: true, RevisionHint: "title"}} {
		_, _, err = store.CompletePlan(ctx, owner, next.IdempotencyKey, bad)
		require.Error(t, err)
	}
	_, _, err = store.CompletePlan(ctx, owner, next.IdempotencyKey, revision)
	require.NoError(t, err)
	revision.RevisionHint = "point-1"
	_, _, err = store.CompletePlan(ctx, owner, next.IdempotencyKey, revision)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	hints, err = store.PlainSuggestions(ctx, owner, c.ID, member, []string{next.UserMessageID})
	require.NoError(t, err)
	require.Equal(t, map[string]PlainHint{next.UserMessageID: {Revision: "point-2"}}, hints)
	hints, err = store.PlainSuggestions(ctx, owner, c.ID, "other-member", ids)
	require.NoError(t, err)
	require.Empty(t, hints)
	for i := 1; i <= aiworkbench.PlainReplyPairs+1; i++ {
		finish(send(strings.Repeat("x", i), member, false), "ok", false)
	}
	last := contents(send("last", member, false))
	require.Len(t, last, aiworkbench.PlainReplyPairs*2+1)
	require.Equal(t, "xx", last[0])
	require.Equal(t, "last", last[len(last)-1])
	require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET terminal_digest=? WHERE idempotency_key=?", strings.Repeat("0", 64), current.IdempotencyKey).Error)
	hints, err = store.PlainSuggestions(ctx, owner, c.ID, member, []string{current.UserMessageID})
	require.NoError(t, err)
	require.Empty(t, hints)
	_, _, err = store.HistoryForCommand(ctx, owner, next.IdempotencyKey)
	require.Error(t, err)
	require.NoError(t, db.Exec("UPDATE ai_workbench.commands SET terminal_digest=? WHERE idempotency_key=?", strings.Repeat("1", 64), next.IdempotencyKey).Error)
	hints, err = store.PlainSuggestions(ctx, owner, c.ID, member, ids)
	require.NoError(t, err)
	require.Empty(t, hints)
	// An earlier registered prompt remains readable when inspecting the
	// conversation for product dependencies, without dispatching it again.
	c, _, err = store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &aiworkbench.ScopeSelection{Kind: "general"}, MemberID: member}, &scope, nil)
	require.NoError(t, err)
	registered := send("who are you?", member, false)
	finish(registered, "prior reply", false)
	require.NoError(t, db.Exec(`UPDATE ai_workbench.commands SET planner_model_profile =
		jsonb_set(planner_model_profile,'{Profile,PromptVersion}','"registered-plain-roles-v1"')
		WHERE idempotency_key=?`, registered.IdempotencyKey).Error)
	deps, err := store.ProductDependencies(ctx, owner, c.ID, registered.SourceSequence+1)
	require.NoError(t, err)
	require.Empty(t, deps)
	replayed, found, err := store.ReplayCommand(ctx, owner, c.ID, registered.IdempotencyKey, aiworkbench.MessageInput{PlainReply: aiworkbench.PlainReplyVersion, Content: "who are you?"})
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, aiworkbench.PlanningComplete, replayed.State)
	require.Equal(t, []string{"new question"}, contents(send("new question", member, false)))
	require.NoError(t, db.Exec(`UPDATE ai_workbench.commands SET planner_model_profile =
		jsonb_set(planner_model_profile,'{Profile,PromptVersion}','"invalid"')
		WHERE idempotency_key=?`, registered.IdempotencyKey).Error)
	_, err = store.ProductDependencies(ctx, owner, c.ID, registered.SourceSequence+1)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
}

func TestTextSkillReplyKeepsExactVersionAndOriginalReceipt(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	ctx := context.Background()
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	selection := aiworkbench.ScopeSelection{Kind: "general"}
	scope := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	c, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &selection, MemberID: "member-a"}, &scope, nil)
	require.NoError(t, err)
	key := uuid.NewString()
	selected := &aiworkbench.TextSkillSelection{ID: uuid.NewString(), Version: 2, Digest: strings.Repeat("a", 64)}
	input := aiworkbench.MessageInput{Content: "Turn these notes into action items", TextSkill: selected}
	command, _, err := store.AppendUser(ctx, owner, c.ID, key, input, func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		p, err := testPlanPreparer(history, invocation)
		p.FrozenScope = &aiworkbench.FrozenScope{Owner: owner, ConversationID: c.ID, MemberID: p.MemberID, Scope: scope}
		return p, err
	})
	require.NoError(t, err)
	require.Equal(t, selected, command.WorkScope.TextSkill)
	terminal := aiworkbench.PlanTerminal{AssistantText: "1. Edit the handbook", Mode: aiworkbench.PlanClarify}
	result, _, err := store.CompletePlan(ctx, owner, key, terminal)
	require.NoError(t, err)
	require.Empty(t, result.ProposalID)
	read, found, err := store.ReplayCommand(ctx, owner, c.ID, key, input)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, result.AssistantMessageID, read.AssistantMessageID)
	require.Equal(t, result.TerminalDigest, read.TerminalDigest)
	require.Equal(t, result.PlannerInvocationID, read.PlannerInvocationID)
	require.True(t, result.CommittedAt.Equal(*read.CommittedAt))
	v, plain, visible := store.ChatTextReply(ctx, owner, c.ID, read.AssistantMessageID, "member-a")
	require.EqualValues(t, 2, v)
	require.False(t, plain)
	require.True(t, visible)
	_, _, visible = store.ChatTextReply(ctx, owner, c.ID, read.AssistantMessageID, "member-b")
	require.False(t, visible)
	selected.Version = 3
	_, _, err = store.ReplayCommand(ctx, owner, c.ID, key, input)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
}

func TestIT4ScopedPostgresPaginationFiltersBeforeLimitAndChecksAnchors(t *testing.T) {
	db := workbenchDB(t)
	store, err := New(db)
	require.NoError(t, err)
	ctx := context.Background()
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	add := func(selection aiworkbench.ScopeSelection, fixed aiworkbench.BusinessScope, when time.Time) string {
		c, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &selection, MemberID: "member-a"}, &fixed, nil)
		require.NoError(t, err)
		key := uuid.NewString()
		plan, _, err := store.AppendUser(ctx, owner, c.ID, key, aiworkbench.MessageInput{Content: "Improve title", OperationID: "op-1", TargetPlatform: "shein"},
			func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
				p, err := testPlanPreparer(history, invocation)
				f := &aiworkbench.FrozenScope{Owner: owner, ConversationID: c.ID, MemberID: p.MemberID, Scope: fixed}
				if fixed.StoreID != "" {
					f.StoreVersion, f.ModelInput.StoreName = 1, "Fixture store"
				}
				if fixed.ProjectID != "" {
					f.ProjectRevision, f.ModelInput.ProjectTitle = 1, "Fixture project"
				}
				p.FrozenScope = f
				return p, err
			})
		require.NoError(t, err)
		ref := plan.ScopeRef()
		require.True(t, ref.Valid())
		p := &aiworkbench.ExecutionProposal{Kind: "product.title.optimize", WorkbenchContextRef: ref, GoalSummary: "Improve title",
			OperationID: "op-1", ProductKey: "product-1", CatalogVersion: "1", PublicationID: "publication-1", TargetPlatform: "shein",
			AgentID: "product.title.agent", AgentVersion: "v1.0.0", ObservedAgentRevision: "revision-1", ObservedModeRevision: "0",
			ObservedActivationEpoch: "epoch-1", ExecutionModelProfile: []byte(`{"profile_id":"execution-v1"}`)}
		completed, _, err := store.CompletePlan(ctx, owner, key, aiworkbench.PlanTerminal{AssistantText: "Review", Mode: aiworkbench.PlanReady, GoalSummary: p.GoalSummary, Proposal: p})
		require.NoError(t, err)
		saved, err := store.GetProposal(ctx, owner, completed.ProposalID)
		require.NoError(t, err)
		confirmation := uuid.NewString()
		item, _, err := store.Confirm(ctx, owner, c.ID, saved.ID, confirmation, preparedTaskFixture(t, saved, confirmation))
		require.NoError(t, err)
		require.NoError(t, db.Model(&taskRow{}).Where("id = ?", item.ID).Update("created_at", when).Error)
		return item.ID
	}
	when := time.Now().UTC().Truncate(time.Second)
	general := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	shop := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "store", StoreID: "shop"}
	project := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "project", ProjectID: "project", StoreID: "shop"}
	filter := aiworkbench.ScopeSelection{Kind: "store", StoreID: "shop"}
	firstID := add(filter, shop, when)
	secondID := add(aiworkbench.ScopeSelection{Kind: "project", ProjectID: "project"}, project, when)
	add(aiworkbench.ScopeSelection{Kind: "general"}, general, when.Add(time.Second))
	if firstID < secondID {
		firstID, secondID = secondID, firstID
	}
	visible := func(*aiworkbench.BusinessScope, aiworkbench.BusinessTask) bool { return true }
	first, err := store.ListScopedTasks(ctx, owner, filter, "", 1, visible)
	require.NoError(t, err)
	require.Len(t, first.Tasks, 1)
	require.Equal(t, firstID, first.Tasks[0].ID)
	require.NotEmpty(t, first.Next)
	newID := add(filter, shop, when.Add(2*time.Second))
	tasks, err := store.ListNewStoreTasks(ctx, owner, "member-a", []string{"shop"}, when, when.Add(2*time.Second), 10)
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	require.ElementsMatch(t, []string{firstID, secondID}, []string{tasks[0].ID, tasks[1].ID})
	for _, task := range tasks {
		frozen, err := store.ReadFrozenScope(ctx, owner, task.WorkbenchContextRef)
		require.NoError(t, err)
		require.Equal(t, "shop", frozen.Scope.StoreID)
	}
	latest, err := store.ListNewStoreTasks(ctx, owner, "member-a", []string{"shop"}, when.Add(2*time.Second), when.Add(3*time.Second), 10)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, newID, latest[0].ID)
	otherStore, err := store.ListNewStoreTasks(ctx, owner, "member-a", []string{"other-shop"}, when, when.Add(3*time.Second), 10)
	require.NoError(t, err)
	require.Empty(t, otherStore)
	otherOwner, err := store.ListNewStoreTasks(ctx, aiworkbench.Scope{OrganizationID: "org-b", ActorID: owner.ActorID}, "member-a", []string{"shop"}, when, when.Add(3*time.Second), 10)
	require.NoError(t, err)
	require.Empty(t, otherOwner)
	otherMember, err := store.ListNewStoreTasks(ctx, owner, "different-member", []string{"shop"}, when, when.Add(3*time.Second), 10)
	require.NoError(t, err)
	require.Empty(t, otherMember)
	second, err := store.ListScopedTasks(ctx, owner, filter, first.Next, 1, visible)
	require.NoError(t, err)
	require.Len(t, second.Tasks, 1)
	require.Equal(t, secondID, second.Tasks[0].ID)
	require.Empty(t, second.Next)
	refreshed, err := store.ListScopedTasks(ctx, owner, filter, "", 1, visible)
	require.NoError(t, err)
	require.Equal(t, newID, refreshed.Tasks[0].ID)
	_, err = store.ListScopedTasks(ctx, owner, aiworkbench.ScopeSelection{Kind: "general"}, first.Next, 1, visible)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	hidden := func(_ *aiworkbench.BusinessScope, task aiworkbench.BusinessTask) bool { return task.ID != firstID }
	_, err = store.ListScopedTasks(ctx, owner, filter, first.Next, 1, hidden)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	none := func(*aiworkbench.BusinessScope, aiworkbench.BusinessTask) bool { return false }
	page, err := store.ListScopedTasks(ctx, owner, filter, "", 1, none)
	require.NoError(t, err)
	require.Empty(t, page.Tasks)
	require.Empty(t, page.Next)
	require.True(t, page.Incomplete)
}

func TestChatImageCommandKeepsOriginalImageOrderAndScope(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	ctx := context.Background()
	owner := aiworkbench.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	selection := aiworkbench.ScopeSelection{Kind: "general"}
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	create := func() aiworkbench.Conversation {
		conversation, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &selection, MemberID: "member-a"}, &business, nil)
		require.NoError(t, err)
		return conversation
	}
	conversation, other := create(), create()
	key := uuid.NewString()
	images := []aiworkbench.ChatImage{
		{SHA256: strings.Repeat("a", 64), MIME: "image/png", Bytes: 60, Width: 24, Height: 24},
		{SHA256: strings.Repeat("b", 64), MIME: "image/jpeg", Bytes: 90, Width: 24, Height: 24},
	}
	input := aiworkbench.MessageInput{Content: "Compare the two pictures", ChatImages: images}
	original, _, err := store.AppendUser(ctx, owner, conversation.ID, key, input, func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		p, err := testPlanPreparer(history, invocation)
		p.FrozenScope = &aiworkbench.FrozenScope{Owner: owner, ConversationID: conversation.ID, MemberID: p.MemberID, Scope: business}
		return p, err
	})
	require.NoError(t, err)
	for _, lookup := range []struct {
		owner                aiworkbench.Scope
		conversation, member string
	}{
		{aiworkbench.Scope{OrganizationID: "org-b", ActorID: owner.ActorID}, conversation.ID, original.MemberID},
		{aiworkbench.Scope{OrganizationID: owner.OrganizationID, ActorID: "actor-b"}, conversation.ID, original.MemberID},
		{owner, other.ID, original.MemberID},
		{owner, conversation.ID, "member-b"},
	} {
		_, err := store.ChatImageCommand(ctx, lookup.owner, lookup.conversation, original.UserMessageID, lookup.member)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	}
	actual, err := store.ChatImageCommand(ctx, owner, conversation.ID, original.UserMessageID, original.MemberID)
	require.NoError(t, err)
	require.Equal(t, images, actual.WorkScope.ChatImages)
	_, _, err = store.CompletePlan(ctx, owner, key, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, AssistantText: "Attempt a business action"})
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	_, _, err = store.CompletePlan(ctx, owner, key, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: "Image 1 differs from image 2"})
	require.NoError(t, err)
	_, replay, err := store.ReplayCommand(ctx, owner, conversation.ID, key, input)
	require.NoError(t, err)
	require.True(t, replay)
	input.ChatImages = []aiworkbench.ChatImage{images[1], images[0]}
	_, _, err = store.ReplayCommand(ctx, owner, conversation.ID, key, input)
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
}
