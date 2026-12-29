//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

// A deterministic concurrent T0 barrier: the handler misses Replay before
// calling Admit; a separate actual PostgreSQL transaction commits the old
// exact receipt, then the selected purpose rejects prospective admission.
type retainedRouteAdmissionGap struct {
	aiworkbench.StoreRouteGateway
	entered, resume chan struct{}
}

func (g retainedRouteAdmissionGap) Admit(ctx context.Context, scope aiworkbench.Scope, chat, member, content string) (aiworkbench.StoreRouteRequest, error) {
	close(g.entered)
	select {
	case <-g.resume:
	case <-ctx.Done():
		return aiworkbench.StoreRouteRequest{}, ctx.Err()
	}
	return g.StoreRouteGateway.Admit(ctx, scope, chat, member, content)
}

// The retained full composition uses the SAME original Chat planner, executor,
// Run, invocation and Collection owners. All provider replies and source
// statements in this disposable PostgreSQL fixture are synthetic.
func TestRetainedFullCommerceGoalOnOriginalChat(t *testing.T) {
	startIsolatedChatPostgres(t)
	for _, scenario := range []string{ai.CommerceDecisionSchema, ai.CommerceDecisionSchemaV2, "v2-no-original-capacity", "v2-followups"} {
		t.Run(scenario, func(t *testing.T) {
			version := scenario
			protocolOnly := scenario == "v2-no-original-capacity"
			if protocolOnly || scenario == "v2-followups" {
				version = ai.CommerceDecisionSchemaV2
			}
			var oldCalls, counts, creates atomic.Int32
			var multi, localTool, unknown atomic.Bool
			var frozen map[string]json.RawMessage
			testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
				commerceTaskFunds: 200_000_000, plainReply: true,
				transport: func(*testing.T, *atomic.Int32) http.RoundTripper {
					return platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
						rec := httptest.NewRecorder()
						rec.Header().Set("Content-Type", "application/json")
						if req.URL.Host != "api.openai.com" {
							return nil, fmt.Errorf("fixture rejects unexpected destination")
						}
						var wire map[string]json.RawMessage
						require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
						switch req.URL.Path {
						case "/v1/chat/completions":
							require.Equal(t, "Bearer managed-fixture-key", req.Header.Get("Authorization"))
							oldCalls.Add(1)
							fmt.Fprintf(rec, `{"id":"retained-fixture","model":%s,"choices":[{"index":0,"message":{"role":"assistant","content":"{\"answer\":\"Original plain answer\",\"listingRequest\":false,\"revisionHint\":\"none\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, wire["model"])
						case "/v1/responses/input_tokens", "/v1/responses":
							require.Equal(t, "Bearer synthetic-dynamic-B", req.Header.Get("Authorization"))
							require.JSONEq(t, `"future-openai-retained-2026-01-01"`, string(wire["model"]))
							format := ai.CommerceDecisionFormat
							if version == ai.CommerceDecisionSchemaV2 {
								format = ai.CommerceDecisionFormatV2
							}
							require.JSONEq(t, format, string(wire["text"]))
							require.NotContains(t, string(wire["input"]), "private-retained-fixture")
							require.NotContains(t, string(wire["input"]), "Original plain answer")
							if req.URL.Path == "/v1/responses/input_tokens" {
								require.NotContains(t, wire, "stream")
								counts.Add(1)
								frozen = wire
								fmt.Fprint(rec, `{"object":"response.input_tokens","input_tokens":24}`)
							} else {
								require.Equal(t, "true", string(wire["stream"]))
								require.Equal(t, "text/event-stream", req.Header.Get("Accept"))
								creates.Add(1)
								for k, v := range frozen {
									require.JSONEq(t, string(v), string(wire[k]))
								}
								action := `{"action":{"kind":"propose","text":"Configured commerce answer.","sources":[]}}`
								if unknown.Load() {
									return nil, fmt.Errorf("fixture lost original ACK")
								}
								if localTool.Load() {
									ref := goalread.DiscoverRef()
									action = fmt.Sprintf(`{"action":{"kind":"tool","tool":{"id":%q,"version":%q},"from":null}}`, ref.ID, ref.Version)
								}
								if multi.Load() {
									action = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture own desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"evidence":"Black M SKU BM USD 10 stock 0","sku":"BM","priceSuggestion":{"amount":10,"currency":"USD","evidence":"USD 10"},"stockSuggestion":{"quantity":0,"evidence":"stock 0"}},{"attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"M"}],"evidence":"White M SKU WM EUR 12 stock 3","sku":"WM","priceSuggestion":{"amount":12,"currency":"EUR","evidence":"EUR 12"},"stockSuggestion":{"quantity":3,"evidence":"stock 3"}}],"questions":[]}}}`
								}
								goalWireStreamReply(t, rec, int(creates.Load()), "future-openai-retained-2026-01-01", action)
							}
						default:
							return nil, fmt.Errorf("fixture rejects unexpected endpoint")
						}
						return rec.Result(), nil
					})
				},
				retainedStartup: func(t *testing.T, f *acquisitionHTTPFixture, original *productAgentApplication, chat AIWorkbenchDependencies, collections *collection.Service, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer) {
					ctx := t.Context()
					f.grants.orgByActor = map[string]string{"admin": "B"}
					auth.SetRolePolicyReader(nativeGoalRolePolicy{})
					a := original.content
					ledger, admission, run, points := a.config.Ledger, a.textAdmission, a.store, a.points
					a.config.ContentOnly, a.config.ContentImageConfigurationOnly = true, true
					reader := a.config.CurrentTextPolicies.(q.SharedTextReader)
					service := reader.Service.(*d.SharedModelService)
					oldCatalog := service.Catalog.(*q.SharedCatalog)
					tenant := dynamicGoalTenant{org: "B", actor: "admin", member: "member-B-admin", model: "future-openai-retained"}
					if version == ai.CommerceDecisionSchemaV2 {
						tenant.protocolAbility = ai.CommerceActionTestAbilityV2
						tenant.withTextTests = true
					}
					docs := new(dynamicDocumentWitness)
					docs.protocolOnly.Store(protocolOnly)
					tenants := []dynamicGoalTenant{tenant}
					qualified, keys, resetDocuments, _ := dynamicGoalConfiguredModels(t, f, tenants, docs)
					tenant = tenants[0]
					oldCatalog.Platform = qualified.Catalog.(*q.SharedCatalog).Platform
					a.config.ChannelCredentials = keys

					chat.RetainedFullDynamicCommerceGoal = true
					chat.ChatTurnsEnabled = true
					chat.ChatIntentTextPolicies = map[string]governed.RoutePolicy{"B": fixtureChatIntentPolicy(chat.PlanningTextPolicies["B"])}
					chat.resolver, chat.authorizer = deps.organizationResolver, auth
					module, err := buildAIWorkbenchModule(ctx, chat, original)
					require.NoError(t, err)
					m := module.(aiWorkbenchModule)
					app := m.application
					require.Same(t, a, app.agent)
					require.Same(t, ledger, app.plan.text.Ledger)
					require.Same(t, admission, app.plan.text.Admission)
					require.Same(t, run, app.agent.store)
					require.Same(t, points, app.agent.points)
					require.Same(t, service, app.fullCommerceRouteOwner())
					require.Nil(t, app.commerceGoalRuntime)
					require.Equal(t, aiworkbench.ContentTaskKind, m.ExecutionKind())

					require.NoError(t, ps.InstallSchema(f.owner))
					projectStore, err := ps.New(f.owner)
					require.NoError(t, err)
					projectAuth := &projectSources{resolver: deps.organizationResolver, policy: auth}
					projects := &pc.Service{Store: projectStore, Authorize: projectAuth.authorize}
					project, err := projectStore.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-retained-fixture", Goal: "local evidence only", Kind: "PRODUCT_RESEARCH"}}, nil)
					require.NoError(t, err)
					owner := newSavedGoalOwner(t, f.owner, project.ID)
					owners := researchProjects{service: projects, auth: projectAuth}
					owner.research.Projects = owners
					app.attachProjectScopes(projectStore)
					models, err := newDynamicCommerceGoalModels(app, service, app.plan.text, points, nil)
					require.NoError(t, err)
					require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, run))
					require.NoError(t, workstore.VerifyOwnIntakes(ctx, chat.DB))
					app.nativeOwnIntake = collections
					app.ownIntake = collections
					require.True(t, app.configuredCommerceChat("B"))
					require.True(t, m.GeneralComposeAvailable("B"))

					routes := m.routes
					var listing *titleToShopifyFixture
					if version == ai.CommerceDecisionSchemaV2 {
						var target workstore.ChatTurnTarget
						require.NoError(t, f.owner.Raw("SELECT current_database() AS database, host(inet_server_addr()) AS address, inet_server_port() AS port").Scan(&target).Error)
						// startIsolatedChatPostgres provisions this disposable
						// database through a loopback host port; PostgreSQL can
						// report its own private container address.
						require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", target.Database)
						address := net.ParseIP(target.Address)
						require.True(t, address != nil && (address.IsLoopback() || address.IsPrivate()))
						require.NoError(t, workstore.InstallMessageListings(ctx, f.owner, "ai_workbench_runtime", target))
						require.NoError(t, workstore.InstallMessageListingGoalSelections(ctx, f.owner, "ai_workbench_runtime", target))
						require.NoError(t, workstore.VerifyMessageListingGoalSelections(ctx, chat.DB))
						ident, ok := authidentity.AuthenticatedIdentityFromContext(owner.actor)
						require.True(t, ok)
						ident.HomeOrganizationID = "A"
						ownCtx, e := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(owner.actor, ident), "Bearer admin")
						require.NoError(t, e)
						history, e := newOwnProductHistoryReader(f.owner)
						require.NoError(t, e)
						collections.WithOwnHistory(history)
						listing = newTitleToShopifyFixture(t, ownCtx, f.owner, app, deps, auth)
						require.True(t, app.messageListings.goals)
						routes = append(routes, listing.routes()...)
					}
					server := httptest.NewServer(buildCurrentApplicationHTTPServer(routes, deps).Handler)
					defer server.Close()
					call := func(method, path, key, body string) (int, []byte) {
						req, e := http.NewRequest(method, server.URL+path, strings.NewReader(body))
						require.NoError(t, e)
						req.Header.Set("Authorization", "Bearer admin")
						req.Header.Set("X-Requested-Organization-ID", "B")
						req.Header.Set("X-Expected-Member-ID", "member-B-admin")
						req.Header.Set("Content-Type", "application/json")
						if key != "" {
							req.Header.Set("Idempotency-Key", key)
						}
						res, e := server.Client().Do(req)
						require.NoError(t, e)
						defer res.Body.Close()
						raw, e := io.ReadAll(res.Body)
						require.NoError(t, e)
						return res.StatusCode, raw
					}
					must := func(method, path, key, body string) []byte {
						code, raw := call(method, path, key, body)
						require.Equal(t, 200, code, string(raw))
						return raw
					}
					open := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
					var c struct{ Conversation aiworkbench.Conversation }
					require.NoError(t, json.Unmarshal(must("POST", workbenchChatBase, uuid.NewString(), open), &c))
					base := workbenchChatBase + "/" + c.Conversation.ID
					read := func(query string) goalChatRead {
						var v goalChatRead
						require.NoError(t, json.Unmarshal(must("GET", base+query, "", ""), &v))
						return v
					}
					purpose := string(ai.OperationCommerceGoalDecision)
					allow := func(context.Context) error { return nil }
					current, _, err := service.Current(ctx, "B")
					require.NoError(t, err)
					_, err = service.ChooseModelPurpose(ctx, "B", "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: current.ID, Purpose: purpose, Clear: true}, allow)
					require.NoError(t, err)
					require.Equal(t, "UNSELECTED", m.CommerceRouteState(ctx, "B"))
					require.Empty(t, m.CommerceRouteState(ctx, "A"))
					legacy := read("")
					require.True(t, legacy.Plain)
					require.Nil(t, legacy.Offer)
					oldKey := uuid.NewString()
					originalBody := `{"plainReply":"chat-plain-reply-v2","content":"Original question"}`
					originalAck := must("POST", base+"/messages", oldKey, originalBody)
					require.Contains(t, string(originalAck), `"state":"COMPLETE"`)
					require.EqualValues(t, 1, oldCalls.Load())
					require.Zero(t, counts.Load())
					options, err := service.ModelPurposes(ctx, "B", purpose)
					require.NoError(t, err)
					var selected *d.ModelOption
					for _, o := range options.Options {
						if o.Model == tenant.model {
							copy := o
							selected = &copy
						}
					}
					require.NotNil(t, selected)
					require.True(t, selected.Ready)
					_, err = service.ChooseModelPurpose(ctx, "B", "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: options.Revision, Purpose: purpose, Reference: &selected.Reference, Quote: selected.Quote}, allow)
					require.NoError(t, err)
					require.Equal(t, "SELECTED", m.CommerceRouteState(ctx, "B"))
					resetDocuments()
					startKeys, startDocs := keys.reads.Load(), docs.reads.Load()
					for _, query := range []string{"", "?limit=50", "?before=2"} {
						v := read(query)
						require.Nil(t, v.Offer)
						require.True(t, v.NeedsModelRefresh)
						require.False(t, v.Plain)
					}
					require.Equal(t, startDocs, docs.reads.Load())
					require.Equal(t, startKeys, keys.reads.Load())
					require.JSONEq(t, string(originalAck), string(must("POST", base+"/messages", oldKey, originalBody)))
					require.EqualValues(t, 1, oldCalls.Load())
					f.grants.chatOnly.Store(true)
					denied := read("?prepare=send")
					require.Nil(t, denied.Offer)
					require.Equal(t, startDocs, docs.reads.Load())
					require.Equal(t, startKeys, keys.reads.Load())
					f.grants.chatOnly.Store(false)
					v := read("?prepare=send")
					require.NotNil(t, v.Offer, "%+v", v)
					require.EqualValues(t, startDocs+2, docs.reads.Load())
					require.Equal(t, ai.ModelUsageOnly, v.Offer.BillingMode)
					for _, invalid := range []string{originalBody, `{"plainReply":"chat-plain-reply-v2","content":"Invalid","commerceGoalRouteRevision":"` + strings.Repeat("a", 64) + `"}`} {
						code, raw := call("POST", base+"/messages", uuid.NewString(), invalid)
						require.GreaterOrEqual(t, code, 400, string(raw))
					}
					require.Equal(t, startKeys, keys.reads.Load())
					for _, suffix := range []string{"/turns", "/intent"} {
						code, raw := call("POST", base+suffix, uuid.NewString(), `{"content":"Old implicit route"}`)
						require.GreaterOrEqual(t, code, 400, "%s: %s", suffix, raw)
					}
					require.Len(t, read("").Messages, 2)
					require.Zero(t, counts.Load())
					require.Zero(t, creates.Load())
					require.EqualValues(t, 1, oldCalls.Load())

					send := func(content string) (goalReceipt, string, string) {
						v := read("")
						require.NotNil(t, v.Offer)
						body, e := json.Marshal(map[string]string{"plainReply": aiworkbench.PlainReplyVersion, "content": content, "commerceGoalRouteRevision": v.Offer.RouteRevision})
						require.NoError(t, e)
						key := uuid.NewString()
						raw := must("POST", base+"/messages", key, string(body))
						var ack goalReceipt
						require.NoError(t, json.Unmarshal(raw, &ack))
						require.Equal(t, "COMPLETE", ack.State, string(raw))
						require.JSONEq(t, string(raw), string(must("POST", base+"/messages", key, string(body))))
						return ack, key, string(body)
					}
					checkAnswer := func(message string, expected bool) {
						t.Helper()
						if version != ai.CommerceDecisionSchemaV2 {
							return
						}
						require.NotNil(t, oldCatalog.Platform.ConfirmChatReply)
						record, found, e := run.LookupContext(ctx, agent.Scope{OrganizationID: tenant.org, ActorID: tenant.actor}, agent.MessageGoalContextKind, message, message)
						require.NoError(t, e)
						require.True(t, found)
						fact, e := ledger.ReadModelInvocation(ctx, tenant.org, agent.StepCallID(record.State.RunID, 1))
						require.NoError(t, e)
						valid, e := oldCatalog.Platform.ConfirmChatReply(ctx, fact)
						require.NoError(t, e)
						require.Equal(t, expected, valid)
						if expected {
							// The agent is complete. If the original message was not
							// delivered or its owner cannot be read, do not buy a retry.
							missing, err := workstore.New(chat.DB.Where("1=0"))
							require.NoError(t, err)
							unavailable := &aiWorkbenchApplication{store: missing}
							require.ErrorIs(t, unavailable.verifyDeliveredReply(ctx, record, fact), aiworkbench.ErrUnavailable)
							hint, ok := goalresult.FromRecord(record)
							require.True(t, ok)
							hint.RevisionHint = "point-11"
							payload, err := json.Marshal(hint)
							require.NoError(t, err)
							record.State.DomainProposal = &agent.DomainProposal{Kind: goalresult.Kind, Payload: payload}
							proposal, err := json.Marshal(record.State.DomainProposal)
							require.NoError(t, err)
							record.State.Validation.CandidateHash = fmt.Sprintf("%x", sha256.Sum256(proposal))
							_, ok = goalresult.FromRecord(record)
							require.True(t, ok, "the agent alone accepts a hint unknown to Chat")
							require.ErrorIs(t, app.verifyDeliveredReply(ctx, record, fact), aiworkbench.ErrUnavailable)
							for _, change := range []func(*ai.InvocationRecord){
								func(f *ai.InvocationRecord) { f.AgentRunID = uuid.NewString() },
								func(f *ai.InvocationRecord) { f.MemberID = "other-member" },
								func(f *ai.InvocationRecord) { f.UserID = "other-actor" },
							} {
								unbound := fact
								change(&unbound)
								verified, err := oldCatalog.Platform.ConfirmChatReply(ctx, unbound)
								require.ErrorIs(t, err, aiworkbench.ErrUnavailable, "missing original run cannot authorize a replacement paid test")
								require.False(t, verified)
							}
						}
					}
					checkReuse := func(expected, documentsPending bool) {
						t.Helper()
						if !tenant.withTextTests {
							return
						}
						s := oldCatalog.Platform
						client := newOwnedTextHTTPClient(t, responsesFixture{service: service, management: s.Management, platform: s}, q.PlatformOpenAITextProbeOperator{Organization: tenant.org, Actor: tenant.actor, Member: tenant.member, Project: s.ProjectID}, true)
						before := keys.reads.Load()
						var view struct {
							TextProviders map[string]q.OwnedTextProvider
						}
						require.NoError(t, json.Unmarshal([]byte(client(200, tenant.org, "GET", "", "", nil)), &view))
						models := view.TextProviders[tenant.connection].Models
						require.Len(t, models, 1)
						require.Equal(t, tenant.model, models[0].Model)
						require.True(t, models[0].CommerceActionCurrent, "the strict v2 test survives a cold or expired document cache")
						require.Equal(t, documentsPending, models[0].CommerceDocumentsPending)
						require.Equal(t, expected, models[0].TextReplyReused, "only a real Chat answer is reusable")
						require.Equal(t, expected, models[0].Ready)
						pending := false
						for _, item := range view.TextProviders[tenant.connection].PendingAbilityPrices {
							if item.Model == tenant.model && slices.Contains(item.Abilities, "text") {
								pending = true
							}
						}
						require.Equal(t, expected && documentsPending, pending, "the list must queue only missing text prices")
						if expected && !documentsPending {
							quote := client(200, tenant.org, "GET", "/"+tenant.connection+"/text-test?model="+tenant.model+"&offerKey="+uuid.NewString(), "", nil)
							require.Contains(t, quote, "already-verified", quote)
							require.NotContains(t, quote, "quoteToken")
						}
						require.Equal(t, before, keys.reads.Load())
					}
					checkReuse(false, false)
					answer, _, _ := send("Retained business question")
					checkAnswer(answer.UserMessageID, true)
					checkReuse(true, false)
					if scenario == "v2-followups" {
						// The provider fixture checks Count/Create byte inputs, while send
						// replays each original key and checkAnswer verifies delivery.
						checkInput := func(goal string, prior []string) {
							t.Helper()
							var raw string
							require.NoError(t, json.Unmarshal(frozen["input"], &raw))
							var data struct {
								Goal    string                             `json:"goal"`
								History []struct{ User, Assistant string } `json:"ordinaryHistory"`
							}
							require.NoError(t, json.Unmarshal([]byte(raw), &data))
							require.Equal(t, goal, data.Goal)
							require.Len(t, data.History, len(prior))
							for i, user := range prior {
								require.Equal(t, user, data.History[i].User)
								require.Equal(t, "Configured commerce answer.", data.History[i].Assistant)
							}
						}
						prior := []string{"Retained business question"}
						checkInput(prior[0], nil)
						for i := 1; i <= 7; i++ {
							next := fmt.Sprintf("把第二个方案改成英文 %d", i)
							ack, key, _ := send(next)
							if i == 2 {
								scope := aiworkbench.Scope{OrganizationID: tenant.org, ActorID: tenant.actor}
								h, cmd, e := app.store.HistoryForCommand(ctx, scope, key)
								require.NoError(t, e)
								require.Len(t, h, 5)
								require.NotEmpty(t, cmd.DirectReplyBinding())
								profile, ok := aiworkbench.DecodeCommerceGoalProfile(cmd.ModelProfile)
								require.True(t, ok)
								id := agent.ExecutionIdentity{OrganizationID: tenant.org, ActorID: tenant.actor, MemberID: tenant.member}
								single := cmd.WorkScope
								single.CommerceGoalApproval = profile.OfferRevision(id, cmd.ConversationID)
								single.CommerceGoalRouteRevision = ""
								require.True(t, profile.MatchesMessageRoute(single, id, cmd.ConversationID))
								require.False(t, profile.AllowsOrdinaryHistory(single, id, cmd.ConversationID))
								// A lost middle turn must stop reconstruction of the frozen input.
								// It must never bridge to the earlier valid pair.
								for name, change := range map[string]struct {
									sql string
									id  string
								}{
									"other member":                       {"UPDATE ai_workbench.commands SET member_id='different-member' WHERE user_message_id=?", h[2].ID},
									"damaged receipt":                    {"UPDATE ai_workbench.commands SET terminal_digest=repeat('f',64) WHERE user_message_id=?", h[2].ID},
									"different account":                  {`UPDATE ai_workbench.commands SET planner_model_profile=jsonb_set(planner_model_profile,'{profile,credentialOwner}','"other-owner"',false) WHERE user_message_id=?`, h[2].ID},
									"same enterprise rotated credential": {`UPDATE ai_workbench.commands SET planner_model_profile=jsonb_set(planner_model_profile,'{profile,model,CredentialVersion}','"another-version"',false) WHERE user_message_id=?`, h[2].ID},
									"first reply still missing when current question arrived": {"UPDATE ai_workbench.messages SET sequence=sequence+100 WHERE id=?", h[1].ID},
								} {
									t.Run(name, func(t *testing.T) {
										tx := f.owner.Begin()
										require.NoError(t, tx.Error)
										defer tx.Rollback()
										res := tx.Exec(change.sql, change.id)
										require.NoError(t, res.Error)
										require.EqualValues(t, 1, res.RowsAffected)

										reader, e := workstore.New(tx)
										require.NoError(t, e)
										candidate, _, e := reader.HistoryForCommand(ctx, scope, key)
										require.ErrorIs(t, e, aiworkbench.ErrUnavailable)
										require.Empty(t, candidate)
									})
								}
							}
							checkInput(next, prior)
							checkAnswer(ack.UserMessageID, true)
							require.EqualValues(t, i+1, counts.Load())
							require.EqualValues(t, i+1, creates.Load())
							prior = append(prior, next)
							if len(prior) > aiworkbench.PlainReplyPairs {
								prior = prior[1:]
							}
						}
						localTool.Store(true)
						tool, _, _ := send("Consult my existing local research projects")
						checkAnswer(tool.UserMessageID, false)
						localTool.Store(false)
						post, _, _ := send("Which part is in English?")
						checkInput("Which part is in English?", nil)
						checkAnswer(post.UserMessageID, true)
						require.EqualValues(t, 10, counts.Load())
						require.EqualValues(t, 10, creates.Load())
						return
					}
					if tenant.withTextTests {
						// Simulate the next day for the saved proof and public document gate.
						// Never touch the original message, test receipt, or invocation ledger.
						qualified, original, err := service.ReadModelPurpose(ctx, tenant.org, ai.OperationCommerceGoalDecision, "")
						require.NoError(t, err)
						require.Equal(t, protocolOnly, qualified.CommerceConfiguration.OriginWithoutCapacity)
						tomorrow := time.Now().Add(ai.CommerceModelCapacityLifetime + time.Minute)
						clock := func() time.Time { return tomorrow }
						oldCatalog.Now, oldCatalog.Platform.Catalog.Now = clock, clock
						checkReuse(true, true)
						saved, current, err := service.ReadModelPurpose(ctx, tenant.org, ai.OperationCommerceGoalDecision, "")
						if protocolOnly {
							require.ErrorIs(t, err, d.ErrNeedsConfiguration)
							require.Nil(t, saved.CommerceConfiguration)
							require.Equal(t, "MODEL_CAPACITY_MISSING", saved.Reason)
							require.Empty(t, current)
						} else {
							require.NoError(t, err)
							require.Equal(t, original, current)
							require.False(t, saved.CommerceConfiguration.Capacity.CurrentAt(tomorrow))
						}
						_, _, err = service.CommerceDecisionRoute(ctx, tenant.org)
						require.ErrorIs(t, err, d.ErrCommerceDocumentsRefresh)
						oldCatalog.Now, oldCatalog.Platform.Catalog.Now = nil, nil
						resetDocuments()
						beforeKeys, beforeDocs := keys.reads.Load(), docs.reads.Load()
						checkReuse(true, true)
						require.True(t, read("").NeedsModelRefresh)
						require.Equal(t, beforeDocs, docs.reads.Load(), "opening configuration or Chat never refreshes public data")
						require.NotNil(t, read("?prepare=send").Offer)
						_, restored, err := service.ReadModelPurpose(ctx, tenant.org, ai.OperationCommerceGoalDecision, "")
						require.NoError(t, err)
						require.Equal(t, original, restored)
						_, route, err := service.CommerceDecisionRoute(ctx, tenant.org)
						require.NoError(t, err)
						require.Equal(t, original, route)
						require.Equal(t, beforeKeys, keys.reads.Load())
						checkReuse(true, false)
						// A delivered answer replaces only the paid OK test. Text prices
						// come from current official material, even after a cold restart.
						s := oldCatalog.Platform
						op := q.PlatformOpenAITextProbeOperator{Organization: tenant.org, Actor: tenant.actor, Member: tenant.member, Project: s.ProjectID}
						allow := func(context.Context) bool { return true }
						detail := func() q.AccountAbilities {
							t.Helper()
							v, err := s.AccountAbilities(ctx, op, tenant.connection, tenant.model, true, allow)
							require.NoError(t, err)
							return v
						}
						currentPrice := &q.DirectoryRate{Currency: "USD", Input: 1000000, Output: 2000000, Cached: 100000}
						v := detail()
						require.Equal(t, currentPrice, v.TextRate)
						require.False(t, v.TextPricePending)
						resetDocuments()
						docs.unavailable.Store(true)
						checkReuse(true, true)
						cold := detail()
						require.Nil(t, cold.TextRate)
						require.True(t, cold.TextPricePending)
						recoverPrice := func(authorize func(context.Context) bool) (string, error) {
							return s.RecoverAbilityPrice(ctx, op, tenant.connection, tenant.model, "text", v.ModelVersion, v.CredentialRevision, true, authorize)
						}
						_, err = recoverPrice(func(context.Context) bool { return false })
						require.ErrorIs(t, err, q.ErrModelQueryForbidden)
						status, err := recoverPrice(allow)
						require.NoError(t, err)
						require.Equal(t, "pending", status)
						docs.unavailable.Store(false)
						// Permission lost after the public sheet must stop the card read.
						readCount := docs.reads.Load()
						status, err = recoverPrice(func(context.Context) bool { return docs.reads.Load() == readCount })
						require.ErrorIs(t, err, q.ErrModelQueryForbidden)
						require.Empty(t, status)
						require.Equal(t, readCount+1, docs.reads.Load())
						status, err = recoverPrice(allow)
						require.NoError(t, err)
						require.Equal(t, "current", status)
						require.Equal(t, currentPrice, detail().TextRate)
						checkReuse(true, false)
						require.Equal(t, beforeKeys, keys.reads.Load())
					}
					require.EqualValues(t, 1, counts.Load())
					require.EqualValues(t, 1, creates.Load())
					require.EqualValues(t, 1, oldCalls.Load())
					view := read("")
					require.Len(t, view.Messages, 4)
					require.Contains(t, string(must("GET", base, "", "")), "Configured commerce answer.")
					require.NotNil(t, view.Messages[2].Usage)
					require.EqualValues(t, 1, view.Messages[2].Usage.ModelCalls)
					require.Equal(t, ai.ModelUsageOnly, view.Messages[2].Usage.BillingMode)
					require.Equal(t, "0", view.Messages[2].Usage.SettledMicropoints)
					if protocolOnly {
						// Use the original delivered reply, without issuing an ordinary
						// probe. The default must not erase the existing Chat override.
						defaults := qualified
						catalog := defaults.Catalog.(*q.SharedCatalog)
						catalog.Catalog, err = q.NewCatalog(fixedMiniPurposeDefinitions(tenant.org))
						require.NoError(t, err)
						catalog.Managed.Catalog = catalog.Catalog
						catalog.PurposeEnabled = func(string, ai.Operation) bool { return true }
						before := keys.reads.Load()
						options, e := defaults.TextChoices(ctx, tenant.org)
						require.NoError(t, e)
						var opt d.ModelOption
						for _, o := range options.Options {
							if o.Model == tenant.model && d.OwnedTextConnection(o.Reference) == tenant.connection {
								opt = o
							}
						}
						require.True(t, opt.Ready)
						require.Equal(t, ai.ModelUsageOnly, opt.BillingMode)
						saved, e := defaults.ChooseText(ctx, tenant.org, tenant.actor, uuid.NewString(), d.TextChoiceInput{ExpectedRevision: options.Revision, Reference: opt.Reference, Quote: opt.Quote})
						require.NoError(t, e)
						require.Equal(t, selected.Reference, saved.Payload.SharedModels.ModelPurposes[purpose].Reference)
						prior, digest, e := defaults.CommerceDecisionRoute(ctx, tenant.org)
						require.NoError(t, e)
						_, e = defaults.ChooseModelPurpose(ctx, tenant.org, tenant.actor, uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: saved.ID, Purpose: purpose, Clear: true}, allow)
						require.NoError(t, e)
						inherits, e := defaults.CommerceDecisionSelection(ctx, tenant.org)
						require.NoError(t, e)
						require.True(t, inherits)
						menu, e := defaults.ModelPurposes(ctx, tenant.org, purpose)
						require.NoError(t, e)
						require.False(t, menu.Rows[0].Specified)
						require.NotNil(t, menu.Rows[0].Current)
						require.True(t, menu.Rows[0].Current.Ready)
						require.Equal(t, selected.Reference, menu.Rows[0].Current.Reference)
						inherited, current, e := defaults.CommerceDecisionRoute(ctx, tenant.org)
						require.NoError(t, e)
						require.Equal(t, digest, current)
						require.Equal(t, prior.Text, inherited.Text)
						require.Equal(t, before, keys.reads.Load())
						require.EqualValues(t, 1, creates.Load())
						return
					}
					if version == ai.CommerceDecisionSchemaV2 {
						multi.Store(true)
						var before, after int64
						ownItems := f.owner.Table("product_collection_items").Where("organization_id=? AND actor_id=? AND source_kind=?", "B", "admin", "own")
						require.NoError(t, ownItems.Count(&before).Error)
						ack, _, _ := send("Fixture own desk tray; Black M SKU BM USD 10 stock 0; White M SKU WM EUR 12 stock 3")
						checkAnswer(ack.UserMessageID, false)
						checkReuse(true, false) // A newer business draft cannot erase the completed Chat answer.
						path := base + "/own-product-intakes/" + ack.AssistantMessageID
						var card ownIntakeView
						require.NoError(t, json.Unmarshal(must("GET", path, "", ""), &card))
						require.NotNil(t, card.Preparation)
						require.Len(t, card.Preparation.Rows, 2)
						unready, _ := call("GET", base+"/listing/goals/"+ack.UserMessageID+"/selection", "", "")
						require.Equal(t, 404, unready, "no saved owner receipt yet")
						stock0, stock3 := 0, 3
						product := collection.OwnProduct{Title: "Fixture own desk tray", Images: []string{}, Variants: []collection.OwnVariant{
							{SourceID: "BM", Title: "Black M", SKU: "BM", Currency: "USD", Price: 10, Stock: &stock0, Attributes: map[string]string{"Color": "Black", "Size": "M"}},
							{SourceID: "WM", Title: "White M", SKU: "WM", Currency: "EUR", Price: 12, Stock: &stock3, Attributes: map[string]string{"Color": "White", "Size": "M"}},
						}}
						command, e := json.Marshal(collection.Mutation{Action: "create_product", Product: &product})
						require.NoError(t, e)
						raw, e := json.Marshal(nativeOwnConfirmationInput{Command: command, Images: []collection.OwnIntakeImage{}, SuggestedRows: []nativeOwnRowDecision{{Index: new(0), SourceID: json.RawMessage("\"BM\"")}, {Index: new(1), SourceID: json.RawMessage("\"WM\"")}}})
						require.NoError(t, e)
						key := uuid.NewString()
						require.NoError(t, json.Unmarshal(must("POST", path, key, string(raw)), &card))
						require.Equal(t, "saved", card.State)
						require.NotEmpty(t, card.ItemID)
						var replay ownIntakeView
						require.NoError(t, json.Unmarshal(must("POST", path, key, string(raw)), &replay))
						require.Equal(t, card.ItemID, replay.ItemID)
						require.NoError(t, json.Unmarshal(must("GET", path, "", ""), &replay))
						require.Equal(t, card.ItemID, replay.ItemID)
						require.NoError(t, ownItems.Count(&after).Error)
						require.Equal(t, before+1, after)
						ident, ok := authidentity.AuthenticatedIdentityFromContext(owner.actor)
						require.True(t, ok)
						ident.HomeOrganizationID = "A"
						ownCtx, e := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(owner.actor, ident), "Bearer admin")
						require.NoError(t, e)
						item, e := collections.ReadItem(ownCtx, card.ItemID)
						require.NoError(t, e)
						require.Len(t, item.Product.Variants, 2)
						for _, want := range product.Variants {
							found := false
							for _, got := range item.Product.Variants {
								if got.SourceID != want.SourceID {
									continue
								}
								found = true
								require.Equal(t, want.SKU, got.SKU)
								require.NotNil(t, got.Price)
								require.Equal(t, want.Currency, got.Price.Currency)
								require.Equal(t, want.Price, got.Price.Amount)
								require.True(t, got.OwnStockDeclared)
								require.NotNil(t, got.Stock)
								require.Equal(t, *want.Stock, *got.Stock)
							}
							require.True(t, found)
						}
						listing.checkNativeOwnListing(t, server, chat.DB, base, ack.UserMessageID, ack.AssistantMessageID, card.ItemID, product)
						require.EqualValues(t, 2, counts.Load())
						require.EqualValues(t, 2, creates.Load())
					}
					multi.Store(false)
					localTool.Store(true)
					beforeCount, beforeCreate := counts.Load(), creates.Load()
					ack, _, _ := send("Consult my existing local research projects")
					rec, found, e := run.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, ack.UserMessageID, ack.UserMessageID)
					require.NoError(t, e)
					require.True(t, found)
					checkAnswer(ack.UserMessageID, false)
					require.True(t, hasGoalReads(rec.State.History))
					require.Equal(t, agent.StopReason("message_goal_local_only"), rec.State.StopReason)
					require.Equal(t, beforeCount+1, counts.Load())
					require.Equal(t, beforeCreate+1, creates.Load())
					localTool.Store(false)
					unknown.Store(true)
					beforeCount, beforeCreate = counts.Load(), creates.Load()
					offer := read("").Offer
					require.NotNil(t, offer)
					failedBody, _ := json.Marshal(map[string]string{"plainReply": aiworkbench.PlainReplyVersion, "content": "Unknown original ACK", "commerceGoalRouteRevision": offer.RouteRevision})
					failedKey := uuid.NewString()
					code, failedRaw := call("POST", base+"/messages", failedKey, string(failedBody))
					require.EqualValues(t, beforeCount+1, counts.Load())
					require.EqualValues(t, beforeCreate+1, creates.Load())
					// Original request remains a readback, never a second model send.
					_, _ = call("POST", base+"/messages", failedKey, string(failedBody))
					require.EqualValues(t, beforeCount+1, counts.Load())
					require.EqualValues(t, beforeCreate+1, creates.Load())
					require.Equal(t, 200, code, string(failedRaw))
					var failed goalReceipt
					require.NoError(t, json.Unmarshal(failedRaw, &failed))
					require.NotEmpty(t, failed.UserMessageID)
					checkAnswer(failed.UserMessageID, false)
					result := read("")
					var observed bool
					for _, m := range result.Messages {
						if m.ID == failed.UserMessageID {
							require.NotNil(t, m.Usage)
							require.Equal(t, "unknown", m.Usage.State)
							observed = true
						}
					}
					require.True(t, observed)

					originalGateway := app.storeRoute.Gateway
					gap := retainedRouteAdmissionGap{StoreRouteGateway: originalGateway, entered: make(chan struct{}), resume: make(chan struct{})}
					app.storeRoute.Gateway = gap
					raceKey, raceContent := uuid.NewString(), "Original intent accepted during admission"
					raceBody, _ := json.Marshal(map[string]string{"content": raceContent})
					type raceResult struct {
						code int
						raw  []byte
						err  error
					}
					done := make(chan raceResult, 1)
					beforeCount, beforeCreate = counts.Load(), creates.Load()
					beforeMessages := len(read("").Messages)
					go func() {
						code, raw, err := acquisitionHTTPRequest(server, "POST", base+"/intent", "admin", "B", raceKey, string(raceBody))
						done <- raceResult{code, raw, err}
					}()
					select {
					case <-gap.entered:
					case early := <-done:
						t.Fatalf("admission gap not entered: %d %s %v", early.code, early.raw, early.err)
					case <-time.After(10 * time.Second):
						t.Fatal("admission gap not entered")
					}
					// Original no-send terminal receipt, using the original
					// Store on a distinct real transaction after the handler's
					// replay miss. No fixture invocation is created.
					prior, replayed, e := app.store.BeginStoreRoute(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, c.Conversation.ID, raceKey,
						aiworkbench.StoreRouteRequest{Content: raceContent, MemberID: "member-B-admin", Unavailable: true})
					close(gap.resume)
					require.NoError(t, e)
					require.False(t, replayed)
					require.Equal(t, string(aiworkbench.PlanningFailedBeforeDispatch), prior.State)
					var race raceResult
					select {
					case race = <-done:
					case <-time.After(10 * time.Second):
						t.Fatal("admission gap did not return")
					}
					app.storeRoute.Gateway = originalGateway
					require.NoError(t, race.err)
					require.Equal(t, 200, race.code, string(race.raw))
					var priorReplay goalReceipt
					require.NoError(t, json.Unmarshal(race.raw, &priorReplay))
					require.Equal(t, prior.State, priorReplay.State)
					persisted, found, e := app.store.ReplayStoreRoute(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, c.Conversation.ID, raceKey, "member-B-admin", raceContent)
					require.NoError(t, e)
					require.True(t, found)
					require.Equal(t, prior.UserMessageID, persisted.UserMessageID)
					require.Equal(t, prior.IdempotencyKey, persisted.IdempotencyKey)
					require.Equal(t, prior.State, persisted.State)
					require.Len(t, read("").Messages, beforeMessages+2)
					require.JSONEq(t, string(race.raw), string(must("POST", base+"/intent", raceKey, string(raceBody))))
					require.Equal(t, beforeCount, counts.Load())
					require.Equal(t, beforeCreate, creates.Load())
					require.EqualValues(t, 1, oldCalls.Load())
					require.Equal(t, app.agent.config.Limits, app.commerceGoalLimits())
				},
			})
		})
	}
}
