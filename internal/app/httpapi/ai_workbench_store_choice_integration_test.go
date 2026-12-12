package httpapi

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	routefacts "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type storeChoiceFixtureTransport func(*http.Request) (*http.Response, error)

func (f storeChoiceFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type storeChoiceFixtureAuthority struct {
	routefacts.Repository
	credential.RegistrationReader
	metadata    credential.Metadata
	prices      routefacts.PlatformPricesSnapshot
	legacy      atomic.Bool
	revoked     atomic.Bool
	alias       atomic.Bool
	staticAlias atomic.Bool
}

const storeChoiceFixtureAlias = "uc-bbbbbbbb-bbbb-8bbb-bbbb-bbbbbbbbbbbb"
const storeChoiceFixtureStaticAlias = "legacy-static-choice-fixture"

func (f *storeChoiceFixtureAuthority) Current(_ context.Context, scope routefacts.Scope) (routefacts.Revision, error) {
	if scope == routefacts.PlatformPricesScope() {
		return routefacts.Revision{Scope: scope, SchemaVersion: 1, Payload: routefacts.Payload{PlatformPrices: &f.prices}}, nil
	}
	if f.legacy.Load() && scope == routefacts.PlatformChannelScope(f.metadata.ConnectionID) {
		return routefacts.Revision{Scope: scope, SchemaVersion: 1}, nil
	}
	return routefacts.Revision{}, routefacts.ErrNotFound
}

func (f *storeChoiceFixtureAuthority) Registrations(context.Context, string) ([]credential.Registration, error) {
	registrations := []credential.Registration{{OrganizationID: credential.PlatformOwner, ConnectionID: f.metadata.ConnectionID}}
	if f.alias.Load() {
		registrations = append(registrations, credential.Registration{OrganizationID: credential.PlatformOwner, ConnectionID: storeChoiceFixtureAlias})
	}
	return registrations, nil
}

func (f *storeChoiceFixtureAuthority) Metadata(_ context.Context, _ string, connection string) (credential.Metadata, error) {
	meta := f.metadata
	if connection == storeChoiceFixtureAlias {
		meta.ConnectionID = connection
	}
	if connection == storeChoiceFixtureStaticAlias {
		meta.ConnectionID = connection
		meta.Enabled = f.staticAlias.Load()
	}
	return meta, nil
}

func (f *storeChoiceFixtureAuthority) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	if f.revoked.Load() {
		return credential.Secret{}, credential.ErrChanged
	}
	return credential.Secret{Metadata: f.metadata, APIKey: "synthetic-never-sent"}, nil
}

type storeChoiceFixtureLostReceipt struct {
	aicapability.InvocationUsageSettler
}

func (f storeChoiceFixtureLostReceipt) SettleAIInvocationUsage(ctx context.Context, org, member, id string, usage int64, at time.Time) error {
	if err := f.InvocationUsageSettler.SettleAIInvocationUsage(ctx, org, member, id, usage, at); err != nil {
		return err
	}
	return errors.New("fixture lost settlement acknowledgement")
}

func storeChoiceFixtureWorkbenchDB(t *testing.T, owner *gorm.DB) *gorm.DB {
	t.Helper()
	require.NoError(t, workstore.InstallSchema(owner))
	require.NoError(t, owner.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='ai_workbench_runtime') THEN CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$`).Error)
	require.NoError(t, owner.Exec("ALTER ROLE ai_workbench_runtime PASSWORD 'choice-http-fixture'").Error)
	require.NoError(t, workstore.GrantRuntime(owner, "ai_workbench_runtime"))
	var database string
	require.NoError(t, owner.Raw("SELECT current_database()").Scan(&database).Error)
	require.NoError(t, owner.Exec("GRANT CONNECT ON DATABASE "+database+" TO ai_workbench_runtime").Error)
	db, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+database+" user=ai_workbench_runtime password=choice-http-fixture"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return db
}

func TestStoreRouteChoiceReplayPolicyKeepsChatTurnContract(t *testing.T) {
	router := &workbenchStoreRouter{choice: func(context.Context, string) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
		return governed.QualifiedRoute{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}}
	turnGateway := chatTurnGateway{workbenchStoreRouter: router}
	require.False(t, turnGateway.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{TurnInput: json.RawMessage(`{"version":1}`)}))
	require.True(t, router.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{}), "an old standalone intent can only read its original receipt after the switch")
	snapshot, err := json.Marshal(storeRouteChoiceSnapshot{Version: storeRouteChoiceSnapshotVersion})
	require.NoError(t, err)
	require.True(t, (&workbenchStoreRouter{}).ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{ModelProfile: snapshot}), "a frozen Choice command stays read-only when its route is removed")
}

func TestStoreRouteChoiceHTTPUsesOriginalOwners(t *testing.T) {
	testStoreRouteChoiceHTTPUsesOriginalOwners(t, false, false)
}

func TestStoreRouteChoiceSystemOneHTTPUsesOriginalOwners(t *testing.T) {
	testStoreRouteChoiceHTTPUsesOriginalOwners(t, true, false)
}

func TestStoreRouteChoiceSystemOneIntentOnlyHTTPUsesOriginalOwners(t *testing.T) {
	testStoreRouteChoiceHTTPUsesOriginalOwners(t, true, true)
}

func testStoreRouteChoiceHTTPUsesOriginalOwners(t *testing.T, systemOne, intentOnly bool) {
	t.Helper()
	chat, invocation, resource := newAcquisitionHTTPFixture(t), newAcquisitionHTTPFixture(t), newAcquisitionHTTPFixture(t)
	ctx := t.Context()
	workbenchDB := storeChoiceFixtureWorkbenchDB(t, chat.owner)
	require.NoError(t, aistore.AutoMigrateInvocationLedger(invocation.owner))
	unprepared, err := aistore.NewStartupInvocationRecorder(ctx, invocation.owner)
	require.NoError(t, err)
	require.False(t, unprepared.SharedPlatformDispatchPrepared(ctx))
	for _, ddl := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
	} {
		require.NoError(t, invocation.owner.Exec(ddl).Error)
	}
	recorder, err := aistore.NewStartupInvocationRecorder(ctx, invocation.owner)
	require.NoError(t, err)
	require.True(t, recorder.SharedPlatformDispatchPrepared(ctx))
	require.NoError(t, resourceadapter.AutoMigrate(resource.owner))
	limits, err := resourceadapter.NewGormMemberLimitRepository(resource.owner, resourceadapter.TransactionConfig{})
	require.NoError(t, err)
	const funding = int64(100_000)
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{
		UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: "B", MemberID: "member-B-admin",
		ActorID: "admin", OperationID: "intent-fixture-limit", Target: funding,
	})
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, resource.owner.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit, organization_id, resource_type, available, allocated, reserved, consumed, created_at, updated_at) VALUES (?, ?, ?, ?, 0, 0, 0, ?, ?)", aicapability.AIPointMicrounitV1, "B", "ai_point", funding, now, now).Error)

	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	grants := &conversationOnlyGrants{base: chat.grants}
	deps.organizationResolver = workbenchcontext.NewResolver(grants, "project", "v1", nil)
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	auth.SetRolePolicyReader(grants)
	deps.authorizer = auth
	parent := &productAgentApplication{
		config: ProductAgentDependencies{
			Enabled: true, RunDB: invocation.owner, Ledger: recorder, PointAccountingDB: resource.owner,
			AllowedOrganizationIDs: []string{"B"}, Limits: agent.Limits{Currency: "CNY"},
		},
		resolver: deps.organizationResolver, authorizer: auth,
		textAdmission: governed.NewBoundedAdmission(),
	}
	parent.definition.ID = agentconfig.ContentAgentID
	points, err := resourceadapter.NewGormModelInvocationRepository(resource.owner, resourceadapter.TransactionConfig{}, recorder, parent)
	require.NoError(t, err)
	parent.points = points
	recorder.SetUsageSettler(points)
	tariff := aicapability.OfficialModelTariff{
		UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "fixture-choice-price", FXVersion: "fixture-fx",
		Model: "synthetic-choice", Channel: "fixture-platform", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
		UsageVersion: aicapability.DecisionChoiceUsageV1,
		Rates:        aicapability.OfficialModelRates{InputText: 20_000, CachedInputText: 5_000, CacheWriteInputText: 40_000},
	}
	const openAIAnswer = `{"type":"choice","name":"intent","choice":"CLARIFY","confidence":0.7,"probabilities":[{"value":"STORE_OVERVIEW_ACTIVE","probability":0.1},{"value":"STORE_OVERVIEW_ALL_NON_DELETED","probability":0.1},{"value":"PRODUCT_TASK","probability":0.1},{"value":"CLARIFY","probability":0.7}]}`
	usage := `{"input_tokens":120,"input_tokens_details":{"cached_tokens":10,"cache_write_tokens":20},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":5},"total_tokens":126}`
	answers := "[" + openAIAnswer + "]"
	provider, credentialChannel, priceChannel, region := "openai", credential.OfficialOpenAIChannel, credential.OfficialOpenAIChannel, "global"
	endpoint, pathSuffix, sourceURL := credential.OfficialOpenAIBaseURL, "/decisions", "https://developers.openai.com/api/docs/guides/decisions"
	var expectedActual int64 = 265
	if systemOne {
		provider, credentialChannel = credential.BailianResponsesProvider, credential.BailianResponsesChannel
		priceChannel, region = aicapability.BailianSystemOneChoiceAdapter, credential.BailianResponsesRegion
		endpoint, pathSuffix = "https://fixture-c2.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "/systemone"
		sourceURL = "https://help.aliyun.com/zh/model-studio/decision-model-stable"
		tariff.Model, tariff.UsageVersion = aicapability.BailianSystemOneChoiceModel, aicapability.BailianSystemOneChoiceUsageV1
		tariff.Rates = aicapability.OfficialModelRates{InputText: 300_000}
		answers = `{"intent":{"type":"choice","choice":"CLARIFY","confidence":0.7}}`
		usage = `{"input_tokens":125}`
		expectedActual = 3750
	}
	profile := aicapability.ModelProfile{
		BillingMode: aicapability.ModelPlatformPoints, ClientName: "fixture-choice", ConnectionID: "fixture-alias", ProviderID: "openai",
		ModelID: tariff.Model, AdapterKind: aicapability.StoreRouteDecisionAdapter, EndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL),
		CredentialVersion: "fixture-key-version", RoutingPolicyVersion: "fixture-route-version", AdapterPolicyVersion: "fixture-adapter",
		PromptVersion: aicapability.StoreRouteDecisionPromptVersion, OutputSchemaVersion: aicapability.StoreRouteDecisionSchemaVersion,
		UsageMappingVersion: tariff.UsageVersion, CostPricingVersion: tariff.PriceVersion, OfficialTariff: tariff, Currency: tariff.Currency,
		MaximumPromptTokens: 16_384, MaximumInputBytes: 8192, MaximumOutputBytes: 8192, DeadlineBound: 10 * time.Second,
	}
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	connection := "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa"
	publication, err := routefacts.FreezePlatformPrices(routefacts.PlatformPricesInput{Prices: []routefacts.PublishedModelPrice{{
		PlatformConnectionID: connection, Region: region, ServiceType: "standard-sync", ID: "fixture-choice", Provider: provider,
		Channel: priceChannel, Model: tariff.Model, Currency: tariff.Currency, UsageVersion: tariff.UsageVersion, Rates: tariff.Rates,
		SourceURL: sourceURL, VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour),
	}}}, "fixture-choice-publication", nil, now)
	require.NoError(t, err)
	authority := &storeChoiceFixtureAuthority{prices: publication, metadata: credential.Metadata{
		OrganizationID: credential.PlatformOwner, ConnectionID: connection, Account: policy.Account,
		Provider: provider, Channel: credentialChannel, Region: region, BaseURL: endpoint,
		Reference: profile.CredentialVersion, Enabled: true, KeyPresent: true,
	}}
	management, err := credential.NewManagement(authority, nil, []credential.ConnectionDefinition{{
		OrganizationID: credential.PlatformOwner, ConnectionID: storeChoiceFixtureStaticAlias,
		Provider: provider, Channel: credentialChannel, Region: region, BaseURL: endpoint,
	}})
	require.NoError(t, err)
	parent.config.PlatformChannels = &qualified.PlatformChannels{Reader: authority, VerificationSecrets: authority,
		Management: management.WithRegistrations(authority, nil), Catalog: &qualified.SharedCatalog{Prices: &routefacts.PlatformPricesService{Repository: authority}}}
	binding := &qualified.StoreRouteChoiceBinding{Organizations: []string{"B"}, ConnectionID: connection, CredentialVersion: profile.CredentialVersion,
		Model: tariff.Model, PriceID: "fixture-choice", Qualification: "fixture-use-qualification", ValidUntil: now.Add(time.Hour),
		MaximumTokens: profile.MaximumPromptTokens, MaximumBytes: profile.MaximumInputBytes, ResponseBytes: profile.MaximumOutputBytes, DeadlineSeconds: 10, Policy: policy}
	if systemOne {
		binding.SystemOne = &qualified.BailianSystemOneChoiceEvidence{
			Version: binding.Qualification, ConnectionID: binding.ConnectionID, CredentialVersion: binding.CredentialVersion,
			Account: policy.Account, EndpointDigest: governed.EndpointIdentityDigest(endpoint), PriceVersion: publication.Prices[0].Version,
		}
	}
	var mode, sends atomic.Int32
	entered, released := make(chan struct{}, 1), make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(released) }) }
	t.Cleanup(release)
	setAvailable := func(value int64) error {
		return resource.owner.Exec("UPDATE saas_organization_resource_buckets SET available=? WHERE organization_id=? AND resource_type='ai_point'", value, "B").Error
	}
	choiceTransport := storeChoiceFixtureTransport(func(req *http.Request) (*http.Response, error) {
		sends.Add(1)
		raw, err := io.ReadAll(req.Body)
		var wire map[string]json.RawMessage
		if err != nil || req.Method != http.MethodPost || req.URL.String() != endpoint+pathSuffix ||
			json.Unmarshal(raw, &wire) != nil || len(wire["questions"]) == 0 || wire["max_output_tokens"] != nil || wire["budget"] != nil {
			return nil, errors.New("unexpected Choice SDK request")
		}
		value := usage
		switch mode.Load() {
		case 1:
			if err = setAvailable(0); err != nil {
				return nil, err
			}
		case 2:
			value = "null"
		case 3:
			entered <- struct{}{}
			select {
			case <-released:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
		}
		body := `{"model":"` + tariff.Model + `","request_id":"fixture-systemone","answers":` + answers + `,"usage":` + value + `}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"req_fixture"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	plannerProfile := aicapability.ModelProfile{
		ClientName: "fixture-planner", ProviderID: "openai", ModelID: "fixture-planner", AdapterKind: "openai-compatible",
		RoutingPolicyVersion: "fixture-plan-policy", AdapterPolicyVersion: "fixture-plan-adapter", UsageMappingVersion: "fixture-plan-usage",
		PromptVersion: "ai-workbench-chat-plan-v1", OutputSchemaVersion: "ai-workbench-plan-decision-v1",
		CostPricingVersion: "fixture-plan-price", Currency: "CNY", InputMicrosPerMillion: 1, OutputMicrosPerMillion: 1,
		MaximumPromptTokens: 1024, MaximumCompletionTokens: 256, MaximumInputBytes: 1024, MaximumOutputBytes: 1024, DeadlineBound: time.Second,
	}
	config := AIWorkbenchDependencies{
		DB: workbenchDB, ChatTurnsEnabled: true, AllowedOrganizationIDs: []string{"B"}, StoreRouteChoice: binding,
		PlanningTextPolicies: map[string]governed.RoutePolicy{"B": {Profile: plannerProfile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest}},
	}
	appParent := parent
	if intentOnly {
		appParent = nil
		config.ChatTurnsEnabled = false
		config.PlanningTextPolicies = nil
		config.resolver, config.authorizer = deps.organizationResolver, auth
		config.StoreRouteChoiceRuntime = &StoreRouteChoiceRuntimeDependencies{
			Ledger: recorder, PlatformChannels: parent.config.PlatformChannels,
		}
		config.storeRouteChoiceAccountingDB = resource.owner
	}
	disabled, err := buildAIWorkbenchApplication(ctx, config, appParent)
	require.NoError(t, err)
	require.Equal(t, string(governed.RouteUnavailable), (aiWorkbenchModule{application: disabled}).StoreRouteReadiness(ctx, "B"))
	var genericSends atomic.Int32
	parent.config.TextTransport = storeChoiceFixtureTransport(func(*http.Request) (*http.Response, error) {
		genericSends.Add(1)
		return nil, errors.New("general text transport must be unused")
	})
	openChat := func(app *aiWorkbenchApplication) (*httptest.Server, aiworkbench.Conversation) {
		server := httptest.NewServer(buildCurrentApplicationHTTPServer(aiWorkbenchRoutes(app), deps).Handler)
		t.Cleanup(server.Close)
		created := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), created)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		var response struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(raw, &response))
		return server, response.Conversation
	}
	genericOnly, err := buildAIWorkbenchApplication(ctx, config, appParent)
	require.NoError(t, err)
	genericServer, genericConversation := openChat(genericOnly)
	code, raw, err := acquisitionHTTPRequest(genericServer, "POST", workbenchChatBase+"/"+genericConversation.ID+"/intent", "admin", "B", uuid.NewString(), `{"content":"我有几个店铺"}`)
	require.NoError(t, err)
	require.Zero(t, genericSends.Load(), "Choice must never use the general text transport")
	require.Equal(t, http.StatusOK, code, string(raw))
	require.Contains(t, string(raw), "FAILED_BEFORE_DISPATCH")
	require.Equal(t, string(governed.RouteUnavailable), (aiWorkbenchModule{application: genericOnly}).StoreRouteReadiness(ctx, "B"))
	var disabledInvocations int64
	require.NoError(t, invocation.owner.Raw("SELECT COUNT(*) FROM public.ai_invocations").Scan(&disabledInvocations).Error)
	require.Zero(t, disabledInvocations)

	var payerAdmitted atomic.Bool
	config.storeRouteChoiceOfflineTransport = choiceTransport
	if systemOne {
		unqualified := config
		missingEvidence := *binding
		missingEvidence.SystemOne = nil
		unqualified.StoreRouteChoice = &missingEvidence
		_, err := buildAIWorkbenchApplication(ctx, unqualified, appParent)
		require.ErrorIs(t, err, aiworkbench.ErrUnavailable)

		staleBinding, staleEvidence := *binding, *binding.SystemOne
		staleEvidence.PriceVersion = "fixture-revoked-price-version"
		staleBinding.SystemOne = &staleEvidence
		unqualified.StoreRouteChoice = &staleBinding
		staleApp, err := buildAIWorkbenchApplication(ctx, unqualified, appParent)
		require.NoError(t, err)
		staleServer, staleConversation := openChat(staleApp)
		code, raw, err := acquisitionHTTPRequest(staleServer, "POST", workbenchChatBase+"/"+staleConversation.ID+"/intent", "admin", "B", uuid.NewString(), `{"content":"我有几个店铺"}`)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		require.Contains(t, string(raw), "FAILED_BEFORE_DISPATCH")
		require.Zero(t, sends.Load())
		config.storeRouteChoiceOfflineTransport = nil
		expectedEvidence := *binding.SystemOne
		config.AuthorizeBailianStoreRouteChoice = func(_ context.Context, org string, evidence qualified.BailianSystemOneChoiceEvidence) error {
			if !payerAdmitted.Load() || org != "B" || evidence != expectedEvidence {
				return aiworkbench.ErrUnavailable
			}
			return nil
		}
	}
	app, err := buildAIWorkbenchApplication(ctx, config, appParent)
	require.NoError(t, err)
	if systemOne {
		router := app.storeRoute.Gateway.(*workbenchStoreRouter)
		require.NotNil(t, router.choiceExecutor, "server admission installs the registered sender")
		transport, ok := router.choiceExecutor.BaseTransport.(*http.Transport)
		require.True(t, ok)
		require.Nil(t, transport.Proxy)
		require.NotNil(t, transport.DialContext)
		require.Nil(t, transport.DialTLSContext)
		// Keep the application-created transport and SDK. Its only dial target
		// in the fixture is this local TLS server.
		provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.URL.Scheme, r.URL.Host = "https", r.Host
			res, err := choiceTransport.RoundTrip(r)
			if err != nil {
				http.Error(w, "invalid fixture request", http.StatusBadRequest)
				return
			}
			defer res.Body.Close()
			for name, values := range res.Header {
				w.Header()[name] = values
			}
			w.WriteHeader(res.StatusCode)
			_, _ = io.Copy(w, res.Body)
		}))
		t.Cleanup(provider.Close)
		t.Cleanup(transport.CloseIdleConnections)
		tlsConfig := provider.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		tlsConfig.ServerName = "127.0.0.1"
		dialer := tls.Dialer{Config: tlsConfig}
		transport.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, provider.Listener.Addr().String())
		}
		require.Equal(t, string(governed.RouteUnavailable), (aiWorkbenchModule{application: app}).StoreRouteReadiness(ctx, "B"))
		deniedServer, deniedConversation := openChat(app)
		code, raw, err := acquisitionHTTPRequest(deniedServer, "POST", workbenchChatBase+"/"+deniedConversation.ID+"/intent", "admin", "B", uuid.NewString(), `{"content":"我有几个店铺"}`)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		require.Contains(t, string(raw), "FAILED_BEFORE_DISPATCH")
		require.Zero(t, sends.Load())
		payerAdmitted.Store(true)
	}
	require.Equal(t, string(governed.RouteAvailable), (aiWorkbenchModule{application: app}).StoreRouteReadiness(ctx, "B"))
	app.scopes.storeOverview = func(context.Context, aiworkbench.Scope, storecenter.OverviewScope) (storecenter.VisibleStoreOverview, error) {
		return storecenter.VisibleStoreOverview{}, nil
	}
	server, conversation := openChat(app)
	path := workbenchChatBase + "/" + conversation.ID
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	const member = "member-B-admin"
	const question = "我有几个店铺"
	if intentOnly {
		require.Nil(t, app.agent)
		require.Nil(t, app.plan)
		require.Nil(t, app.service)
		require.False(t, (aiWorkbenchModule{application: app}).ChatTurnsReady(ctx, "B"))
		points = app.storeRoute.Gateway.(*workbenchStoreRouter).points
		for _, disallowed := range []string{"/turns", "/messages"} {
			key := uuid.NewString()
			code, raw, err := acquisitionHTTPRequest(server, "POST", path+disallowed, "admin", "B", key, `{"content":"我有几个店铺"}`)
			require.NoError(t, err)
			require.Equal(t, http.StatusServiceUnavailable, code, string(raw))
			_, found, err := app.store.ReplayStoreRoute(ctx, scope, conversation.ID, key, member, question)
			require.NoError(t, err)
			require.False(t, found)
		}
		require.Zero(t, sends.Load())
	}
	post := func(key string, status int) string {
		code, body, err := acquisitionHTTPRequest(server, "POST", path+"/intent", "admin", "B", key, `{"content":"我有几个店铺"}`)
		require.NoError(t, err)
		require.Equal(t, status, code, string(body))
		return string(body)
	}
	original := func(key string) (aiworkbench.StoreRouteCommand, aicapability.InvocationRecord) {
		command, found, err := app.store.ReplayStoreRoute(ctx, scope, conversation.ID, key, member, question)
		require.NoError(t, err)
		require.True(t, found)
		fact, err := recorder.ReadModelInvocation(ctx, "B", command.InvocationID)
		require.NoError(t, err)
		require.Equal(t, command.InputHash, fact.InputHash)
		require.True(t, fact.IsDirectStoreRouteDecision())
		require.Empty(t, fact.AgentRunID)
		require.Empty(t, fact.BusinessTaskID)
		return command, fact
	}
	receipt := func(key string) int64 {
		command, fact := original(key)
		charged, err := points.ReadStoreRouteDecisionSettlement(ctx, "B", "admin", member, command.InvocationID, command.InputHash, fact.OutputHash)
		require.NoError(t, err)
		return charged
	}
	first := uuid.NewString()
	mode.Store(3)
	type firstResult struct {
		status int
		body   []byte
		err    error
	}
	done := make(chan firstResult, 1)
	go func() {
		status, body, err := acquisitionHTTPRequest(server, "POST", path+"/intent", "admin", "B", first, `{"content":"我有几个店铺"}`)
		done <- firstResult{status, body, err}
	}()
	select {
	case <-entered:
	case outcome := <-done:
		t.Fatalf("first request did not reach the SDK fixture: %d %s %v", outcome.status, outcome.body, outcome.err)
	case <-time.After(5 * time.Second):
		t.Fatal("waiting for first request to reach the SDK fixture")
	}
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/turns", "admin", "B", first, `{"content":"我有几个店铺"}`)
	release()
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	require.Contains(t, string(raw), `"state":"UNKNOWN"`)
	require.EqualValues(t, 1, sends.Load())
	select {
	case outcome := <-done:
		require.NoError(t, outcome.err)
		require.Equal(t, http.StatusOK, outcome.status, string(outcome.body))
		require.Contains(t, string(outcome.body), "COMPLETE")
	case <-time.After(5 * time.Second):
		t.Fatal("waiting for the first Choice receipt")
	}
	mode.Store(0)
	require.EqualValues(t, expectedActual, receipt(first))
	_, billed := original(first)
	require.NotNil(t, billed.BillableUsage)
	if systemOne {
		require.Equal(t, aicapability.BillableModelUsage{
			MappingVersion: aicapability.BailianSystemOneChoiceUsageV1, Complete: true, InputText: 125,
		}, *billed.BillableUsage)
		require.Equal(t, "fixture-systemone", billed.ProviderRequestID)
	} else {
		require.EqualValues(t, 120, billed.BillableUsage.InputText)
		require.EqualValues(t, 10, billed.BillableUsage.CachedInputText)
		require.EqualValues(t, 20, billed.BillableUsage.CacheWriteInputText)
		require.EqualValues(t, 6, billed.BillableUsage.OutputText)
	}
	require.Contains(t, post(first, 200), "COMPLETE")
	require.EqualValues(t, 1, sends.Load())
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/turns", "admin", "B", first, `{"content":"我有几个店铺"}`)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	require.Contains(t, string(raw), `"state":"COMPLETE"`)
	require.EqualValues(t, 1, sends.Load())
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/turns", "admin", "B", first, `{"content":"换一个问题"}`)
	require.NoError(t, err)
	require.Equal(t, http.StatusConflict, code, string(raw))
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/messages", "admin", "B", first, `{"content":"我有几个店铺"}`)
	require.NoError(t, err)
	if intentOnly {
		require.Equal(t, http.StatusServiceUnavailable, code, string(raw))
	} else {
		require.Equal(t, http.StatusConflict, code, string(raw))
	}
	require.EqualValues(t, 1, sends.Load())

	mode.Store(1)
	zero := uuid.NewString()
	if intentOnly {
		require.Contains(t, post(zero, 200), `"state":"COMPLETE"`)
	} else {
		code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/turns", "admin", "B", zero, `{"content":"我有几个店铺"}`)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		require.Contains(t, string(raw), `"state":"COMPLETE"`)
	}
	require.Zero(t, receipt(zero))
	_, zeroFact := original(zero)
	require.True(t, zeroFact.UsageKnown)
	require.Greater(t, zeroFact.TotalTokens, 0)
	require.Contains(t, post(zero, 200), "COMPLETE")
	require.EqualValues(t, 2, sends.Load())
	require.NoError(t, setAvailable(funding))

	mode.Store(0)
	recorder.SetUsageSettler(storeChoiceFixtureLostReceipt{points})
	lost := uuid.NewString()
	post(lost, 503)
	lostCommand, lostFact := original(lost)
	require.True(t, lostFact.UsageKnown)
	recorder.SetUsageSettler(points)
	completed, err := points.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, completed)
	require.EqualValues(t, expectedActual, receipt(lost))
	require.NoError(t, chat.owner.Exec("UPDATE ai_workbench.commands SET route_commit_deadline=clock_timestamp()-interval '1 second' WHERE idempotency_key=?", lostCommand.IdempotencyKey).Error)
	require.Contains(t, post(lost, 200), "ROUTING_RESULT_LOST")
	require.EqualValues(t, 3, sends.Load())
	authority.revoked.Store(true)
	require.Contains(t, post(uuid.NewString(), 200), "FAILED_BEFORE_DISPATCH")
	authority.revoked.Store(false)
	authority.legacy.Store(true)
	require.Contains(t, post(uuid.NewString(), 200), "FAILED_BEFORE_DISPATCH")
	authority.legacy.Store(false)
	if systemOne {
		payerAdmitted.Store(false)
		require.Contains(t, post(uuid.NewString(), 200), "FAILED_BEFORE_DISPATCH")
		require.Contains(t, post(first, 200), "COMPLETE")
		require.EqualValues(t, 3, sends.Load())
		payerAdmitted.Store(true)
		authority.alias.Store(true)
		require.Contains(t, post(uuid.NewString(), 200), "FAILED_BEFORE_DISPATCH")
		authority.alias.Store(false)
	}
	authority.staticAlias.Store(true)
	require.Contains(t, post(uuid.NewString(), 200), "FAILED_BEFORE_DISPATCH")
	authority.staticAlias.Store(false)
	require.EqualValues(t, 3, sends.Load(), "revocation and a legacy route on the payer must stop new sends")

	mode.Store(2)
	unknown := uuid.NewString()
	post(unknown, 503)
	code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/turns/"+unknown, "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	require.Contains(t, string(raw), `"state":"UNKNOWN"`)
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/turns/"+unknown+"/recover", "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	require.Contains(t, string(raw), `"state":"UNKNOWN"`)
	unknownCommand, unknownFact := original(unknown)
	require.False(t, unknownFact.UsageKnown)
	require.Equal(t, aicapability.InvocationDispatched, unknownFact.Outcome)
	completed, err = points.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, completed)
	getCode, getBody, err := acquisitionHTTPRequest(server, "GET", path, "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, 200, getCode, string(getBody))
	require.Contains(t, string(getBody), question)
	post(unknown, 503)
	sameCommand, sameFact := original(unknown)
	require.Equal(t, unknownCommand.InvocationID, sameCommand.InvocationID)
	require.Equal(t, unknownFact.Outcome, sameFact.Outcome)
	require.EqualValues(t, 4, sends.Load())

	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/store-overview", "admin", "B", uuid.NewString(), `{"status":"ACTIVE"}`)
	require.NoError(t, err)
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), "COMPLETE")
	require.EqualValues(t, 4, sends.Load(), "explicit store overview does not invoke Choice")
	require.Zero(t, genericSends.Load())
	var invocationCount int64
	require.NoError(t, invocation.owner.Raw("SELECT COUNT(*) FROM public.ai_invocations").Scan(&invocationCount).Error)
	require.EqualValues(t, 4, invocationCount)

	var consumed int64
	require.NoError(t, resource.owner.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", "B").Scan(&consumed).Error)
	require.EqualValues(t, 2*expectedActual, consumed)

	for _, entry := range []struct {
		query string
		count int64
	}{
		{"SELECT COUNT(*) FROM saas_organization_resource_reservations", 0},
		{"SELECT COUNT(*) FROM saas_model_text_risk_holds", 0},
		{"SELECT COUNT(*) FROM saas_organization_resource_operations WHERE operation_type IN ('model_point_reserve','model_point_release','model_point_finalize')", 0},
		{"SELECT COUNT(*) FROM saas_organization_resource_operations WHERE operation_type='model_point_actual_finalize'", 3},
	} {
		var count int64
		require.NoError(t, resource.owner.Raw(entry.query).Scan(&count).Error)
		require.Equal(t, entry.count, count, entry.query)
	}
}
