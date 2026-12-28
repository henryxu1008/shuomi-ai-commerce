//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Count all SQL on this independent accounting handle, without retaining
// statements or reading/mutating any other tenant's platform records.
type nativeGoalAccountingWitness struct {
	logger.Interface
	calls *atomic.Int32
}

func (w nativeGoalAccountingWitness) Trace(context.Context, time.Time, func() (string, int64), error) {
	w.calls.Add(1)
}

type nativeGoalRolePolicy struct{ goalAgentCustomModule }

func (p nativeGoalRolePolicy) RoleModules(ctx context.Context, org string, keys []string) (map[string][]string, error) {
	out, err := p.goalAgentCustomModule.RoleModules(ctx, org, keys)
	for _, k := range keys {
		if k == authz.EnterpriseRoleKey(org, 2) {
			out[k] = []string{"chat"}
		}
		if k == authz.EnterpriseRoleKey(org, 5) {
			out[k] = []string{"data-mine"}
		}
	}
	return out, err
}

type nativeGoalGrants struct {
	agentFixtureGrants
	collectionOnly *atomic.Bool
}

func (g nativeGoalGrants) Load(ctx context.Context, source workbenchcontext.GrantSource, r workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	result, err := g.agentFixtureGrants.Load(ctx, source, r)
	if g.collectionOnly.Load() && r.Subject == "admin" {
		for i := range result.Grants {
			if result.Grants[i].OrganizationID == "B" {
				result.Grants[i].Roles = []string{authz.EnterpriseRoleKey("B", 5)}
			}
		}
	}
	return result, err
}

// A witness around the original real Collection repository simulates losing
// its ACK before or after a business commit, without replaying any operation.
type nativeOwnAckWitness struct {
	*collectionstore.Repository
	attempts  *atomic.Int32
	committed bool
}

func (w nativeOwnAckWitness) Execute(ctx context.Context, cmd collection.Command) (collection.Receipt, error) {
	w.attempts.Add(1)
	if w.committed {
		if _, err := w.Repository.Execute(ctx, cmd); err != nil {
			return collection.Receipt{}, err
		}
	}
	return collection.Receipt{}, collection.ErrUnknown
}

// Compose the native Chat module itself without any Product Agent. The
// existing disposable fixture supplies actual PG schemas and registered
// synthetic model receipts; no real provider or deployed instance is used.
func TestNativeDynamicCommerceGoalOnStorageChat(t *testing.T) {
	for _, version := range []string{ai.CommerceDecisionSchema, ai.CommerceDecisionSchemaV2} {
		t.Run(version, func(t *testing.T) { testNativeDynamicCommerceGoalOnStorageChat(t, version) })
	}
}
func testNativeDynamicCommerceGoalOnStorageChat(t *testing.T, version string) {
	testProductAgentOwnersWithFixtures(t, "content flow chat managed-compatible", nil, nil, &productContentHTTPFixture{
		commerceTaskFunds: 200_000_000, plainReply: true,
		transport: func(*testing.T, *atomic.Int32) http.RoundTripper {
			return platformProbeRoundTrip(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("unexpected legacy transport") })
		},
		nativeStartup: func(t *testing.T, f *acquisitionHTTPFixture, legacy ProductAgentDependencies, chat AIWorkbenchDependencies) {
			ctx := t.Context()
			f.grants.orgByActor = map[string]string{"admin": "B"}
			tenants := []dynamicGoalTenant{{org: "B", actor: "admin", member: "member-B-admin", model: "future-openai-native"}}
			if version == ai.CommerceDecisionSchemaV2 {
				tenants[0].protocolAbility = ai.CommerceActionTestAbilityV2
			}
			docs := new(dynamicDocumentWitness)
			service, keys, resetDocuments, _ := dynamicGoalConfiguredModels(t, f, tenants, docs)
			catalog := service.Catalog.(*q.SharedCatalog)
			catalog.PurposeEnabled = func(org string, op ai.Operation) bool { return org == "B" && op == ai.OperationCommerceGoalDecision }
			reader, ok := catalog.Platform.Reader.(d.Repository)
			require.True(t, ok)
			service.Repository = reader

			// The synthetic legacy fixture initially uses admin-owned setup
			// tables. Grant precisely the same run/tool/metadata privileges as
			// the existing native schema installer, then use a real role login.
			require.NoError(t, f.owner.Exec(`GRANT SELECT,INSERT ON public.product_agent_runs,public.product_agent_tool_calls,public.product_agent_project_stops TO product_agent_runtime;
				GRANT UPDATE(revision,phase,payload) ON public.product_agent_runs TO product_agent_runtime;
				GRANT SELECT ON public.ai_channel_credential_bindings TO product_agent_runtime`).Error)
			cfg, err := pgx.ParseConfig(f.owner.Dialector.(*postgres.Dialector).Config.DSN)
			require.NoError(t, err)
			require.Equal(t, "127.0.0.1", cfg.Host)
			var dbName string
			require.NoError(t, f.owner.Raw("SELECT current_database()").Scan(&dbName).Error)
			require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", dbName)
			run, err := gorm.Open(postgres.Open(fmt.Sprintf("host=127.0.0.1 port=%d user=product_agent_runtime password=ordinary-fixture-role dbname=%s sslmode=disable", cfg.Port, dbName)), &gorm.Config{Logger: logger.Discard})
			require.NoError(t, err)
			runPool, err := run.DB()
			require.NoError(t, err)
			runPool.SetMaxOpenConns(4)
			t.Cleanup(func() { require.NoError(t, runPool.Close()) })
			require.Error(t, run.Exec("SELECT secret_ciphertext FROM public.ai_channel_connections LIMIT 0").Error)
			ledger, err := led.NewStartupInvocationRecorder(ctx, run)
			require.NoError(t, err)
			require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
			store, err := runstore.New(run)
			require.NoError(t, err)

			auth, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			auth.SetRolePolicyReader(nativeGoalRolePolicy{})
			var replaced, collectionOnly atomic.Bool
			deps := newRouteAuthDependencies()
			deps.workbenchVerifier = titleVerifier{}
			deps.organizationResolver = workbenchcontext.NewResolver(nativeGoalGrants{agentFixtureGrants{base: f.grants, replacement: &replaced}, &collectionOnly}, "project", "v1", nil)
			deps.authorizer = auth
			require.NoError(t, ps.InstallSchema(f.owner))
			projectStore, err := ps.New(f.owner)
			require.NoError(t, err)
			projectAuth := &projectSources{resolver: deps.organizationResolver, policy: auth}
			projects := &pc.Service{Store: projectStore, Authorize: projectAuth.authorize}
			project, err := projectStore.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-native-fixture", Goal: "local evidence only", Kind: "PRODUCT_RESEARCH"}}, nil)
			require.NoError(t, err)
			secondProject, err := projectStore.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-native-second", Goal: "another local project", Kind: "PRODUCT_RESEARCH"}}, nil)
			require.NoError(t, err)
			_, err = projectStore.Commit(ctx, pc.Scope{OrganizationID: "A", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-other-tenant", Goal: "not visible", Kind: "PRODUCT_RESEARCH"}}, nil)
			require.NoError(t, err)
			owner := newSavedGoalOwner(t, f.owner, project.ID)
			// The existing owner persists an incomplete, synthetic assessment
			// for one candidate. The other has none; neither is proof of profit.
			items := owner.save(t, true, goalStorageSample("B000123456", "local-only organizer A", "1 piece", 29.99, time.Now().UTC()), goalStorageSample("B000123457", "local-only organizer B", "1 piece", 24.99, time.Now().UTC()))
			require.Len(t, items, 2)
			owners := researchProjects{service: projects, auth: projectAuth}
			owner.research.Projects = owners

			var count, create atomic.Int32
			longText := strings.Repeat("## \u957f\u7bc7\u7ecf\u8425\u7b54\u590d\n\n", 850)
			var localTool, localSample, localCompare, ownPrepare, ownMulti, ownPartial, ownNoSKU, ownCrossFacts, ownNumericGroup, ownWideQuote, ownCroppedQuote atomic.Bool
			loop := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, req *http.Request) {
				require.Equal(t, "Bearer synthetic-dynamic-B", req.Header.Get("Authorization"))
				var body goalInputWire
				require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
				require.Equal(t, tenants[0].model+"-2026-01-01", body.Model)
				require.Contains(t, body.Input, "native test question")
				if ownPrepare.Load() {
					require.Contains(t, body.Instructions, "collection.create_own_product")
				}
				require.NotContains(t, body.Input, "private-native-fixture")
				require.NotContains(t, body.Input, "private-native-second")
				require.NotContains(t, body.Input, "private-other-tenant")
				require.NotContains(t, body.Input, "local-only organizer A")
				require.NotContains(t, body.Input, "local-only organizer B")
				require.NotContains(t, body.Input, "29.99")
				require.NotContains(t, body.Input, "24.99")
				require.NotContains(t, body.Input, project.ID)
				for _, private := range []string{"private-saved-query-fixture", "private-job-original-fixture", "private-old-member-query", "private-other-org-query", "fixture.invalid/query", "fixture-tab", strings.Repeat("测", 180)} {
					require.NotContains(t, body.Input, private)
					require.NotContains(t, body.Instructions, private)
				}
				require.NotContains(t, body.Input, "inspectionDigest")
				require.NotContains(t, body.Input, "适用于当前候选的经营评估")
				switch req.URL.Path {
				case "/v1/responses/input_tokens":
					require.Nil(t, body.Stream)
					count.Add(1)
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":24}`)
				case "/v1/responses":
					require.NotNil(t, body.Stream)
					require.True(t, *body.Stream)
					require.Equal(t, "text/event-stream", req.Header.Get("Accept"))
					require.Greater(t, body.MaxTokens, 512)
					create.Add(1)
					action := `{"action":{"kind":"propose","text":"Hello from the configured model.","sources":[]}}`
					if localTool.Load() {
						ref := goalread.DiscoverRef()
						if localSample.Load() {
							ref = goalread.SamplesRef()
						}
						if localCompare.Load() {
							ref = goalread.InspectRef()
						}
						action = fmt.Sprintf(`{"action":{"kind":"tool","tool":{"id":%q,"version":%q},"from":null}}`, ref.ID, ref.Version)
					}
					if ownPrepare.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[],"evidence":"SKU X1, 0 in stock","sku":"X1","priceSuggestion":null,"stockSuggestion":{"quantity":0,"evidence":"0 in stock"}}],"questions":["Price and currency?"]}}}`
					}
					if ownMulti.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"evidence":"Black M SKU BM USD 10 stock 0","sku":"BM","priceSuggestion":{"amount":10,"currency":"USD","evidence":"USD 10"},"stockSuggestion":{"quantity":0,"evidence":"stock 0"}},{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"L"}],"evidence":"Black L SKU BL CNY 20","sku":"BL","priceSuggestion":{"amount":20,"currency":"CNY","evidence":"CNY 20"},"stockSuggestion":null},{"attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"M"}],"evidence":"White M SKU WM EUR 12 stock 3","sku":"WM","priceSuggestion":{"amount":12,"currency":"EUR","evidence":"EUR 12"},"stockSuggestion":{"quantity":3,"evidence":"stock 3"}}],"questions":[]}}}`
					}
					if ownPartial.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":""}],"evidence":"SKU BM","sku":"BM","priceSuggestion":null,"stockSuggestion":null},{"attributes":[{"name":"Color","value":""}],"evidence":"SKU WM","sku":"WM","priceSuggestion":null,"stockSuggestion":null}],"questions":["Specify color and prices"]}}}`
					}
					if ownNoSKU.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[],"questions":[]}}}`
					}
					if ownCrossFacts.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"evidence":"Black M SKU BM USD 10 stock 0","sku":"BM","priceSuggestion":{"amount":20,"currency":"EUR","evidence":"EUR 20"},"stockSuggestion":{"quantity":8,"evidence":"stock 8"}},{"attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"L"}],"evidence":"White L SKU WL EUR 20 stock 8","sku":"WL","priceSuggestion":{"amount":20,"currency":"EUR","evidence":"EUR 20"},"stockSuggestion":{"quantity":8,"evidence":"stock 8"}}],"questions":[]}}}`
					}
					if ownNumericGroup.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"10"}],"evidence":"Black 10/20 USD 30","sku":"","priceSuggestion":{"amount":30,"currency":"USD","evidence":"USD 30"},"stockSuggestion":null},{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"20"}],"evidence":"Black 10/20 USD 30","sku":"","priceSuggestion":{"amount":30,"currency":"USD","evidence":"USD 30"},"stockSuggestion":null},{"attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"30"}],"evidence":"White 30","sku":"","priceSuggestion":null,"stockSuggestion":null}],"questions":[]}}}`
					}
					if ownWideQuote.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"evidence":"Black M SKU BM and White L SKU WL price not EUR 20 stock 8","sku":"BM","priceSuggestion":{"amount":20,"currency":"EUR","evidence":"EUR 20"},"stockSuggestion":{"quantity":8,"evidence":"stock 8"}}],"questions":[]}}}`
					}
					if ownCroppedQuote.Load() {
						action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[],"evidence":"SKU A USD 10","sku":"A","priceSuggestion":{"amount":10,"currency":"USD","evidence":"USD 10"},"stockSuggestion":null}],"questions":[]}}}`
					}
					if version == ai.CommerceDecisionSchemaV2 && create.Load() == 1 {
						encoded, err := json.Marshal(longText)
						require.NoError(t, err)
						action = fmt.Sprintf(`{"action":{"kind":"propose","text":%s,"sources":[]}}`, encoded)
						require.Greater(t, body.MaxTokens, 4096)
						complete := httptest.NewRecorder()
						goalWireUsageReply(complete, int(create.Load()), body.Model, action, 80, 6000)
						w.Header().Set("Content-Type", "text/event-stream")
						require.NoError(t, responsewire.WriteMiniPlainFixtureStream(w, complete.Body.Bytes()))
					} else {
						goalWireStreamReply(t, w, int(create.Load()), body.Model, action)
					}
				default:
					t.Error("unexpected outbound path")
					w.WriteHeader(400)
				}
			}))
			defer loop.Close()
			target, err := url.Parse(loop.URL)
			require.NoError(t, err)
			transport := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != credential.OfficialOpenAIBaseURL+"/responses" && req.URL.String() != credential.OfficialOpenAIBaseURL+"/responses/input_tokens" {
					return nil, fmt.Errorf("unexpected external request")
				}
				mapped := req.Clone(req.Context())
				mapped.URL.Host, mapped.URL.Scheme, mapped.Host = target.Host, target.Scheme, target.Host
				return loop.Client().Transport.RoundTrip(mapped)
			})

			// Reuse the isolated fixture's existing pool with an independent
			// GORM handle. The native usage-only path must never issue SQL
			// through this platform accounting owner, even on refresh.
			commercialPool, err := legacy.PointAccountingDB.DB()
			require.NoError(t, err)
			var accountingSQL atomic.Int32
			commercial, err := gorm.Open(postgres.New(postgres.Config{Conn: commercialPool}), &gorm.Config{
				Logger:               nativeGoalAccountingWitness{Interface: logger.Discard, calls: &accountingSQL},
				DisableAutomaticPing: true,
			})
			require.NoError(t, err)
			require.False(t, ledger.CommerceGoalDirectPrepared())
			chatCfg := AIWorkbenchDependencies{DB: chat.DB, ConversationOnly: true, AllowedOrganizationIDs: []string{"B"}, resolver: deps.organizationResolver, authorizer: auth,
				DynamicCommerceGoal:         &DynamicCommerceGoalDependencies{RunDB: run, Ledger: ledger, ChannelCredentials: keys, CurrentTextPolicies: q.SharedTextReader{Service: service}, transport: transport},
				dynamicCommerceAccountingDB: commercial}
			module, err := buildAIWorkbenchModule(ctx, chatCfg, nil)
			require.NoError(t, err)
			m := module.(aiWorkbenchModule)
			app := m.application
			if version == ai.CommerceDecisionSchemaV2 {
				require.NoError(t, workstore.VerifyOwnIntakes(ctx, chat.DB))
				app.nativeOwnIntake, err = composeProductCollectionService(ctx, f.owner, deps, auth)
				require.NoError(t, err)
			}
			require.Nil(t, app.agent)
			require.Nil(t, app.plan)
			require.Nil(t, app.service.Execute)
			require.True(t, app.conversationOnly)
			require.Equal(t, "UNAVAILABLE", m.PlanningReadiness(ctx, "B"))
			require.Equal(t, "UNAVAILABLE", m.TitleReadiness(ctx, "B"))
			require.Empty(t, m.ExecutionKind())
			require.False(t, m.GeneralComposeAvailable("B"), "storage alone does not advertise general Chat")
			app.attachProjectScopes(projectStore)
			rt := app.commerceGoalRuntime
			models, err := newDynamicCommerceGoalModels(app, rt.routes, rt.executor, rt.usage, nil)
			require.NoError(t, err)
			require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, store))
			beforeProjection := keys.reads.Load()
			require.True(t, m.GeneralComposeAvailable("B"))
			require.False(t, m.GeneralComposeAvailable("unadmitted"))
			require.False(t, app.plainReplyEnabled("B"))
			require.Empty(t, m.ExecutionKind(), "general Chat must not advertise a retired product Agent")
			require.Equal(t, beforeProjection, keys.reads.Load())
			server := httptest.NewServer(buildCurrentApplicationHTTPServer(m.routes, deps).Handler)
			defer server.Close()
			open := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), open)
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var c struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal(raw, &c))
			base := workbenchChatBase + "/" + c.Conversation.ID
			resetDocuments()
			coldKeys := keys.reads.Load()
			readView := func(query string) goalChatRead {
				code, out, e := acquisitionHTTPRequest(server, "GET", base+query, "admin", "B", "", "")
				require.NoError(t, e)
				require.Equal(t, 200, code, string(out))
				var view goalChatRead
				require.NoError(t, json.Unmarshal(out, &view))
				return view
			}
			startReads := docs.reads.Load()
			for _, suffix := range []string{"", "?limit=50", "?before=2"} {
				read := readView(suffix)
				require.Nil(t, read.Offer)
				require.True(t, read.NeedsModelRefresh)
			}
			for _, invalid := range []string{"?prepare=", "?prepare=read", "?prepare=send&before=2", "?prepare=send&prepare=send", "?prepare=send&model=other", "?prepare=send&key=" + uuid.NewString()} {
				bad, _, e := acquisitionHTTPRequest(server, "GET", base+invalid, "admin", "B", "", "")
				require.NoError(t, e)
				require.Equal(t, 400, bad, invalid)
			}
			require.Equal(t, startReads, docs.reads.Load(), "ordinary latest, pagination and malformed prepare are purely local")
			f.grants.chatOnly.Store(true)
			require.Nil(t, readView("?prepare=send").Offer)
			f.grants.chatOnly.Store(false)
			foreignCode, _, foreignErr := acquisitionHTTPRequest(server, "GET", base+"?prepare=send", "admin", "A", "", "")
			require.NoError(t, foreignErr)
			require.GreaterOrEqual(t, foreignCode, 400)
			require.Equal(t, startReads, docs.reads.Load(), "no refresh without the current member and enterprise")
			docs.unavailable.Store(true)
			for range 2 {
				blocked := readView("?prepare=send")
				require.Nil(t, blocked.Offer)
				require.True(t, blocked.NeedsModelRefresh)
				require.Empty(t, blocked.Messages)
			}
			require.Equal(t, startReads+1, docs.reads.Load(), "unavailable documents must not cause a retry storm")
			docs.unavailable.Store(false)
			resetDocuments()
			docs.movedSnapshot.Store(true)
			changed := readView("?prepare=send")
			require.Nil(t, changed.Offer)
			require.True(t, changed.Unavailable)
			require.Empty(t, changed.Messages)
			require.Equal(t, startReads+3, docs.reads.Load(), "a different supplier snapshot must fail closed")
			docs.movedSnapshot.Store(false)
			resetDocuments()
			docs.changed.Store(true)
			editorial := readView("?prepare=send")
			require.NotNil(t, editorial.Offer, "incidental card edits do not invalidate the tested snapshot")
			require.Equal(t, startReads+5, docs.reads.Load())
			docs.changed.Store(false)
			resetDocuments()
			view := readView("?limit=50&prepare=send")
			require.NotNil(t, view.Offer)
			require.False(t, view.NeedsModelRefresh)
			require.Empty(t, view.Messages)
			require.Equal(t, view.Offer, readView("").Offer)
			require.Equal(t, startReads+7, docs.reads.Load(), "one anonymous pricing sheet and one exact model card; warm reads stay local")
			require.Equal(t, coldKeys, keys.reads.Load())
			require.Zero(t, count.Load())
			require.Zero(t, create.Load())
			require.True(t, aiworkbench.ValidCommerceDigest(view.Offer.RouteRevision))
			require.NotEqual(t, view.Offer.Revision, view.Offer.RouteRevision)
			// A stale or swapped historical acknowledgement cannot start a
			// configured message. No credential or provider invocation occurs.
			for _, stale := range []string{view.Offer.Revision, editorial.Offer.RouteRevision, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"} {
				refused, _ := json.Marshal(map[string]string{"content": "native test question", "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": stale})
				code, _, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(refused))
				require.NoError(t, err)
				require.Equal(t, 409, code)
			}
			require.Equal(t, coldKeys, keys.reads.Load())
			require.False(t, view.Plain)
			for _, body := range []string{`{"content":"ordinary blocked","plainReply":"chat-plain-reply-v2"}`, `{"content":"legacy plan blocked"}`} {
				code, _, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), body)
				require.NoError(t, err)
				require.Equal(t, 503, code)
			}
			require.Zero(t, count.Load())
			require.Zero(t, create.Load())
			body, err := json.Marshal(map[string]string{"content": "native test question", "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": view.Offer.RouteRevision})
			require.NoError(t, err)
			key := uuid.NewString()
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", key, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var receipt goalReceipt
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, string(aiworkbench.PlanningComplete), receipt.State, string(raw))
			firstReply := receipt.AssistantMessageID
			require.EqualValues(t, 1, count.Load())
			require.EqualValues(t, 1, create.Load())
			rec, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, receipt.UserMessageID, receipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			facts, err := ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", rec.State.RunID)
			require.NoError(t, err)
			require.Len(t, facts, 1)
			require.True(t, facts[0].UsageKnown)
			require.Equal(t, ai.ModelUsageOnly, facts[0].BillingMode)
			identity := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin"}
			require.Equal(t, "chat_reply", app.invocationPurposes(ctx, identity, facts)[facts[0].InvocationID])
			identity.EffectiveMemberID = "other-member"
			require.Empty(t, app.invocationPurposes(ctx, identity, facts))
			usage, err := rt.usage.ReadCommerceGoalUsage(ctx, "B", "admin", "member-B-admin", rec.State.RunID)
			require.NoError(t, err)
			require.EqualValues(t, 1, usage.KnownRounds)
			require.EqualValues(t, 0, usage.ActualMicropoints)
			require.EqualValues(t, 0, usage.SettledMicropoints)
			// Losing the public cache after a completed send must never lose
			// the receipt or cause a replay, even when the supplier is offline.
			resetDocuments()
			docs.unavailable.Store(true)
			historyKeys := keys.reads.Load()
			historyDocs := docs.reads.Load()
			history := readView("")
			readView("?before=2")
			require.Equal(t, historyDocs, docs.reads.Load())
			require.True(t, history.NeedsModelRefresh)
			require.Len(t, history.Messages, 2)
			require.NotNil(t, history.Messages[0].Usage)
			require.EqualValues(t, 1, history.Messages[0].Usage.ModelCalls)
			require.Equal(t, historyKeys, keys.reads.Load())
			require.EqualValues(t, 1, count.Load())
			require.EqualValues(t, 1, create.Load())
			docs.unavailable.Store(false)
			resetDocuments()
			require.Equal(t, ai.ModelUsageOnly, usage.BillingMode)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			if version == ai.CommerceDecisionSchemaV2 {
				var detailed struct {
					Messages []struct {
						ID, Content, Kind string
						OrdinaryReply     bool
						CommerceGoal      *commerceGoalView
					}
				}
				require.NoError(t, json.Unmarshal(raw, &detailed))
				require.Len(t, detailed.Messages, 2)
				m := detailed.Messages[1]
				require.Equal(t, receipt.AssistantMessageID, m.ID)
				require.Equal(t, aiworkbench.CommerceGoalMessageKind, m.Kind)
				require.Equal(t, aiworkbench.CommerceLongReplyContent, m.Content)
				require.True(t, m.OrdinaryReply)
				require.NotNil(t, m.CommerceGoal)
				require.True(t, m.CommerceGoal.Markdown)
				require.Equal(t, longText, m.CommerceGoal.Text)
				require.Nil(t, m.CommerceGoal.OwnPreparation)
				require.Empty(t, m.CommerceGoal.DraftSourceMessageID)
				owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
				_, _, ok := app.store.CommerceGoalOrigin(ctx, owner, c.Conversation.ID, m.ID, "member-B-admin")
				require.False(t, ok)
				_, _, ok = app.store.CommerceLongReplyOrigin(ctx, owner, c.Conversation.ID, m.ID, "member-B-admin")
				require.True(t, ok)
				_, _, ok = app.store.CommerceLongReplyOrigin(ctx, owner, c.Conversation.ID, m.ID, "other-member")
				require.False(t, ok)
			} else {
				require.Contains(t, string(raw), "Hello from the configured model.")
			}
			require.NotContains(t, string(raw), "private-native-fixture")
			var readback goalChatRead
			require.NoError(t, json.Unmarshal(raw, &readback))
			require.Len(t, readback.Messages, 2)
			require.NotNil(t, readback.Messages[0].Usage)
			require.EqualValues(t, 1, readback.Messages[0].Usage.ModelCalls)
			require.False(t, hasGoalReads(rec.State.History))
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", key, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.EqualValues(t, 1, create.Load())
			require.EqualValues(t, 1, count.Load())
			require.Equal(t, historyDocs, docs.reads.Load(), "history and original key remain pure even with an empty official cache")
			// One new user send on the same conversation may refresh the cache.
			followUp := readView("?prepare=send")
			require.NotNil(t, followUp.Offer)
			require.Equal(t, view.Offer.RouteRevision, followUp.Offer.RouteRevision)
			require.Equal(t, historyDocs+2, docs.reads.Load())
			require.Equal(t, historyKeys, keys.reads.Load())
			require.EqualValues(t, 1, count.Load())
			require.EqualValues(t, 1, create.Load())
			// The same narrow composition may locally read the original research
			// owner, but the native default cannot disclose its results.
			localTool.Store(true)
			body, err = json.Marshal(map[string]string{"content": "native test question - consult local evidence", "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": view.Offer.RouteRevision})
			require.NoError(t, err)
			localKey := uuid.NewString()
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", localKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			if receipt.State != string(aiworkbench.PlanningComplete) {
				diagnostic, found, e := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, receipt.UserMessageID, receipt.UserMessageID)
				t.Logf("native fixture local-read receipt found=%t err=%v phase=%s stop=%s usage=%+v history=%d pending=%s count=%d create=%d", found, e, diagnostic.State.Phase, diagnostic.State.StopReason, diagnostic.State.Usage, len(diagnostic.State.History), diagnostic.State.PendingInvocationID, count.Load(), create.Load())
			}
			require.Equal(t, string(aiworkbench.PlanningComplete), receipt.State, string(raw))
			rec, found, err = store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, receipt.UserMessageID, receipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.True(t, hasGoalReads(rec.State.History))
			require.Equal(t, agent.StopReason("message_goal_local_only"), rec.State.StopReason)
			require.EqualValues(t, 2, count.Load())
			require.EqualValues(t, 2, create.Load())
			require.Len(t, rec.State.History, 2)
			require.Equal(t, goalread.DiscoverRef(), rec.State.History[1].Tool)
			// The evidence stays on the server. The exact completed Chat receipt
			// projects it through the original current owner on every GET.
			var stored string
			require.NoError(t, chat.DB.Raw("SELECT content FROM ai_workbench.messages WHERE id=?", receipt.AssistantMessageID).Scan(&stored).Error)
			require.Equal(t, aiworkbench.CommerceGoalContent, stored)
			origin, _, ok := app.store.CommerceGoalOrigin(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, c.Conversation.ID, receipt.AssistantMessageID, "member-B-admin")
			require.True(t, ok)
			profile, ok := aiworkbench.DecodeCommerceGoalProfile(origin.ModelProfile)
			require.True(t, ok)
			_, ok = localGoalDiscovery(profile, rec)
			require.True(t, ok)
			for _, mutate := range []func(*agent.Record){
				func(r *agent.Record) { r.State.StopReason = agent.StopUnauthorized },
				func(r *agent.Record) { r.State.StopReason = agent.StopTool },
				func(r *agent.Record) { r.State.StopReason = agent.StopModelUnknown },
				func(r *agent.Record) { r.State.PendingInvocationID = "unknown" },
				func(r *agent.Record) { r.State.History[0].ObservedUsage = nil },
				func(r *agent.Record) { r.State.History[1].AuditStatus = "" },
				func(r *agent.Record) { r.State.History[1].CallID = "another-run:step:2" },
				func(r *agent.Record) { r.State.History[1].Tool = goalread.SamplesRef() },
				func(r *agent.Record) { r.State.History[1].Output = nil },
			} {
				modified := rec
				modified.State.History = append([]agent.Observation(nil), rec.State.History...)
				mutate(&modified)
				_, ok = localGoalDiscovery(profile, modified)
				require.False(t, ok, "only an exact current-text dispatch and recorded local discovery are eligible")
			}
			knownKeys := keys.reads.Load()
			auditCount := func() int64 {
				var n int64
				require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", rec.State.RunID).Count(&n).Error)
				return n
			}
			require.EqualValues(t, 1, auditCount())
			knownReceipt := receipt
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", localKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, knownReceipt, receipt)
			for i := 0; i < 2; i++ {
				code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				require.NoError(t, json.Unmarshal(raw, &readback))
				require.Len(t, readback.Messages, 4)
				require.Equal(t, receipt.AssistantMessageID, readback.Messages[3].ID)
				require.NotNil(t, readback.Messages[3].CommerceGoal)
				require.Contains(t, readback.Messages[3].CommerceGoal.Text, "private-native-fixture")
				require.Contains(t, readback.Messages[3].CommerceGoal.Text, "private-native-second")
				require.Contains(t, readback.Messages[3].CommerceGoal.Text, "尚不能给出选品建议")
				require.NotContains(t, string(raw), "private-other-tenant")
				require.NotContains(t, string(raw), "draftSourceMessageId")
			}
			require.Equal(t, knownKeys, keys.reads.Load())
			require.EqualValues(t, 2, count.Load())
			require.EqualValues(t, 2, create.Load())
			require.EqualValues(t, 1, auditCount())
			facts, err = ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", rec.State.RunID)
			require.NoError(t, err)
			require.Len(t, facts, 1)
			// Losing project read permission cannot expose the saved project
			// labels, even while this person's original Chat remains readable.
			f.grants.chatOnly.Store(true)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NotContains(t, string(raw), "private-native-fixture")
			require.NotContains(t, string(raw), "private-native-second")
			f.grants.chatOnly.Store(false)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.Contains(t, string(raw), "private-native-fixture")
			// Explicit sample intent is not permission to silently choose
			// between two eligible projects. Keep both locally visible.
			localSample.Store(true)
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var multiReceipt goalReceipt
			require.NoError(t, json.Unmarshal(raw, &multiReceipt))
			multiRec, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, multiReceipt.UserMessageID, multiReceipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopMessageGoalLocalOnly, multiRec.State.StopReason)
			require.Len(t, multiRec.State.History, 2)
			require.Equal(t, goalread.LocalSamplesIntent, string(multiRec.State.History[0].Output))
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.Contains(t, string(raw), "private-native-fixture")
			require.Contains(t, string(raw), "private-native-second")
			require.NotContains(t, string(raw), "local-only organizer A")
			require.NotContains(t, string(raw), "local-only organizer B")
			require.EqualValues(t, 3, count.Load())
			require.EqualValues(t, 3, create.Load())
			localCompare.Store(true)
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var compareChoices goalReceipt
			require.NoError(t, json.Unmarshal(raw, &compareChoices))
			choicesRec, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, compareChoices.UserMessageID, compareChoices.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopMessageGoalLocalOnly, choicesRec.State.StopReason)
			require.Equal(t, goalread.LocalInspectIntent, string(choicesRec.State.History[0].Output))
			require.Len(t, choicesRec.State.History, 2)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.Contains(t, string(raw), "private-native-fixture")
			require.Contains(t, string(raw), "private-native-second")
			require.NotContains(t, string(raw), "29.99")
			require.NotContains(t, string(raw), "local-only organizer A")
			require.EqualValues(t, 4, count.Load())
			require.EqualValues(t, 4, create.Load())
			localCompare.Store(false)
			knownKeys = keys.reads.Load()
			// Loss of one original project hides the entire local projection.
			_, err = projectStore.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "archive", ID: secondProject.ID, Expected: secondProject.Revision}, nil)
			require.NoError(t, err)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NotContains(t, string(raw), "private-native-fixture")
			require.NotContains(t, string(raw), "private-native-second")
			require.EqualValues(t, 1, auditCount())
			require.Equal(t, knownKeys, keys.reads.Load())
			// The first model explicitly requests samples (not just projects).
			// With one complete project remaining, the original run must read
			// one saved page without another model invocation.
			localSample.Store(true)
			sampleKey := uuid.NewString()
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", sampleKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, string(aiworkbench.PlanningComplete), receipt.State, string(raw))
			sampleRec, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, receipt.UserMessageID, receipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopMessageGoalLocalOnly, sampleRec.State.StopReason)
			require.Len(t, sampleRec.State.History, 3)
			require.Equal(t, goalread.LocalSamplesIntent, string(sampleRec.State.History[0].Output))
			require.Equal(t, goalread.DiscoverRef(), sampleRec.State.History[1].Tool)
			require.Equal(t, goalread.SamplesRef(), sampleRec.State.History[2].Tool)
			require.NotNil(t, sampleRec.State.History[2].ObservationInput)
			require.Equal(t, sampleRec.State.History[1].CallID, sampleRec.State.History[2].ObservationInput.CallID)
			require.Equal(t, []string{"s1"}, sampleRec.State.History[2].ObservationInput.Refs)
			require.EqualValues(t, 5, count.Load())
			require.EqualValues(t, 5, create.Load())
			var sampleAuditCount int64
			require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", sampleRec.State.RunID).Count(&sampleAuditCount).Error)
			require.EqualValues(t, 2, sampleAuditCount)
			readbackKeys := keys.reads.Load()
			sampleReceipt := receipt
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", sampleKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, sampleReceipt, receipt)
			require.NoError(t, chat.DB.Raw("SELECT content FROM ai_workbench.messages WHERE id=?", receipt.AssistantMessageID).Scan(&stored).Error)
			require.Equal(t, aiworkbench.CommerceGoalContent, stored)
			for _, mutate := range []func(*agent.Record){
				func(r *agent.Record) { r.State.History[0].Output = nil },
				func(r *agent.Record) { r.State.History[0].Output = json.RawMessage("{\"kind\":\"other\"}") },
				func(r *agent.Record) { r.State.History[2].ObservationInput = nil },
				func(r *agent.Record) {
					r.State.History[2].ObservationInput = &agent.ObservationInput{CallID: "foreign:step:2", Refs: []string{"s1"}}
				},
				func(r *agent.Record) { r.State.History[2].AuditStatus = "" },
			} {
				modified := sampleRec
				modified.State.History = append([]agent.Observation(nil), sampleRec.State.History...)
				mutate(&modified)
				_, ok := localGoalDiscovery(profile, modified)
				require.False(t, ok)
			}
			for i := 0; i < 2; i++ {
				code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				require.Contains(t, string(raw), "local-only organizer A")
				require.Contains(t, string(raw), "local-only organizer B")
				require.NotContains(t, string(raw), "draftSourceMessageId")
			}
			require.Equal(t, readbackKeys, keys.reads.Load())
			facts, err = ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", sampleRec.State.RunID)
			require.NoError(t, err)
			require.Len(t, facts, 1)
			require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", sampleRec.State.RunID).Count(&sampleAuditCount).Error)
			require.EqualValues(t, 2, sampleAuditCount)
			// An explicit first-round Inspect request can compare ONLY the
			// full bounded Amazon page in the same local run. The model
			// never sees the price observations or source pins.
			localCompare.Store(true)
			compareKey := uuid.NewString()
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", compareKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, string(aiworkbench.PlanningComplete), receipt.State, string(raw))
			compareRec, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, receipt.UserMessageID, receipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopMessageGoalLocalOnly, compareRec.State.StopReason)
			require.Len(t, compareRec.State.History, 4)
			require.Equal(t, goalread.LocalInspectIntent, string(compareRec.State.History[0].Output))
			require.Equal(t, goalread.DiscoverRef(), compareRec.State.History[1].Tool)
			require.Equal(t, goalread.SamplesRef(), compareRec.State.History[2].Tool)
			require.Equal(t, goalread.InspectRef(), compareRec.State.History[3].Tool)
			require.NotNil(t, compareRec.State.History[3].ObservationInput)
			require.Equal(t, compareRec.State.History[2].CallID, compareRec.State.History[3].ObservationInput.CallID)
			require.Equal(t, []string{"s1", "s2"}, compareRec.State.History[3].ObservationInput.Refs)
			require.EqualValues(t, 6, count.Load())
			require.EqualValues(t, 6, create.Load())

			for _, mutate := range []func(*agent.Record){
				func(r *agent.Record) { r.State.History[0].Output = []byte(goalread.LocalSamplesIntent) },
				func(r *agent.Record) { r.State.History[0].Output = nil },
				func(r *agent.Record) { r.State.History[3].ObservationInput = nil },
				func(r *agent.Record) {
					r.State.History[3].ObservationInput = &agent.ObservationInput{CallID: r.State.History[2].CallID, Refs: []string{"s1"}}
				},
				func(r *agent.Record) {
					r.State.History[3].ObservationInput = &agent.ObservationInput{CallID: "foreign:step:3", Refs: []string{"s1", "s2"}}
				},
				func(r *agent.Record) { r.State.History[3].AuditStatus = "" },
				func(r *agent.Record) { r.State.PendingInvocationID = "unknown" },
			} {
				modified := compareRec
				modified.State.History = append([]agent.Observation(nil), compareRec.State.History...)
				mutate(&modified)
				_, ok := localGoalDiscovery(profile, modified)
				require.False(t, ok)
			}
			var compareAuditCount int64
			require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", compareRec.State.RunID).Count(&compareAuditCount).Error)
			require.EqualValues(t, 3, compareAuditCount)
			readbackKeys = keys.reads.Load()
			compareReceipt := receipt
			require.NoError(t, chat.DB.Raw("SELECT content FROM ai_workbench.messages WHERE id=?", receipt.AssistantMessageID).Scan(&stored).Error)
			require.Equal(t, aiworkbench.CommerceGoalContent, stored)
			resetDocuments()
			docs.unavailable.Store(true)
			compareDocs := docs.reads.Load()
			for i := 0; i < 2; i++ {
				code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				require.Contains(t, string(raw), "local-only organizer A")
				require.Contains(t, string(raw), "local-only organizer B")
				require.Contains(t, string(raw), "29.99 USD")
				require.Contains(t, string(raw), "24.99 USD")
				require.Contains(t, string(raw), items[0].Observation.CapturedAt)
				require.Contains(t, string(raw), "piece")
				require.Contains(t, string(raw), "已找到 1 份适用于当前候选的经营评估")
				require.Contains(t, string(raw), "未找到可见的已保存经营评估")
				require.Contains(t, string(raw), "不代表条件齐全或真正盈利")
				require.Contains(t, string(raw), "查看并使用此记录中的条件")
				require.Contains(t, string(raw), "填写经营假设")
				require.Contains(t, string(raw), "本次未核实市场需求变化、竞争程度和实际采购报价")
				require.NotContains(t, string(raw), "completed.procurement")
				require.NotContains(t, string(raw), "inspectionDigest")
				require.NotContains(t, string(raw), "draftSourceMessageId")
			}
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", compareKey, string(body))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &receipt))
			require.Equal(t, compareReceipt, receipt)
			require.Equal(t, compareDocs, docs.reads.Load())
			require.Equal(t, readbackKeys, keys.reads.Load())
			docs.unavailable.Store(false)
			facts, err = ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", compareRec.State.RunID)
			require.NoError(t, err)
			require.Len(t, facts, 1)
			require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", compareRec.State.RunID).Count(&compareAuditCount).Error)
			require.EqualValues(t, 3, compareAuditCount)
			// A previously selected sample is withdrawn by its actual owner.
			// Readback must hide the entire stale result, not the surviving row.
			svc := *owner.research
			svc.Projects = sheinResearchProject{owner.access}
			_, err = svc.Execute(owner.actor, owner.access.scope, project.ID, uuid.NewString(), research.Command{Action: "unlink", CandidateID: items[0].ID, ExpectedRevision: items[0].Revision, LinkID: items[0].SelectedLinkID})
			require.NoError(t, err)
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NotContains(t, string(raw), "local-only organizer A")
			require.NotContains(t, string(raw), "local-only organizer B")
			require.NotContains(t, string(raw), "29.99 USD")
			require.NotContains(t, string(raw), "24.99 USD")
			require.Equal(t, readbackKeys, keys.reads.Load())
			// Chat-only membership cannot approve another goal, even with a
			// prior valid offer and surviving current model qualification.
			f.grants.chatOnly.Store(true)
			beforeKeys := keys.reads.Load()
			code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var forbidden goalChatRead
			require.NoError(t, json.Unmarshal(raw, &forbidden))
			require.Nil(t, forbidden.Offer)
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(body))
			require.NoError(t, err)
			require.GreaterOrEqual(t, code, 400, string(raw))
			require.Equal(t, beforeKeys, keys.reads.Load())
			require.EqualValues(t, 6, count.Load())
			require.EqualValues(t, 6, create.Load())
			if version == ai.CommerceDecisionSchemaV2 {
				f.grants.chatOnly.Store(false)
				ownPrepare.Store(true)
				prepared := readView("?prepare=send")
				require.NotNil(t, prepared.Offer)
				text := "native test question - add my own Fixture own desk tray; SKU X1, 0 in stock"
				body, _ := json.Marshal(map[string]string{"content": text, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": prepared.Offer.RouteRevision})
				code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(body))
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				var ownReceipt goalReceipt
				require.NoError(t, json.Unmarshal(raw, &ownReceipt))
				ownRec, found, e := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, ownReceipt.UserMessageID, ownReceipt.UserMessageID)
				require.NoError(t, e)
				require.True(t, found)
				require.Equal(t, string(aiworkbench.PlanningComplete), ownReceipt.State, string(raw))
				require.Equal(t, agent.HumanReviewRequired, ownRec.State.Phase)
				require.EqualValues(t, 1, ownRec.State.Usage.ModelCalls)
				require.EqualValues(t, 2, ownRec.State.Usage.Steps, "model plus local validation")
				require.Len(t, ownRec.State.History, 1)
				require.Equal(t, aiworkbench.CommerceGoalContent, func() string {
					var content string
					require.NoError(t, chat.DB.Raw("SELECT content FROM ai_workbench.messages WHERE id=?", ownReceipt.AssistantMessageID).Scan(&content).Error)
					return content
				}())
				facts, e := ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", ownRec.State.RunID)
				require.NoError(t, e)
				require.Len(t, facts, 1)
				require.Equal(t, ai.CommerceDecisionSchemaV2, facts[0].PromptKey)
				beforeKeys := keys.reads.Load()
				countOwn := func() int64 {
					var n int64
					require.NoError(t, f.owner.Table("product_collection_items").Where("organization_id=? AND actor_id=? AND source_kind=?", "B", "admin", "own").Count(&n).Error)
					return n
				}
				beforeOwn := countOwn()
				path := base + "/own-product-intakes/" + ownReceipt.AssistantMessageID
				call := func(method, path, actor, org, member, key, body string) (int, []byte) {
					req, e := http.NewRequest(method, server.URL+path, strings.NewReader(body))
					if e != nil {
						t.Error(e)
						return 0, nil
					}
					req.Header.Set("Authorization", "Bearer "+actor)
					req.Header.Set("X-Requested-Organization-ID", org)
					req.Header.Set("X-Expected-Member-ID", member)
					req.Header.Set("Content-Type", "application/json")
					if key != "" {
						req.Header.Set("Idempotency-Key", key)
					}
					res, e := server.Client().Do(req)
					if e != nil {
						t.Error(e)
						return 0, nil
					}
					defer res.Body.Close()
					out, e := io.ReadAll(res.Body)
					if e != nil {
						t.Error(e)
					}
					return res.StatusCode, out
				}
				for range 2 {
					code, out := call("GET", path, "admin", "B", "member-B-admin", "", "")
					require.Equal(t, 200, code, string(out))
					require.Contains(t, string(out), "Fixture own desk tray")
					require.Contains(t, string(out), "Price and currency?")
					require.NotContains(t, string(out), "29.99")
					read := readView("")
					require.NotNil(t, read.Messages[len(read.Messages)-1].CommerceGoal)
					require.NotNil(t, read.Messages[len(read.Messages)-1].CommerceGoal.OwnPreparation)
					require.Equal(t, beforeOwn, countOwn())
				}
				// A long natural answer is never an own-product preparation or Shopify draft source.
				ordinary := base + "/own-product-intakes/" + firstReply
				for _, route := range []struct{ method, path string }{{"GET", ordinary}, {"POST", ordinary}, {"POST", ordinary + "/shopify-preview"}} {
					key, body := "", ""
					if route.method == "POST" {
						key, body = uuid.NewString(), `{}`
					}
					code, out := call(route.method, route.path, "admin", "B", "member-B-admin", key, body)
					require.Equal(t, 404, code, "%s %s: %s", route.method, route.path, string(out))
				}
				require.Equal(t, beforeOwn, countOwn())
				for _, foreign := range [][3]string{{"admin", "A", "member-A-admin"}, {"admin", "B", "wrong-member"}} {
					code, _ := call("GET", path, foreign[0], foreign[1], foreign[2], "", "")
					require.GreaterOrEqual(t, code, 400)
				}
				f.grants.chatOnly.Store(true)
				code, _ = call("GET", path, "admin", "B", "member-B-admin", "", "")
				require.GreaterOrEqual(t, code, 400)
				f.grants.chatOnly.Store(false)
				nativeBody := func(command collection.Mutation, mappings ...*string) []byte {
					decisions := make([]nativeOwnRowDecision, len(mappings))
					for index, id := range mappings {
						raw, _ := json.Marshal(id)
						decisions[index] = nativeOwnRowDecision{Index: new(index), SourceID: raw}
					}
					commandRaw, _ := json.Marshal(command)
					raw, _ := json.Marshal(nativeOwnConfirmationInput{Command: commandRaw, Images: []collection.OwnIntakeImage{}, SuggestedRows: decisions})
					return raw
				}
				bad := `{"command":{"action":"create_product","product":{"title":"Fixture own desk tray","description":"","images":[]}},"images":[]}`
				code, out := call("POST", path, "admin", "B", "member-B-admin", uuid.NewString(), bad)
				require.Equal(t, 400, code, string(out))
				require.Equal(t, beforeOwn, countOwn())
				for _, partial := range []string{
					`{"command":{"action":"create_product","product":{"title":"Fixture own desk tray","description":"","images":[],"variants":[{"sourceId":"X1","title":"Desk tray","sku":"X1","currency":"USD","attributes":{}}]}},"images":[],"suggestedRows":[{"index":0,"sourceId":"X1"}]}`,
					`{"command":{"action":"create_product","product":{"title":"Fixture own desk tray","description":"","images":[],"variants":[{"sourceId":"X1","title":"Desk tray","sku":" ","currency":"USD","price":0,"attributes":{}}]}},"images":[],"suggestedRows":[{"index":0,"sourceId":"X1"}]}`,
				} {
					code, out = call("POST", path, "admin", "B", "member-B-admin", uuid.NewString(), partial)
					require.Equal(t, 400, code, string(out))
					require.Equal(t, beforeOwn, countOwn())
				}
				// The original normal Collection operation requires an explicit price.
				stock := 0
				product := collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}, Variants: []collection.OwnVariant{{SourceID: "X1", Title: "Fixture own desk tray", SKU: "X1", Currency: "USD", Price: 0, Stock: &stock}}}
				command := collection.Mutation{Action: "create_product", Product: &product}
				saveBody := nativeBody(command, new("X1"))
				saveKey := uuid.NewString()
				// Foreign or revoked callers cannot acquire the original confirmation.
				code, _ = call("POST", path, "admin", "B", "wrong-member", saveKey, string(saveBody))
				require.GreaterOrEqual(t, code, 400)
				f.grants.chatOnly.Store(true)
				code, _ = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(saveBody))
				require.GreaterOrEqual(t, code, 400)
				f.grants.chatOnly.Store(false)
				require.Equal(t, beforeOwn, countOwn())
				// Revoke only Chat use after the original route accepted the
				// request and the conversation row was locked, while the
				// original Collection permissions remain present.
				var lockObserved atomic.Bool
				require.NoError(t, chat.DB.Callback().Query().After("gorm:query").Register("fixture:revoke-native-chat-use", func(db *gorm.DB) {
					if _, locking := db.Statement.Clauses["FOR"]; locking && strings.Contains(db.Statement.SQL.String(), "conversations") && lockObserved.CompareAndSwap(false, true) {
						collectionOnly.Store(true)
					}
				}))
				code, out = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(saveBody))
				require.NoError(t, chat.DB.Callback().Query().Remove("fixture:revoke-native-chat-use"))
				collectionOnly.Store(false)
				require.True(t, lockObserved.Load(), "actual conversation lock ran")
				require.GreaterOrEqual(t, code, 400, string(out))
				require.Equal(t, beforeOwn, countOwn())
				// An old manual operation may already have used the exact
				// transport UUID and identical payload. It is never this card.
				manualIdentity, ok := authidentity.AuthenticatedIdentityFromContext(owner.actor)
				require.True(t, ok)
				manualIdentity.HomeOrganizationID = "A"
				manualCtx, e := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(owner.actor, manualIdentity), "Bearer admin")
				require.NoError(t, e)
				manual, e := app.nativeOwnIntake.Mutate(manualCtx, saveKey, command)
				require.NoError(t, e)
				require.NotEmpty(t, manual.ItemID)
				require.Equal(t, beforeOwn+1, countOwn())
				beforeOwn++
				var wg sync.WaitGroup
				codes := make([]int, 2)
				outputs := make([][]byte, 2)
				for i := range codes {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						codes[i], outputs[i] = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(saveBody))
					}(i)
				}
				wg.Wait()
				for i, status := range codes {
					require.Equal(t, 200, status, string(outputs[i]))
				}
				code, out = call("GET", path, "admin", "B", "member-B-admin", "", "")
				require.Equal(t, 200, code, string(out))
				var view ownIntakeView
				require.NoError(t, json.Unmarshal(out, &view))
				require.Equal(t, "saved", view.State, string(out))
				require.NotEmpty(t, view.ItemID)
				require.NotEqual(t, manual.ItemID, view.ItemID, "a manual operation cannot satisfy the new native card")
				require.Equal(t, beforeOwn+1, countOwn())
				origin, _, ok := app.store.CommerceGoalOrigin(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, c.Conversation.ID, ownReceipt.AssistantMessageID, "member-B-admin")
				require.True(t, ok)
				frozen, e := app.store.ReadNativeOwnIntake(ctx, origin)
				require.NoError(t, e)
				require.NotNil(t, frozen)
				require.Equal(t, saveKey, frozen.Key)
				operation, e := workstore.NativeOwnOperationRecord(origin, ownRec.State.RunID, *frozen)
				require.NoError(t, e)
				require.NotEqual(t, saveKey, operation.Key)
				require.NotContains(t, string(out), operation.Key)
				var item struct {
					PublicationID, ProductKey, SourceKind string
					OriginalVersion, Revision             uint64
				}
				require.NoError(t, f.owner.Table("product_collection_items").Select("publication_id,product_key,source_kind,original_version,revision").
					Where("id=? AND organization_id=? AND actor_id=?", view.ItemID, "B", "admin").Take(&item).Error)
				require.Equal(t, "own", item.SourceKind)
				require.Equal(t, collection.StableID("B", "admin", operation.Key), item.PublicationID)
				require.EqualValues(t, 1, item.OriginalVersion)
				require.EqualValues(t, 1, item.Revision)
				for _, table := range []string{"product_source_publications", "product_source_publication_receipts"} {
					var n int64
					require.NoError(t, f.owner.Table(table).Where("organization_id=? AND actor_id=? AND publication_id=? AND product_key=? AND catalog_version=1 AND catalog_publication_id=?", "B", "admin", item.PublicationID, item.ProductKey, item.PublicationID).Count(&n).Error)
					require.EqualValues(t, 1, n)
				}
				var snapshot catalogstore.SnapshotVersionRecord
				require.NoError(t, f.owner.Where("tenant_id=? AND product_key=? AND publication_id=? AND version=1", "B", item.ProductKey, item.PublicationID).Take(&snapshot).Error)
				require.Contains(t, string(snapshot.SnapshotJSON), "own_stock_declared")
				detail, e := app.nativeOwnIntake.ReadItem(manualCtx, view.ItemID)
				require.NoError(t, e)
				require.Len(t, detail.Product.Variants, 1)
				require.True(t, detail.Product.Variants[0].OwnStockDeclared)
				var operations int64
				require.NoError(t, f.owner.Table("product_collection_operations").Where("organization_id=? AND actor_id=? AND command_key=? AND id=?", "B", "admin", operation.Key, item.PublicationID).Count(&operations).Error)
				require.EqualValues(t, 1, operations)
				code, out = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(saveBody))
				require.Equal(t, 200, code, string(out))
				var replay ownIntakeView
				require.NoError(t, json.Unmarshal(out, &replay))
				require.Equal(t, view.ItemID, replay.ItemID)
				again, e := app.store.ReadNativeOwnIntake(ctx, origin)
				require.NoError(t, e)
				require.Equal(t, frozen, again, "the original nonce and confirmation never change")
				code, _ = call("POST", path, "admin", "B", "member-B-admin", uuid.NewString(), string(saveBody))
				require.GreaterOrEqual(t, code, 400)
				product.Title = "Changed payload"
				changed := nativeBody(command, new("X1"))
				code, _ = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(changed))
				require.GreaterOrEqual(t, code, 400)
				code, _ = call("POST", path+"/continue", "admin", "B", "member-B-admin", saveKey, "")
				require.GreaterOrEqual(t, code, 400)
				code, _ = call("POST", base+"/own-product-intakes/"+compareReceipt.AssistantMessageID, "admin", "B", "member-B-admin", uuid.NewString(), string(saveBody))
				require.GreaterOrEqual(t, code, 400)
				code, _ = call("POST", base+"/own-product-intakes/"+receipt.AssistantMessageID, "admin", "B", "member-B-admin", uuid.NewString(), string(saveBody))
				require.GreaterOrEqual(t, code, 400)

				// Archiving the saved product through its actual owner changes
				// only readback, never restarts the original create.
				_, e = owner.products.Mutate(owner.actor, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: view.ItemID, ExpectedRevision: 1})
				require.NoError(t, e)
				code, out = call("GET", path, "admin", "B", "member-B-admin", "", "")
				require.Equal(t, 200, code, string(out))
				var archived ownIntakeView
				require.NoError(t, json.Unmarshal(out, &archived))
				require.Equal(t, "recheck", archived.State)
				require.Empty(t, archived.ItemID)
				require.Equal(t, beforeOwn+1, countOwn())
				require.Equal(t, beforeKeys, keys.reads.Load())
				require.EqualValues(t, 7, count.Load())
				require.EqualValues(t, 7, create.Load())
				// Real source/readback intact; preserve the original one-attempt
				// semantics even if the application's ACK is lost on either side
				// of the original Collection commit.
				live := &productReviewLiveOrganizationAccess{resolver: deps.organizationResolver, now: time.Now}
				authority, e := collection.NewContextAuthorizer(live, auth)
				require.NoError(t, e)
				repo, e := collectionstore.NewRepository(ctx, f.owner, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
					return productsourcing.NewOwnProductWriter(tx, authority)
				})
				require.NoError(t, e)
				snapshots, e := catalogstore.NewBoundedSnapshotReader(f.owner, sourcing.MaxEncodedSnapshotBytes)
				require.NoError(t, e)
				// Explicitly saving only the product is different from a
				// silently omitted SKU. An actual second card permits that
				// choice, preserving the exact explicit command in its receipt.
				direct := readView("?prepare=send")
				require.NotNil(t, direct.Offer)
				code, out = call("POST", base+"/messages", "admin", "B", "member-B-admin", uuid.NewString(), string(body))
				require.Equal(t, 200, code, string(out))
				var omittedReceipt goalReceipt
				require.NoError(t, json.Unmarshal(out, &omittedReceipt))
				omitPath := base + "/own-product-intakes/" + omittedReceipt.AssistantMessageID
				// Conflicting explicit removal cannot coexist with a variant.
				contradictory := strings.Replace(string(saveBody), `"sourceId":"X1"}]`, `"sourceId":"unknown"}]`, 1)
				require.NotEqual(t, string(saveBody), contradictory)
				code, _ = call("POST", omitPath, "admin", "B", "member-B-admin", uuid.NewString(), contradictory)
				require.Equal(t, 400, code)
				code, _ = call("POST", omitPath, "admin", "B", "member-B-admin", uuid.NewString(), bad)
				require.Equal(t, 400, code)
				require.Equal(t, beforeOwn+1, countOwn())
				omitBody := string(nativeBody(collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}}}, nil))
				code, _ = call("POST", omitPath, "admin", "B", "member-B-admin", saveKey, omitBody)
				require.GreaterOrEqual(t, code, 400, "the original transport key cannot identify two different intake cards")
				require.Equal(t, beforeOwn+1, countOwn())
				// Use an existing manual command key with a different payload.
				manualKey := uuid.NewString()
				priorManual, e := app.nativeOwnIntake.Mutate(manualCtx, manualKey, collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Another manual fixture", Images: []string{}}})
				require.NoError(t, e)
				code, out = call("POST", omitPath, "admin", "B", "member-B-admin", manualKey, omitBody)
				require.Equal(t, 200, code, string(out))
				var omitted ownIntakeView
				require.NoError(t, json.Unmarshal(out, &omitted))
				require.Equal(t, "saved", omitted.State)
				require.NotEqual(t, priorManual.ItemID, omitted.ItemID)
				itemDetail, e := app.nativeOwnIntake.ReadItem(manualCtx, omitted.ItemID)
				require.NoError(t, e)
				require.Empty(t, itemDetail.Product.Variants)
				// A complete SKU without stock must not default to declared zero.
				direct = readView("?prepare=send")
				require.NotNil(t, direct.Offer)
				code, out = call("POST", base+"/messages", "admin", "B", "member-B-admin", uuid.NewString(), string(body))
				require.Equal(t, 200, code, string(out))
				var unknownStockReceipt goalReceipt
				require.NoError(t, json.Unmarshal(out, &unknownStockReceipt))
				noStockPath := base + "/own-product-intakes/" + unknownStockReceipt.AssistantMessageID
				noStockProduct := collection.OwnProduct{Title: "Fixture unknown stock", Images: []string{}, Variants: []collection.OwnVariant{{SourceID: "X1", Title: "Fixture unknown stock", SKU: "X1", Currency: "USD", Price: 1}}}
				noStockBody := nativeBody(collection.Mutation{Action: "create_product", Product: &noStockProduct}, new("X1"))
				code, out = call("POST", noStockPath, "admin", "B", "member-B-admin", uuid.NewString(), string(noStockBody))
				require.Equal(t, 200, code, string(out))
				var unknownStock ownIntakeView
				require.NoError(t, json.Unmarshal(out, &unknownStock))
				require.Equal(t, "saved", unknownStock.State)
				unknownDetail, e := app.nativeOwnIntake.ReadItem(manualCtx, unknownStock.ItemID)
				require.NoError(t, e)
				require.Len(t, unknownDetail.Product.Variants, 1)
				require.False(t, unknownDetail.Product.Variants[0].OwnStockDeclared)
				snapshot = catalogstore.SnapshotVersionRecord{}
				require.NoError(t, f.owner.Where("tenant_id=? AND product_key=? AND publication_id=? AND version=1", "B", unknownDetail.Item.Source.ProductKey, unknownDetail.Item.Source.PublicationID).Take(&snapshot).Error)
				require.NotContains(t, string(snapshot.SnapshotJSON), `"own_stock_declared":true`)
				// Three literal combinations, never the fourth Cartesian row.
				multiNotes := "native test question - add my own Fixture desk tray; Black M SKU BM USD 10 stock 0; Black L SKU BL CNY 20; White M SKU WM EUR 12 stock 3"
				partialNotes := "native test question - add my own Fixture desk tray SKU BM and SKU WM."
				newCard := func(notes string, multi, partial bool) (string, []byte) {
					t.Helper()
					ownMulti.Store(multi)
					ownPartial.Store(partial)
					defer func() { ownMulti.Store(false); ownPartial.Store(false) }()
					ready := readView("?prepare=send")
					require.NotNil(t, ready.Offer)
					msg, _ := json.Marshal(map[string]string{"content": notes, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": ready.Offer.RouteRevision})
					beforeCount, beforeCreate, beforeItems := count.Load(), create.Load(), countOwn()
					code, out := call("POST", base+"/messages", "admin", "B", "member-B-admin", uuid.NewString(), string(msg))
					require.Equal(t, 200, code, string(out))
					var result goalReceipt
					require.NoError(t, json.Unmarshal(out, &result))
					require.Equal(t, string(aiworkbench.PlanningComplete), result.State, string(out))
					require.Equal(t, beforeCount+1, count.Load())
					require.Equal(t, beforeCreate+1, create.Load())
					require.Equal(t, beforeItems, countOwn())
					path := base + "/own-product-intakes/" + result.AssistantMessageID
					code, out = call("GET", path, "admin", "B", "member-B-admin", "", "")
					require.Equal(t, 200, code, string(out))
					require.Equal(t, beforeItems, countOwn())
					return path, out
				}
				multiProduct := func() collection.OwnProduct {
					return collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}, Variants: []collection.OwnVariant{
						{SourceID: "BM", Title: "Black M", SKU: "BM", Currency: "USD", Price: 10, Stock: new(0), Attributes: map[string]string{"Color": "Black", "Size": "M"}},
						{SourceID: "BL", Title: "Black L", SKU: "BL", Currency: "CNY", Price: 20, Attributes: map[string]string{"Color": "Black", "Size": "L"}},
						{SourceID: "WM", Title: "White M", SKU: "WM", Currency: "EUR", Price: 12, Stock: new(3), Attributes: map[string]string{"Color": "White", "Size": "M"}},
					}}
				}
				checkProduct := func(view ownIntakeView, expected collection.OwnProduct) {
					t.Helper()
					require.Equal(t, "saved", view.State)
					actual, e := app.nativeOwnIntake.ReadItem(manualCtx, view.ItemID)
					require.NoError(t, e)
					require.EqualValues(t, 1, actual.Item.Source.Version)
					require.Len(t, actual.Product.Variants, len(expected.Variants))
					for _, want := range expected.Variants {
						found := false
						for _, v := range actual.Product.Variants {
							if v.SourceID != want.SourceID {
								continue
							}
							found = true
							require.Equal(t, want.SKU, v.SKU)
							require.NotNil(t, v.Price)
							require.Equal(t, want.Currency, v.Price.Currency)
							require.Equal(t, want.Price, v.Price.Amount)
							require.Equal(t, want.Stock != nil, v.OwnStockDeclared)
							if want.Stock != nil {
								require.NotNil(t, v.Stock)
								require.Equal(t, *want.Stock, *v.Stock)
							}
							got := map[string]string{}
							for _, attr := range v.Attributes {
								got[attr.Name] = attr.Value
							}
							require.Equal(t, want.Attributes, got)
						}
						require.True(t, found, want.SourceID)
					}
				}
				multiPath, multiView := newCard(multiNotes, true, false)
				var multiDraft ownIntakeView
				require.NoError(t, json.Unmarshal(multiView, &multiDraft))
				require.NotNil(t, multiDraft.Preparation)
				require.Len(t, multiDraft.Preparation.Rows, 3)
				require.Equal(t, "BL", multiDraft.Preparation.Rows[1].SKU)
				require.Nil(t, multiDraft.Preparation.Rows[1].StockSuggestion)
				require.NotContains(t, string(multiView), "White L")
				multiCount := countOwn()
				multi := multiProduct()
				multiCmd := collection.Mutation{Action: "create_product", Product: &multi}
				multiSave := nativeBody(multiCmd, new("BM"), new("BL"), new("WM"))
				for _, invalid := range [][]byte{
					nativeBody(multiCmd, new("BM"), new("BL")),            // missing decision
					nativeBody(multiCmd, new("BM"), new("BM"), new("WM")), // shared source
					nativeBody(multiCmd, new("BM"), new("missing"), new("WM")),
					[]byte(strings.Replace(string(multiSave), `"index":1`, `"index":0`, 1)),
					[]byte(strings.Replace(string(multiSave), `"index":1,"sourceId":"BL"`, `"index":1`, 1)),
					[]byte(strings.Replace(string(multiSave), `"index":1`, `"index":3`, 1)),
				} {
					code, out = call("POST", multiPath, "admin", "B", "member-B-admin", uuid.NewString(), string(invalid))
					require.Equal(t, 400, code, string(out))
					require.Equal(t, multiCount, countOwn())
				}
				for _, badVariant := range []func(*collection.OwnProduct){
					func(p *collection.OwnProduct) { p.Variants[1].Attributes = p.Variants[0].Attributes },
					func(p *collection.OwnProduct) { p.Variants[1].SKU = "bm" },
					func(p *collection.OwnProduct) { delete(p.Variants[1].Attributes, "Size") },
					func(p *collection.OwnProduct) { p.Variants[1].Attributes["Size"] = "" },
					func(p *collection.OwnProduct) { p.Variants[1].Currency = "" },
				} {
					invalid := multiProduct()
					badVariant(&invalid)
					code, out = call("POST", multiPath, "admin", "B", "member-B-admin", uuid.NewString(), string(nativeBody(collection.Mutation{Action: "create_product", Product: &invalid}, new("BM"), new("BL"), new("WM"))))
					require.Equal(t, 400, code, string(out))
					require.Equal(t, multiCount, countOwn())
				}
				multiKey := uuid.NewString()
				for _, foreign := range [][3]string{{"admin", "A", "member-A-admin"}, {"admin", "B", "wrong-member"}} {
					code, _ = call("POST", multiPath, foreign[0], foreign[1], foreign[2], multiKey, string(multiSave))
					require.GreaterOrEqual(t, code, 400)
				}
				f.grants.chatOnly.Store(true)
				code, _ = call("POST", multiPath, "admin", "B", "member-B-admin", multiKey, string(multiSave))
				require.GreaterOrEqual(t, code, 400)
				f.grants.chatOnly.Store(false)
				require.Equal(t, multiCount, countOwn())
				for i := range codes {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						codes[i], outputs[i] = call("POST", multiPath, "admin", "B", "member-B-admin", multiKey, string(multiSave))
					}(i)
				}
				wg.Wait()
				for i, status := range codes {
					require.Equal(t, 200, status, string(outputs[i]))
				}
				code, out = call("GET", multiPath, "admin", "B", "member-B-admin", "", "")
				require.Equal(t, 200, code, string(out))
				var multiSaved ownIntakeView
				require.NoError(t, json.Unmarshal(out, &multiSaved))
				checkProduct(multiSaved, multi)
				require.Equal(t, multiCount+1, countOwn())

				// Partial removal is recorded against the original row. A
				// user-added actual combination is not claimed as model data.
				editPath, _ := newCard(multiNotes, true, false)
				edited := multiProduct()
				edited.Variants = []collection.OwnVariant{edited.Variants[0], edited.Variants[2], {SourceID: "GM", Title: "Green M", SKU: "GM", Currency: "USD", Price: 13, Attributes: map[string]string{"Color": "Green", "Size": "M"}}}
				editSave := nativeBody(collection.Mutation{Action: "create_product", Product: &edited}, new("BM"), nil, new("WM"))
				code, out = call("POST", editPath, "admin", "B", "member-B-admin", uuid.NewString(), string(editSave))
				require.Equal(t, 200, code, string(out))
				var editedView ownIntakeView
				require.NoError(t, json.Unmarshal(out, &editedView))
				checkProduct(editedView, edited)
				require.Equal(t, multiCount+2, countOwn())

				// Two real SKU identities from the text may have missing
				// axes in a draft. Incomplete confirmation still cannot save.
				partialPath, partialView := newCard(partialNotes, false, true)
				var partialDraft ownIntakeView
				require.NoError(t, json.Unmarshal(partialView, &partialDraft))
				require.NotNil(t, partialDraft.Preparation)
				require.Len(t, partialDraft.Preparation.Rows, 2)
				require.Equal(t, map[string]string{"Color": ""}, partialDraft.Preparation.Rows[0].Attributes)
				missing := collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}, Variants: []collection.OwnVariant{
					{SourceID: "BM", Title: "Black", SKU: "BM", Currency: "USD", Price: 10},
					{SourceID: "WM", Title: "White", SKU: "WM", Currency: "EUR", Price: 12},
				}}
				code, out = call("POST", partialPath, "admin", "B", "member-B-admin", uuid.NewString(), string(nativeBody(collection.Mutation{Action: "create_product", Product: &missing}, new("BM"), new("WM"))))
				require.Equal(t, 400, code, string(out))
				require.Equal(t, multiCount+2, countOwn())
				missing.Variants[0].Attributes = map[string]string{"Color": "Black"}
				missing.Variants[1].Attributes = map[string]string{"Color": "White"}
				code, out = call("POST", partialPath, "admin", "B", "member-B-admin", uuid.NewString(), string(nativeBody(collection.Mutation{Action: "create_product", Product: &missing}, new("BM"), new("WM"))))
				require.Equal(t, 200, code, string(out))
				var partialSaved ownIntakeView
				require.NoError(t, json.Unmarshal(out, &partialSaved))
				checkProduct(partialSaved, missing)
				require.Equal(t, multiCount+3, countOwn())
				ownNoSKU.Store(true)
				emptyPath, emptyView := newCard("native test question - add only my own Fixture desk tray without SKU.", false, false)
				ownNoSKU.Store(false)
				var noSKU ownIntakeView
				require.NoError(t, json.Unmarshal(emptyView, &noSKU))
				require.NotNil(t, noSKU.Preparation)
				require.Empty(t, noSKU.Preparation.Rows)
				emptyProduct := collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}}
				emptySave := nativeBody(collection.Mutation{Action: "create_product", Product: &emptyProduct})
				require.Contains(t, string(emptySave), `"suggestedRows":[]`)
				code, out = call("POST", emptyPath, "admin", "B", "member-B-admin", uuid.NewString(), strings.Replace(string(emptySave), `"suggestedRows":[]`, `"suggestedRows":null`, 1))
				require.Equal(t, 400, code, string(out))
				require.Equal(t, multiCount+3, countOwn())
				code, out = call("POST", emptyPath, "admin", "B", "member-B-admin", uuid.NewString(), string(emptySave))
				require.Equal(t, 200, code, string(out))
				var emptySaved ownIntakeView
				require.NoError(t, json.Unmarshal(out, &emptySaved))
				checkProduct(emptySaved, emptyProduct)
				require.Equal(t, multiCount+4, countOwn())
				// A wrong row-local association from the model is not a
				// price or inventory declaration. Actual native readback
				// keeps the row identity, leaves those two fields unknown.
				ownCrossFacts.Store(true)
				crossPath, crossView := newCard("native test question - add my own tray; Black M SKU BM USD 10 stock 0; White L SKU WL EUR 20 stock 8", false, false)
				ownCrossFacts.Store(false)
				var crossDraft ownIntakeView
				require.NoError(t, json.Unmarshal(crossView, &crossDraft))
				require.NotNil(t, crossDraft.Preparation)
				require.Len(t, crossDraft.Preparation.Rows, 2)
				require.Equal(t, "BM", crossDraft.Preparation.Rows[0].SKU)
				require.Equal(t, "Black", crossDraft.Preparation.Rows[0].Attributes["Color"])
				require.Nil(t, crossDraft.Preparation.Rows[0].PriceSuggestion)
				require.Nil(t, crossDraft.Preparation.Rows[0].StockSuggestion)
				require.EqualValues(t, 20, *crossDraft.Preparation.Rows[1].PriceSuggestion.Amount)
				require.EqualValues(t, 8, *crossDraft.Preparation.Rows[1].StockSuggestion.Quantity)
				require.Equal(t, multiCount+4, countOwn())
				corrected := collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}, Variants: []collection.OwnVariant{
					{SourceID: "BM", Title: "Black M", SKU: "BM", Currency: "USD", Price: 10, Stock: new(0), Attributes: map[string]string{"Color": "Black", "Size": "M"}},
					{SourceID: "WL", Title: "White L", SKU: "WL", Currency: "EUR", Price: 20, Stock: new(8), Attributes: map[string]string{"Color": "White", "Size": "L"}},
				}}
				code, out = call("POST", crossPath, "admin", "B", "member-B-admin", uuid.NewString(), string(nativeBody(collection.Mutation{Action: "create_product", Product: &corrected}, new("BM"), new("WL"))))
				require.Equal(t, 200, code, string(out))
				var crossSaved ownIntakeView
				require.NoError(t, json.Unmarshal(out, &crossSaved))
				checkProduct(crossSaved, corrected)
				require.Equal(t, multiCount+5, countOwn())
				// Numeric specifications are not mistaken for the price during
				// either normalization or the ordinary Chat history readback.
				ownNumericGroup.Store(true)
				groupPath, groupView := newCard("native test question - add my own tray. Black 10/20 USD 30 and White 30", false, false)
				ownNumericGroup.Store(false)
				var groupDraft ownIntakeView
				require.NoError(t, json.Unmarshal(groupView, &groupDraft))
				require.Len(t, groupDraft.Preparation.Rows, 3)
				require.Equal(t, "10", groupDraft.Preparation.Rows[0].Attributes["Size"])
				require.Equal(t, "20", groupDraft.Preparation.Rows[1].Attributes["Size"])
				require.Equal(t, "30", groupDraft.Preparation.Rows[2].Attributes["Size"])
				require.Nil(t, groupDraft.Preparation.Rows[0].PriceSuggestion)
				require.Nil(t, groupDraft.Preparation.Rows[1].PriceSuggestion)
				// Only BM was returned. The wide quote still cannot bind the
				// omitted second SKU's or negated numeric statement to BM.
				ownWideQuote.Store(true)
				widePath, wideView := newCard("native test question - add my own tray. Black M SKU BM and White L SKU WL price not EUR 20 stock 8", false, false)
				ownWideQuote.Store(false)
				var wideDraft ownIntakeView
				require.NoError(t, json.Unmarshal(wideView, &wideDraft))
				require.Len(t, wideDraft.Preparation.Rows, 1)
				require.Equal(t, "BM", wideDraft.Preparation.Rows[0].SKU)
				require.Equal(t, map[string]string{"Color": "", "Size": ""}, wideDraft.Preparation.Rows[0].Attributes)
				require.Nil(t, wideDraft.Preparation.Rows[0].PriceSuggestion)
				require.Nil(t, wideDraft.Preparation.Rows[0].StockSuggestion)
				// A narrow model quote cannot drop the original range suffix.
				ownCroppedQuote.Store(true)
				croppedPath, croppedView := newCard("native test question - add my own tray; SKU A USD 10-20", false, false)
				ownCroppedQuote.Store(false)
				var croppedDraft ownIntakeView
				require.NoError(t, json.Unmarshal(croppedView, &croppedDraft))
				require.Len(t, croppedDraft.Preparation.Rows, 1)
				require.Equal(t, "A", croppedDraft.Preparation.Rows[0].SKU)
				require.Nil(t, croppedDraft.Preparation.Rows[0].PriceSuggestion)
				stableCalls := create.Load()
				for _, candidatePath := range []string{groupPath, widePath, croppedPath} {
					code, _ := call("GET", candidatePath, "admin", "B", "member-B-admin", "", "")
					require.Equal(t, 200, code)
				}
				require.Equal(t, stableCalls, create.Load())
				require.Equal(t, multiCount+5, countOwn())
				stableCount := countOwn()
				for _, committed := range []bool{false, true} {
					direct := readView("?prepare=send")
					require.NotNil(t, direct.Offer)
					messageBody, recoveryBody := body, saveBody
					if committed {
						ownMulti.Store(true)
						messageBody, _ = json.Marshal(map[string]string{"content": multiNotes, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": direct.Offer.RouteRevision})
						recoveryBody = multiSave
					}
					code, out = call("POST", base+"/messages", "admin", "B", "member-B-admin", uuid.NewString(), string(messageBody))
					ownMulti.Store(false)
					require.Equal(t, 200, code, string(out))
					var pendingReceipt goalReceipt
					require.NoError(t, json.Unmarshal(out, &pendingReceipt))
					require.Equal(t, string(aiworkbench.PlanningComplete), pendingReceipt.State)
					path := base + "/own-product-intakes/" + pendingReceipt.AssistantMessageID
					attempts := new(atomic.Int32)
					service, e := collection.NewService(nativeOwnAckWitness{Repository: repo, attempts: attempts, committed: committed}, authority, owner.access)
					require.NoError(t, e)
					app.nativeOwnIntake = service.WithSnapshots(snapshots)
					saveKey := uuid.NewString()
					code, out = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(recoveryBody))
					require.GreaterOrEqual(t, code, 400, string(out))
					pendingOrigin, _, ok := app.store.CommerceGoalOrigin(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, c.Conversation.ID, pendingReceipt.AssistantMessageID, "member-B-admin")
					require.True(t, ok)
					priorFrozen, e := app.store.ReadNativeOwnIntake(ctx, pendingOrigin)
					require.NoError(t, e)
					require.NotNil(t, priorFrozen)
					beforeRecovery := keys.reads.Load()
					for range 2 {
						code, out = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(recoveryBody))
						require.Equal(t, 200, code, string(out))
						code, out = call("GET", path, "admin", "B", "member-B-admin", "", "")
						require.Equal(t, 200, code, string(out))
						var receipt ownIntakeView
						require.NoError(t, json.Unmarshal(out, &receipt))
						if committed {
							require.Equal(t, "saved", receipt.State)
							require.NotEmpty(t, receipt.ItemID)
							checkProduct(receipt, multi)
						} else {
							require.Equal(t, "native_pending", receipt.State)
							require.Empty(t, receipt.Key)
						}
						require.EqualValues(t, 1, attempts.Load(), "never a second Collection attempt after the original ACK is unknown")
						require.Equal(t, beforeRecovery, keys.reads.Load())
						now, e := app.store.ReadNativeOwnIntake(ctx, pendingOrigin)
						require.NoError(t, e)
						require.Equal(t, priorFrozen, now)
					}
					if committed {
						stableCount++
					}
					require.Equal(t, stableCount, countOwn())
				}
				require.EqualValues(t, 19, count.Load())
				require.EqualValues(t, 19, create.Load())
				// A schema-valid, metered preparation without a current owner fails
				// only at local domain validation. It must not repair by sending the
				// same model request again or create a business object.
				invalidOffer := readView("?prepare=send")
				require.NotNil(t, invalidOffer.Offer)
				invalidBody, _ := json.Marshal(map[string]string{"content": "native test question - add my own Fixture own desk tray; SKU X1, 0 in stock", "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": invalidOffer.Offer.RouteRevision})
				invalidKey := uuid.NewString()
				priorOwner := app.nativeOwnIntake
				app.nativeOwnIntake = nil
				ownPrepare.Store(true)
				code, out = call("POST", base+"/messages", "admin", "B", "member-B-admin", invalidKey, string(invalidBody))
				app.nativeOwnIntake = priorOwner
				require.Equal(t, 200, code, string(out))
				var invalidReceipt goalReceipt
				require.NoError(t, json.Unmarshal(out, &invalidReceipt))
				require.Equal(t, string(aiworkbench.PlanningInvalidOutput), invalidReceipt.State, string(out))
				require.Empty(t, invalidReceipt.AssistantMessageID)
				invalidRun, found, e := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, invalidReceipt.UserMessageID, invalidReceipt.UserMessageID)
				require.NoError(t, e)
				require.True(t, found)
				require.Equal(t, agent.Stopped, invalidRun.State.Phase)
				require.Equal(t, agent.StopInvalidOutput, invalidRun.State.StopReason)
				require.EqualValues(t, 1, invalidRun.State.Usage.ModelCalls)
				require.Zero(t, invalidRun.State.Repairs)
				invalidFacts, e := ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", invalidRun.State.RunID)
				require.NoError(t, e)
				require.Len(t, invalidFacts, 1)
				require.True(t, invalidFacts[0].UsageKnown)
				invalidUsage, e := rt.usage.ReadCommerceGoalUsage(ctx, "B", "admin", "member-B-admin", invalidRun.State.RunID)
				require.NoError(t, e)
				require.EqualValues(t, 1, invalidUsage.KnownRounds)
				readsBefore := keys.reads.Load()
				for range 2 {
					code, out = call("POST", base+"/messages", "admin", "B", "member-B-admin", invalidKey, string(invalidBody))
					require.Equal(t, 200, code, string(out))
					var replay goalReceipt
					require.NoError(t, json.Unmarshal(out, &replay))
					require.Equal(t, invalidReceipt, replay)
					readView("")
				}
				require.EqualValues(t, 20, count.Load())
				require.EqualValues(t, 20, create.Load())
				require.Equal(t, readsBefore, keys.reads.Load())
				require.Equal(t, stableCount, countOwn())
				scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
				current, e := app.store.Get(ctx, scope, c.Conversation.ID)
				require.NoError(t, e)
				closed := true
				_, e = app.store.SetMetadata(ctx, scope, c.Conversation.ID, current.MetadataRevision, aiworkbench.MetadataChange{Archived: &closed})
				require.NoError(t, e)
				code, _ = call("GET", path, "admin", "B", "member-B-admin", "", "")
				require.GreaterOrEqual(t, code, 400)
				code, _ = call("POST", path, "admin", "B", "member-B-admin", saveKey, string(saveBody))
				require.GreaterOrEqual(t, code, 400)
				require.Equal(t, stableCount, countOwn())
			}
			// With no active project, the same explicit Discover intent may
			// show recent terminal original queries locally, never to the model.
			// The earlier saved-but-running jobs and other memberships are not
			// eligible, even though their originals exist in the owner DB.
			_, err = projectStore.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(),
				pc.Command{Operation: "archive", ID: project.ID, Expected: project.Revision}, nil)
			require.NoError(t, err)
			now := time.Now().UTC()
			saved := owner.saveTerminalQuery(t, owner.access.scope, "private-saved-query-fixture", "123456789",
				goalStorageSample("B000923456", "private-job-original-fixture", "1 piece", 99.99, now))
			other := owner.access.scope
			other.MemberID = "old-member-B-admin"
			owner.saveTerminalQuery(t, other, "private-old-member-query", "",
				goalStorageSample("B000923457", "private member original", "1 piece", 19.99, now))
			other.OrganizationID, other.MemberID = "A", "member-A-admin"
			owner.saveTerminalQuery(t, other, "private-other-org-query", "",
				goalStorageSample("B000923458", "private org original", "1 piece", 39.99, now))
			// A valid owner query may not be safe to display. Preserve long
			// Unicode text exactly, skip unsafe labels without hiding the
			// other current originals, and mark the list incomplete.
			longKeyword := strings.Repeat("测", 180)
			owner.saveTerminalQuery(t, owner.access.scope, longKeyword, "",
				goalStorageSample("B000923459", "private unicode original", "1 piece", 29.99, now))
			owner.saveTerminalQuery(t, owner.access.scope, "https://fixture.invalid/query", "",
				goalStorageSample("B000923460", "private URL original", "1 piece", 29.99, now))
			owner.saveTerminalQuery(t, owner.access.scope, "fixture-tab\tkeyword", "",
				goalStorageSample("B000923461", "private tab original", "1 piece", 29.99, now))
			var beforeJobs int64
			require.NoError(t, owner.db.Table("data_acquisition_jobs").Count(&beforeJobs).Error)
			f.grants.chatOnly.Store(false)
			owner.access.denied = false
			for _, mode := range []*atomic.Bool{&localSample, &localCompare, &ownPrepare, &ownMulti, &ownPartial, &ownNoSKU, &ownCrossFacts, &ownNumericGroup, &ownWideQuote, &ownCroppedQuote} {
				mode.Store(false)
			}
			localTool.Store(true)
			open = workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			code, raw, err = acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), open)
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			require.NoError(t, json.Unmarshal(raw, &c))
			base = workbenchChatBase + "/" + c.Conversation.ID
			direct := readView("?prepare=send")
			require.NotNil(t, direct.Offer)
			newBody, err := json.Marshal(map[string]string{"content": "native test question - find market opportunities", "plainReply": aiworkbench.PlainReplyVersion,
				"commerceGoalRouteRevision": direct.Offer.RouteRevision})
			require.NoError(t, err)
			reuseKey := uuid.NewString()
			countBefore, createBefore := count.Load(), create.Load()
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", reuseKey, string(newBody))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var reuseReceipt goalReceipt
			require.NoError(t, json.Unmarshal(raw, &reuseReceipt))
			require.Equal(t, string(aiworkbench.PlanningComplete), reuseReceipt.State, string(raw))
			reuseRecord, found, err := store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, reuseReceipt.UserMessageID, reuseReceipt.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			require.EqualValues(t, 1, reuseRecord.State.Usage.ModelCalls)
			require.Len(t, reuseRecord.State.History, 2)
			require.Equal(t, goalread.DiscoverRef(), reuseRecord.State.History[1].Tool)
			require.Equal(t, agent.StopReason("message_goal_local_only"), reuseRecord.State.StopReason)
			var beforeJobsAudit int64
			require.NoError(t, run.Table("product_agent_tool_calls").Where("run_id = ?", reuseRecord.State.RunID).Count(&beforeJobsAudit).Error)
			require.EqualValues(t, 1, beforeJobsAudit)
			reads := keys.reads.Load()
			readSaved := func(want bool) {
				code, raw, err = acquisitionHTTPRequest(server, "GET", base, "admin", "B", "", "")
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				if want {
					require.Contains(t, string(raw), "private-saved-query-fixture")
					require.Contains(t, string(raw), "类目过滤 123456789")
					require.Contains(t, string(raw), longKeyword)
					require.Contains(t, string(raw), "尚未查全")
					require.Contains(t, string(raw), "不代表与本次关键词匹配")
				} else {
					require.NotContains(t, string(raw), "private-saved-query-fixture")
				}
				for _, private := range []string{"private-job-original-fixture", "private-old-member-query", "private-other-org-query", "under sink organizer", "fixture.invalid/query", "fixture-tab", saved.ID, saved.BatchID} {
					require.NotContains(t, string(raw), private)
				}
			}
			readSaved(true)
			owner.access.denied = true
			readSaved(false)
			owner.access.denied = false
			readSaved(true)
			batch, err := owner.products.ReadBatch(owner.actor, saved.BatchID)
			require.NoError(t, err)
			_, err = owner.products.Mutate(owner.actor, uuid.NewString(), collection.Mutation{Action: "archive_batch", BatchID: batch.ID, ExpectedRevision: batch.Revision})
			require.NoError(t, err)
			readSaved(false)
			code, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", reuseKey, string(newBody))
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var replay goalReceipt
			require.NoError(t, json.Unmarshal(raw, &replay))
			require.Equal(t, reuseReceipt, replay)
			require.EqualValues(t, countBefore+1, count.Load())
			require.EqualValues(t, createBefore+1, create.Load())
			require.Equal(t, reads, keys.reads.Load())
			var afterJobs int64
			require.NoError(t, owner.db.Table("data_acquisition_jobs").Count(&afterJobs).Error)
			require.Equal(t, beforeJobs, afterJobs)
			require.False(t, ledger.CommerceGoalDirectPrepared())
			require.Zero(t, accountingSQL.Load(), "native usage-only has no platform accounting or sweep")
			t.Log("actual storage-only Chat, distinct configured-route CAS, one direct answer, local-only source read, original receipt and revoked Agent permission; no ordinary/legacy planner; platform accounting SQL=0, no settler")
		},
	})
}
