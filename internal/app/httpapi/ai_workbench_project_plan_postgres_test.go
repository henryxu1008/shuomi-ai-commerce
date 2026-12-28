//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	projecthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	projectstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
)

func TestChatProjectPlanHTTPThroughOwners(t *testing.T) {
	for _, tc := range []struct {
		name, failureState           string
		pilot, optional, wrongStages bool
	}{
		{name: "shared text"},
		{name: "Qwen optional project plan", optional: true},
		{name: "Qwen project pilot", pilot: true},
		{name: "Qwen output cap", pilot: true, failureState: workstore.PlanInvalid},
		{name: "Qwen ignored schema", pilot: true, failureState: workstore.PlanInvalid, wrongStages: true},
		{name: "Qwen missing usage", pilot: true, failureState: workstore.PlanUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testChatProjectPlanHTTPThroughOwners(t, tc.pilot, tc.optional, tc.failureState, tc.wrongStages, nil)
		})
	}
}

type projectPlanEstimateFixture struct {
	lowTokens, lowPoints, withdrawEvidence, stopRisk, tightenAtSend bool
}

func TestIssue1781OptionalProjectPlanBudgetProbe(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options projectPlanEstimateFixture
		state   string
	}{
		{name: "one_task_token_must_not_send", options: projectPlanEstimateFixture{lowTokens: true}},
		{name: "insufficient_member_points", options: projectPlanEstimateFixture{lowPoints: true}},
		{name: "withdrawn_evidence_cannot_reactivate_fixed_quote", options: projectPlanEstimateFixture{withdrawEvidence: true}},
		{name: "disabled_risk_control_cannot_send", options: projectPlanEstimateFixture{stopRisk: true}},
		{name: "purpose_cost_tightens_after_reservation", options: projectPlanEstimateFixture{tightenAtSend: true}},
		{name: "same_schema_lower_sdk_output"},
		{name: "unknown_usage_retains_original_hold", state: workstore.PlanUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testChatProjectPlanHTTPThroughOwners(t, false, true, tc.state, false, &tc.options)
		})
	}
}

func testChatProjectPlanHTTPThroughOwners(t *testing.T, qwenPilot, qwenOptional bool, failureState string, wrongStages bool, estimate *projectPlanEstimateFixture) {
	t.Helper()
	expectedOutputCap := 1024
	if estimate != nil && !estimate.lowTokens {
		expectedOutputCap = 256
	}
	owner, dbConfig := commercialPostgres(t, "postgres:16-alpine")
	ctx := context.Background()
	open := func(database, role, password string) *gorm.DB {
		t.Helper()
		dsn := fmt.Sprintf("host=127.0.0.1 port=%d dbname=%s user=%s password=%s sslmode=disable", dbConfig.Port, database, role, password)
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	require.NoError(t, owner.Exec("CREATE DATABASE plan_projects").Error)
	require.NoError(t, owner.Exec(`CREATE ROLE ai_workbench_runtime LOGIN PASSWORD 'plan-fixture';
		CREATE ROLE ai_projects_runtime LOGIN PASSWORD 'plan-fixture'`).Error)
	projectOwner := open("plan_projects", "issue347", "issue347-fixture")
	require.NoError(t, workstore.InstallSchema(owner))
	require.NoError(t, workstore.GrantRuntime(owner, "ai_workbench_runtime"))
	require.NoError(t, projectstore.InstallSchema(projectOwner))
	require.NoError(t, projectstore.GrantRuntime(projectOwner))
	require.NoError(t, aistore.AutoMigrateInvocationLedger(owner))
	require.NoError(t, installHTTPChannelFixture(owner))
	require.NoError(t, points.AutoMigrate(owner))

	const actor, org, member = "plan-actor", "plan-org", "plan-member"
	now := time.Now().UTC()
	limit, err := points.NewGormMemberLimitRepository(owner, points.TransactionConfig{})
	require.NoError(t, err)
	initialMemberLimit, err := limit.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: aicapability.AIPointMicrounitV1,
		OrganizationID: org, MemberID: member, ActorID: actor, OperationID: "plan-fixture-limit", Target: 10000000})
	require.NoError(t, err)
	require.NoError(t, owner.Exec(`INSERT INTO saas_organization_resource_buckets
		(quantity_unit,organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at)
		VALUES (?,?, 'ai_point',10000000,0,0,0,?,?)`, aicapability.AIPointMicrounitV1, org, now, now).Error)

	requirement := "规划美国市场杯子选品项目"
	result := `{"title":"美国市场杯子选品","goal":"核实候选商品","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"确定范围","description":"记录容量和价格区间","outcome":"选品标准"},{"title":"整理候选","description":"对照容量和价格","outcome":"候选对比表"},{"title":"核对资料","description":"记录品牌和规格证据","outcome":"待补资料清单"}],"unverified":["品牌资料"]}}`
	if qwenOptional {
		result = strings.Replace(result, `"plan":`, `"dueDate":"","plan":`, 1)
	}
	if qwenPilot {
		requirement = "请为【合成示例】600mL 不锈钢保温杯拟两步计划：先基于已有商品资料拟写英文标题，由我审核采纳；再用采纳后的商品版本拟写英文卖点，由我审核。"
		result = `{"title":"合成保温杯英文标题与卖点","goal":"优化保温杯英文商品内容","kind":"PRODUCT_DEVELOPMENT","dueDate":"","plan":{"version":1,"stages":[{"title":"拟写英文标题","description":"根据已有资料拟写英文标题，交由用户审核采纳","outcome":"采纳后的英文标题"},{"title":"拟写英文卖点","description":"根据采纳后的商品版本拟写卖点，交由用户审核","outcome":"待审核的英文卖点"}],"unverified":[]}}`
		if wrongStages {
			result = strings.Replace(result, `,{"title":"拟写英文卖点","description":"根据采纳后的商品版本拟写卖点，交由用户审核","outcome":"待审核的英文卖点"}`, "", 1)
		}
	}
	var sends, qwenSends atomic.Int32
	provider := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		var request struct {
			Model    string
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "plan-fixture" ||
			len(request.Messages) != 2 || request.Messages[0].Content != projectPlanSystem ||
			request.Messages[1].Content != `{"requirement":"`+requirement+`"}` {
			t.Error("unexpected project model request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"plan-fixture","choices":[{"message":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, result)
	}))
	t.Cleanup(provider.Close)

	channels := newHTTPChannelFixture(owner)
	require.NoError(t, channels.seed(ctx, httpModelFixture{TenantID: org, ClientName: "plan-fixture", APIKey: "synthetic-only",
		BaseURL: provider.URL + "/v1", Model: "plan-fixture", APIStyle: "openai", Enabled: true}))
	connection, err := channels.record(ctx, org, "", "plan-fixture")
	require.NoError(t, err)
	model := governed.RoutePolicy{AdmittedCredentialVersion: connection.reference,
		AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(connection.BaseURL),
		Profile: aicapability.ModelProfile{ClientName: connection.ClientName, ConnectionID: connection.ClientName,
			ProviderID: "openai-compatible", AdapterKind: "openai-compatible", ModelID: "plan-fixture",
			RoutingPolicyVersion: "route-v1", AdapterPolicyVersion: "adapter-v1", PromptVersion: pc.PlanPromptVersion,
			OutputSchemaVersion: pc.PlanSchemaVersion, UsageMappingVersion: "usage-v1", CostPricingVersion: "fixture-v1",
			OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1,
				PriceVersion: "fixture-points", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000,
				Model: "plan-fixture", Channel: "fixture-channel", UsageVersion: "openai-text-v1",
				Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}},
			Currency: "CNY", InputMicrosPerMillion: 300000, OutputMicrosPerMillion: 2000000,
			MaximumPromptTokens: 8192, MaximumCompletionTokens: 1024, MaximumInputBytes: 16 << 10,
			MaximumOutputBytes: pc.PlanMaxBytes, DeadlineBound: 10 * time.Second}}
	current := projectPlanTestPolicies{key: governed.RouteKey{OrganizationID: org, Operation: projectPlanOperation}, policy: model}
	identity := authidentity.AuthenticatedIdentity{UserID: actor, TenantID: org, EffectiveOrganizationID: org,
		EffectiveMemberID: member, HomeOrganizationID: org, Roles: []string{"listingkit_admin"}, TokenExpiresAt: now.Add(time.Hour)}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	resolver := &productReviewResolverStub{value: identity}
	deps := routeAuthDependencies{workbenchVerifier: mountedVerifierStub{identity: identity}, organizationResolver: resolver, authorizer: auth}
	ledger := aistore.NewGormInvocationRecorder(owner)
	product := &productAgentApplication{resolver: resolver, authorizer: auth, textAdmission: governed.NewBoundedAdmission(),
		config: ProductAgentDependencies{RunDB: owner, Ledger: ledger, ChannelCredentials: channels, CurrentTextPolicies: current,
			AllowedOrganizationIDs: []string{org}, Limits: agent.Limits{Currency: "CNY"}}}
	var platform *qualified.PlatformChannels
	var pilot *qualified.BailianProjectPlanPilot
	var sendProbe *projectPlanSendLimitProbe
	expectedTariff := model.Profile.OfficialTariff
	usageInput, usageOutput := 20, 10
	if qwenPilot || qwenOptional {
		f := newBailianWorkbenchFixture(t, channels)
		standard := f.revisions[d.BailianVerificationScope(f.meta.ConnectionID, f.meta.Reference)]
		receipt := *standard.Payload.BailianVerification
		receipt.Mode = d.BailianShortTaskVerificationMode
		shortScope := d.BailianShortTaskVerificationScope(f.meta.ConnectionID, f.meta.Reference)
		const shortRevision = "project-plan-short-verification"
		f.revisions[shortScope] = d.Revision{ID: shortRevision, Scope: shortScope, SchemaVersion: 1,
			Payload: d.Payload{BailianVerification: &receipt}}
		price := f.revisions[d.PlatformPricesScope()].Payload.PlatformPrices
		expectedTariff, err = price.Resolve(receipt.PriceID, credential.BailianResponsesModel, f.meta.Channel, time.Now())
		require.NoError(t, err)
		platform = &qualified.PlatformChannels{Reader: f, BailianResponsesRegistration: true, VerificationSecrets: f,
			ProjectPlanPilotMaximumCostMicros: 300_000,
			Catalog:                           &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Metadata: f, Registrations: f}, Prices: &d.PlatformPricesService{Repository: f}}}
		product.config.PlatformChannels = platform
		product.config.ChannelCredentials = f
		prompt, format := projectPlanPilotSystem, aicapability.BailianProjectPlanTextFormat
		if qwenPilot {
			digest := sha256.Sum256([]byte(requirement))
			pilot = &qualified.BailianProjectPlanPilot{ConnectionID: f.meta.ConnectionID, CredentialReference: f.meta.Reference,
				EndpointDigest: f.meta.EndpointDigest, VerificationRevision: shortRevision,
				PriceID: receipt.PriceID, PriceVersion: expectedTariff.PriceVersion,
				MaximumMicropoints: 7_168_000, RequirementDigest: hex.EncodeToString(digest[:]),
				StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute)}
		} else {
			prompt, format = projectPlanSystem, aicapability.BailianProjectPlanFormat(aicapability.BailianOptionalProjectPlanPolicy)
			var estimated *qualified.BailianProjectPlanEstimate
			if estimate != nil {
				policy := aicapability.TextEstimatePolicy{Version: "project-fixture-risk-v1", Scope: "fixture-qwen-project-plan",
					HoldMicropoints: 2_000_000, InputMarginBPS: 1000}
				encoded, err := json.Marshal(struct {
					Requirement string `json:"requirement"`
				}{requirement})
				require.NoError(t, err)
				const framing = 1024
				estimatedInput := int64(len(prompt) + len(encoded) + len(format) + framing)
				reserved := estimatedInput + (estimatedInput*policy.InputMarginBPS+9999)/10000
				tokens := reserved + 256
				if estimate.lowTokens {
					tokens = 1
				}
				product.config.Limits = agent.Limits{Steps: 1, ModelCalls: 1, Tokens: tokens, CostMicros: 300_000, Currency: "CNY", Runtime: time.Minute}
				product.config.PointAccountingDB = owner
				schema := sha256.Sum256([]byte(format))
				estimated = &qualified.BailianProjectPlanEstimate{SchemaSHA256: hex.EncodeToString(schema[:]),
					Capacity: aicapability.TextCapacityEvidence{
						Version: "fixture-project-plan-v1", EndpointDigest: f.meta.EndpointDigest, PriceVersion: expectedTariff.PriceVersion,
						ValidUntil: now.Add(time.Hour).Unix(), ContextTokens: 8192, InputTokens: 4096, OutputTokens: 1024,
						WireBytes: 16 << 10, ContextFraming: framing, OutputIncludesReasoning: true, EstimatePolicy: policy,
					}}
				require.NoError(t, owner.Exec(`INSERT INTO saas_model_text_risk_controls
					(id,policy_version,scope,hold_micropoints,platform_limit,scope_limit,window_seconds,enabled)
					VALUES ('responses-estimated-text',?,?,2000000,20000000,20000000,86400,true)`, policy.Version, policy.Scope).Error)
			}
			current := configureOptionalProjectPlanFixture(t, owner, f, platform, org, shortRevision, receipt.PriceID, model, estimated)
			product.config.CurrentTextPolicies = current
			if estimate != nil && estimate.tightenAtSend {
				sendProbe = &projectPlanSendLimitProbe{RoutePolicyReader: current, db: owner, organization: org}
				product.config.CurrentTextPolicies = sendProbe
			}
		}
		if failureState == workstore.PlanInvalid && !wrongStages {
			usageInput, usageOutput = 289, 1024
		}
		product.config.TextTransport = acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
			var wire struct {
				Input, Instructions, Model string
				Maximum                    int `json:"max_output_tokens"`
				Store, Background          *bool
				Reasoning                  struct{ Effort string }
				Text                       json.RawMessage
			}
			raw, readErr := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.String() != f.meta.BaseURL+"/responses" ||
				r.Header.Get("Authorization") != "Bearer pilot-fixture-key" || readErr != nil || json.Unmarshal(raw, &wire) != nil ||
				wire.Input != `{"requirement":"`+requirement+`"}` || wire.Instructions != prompt ||
				wire.Model != credential.BailianResponsesModel || wire.Maximum != expectedOutputCap || wire.Reasoning.Effort != "none" ||
				wire.Store == nil || *wire.Store || wire.Background == nil || *wire.Background ||
				string(wire.Text) != format {
				return nil, fmt.Errorf("unexpected Qwen project plan request")
			}
			if estimate != nil {
				digest := sha256.Sum256(wire.Text)
				t.Logf("synthetic SDK wire: bytes=%d schema-format-sha256=%x max_output_tokens=%d", len(raw), digest, wire.Maximum)
			}
			qwenSends.Add(1)
			data := fmt.Sprintf(`{"id":"project-fixture","model":"qwen4-max","service_tier":"default","store":false,"background":false,"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`, result)
			switch failureState {
			case workstore.PlanInvalid:
				if wrongStages {
					break
				}
				data = fmt.Sprintf(`{"id":"project-fixture","model":"qwen4-max","service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":%d,"output_tokens":%d,"total_tokens":%d}}`,
					usageInput, usageOutput, usageInput+usageOutput)
			case workstore.PlanUnknown:
				data = strings.Replace(data, `,"total_tokens":30`, "", 1)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
	}
	product.definition.ID = agentconfig.ContentAgentID
	settler, err := points.NewGormModelInvocationRepository(owner, points.TransactionConfig{}, ledger, product)
	require.NoError(t, err)
	product.points = settler
	ledger.SetUsageSettler(settler)
	baseline := model
	baseline.Profile.PromptVersion, baseline.Profile.OutputSchemaVersion = "ai-workbench-chat-plan-v1", "ai-workbench-plan-decision-v1"
	chatDB := open("issue347", "ai_workbench_runtime", "plan-fixture")
	workbench, err := buildAIWorkbenchModule(ctx, AIWorkbenchDependencies{DB: chatDB, AllowedOrganizationIDs: []string{org},
		PlanningTextPolicies: map[string]governed.RoutePolicy{org: baseline}}, product)
	require.NoError(t, err)
	chat := workbench.(aiWorkbenchModule).application
	projects, err := buildProjectCenter(ctx, open("plan_projects", "ai_projects_runtime", "plan-fixture"), deps, auth, chat, nil, nil, nil)
	require.NoError(t, err)
	registry := modulecontract.NewRegistry()
	require.NoError(t, workbench.Register(registry))
	require.NoError(t, projects.Register(registry))
	server := httptest.NewServer(buildCurrentApplicationHTTPServer(registry.Routes(), deps).Handler)
	t.Cleanup(server.Close)

	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		return skillHTTP(t, server, method, path, actor, org, key, "", body, status)
	}
	var readiness struct{ Available bool }
	require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/project-plans", "", nil, 200), &readiness))
	require.True(t, readiness.Available)
	var choices struct {
		Options []struct{ Confirmation string }
	}
	require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/scopes?kind=general", "", nil, 200), &choices))
	require.Len(t, choices.Options, 1)
	var created struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), map[string]any{
		"scopeSelection": aiworkbench.ScopeSelection{Kind: "general"}, "scopeConfirmation": choices.Options[0].Confirmation,
	}, 200), &created))
	conversation := created.Conversation
	generationPath, key := workbenchChatBase+"/"+conversation.ID+"/project-plans", uuid.NewString()
	if estimate != nil {
		switch {
		case estimate.withdrawEvidence:
			limits := platform.BailianTextEvidence[0].PurposeLimits
			limits[len(limits)-1].ProjectPlanEstimate = nil
			require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/project-plans", "", nil, 200), &readiness))
			require.False(t, readiness.Available)
			call("POST", generationPath, key, map[string]string{"requirement": requirement}, http.StatusServiceUnavailable)
			call("GET", generationPath+"/"+key, "", nil, http.StatusNotFound)
			require.Zero(t, sends.Load()+qwenSends.Load())
			return
		case estimate.stopRisk:
			require.NoError(t, owner.Exec("UPDATE saas_model_text_risk_controls SET enabled=false").Error)
		}
	}
	revokedKey := "qwen-project-plan:" + uuid.NewString()
	call("POST", generationPath, revokedKey, map[string]string{"requirement": requirement}, http.StatusServiceUnavailable)
	call("GET", generationPath+"/"+revokedKey, "", nil, http.StatusNotFound)
	require.Zero(t, sends.Load(), "an old pilot key cannot send through the configured shared model")
	rejectedKey := uuid.NewString()
	tooLong := map[string]string{"requirement": strings.Repeat("a", 8192)}
	var rejected projectPlanView
	require.NoError(t, json.Unmarshal(call("POST", generationPath, rejectedKey, tooLong, 200), &rejected))
	require.Equal(t, "INPUT_LIMIT", rejected.State)
	require.JSONEq(t, string(call("GET", generationPath+"/"+rejectedKey, "", nil, 200)),
		string(call("POST", generationPath, rejectedKey, tooLong, 200)))
	require.Zero(t, sends.Load())
	require.Zero(t, qwenSends.Load(), "readiness, stale keys and rejected input cannot send")
	if qwenPilot {
		key = "qwen-project-plan:" + key
		pilot.Scope = qualified.BailianProjectPlanPilotScope{OrganizationID: org, ActorID: actor,
			MemberID: member, ConversationID: conversation.ID, CommandKey: key}
		platform.ProjectPlanPilot = pilot
		var offer projectPlanReadinessView
		readinessPath := workbenchChatBase + "/project-plans"
		require.NoError(t, json.Unmarshal(call("GET", readinessPath, "", nil, 200), &offer))
		require.True(t, offer.Available, "the shared model remains ready")
		require.Empty(t, offer.PilotKey)
		require.NoError(t, json.Unmarshal(call("GET", readinessPath+"?conversationId="+conversation.ID, "", nil, 200), &offer))
		require.True(t, offer.Available)
		require.Equal(t, key, offer.PilotKey)
		call("GET", generationPath+"/"+key, "", nil, 404)
		call("POST", generationPath, key, map[string]string{"requirement": "不同需求"}, http.StatusBadRequest)
		var other struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), map[string]any{
			"scopeSelection": aiworkbench.ScopeSelection{Kind: "general"}, "scopeConfirmation": choices.Options[0].Confirmation,
		}, 200), &other))
		require.NotEqual(t, conversation.ID, other.Conversation.ID)
		var otherOffer projectPlanReadinessView
		require.NoError(t, json.Unmarshal(call("GET", readinessPath+"?conversationId="+other.Conversation.ID, "", nil, 200), &otherOffer))
		require.Empty(t, otherOffer.PilotKey, "the grant is private to the prepared conversation")
		call("POST", workbenchChatBase+"/"+other.Conversation.ID+"/project-plans", key, map[string]string{"requirement": requirement}, 503)
		require.Zero(t, qwenSends.Load(), "readiness and mismatched input cannot send")
	}
	if estimate != nil && estimate.lowPoints {
		_, err := limit.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: aicapability.AIPointMicrounitV1,
			OrganizationID: org, MemberID: member, ActorID: actor, OperationID: "plan-fixture-low-limit", ExpectedVersion: initialMemberLimit.Version, Target: 0})
		require.NoError(t, err)
	}
	if sendProbe != nil {
		sendProbe.armed.Store(true)
	}
	var job projectPlanView
	if qwenPilot || estimate != nil && !estimate.lowTokens && !estimate.lowPoints && !estimate.stopRisk && !estimate.tightenAtSend {
		type result struct {
			status int
			raw    []byte
			err    error
		}
		responses := make(chan result, 2)
		payload, err := json.Marshal(map[string]string{"requirement": requirement})
		require.NoError(t, err)
		for range 2 {
			go func() {
				status, raw, err := acquisitionHTTPRequest(server, "POST", generationPath, actor, org, key, string(payload))
				responses <- result{status: status, raw: raw, err: err}
			}()
		}
		for range 2 {
			response := <-responses
			require.NoError(t, response.err)
			require.Equal(t, 200, response.status, string(response.raw))
		}
		require.NoError(t, json.Unmarshal(call("GET", generationPath+"/"+key, "", nil, 200), &job))
	} else {
		require.NoError(t, json.Unmarshal(call("POST", generationPath, key, map[string]string{"requirement": requirement}, 200), &job))
	}
	if qwenPilot {
		platform.ProjectPlanPilot = nil
	}
	if estimate != nil && (estimate.lowTokens || estimate.lowPoints || estimate.stopRisk || estimate.tightenAtSend) {
		if sent := sends.Load() + qwenSends.Load(); sent != 0 {
			t.Errorf("insufficient budget or stopped risk must prevent model dispatch, got %d sends", sent)
		}
		var invocationCount int64
		require.NoError(t, owner.Table("ai_invocations").
			Where("operation=?", projectPlanOperation).Count(&invocationCount).Error)
		var balance struct{ Reserved, Consumed int64 }
		require.NoError(t, owner.Table("saas_organization_resource_buckets").
			Select("reserved, consumed").Where("organization_id=? AND resource_type='ai_point'", org).Take(&balance).Error)
		if sendProbe != nil {
			require.True(t, sendProbe.tightened.Load(), "purpose costs only changed after the original reservation")
			require.EqualValues(t, 1, invocationCount)
		}
		if invocationCount != 0 && !estimate.stopRisk && !estimate.tightenAtSend || balance.Reserved != 0 || balance.Consumed != 0 {
			t.Errorf("preflight rejection must leave no invocation or charges, got invocations=%d reserved=%d consumed=%d micropoints",
				invocationCount, balance.Reserved, balance.Consumed)
		}

		if job.State != workstore.PlanNotSent || job.Draft != nil {
			t.Errorf("request must retain the unsent receipt, got state %q", job.State)
		}
		require.JSONEq(t, string(call("POST", generationPath, key, map[string]string{"requirement": requirement}, 200)),
			string(call("GET", generationPath+"/"+key, "", nil, 200)))
		return
	}

	if failureState != "" {
		require.Equal(t, "PROCESSING", job.State)
		require.Nil(t, job.Draft)
		// Move only the test row beyond the existing recovery window.
		require.NoError(t, owner.Exec(`UPDATE ai_workbench.project_plan_drafts
			SET created_at=created_at-interval '2 minutes', deadline=deadline-interval '2 minutes', expires_at=expires_at-interval '2 minutes'
			WHERE id=?`, job.ID).Error)
		require.NoError(t, json.Unmarshal(call("GET", generationPath+"/"+key, "", nil, 200), &job))
		require.Equal(t, failureState, job.State)
		require.Nil(t, job.Draft)
	} else {
		require.Equal(t, "COMPLETE", job.State)
		require.NotNil(t, job.Draft)
	}
	require.JSONEq(t, string(call("POST", generationPath, key, map[string]string{"requirement": requirement}, 200)),
		string(call("GET", generationPath+"/"+key, "", nil, 200)))
	require.EqualValues(t, 1, sends.Load()+qwenSends.Load())

	if failureState == "" {
		confirm := projecthttp.Base + "/from-chat/" + conversation.ID + "/" + job.ID
		job.Draft.Title = "已核对的" + job.Draft.Title
		if qwenPilot {
			require.Len(t, job.Draft.Plan.Stages, 2)
			require.Equal(t, "拟写英文标题", job.Draft.Plan.Stages[0].Title)
			require.Equal(t, "拟写英文卖点", job.Draft.Plan.Stages[1].Title)
			job.Draft.Plan.Stages[1].Title = "拟写并审核英文卖点"
		}
		if qwenOptional {
			require.Len(t, job.Draft.Plan.Stages, 3)
			job.Draft.Plan.Stages[1].Title = "整理和比较候选商品"
		}
		var receipt pc.Receipt
		require.NoError(t, json.Unmarshal(call("POST", confirm, job.ID, job.Draft, 200), &receipt))
		var repeated pc.Receipt
		require.NoError(t, json.Unmarshal(call("POST", confirm, job.ID, job.Draft, 200), &repeated))
		require.Equal(t, receipt.ID, repeated.ID)
		var replay pc.Receipt
		require.NoError(t, json.Unmarshal(call("GET", confirm, "", nil, 200), &replay))
		require.Equal(t, receipt.ID, replay.ID)
		var saved pc.View
		require.NoError(t, json.Unmarshal(call("GET", projecthttp.Base+"/"+receipt.ID, "", nil, 200), &saved))
		require.Equal(t, job.Draft.Title, saved.Title)
		require.Equal(t, &job.Draft.Plan, saved.Plan)
		require.Zero(t, saved.TaskTotal)
		require.Len(t, saved.References, 1)
		require.Equal(t, conversation.ID, saved.References[0].TargetID)
	}
	if qwenPilot || qwenOptional {
		require.EqualValues(t, 1, qwenSends.Load())
		require.Zero(t, sends.Load())
		var draft workstore.ProjectPlanDraft
		require.NoError(t, owner.Where("id=?", job.ID).Take(&draft).Error)
		require.Positive(t, draft.MaximumPoints)
		require.LessOrEqual(t, draft.MaximumPoints, int64(7_168_000))
	} else {
		require.EqualValues(t, 1, sends.Load())
	}
	var invocation struct {
		Outcome     string
		UsageKnown  bool
		TotalTokens int
	}
	invocations := owner.Table("ai_invocations").Where("operation=?", projectPlanOperation)
	require.NoError(t, invocations.Take(&invocation).Error)
	var invocationCount int64
	require.NoError(t, invocations.Count(&invocationCount).Error)
	require.EqualValues(t, 1, invocationCount)
	var balance struct{ Reserved, Consumed int64 }
	require.NoError(t, owner.Table("saas_organization_resource_buckets").Select("reserved, consumed").
		Where("organization_id=? AND resource_type='ai_point'", org).Take(&balance).Error)
	if failureState == workstore.PlanUnknown {
		require.Equal(t, string(aicapability.InvocationDispatched), invocation.Outcome)
		require.False(t, invocation.UsageKnown)
		var draft workstore.ProjectPlanDraft
		require.NoError(t, owner.Where("id=?", job.ID).Take(&draft).Error)
		require.Positive(t, draft.MaximumPoints)
		if pilot != nil {
			require.LessOrEqual(t, draft.MaximumPoints, pilot.MaximumMicropoints)
		}
		if estimate != nil {
			var active int
			require.NoError(t, owner.Raw("SELECT count(*) FROM saas_model_text_risk_holds WHERE closed_at IS NULL").Scan(&active).Error)
			require.Equal(t, 1, active)
		}
		require.Equal(t, draft.MaximumPoints, balance.Reserved)
		require.Zero(t, balance.Consumed)
		return
	}
	expectedOutcome := aicapability.InvocationSucceeded
	if failureState == workstore.PlanInvalid {
		expectedOutcome = aicapability.InvocationUsageObservedFailed
	}
	require.Equal(t, string(expectedOutcome), invocation.Outcome)
	require.True(t, invocation.UsageKnown)
	require.Equal(t, usageInput+usageOutput, invocation.TotalTokens)
	require.Zero(t, balance.Reserved)
	expectedCharge, err := expectedTariff.ReserveTextMicropoints(int64(usageInput), int64(usageOutput))
	require.NoError(t, err)
	require.Positive(t, expectedCharge)
	require.Equal(t, expectedCharge, balance.Consumed)
}

func configureOptionalProjectPlanFixture(t *testing.T, db *gorm.DB, provider *descriptionPilotFixture, platform *qualified.PlatformChannels, org, shortRevision, priceID string, project governed.RoutePolicy, estimate *qualified.BailianProjectPlanEstimate) qualified.SharedTextReader {
	t.Helper()
	ctx := context.Background()
	meta := provider.meta
	publication := provider.revisions[d.PlatformChannelScope(meta.ConnectionID)].Payload.PlatformChannel
	require.NoError(t, publication.SetTextModel(d.PlatformTextModelInput{
		Model: credential.BailianResponsesModel, PriceID: priceID, Organizations: []string{org},
	}, "optional-project-plan-fixture"))
	chat, skill := aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchSkillAuthoring
	ordinary := project
	ordinary.Profile.PromptVersion = "ordinary-fixture"
	ordinary.Profile.OutputSchemaVersion = "ordinary-fixture"
	ordinary.Profile.MaximumPromptTokens = 2400
	ordinary.Profile.MaximumCompletionTokens = 400
	definition := func(op aicapability.Operation, route *governed.RoutePolicy) qualified.Definition {
		return qualified.Definition{Scope: d.Scope{OrganizationID: org, Capability: string(op)}, Text: route,
			ConnectionID: project.Profile.ConnectionID, ReferenceVersion: "fixture-anchors-v1", PriceID: priceID,
			MaximumCostMicros: 300_000, MaximumMicropoints: 7_168_000, OptionalProjectPlan: op == projectPlanOperation,
			RequireProjectPlanEstimate: op == projectPlanOperation && estimate != nil}
	}
	catalog, err := qualified.NewCatalog([]qualified.Definition{
		definition(chat, &ordinary), definition(skill, &ordinary), definition(projectPlanOperation, &project),
	})
	require.NoError(t, err)
	platform.Catalog.Catalog, platform.Catalog.Managed.Catalog = catalog, catalog
	platform.Catalog.Platform, platform.Catalog.Credentials = platform, provider
	platform.BailianTextEvidence = []qualified.BailianTextEvidence{{
		StandardResponsesTextEvidence: qualified.StandardResponsesTextEvidence{
			ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference, Model: credential.BailianResponsesModel,
			ServiceTier: "default", Version: "project-plan-fixture", Purposes: []aicapability.Operation{chat, skill, projectPlanOperation},
			MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024,
		},
		EndpointDigest: meta.EndpointDigest, ShortTaskVerificationRevision: shortRevision,
		PurposeLimits: []qualified.BailianTextPurposeLimit{
			{Operation: chat, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
			{Operation: skill, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
			{Operation: projectPlanOperation, MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024, ProjectPlanEstimate: estimate},
		},
	}}
	require.NoError(t, routestore.InstallSchema(ctx, db))
	repo, err := routestore.New(db)
	require.NoError(t, err)
	models := &d.SharedModelService{Repository: repo, Catalog: platform.Catalog}
	ref := publication.TextModels[0].Reference(meta.ConnectionID)
	qualification, err := platform.Catalog.QualifyModel(ctx, org, d.ModelCategoryText, ref)
	require.NoError(t, err)
	require.True(t, qualification.Ready, qualification.Reason)
	choice, err := qualification.TextChoiceToken()
	require.NoError(t, err)
	_, err = models.ChooseText(ctx, org, "fixture-admin", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: d.NoRevision, Reference: ref, Quote: choice,
	})
	require.NoError(t, err)
	return qualified.SharedTextReader{Service: models}
}

type projectPlanTestPolicies struct {
	key    governed.RouteKey
	policy governed.RoutePolicy
}

func (p projectPlanTestPolicies) ReadPolicy(_ context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if p.key != key {
		return governed.RoutePolicy{}, governed.ErrNotDispatched
	}
	return p.policy, nil
}

type projectPlanSendLimitProbe struct {
	governed.RoutePolicyReader
	db           *gorm.DB
	organization string
	armed        atomic.Bool
	tightened    atomic.Bool
}

func (p *projectPlanSendLimitProbe) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	policy, err := p.RoutePolicyReader.ReadPolicy(ctx, key)
	if err != nil || !p.armed.Load() || key.Operation != projectPlanOperation {
		return policy, err
	}
	var reserved int64
	err = p.db.WithContext(ctx).Raw("SELECT reserved FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", p.organization).Scan(&reserved).Error
	if reserved > 0 {
		p.tightened.Store(true)
		policy.TextPurposeSpendLimits.MaximumCostMicros = 1
	}
	return policy, err
}
