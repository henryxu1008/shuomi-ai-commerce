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
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	rs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
)

type dynamicGoalTenant struct {
	org, actor, member, model, project, connection string
	protocolAbility                                string
	withTextTests                                  bool
}

// Only the deliberately synthetic project publication in this test permits
// transfer of its discovery result to its own fixed destination. The real
// dynamic constructor defaults to message-only and cannot infer this from read.
type syntheticGoalDisclosure map[string]dynamicGoalTenant

func (g syntheticGoalDisclosure) AdmitsCommerceGoalDestination(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) bool {
	d, ok := g[id.OrganizationID]
	return ctx.Err() == nil && ok && id.ActorID == d.actor && id.MemberID == d.member && p.Model.CountedCommerceAction() &&
		p.CredentialOwner == d.org && p.Model.ConnectionID == d.connection && p.Model.ModelID == d.model+"-2026-01-01"
}

func (g syntheticGoalDisclosure) AuthorizeCommerceGoalDisclosure(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding, h []agent.Observation) error {
	if !g.AdmitsCommerceGoalDestination(ctx, id, p) || !b.Valid() || b.MessageGoal.MemberID != id.MemberID {
		return agent.ErrUnavailable
	}
	for _, obs := range h {
		if obs.Tool.ID == "" {
			continue
		}
		var payload struct {
			Proof struct{ Pins []struct{ Project string } }
		}
		if obs.Tool != goalread.DiscoverRef() || json.Unmarshal(obs.Output, &payload) != nil ||
			len(payload.Proof.Pins) != 1 || payload.Proof.Pins[0].Project != g[id.OrganizationID].project {
			return agent.ErrUnavailable
		}
	}
	return nil
}

// A real native PostgreSQL claim already won by another worker. The
// second call uses the same authoritative ledger (not a fake ready flag).
type duplicateDynamicGoalClaim struct{ *led.GormInvocationRecorder }

func (d duplicateDynamicGoalClaim) ClaimCommerceGoalInvocation(ctx context.Context, f ai.InvocationRecord, grant ai.InvocationTaskBudget) (bool, error) {
	won, err := d.GormInvocationRecorder.ClaimCommerceGoalInvocation(ctx, f, grant)
	if !won || err != nil {
		return false, err
	}
	return d.GormInvocationRecorder.ClaimCommerceGoalInvocation(ctx, f, grant)
}

// The model-side facts are derived using real Gin registration, the original
// governed strict action test and immutable PostgreSQL receipt, and existing
// purpose selection; no old planning/content anchor is used.
type dynamicDocumentWitness struct {
	reads                               atomic.Int32
	unavailable, changed, movedSnapshot atomic.Bool
	protocolOnly                        atomic.Bool
}

func dynamicGoalConfiguredModels(t *testing.T, f *acquisitionHTTPFixture, tenants []dynamicGoalTenant, witness ...*dynamicDocumentWitness) (*d.SharedModelService, *witnessGoalSecrets, func(), func()) {
	t.Helper()
	repo, err := rs.New(f.owner)
	require.NoError(t, err)
	channels := newHTTPChannelFixture(f.owner).owner
	management, err := cred.NewManagement(channels, channels, nil)
	require.NoError(t, err)
	management = management.WithRegistrations(channels, channels)
	catalog, err := q.NewCatalog(nil)
	require.NoError(t, err)
	prices := &d.PlatformPricesService{Repository: repo}
	shared := &q.SharedCatalog{Catalog: catalog, Credentials: repo, Prices: prices, Managed: &q.ManagedDefinitions{Catalog: catalog, Bindings: repo, Registrations: channels, Metadata: channels}}
	platform := &q.PlatformChannels{ProjectID: "fixture-project", MaintainerOrganization: "fixture-maintainer", Reader: repo, Writer: repo, Catalog: shared, Management: management, OpenAIResponsesRegistration: true}
	shared.Platform = platform
	service := &d.SharedModelService{Repository: repo, Catalog: shared}
	client, err := pgx.ParseConfig(f.owner.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", client.Host)
	pool, err := f.owner.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(12)
	require.NoError(t, f.owner.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='model_route_config_writer') THEN CREATE ROLE model_route_config_writer; END IF; END $$").Error)
	var name string
	require.NoError(t, f.owner.Raw("SELECT current_database()").Scan(&name).Error)
	require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", name)
	require.NoError(t, f.owner.Exec("GRANT CONNECT ON DATABASE "+name+" TO product_agent_runtime,model_route_config_writer; GRANT USAGE ON SCHEMA public TO product_agent_runtime,model_route_config_writer").Error)
	fixture := responsesFixture{db: f.owner, postgresPort: int(client.Port), prices: prices, service: service, platform: platform, channels: channels, management: management}
	ledger := fixturePlatformTestLedger(t, &fixture)
	service.Repository = platform.Writer
	keys := &witnessGoalSecrets{Store: channels}
	docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		require.Empty(t, req.Header.Get("Authorization"))
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "developers.openai.com", req.URL.Host)
		require.Empty(t, req.URL.RawQuery)
		require.Empty(t, req.Header.Get("Cookie"))
		if len(witness) == 1 {
			witness[0].reads.Add(1)
			if witness[0].unavailable.Load() {
				return nil, fmt.Errorf("fixture: unavailable official documents")
			}
		}
		proxy := req.Clone(req.Context())
		for _, tenant := range tenants {
			if strings.HasSuffix(req.URL.Path, "/"+tenant.model+".md") {
				proxy.URL.Path = strings.ReplaceAll(req.URL.Path, tenant.model, "future-openai")
				body := strings.ReplaceAll(officialPricingFixture(t, proxy), "future-openai", tenant.model)
				if len(witness) == 1 && witness[0].changed.Load() {
					body += "\nVendor card changed.\n"
				}
				snapshot := tenant.model + "-2026-01-01"
				if len(witness) == 1 && witness[0].movedSnapshot.Load() {
					snapshot = tenant.model + "-2026-03-01"
				}
				body = strings.ReplaceAll(body, "- Default snapshot: `"+tenant.model+"`", "- Default snapshot: `"+snapshot+"`")
				if len(witness) != 1 || !witness[0].protocolOnly.Load() {
					body = strings.Replace(body, "- Output modalities: text\n", "- Output modalities: text\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n", 1)
				}
				body += "\n## Supported features\n\n- structured_outputs\n"
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		body := officialPricingFixture(t, proxy)
		rows := ""
		priced := map[string]bool{}
		for _, tenant := range tenants {
			if priced[tenant.model] {
				continue
			}
			priced[tenant.model] = true
			rows += "| " + tenant.model + " | $1 | $2 | $0.1 |\n"
		}
		body = strings.Replace(body, "| future-openai | $1 | $2 | $0.1 |", strings.TrimSpace(rows), 1)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var invalidUpgrade atomic.Bool
	probe := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "api.openai.com", req.URL.Host)
		var owner dynamicGoalTenant
		for _, tenant := range tenants {
			if req.Header.Get("Authorization") == "Bearer synthetic-dynamic-"+tenant.org {
				owner = tenant
			}
		}
		require.NotEmpty(t, owner.org)
		body := ""
		switch req.URL.Path {
		case "/v1/models":
			body = fmt.Sprintf(`{"data":[{"id":%q,"object":"model"}]}`, owner.model)
		case "/v1/responses/input_tokens", "/v1/responses":
			var input map[string]json.RawMessage
			require.NoError(t, json.NewDecoder(req.Body).Decode(&input))
			require.Equal(t, fmt.Sprintf("%q", owner.model), string(input["model"]))
			format := ai.CommerceDecisionFormat
			answer := `{"action":{"kind":"tool","tool":{"id":"fixture.read","version":"v1"},"from":{"callId":"fixture-observation","refs":["r1"]}}}`
			if owner.protocolAbility == ai.CommerceActionTestAbilityV2 && strings.Contains(string(input["text"]), "commerce_action_v2") {
				format = ai.CommerceDecisionFormatV2
				if !invalidUpgrade.Load() {
					answer = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture bin","description":"","brand":null,"attributes":[],"questions":[],"variants":[{"attributes":[{"name":"Color","value":"Red"}],"evidence":"Red R stock 0","sku":"R","priceSuggestion":null,"stockSuggestion":{"quantity":0,"evidence":"stock 0"}},{"attributes":[{"name":"Color","value":"Blue"}],"evidence":"Blue B","sku":"B","priceSuggestion":null,"stockSuggestion":null}]}}}`
				}
			}
			require.JSONEq(t, format, string(input["text"]))
			if req.URL.Path == "/v1/responses/input_tokens" {
				body = `{"object":"response.input_tokens","input_tokens":24}`
			} else {
				body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, owner.model+"-2026-01-01", answer)
			}
		default:
			t.Fatal("unexpected synthetic verification path")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, keys, probe, docs)
	require.NoError(t, err)
	purpose := string(ai.OperationCommerceGoalDecision)
	const purposePath = "/enterprise/model-purposes"
	pr := newPurposeHTTPClient(t, service, &imagePurposeLiveResolver{})
	for i := range tenants {
		x := &tenants[i]
		actor := q.PlatformOpenAITextProbeOperator{Organization: x.org, Project: platform.ProjectID, Member: x.member, Actor: x.actor}
		request := newOwnedTextHTTPClient(t, fixture, actor, true)
		var reg struct{ Result cred.RegistrationResult }
		require.NoError(t, json.Unmarshal([]byte(request(200, x.org, "POST", "/create", uuid.NewString(), map[string]any{"expectedMemberId": x.member, "input": cred.RegistrationInput{Name: "dynamic own model", Template: cred.OfficialMiniTemplate, APIKey: "synthetic-dynamic-" + x.org}})), &reg))
		x.connection = reg.Result.Connection.ConnectionID
		path := "/" + x.connection
		request(200, x.org, "POST", path+"/text-directory", "", map[string]any{"expectedMemberId": x.member, "expectedRevision": "1", "ability": ai.CommerceActionTestAbility})
		request(200, x.org, "POST", path+"/text-drafts", uuid.NewString(), map[string]any{"expectedMemberId": x.member, "expectedCredentialRevision": "1", "expectedRevision": d.NoRevision, "model": x.model})
		qualify := func(ability, expected string) {
			key := uuid.NewString()
			query := path + "/text-test?ability=" + ability + "&offerKey=" + key + "&model=" + x.model
			var v struct{ Result q.TextTestView }
			require.NoError(t, json.Unmarshal([]byte(request(200, x.org, "GET", query, "", nil)), &v))
			require.NotNil(t, v.Result.Offer, "%+v", v.Result)
			offer := v.Result
			require.NoError(t, json.Unmarshal([]byte(request(200, x.org, "POST", path+"/text-test", key, map[string]any{"expectedMemberId": x.member, "ability": ability, "model": x.model, "credentialRevision": "1", "modelVersion": offer.ModelVersion, "offerId": offer.Offer.ID, "quoteToken": offer.Offer.QuoteToken})), &v))
			require.Equal(t, expected, v.Result.Status)
		}
		protocolOnly := len(witness) == 1 && witness[0].protocolOnly.Load()
		if protocolOnly {
			require.Equal(t, ai.CommerceActionTestAbilityV2, x.protocolAbility)
			qualify(x.protocolAbility, "verified")
			witness[0].protocolOnly.Store(false)
			platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, keys, probe, docs)
			require.NoError(t, err)
			shared.RefreshCommerceDocuments(t.Context(), cred.OfficialOpenAIChannel, x.model, func(context.Context) bool { return true })
		} else {
			qualify(ai.CommerceActionTestAbility, "verified")
		}
		view := pr("GET", purposePath+"/options/"+purpose, x.org, "", "")
		require.Equal(t, 200, view.Code, view.Body.String())
		var options struct{ View d.ModelPurposeView }
		require.NoError(t, json.Unmarshal(view.Body.Bytes(), &options))
		var selected *d.ModelOption
		for _, o := range options.View.Options {
			if o.Model == x.model {
				require.Nil(t, selected, "one current registered option")
				copy := o
				selected = &copy
			} else {
				require.False(t, o.Ready, "legacy model cannot acquire commerce qualification")
			}
		}
		require.NotNil(t, selected)
		o := *selected
		require.True(t, o.Ready, "%+v", o)
		body, _ := json.Marshal(struct {
			d.ModelPurposeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{d.ModelPurposeInput{ExpectedRevision: options.View.Revision, Purpose: purpose, Reference: &o.Reference, Quote: o.Quote}, "member-a"})
		saved := pr("POST", purposePath+"/select", x.org, uuid.NewString(), string(body))
		require.Equal(t, 200, saved.Code, saved.Body.String())
		if x.protocolAbility == ai.CommerceActionTestAbilityV2 && !protocolOnly {
			old, revision, e := service.ReadModelPurpose(t.Context(), x.org, ai.OperationCommerceGoalDecision, "")
			require.NoError(t, e)
			require.True(t, old.Ready)
			require.NotNil(t, old.CommerceConfiguration)
			require.Empty(t, old.CommerceConfiguration.SchemaVersion)
			// A rejected upgraded protocol has its own receipt and cannot
			// invalidate the historical current v1 selection.
			invalidUpgrade.Store(true)
			qualify(ai.CommerceActionTestAbilityV2, "failed")
			still, currentRevision, e := service.ReadModelPurpose(t.Context(), x.org, ai.OperationCommerceGoalDecision, "")
			require.NoError(t, e)
			require.True(t, still.Ready)
			require.Equal(t, old.Reference, still.Reference)
			require.Equal(t, revision, currentRevision)
			require.Equal(t, old.BoundEvidenceVersion, still.BoundEvidenceVersion)
			invalidUpgrade.Store(false)
			qualify(ai.CommerceActionTestAbilityV2, "verified")
			again := request(200, x.org, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbilityV2+"&offerKey="+uuid.NewString()+"&model="+x.model, "", nil)
			require.Contains(t, again, "already-verified")
			upgraded, after, e := service.ReadModelPurpose(t.Context(), x.org, ai.OperationCommerceGoalDecision, "")
			require.NoError(t, e)
			require.True(t, upgraded.Ready)
			require.NotNil(t, upgraded.CommerceConfiguration)
			require.Equal(t, old.Reference, upgraded.Reference, "no second model option or reselection")
			require.NotEqual(t, revision, after, "new exact qualification requires a new route CAS")
			require.Equal(t, ai.CommerceDecisionSchemaV2, upgraded.CommerceConfiguration.SchemaVersion)
			require.NotEqual(t, old.BoundEvidenceVersion, upgraded.BoundEvidenceVersion)
		}
	}
	resetDocuments := func() {
		var e error
		if len(tenants) == 1 && tenants[0].withTextTests {
			// Mirror the retained overlap of enterprise text and strict actions. The
			// fixed platform grant only supplies the admitted enterprise, never usage.
			now := time.Now().UTC()
			conn := ai.ScopedCommandID("uc-", "create-channel-v1", cred.PlatformOwner, "maintainer", uuid.NewString())
			platform.FixedMiniPurposes = &q.FixedMiniPurposes{OrganizationID: tenants[0].org, ConnectionID: conn, CredentialRevision: 1, PriceID: "fixture-price"}
			cfg := q.TextTestConfig{Operator: q.PlatformOpenAITextProbeOperator{Organization: platform.MaintainerOrganization, Project: platform.ProjectID, Actor: "maintainer", Member: "maintainer-member"},
				Version: "retained-text", Source: "official-public-v1", From: now.Add(-time.Minute), Until: now.Add(time.Hour),
				EnterpriseRates: true, OwnedText: true, UnifiedText: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true,
				Accounts: []q.TextTestAccount{{ConnectionID: conn, Provider: "openai", CredentialRevision: 1}}}
			platform.TextTests, e = q.NewTextTests(cfg, ledger, keys, probe, docs)
			require.NoError(t, e)
			require.NoError(t, platform.TextTests.EnableOwnedCommerceActionTests(platform.ProjectID))
			return
		}
		platform.TextTests, e = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, keys, probe, docs)
		require.NoError(t, e)
	}
	refreshDocuments := func() {
		for _, x := range tenants {
			actor := q.PlatformOpenAITextProbeOperator{Organization: x.org, Project: platform.ProjectID, Member: x.member, Actor: x.actor}
			request := newOwnedTextHTTPClient(t, fixture, actor, true)
			request(200, x.org, "GET", "/"+x.connection+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+x.model, "", nil)
		}
	}
	return service, keys, resetDocuments, refreshDocuments
}

func TestDynamicOwnedCommerceActionChat(t *testing.T) {
	// The normal fixture creates the existing actual Chat, ADK store, project
	// and invocation owners. Only the two fixture organizations are admitted.
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		commerceTaskFunds: 200_000_000, plainReply: true,
		transport: func(*testing.T, *atomic.Int32) http.RoundTripper {
			return platformProbeRoundTrip(func(*http.Request) (*http.Response, error) {
				return nil, fmt.Errorf("legacy transport disabled in dynamic fixture")
			})
		},
		exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, legacy, plans *atomic.Int32) {
			f.grants.orgByActor = map[string]string{"admin": "B", "admin2": "A"}
			app.agent.config.AllowedOrganizationIDs = []string{"A", "B"}
			app.allowedOrganizationIDs = []string{"A", "B"}
			app.agent.authorizer.SetRolePolicyReader(goalAgentCustomModule{})
			tenants := []dynamicGoalTenant{
				{org: "B", actor: "admin", member: "member-B-admin", model: "future-openai-a"},
				{org: "A", actor: "admin2", member: "member-A-admin2", model: "future-openai-b"},
			}
			service, keys, resetDocuments, refreshDocuments := dynamicGoalConfiguredModels(t, f, tenants)
			require.NoError(t, ps.InstallSchema(f.owner))
			st, err := ps.New(f.owner)
			require.NoError(t, err)
			auth := &projectSources{resolver: app.agent.resolver, policy: app.agent.authorizer}
			projects := &pc.Service{Store: st, Authorize: auth.authorize}
			grants := syntheticGoalDisclosure{}
			for i := range tenants {
				x := &tenants[i]
				project, err := st.Commit(ctx, pc.Scope{OrganizationID: x.org, ActorID: x.actor}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-" + x.org + "-fixture", Goal: "synthetic research only", Kind: "PRODUCT_RESEARCH"}}, nil)
				require.NoError(t, err)
				x.project = project.ID
				grants[x.org] = *x
			}
			owner := newSavedGoalOwner(t, f.owner, tenants[0].project)
			owners := researchProjects{service: projects, auth: auth}
			owner.research.Projects = owners
			invocations, err := led.NewStartupInvocationRecorder(ctx, f.owner)
			require.NoError(t, err)
			resource, err := points.NewGormModelInvocationRepository(f.owner, points.TransactionConfig{}, invocations, app.agent)
			require.NoError(t, err)
			invocations.SetUsageSettler(resource)
			rr, err := governed.NewManagedOrganizationRouteResolver(keys, q.SharedTextReader{Service: service})
			require.NoError(t, err)
			var counts, creates atomic.Int32
			var behavior atomic.Value
			behavior.Store("normal")
			// Actual final HTTP path is redirected to a fresh isolated loopback
			// origin; test never connects to an upstream model endpoint.
			var wireMu sync.Mutex
			var lastCount map[string]json.RawMessage
			loop := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
				var wire map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&wire) != nil {
					t.Error("invalid wire")
					w.WriteHeader(400)
					return
				}
				var model, goalOwner string
				_ = json.Unmarshal(wire["model"], &model)
				for _, x := range tenants {
					if model == x.model+"-2026-01-01" && r.Header.Get("Authorization") == "Bearer synthetic-dynamic-"+x.org {
						goalOwner = x.org
					}
				}
				if goalOwner == "" {
					t.Error("wrong enterprise credential or snapshot")
					w.WriteHeader(400)
					return
				}
				wireMu.Lock()
				defer wireMu.Unlock()
				switch r.URL.Path {
				case "/v1/responses/input_tokens":
					require.NotContains(t, wire, "stream")
					counts.Add(1)
					lastCount = wire
					w.Header().Set("Content-Type", "application/json")
					switch behavior.Load().(string) {
					case "revoked-count":
						f.grants.revoked.Store(true)
					case "over-limit":
						fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":8193}`)
						return
					case "unknown-count":
						fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":24,"input_tokens":25}`)
						return
					}
					fmt.Fprint(w, `{"object":"response.input_tokens","input_tokens":24}`)
				case "/v1/responses":
					require.Equal(t, "true", string(wire["stream"]))
					require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
					creates.Add(1)
					for k, v := range lastCount {
						require.JSONEq(t, string(v), string(wire[k]))
					}
					// No other enterprise's title can enter the current payload.
					for _, x := range tenants {
						if x.org != goalOwner {
							require.NotContains(t, string(wire["input"]), "private-"+x.org+"-fixture")
						}
					}
					raw, _ := json.Marshal(wire)
					chooseFromLocalObservation(t, w, int(creates.Load()), raw)
				default:
					t.Error("unexpected model route")
					w.WriteHeader(400)
				}
			}))
			defer loop.Close()
			target, err := url.Parse(loop.URL)
			require.NoError(t, err)
			exec := &governed.Executor{Ledger: invocations, Admission: app.agent.textAdmission, Resolve: rr.WithPlainReplyMetadata(keys).Resolve, ResolveCommerceMetadata: rr.WithPlainReplyMetadata(keys).ResolveCommerceMetadata, AuthorizeInvocation: app.agent.AuthorizeModelInvocation, Authorize: func(ctx context.Context, in ai.TextInputIdentity) error {
				return app.agent.AuthorizeModelInvocation(ctx, ai.InvocationRecord{Operation: in.Operation, TenantID: in.OrganizationID, UserID: in.ActorID, MemberID: in.MemberID})
			}, BaseTransport: platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != cred.OfficialOpenAIBaseURL+"/responses" && req.URL.String() != cred.OfficialOpenAIBaseURL+"/responses/input_tokens" {
					return nil, fmt.Errorf("unexpected external request")
				}
				c := req.Clone(req.Context())
				c.URL.Host, c.URL.Scheme, c.Host = target.Host, target.Scheme, target.Host
				return loop.Client().Transport.RoundTrip(c)
			})}
			models, err := newDynamicCommerceGoalModels(app, service, exec, resource, grants)
			require.NoError(t, err)
			require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, app.agent.store))
			call := func(x dynamicGoalTenant, method, path, key string, body any, want int) []byte {
				t.Helper()
				var raw []byte
				if body != nil {
					raw, _ = json.Marshal(body)
				}
				code, out, err := acquisitionHTTPRequest(server, method, path, x.actor, x.org, key, string(raw))
				require.NoError(t, err)
				require.Equal(t, want, code, string(out))
				return out
			}
			open := func(x dynamicGoalTenant) (string, goalChatRead) {
				raw := workbenchCreateFixtureBody(t, server, x.actor, x.org, aiworkbench.ScopeSelection{Kind: "general"}, false)
				var c struct{ Conversation aiworkbench.Conversation }
				require.NoError(t, json.Unmarshal(call(x, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(raw), 200), &c))
				base := workbenchChatBase + "/" + c.Conversation.ID
				var view goalChatRead
				require.NoError(t, json.Unmarshal(call(x, "GET", base, "", nil, 200), &view))
				return base, view
			}
			run := func(x dynamicGoalTenant, base, key string, body map[string]string) goalReceipt {
				var ack goalReceipt
				require.NoError(t, json.Unmarshal(call(x, "POST", base+"/messages", key, body, 200), &ack))
				require.NotEmpty(t, ack.UserMessageID)
				return ack
			}
			truth := func(x dynamicGoalTenant, msg string) (agent.Record, []ai.InvocationRecord) {
				rec, found, err := app.agent.store.LookupContext(ctx, agent.Scope{OrganizationID: x.org, ActorID: x.actor}, agent.MessageGoalContextKind, msg, msg)
				require.NoError(t, err)
				require.True(t, found)
				facts, err := invocations.ReadCommerceGoalInvocations(ctx, x.org, x.actor, x.member, rec.State.RunID)
				require.NoError(t, err)
				return rec, facts
			}
			// The current strict receipts are durable, but restarting the official
			// document owner makes execution unavailable until its existing
			// anonymous test-offer refresh observes the same materials.
			resetDocuments()
			coldKeys := keys.reads.Load()
			for _, x := range tenants {
				_, v := open(x)
				require.Nil(t, v.Offer)
				require.True(t, v.Unavailable)
				require.True(t, v.NeedsModelRefresh)
			}
			require.Equal(t, coldKeys, keys.reads.Load())
			require.Zero(t, counts.Load())
			require.Zero(t, creates.Load())
			refreshDocuments()
			require.Equal(t, coldKeys, keys.reads.Load())
			require.Zero(t, counts.Load())
			require.Zero(t, creates.Load())
			// Another current tenant's actual offer is not a task grant for this
			// chat, even where both tenants have qualified enterprise models.
			foreignBase, foreignView := open(tenants[1])
			_, ownView := open(tenants[0])
			require.NotNil(t, foreignView.Offer)
			require.NotNil(t, ownView.Offer)
			beforeKeys := keys.reads.Load()
			call(tenants[1], "POST", foreignBase+"/messages", uuid.NewString(), map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": ownView.Offer.Revision}, 409)
			require.Equal(t, beforeKeys, keys.reads.Load())
			require.Zero(t, counts.Load())
			require.Zero(t, creates.Load())
			// Capture only the original resource owners' counters (not generated
			// balances): enterprise usage-only execution cannot hold/debit points.
			balance := func() goalBalance {
				var b goalBalance
				require.NoError(t, f.owner.Raw("SELECT COALESCE(SUM(available),0), COALESCE(SUM(consumed),0), COALESCE(SUM(reserved),0) FROM saas_organization_resource_buckets WHERE organization_id IN ('A','B') AND resource_type='ai_point'").Row().Scan(&b.Available, &b.Consumed, &b.Reserved))
				require.NoError(t, f.owner.Raw("SELECT COALESCE(SUM(consumed),0), COALESCE(SUM(reserved),0) FROM saas_member_ai_point_months WHERE organization_id IN ('A','B')").Row().Scan(&b.MemberConsumed, &b.MemberReserved))
				require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id IN ('A','B')").Count(&b.Reservations).Error)
				return b
			}
			initial := balance()
			for _, x := range tenants {
				startCount, startCreate, startKeys := counts.Load(), creates.Load(), keys.reads.Load()
				base, v := open(x)
				require.NotNil(t, v.Offer)
				require.Equal(t, x.model+"-2026-01-01", v.Offer.Model)
				require.Equal(t, ai.ModelUsageOnly, v.Offer.BillingMode)
				require.Equal(t, "0", v.Offer.MaxMicropoints)
				require.Equal(t, startKeys, keys.reads.Load(), "offer has no credential lookup")
				key := uuid.NewString()
				body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": v.Offer.Revision}
				ack := run(x, base, key, body)
				rec, facts := truth(x, ack.UserMessageID)
				require.Len(t, facts, 2, "stopped: %s, steps=%d, keys=%d, count/create=%d/%d", rec.State.StopReason, len(rec.State.History), keys.reads.Load()-startKeys, counts.Load(), creates.Load())
				require.Equal(t, "COMPLETE", ack.State, "stopped: %s", rec.State.StopReason)
				identity := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: x.org, UserID: x.actor, EffectiveMemberID: x.member}
				purposes := app.invocationPurposes(ctx, identity, facts)
				for _, fact := range facts {
					require.Equal(t, "commerce_goal", purposes[fact.InvocationID])
					require.Equal(t, ai.ModelUsageOnly, fact.BillingMode)
					require.Equal(t, 94, fact.TotalTokens)
					require.Empty(t, fact.SettlementVersion)
				}
				usage, err := resource.ReadCommerceGoalUsage(ctx, x.org, x.actor, x.member, rec.State.RunID)
				require.NoError(t, err)
				require.Equal(t, int64(188), rec.State.Usage.Tokens)
				require.Equal(t, 2, usage.KnownRounds)
				require.Zero(t, usage.PlatformMicropoints)
				require.Zero(t, usage.PendingRounds)
				require.Equal(t, initial, balance())
				require.Equal(t, startCount+2, counts.Load())
				require.Equal(t, startCreate+2, creates.Load())
				beforeReplayKeys := keys.reads.Load()
				require.Equal(t, ack, run(x, base, key, body))
				call(x, "GET", base, "", nil, 200)
				require.Equal(t, startCount+2, counts.Load())
				require.Equal(t, startCreate+2, creates.Load())
				require.Equal(t, beforeReplayKeys, keys.reads.Load())
			}
			x := tenants[0]
			// A real durable duplicate claim is denied *before* any credential
			// read. Restore the owner then read back/replay the same message;
			// its original unresolved claim cannot launch another provider call.
			exec.Ledger = duplicateDynamicGoalClaim{invocations}
			duplicateBase, duplicateView := open(x)
			require.NotNil(t, duplicateView.Offer)
			duplicateKey := uuid.NewString()
			duplicateBody := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": duplicateView.Offer.Revision}
			beforeDuplicateKeys, beforeDuplicateCounts, beforeDuplicateCreates := keys.reads.Load(), counts.Load(), creates.Load()
			duplicateAck := run(x, duplicateBase, duplicateKey, duplicateBody)
			exec.Ledger = invocations
			_, duplicateFacts := truth(x, duplicateAck.UserMessageID)
			require.Len(t, duplicateFacts, 1)
			require.Equal(t, ai.InvocationDispatched, duplicateFacts[0].Outcome)
			require.Equal(t, duplicateAck, run(x, duplicateBase, duplicateKey, duplicateBody))
			call(x, "GET", duplicateBase, "", nil, 200)
			require.Equal(t, beforeDuplicateKeys, keys.reads.Load())
			require.Equal(t, beforeDuplicateCounts, counts.Load())
			require.Equal(t, beforeDuplicateCreates, creates.Load())
			// A real current membership revoked before dispatch cannot read a
			// key or disclose either wire even with its previously valid offer.
			revokedBase, revokedView := open(x)
			require.NotNil(t, revokedView.Offer)
			bodyBytes, _ := json.Marshal(map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": revokedView.Offer.Revision})
			f.grants.revoked.Store(true)
			code, _, revokedErr := acquisitionHTTPRequest(server, "POST", revokedBase+"/messages", x.actor, x.org, uuid.NewString(), string(bodyBytes))
			f.grants.revoked.Store(false)
			require.NoError(t, revokedErr)
			require.Contains(t, []int{403, 404}, code)
			require.Equal(t, beforeDuplicateKeys, keys.reads.Load())
			require.Equal(t, beforeDuplicateCounts, counts.Load())
			require.Equal(t, beforeDuplicateCreates, creates.Load())
			// Without any source owner publication, the same Registry can
			// inspect locally but never disclose its result to a second count.
			textOnly, err := newDynamicCommerceGoalModels(app, service, exec, resource, nil)
			require.NoError(t, err)
			app.commerceGoals.models = *textOnly
			base, v := open(x)
			require.NotNil(t, v.Offer)
			require.True(t, v.Offer.TextOnly)
			countBefore, createsBefore := counts.Load(), creates.Load()
			ack := run(x, base, uuid.NewString(), map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": v.Offer.Revision})
			rec, facts := truth(x, ack.UserMessageID)
			require.Len(t, facts, 1)
			require.Equal(t, agent.StopMessageGoalLocalOnly, rec.State.StopReason)
			require.Equal(t, countBefore+1, counts.Load())
			require.Equal(t, createsBefore+1, creates.Load())
			read := call(x, "GET", base, "", nil, 200)
			require.Contains(t, string(read), "未将本地查询结果发送给模型")
			require.Contains(t, string(read), "private-B-fixture")
			require.NotContains(t, string(read), "private-A-fixture")
			// The original one task grant cannot authorize a count twice or
			// generate after overrun, unknown count or a live grant revocation.
			for _, mode := range []string{"over-limit", "unknown-count", "revoked-count"} {
				behavior.Store(mode)
				base, v := open(x)
				require.NotNil(t, v.Offer)
				key := uuid.NewString()
				body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": v.Offer.Revision}
				bc, bg := counts.Load(), creates.Load()
				var ack goalReceipt
				if mode == "revoked-count" {
					// The actual current grant was removed after Count. Chat must
					// hide its receipt while that membership is absent, too.
					call(x, "POST", base+"/messages", key, body, 404)
					require.True(t, f.grants.revoked.Load())
					require.Equal(t, bc+1, counts.Load())
					require.Equal(t, bg, creates.Load())
					f.grants.revoked.Store(false)
					var reopened goalChatRead
					require.NoError(t, json.Unmarshal(call(x, "GET", base, "", nil, 200), &reopened))
					require.NotEmpty(t, reopened.Messages)
					ack = run(x, base, key, body)
					found := false
					for _, message := range reopened.Messages {
						found = found || message.ID == ack.UserMessageID
					}
					require.True(t, found, "original message exists before replay")
				} else {
					ack = run(x, base, key, body)
				}
				_, facts = truth(x, ack.UserMessageID)
				require.Len(t, facts, 1)
				if mode == "unknown-count" {
					require.Equal(t, ai.InvocationDispatched, facts[0].Outcome)
				} else {
					require.True(t, facts[0].NotSent())
					require.True(t, facts[0].CommerceCountWithoutGeneration())
				}
				require.Equal(t, bc+1, counts.Load())
				require.Equal(t, bg, creates.Load())
				var readback goalChatRead
				require.NoError(t, json.Unmarshal(call(x, "GET", base, "", nil, 200), &readback))
				found := false
				for _, message := range readback.Messages {
					if message.ID == ack.UserMessageID && message.Usage != nil {
						found = true
						if mode == "unknown-count" {
							require.Equal(t, "unknown", message.Usage.InputCountState)
						} else {
							require.Equal(t, "sent", message.Usage.InputCountState)
						}
					}
				}
				require.True(t, found, "original usage remains visible")
				beforeReplayKeys := keys.reads.Load()
				require.Equal(t, ack, run(x, base, key, body))
				require.Equal(t, beforeReplayKeys, keys.reads.Load())
				require.Equal(t, bc+1, counts.Load())
				require.Equal(t, bg, creates.Load())
			}
			// Ordinary planning executors are untouched and never called by
			// the dynamically selected purpose.
			require.Zero(t, legacy.Load())
			require.Zero(t, plans.Load())
			require.Equal(t, initial, balance())
		},
	})
}
