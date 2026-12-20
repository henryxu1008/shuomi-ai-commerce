package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var confirmedChatV9Facts = []contentagent.SellingPointFact{
	{Field: "/title", Quote: "600 mL"},
	{Field: "/attributes/0/value", Quote: "不锈钢"},
	{Field: "/attributes/1/value", Quote: "手动翻盖"},
	{Field: "/attributes/2/value", Quote: "杯身高 20 cm × 直径 8 cm（不含杯盖）"},
	{Field: "/attributes/4/value", Quote: "320 g（不含包装）"},
}

var confirmedChatV9Points = []string{
	"600 mL capacity.",
	"Stainless-steel construction.",
	"Manually operated flip lid.",
	"The cup body is 20 cm high and 8 cm in diameter, excluding the lid.",
	"Weighs 320 g empty, without packaging.",
}

func confirmedChatV9FixtureResponse(t *testing.T, prompt string) string {
	t.Helper()
	var body struct {
		Input struct {
			ContentSelection           reviewproposal.ContentSelection
			ConfirmedSellingPointFacts []contentagent.SellingPointFact
			History                    []struct {
				Output struct {
					Snapshot struct{ Sources []struct{ Detail string } }
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(prompt), &body))
	require.Equal(t, confirmedChatV9Facts, body.Input.ConfirmedSellingPointFacts)
	require.True(t, body.Input.ContentSelection.SellingPointsOnly())
	require.Equal(t, 5, body.Input.ContentSelection.SellingPointsCount)
	require.Len(t, body.Input.History, 1)
	sources := body.Input.History[0].Output.Snapshot.Sources
	require.Len(t, sources, 1)
	points, err := json.Marshal(confirmedChatV9Points)
	require.NoError(t, err)
	facts := body.Input.ConfirmedSellingPointFacts
	if strings.HasSuffix(t.Name(), "-duplicate") {
		facts[4] = facts[0]
	}
	result, err := json.Marshal(struct {
		agent.Action
		SellingPointFacts []contentagent.SellingPointFact
	}{agent.Action{Kind: "propose", Candidate: reviewproposal.Candidate{
		Changes: []reviewproposal.FieldChange{{Field: "selling_points", Value: string(points), EvidenceIDs: []string{sources[0].Detail}}},
	}}, facts})
	require.NoError(t, err)
	return string(result)
}

func checkConfirmedChatV9(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication,
	server *httptest.Server, projectChat string, selected aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	member, found, err := app.store.ProjectStepForConversation(ctx, owner, projectChat)
	require.NoError(t, err)
	require.True(t, found)
	get := func(method, path, key, body string, status int) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, status, code, string(raw))
		return raw
	}
	var source struct{ ProductKey string }
	require.NoError(t, json.Unmarshal(get("GET", strings.Replace(ownContentAgentSource, ":item_id", selected.Subject.ID, 1),
		"", "", http.StatusOK), &source))
	require.Equal(t, "9", selected.Subject.CatalogVersion)
	base, capacity, err := app.agent.directContentRoute(ctx, owner.OrganizationID, "")
	require.NoError(t, err)
	proofCapacity := capacity
	proofCapacity.Version = "fixture-confirmed-chat-v1"
	proofCapacity.OutputTokens = 260
	evidence := &app.agent.config.PlatformChannels.BailianTextEvidence[0]
	evidence.ConfirmedChatSellingPoints = &qualified.BailianConfirmedChatSellingPointsEvidence{
		OrganizationID: owner.OrganizationID, PriceID: "fixture-price", PriceVersion: base.OfficialTariff.PriceVersion,
		ContractRevision: "confirmed-v9-isolated-wire", Capacity: proofCapacity,
	}
	app.agent.config.ConfirmedSellingPointScope = &contentagent.ConfirmedSellingPointScope{
		Identity: agent.ExecutionIdentity{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID, MemberID: member.MemberID},
		Binding: agent.Binding{ContextKind: "own_product", ContextID: selected.Subject.ID, CatalogVersion: "9",
			ProductKey: source.ProductKey, PublicationID: selected.Subject.PublicationID, TargetPlatform: "product"},
		Evidence: contentagent.ConfirmedSellingPointEvidence{Facts: confirmedChatV9Facts},
		Attributes: []contentagent.ConfirmedTrialAttribute{
			{Name: "杯盖开合方式", SavedValue: "手动翻盖（合成测试规格）", Annotation: "（合成测试规格）"},
			{Name: "杯身尺寸", SavedValue: "杯身高 20 cm × 直径 8 cm（不含杯盖，合成测试规格）", Annotation: "，合成测试规格"},
			{Name: "空杯重量", SavedValue: "320 g（不含包装，合成测试数据）", Annotation: "，合成测试数据"},
		},
		ExpiresAt: time.Unix(capacity.ValidUntil, 0),
	}

	scope := app.agent.config.ConfirmedSellingPointScope
	require.True(t, scope.Valid())
	raw, err := app.agent.workbenchCanonicalText(ctx, scope.Identity, scope.Binding)
	require.NoError(t, err)
	_, err = scope.Evidence.Project(raw, scope.Binding, scope.Attributes, 5)
	require.NoError(t, err)
	ordinary, err := app.agent.config.CurrentTextPolicies.ReadPolicy(ctx, governed.RouteKey{OrganizationID: owner.OrganizationID, Operation: aicapability.OperationProductContentDecision})
	require.NoError(t, err)
	derived, err := app.agent.config.PlatformChannels.QualifyConfirmedChatSellingPoints(ctx, owner.OrganizationID, ordinary)
	require.NoError(t, err)
	routeKey := governed.RouteKey{OrganizationID: owner.OrganizationID, Operation: aicapability.OperationProductContentDecision}
	unscoped := workbenchPilotTextReader{current: syntheticCurrentTextPolicies{settings: &ProductAgentDependencies{
		ContentTextPolicies: map[string]governed.RoutePolicy{owner.OrganizationID: derived},
	}}}
	_, err = unscoped.ReadPolicy(ctx, routeKey)
	require.ErrorIs(t, err, routeconfig.ErrNeedsConfiguration)
	_, err = qualified.NewCatalog([]qualified.Definition{{
		Scope: routeconfig.Scope{OrganizationID: owner.OrganizationID, Capability: string(routeKey.Operation)},
		Text:  &derived, MaximumCostMicros: 1,
	}})
	require.ErrorIs(t, err, routeconfig.ErrInvalid)

	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var chat struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(get("POST", workbenchChatBase, uuid.NewString(), create, http.StatusOK), &chat))
	selected.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}
	count := 5
	message, err := json.Marshal(workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected,
		RequestedSellingPointsCount: &count, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
	require.NoError(t, err)
	if strings.Contains(t.Name(), "-controlled") {
		checkControlledChatV9(t, ctx, db, app, server, chat.Conversation, selected, string(message), ordinary, raw, calls, planningCalls, get)
		return
	}
	before, beforePlans := calls.Load(), planningCalls.Load()
	ledger := snapshotOwnedChannelPointLedger(t, db)
	path := workbenchChatBase + "/" + chat.Conversation.ID
	var plan struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(get("POST", path+"/messages", uuid.NewString(), string(message), http.StatusOK), &plan))
	require.True(t, plan.Proposal.ExecutionProfileReady)
	require.Empty(t, plan.Proposal.ContentVerificationState)
	require.Equal(t, before, calls.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	proposal, err := app.store.GetProposal(ctx, owner, plan.ProposalID)
	require.NoError(t, err)
	model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	require.NoError(t, err)
	require.Equal(t, aicapability.BailianConfirmedChatSellingPointsPolicy, model.Profile.AdapterPolicyVersion)
	require.EqualValues(t, 260, model.Capacity.OutputTokens)
	confirmPath, key := path+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString()
	if strings.HasSuffix(t.Name(), "/normal-confirmed-v9") {
		checkRetiredConfirmedChatV9(t, ctx, app, owner, proposal, model, base, capacity, selected, member.MemberID, get)

		// Freeze an authorized confirmation before its task starts, then revoke
		// only the route qualification in the same isolated configuration.
		var stagedChat struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(get("POST", workbenchChatBase, uuid.NewString(), create, http.StatusOK), &stagedChat))
		var stagedPlan struct{ ProposalID string }
		stagedPath := workbenchChatBase + "/" + stagedChat.Conversation.ID + "/messages"
		require.NoError(t, json.Unmarshal(get("POST", stagedPath, uuid.NewString(), string(message), http.StatusOK), &stagedPlan))
		staged, err := app.store.GetProposal(ctx, owner, stagedPlan.ProposalID)
		require.NoError(t, err)
		stagedKey := uuid.NewString()
		prepared, err := app.service.Execute.Prepare(ctx, staged, stagedKey)
		require.NoError(t, err)
		task, replay, err := app.store.Confirm(ctx, owner, staged.ConversationID, staged.ID, stagedKey, prepared)
		require.NoError(t, err)
		require.False(t, replay)
		var request agent.Request
		require.NoError(t, json.Unmarshal(task.ExecutionRequest, &request))
		sendCtx, err := app.agent.confirmedChatTaskContext(ctx, request)
		require.NoError(t, err)
		_, _, err = app.agent.directContentRoute(sendCtx, owner.OrganizationID, "")
		require.NoError(t, err)
		proof := evidence.ConfirmedChatSellingPoints
		evidence.ConfirmedChatSellingPoints = nil
		_, _, err = app.agent.directContentRoute(sendCtx, owner.OrganizationID, "")
		require.Error(t, err)
		get("GET", workbenchTaskBase+"/"+task.ID, "", "", http.StatusOK)
		get("POST", workbenchTaskBase+"/"+task.ID+"/start", uuid.NewString(), "", http.StatusServiceUnavailable)
		evidence.ConfirmedChatSellingPoints = proof
		require.Equal(t, before, calls.Load())
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	}
	proof := evidence.ConfirmedChatSellingPoints
	evidence.ConfirmedChatSellingPoints = nil
	get("POST", confirmPath, uuid.NewString(), "", http.StatusConflict)
	require.Equal(t, before, calls.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	evidence.ConfirmedChatSellingPoints = proof
	var confirmed struct{ Task workbenchTaskView }
	lostCheckpoint := strings.Contains(t.Name(), "/normal-confirmed-v9-lost")
	if lostCheckpoint {
		// The provider dispatch and its ledger commit independently of the
		// last Run write. Leave just the durable RUNNING fence behind.
		require.NoError(t, db.Exec(`CREATE FUNCTION refuse_final_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'synthetic lost Run checkpoint';
END;
$$;
CREATE TRIGGER refuse_final_checkpoint BEFORE UPDATE ON product_agent_runs
FOR EACH ROW WHEN (OLD.phase = 'running' AND NEW.phase <> 'running')
EXECUTE FUNCTION refuse_final_checkpoint()`).Error)
	}
	reply := get("POST", confirmPath, key, "", http.StatusOK)
	require.NoError(t, json.Unmarshal(reply, &confirmed))
	require.Equal(t, beforePlans, planningCalls.Load())

	stored, err := app.store.GetTask(ctx, owner, confirmed.Task.ID)
	require.NoError(t, err)
	var request agent.Request
	require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
	run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, request.Binding, key)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, before+1, calls.Load())
	switch {
	case lostCheckpoint:
		require.Equal(t, agent.Running, run.State.Phase)
		require.Empty(t, run.State.PendingInvocationID)
		require.Empty(t, run.State.History)
		require.NoError(t, db.Exec("DROP TRIGGER refuse_final_checkpoint ON product_agent_runs").Error)
		run.State.StartedAt = time.Now().Add(-3 * time.Minute)
		run.State.Deadline = time.Now().Add(-time.Minute)
		payload, err := json.Marshal(run)
		require.NoError(t, err)
		changed := db.Exec("UPDATE product_agent_runs SET payload=? WHERE run_id=?", payload, run.State.RunID)
		require.NoError(t, changed.Error)
		require.EqualValues(t, 1, changed.RowsAffected)

		var ids []string
		require.NoError(t, db.Table("ai_invocations").Where("agent_run_id=? AND tenant_id=? AND user_id=? AND member_id=?", run.State.RunID, owner.OrganizationID, owner.ActorID, member.MemberID).Pluck("invocation_id", &ids).Error)
		require.Len(t, ids, 1)
		fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, ids[0])
		require.NoError(t, err)
		hold, err := app.agent.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, ids[0])
		require.NoError(t, err)
		require.Empty(t, fact.BusinessTaskID)
		require.Equal(t, aicapability.OperationProductContentDecision, fact.Operation)
		reader := app.agent.config.Ledger.(productDecisionRunReader)
		for _, scope := range [][4]string{
			{"other", owner.ActorID, member.MemberID, run.State.RunID},
			{owner.OrganizationID, "other", member.MemberID, run.State.RunID},
			{owner.OrganizationID, owner.ActorID, "other", run.State.RunID},
			{owner.OrganizationID, owner.ActorID, member.MemberID, uuid.NewString()},
		} {
			unrelated, err := reader.ReadProductDecisionRunInvocations(ctx, scope[0], scope[1], scope[2], scope[3], fact.Operation)
			require.NoError(t, err)
			require.Empty(t, unrelated)
		}
		t.Logf("original reservation=%s tokens=%d", hold.State, fact.TotalTokens)
		unknown := strings.HasSuffix(t.Name(), "-unknown")
		if unknown {
			require.Equal(t, "reserved", hold.State)
			require.False(t, fact.UsageKnown)
		} else {
			require.Equal(t, "committed", hold.State)
			require.Equal(t, 225, fact.TotalTokens)
		}
		points := snapshotOwnedChannelPointLedger(t, db)
		taskPath := workbenchTaskBase + "/" + confirmed.Task.ID
		var prior, after struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(get("GET", taskPath, "", "", http.StatusOK), &prior))
		require.True(t, prior.Task.CanReconcile)
		receipt := uuid.NewString()
		get("POST", taskPath+"/start", receipt, "", http.StatusOK)
		require.Contains(t, string(get("POST", taskPath+"/start", receipt, "", http.StatusOK)), `"replay":true`)
		require.NoError(t, json.Unmarshal(get("GET", taskPath, "", "", http.StatusOK), &after))
		get("POST", confirmPath, key, "", http.StatusOK)
		require.False(t, after.Task.CanReconcile)
		require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", after.Task.Reason)
		require.Equal(t, before+1, calls.Load())
		require.Equal(t, points, snapshotOwnedChannelPointLedger(t, db))
		for _, view := range []workbenchTaskView{after.Task, prior.Task} {
			require.Equal(t, "unknown", view.UsageStatus)
			require.Len(t, view.UsageReceipts, 1)
			got := view.UsageReceipts[0]
			require.Equal(t, ids[0], got.InvocationID)
			require.Equal(t, !unknown, got.SettlementConfirmed)
			require.Equal(t, fact.TotalTokens, got.Tokens)
		}
	case strings.HasSuffix(t.Name(), "-unknown"):
		require.NotEmpty(t, run.State.PendingInvocationID)
		require.Empty(t, run.State.Candidate.Changes)
	case strings.HasSuffix(t.Name(), "-duplicate"):
		require.Equal(t, agent.StopInvalidOutput, run.State.StopReason)
		require.Empty(t, run.State.Candidate.Changes)
	default:
		require.Equal(t, agent.HumanReviewRequired, run.State.Phase)
		require.Len(t, run.State.Candidate.Changes, 1)
		var english []string
		require.NoError(t, json.Unmarshal([]byte(run.State.Candidate.Changes[0].Value), &english))
		require.Equal(t, confirmedChatV9Points, english)
	}
	get("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", "", http.StatusOK)
	get("POST", confirmPath, key, "", http.StatusOK)
	require.Equal(t, before+1, calls.Load())
}

func TestUnknownScriptWithObservedModelUsage(t *testing.T) {
	state := agent.State{Phase: agent.Stopped, StopReason: agent.StopExecutionOutcomeUnknown,
		Request: agent.Request{RuntimeVersion: agent.RuntimeADKV2}}
	state.Usage.Tokens = 225
	// An expired run may have retained only an earlier model checkpoint.
	require.True(t, uncertainDecisionUsage(state))
	state.ScriptReceipt = &agent.ScriptReceipt{Outcome: "outcome_unknown"}
	require.False(t, uncertainDecisionUsage(state))
}

func checkRetiredConfirmedChatV9(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, owner aiworkbench.Scope,
	proposal aiworkbench.ExecutionProposal, model aicapability.TextProfileSnapshot, base aicapability.ModelProfile, capacity aicapability.TextCapacityEvidence,
	selected aiworkbench.TaskSelection, memberID string, get func(string, string, string, string, int) []byte) {
	t.Helper()
	// Seed the old ordinary response profile with the same #1960 digest via
	// the normal owner store. The new message entry no longer builds it.
	business := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	oldChat, _, err := app.store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{MemberID: memberID}, &business, nil)
	require.NoError(t, err)
	frozen := &aiworkbench.FrozenScope{Owner: owner, ConversationID: oldChat.ID, MemberID: memberID, Scope: business}
	count := proposal.ContentSelection.SellingPointsCount
	message := aiworkbench.MessageInput{Content: directContentFixtureMessage, TaskSelection: &selected, RequestedSellingPointsCount: &count,
		BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
	oldModel := model
	oldModel.Profile, oldModel.Capacity = base, capacity
	oldModel.FrozenExecutionBudget.Capacity = capacity
	encoded, err := oldModel.Encode()
	require.NoError(t, err)
	old := aiworkbench.ExecutionProposal{
		Scope: owner, Kind: proposal.Kind, GoalSummary: proposal.GoalSummary, OperationID: proposal.OperationID,
		ProductKey: proposal.ProductKey, ContextKind: proposal.ContextKind, CatalogVersion: proposal.CatalogVersion,
		PublicationID: proposal.PublicationID, TargetPlatform: proposal.TargetPlatform, ContentSelection: proposal.ContentSelection,
		ExecutionLimits: proposal.ExecutionLimits, ExecutionModelProfile: encoded, AgentID: proposal.AgentID,
		AgentVersion: proposal.AgentVersion, ObservedAgentRevision: proposal.ObservedAgentRevision,
		ObservedActivationEpoch: proposal.ObservedActivationEpoch, ObservedModeRevision: proposal.ObservedModeRevision,
	}
	command, _, err := app.store.AppendUser(ctx, owner, oldChat.ID, uuid.NewString(), message,
		func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
			terminal := &aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, AssistantText: "Review proposal", GoalSummary: old.GoalSummary, Proposal: &old}
			return aiworkbench.PreparedPlan{ProductTaskContext: true, FrozenScope: frozen, MemberID: memberID, DirectContent: terminal}, nil
		})
	require.NoError(t, err)
	previous, err := app.store.GetProposal(ctx, owner, command.ProposalID)
	require.NoError(t, err)
	path := workbenchChatBase + "/" + oldChat.ID + "/proposals/" + previous.ID + "/confirm"
	get("POST", path, uuid.NewString(), "", http.StatusConflict)

	// A previously confirmed task must also be refused by the runtime and
	// model-send checks before they attempt a reservation or a network call.
	configuration := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: command.TerminalDigest}
	key := uuid.NewString()
	request := agent.Request{Key: key, WorkbenchContextRef: previous.WorkbenchContextRef, ContentSelection: previous.ContentSelection,
		BudgetVersion: oldModel.Version, GoalSummary: previous.GoalSummary, ConfigurationSnapshotRef: configuration,
		Limits: previous.ExecutionLimits, PolicyVersion: reviewproposal.ContentPolicyVersion, RuntimeVersion: agent.RuntimeADKFixedReadV2,
		PromptVersion: base.PromptVersion, ManualReviewOnly: true, Binding: app.agent.config.ConfirmedSellingPointScope.Binding,
	}
	request.Limits.ModelCalls = 1
	body, err := json.Marshal(request)
	require.NoError(t, err)
	task, replay, err := app.store.Confirm(ctx, owner, oldChat.ID, previous.ID, key, aiworkbench.PreparedTask{
		ProposalDigest: previous.Digest, ConfigurationSnapshotRef: configuration, ExecutionRequest: body,
	})
	require.NoError(t, err)
	require.False(t, replay)
	taskPath := workbenchTaskBase + "/" + task.ID
	get("GET", taskPath, "", "", http.StatusOK)
	get("POST", taskPath+"/start", uuid.NewString(), "", http.StatusServiceUnavailable)
	scope := app.agent.config.ConfirmedSellingPointScope
	_, err = app.agent.workbenchContentContext(ctx, scope.Identity, request.WorkbenchContextRef, request.Key, request.Binding, workbenchSendContext)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
}

func checkControlledChatV9(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	chat aiworkbench.Conversation, selected aiworkbench.TaskSelection, message string, base governed.RoutePolicy, raw json.RawMessage,
	calls, planningCalls *atomic.Int32, get func(string, string, string, string, int) []byte) {
	t.Helper()
	platform, evidence := app.agent.config.PlatformChannels, app.agent.config.ConfirmedSellingPointScope
	published := platform.BailianTextEvidence[0].ConfirmedChatSellingPoints
	platform.BailianTextEvidence[0].ConfirmedChatSellingPoints = nil
	before, plans := calls.Load(), planningCalls.Load()
	ledger := snapshotOwnedChannelPointLedger(t, db)
	path := workbenchChatBase + "/" + chat.ID
	get("POST", path+"/messages", uuid.NewString(), message, http.StatusConflict)
	digest, err := base.ShapeProfile().Digest()
	require.NoError(t, err)
	grant := &qualified.BailianConfirmedChatVerification{
		Identity: evidence.Identity, EvidenceDigest: evidence.Digest(), ConversationID: chat.ID, MessageKey: uuid.NewString(),
		ConfirmationKey: uuid.NewString(), BaseProfileDigest: digest, WireDigest: strings.Repeat("a", 64),
		VerificationRevision: platform.BailianTextEvidence[0].ShortTaskVerificationRevision,
		MaximumMicropoints:   base.TextPurposeSpendLimits.MaximumMicropoints, ExpiresAt: evidence.ExpiresAt,
	}
	platform.ConfirmedChatVerification = grant
	policy, err := platform.QualifyConfirmedChatVerification(ctx, *grant, base)
	require.NoError(t, err)
	frozen, err := app.scopes.reader.Freeze(ctx, chat.Scope, chat.ID, evidence.Identity.MemberID, *chat.BusinessScope)
	require.NoError(t, err)
	selection := selected.Parameters
	selection.SellingPointsCount = 5
	work := frozen.ProductTaskInput([]aiworkbench.Message{{Author: aiworkbench.AuthorUser, Content: directContentFixtureMessage}})
	work.DirectContentSelection, work.ConfirmedSellingPointEvidence, work.ConfirmedTrialAttributes = &selection, &evidence.Evidence, evidence.Attributes
	limits, err := directContentGenerationLimits(app.agent.config.Limits, app.agent.config.Limits)
	require.NoError(t, err)
	budget, err := app.agent.previewDynamicContentBudget(ctx, evidence.Identity, policy.TextCapacity, limits, selection)
	require.NoError(t, err)
	budget.CostMicrosRemaining = min(budget.CostMicrosRemaining, policy.TextPurposeSpendLimits.MaximumCostMicros)
	budget.PointsRemaining = min(budget.PointsRemaining, policy.TextPurposeSpendLimits.MaximumMicropoints)
	quote, wire, err := texteino.QuoteEstimatedInitialContentWire(evidence.Identity, evidence.Binding, policy.Profile, selection, directContentGoal, work, raw, budget)
	require.NoError(t, err)
	require.NotEmpty(t, wire)
	get("POST", path+"/messages", grant.MessageKey, message, http.StatusConflict)
	grant.WireDigest = wire
	ceiling := grant.MaximumMicropoints
	grant.MaximumMicropoints = 1
	get("POST", path+"/messages", grant.MessageKey, message, http.StatusConflict)
	grant.MaximumMicropoints = ceiling
	get("POST", path+"/messages", uuid.NewString(), message, http.StatusConflict)
	unselected := strings.Replace(message, `"requestedSellingPointsCount":5,`, "", 1)
	require.NotEqual(t, message, unselected)
	get("POST", path+"/messages", grant.MessageKey, unselected, http.StatusConflict)
	var initial struct{ ProposalID string }
	responseBody := get("POST", path+"/messages", grant.MessageKey, message, http.StatusOK)
	require.NoError(t, json.Unmarshal(responseBody, &initial))
	proposalPath := path + "/proposals/" + initial.ProposalID
	page := string(get("GET", path, "", "", http.StatusOK))
	require.Contains(t, page, `"contentVerificationConfirmationOnly":true`)
	for _, result := range []string{page, string(responseBody)} {
		require.NotContains(t, result, `"contentVerificationQuote"`)
		require.NotContains(t, result, `"estimatedMicropoints"`)
		require.NotContains(t, result, `"maximumMicropoints"`)
	}
	require.NotContains(t, page, grant.ConfirmationKey)
	require.NotContains(t, page, grant.MessageKey)
	require.NotContains(t, page, grant.WireDigest)
	confirmPath := proposalPath + "/confirm"
	get("POST", confirmPath, uuid.NewString(), "", http.StatusConflict)
	platform.ConfirmedChatVerification = nil
	platform.BailianTextEvidence[0].ConfirmedChatSellingPoints = published
	get("POST", confirmPath, grant.ConfirmationKey, "", http.StatusConflict)
	platform.ConfirmedChatVerification = grant
	platform.BailianTextEvidence[0].ConfirmedChatSellingPoints = nil
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	require.Equal(t, before, calls.Load())

	if strings.HasSuffix(t.Name(), "-revoked") {
		proposal, err := app.store.GetProposal(ctx, chat.Scope, initial.ProposalID)
		require.NoError(t, err)
		prepared, err := app.service.Execute.Prepare(ctx, proposal, grant.ConfirmationKey)
		require.NoError(t, err)
		task, replay, err := app.store.Confirm(ctx, chat.Scope, chat.ID, proposal.ID, grant.ConfirmationKey, prepared)
		require.NoError(t, err)
		require.False(t, replay)
		var request agent.Request
		require.NoError(t, json.Unmarshal(task.ExecutionRequest, &request))
		owner := agent.Scope{OrganizationID: chat.Scope.OrganizationID, ActorID: chat.Scope.ActorID}
		sendCtx, err := app.agent.authorizeContentVerificationRequest(ctx, owner, request)
		require.NoError(t, err)
		sendCtx, err = app.agent.confirmedChatTaskContext(sendCtx, request)
		require.NoError(t, err)
		_, _, err = app.agent.directContentRoute(sendCtx, owner.OrganizationID, "")
		require.NoError(t, err)
		platform.ConfirmedChatVerification = nil
		platform.BailianTextEvidence[0].ConfirmedChatSellingPoints = published
		_, _, err = app.agent.directContentRoute(sendCtx, owner.OrganizationID, "")
		require.Error(t, err)
		_, err = app.agent.workbenchContentContext(sendCtx, evidence.Identity, request.WorkbenchContextRef, request.Key, request.Binding, workbenchSendContext)
		require.Error(t, err)
		require.ErrorIs(t, app.service.Execute.Start(ctx, task), aiworkbench.ErrProposalStale)
		taskPath := workbenchTaskBase + "/" + task.ID
		get("GET", taskPath, "", "", http.StatusOK)
		get("POST", taskPath+"/start", uuid.NewString(), "", http.StatusServiceUnavailable)
		require.Equal(t, before, calls.Load())
		require.Equal(t, plans, planningCalls.Load())
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
		return
	}

	type confirmResult struct{ Task workbenchTaskView }
	type response struct {
		status int
		body   []byte
		err    error
	}
	results := make(chan response, 2)
	for range 2 {
		go func() {
			status, body, err := acquisitionHTTPRequest(server, "POST", confirmPath, "admin", "B", grant.ConfirmationKey, "")
			results <- response{status, body, err}
		}()
	}
	var confirmed confirmResult
	for range 2 {
		got := <-results
		require.NoError(t, got.err)
		require.Equal(t, http.StatusOK, got.status, string(got.body))
		var next confirmResult
		require.NoError(t, json.Unmarshal(got.body, &next))
		if confirmed.Task.ID != "" {
			require.Equal(t, confirmed.Task.ID, next.Task.ID)
		}
		confirmed = next
	}
	require.NotEmpty(t, confirmed.Task.ID)
	require.Equal(t, before+1, calls.Load())
	require.Equal(t, plans, planningCalls.Load())
	taskPath := workbenchTaskBase + "/" + confirmed.Task.ID
	get("POST", taskPath+"/start", uuid.NewString(), "", http.StatusServiceUnavailable)
	get("POST", taskPath+"/resume", uuid.NewString(), `{"revision":"1","feedback":"try again"}`, http.StatusConflict)
	var replay confirmResult
	require.NoError(t, json.Unmarshal(get("POST", confirmPath, grant.ConfirmationKey, "", http.StatusOK), &replay))
	require.Equal(t, confirmed.Task.ID, replay.Task.ID)
	stored, err := app.store.GetTask(ctx, chat.Scope, confirmed.Task.ID)
	require.NoError(t, err)
	var request agent.Request
	require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
	run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: chat.Scope.OrganizationID, ActorID: chat.Scope.ActorID}, request.Binding, grant.ConfirmationKey)
	require.NoError(t, err)
	require.True(t, found)
	switch {
	case strings.HasSuffix(t.Name(), "-unknown"):
		require.NotEmpty(t, run.State.PendingInvocationID)
		require.Empty(t, run.State.Candidate.Changes)

		// Simulate a crash leaving the same Run and Invocation marked running.
		// The existing reconciliation action may close that Run, but cannot start one.
		run.State.Phase, run.State.StopReason = agent.Running, ""
		run.State.StartedAt = time.Now().Add(-3 * time.Minute)
		run.State.Deadline = time.Now().Add(-time.Minute)
		payload, err := json.Marshal(run)
		require.NoError(t, err)
		result := db.Exec("UPDATE product_agent_runs SET phase=?, payload=? WHERE run_id=?", agent.Running, payload, run.State.RunID)
		require.NoError(t, result.Error)
		require.EqualValues(t, 1, result.RowsAffected)
		platform.ConfirmedChatVerification = nil
		require.Contains(t, string(get("GET", taskPath, "", "", http.StatusOK)), `"canReconcile":true`)
		reconcileKey := uuid.NewString()
		reconciled := get("POST", taskPath+"/start", reconcileKey, "", http.StatusOK)
		require.Contains(t, string(reconciled), `"reason":"EXECUTION_OUTCOME_UNKNOWN"`)
		require.Contains(t, string(get("POST", taskPath+"/start", reconcileKey, "", http.StatusOK)), `"replay":true`)
	case strings.HasSuffix(t.Name(), "-duplicate"):
		require.Equal(t, agent.StopInvalidOutput, run.State.StopReason)
		require.Empty(t, run.State.Candidate.Changes)
	default:
		require.Equal(t, agent.HumanReviewRequired, run.State.Phase)
		require.Len(t, run.State.Candidate.Changes, 1)
		var english []string
		require.NoError(t, json.Unmarshal([]byte(run.State.Candidate.Changes[0].Value), &english))
		require.Equal(t, confirmedChatV9Points, english)
	}
	get("GET", taskPath, "", "", http.StatusOK)
	require.Equal(t, before+1, calls.Load())
	require.Equal(t, plans, planningCalls.Load())
	t.Logf("ordinary HTTP and SDK substitute: exact digest, one handoff, no planning or quote, customer ceiling %d micropoints within grant", quote.Estimate.CustomerMicropoints)
}
