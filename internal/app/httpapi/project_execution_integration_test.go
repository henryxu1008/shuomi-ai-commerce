package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	ph "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var fixtureLongSellingPointsRequirements = "Draft 2 English selling points for the 600 mL bottle, each 110 to 140 characters. " +
	strings.Repeat("只使用已核实的容量和不锈钢材质。", 16)

const fixtureSellingPointCapacity = "A 600 mL bottle for people who want a clearly stated capacity when choosing how much of their drink to bring along."
const fixtureSellingPointMaterial = "A stainless steel body for shoppers who want the material clearly identified when comparing bottles for everyday use."

func testRetiredWorkbenchRunReconciliation(t *testing.T, actor context.Context, owner *gorm.DB, server *httptest.Server,
	chat *aiWorkbenchApplication, task aiworkbench.BusinessTask, original agent.Record) {
	t.Helper()
	path := workbenchTaskBase + "/" + task.ID
	request := original.State.Request
	writeTask := func(r agent.Request) {
		t.Helper()
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		digest := sha256.Sum256(raw)
		result := owner.Exec(`UPDATE ai_workbench.business_tasks SET execution_request=CAST(? AS jsonb),
			execution_request_key=?, execution_request_digest=? WHERE id=?`, string(raw), r.Key, hex.EncodeToString(digest[:]), task.ID)
		require.NoError(t, result.Error)
		require.EqualValues(t, 1, result.RowsAffected)
	}
	writeRun := func(r agent.Record) {
		t.Helper()
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		result := owner.Exec(`UPDATE product_agent_runs SET phase=?, revision=?, payload=? WHERE run_id=?`,
			r.State.Phase, r.State.Revision, raw, r.State.RunID)
		require.NoError(t, result.Error)
		require.EqualValues(t, 1, result.RowsAffected)
	}
	t.Cleanup(func() {
		writeRun(original)
		writeTask(original.State.Request)
	})
	call := func(method, suffix, key, body string, want int) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path+suffix, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, want, code, string(raw))
		return raw
	}
	lookup := func(key string) (agent.Record, bool) {
		t.Helper()
		record, found, err := chat.agent.store.Lookup(context.Background(), original.State.Scope, request.Binding, key)
		require.NoError(t, err)
		return record, found
	}
	facts := func() [4]int64 {
		t.Helper()
		var count [4]int64
		for i, table := range []string{"ai_invocations", "saas_organization_resource_events", "product_title_proposals", "ai_workbench.task_action_receipts"} {
			require.NoError(t, owner.Table(table).Count(&count[i]).Error)
		}
		return count
	}
	oldKey := uuid.NewString()
	_, replay, err := chat.store.BeginTaskAction(context.Background(), task.Scope,
		aiworkbench.TaskActionInput{TaskID: task.ID, Key: oldKey, Action: aiworkbench.TaskActionStart})
	require.NoError(t, err)
	require.False(t, replay)
	require.NoError(t, chat.store.FinishTaskAction(context.Background(), task.Scope, oldKey, aiworkbench.TaskActionComplete))
	before := facts()
	request.RuntimeVersion = ""
	request.Key = uuid.NewString()
	writeTask(request)
	call("POST", "/start", uuid.NewString(), "", 503)
	_, found := lookup(request.Key)
	require.False(t, found, "a retired request must never claim a new run")

	request.Key = original.State.Request.Key
	writeTask(request)
	call("POST", "/start", uuid.NewString(), "", 503)
	mismatched, found := lookup(request.Key)
	require.True(t, found)
	require.Equal(t, original, mismatched, "a run with a different frozen request must remain untouched")

	now := time.Now().UTC()
	retired := original
	retired.State.Request = request
	retired.State.Phase = agent.Running
	retired.State.StartedAt = now.Add(-3 * time.Minute)
	retired.State.Deadline = now.Add(time.Minute)
	retired.State.PendingInvocationID = strings.Repeat("9", 64)
	writeRun(retired)
	call("POST", "/start", uuid.NewString(), "", 503)
	unchanged, found := lookup(request.Key)
	require.True(t, found)
	require.Equal(t, retired, unchanged, "an unexpired retired run must remain running")

	retired.State.Deadline = now.Add(-time.Minute)
	writeRun(retired)
	feedback := `{"revision":"` + strconv.FormatUint(retired.State.Revision, 10) + `","feedback":"must not resume"}`
	call("POST", "/resume", uuid.NewString(), feedback, 503)
	status, raw, err := acquisitionHTTPRequest(server, "POST", path+"/start", "admin", "A", uuid.NewString(), "")
	require.NoError(t, err)
	require.Equal(t, 503, status, string(raw), "the other enterprise has no admitted Workbench configuration")
	unchanged, found = lookup(request.Key)
	require.True(t, found)
	require.Equal(t, retired, unchanged, "the other enterprise cannot reconcile the original run")
	raw = call("GET", "", "", "", 200)
	require.Contains(t, string(raw), `"canReconcile":true`)
	require.Contains(t, string(raw), `"canStart":false`)
	call("POST", "/start", oldKey, "", 409)
	require.Equal(t, before, facts(), "a rejected retired action must not claim a receipt")

	retiredTask, err := chat.store.GetTask(actor, task.Scope, task.ID)
	require.NoError(t, err)
	execution := workbenchExecution{agent: chat.agent, workbench: chat}
	crossedOwner, err := execution.startTask(actor, retiredTask)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.False(t, crossedOwner, "automatic starts must not enter retired run reconciliation")

	// Pause one eligible action after it claims its receipt. Let another
	// eligible action finish the original run through the full HTTP path.
	projection, err := chat.taskProjectionReader().Read(actor, task.Scope, retiredTask)
	require.NoError(t, err)
	require.True(t, projection.CanReconcile)
	competing := aiworkbench.TaskActionInput{TaskID: task.ID, Key: uuid.NewString(), Action: aiworkbench.TaskActionStart}
	_, replay, err = chat.store.BeginRetiredTaskReconciliation(actor, task.Scope, competing, projection.CanReconcile)
	require.NoError(t, err)
	require.False(t, replay)

	key := uuid.NewString()
	raw = call("POST", "/start", key, "", 200)
	require.Contains(t, string(raw), `"replay":false`)
	require.Contains(t, string(raw), `"reason":"EXECUTION_OUTCOME_UNKNOWN"`)
	crossedOwner, err = chat.performTaskAction(actor, task.Scope, retiredTask, competing, true)
	require.NoError(t, err)
	require.False(t, crossedOwner, "an admitted action reads back a completed run without another mutation")
	require.NoError(t, chat.store.FinishTaskAction(actor, task.Scope, competing.Key, aiworkbench.TaskActionComplete))
	require.Contains(t, string(call("POST", "/start", key, "", 200)), `"replay":true`)
	require.Contains(t, string(call("POST", "/start", competing.Key, "", 200)), `"replay":true`)
	call("POST", "/start", uuid.NewString(), "", 503)
	stopped, found := lookup(request.Key)
	require.True(t, found)
	retired.State.Phase = agent.Stopped
	retired.State.StopReason = agent.StopExecutionOutcomeUnknown
	retired.State.Revision++
	require.Equal(t, retired, stopped, "reconciliation preserves the original request, invocation and usage")
	before[3] += 2
	require.Equal(t, before, facts(), "only the two eligible reconciliation receipts may be added")
}

type frozenSellingPlan struct {
	aiworkbench.PlanningPort
	prompt string
}

func (p frozenSellingPlan) Decide(ctx context.Context, command aiworkbench.PlanningCommand, history []aiworkbench.Message) (aiworkbench.PlanTerminal, error) {
	terminal, err := p.PlanningPort.Decide(ctx, command, history)
	if err != nil || terminal.Proposal == nil {
		return terminal, err
	}
	var profile aicapability.ModelProfile
	if err := json.Unmarshal(terminal.Proposal.ExecutionModelProfile, &profile); err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	profile.PromptVersion = p.prompt
	profile.AdapterPolicyVersion = agentconfig.BailianProjectSellingPointsPolicyForPrompt(p.prompt)
	terminal.Proposal.ExecutionModelProfile, err = json.Marshal(profile)
	return terminal, err
}

func testProjectExecutionThroughOwners(t *testing.T, actor context.Context, owner *gorm.DB, routes []httproute.Descriptor, authDependencies routeAuthDependencies,
	policy *authz.ListingKitAuthorizer, chat *aiWorkbenchApplication, selection aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32, structuredPlanningOnly bool, oversized ...aiworkbench.TaskSelection) {
	t.Helper()
	runProjectExecutionFixture(t, actor, owner, routes, authDependencies, policy, chat, selection, calls, planningCalls, structuredPlanningOnly, nil, oversized...)
}

func runProjectExecutionFixture(t *testing.T, actor context.Context, owner *gorm.DB, routes []httproute.Descriptor, authDependencies routeAuthDependencies,
	policy *authz.ListingKitAuthorizer, chat *aiWorkbenchApplication, selection aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32,
	structuredPlanningOnly bool, choose func(testing.TB, string), oversized ...aiworkbench.TaskSelection) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, ps.InstallSchema(owner))
	require.NoError(t, owner.Exec(`DROP TABLE ai_workbench_projects.execution_rounds;
		ALTER TABLE ai_workbench_projects.project_plans DROP CONSTRAINT project_plan_origin_check,
		DROP CONSTRAINT project_plan_copy_origin_fkey, DROP COLUMN copied_from_project_id,
		ALTER COLUMN source_draft_id SET NOT NULL, ALTER COLUMN conversation_id SET NOT NULL;
		DROP TABLE ai_workbench.project_step_proposal_seals, ai_workbench.project_step_conversations`).Error)
	require.NoError(t, workstore.InstallProjectSteps(ctx, owner, "ai_workbench_runtime"))
	require.NoError(t, workstore.InstallProjectSteps(ctx, owner, "ai_workbench_runtime"))
	require.NoError(t, owner.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='ai_projects_runtime')
		THEN CREATE ROLE ai_projects_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$`).Error)
	require.NoError(t, owner.Exec("ALTER ROLE ai_projects_runtime PASSWORD 'project-execution-fixture'").Error)
	require.NoError(t, ps.GrantRuntime(owner))
	var database string
	require.NoError(t, owner.Raw("SELECT current_database()").Scan(&database).Error)
	require.NoError(t, owner.Exec(`GRANT CONNECT ON DATABASE "`+database+`" TO ai_projects_runtime`).Error)
	db, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+database+" user=ai_projects_runtime password=project-execution-fixture"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	projectStore, err := ps.New(db)
	require.NoError(t, err)
	scope := pc.Scope{OrganizationID: "B", ActorID: "admin"}
	plan := &pc.PlanCreation{DraftID: uuid.NewString(), ConversationID: uuid.NewString(), Plan: pc.Plan{Version: 1, Stages: []pc.PlanStage{
		{Title: "整理商品内容", Description: "确认并采用第一份内容建议"},
		{Title: "复核商品内容", Description: "基于已采用版本生成第二份建议"},
	}}}
	created, err := projectStore.Commit(ctx, scope, uuid.NewString(), pc.Command{Operation: "create_from_plan",
		Fields: &pc.Fields{Title: "Project execution fixture", Goal: "original project goal", Kind: "PRODUCT_DEVELOPMENT"}, Plan: plan}, nil)
	require.NoError(t, err)
	require.NoError(t, ps.InstallExecutionSchema(ctx, owner))
	require.NoError(t, ps.InstallExecutionSchema(ctx, owner))
	module, err := buildProjectCenter(ctx, db, authDependencies, policy, chat, nil, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, chat.projectExecution)
	mounted := append(append([]httproute.Descriptor{}, routes...), ph.Routes(module.(projectModule).handler)...)
	var titleListing *titleToShopifyFixture
	if isTitleToShopifyFixture(t) {
		titleListing = newTitleToShopifyFixture(t, actor, owner, chat, authDependencies, policy)
		mounted = append(mounted, titleListing.routes()...)
	}
	server := httptest.NewServer(buildCurrentApplicationHTTPServer(mounted, authDependencies).Handler)
	t.Cleanup(server.Close)
	if isChatOwnIntakeFixture(t) {
		checkOwnIntakeHTTP(t, chat, server, titleListing)
		return
	}
	base := ph.Base + "/" + created.ID
	request := func(method, path, key string, revision uint64, body any, status int) []byte {
		t.Helper()
		var input string
		if body != nil {
			data, err := json.Marshal(body)
			require.NoError(t, err)
			input = string(data)
		}
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(input))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("X-Requested-Organization-ID", "B")
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if revision != 0 {
			req.Header.Set("If-Match", strconv.FormatUint(revision, 10))
		}
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, status, response.StatusCode, string(raw))
		return raw
	}
	read := func(status string) pc.View {
		t.Helper()
		var view pc.View
		require.NoError(t, json.Unmarshal(request("GET", base, "", 0, nil, 200), &view))
		require.NotNil(t, view.Execution)
		require.Equal(t, status, view.Execution.Status)
		return view
	}
	control := func(view pc.View, action, step string, stages []int, status int) pc.ExecutionReceipt {
		t.Helper()
		raw := request("POST", base+"/execution", uuid.NewString(), view.Revision, pc.ExecutionControl{Action: action,
			RoundID: view.Execution.RoundID, StepID: step, StageIndexes: stages}, status)
		var receipt pc.ExecutionReceipt
		if status == 200 {
			require.NoError(t, json.Unmarshal(raw, &receipt))
		}
		return receipt
	}
	before, planningBefore := calls.Load(), planningCalls.Load()
	ready := read(pc.StatusReady)
	control(ready, "evaluate", "", []int{0, 1}, 200)
	control(ready, "start", "", []int{0, 1}, 200)
	active := read(pc.StatusActive)
	require.Len(t, active.Execution.Steps, 2)
	first, second := active.Execution.Steps[0].ID, active.Execution.Steps[1].ID
	require.Equal(t, first, active.Execution.CurrentStepID)
	control(active, "open", second, nil, 409)
	control(active, "pause", "", nil, 200)
	paused := read(pc.StatusPaused)
	control(paused, "open", first, nil, 409)
	control(paused, "resume", "", nil, 200)
	chatLink := control(read(pc.StatusActive), "open", first, nil, 200).Href
	require.True(t, strings.HasPrefix(chatLink, "/workbench/ai/chat/"), chatLink)
	request("POST", base+"/execution", uuid.NewString(), read(pc.StatusActive).Revision,
		pc.ExecutionControl{Action: "edit", RoundID: active.Execution.RoundID, Edits: []pc.StepEdit{{ID: first,
			PlanStage: pc.PlanStage{Title: "整理商品描述", Description: "核对描述后采用"}}}}, 200)
	conditions := read(pc.StatusConfirmation)
	require.True(t, conditions.Execution.NeedsConfirmation)
	control(conditions, "open", first, nil, 409)
	control(conditions, "reconfirm", "", nil, 200)
	newLink := control(read(pc.StatusActive), "open", first, nil, 200).Href
	require.NotEqual(t, chatLink, newLink)
	require.Equal(t, before, calls.Load())
	require.Equal(t, planningBefore, planningCalls.Load())
	if strings.HasPrefix(t.Name(), "TestUnifiedSavedProductContentHTTP") {
		checkUnifiedSavedProductContentHTTP(t, actor, owner, chat, server, strings.TrimPrefix(newLink, "/workbench/ai/chat/"), selection, calls, planningCalls, titleListing)
		return
	}
	planner, _ := chat.service.Plan.(*workbenchPlanner)
	var route governed.QualifiedRoute
	if planner != nil {
		route, _ = planner.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan})
	}
	dynamic := route.ProjectSellingPointsReady && route.TextCapacity.Valid()
	estimated := dynamic && route.TextCapacity.UsesEstimate()
	if strings.HasPrefix(t.Name(), "TestBailianStrictSharedPlanningOutgrowsRetiredProfile") {
		path := workbenchChatBase + "/" + strings.TrimPrefix(newLink, "/workbench/ai/chat/")
		key := uuid.NewString()
		message := workbenchMessageBody{
			Content:       "Draft the saved garment title. " + strings.Repeat("Keep all verified SKU and fabric details. ", 57),
			TaskSelection: &selection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
		}
		var plan struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(request("POST", path+"/messages", key, 0, message, 200), &plan))
		require.NotEmpty(t, plan.ProposalID)
		require.EqualValues(t, before+1, calls.Load())
		command, err := chat.store.GetCommand(actor, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
		require.NoError(t, err)
		fact, err := chat.agent.config.Ledger.ReadModelInvocation(ctx, "B", command.PlannerInvocationID)
		require.NoError(t, err)
		require.Greater(t, fact.MaximumPromptTokens, int64(2400))
		require.EqualValues(t, 720, fact.MaximumCompletionTokens)
		var confirmed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", path+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString(), 0, nil, 200), &confirmed))
		require.True(t, confirmed.Task.CanReview, confirmed.Task.Reason)
		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+confirmed.Task.ID+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		require.EqualValues(t, before+2, calls.Load())
		return
	}
	if strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/project") {
		require.True(t, estimated)
		target := selection
		target.Parameters.Title, target.Parameters.Description, target.Parameters.SellingPoints = false, false, true
		message, err := json.Marshal(workbenchMessageBody{Content: "Draft two English selling points from all the saved bottle specifications.",
			TaskSelection: &target, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
		require.NoError(t, err)
		path := workbenchChatBase + "/" + strings.TrimPrefix(newLink, "/workbench/ai/chat/") + "/messages"
		key := uuid.NewString()
		ledger := snapshotOwnedChannelPointLedger(t, owner)
		before := calls.Load()
		code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, string(message))
		require.NoError(t, err)
		require.EqualValues(t, before, calls.Load(), "first provider send must be avoided; HTTP %d %s", code, raw)
		require.Equal(t, http.StatusRequestEntityTooLarge, code, string(raw))
		require.JSONEq(t, `{"code":"CONTENT_INPUT_TOO_LARGE","messageAccepted":false}`, string(raw))
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, owner))
		_, err = chat.store.GetCommand(actor, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
		require.Error(t, err)
		return
	}
	if dynamic && choose == nil && route.ProductPlanningReady {
		originalBase := base
		var copy pc.Receipt
		require.NoError(t, json.Unmarshal(request("POST", originalBase+"/copy", uuid.NewString(), read(pc.StatusActive).Revision, struct{}{}, 200), &copy))
		base = ph.Base + "/" + copy.ID
		control(read(pc.StatusReady), "start", "", []int{0}, 200)
		active := read(pc.StatusActive)
		link := control(active, "open", active.Execution.CurrentStepID, nil, 200).Href
		path := workbenchChatBase + "/" + strings.TrimPrefix(link, "/workbench/ai/chat/")
		title := selection
		title.Parameters.Title, title.Parameters.Description, title.Parameters.SellingPoints = true, false, false
		key := uuid.NewString()
		message := map[string]any{"content": "Plan an English title for the selected product in this step.", "taskSelection": title}
		beforeTitle := calls.Load()
		if estimated {
			request("POST", path+"/messages", key, 0, message, http.StatusConflict)
			require.Equal(t, beforeTitle, calls.Load())
		}
		message["budgetVersion"] = aicapability.AuthorizedTextBudgetVersion
		if estimated {
			preRead := chat.agent.bailianContentPreRead
			func() {
				chat.agent.bailianContentPreRead = nil
				defer func() { chat.agent.bailianContentPreRead = preRead }()
				rejected := request("POST", path+"/messages", uuid.NewString(), 0, message, http.StatusOK)
				require.Contains(t, string(rejected), string(aiworkbench.PlanningFailedBeforeDispatch))
				require.Equal(t, beforeTitle, calls.Load())
			}()
		}
		var result struct{ ProposalID string }
		raw := request("POST", path+"/messages", key, 0, message, 200)
		require.NoError(t, json.Unmarshal(raw, &result))
		require.NotEmpty(t, result.ProposalID, string(raw))
		checkSharedPlanningCommand(t, actor, chat, key, result.ProposalID, title, route.Profile.ModelID)
		scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		command, err := chat.store.GetCommand(actor, scope, key)
		require.NoError(t, err)
		planned, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
		require.NoError(t, err)
		require.Equal(t, route.TextCapacity, planned.Budget.Capacity)
		legacy := aicapability.TextProfileSnapshot{Profile: planned.Profile, TaskBudget: textTaskBudget(chat.agent.config.Limits, planned.Profile)}
		legacyCommand := command
		legacyCommand.ModelProfile, err = legacy.Encode()
		require.NoError(t, err)
		legacy, err = aicapability.DecodeTextProfileSnapshot(legacyCommand.ModelProfile)
		require.NoError(t, err)
		require.ErrorIs(t, chat.checkPlanningTaskContract(actor, legacyCommand, legacy), aiworkbench.ErrProposalStale)
		_, err = planner.Decide(actor, legacyCommand, nil)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		require.JSONEq(t, string(raw), string(request("POST", path+"/messages", key, 0, message, 200)))
		require.Equal(t, beforeTitle+1, calls.Load())

		proposal, err := chat.store.GetProposal(actor, scope, result.ProposalID)
		require.NoError(t, err)
		model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
		require.NoError(t, err)
		require.Equal(t, route.TextCapacity, model.Capacity)
		fact, err := chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, command.PlannerInvocationID)
		require.NoError(t, err)
		require.Positive(t, fact.TotalTokens)
		var task struct{ Task workbenchTaskView }
		confirm := path + "/proposals/" + result.ProposalID + "/confirm"
		setPlanProfile := func(snapshot []byte) {
			t.Helper()
			result := owner.Exec(`UPDATE ai_workbench.commands SET planner_model_profile = CAST(? AS jsonb)
				WHERE organization_id = ? AND actor_id = ? AND idempotency_key = ?`,
				string(snapshot), scope.OrganizationID, scope.ActorID, key)
			require.NoError(t, result.Error)
			require.EqualValues(t, 1, result.RowsAffected)
		}
		setPlanProfile(legacyCommand.ModelProfile)
		request("POST", confirm, uuid.NewString(), 0, nil, http.StatusConflict)
		require.Equal(t, beforeTitle+1, calls.Load())
		setPlanProfile(command.ModelProfile)
		confirmKey := uuid.NewString()
		raw = request("POST", confirm, confirmKey, 0, nil, 200)
		require.NoError(t, json.Unmarshal(raw, &task))
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, task.Task.State, task.Task.Reason)
		require.True(t, task.Task.CanReview)
		storedTask, err := chat.store.GetTask(actor, scope, task.Task.ID)
		require.NoError(t, err)
		projection, err := chat.taskProjectionReader().Read(actor, scope, storedTask)
		require.NoError(t, err)
		require.NotNil(t, projection.Run)
		require.Equal(t, chat.agent.config.Limits.Tokens-int64(fact.TotalTokens), projection.Run.State.Request.Limits.Tokens)
		if estimated {
			require.EqualValues(t, 1, projection.Run.State.Request.Limits.ModelCalls)
		}
		afterTitle := calls.Load()
		require.Greater(t, afterTitle, beforeTitle+1)
		var repeated struct {
			Task   workbenchTaskView
			Replay bool
		}
		require.NoError(t, json.Unmarshal(request("POST", confirm, confirmKey, 0, nil, 200), &repeated))
		require.True(t, repeated.Replay)
		require.Equal(t, task.Task, repeated.Task)
		require.Equal(t, afterTitle, calls.Load())
		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+task.Task.ID+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		base = originalBase
		before = calls.Load()
	}
	if choose != nil || dynamic {
		func() {
			originalBase := base
			defer func() {
				base = originalBase
				if choose != nil {
					choose(t, "first")
				}
			}()
			seller := selection
			seller.Parameters.Title, seller.Parameters.Description, seller.Parameters.SellingPoints = false, false, true
			workbenchScope := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
			models := []string{"first"}
			if choose != nil || estimated {
				models = append(models, "second")
			}
			for index, model := range models {
				count := index + 1
				if choose != nil {
					choose(t, model)
				}
				var project pc.Receipt
				require.NoError(t, json.Unmarshal(request("POST", originalBase+"/copy", uuid.NewString(), read(pc.StatusActive).Revision, struct{}{}, 200), &project))
				base = ph.Base + "/" + project.ID
				stages := []int{0}
				if dynamic {
					stages = append(stages, 1)
				}
				control(read(pc.StatusReady), "start", "", stages, 200)
				current := read(pc.StatusActive)
				if dynamic {
					// Adopt the first step's title so the selling-point step must
					// consume the new canonical product version from the project.
					title := selection
					title.Parameters.Title, title.Parameters.Description, title.Parameters.SellingPoints = true, false, false
					firstLink := control(current, "open", current.Execution.CurrentStepID, nil, 200).Href
					firstPath := workbenchChatBase + "/" + strings.TrimPrefix(firstLink, "/workbench/ai/chat/")
					var planned struct{ ProposalID string }
					require.NoError(t, json.Unmarshal(request("POST", firstPath+"/messages", uuid.NewString(), 0,
						map[string]any{"content": "Prepare a title from saved facts", "taskSelection": title, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}, 200), &planned))
					require.NotEmpty(t, planned.ProposalID)
					var firstTask struct{ Task workbenchTaskView }
					require.NoError(t, json.Unmarshal(request("POST", firstPath+"/proposals/"+planned.ProposalID+"/confirm",
						uuid.NewString(), 0, nil, 200), &firstTask))
					require.Equal(t, aiworkbench.TaskWaitingConfirmation, firstTask.Task.State, firstTask.Task.Reason)
					require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+firstTask.Task.ID+"/review", uuid.NewString(),
						0, nil, 200), &firstTask))
					review := titleCall(t, server, "GET", titleBasePath+"/"+firstTask.Task.ReviewID, "admin", "B", "", "", 200)
					accepted := titleDecision(t, server, review, "accept", "admin", "", 200)
					applied := titleApply(t, server, accepted, uuid.NewString(), 200)
					require.NotNil(t, applied.Receipt)
					seller.Subject.CatalogVersion = strconv.FormatUint(applied.Receipt.ProductVersion, 10)
					seller.Subject.PublicationID = applied.Receipt.PublicationID
					if estimated {
						selection.Subject = seller.Subject
					}
					current = read(pc.StatusActive)
					require.Equal(t, 1, current.Execution.Completed)
				}
				link := control(current, "open", current.Execution.CurrentStepID, nil, 200).Href
				chatPath := workbenchChatBase + "/" + strings.TrimPrefix(link, "/workbench/ai/chat/")
				requirements := "Draft " + strconv.Itoa(count) + " English selling points from saved facts"
				if estimated && count == 2 {
					requirements = fixtureLongSellingPointsRequirements
					require.Greater(t, len(requirements), 512)
				}
				message := map[string]any{"content": requirements, "taskSelection": seller}
				beforePlan := calls.Load()
				key := uuid.NewString()
				if estimated {
					request("POST", chatPath+"/messages", key, 0, message, 409)
					require.Equal(t, beforePlan, calls.Load(), "displaying an estimate must not call the provider")
					_, err := chat.store.GetCommand(actor, workbenchScope, key)
					require.Error(t, err)

				}
				message["budgetVersion"] = aicapability.AuthorizedTextBudgetVersion
				raw := request("POST", chatPath+"/messages", key, 0, message, 200)
				var proposal struct {
					ProposalID string
					Proposal   workbenchProposalCard
				}
				require.NoError(t, json.Unmarshal(raw, &proposal))
				require.NotEmpty(t, proposal.ProposalID, "requested count %d, response %s", count, raw)
				require.Contains(t, string(raw), `"sellingPointsCount":`+strconv.Itoa(count))
				command, err := chat.store.GetCommand(actor, workbenchScope, key)
				require.NoError(t, err)
				planningSnapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
				require.NoError(t, err)
				planning := planningSnapshot.Profile
				require.Equal(t, aicapability.OperationAIWorkbenchChatPlan, planning.ProjectSellingPointsOperation())
				require.Equal(t, aicapability.ProjectSellingPointsBriefPlanPromptVersion, planning.PromptVersion)
				frozen, err := chat.store.GetProposal(actor, workbenchScope, proposal.ProposalID)
				require.NoError(t, err)
				require.Equal(t, count, frozen.ContentSelection.SellingPointsCount)
				require.Equal(t, "生成商品卖点", frozen.GoalSummary)
				require.Equal(t, []string{requirements}, proposal.Proposal.UserRequirements)
				require.Equal(t, seller.Subject.PublicationID, frozen.PublicationID)
				executionSnapshot, err := aicapability.DecodeTextProfileSnapshot(frozen.ExecutionModelProfile)
				require.NoError(t, err)
				execution := executionSnapshot.Profile
				require.Equal(t, aicapability.OperationProductContentDecision, execution.ProjectSellingPointsOperation())
				require.Equal(t, aicapability.ProjectSellingPointsContentPromptVersion, execution.PromptVersion)
				require.Equal(t, planning.ModelID, execution.ModelID)
				if dynamic {
					require.Equal(t, route.TextCapacity, planningSnapshot.Budget.Capacity)
					require.Equal(t, route.TextCapacity, executionSnapshot.Capacity)
				}
				if dynamic && !estimated {
					usage, err := chat.agent.config.Ledger.ReadModelInvocation(actor, workbenchScope.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					require.True(t, usage.UsageKnown)
					require.Positive(t, usage.TotalTokens)
					remaining, err := chat.agent.generationLimitsAfterPlanning(actor, command, planningSnapshot)
					require.NoError(t, err)
					require.Equal(t, chat.agent.config.Limits.Tokens-int64(usage.TotalTokens), remaining.Tokens)
					require.Equal(t, chat.agent.config.Limits.CostMicros-usage.EstimatedCostMicros, remaining.CostMicros)
					require.Equal(t, chat.agent.config.Limits.ModelCalls-1, remaining.ModelCalls)
				}
				require.Equal(t, beforePlan+1, calls.Load())
				confirm := chatPath + "/proposals/" + proposal.ProposalID + "/confirm"
				confirmKey := uuid.NewString()

				if dynamic && !estimated {
					original := chat.agent.config.Limits
					chat.agent.config.Limits.ModelCalls = 1
					request("POST", confirm, confirmKey, 0, nil, 409)
					chat.agent.config.Limits = original
					require.Equal(t, beforePlan+1, calls.Load(), "spent planning allowance must stop generation")

					reservation, err := chat.agent.points.InspectModelInvocationReservation(actor, workbenchScope.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					update := func(state string) {
						result := owner.Exec(`UPDATE saas_organization_resource_reservations SET state = ?
							WHERE organization_id = ? AND reservation_id = ?`, state, workbenchScope.OrganizationID, reservation.ReservationID)
						require.NoError(t, result.Error)
						require.EqualValues(t, 1, result.RowsAffected)
					}
					update("reconciliation_required")
					request("POST", confirm, confirmKey, 0, nil, 503)
					require.Equal(t, beforePlan+1, calls.Load(), "unsettled planning cannot open a generation allowance")
					update(reservation.State)
				}
				if estimated {
					retired := planningSnapshot
					retired.Profile.PromptVersion = "project-selling-points-plan-context-v3"
					retired.Profile.OutputSchemaVersion = "project-selling-points-plan-decision-v3"
					oldProfile, err := retired.Encode()
					require.NoError(t, err)
					setPlanProfile := func(snapshot []byte) {
						t.Helper()
						result := owner.Exec(`UPDATE ai_workbench.commands SET planner_model_profile = CAST(? AS jsonb)
							WHERE organization_id = ? AND actor_id = ? AND idempotency_key = ?`,
							string(snapshot), workbenchScope.OrganizationID, workbenchScope.ActorID, key)
						require.NoError(t, result.Error)
						require.EqualValues(t, 1, result.RowsAffected)
					}
					setPlanProfile(oldProfile)
					priorRequest := agent.Request{WorkbenchContextRef: frozen.WorkbenchContextRef}
					require.ErrorIs(t, chat.checkTaskBudgetStart(actor, workbenchScope, priorRequest, true), aiworkbench.ErrProposalStale)
					require.ErrorIs(t, chat.checkTaskBudgetStart(actor, workbenchScope, priorRequest, false), errRetiredSellingPointsPlan)
					request("POST", confirm, uuid.NewString(), 0, nil, 409)
					require.Equal(t, beforePlan+1, calls.Load(), "retired plans must not generate")
					setPlanProfile(command.ModelProfile)

				}
				if estimated {
					// Confirm after the real Resource availability has moved in both directions.
					// The mock transport still requires the originally quoted output on each call.
					delta := int64(500_000)
					if count == 2 {
						delta = -delta
					}
					updateAvailable := func(delta int64) {
						t.Helper()
						require.NoError(t, owner.Exec(`UPDATE saas_organization_resource_buckets SET available=available+?
							WHERE organization_id=? AND resource_type='ai_point'`, delta, workbenchScope.OrganizationID).Error)
						require.NoError(t, owner.Exec(`UPDATE saas_member_ai_point_limits SET monthly_limit=monthly_limit+?
							WHERE organization_id=? AND member_id=?`, delta, workbenchScope.OrganizationID, command.MemberID).Error)
					}
					updateAvailable(delta)
					defer updateAvailable(-delta)
					identity := agent.ExecutionIdentity{OrganizationID: workbenchScope.OrganizationID, ActorID: workbenchScope.ActorID, MemberID: command.MemberID}
					currentPoints, err := chat.agent.availableAgentModelPoints(actor, identity)
					require.NoError(t, err)
					require.Equal(t, executionSnapshot.FrozenExecutionBudget.PointsRemaining+delta, currentPoints)
				}
				var task struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(request("POST", confirm, confirmKey, 0, nil, 200), &task))
				require.Equal(t, aiworkbench.TaskWaitingConfirmation, task.Task.State, task.Task.Reason)
				require.Equal(t, &seller, task.Task.TaskSelection)
				require.Equal(t, beforePlan+2, calls.Load())
				storedTask, err := chat.store.GetTask(actor, workbenchScope, task.Task.ID)
				require.NoError(t, err)
				run, err := chat.taskProjectionReader().Read(actor, workbenchScope, storedTask)
				require.NoError(t, err)
				require.NotNil(t, run.Run)
				if estimated {
					scope := agent.Scope{OrganizationID: workbenchScope.OrganizationID, ActorID: workbenchScope.ActorID}
					model, err := chat.agent.configuration.LoadSnapshot(actor, scope, run.Run.State.Request.ConfigurationSnapshotRef)
					require.NoError(t, err)
					require.Equal(t, executionSnapshot.FrozenExecutionBudget, model.FrozenTextBudget)
				}
				require.Equal(t, frozen.ContentSelection, run.Run.State.Request.ContentSelection)
				require.True(t, run.Run.State.Request.ManualReviewOnly)
				require.Equal(t, agent.RuntimeADKV2, run.Run.State.Request.RuntimeVersion)
				require.EqualValues(t, 1, run.Run.State.Usage.ModelCalls)
				if estimated && index == 0 {
					t.Run("reconcile expired retired run", func(t *testing.T) {
						testRetiredWorkbenchRunReconciliation(t, actor, owner, server, chat, storedTask, *run.Run)
					})
					require.Equal(t, beforePlan+2, calls.Load())
				}
				var sourceIDs []string
				for _, observation := range run.Run.State.History {
					if observation.Tool != canonicalinspect.Definition().Ref {
						continue
					}
					var audited canonicalinspect.Output
					require.NoError(t, json.Unmarshal(observation.Output, &audited))
					require.Len(t, audited.Snapshot.Sources, 1)
					sourceIDs = append(sourceIDs, audited.Snapshot.Sources[0].Detail)
				}
				require.Len(t, sourceIDs, 1)
				require.Len(t, run.Run.State.Candidate.Changes, 1)
				require.Equal(t, sourceIDs, run.Run.State.Candidate.Changes[0].EvidenceIDs)
				var reviewed struct{ Task workbenchTaskView }
				taskPath := workbenchTaskBase + "/" + task.Task.ID
				require.NoError(t, json.Unmarshal(request("POST", taskPath+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
				review := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
				require.Equal(t, "pending", review.State)
				require.NotNil(t, review.Content)
				require.Len(t, review.Content.After, 1)
				var points []string
				require.NoError(t, json.Unmarshal([]byte(review.Content.After[0].Value), &points))
				require.Len(t, points, count)
				if estimated {
					require.Equal(t, []string{fixtureSellingPointCapacity, fixtureSellingPointMaterial}[:count], points)
				}
				require.Zero(t, review.Content.Selection.SellingPointsCount)
				base = originalBase
			}
			if estimated {
				var project pc.Receipt
				require.NoError(t, json.Unmarshal(request("POST", originalBase+"/copy", uuid.NewString(), read(pc.StatusActive).Revision, struct{}{}, 200), &project))
				base = ph.Base + "/" + project.ID
				control(read(pc.StatusReady), "start", "", []int{0}, 200)
				current := read(pc.StatusActive)
				link := control(current, "open", current.Execution.CurrentStepID, nil, 200).Href
				chatPath := workbenchChatBase + "/" + strings.TrimPrefix(link, "/workbench/ai/chat/")
				clarifyKey := uuid.NewString()
				clarifyMessage := map[string]any{"content": "Ask how many project selling points", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
				beforeClarify := calls.Load()
				response := request("POST", chatPath+"/messages", clarifyKey, 0, clarifyMessage, 200)
				var clarification struct{ ProposalID string }
				require.NoError(t, json.Unmarshal(response, &clarification))
				require.Empty(t, clarification.ProposalID)
				require.Equal(t, beforeClarify+1, calls.Load())
				history := request("GET", chatPath, "", 0, nil, 200)
				require.Contains(t, string(history), "Would you like one or two selling points?")

				failedPlanKey := uuid.NewString()
				failedPlanMessage := map[string]any{"content": "Fixture retired planning failure", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
				failedPlan := request("POST", chatPath+"/messages", failedPlanKey, 0, failedPlanMessage, 200)
				require.Contains(t, string(failedPlan), string(aiworkbench.PlanningInvalidOutput))
				command, err := chat.store.GetCommand(actor, workbenchScope, failedPlanKey)
				require.NoError(t, err)
				snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
				require.NoError(t, err)
				known := chat.planningFailureFeedback(actor, workbenchScope, command)
				require.NotNil(t, known)
				require.Equal(t, "charged", known.PointsStatus)
				require.NotEmpty(t, known.Micropoints)
				snapshot.Profile.PromptVersion = "project-selling-points-plan-context-v3"
				snapshot.Profile.OutputSchemaVersion = "project-selling-points-plan-decision-v3"
				command.ModelProfile, err = snapshot.Encode()
				require.NoError(t, err)
				priorCalls := calls.Load()
				require.Equal(t, known, chat.planningFailureFeedback(actor, workbenchScope, command))
				require.Equal(t, priorCalls, calls.Load())
				key := uuid.NewString()
				message := map[string]any{"content": "Fixture execution limit anomaly", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
				var planned struct{ ProposalID string }
				require.NoError(t, json.Unmarshal(request("POST", chatPath+"/messages", key, 0, message, 200), &planned))
				require.NotEmpty(t, planned.ProposalID)
				confirm := chatPath + "/proposals/" + planned.ProposalID + "/confirm"
				confirmationKey := uuid.NewString()

				beforeSend := calls.Load()
				var failed struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(request("POST", confirm, confirmationKey, 0, nil, 200), &failed))
				require.Equal(t, beforeSend+1, calls.Load())
				require.Equal(t, aiworkbench.TaskError, failed.Task.State)
				require.False(t, failed.Task.CanReview)
				stored, err := chat.store.GetTask(actor, workbenchScope, failed.Task.ID)
				require.NoError(t, err)
				projection, err := chat.taskProjectionReader().Read(actor, workbenchScope, stored)
				require.NoError(t, err)
				require.NotNil(t, projection.Run)
				state := projection.Run.State
				require.Empty(t, state.PendingInvocationID)
				require.EqualValues(t, route.TextCapacity.OutputTokens+181, state.Usage.Tokens)
				last := state.History[len(state.History)-1]
				fact, err := chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, last.InvocationID)
				require.NoError(t, err)
				require.Equal(t, aicapability.TextEstimatedUsageExceededCode, fact.ErrorCode)
				require.NoError(t, chat.agent.points.ConfirmModelInvocationSettlement(actor, scope.OrganizationID, fact.InvocationID, state.RunID))
				var tripped bool
				require.NoError(t, owner.Raw("SELECT tripped FROM saas_model_text_risk_controls WHERE id='responses-estimated-text'").Scan(&tripped).Error)
				require.True(t, tripped)
			}
			if dynamic && !estimated && choose == nil {
				var project pc.Receipt
				require.NoError(t, json.Unmarshal(request("POST", originalBase+"/copy", uuid.NewString(), read(pc.StatusActive).Revision, struct{}{}, 200), &project))
				base = ph.Base + "/" + project.ID
				control(read(pc.StatusReady), "start", "", []int{0}, 200)
				current := read(pc.StatusActive)
				link := control(current, "open", current.Execution.CurrentStepID, nil, 200).Href
				chatPath := workbenchChatBase + "/" + strings.TrimPrefix(link, "/workbench/ai/chat/")
				key := uuid.NewString()
				message := map[string]any{"content": "Fixture retired fixed-price resume", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
				var plan struct{ ProposalID string }
				require.NoError(t, json.Unmarshal(request("POST", chatPath+"/messages", key, 0, message, 200), &plan))
				require.NotEmpty(t, plan.ProposalID)
				var task struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(request("POST", chatPath+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString(), 0, nil, 200), &task))
				require.Equal(t, agent.Interrupted, task.Task.AgentPhase)
				require.True(t, task.Task.CanResume, "%+v", task.Task)
				result := owner.Exec(`UPDATE ai_workbench.commands
					SET planner_model_profile = jsonb_set(jsonb_set(planner_model_profile,
						'{Profile,PromptVersion}', to_jsonb(CAST(? AS text))),
						'{Profile,OutputSchemaVersion}', to_jsonb(CAST(? AS text)))
					WHERE organization_id = ? AND actor_id = ? AND idempotency_key = ?`,
					"project-selling-points-plan-context-v3", "project-selling-points-plan-decision-v3",
					workbenchScope.OrganizationID, workbenchScope.ActorID, key)
				require.NoError(t, result.Error)
				require.EqualValues(t, 1, result.RowsAffected)
				taskPath := workbenchTaskBase + "/" + task.Task.ID
				require.NoError(t, json.Unmarshal(request("GET", taskPath, "", 0, nil, 200), &task))
				require.False(t, task.Task.CanResume)
				require.Equal(t, "PLANNING_FORMAT_RETIRED", task.Task.Reason)
				selectTitleProfile := chat.agent.selectTitleProfile
				chat.agent.selectTitleProfile = nil
				unavailableModel := request("GET", taskPath, "", 0, nil, 200)
				chat.agent.selectTitleProfile = selectTitleProfile
				require.NoError(t, json.Unmarshal(unavailableModel, &task))
				require.False(t, task.Task.CanResume)
				require.Equal(t, "PLANNING_FORMAT_RETIRED", task.Task.Reason)
				beforeResume := calls.Load()
				ledgerBeforeResume := snapshotOwnedChannelPointLedger(t, owner)
				resume := map[string]string{"revision": task.Task.AgentRevision, "feedback": "Use the recorded capacity."}
				resumeKey := uuid.NewString()
				rejected := request("POST", taskPath+"/resume", resumeKey, 0, resume, 409)
				replay := request("POST", taskPath+"/resume", resumeKey, 0, resume, 409)
				require.JSONEq(t, string(rejected), string(replay))
				require.Equal(t, beforeResume, calls.Load(), "retired fixed-price work must not send when resumed")
				require.Equal(t, ledgerBeforeResume, snapshotOwnedChannelPointLedger(t, owner))
				base = originalBase
			}
			if choose == nil {
				return
			}
			chatPath := workbenchChatBase + "/" + strings.TrimPrefix(newLink, "/workbench/ai/chat/")
			key := uuid.NewString()
			message := map[string]any{"content": "Draft two selling points from saved facts", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
			var awaiting struct{ ProposalID string }
			require.NoError(t, json.Unmarshal(request("POST", chatPath+"/messages", key, 0, message, 200), &awaiting))
			require.NotEmpty(t, awaiting.ProposalID)

			var recentProject pc.Receipt
			require.NoError(t, json.Unmarshal(request("POST", originalBase+"/copy", uuid.NewString(), read(pc.StatusActive).Revision, struct{}{}, 200), &recentProject))
			base = ph.Base + "/" + recentProject.ID
			control(read(pc.StatusReady), "start", "", []int{0}, 200)
			current := read(pc.StatusActive)
			link := control(current, "open", current.Execution.CurrentStepID, nil, 200).Href
			base = originalBase
			recentConversation := strings.TrimPrefix(link, "/workbench/ai/chat/")
			recentMessagePath := workbenchChatBase + "/" + recentConversation + "/messages"
			seedKey := uuid.NewString()
			request("POST", recentMessagePath, seedKey, 0, message, 200)
			seed, err := chat.store.GetCommand(actor, workbenchScope, seedKey)
			require.NoError(t, err)
			seedTurn := func(user, assistant string) {
				t.Helper()
				key := uuid.NewString()
				_, _, err := chat.store.AppendUser(actor, workbenchScope, recentConversation, key,
					aiworkbench.MessageInput{Content: user, TaskSelection: &seller}, func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
						return aiworkbench.PreparedPlan{FrozenScope: seed.FrozenScope, MemberID: seed.MemberID,
							InputHash: seed.InputHash, ModelProfile: seed.ModelProfile, Deadline: time.Now().Add(time.Minute)}, nil
					})
				require.NoError(t, err)
				_, _, err = chat.store.CompletePlan(actor, workbenchScope, key,
					aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: assistant})
				require.NoError(t, err)
			}
			for range 3 {
				seedTurn("Earlier product discussion", strings.Repeat("既有说明", 1000))
			}
			seedTurn("仅使用已核对的资料", "已确认范围")

			unknownKey := uuid.NewString()
			unknownMessage := map[string]any{"content": "Simulate lost usage for the project selling points", "taskSelection": seller, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
			beforeUnknown := calls.Load()
			beforeRecentLedger := snapshotOwnedChannelPointLedger(t, owner)
			readOffer := func() aiworkbench.ProductHistoryRange {
				t.Helper()
				var rejected struct {
					Code                 string
					MessageAccepted      *bool
					RecentProductHistory aiworkbench.ProductHistoryRange
				}
				raw := request("POST", recentMessagePath, uuid.NewString(), 0, unknownMessage, http.StatusRequestEntityTooLarge)
				require.NoError(t, json.Unmarshal(raw, &rejected))
				require.Equal(t, "PRODUCT_RECENT_HISTORY_AVAILABLE", rejected.Code, string(raw))
				require.NotNil(t, rejected.MessageAccepted)
				require.False(t, *rejected.MessageAccepted)
				require.True(t, rejected.RecentProductHistory.Valid())
				return rejected.RecentProductHistory
			}
			oldWindow := readOffer()
			seedTurn("请继续核对容量", "已确认产品")
			unknownMessage["recentProductHistory"] = oldWindow
			request("POST", recentMessagePath, uuid.NewString(), 0, unknownMessage, http.StatusConflict)
			require.Equal(t, beforeUnknown, calls.Load())
			require.Equal(t, beforeRecentLedger, snapshotOwnedChannelPointLedger(t, owner))
			delete(unknownMessage, "recentProductHistory")
			frozenWindow := readOffer()
			unknownMessage["recentProductHistory"] = frozenWindow
			require.JSONEq(t, `{"state":null}`, string(request("POST", recentMessagePath+"/receipt", unknownKey, 0, unknownMessage, 200)))
			require.Equal(t, beforeUnknown, calls.Load())
			require.Equal(t, beforeRecentLedger, snapshotOwnedChannelPointLedger(t, owner))
			var accepted struct{ State aiworkbench.PlanningState }
			require.NoError(t, json.Unmarshal(request("POST", recentMessagePath, unknownKey, 0, unknownMessage, http.StatusAccepted), &accepted))
			require.Equal(t, beforeUnknown+1, calls.Load())
			command, err := chat.store.GetCommand(actor, workbenchScope, unknownKey)
			require.NoError(t, err)
			// Missing usage does not immediately finalize the planning command.
			// It remains ready during the original result recovery window.
			require.Equal(t, aiworkbench.PlanningReadyToDispatch, command.State)
			require.Equal(t, command.State, accepted.State)
			require.True(t, command.WorkScope.ProductTaskContext)
			require.Equal(t, frozenWindow.Start, command.WorkScope.HistoryStartSequence)
			require.Equal(t, frozenWindow.End, command.SourceSequence)
			ledger := chat.agent.config.Ledger
			pending, err := ledger.ReadModelInvocation(actor, workbenchScope.OrganizationID, command.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, aicapability.InvocationDispatched, pending.Outcome)
			require.False(t, pending.UsageKnown)
			pointLedger := snapshotOwnedChannelPointLedger(t, owner)
			receipt := request("POST", recentMessagePath+"/receipt", unknownKey, 0, unknownMessage, 200)
			require.JSONEq(t, `{"state":"READY_TO_DISPATCH"}`, string(receipt))
			unknownMessage["recentProductHistory"] = oldWindow
			request("POST", recentMessagePath+"/receipt", unknownKey, 0, unknownMessage, 409)
			unknownMessage["recentProductHistory"] = frozenWindow
			require.Equal(t, beforeUnknown+1, calls.Load())
			afterRead, err := chat.store.GetCommand(actor, workbenchScope, unknownKey)
			require.NoError(t, err)
			require.Equal(t, command.State, afterRead.State)
			require.Equal(t, command.PlannerInvocationID, afterRead.PlannerInvocationID)
			require.Equal(t, pointLedger, snapshotOwnedChannelPointLedger(t, owner))
			choose(t, "first")
			request("POST", recentMessagePath, unknownKey, 0, unknownMessage, http.StatusAccepted)
			require.Equal(t, beforeUnknown+1, calls.Load())
			retained, err := ledger.ReadModelInvocation(actor, workbenchScope.OrganizationID, command.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, pending, retained)
			require.Equal(t, pointLedger, snapshotOwnedChannelPointLedger(t, owner))

			choose(t, "second")
			choose(t, "withdraw second selling points")
			rejected := request("POST", chatPath+"/messages", uuid.NewString(), 0, message, 200)
			require.Contains(t, string(rejected), string(aiworkbench.PlanningFailedBeforeDispatch))
			request("POST", chatPath+"/proposals/"+awaiting.ProposalID+"/confirm", uuid.NewString(), 0, nil, 409)
			require.Equal(t, beforeUnknown+1, calls.Load())

			resolver := planner.routes
			operation := aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan}
			currentRoute, err := resolver.Resolve(ctx, operation)
			require.NoError(t, err)
			require.True(t, currentRoute.ProductPlanningReady)
			require.True(t, currentRoute.ProjectSellingPointsPublished)
			require.False(t, currentRoute.ProjectSellingPointsReady)
			operation.Profile = aicapability.ModelProfile{PromptVersion: aicapability.ProjectSellingPointsBriefPlanPromptVersion, OutputSchemaVersion: aicapability.ProjectSellingPointsPlanSchemaVersion}
			_, err = resolver.Resolve(ctx, operation)
			require.ErrorIs(t, err, governed.ErrNotDispatched)
		}()
		if estimated {
			return
		}
		if dynamic && choose == nil {
			return
		}
		before = calls.Load()
	}
	if route.ProductPlanningReady {
		selection.Parameters.Title, selection.Parameters.Description, selection.Parameters.SellingPoints = true, false, false
		chatID := strings.TrimPrefix(newLink, "/workbench/ai/chat/")
		msgPath := workbenchChatBase + "/" + chatID + "/messages"
		message := map[string]any{"content": "Plan an English title for the selected product in this step.", "taskSelection": selection}
		key := uuid.NewString()
		var plan struct{ ProposalID string }
		raw := request("POST", msgPath, key, 0, message, 200)
		require.NoError(t, json.Unmarshal(raw, &plan))
		require.NotEmpty(t, plan.ProposalID, string(raw))
		checkSharedPlanningCommand(t, actor, chat, key, plan.ProposalID, selection, route.Profile.ModelID)
		require.Equal(t, before+1, calls.Load())
		require.JSONEq(t, string(raw), string(request("POST", msgPath, key, 0, message, 200)))
		require.Equal(t, before+1, calls.Load())
		var task struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase+"/"+chatID+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString(), 0, nil, 200), &task))
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, task.Task.State, task.Task.Reason)
		require.Equal(t, "HUMAN_REVIEW_REQUIRED", task.Task.Reason)
		require.True(t, task.Task.CanReview)
		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+task.Task.ID+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		return
	}
	if structuredPlanningOnly {
		selection.Parameters.Title, selection.Parameters.Description, selection.Parameters.SellingPoints = true, false, false
		chatID := strings.TrimPrefix(newLink, "/workbench/ai/chat/")
		msgPath := workbenchChatBase + "/" + chatID + "/messages"
		message := map[string]any{"content": "请为已选商品规划一条英文标题", "taskSelection": selection}
		var result struct{ State, ProposalID string }
		limitedKey := uuid.NewString()
		limited := request("POST", msgPath, limitedKey, 0, message, 200)
		require.NoError(t, json.Unmarshal(limited, &result))
		require.Equal(t, string(aiworkbench.PlanningInvalidOutput), result.State)
		require.Empty(t, result.ProposalID)
		require.Contains(t, string(limited), `"reason":"output_limit"`)
		require.Contains(t, string(limited), `"pointsStatus":"charged"`)
		pendingPlan, err := chat.store.GetCommand(actor, aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, limitedKey)
		require.NoError(t, err)
		pendingPlan.State = aiworkbench.PlanningUnknown
		planFeedback := chat.planningFailureFeedback(actor, pendingPlan.Scope, pendingPlan)
		require.NotNil(t, planFeedback)
		require.Equal(t, "outcome_pending", planFeedback.Reason)
		require.Equal(t, "charged", planFeedback.PointsStatus)
		require.JSONEq(t, string(limited), string(request("POST", msgPath, limitedKey, 0, message, 200)))
		require.Equal(t, before+1, calls.Load())
		message["content"] = "先讨论这件商品"
		require.NoError(t, json.Unmarshal(request("POST", msgPath, uuid.NewString(), 0, message, 200), &result))
		require.Equal(t, "COMPLETE", result.State)
		require.Empty(t, result.ProposalID)
		message["content"] = "只写英文标题，供我审核"
		key := uuid.NewString()
		raw := request("POST", msgPath, key, 0, message, 200)
		require.NoError(t, json.Unmarshal(raw, &result))
		require.NotEmpty(t, result.ProposalID)
		workbenchScope := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
		command, err := chat.store.GetCommand(actor, workbenchScope, key)
		require.NoError(t, err)
		snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
		require.NoError(t, err)
		require.Equal(t, aicapability.BailianBriefProjectStepPolicy, snapshot.Profile.AdapterPolicyVersion)
		proposal, err := chat.store.GetProposal(actor, workbenchScope, result.ProposalID)
		require.NoError(t, err)
		require.Equal(t, selection.Parameters, proposal.ContentSelection)
		require.Equal(t, before+3, calls.Load())
		replayed := request("POST", msgPath, key, 0, message, 200)
		require.Contains(t, string(replayed), result.ProposalID)
		require.Equal(t, before+3, calls.Load())
		message["useRecentProjectHistory"] = true
		require.JSONEq(t, `{"code":"PROPOSAL_STALE","messageAccepted":false}`,
			string(request("POST", msgPath, uuid.NewString(), 0, message, 409)))
		delete(message, "useRecentProjectHistory")
		control(read(pc.StatusActive), "pause", "", nil, 200)
		rejected := request("POST", msgPath, uuid.NewString(), 0, message, 409)
		require.JSONEq(t, `{"code":"PROJECT_STEP_NOT_AVAILABLE","messageAccepted":false}`, string(rejected))
		require.Equal(t, before+3, calls.Load())
		control(read(pc.StatusPaused), "resume", "", nil, 200)
		taskDetails := func(method, path, key string, status int) workbenchTaskView {
			t.Helper()
			raw := request(method, path, key, 0, nil, status)
			var output struct{ Task workbenchTaskView }
			if status == 200 {
				require.NoError(t, json.Unmarshal(raw, &output))
				require.NotEmpty(t, output.Task.ID)
			}
			return output.Task
		}
		titlePath := workbenchChatBase + "/" + chatID + "/proposals/" + result.ProposalID + "/confirm"
		titleTask := taskDetails("POST", titlePath, uuid.NewString(), 200)
		titleStored, err := chat.store.GetTask(actor, workbenchScope, titleTask.ID)
		require.NoError(t, err)
		var titleRequest agent.Request
		require.NoError(t, json.Unmarshal(titleStored.ExecutionRequest, &titleRequest))
		require.Equal(t, agent.RuntimeADKV2, titleRequest.RuntimeVersion)
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, titleTask.State, titleTask.Reason)
		reviewed := taskDetails("POST", workbenchTaskBase+"/"+titleTask.ID+"/review", uuid.NewString(), 200)
		title := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.ReviewID, "admin", "B", "", "", 200)
		title = titleDecision(t, server, title, "accept", "admin", "", 200)
		title = titleApply(t, server, title, uuid.NewString(), 200)
		require.NotNil(t, title.Receipt)
		selection.Subject.CatalogVersion = strconv.FormatUint(title.Receipt.ProductVersion, 10)
		selection.Subject.PublicationID = title.Receipt.PublicationID
		selection.Parameters.Title, selection.Parameters.SellingPoints = false, true

		planSelling := func(link, key string, body map[string]any) string {
			t.Helper()
			chatID := strings.TrimPrefix(link, "/workbench/ai/chat/")
			msgPath := workbenchChatBase + "/" + chatID + "/messages"
			var plan struct{ ProposalID string }
			raw := request("POST", msgPath, key, 0, body, 200)
			require.NoError(t, json.Unmarshal(raw, &plan))
			require.NotEmpty(t, plan.ProposalID, string(raw))
			proposal, err := chat.store.GetProposal(actor, workbenchScope, plan.ProposalID)
			require.NoError(t, err)
			var profile aicapability.ModelProfile
			require.NoError(t, json.Unmarshal(proposal.ExecutionModelProfile, &profile))
			count := 0
			switch body["content"] {
			case "生成一条英文卖点供审核":
				count = 1
			case "确认使用近期对话生成两条英文卖点", "重新生成两条英文卖点供审核":
				count = 2
			}
			expectedPrompt := agentconfig.BailianProjectSellingPointsPromptForCount(count)
			if count == 2 {
				expectedPrompt = agentconfig.BailianProjectTwoSingleSourceSellingPointsPromptVersion
			}
			require.Equal(t, expectedPrompt, profile.PromptVersion)
			require.Equal(t, agentconfig.BailianProjectSellingPointsPolicyForPrompt(profile.PromptVersion), profile.AdapterPolicyVersion)
			if count != 0 {
				require.Contains(t, string(raw), `"sellingPointsCount":`+strconv.Itoa(count))
			} else {
				require.NotContains(t, string(raw), `"sellingPointsCount"`)
			}
			require.EqualValues(t, 8000, profile.MaximumPromptTokens)
			require.EqualValues(t, 500, profile.MaximumCompletionTokens)
			return workbenchChatBase + "/" + chatID + "/proposals/" + plan.ProposalID + "/confirm"
		}
		next := read(pc.StatusActive)
		require.Equal(t, second, next.Execution.CurrentStepID)
		require.Equal(t, 1, next.Execution.Completed)
		originalLink := control(next, "open", second, nil, 200).Href
		require.Len(t, oversized, 2)
		sellingConversation := strings.TrimPrefix(originalLink, "/workbench/ai/chat/")
		messagePath := workbenchChatBase + "/" + sellingConversation + "/messages"
		beforeEstimates := calls.Load()
		ledgerBeforeEstimates := snapshotOwnedChannelPointLedger(t, owner)
		preflightKey := uuid.NewString()
		largeMessage := map[string]any{"content": "生成英文卖点供审核", "taskSelection": oversized[0], "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
		for range 2 {
			rejected := request("POST", messagePath, preflightKey, 0, largeMessage, 413)
			require.JSONEq(t, `{"code":"CONTENT_INPUT_TOO_LARGE","messageAccepted":false}`, string(rejected))
		}
		require.Equal(t, beforeEstimates, calls.Load(), "fixed evidence rejection precedes the paid planner")
		require.Equal(t, ledgerBeforeEstimates, snapshotOwnedChannelPointLedger(t, owner))
		lateMessage := map[string]any{"content": "检查后起草英文卖点", "taskSelection": oversized[1], "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
		lateKey := uuid.NewString()
		clarified := request("POST", messagePath, lateKey, 0, lateMessage, 200)
		require.Contains(t, string(clarified), `"proposalId":""`)
		latePlan, err := chat.store.GetCommand(actor, workbenchScope, lateKey)
		require.NoError(t, err)
		planned, err := chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, latePlan.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationSucceeded, planned.Outcome)
		require.Equal(t, aicapability.OperationAIWorkbenchChatPlan, planned.Operation)
		require.True(t, planned.UsageKnown)
		require.Equal(t, latePlan.InputHash, planned.InputHash)
		view := request("GET", workbenchChatBase+"/"+sellingConversation, "", 0, nil, 200)
		require.Contains(t, string(view), contentEvidenceLimitText)
		require.Contains(t, string(view), "卖点生成尚未开始，本次规划的用量可在「用量明细」查看。")
		ledgerAfterPlanning := snapshotOwnedChannelPointLedger(t, owner)
		require.NotEqual(t, ledgerBeforeEstimates, ledgerAfterPlanning, "only the earlier planner may use points")
		require.JSONEq(t, string(clarified), string(request("POST", messagePath, lateKey, 0, lateMessage, 200)))
		require.Equal(t, ledgerAfterPlanning, snapshotOwnedChannelPointLedger(t, owner))
		require.Equal(t, beforeEstimates+1, calls.Load(), "the plan was sent once and no generation was sent")
		// Seed old and recent completed turns through the same store, without
		// sending to a model or creating ledger activity.
		beginTurn := func(user string) string {
			t.Helper()
			key := uuid.NewString()
			_, _, err := chat.store.AppendUser(actor, workbenchScope, sellingConversation, key,
				aiworkbench.MessageInput{Content: user, TaskSelection: &selection}, func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
					return aiworkbench.PreparedPlan{FrozenScope: latePlan.FrozenScope, MemberID: latePlan.MemberID,
						InputHash: latePlan.InputHash, ModelProfile: latePlan.ModelProfile, Deadline: time.Now().Add(time.Minute)}, nil
				})
			require.NoError(t, err)
			return key
		}
		finishTurn := func(key, assistant string) aiworkbench.PlanningCommand {
			t.Helper()
			turn, _, err := chat.store.CompletePlan(actor, workbenchScope, key,
				aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: assistant})
			require.NoError(t, err)
			return turn
		}
		finishTurn(beginTurn(strings.Repeat("较早的商品讨论。", 240)), "较早的回复")
		firstOpen, secondOpen := beginTurn("先查看商品"), beginTurn("先核对标题")
		finishTurn(firstOpen, "要先查看什么资料？")
		body := map[string]any{"content": "确认使用近期对话生成两条英文卖点", "taskSelection": selection, "budgetVersion": aicapability.AuthorizedTextBudgetVersion}
		// The adjacent user and assistant belong to different commands.
		require.JSONEq(t, `{"code":"INPUT_TOO_LARGE","messageAccepted":false}`,
			string(request("POST", messagePath, uuid.NewString(), 0, body, 413)))
		finishTurn(secondOpen, "当前标题已保存")
		recent := finishTurn(beginTurn("用商品资料写卖点"), "是否只用已核实资料？")
		unacceptedKey := uuid.NewString()
		beforeRecent := calls.Load()
		viewPath := workbenchChatBase + "/" + sellingConversation
		historyBefore := request("GET", viewPath, "", 0, nil, 200)
		require.JSONEq(t, `{"code":"PROJECT_RECENT_HISTORY_AVAILABLE","messageAccepted":false}`,
			string(request("POST", messagePath, unacceptedKey, 0, body, 413)))
		_, err = chat.store.GetCommand(actor, workbenchScope, unacceptedKey)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.JSONEq(t, string(historyBefore), string(request("GET", viewPath, "", 0, nil, 200)))
		require.Equal(t, beforeRecent, calls.Load())
		require.Equal(t, ledgerAfterPlanning, snapshotOwnedChannelPointLedger(t, owner))

		control(read(pc.StatusActive), "pause", "", nil, 200)
		body["useRecentProjectHistory"] = true
		require.JSONEq(t, `{"code":"PROJECT_STEP_NOT_AVAILABLE","messageAccepted":false}`,
			string(request("POST", messagePath, uuid.NewString(), 0, body, 409)))
		delete(body, "useRecentProjectHistory")
		require.Equal(t, beforeRecent, calls.Load())
		control(read(pc.StatusPaused), "resume", "", nil, 200)

		// Model the interruption after T0. If the frozen start cannot be read,
		// the normal message entry must stop before a call or a points action.
		originalMsg, originalMsgKey := messagePath, uuid.NewString()
		input := aiworkbench.MessageInput{Content: "确认使用近期对话生成两条英文卖点", TaskSelection: &selection, UseRecentProjectHistory: true, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
		prepare, err := chat.service.Plan.Admission(actor, workbenchScope, sellingConversation, input)
		require.NoError(t, err)
		staged, _, err := chat.store.AppendUser(actor, workbenchScope, sellingConversation, originalMsgKey, input, prepare)
		require.NoError(t, err)
		require.Equal(t, recent.SourceSequence, staged.WorkScope.HistoryStartSequence)
		setFrozenStart := func(sequence uint64) {
			t.Helper()
			result := owner.Exec(`UPDATE ai_workbench.commands
				SET work_scope = jsonb_set(work_scope, '{history_start_sequence}', to_jsonb(CAST(? AS bigint)))
				WHERE organization_id = ? AND actor_id = ? AND idempotency_key = ?`,
				sequence, workbenchScope.OrganizationID, workbenchScope.ActorID, originalMsgKey)
			require.NoError(t, result.Error)
			require.EqualValues(t, 1, result.RowsAffected)
		}
		setFrozenStart(staged.SourceSequence + 1)
		body["useRecentProjectHistory"] = true
		request("POST", originalMsg, originalMsgKey, 0, body, 503)
		require.Equal(t, beforeRecent, calls.Load())
		require.Equal(t, ledgerAfterPlanning, snapshotOwnedChannelPointLedger(t, owner))
		setFrozenStart(staged.WorkScope.HistoryStartSequence)
		require.Contains(t, string(request("POST", originalMsg+"/receipt", originalMsgKey, 0, body, 200)), "READY_TO_DISPATCH")
		require.Equal(t, beforeRecent, calls.Load())
		require.Equal(t, ledgerAfterPlanning, snapshotOwnedChannelPointLedger(t, owner))

		failedPath := planSelling(originalLink, originalMsgKey, body)
		frozenHistory, recentPlan, err := chat.store.HistoryForCommand(actor, workbenchScope, originalMsgKey)
		require.NoError(t, err)
		require.Equal(t, recent.SourceSequence, recentPlan.WorkScope.HistoryStartSequence)
		require.Len(t, frozenHistory, 3)
		require.Equal(t, recent.AssistantMessageID, frozenHistory[1].ID)
		require.Equal(t, beforeRecent+1, calls.Load())
		planned, err = chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, recentPlan.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, recentPlan.InputHash, planned.InputHash)
		require.True(t, planned.UsageKnown)
		require.Contains(t, string(request("GET", viewPath, "", 0, nil, 200)), "较早的回复")
		require.Contains(t, string(request("POST", originalMsg+"/receipt", originalMsgKey, 0, body, 200)), "COMPLETE")
		delete(body, "useRecentProjectHistory")
		request("POST", originalMsg, originalMsgKey, 0, body, 409)
		body["useRecentProjectHistory"] = true
		require.Contains(t, string(request("POST", originalMsg, originalMsgKey, 0, body, 200)), recentPlan.ProposalID)
		require.Equal(t, beforeRecent+1, calls.Load())
		beforeConfirmation := calls.Load()
		failedKey := uuid.NewString()
		for _, identity := range [][2]string{{"admin", "A"}, {"member", "B"}} {
			code, raw, err := acquisitionHTTPRequest(server, "POST", failedPath, identity[0], identity[1], failedKey, "")
			require.NoError(t, err)
			require.Contains(t, []int{403, 404, 503}, code, "confirmation by %v returned %s", identity, raw)
		}
		control(read(pc.StatusActive), "pause", "", nil, 200)
		taskDetails("POST", failedPath, failedKey, 409)
		require.Equal(t, beforeConfirmation, calls.Load())
		control(read(pc.StatusPaused), "resume", "", nil, 200)
		failedTask := taskDetails("POST", failedPath, failedKey, 200)
		require.Equal(t, beforeConfirmation+1, calls.Load(), "a rejected source must never trigger a second provider call")
		require.Equal(t, aiworkbench.TaskError, failedTask.State)
		require.Equal(t, string(agent.StopInvalidOutput), failedTask.Reason)
		require.Empty(t, failedTask.ReviewID)
		sellingDetail := request("GET", workbenchTaskBase+"/"+failedTask.ID, "", 0, nil, 200)
		require.Contains(t, string(sellingDetail), `"reason":"output_format"`)
		require.Contains(t, string(sellingDetail), `"pointsStatus":"charged"`)
		failedRecord, err := chat.store.GetTask(actor, workbenchScope, failedTask.ID)
		require.NoError(t, err)
		failedRun, err := chat.taskProjectionReader().Read(actor, workbenchScope, failedRecord)
		require.NoError(t, err)
		require.NotNil(t, failedRun.Run)
		require.Equal(t, agent.RuntimeADKV2, failedRun.Run.State.Request.RuntimeVersion)
		var failure aicapability.InvocationRecord
		for _, observation := range failedRun.Run.State.History {
			if observation.InvocationID != "" && observation.Tool.ID == "" {
				failure, err = chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, observation.InvocationID)
				require.NoError(t, err)
			}
		}
		require.Equal(t, aicapability.InvocationUsageObservedFailed, failure.Outcome)
		require.Equal(t, aicapability.ErrorStructuredOutputInvalid, failure.ErrorCategory)
		pendingRun := failedRun.Run.State
		pendingRun.StopReason, pendingRun.PendingInvocationID = agent.StopModelUnknown, failure.InvocationID
		pendingResult := chat.sellingPointsFailureFeedback(actor, workbenchScope, pendingRun, failure.MemberID)
		require.NotNil(t, pendingResult)
		require.Equal(t, "outcome_pending", pendingResult.Reason)
		require.Equal(t, "charged", pendingResult.PointsStatus, "the settled fee can be read independently of the result")
		require.NoError(t, chat.agent.points.ConfirmModelInvocationSettlement(actor, scope.OrganizationID, failure.InvocationID, failedRun.Run.State.RunID))
		issue := read(pc.StatusIssue)
		require.True(t, issue.Execution.Steps[1].CanRetry)
		require.False(t, issue.Execution.Steps[0].CanRetry)
		require.Equal(t, 1, issue.Execution.Completed)
		ledger := chat.agent.config.Ledger
		chat.agent.config.Ledger = workbenchInvocationReadFixture{ProductAgentInvocationLedger: ledger, err: agent.ErrUnavailable}
		unavailableDetail := request("GET", workbenchTaskBase+"/"+failedTask.ID, "", 0, nil, 200)
		require.NotContains(t, string(unavailableDetail), `"failureFeedback"`)
		require.False(t, read(pc.StatusIssue).Execution.Steps[1].CanRetry)
		control(issue, "retry", second, nil, 409)
		chat.agent.config.Ledger = ledger
		control(issue, "retry", first, nil, 409)
		control(issue, "pause", "", nil, 200)
		pausedIssue := read(pc.StatusPaused)
		require.False(t, pausedIssue.Execution.Steps[1].CanRetry)
		control(pausedIssue, "retry", second, nil, 409)
		control(pausedIssue, "resume", "", nil, 200)
		issue = read(pc.StatusIssue)
		require.True(t, issue.Execution.Steps[1].CanRetry)
		retry := pc.ExecutionControl{Action: "retry", RoundID: issue.Execution.RoundID, StepID: second}
		beforeRetry := calls.Load()
		type retryResult struct {
			key     string
			receipt pc.ExecutionReceipt
			err     error
		}
		results := make(chan retryResult, 2)
		for range 2 {
			go func() {
				key := uuid.NewString()
				receipt, err := chat.projectExecution.ControlExecution(actor, scope, created.ID, key, issue.Revision, retry)
				results <- retryResult{key, receipt, err}
			}()
		}
		winner, loser := <-results, <-results
		if winner.err != nil {
			winner, loser = loser, winner
		}
		require.NoError(t, winner.err)
		require.ErrorIs(t, loser.err, pc.ErrRevision)
		var replay pc.ExecutionReceipt
		require.NoError(t, json.Unmarshal(request("POST", base+"/execution", winner.key, issue.Revision, retry, 200), &replay))
		require.True(t, replay.Replayed)
		require.Equal(t, winner.receipt.Revision, replay.Revision)
		control(issue, "retry", second, nil, 409)
		ready := read(pc.StatusActive)
		require.Equal(t, issue.Execution.RoundID, ready.Execution.RoundID)
		require.Equal(t, issue.Execution.Steps[0], ready.Execution.Steps[0])
		require.Equal(t, 1, ready.Execution.Completed)
		require.Equal(t, second, ready.Execution.CurrentStepID)
		retryLink := control(ready, "open", second, nil, 200).Href
		require.NotEqual(t, originalLink, retryLink)
		originalBody := map[string]any{"content": "确认使用近期对话生成两条英文卖点", "taskSelection": selection, "budgetVersion": aicapability.AuthorizedTextBudgetVersion, "useRecentProjectHistory": true}
		request("POST", originalMsg, originalMsgKey, 0, originalBody, 200)
		request("POST", originalMsg, uuid.NewString(), 0, originalBody, 409)
		taskDetails("POST", failedPath, uuid.NewString(), 409)
		require.Equal(t, failedTask.ID, taskDetails("POST", failedPath, failedKey, 200).ID)
		oldTask := taskDetails("GET", workbenchTaskBase+"/"+failedTask.ID, "", 200)
		require.Equal(t, failedTask.ID, oldTask.ID)
		require.Equal(t, aiworkbench.TaskError, oldTask.State)
		finishTurn(beginTurn("后续补充"), "已记录")
		stillFrozen, _, err := chat.store.HistoryForCommand(actor, workbenchScope, originalMsgKey)
		require.NoError(t, err)
		require.Equal(t, frozenHistory, stillFrozen)
		require.NoError(t, chat.agent.points.ConfirmModelInvocationSettlement(actor, scope.OrganizationID, failure.InvocationID, failedRun.Run.State.RunID))
		require.Equal(t, beforeRetry, calls.Load())

		retryPath := planSelling(retryLink, uuid.NewString(),
			map[string]any{"content": "重新生成两条英文卖点供审核", "taskSelection": selection, "budgetVersion": aicapability.AuthorizedTextBudgetVersion})
		success := taskDetails("POST", retryPath, uuid.NewString(), 200)
		require.NotEqual(t, failedTask.ID, success.ID)
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, success.State, success.Reason)
		reviewed = taskDetails("POST", workbenchTaskBase+"/"+success.ID+"/review", uuid.NewString(), 200)
		sellingReview := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.ReviewID, "admin", "B", "", "", 200)
		require.NotNil(t, sellingReview.Content)
		require.Equal(t, "pending", sellingReview.State)
		require.Len(t, sellingReview.Content.After, 1)
		require.Equal(t, "selling_points", sellingReview.Content.After[0].Field)
		require.JSONEq(t, `["600 mL capacity","Stainless steel construction"]`, sellingReview.Content.After[0].Value)
		succeededRecord, err := chat.store.GetTask(actor, workbenchScope, success.ID)
		require.NoError(t, err)
		succeededRun, err := chat.taskProjectionReader().Read(actor, workbenchScope, succeededRecord)
		require.NoError(t, err)
		require.NotNil(t, succeededRun.Run)
		successState := succeededRun.Run.State
		require.Equal(t, agent.RuntimeADKV2, successState.Request.RuntimeVersion)
		require.Equal(t, 1, successState.Usage.ModelCalls)
		var sourceIDs []string
		for _, observation := range successState.History {
			if observation.Tool != canonicalinspect.Definition().Ref {
				continue
			}
			var audited canonicalinspect.Output
			require.NoError(t, json.Unmarshal(observation.Output, &audited))
			require.Equal(t, successState.Request.Binding.ProductKey, audited.ProductKey)
			require.Equal(t, selection.Subject.CatalogVersion, audited.CatalogVersion)
			require.Equal(t, selection.Subject.PublicationID, audited.CatalogPublicationID)
			require.Len(t, audited.Snapshot.Sources, 1)
			require.NotEmpty(t, audited.Snapshot.Sources[0].Detail)
			sourceIDs = append(sourceIDs, audited.Snapshot.Sources[0].Detail)
		}
		require.Len(t, sourceIDs, 1)
		require.Len(t, successState.Candidate.Changes, 1)
		require.Equal(t, sourceIDs, successState.Candidate.Changes[0].EvidenceIDs)
		require.Equal(t, 1, read(pc.StatusConfirmation).Execution.Completed)
		require.Equal(t, beforeRetry+2, calls.Load())

		{
			originalBase := base
			var onePointProject pc.Receipt
			require.NoError(t, json.Unmarshal(request("POST", base+"/copy", uuid.NewString(), read(pc.StatusConfirmation).Revision,
				struct{}{}, 200), &onePointProject))
			base = ph.Base + "/" + onePointProject.ID
			control(read(pc.StatusReady), "start", "", []int{1}, 200)
			active := read(pc.StatusActive)
			link := control(active, "open", active.Execution.CurrentStepID, nil, 200).Href
			path := planSelling(link, uuid.NewString(), map[string]any{"content": "生成一条英文卖点供审核", "taskSelection": selection, "budgetVersion": aicapability.AuthorizedTextBudgetVersion})
			beforeGeneration := calls.Load()
			task := taskDetails("POST", path, uuid.NewString(), 200)
			require.Equal(t, aiworkbench.TaskWaitingConfirmation, task.State, task.Reason)
			receipt := taskDetails("POST", workbenchTaskBase+"/"+task.ID+"/review", uuid.NewString(), 200)
			review := titleCall(t, server, "GET", titleBasePath+"/"+receipt.ReviewID, "admin", "B", "", "", 200)
			require.NotNil(t, review.Content)
			require.Equal(t, "pending", review.State)
			require.Len(t, review.Content.After, 1)
			require.JSONEq(t, `["600 mL capacity"]`, review.Content.After[0].Value)
			frozen, err := chat.store.GetTask(actor, workbenchScope, task.ID)
			require.NoError(t, err)
			var onePointRequest agent.Request
			require.NoError(t, json.Unmarshal(frozen.ExecutionRequest, &onePointRequest))
			require.Equal(t, agent.RuntimeADKV2, onePointRequest.RuntimeVersion)
			require.Equal(t, agentconfig.BailianProjectOneShortSellingPointPromptVersion, onePointRequest.PromptVersion)
			require.Equal(t, beforeGeneration+1, calls.Load())
			base = originalBase
		}

		// A separate synthetic project retains a proposal frozen before the v2
		// change. Run it through the normal confirmation, then test an unknown
		// v2 send without affecting the pending review above.
		var copied pc.Receipt
		require.NoError(t, json.Unmarshal(request("POST", base+"/copy", uuid.NewString(), read(pc.StatusConfirmation).Revision, struct{}{}, 200), &copied))
		base = ph.Base + "/" + copied.ID
		control(read(pc.StatusReady), "start", "", []int{1}, 200)
		legacyRound := read(pc.StatusActive)
		legacyStep := legacyRound.Execution.CurrentStepID
		legacyLink := control(legacyRound, "open", legacyStep, nil, 200).Href
		legacyChat := strings.TrimPrefix(legacyLink, "/workbench/ai/chat/")
		historical := *chat.service
		historical.Plan = frozenSellingPlan{chat.service.Plan, agentconfig.BailianProjectSellingPointsPromptVersion}
		legacyCommand, err := historical.Message(actor, workbenchScope, legacyChat, uuid.NewString(),
			aiworkbench.MessageInput{Content: "核验历史英文卖点方案", TaskSelection: &selection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
		require.NoError(t, err)
		require.NotEmpty(t, legacyCommand.ProposalID)
		legacyPath := workbenchChatBase + "/" + legacyChat + "/proposals/" + legacyCommand.ProposalID + "/confirm"
		legacyKey := uuid.NewString()
		legacyTask := taskDetails("POST", legacyPath, legacyKey, 200)
		require.Equal(t, string(agent.StopInvalidOutput), legacyTask.Reason)
		legacyStored, err := chat.store.GetTask(actor, workbenchScope, legacyTask.ID)
		require.NoError(t, err)
		var legacyRequest agent.Request
		require.NoError(t, json.Unmarshal(legacyStored.ExecutionRequest, &legacyRequest))
		require.Equal(t, agentconfig.BailianProjectSellingPointsPromptVersion, legacyRequest.PromptVersion)
		legacyLedger := snapshotOwnedChannelPointLedger(t, owner)
		legacyCalls := calls.Load()
		require.Equal(t, legacyTask.ID, taskDetails("POST", legacyPath, legacyKey, 200).ID)
		require.Equal(t, legacyCalls, calls.Load())
		require.Equal(t, legacyLedger, snapshotOwnedChannelPointLedger(t, owner))

		legacyIssue := read(pc.StatusIssue)
		require.True(t, legacyIssue.Execution.Steps[0].CanRetry)
		control(legacyIssue, "retry", legacyStep, nil, 200)
		unknownRound := read(pc.StatusActive)
		unknownLink := control(unknownRound, "open", legacyStep, nil, 200).Href
		unknownChat := strings.TrimPrefix(unknownLink, "/workbench/ai/chat/")
		historical.Plan = frozenSellingPlan{chat.service.Plan, agentconfig.BailianProjectTwoShortSellingPointsPromptVersion}
		unknownCommand, err := historical.Message(actor, workbenchScope, unknownChat, uuid.NewString(),
			aiworkbench.MessageInput{Content: "核验卖点回执待定", TaskSelection: &selection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
		require.NoError(t, err)
		require.NotEmpty(t, unknownCommand.ProposalID)
		unknownPath := workbenchChatBase + "/" + unknownChat + "/proposals/" + unknownCommand.ProposalID + "/confirm"
		unknownKey, beforeUnknown := uuid.NewString(), calls.Load()
		unknownTask := taskDetails("POST", unknownPath, unknownKey, 200)
		require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", unknownTask.Reason)
		require.Empty(t, unknownTask.ReviewID)
		detail := request("GET", workbenchTaskBase+"/"+unknownTask.ID, "", 0, nil, 200)
		require.Contains(t, string(detail), `"reason":"outcome_pending"`)
		require.Contains(t, string(detail), `"pointsStatus":"pending"`)
		unknownStored, err := chat.store.GetTask(actor, workbenchScope, unknownTask.ID)
		require.NoError(t, err)
		var unknownRequest agent.Request
		require.NoError(t, json.Unmarshal(unknownStored.ExecutionRequest, &unknownRequest))
		require.Equal(t, agentconfig.BailianProjectTwoShortSellingPointsPromptVersion, unknownRequest.PromptVersion)
		require.Equal(t, agent.RuntimeADKV2, unknownRequest.RuntimeVersion)
		unknownRun, err := chat.taskProjectionReader().Read(actor, workbenchScope, unknownStored)
		require.NoError(t, err)
		require.NotNil(t, unknownRun.Run)
		state := unknownRun.Run.State
		require.Equal(t, agent.StopModelUnknown, state.StopReason)
		require.NotEmpty(t, state.PendingInvocationID)
		unknownInvocation, err := chat.agent.config.Ledger.ReadModelInvocation(actor, scope.OrganizationID, state.PendingInvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationDispatched, unknownInvocation.Outcome)
		require.False(t, unknownInvocation.UsageKnown)
		require.Error(t, chat.agent.points.ConfirmModelInvocationSettlement(actor, scope.OrganizationID, state.PendingInvocationID, state.RunID))
		var reservation struct {
			State    string
			Quantity int64
		}
		require.NoError(t, owner.Table("saas_organization_resource_reservations").
			Where("organization_id = ? AND owner_attempt_id = ?", scope.OrganizationID, state.PendingInvocationID).Take(&reservation).Error)
		reserved, err := unknownInvocation.OfficialTariff.ReserveTextMicropoints(unknownInvocation.MaximumPromptTokens, unknownInvocation.MaximumCompletionTokens)
		require.NoError(t, err)
		require.Equal(t, string(orgresource.ReservationReserved), reservation.State)
		require.Equal(t, reserved, reservation.Quantity)
		unknownLedger := snapshotOwnedChannelPointLedger(t, owner)
		unknownIssue := read(pc.StatusIssue)
		require.False(t, unknownIssue.Execution.Steps[0].CanRetry)
		control(unknownIssue, "retry", legacyStep, nil, 409)
		require.Equal(t, unknownTask.ID, taskDetails("POST", unknownPath, unknownKey, 200).ID)
		require.Equal(t, beforeUnknown+1, calls.Load())
		require.Equal(t, unknownLedger, snapshotOwnedChannelPointLedger(t, owner))
		return
	}
	prepareProposal := func(link string) (string, string) {
		t.Helper()
		chatID := strings.TrimPrefix(link, "/workbench/ai/chat/")
		var plan struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase+"/"+chatID+"/messages", uuid.NewString(), 0,
			map[string]any{"content": "整理为英文内容", "taskSelection": selection}, 200), &plan))
		require.NotEmpty(t, plan.ProposalID)
		return chatID, plan.ProposalID
	}
	prepareTask := func(link string) workbenchTaskView {
		t.Helper()
		chatID, proposalID := prepareProposal(link)
		var task struct{ Task workbenchTaskView }
		path := workbenchChatBase + "/" + chatID + "/proposals/" + proposalID + "/confirm"
		key := uuid.NewString()
		require.NoError(t, json.Unmarshal(request("POST", path, key, 0, nil, 200), &task))
		require.NotEmpty(t, task.Task.ID)
		request("POST", path, key, 0, nil, 200)
		return task.Task
	}
	task := prepareTask(newLink)
	require.Equal(t, aiworkbench.TaskWaitingConfirmation, task.State, task.Reason)
	awaitReview := read(pc.StatusConfirmation)
	require.Zero(t, awaitReview.Execution.Completed)
	control(awaitReview, "open", second, nil, 409)
	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+task.ID+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
	view := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
	accepted := titleDecision(t, server, view, "accept", "admin", "", 200)
	require.Zero(t, read(pc.StatusConfirmation).Execution.Completed)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	selection.Subject.CatalogVersion = strconv.FormatUint(applied.Receipt.ProductVersion, 10)
	selection.Subject.PublicationID = applied.Receipt.PublicationID
	next := read(pc.StatusActive)
	require.Equal(t, second, next.Execution.CurrentStepID)
	require.Equal(t, 1, next.Execution.Completed)
	secondTask := prepareTask(control(next, "open", second, nil, 200).Href)
	require.Equal(t, aiworkbench.TaskWaitingConfirmation, secondTask.State, secondTask.Reason)
	require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+secondTask.ID+"/review", uuid.NewString(), 0, nil, 200), &reviewed))
	view = titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
	accepted = titleDecision(t, server, view, "accept", "admin", "", 200)
	applied = titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	complete := read(pc.StatusComplete)
	require.Equal(t, 2, complete.Execution.Completed)
	var copy pc.Receipt
	require.NoError(t, json.Unmarshal(request("POST", base+"/copy", uuid.NewString(), complete.Revision, struct{}{}, 200), &copy))
	require.NotEqual(t, created.ID, copy.ID)
	var copyView pc.View
	require.NoError(t, json.Unmarshal(request("GET", ph.Base+"/"+copy.ID, "", 0, nil, 200), &copyView))
	require.Equal(t, pc.StatusReady, copyView.Execution.Status)
	require.Equal(t, plan.Plan, *copyView.Plan)
	require.Empty(t, copyView.References)
	base = ph.Base + "/" + copy.ID
	control(copyView, "start", "", []int{0}, 200)
	control(read(pc.StatusActive), "stop", "", nil, 200)
	stopped := read(pc.StatusStopped)
	control(stopped, "evaluate", "", []int{0}, 200)
	control(stopped, "start", "", []int{0}, 200)
	newRound := read(pc.StatusActive)
	require.NotEqual(t, stopped.Execution.RoundID, newRound.Execution.RoundID)
	require.Equal(t, stopped.Execution.RoundID, newRound.Execution.PriorRoundID)
	var history pc.View
	require.NoError(t, json.Unmarshal(request("GET", base+"?roundId="+stopped.Execution.RoundID, "", 0, nil, 200), &history))
	require.True(t, history.Execution.Historical)
	require.Equal(t, pc.StatusStopped, history.Execution.Status)
	selection.Subject.CatalogVersion = strconv.FormatUint(applied.Receipt.ProductVersion, 10)
	selection.Subject.PublicationID = applied.Receipt.PublicationID
	oldLink := control(newRound, "open", newRound.Execution.CurrentStepID, nil, 200).Href
	oldChat, oldProposalID := prepareProposal(oldLink)
	workbenchScope := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	step, found, err := chat.store.ProjectStepForConversation(actor, workbenchScope, oldChat)
	require.NoError(t, err)
	require.True(t, found)
	planningScope := aiworkbench.FrozenScope{
		Owner: workbenchScope, ConversationID: oldChat, MemberID: step.MemberID,
		Scope: aiworkbench.BusinessScope{Kind: "project", ProjectID: step.ProjectID},
	}
	managed, err := chat.checkProjectStepPlanning(actor, &planningScope)
	require.NoError(t, err)
	require.True(t, managed)
	unbound := planningScope
	unbound.ConversationID = uuid.NewString()
	managed, err = chat.checkProjectStepPlanning(actor, &unbound)
	require.NoError(t, err)
	require.False(t, managed)
	oldProposal, err := chat.store.GetProposal(actor, workbenchScope, oldProposalID)
	require.NoError(t, err)
	intent := pc.StepIntent{StepID: step.StepID, ConversationID: oldChat, ProposalID: oldProposalID, ProposalDigest: oldProposal.Digest, Key: uuid.NewString()}
	require.NoError(t, chat.projectExecution.AcceptProjectStep(actor, scope, pc.StepAdmission{
		ProjectID: step.ProjectID, RoundID: step.RoundID, MemberID: step.MemberID, Version: step.Version, StepIntent: intent,
	}))
	// The project accepted the intent, but the process ended before Workbench created T1.
	request("PATCH", base, uuid.NewString(), read(pc.StatusActive).Revision,
		pc.Fields{Title: copyView.Title, Goal: "original project goal with a confirmed adjustment", Kind: copyView.Kind}, 200)
	control(read(pc.StatusConfirmation), "reconfirm", "", nil, 200)
	managed, err = chat.checkProjectStepPlanning(actor, &planningScope)
	require.ErrorIs(t, err, aiworkbench.ErrProjectStepApprovalRequired)
	require.False(t, managed)
	sealed, err := chat.store.ReadProjectStepSeal(actor, workbenchScope, aiworkbench.ProjectStepConfirmation{
		Step: step, ConversationID: oldChat, ProposalID: oldProposalID, ProposalDigest: oldProposal.Digest, Key: intent.Key,
	})
	require.NoError(t, err)
	require.True(t, sealed.Sealed)
	require.Nil(t, sealed.Task)
	request("POST", workbenchChatBase+"/"+oldChat+"/proposals/"+oldProposalID+"/confirm", intent.Key, 0, nil, 409)
	updated := read(pc.StatusActive)
	updatedLink := control(updated, "open", updated.Execution.CurrentStepID, nil, 200).Href
	require.NotEqual(t, oldLink, updatedLink)
	pending := prepareTask(updatedLink)
	control(read(pc.StatusConfirmation), "stop", "", nil, 200)
	control(read(pc.StatusStopped), "start", "", []int{0}, 409)
	var detail struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("GET", workbenchTaskBase+"/"+pending.ID, "", 0, nil, 200), &detail))
	require.Equal(t, pc.RoundStopped, detail.Task.ProjectExecutionState)
	require.Equal(t, aiworkbench.TaskWaitingConfirmation, detail.Task.State)
	require.Contains(t, detail.Task.ProjectHref, newRound.Execution.RoundID)
}
