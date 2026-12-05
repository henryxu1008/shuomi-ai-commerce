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
	kernelmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/kernel/module"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

func TestChatProjectPlanHTTPThroughOwners(t *testing.T) {
	t.Run("shared text", func(t *testing.T) { testChatProjectPlanHTTPThroughOwners(t, false) })
	t.Run("Qwen project pilot", func(t *testing.T) { testChatProjectPlanHTTPThroughOwners(t, true) })
}

func testChatProjectPlanHTTPThroughOwners(t *testing.T, qwenPilot bool) {
	t.Helper()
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
	_, err = limit.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: aicapability.AIPointMicrounitV1,
		OrganizationID: org, MemberID: member, ActorID: actor, OperationID: "plan-fixture-limit", Target: 10000000})
	require.NoError(t, err)
	require.NoError(t, owner.Exec(`INSERT INTO saas_organization_resource_buckets
		(quantity_unit,organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at)
		VALUES (?,?, 'ai_point',10000000,0,0,0,?,?)`, aicapability.AIPointMicrounitV1, org, now, now).Error)

	const requirement = "规划美国市场杯子选品项目"
	const result = `{"title":"美国市场杯子选品","goal":"核实候选商品","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"整理候选","description":"对照容量和价格"}],"unverified":["品牌资料"]}}`
	var sends, qwenSends atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	expectedTariff := model.Profile.OfficialTariff
	if qwenPilot {
		f := newBailianWorkbenchFixture(t, channels)
		verification := f.revisions[d.BailianVerificationScope(f.meta.ConnectionID, f.meta.Reference)]
		price := f.revisions[d.PlatformPricesScope()].Payload.PlatformPrices
		expectedTariff, err = price.Resolve(verification.Payload.BailianVerification.PriceID, credential.BailianResponsesModel, f.meta.Channel, time.Now())
		require.NoError(t, err)
		digest := sha256.Sum256([]byte(requirement))
		pilot = &qualified.BailianProjectPlanPilot{ConnectionID: f.meta.ConnectionID, CredentialReference: f.meta.Reference,
			EndpointDigest: f.meta.EndpointDigest, VerificationRevision: verification.ID,
			PriceID: verification.Payload.BailianVerification.PriceID, PriceVersion: expectedTariff.PriceVersion,
			MaximumMicropoints: 7_168_000, RequirementDigest: hex.EncodeToString(digest[:]),
			StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute)}
		platform = &qualified.PlatformChannels{Reader: f, BailianResponsesRegistration: true, VerificationSecrets: f,
			ProjectPlanPilotMaximumCostMicros: 300_000,
			Catalog:                           &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Metadata: f, Registrations: f}, Prices: &d.PlatformPricesService{Repository: f}}}
		product.config.PlatformChannels = platform
		product.config.ChannelCredentials = f
		product.config.TextTransport = acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
			var wire struct {
				Input, Instructions, Model string
				Maximum                    int `json:"max_output_tokens"`
				Store, Background          bool
			}
			if r.Method != "POST" || r.URL.String() != f.meta.BaseURL+"/responses" ||
				r.Header.Get("Authorization") != "Bearer pilot-fixture-key" || json.NewDecoder(r.Body).Decode(&wire) != nil ||
				wire.Input != `{"requirement":"`+requirement+`"}` || wire.Instructions != projectPlanSystem ||
				wire.Model != credential.BailianResponsesModel || wire.Maximum != 1024 || wire.Store || wire.Background {
				return nil, fmt.Errorf("unexpected Qwen project plan request")
			}
			qwenSends.Add(1)
			data := fmt.Sprintf(`{"id":"project-fixture","model":"qwen4-max","service_tier":"default","store":false,"background":false,"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`, result)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
		})
	}
	product.definition.ID = agentconfig.ContentAgentID
	settler, err := points.NewGormModelInvocationRepository(owner, points.TransactionConfig{}, ledger, product)
	require.NoError(t, err)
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
	registry := kernelmodule.NewRegistry()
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
	var job projectPlanView
	if qwenPilot {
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
	require.Equal(t, "COMPLETE", job.State)
	require.NotNil(t, job.Draft)
	if qwenPilot {
		platform.ProjectPlanPilot = nil
	}
	require.JSONEq(t, string(call("POST", generationPath, key, map[string]string{"requirement": requirement}, 200)),
		string(call("GET", generationPath+"/"+key, "", nil, 200)))
	require.EqualValues(t, 1, sends.Load()+qwenSends.Load())

	confirm := projecthttp.Base + "/from-chat/" + conversation.ID + "/" + job.ID
	job.Draft.Title = "已核对的美国市场杯子选品"
	var receipt pc.Receipt
	require.NoError(t, json.Unmarshal(call("POST", confirm, job.ID, job.Draft, 200), &receipt))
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
	if qwenPilot {
		require.EqualValues(t, 1, qwenSends.Load())
		require.Zero(t, sends.Load())
	} else {
		require.EqualValues(t, 1, sends.Load())
	}
	var invocations int64
	require.NoError(t, owner.Table("ai_invocations").Where("operation=? AND total_tokens=30", projectPlanOperation).Count(&invocations).Error)
	require.EqualValues(t, 1, invocations)
	var balance struct{ Reserved, Consumed int64 }
	require.NoError(t, owner.Table("saas_organization_resource_buckets").Select("reserved, consumed").
		Where("organization_id=? AND resource_type='ai_point'", org).Take(&balance).Error)
	require.Zero(t, balance.Reserved)
	expectedCharge, err := expectedTariff.ReserveTextMicropoints(20, 10)
	require.NoError(t, err)
	require.Positive(t, expectedCharge)
	require.Equal(t, expectedCharge, balance.Consumed)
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
