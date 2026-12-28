//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

func TestRetainedCommerceSameKeyDifferentOrganizations(t *testing.T) {
	startIsolatedChatPostgres(t)
	const model = "future-openai-retained"
	tenants := []dynamicGoalTenant{
		{org: "B", actor: "admin", member: "member-B-admin", model: model},
		{org: "A", actor: "admin", member: "member-A-admin", model: model},
	}
	var counts, creates, unexpected atomic.Int32
	var loseA atomic.Bool
	// The real route selects a credential. Only the local transport may see
	// it, and each request must contain that same enterprise's question.
	transport := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		var request struct {
			Model string
			Input json.RawMessage
		}
		org := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer synthetic-dynamic-")
		if req.URL.Host != "api.openai.com" || (org != "A" && org != "B") ||
			json.NewDecoder(req.Body).Decode(&request) != nil || request.Model != model+"-2026-01-01" ||
			!strings.Contains(string(request.Input), "only-for-"+org) {
			unexpected.Add(1)
			return nil, fmt.Errorf("unexpected route or tenant")
		}
		rec := httptest.NewRecorder()
		switch req.URL.Path {
		case "/v1/responses/input_tokens":
			counts.Add(1)
			rec.Header().Set("Content-Type", "application/json")
			fmt.Fprint(rec, `{"object":"response.input_tokens","input_tokens":24}`)
		case "/v1/responses":
			n := creates.Add(1)
			if org == "A" && loseA.Load() {
				return nil, fmt.Errorf("fixture lost original acknowledgement")
			}
			goalWireStreamReply(t, rec, int(n), request.Model, fmt.Sprintf(`{"action":{"kind":"propose","text":"Answer for %s only.","sources":[]}}`, org))
		default:
			unexpected.Add(1)
			return nil, fmt.Errorf("unexpected model request")
		}
		return rec.Result(), nil
	})
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		commerceTaskFunds: 200_000_000, plainReply: true,
		transport: func(*testing.T, *atomic.Int32) http.RoundTripper { return transport },
		retainedStartup: func(t *testing.T, f *acquisitionHTTPFixture, original *productAgentApplication, chat AIWorkbenchDependencies, _ *collection.Service, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer) {
			ctx := t.Context()
			// One signed-in user has a separate membership in both enterprises.
			f.grants.orgByActor = nil
			auth.SetRolePolicyReader(nativeGoalRolePolicy{})
			a := original.content
			a.config.ContentOnly, a.config.ContentImageConfigurationOnly = true, true
			a.config.AllowedOrganizationIDs = []string{"B", "A"}
			a.config.ContentTextPolicies["A"] = a.config.ContentTextPolicies["B"]
			chat.AllowedOrganizationIDs = []string{"A", "B"}
			chat.PlanningTextPolicies["A"] = chat.PlanningTextPolicies["B"]
			chat.RetainedFullDynamicCommerceGoal = true
			chat.resolver, chat.authorizer = deps.organizationResolver, auth
			service := a.config.CurrentTextPolicies.(q.SharedTextReader).Service.(*d.SharedModelService)
			qualified, keys, _, _ := dynamicGoalConfiguredModels(t, f, tenants)
			service.Catalog.(*q.SharedCatalog).Platform = qualified.Catalog.(*q.SharedCatalog).Platform
			a.config.ChannelCredentials = keys
			require.NotEqual(t, tenants[0].connection, tenants[1].connection)
			module, err := buildAIWorkbenchModule(ctx, chat, original)
			require.NoError(t, err)
			m := module.(aiWorkbenchModule)
			app := m.application
			require.Same(t, service, app.fullCommerceRouteOwner())
			require.Same(t, a.config.Ledger, app.plan.text.Ledger)
			require.Same(t, a.textAdmission, app.plan.text.Admission)
			require.NoError(t, ps.InstallSchema(f.owner))
			st, err := ps.New(f.owner)
			require.NoError(t, err)
			projectAuth := &projectSources{resolver: deps.organizationResolver, policy: auth}
			owners := researchProjects{service: &pc.Service{Store: st, Authorize: projectAuth.authorize}, auth: projectAuth}
			project, err := st.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-B-fixture", Goal: "synthetic research only", Kind: "PRODUCT_RESEARCH"}}, nil)
			require.NoError(t, err)
			owner := newSavedGoalOwner(t, f.owner, project.ID)
			owner.research.Projects = owners
			app.attachProjectScopes(st)
			models, err := newDynamicCommerceGoalModels(app, service, app.plan.text, a.points, nil)
			require.NoError(t, err)
			require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, a.store))
			require.False(t, m.GeneralComposeAvailable("C"))
			require.False(t, app.plainReplyEnabled("A"))
			require.True(t, app.plainReplyEnabled("B"))
			server := httptest.NewServer(buildCurrentApplicationHTTPServer(m.routes, deps).Handler)
			defer server.Close()
			call := func(x dynamicGoalTenant, method, path, key, body string, want int) []byte {
				t.Helper()
				code, raw, err := acquisitionHTTPRequest(server, method, path, x.actor, x.org, key, body)
				require.NoError(t, err)
				require.Equal(t, want, code, string(raw))
				return raw
			}
			read := func(x dynamicGoalTenant, base string) goalChatRead {
				t.Helper()
				var v goalChatRead
				require.NoError(t, json.Unmarshal(call(x, "GET", base, "", "", 200), &v))
				return v
			}
			var base, body [2]string
			var views [2]goalChatRead
			message := func(org, revision string) string {
				return fmt.Sprintf(`{"plainReply":%q,"content":"A question only-for-%s","commerceGoalRouteRevision":%q}`, aiworkbench.PlainReplyVersion, org, revision)
			}
			createKey, sendKey := uuid.NewString(), uuid.NewString()
			for i, x := range tenants {
				require.True(t, m.GeneralComposeAvailable(x.org))
				require.Equal(t, "SELECTED", m.CommerceRouteState(ctx, x.org))
				open := workbenchCreateFixtureBody(t, server, x.actor, x.org, aiworkbench.ScopeSelection{Kind: "general"}, false)
				var c struct{ Conversation aiworkbench.Conversation }
				require.NoError(t, json.Unmarshal(call(x, "POST", workbenchChatBase, createKey, open, 200), &c))
				base[i] = workbenchChatBase + "/" + c.Conversation.ID
				views[i] = read(x, base[i])
				offer := views[i].Offer
				require.NotNil(t, offer, x.org)
				require.Equal(t, ai.ModelUsageOnly, offer.BillingMode)
				require.Equal(t, "0", offer.MaxMicropoints)
				body[i] = message(x.org, offer.RouteRevision)
			}
			require.NotEqual(t, base[0], base[1])
			require.NotEqual(t, views[0].Offer.RouteRevision, views[1].Offer.RouteRevision)
			call(tenants[1], "GET", base[0], "", "", 404)
			call(tenants[1], "POST", base[1]+"/messages", uuid.NewString(), message("A", views[0].Offer.RouteRevision), 409)
			require.Zero(t, counts.Load())

			var replies [2][]byte
			var codes [2]int
			var errs [2]error
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i, x := range tenants {
				wg.Go(func() {
					<-start
					codes[i], replies[i], errs[i] = acquisitionHTTPRequest(server, "POST", base[i]+"/messages", x.actor, x.org, sendKey, body[i])
				})
			}
			close(start)
			wg.Wait()
			var receipts [2]goalReceipt
			for i, x := range tenants {
				require.NoError(t, errs[i])
				require.Equal(t, 200, codes[i], string(replies[i]))
				ack := &receipts[i]
				require.NoError(t, json.Unmarshal(replies[i], ack))
				require.Equal(t, "COMPLETE", ack.State, string(replies[i]))
				scope := agent.Scope{OrganizationID: x.org, ActorID: x.actor}
				rec, found, err := a.store.LookupContext(ctx, scope, agent.MessageGoalContextKind, ack.UserMessageID, ack.UserMessageID)
				require.NoError(t, err)
				require.True(t, found)
				run := rec.State.RunID
				fact, err := a.config.Ledger.ReadModelInvocation(ctx, x.org, agent.StepCallID(run, 1))
				require.NoError(t, err)
				require.Equal(t, x.org, fact.TenantID)
				require.Equal(t, x.member, fact.MemberID)
				require.Equal(t, x.actor, fact.UserID)
				require.Equal(t, ai.ModelUsageOnly, fact.BillingMode)
				require.Empty(t, fact.SettlementVersion)
				require.Equal(t, 94, fact.TotalTokens)
				usage, err := a.points.ReadCommerceGoalUsage(ctx, x.org, x.actor, x.member, run)
				require.NoError(t, err)
				require.Equal(t, 1, usage.KnownRounds)
				require.Zero(t, usage.PlatformMicropoints)
				require.Zero(t, usage.PendingRounds)
				view := string(call(x, "GET", base[i], "", "", 200))
				require.Contains(t, view, "Answer for "+x.org+" only.")
				require.NotContains(t, view, "Answer for "+tenants[1-i].org+" only.")
			}
			require.NotEqual(t, receipts[0].UserMessageID, receipts[1].UserMessageID)
			require.NotEqual(t, receipts[0].AssistantMessageID, receipts[1].AssistantMessageID)
			require.EqualValues(t, 2, counts.Load())
			require.EqualValues(t, 2, creates.Load())
			loseA.Store(true)
			lostKey := uuid.NewString()
			next := read(tenants[1], base[1])
			require.NotNil(t, next.Offer)
			lostBody := message("A", next.Offer.RouteRevision)
			lost := call(tenants[1], "POST", base[1]+"/messages", lostKey, lostBody, 200)
			var unknown goalReceipt
			require.NoError(t, json.Unmarshal(lost, &unknown))
			require.NotEmpty(t, unknown.UserMessageID)
			var seen bool
			for _, m := range read(tenants[1], base[1]).Messages {
				if m.ID == unknown.UserMessageID {
					require.NotNil(t, m.Usage)
					require.Equal(t, "unknown", m.Usage.State)
					seen = true
				}
			}
			require.True(t, seen)
			// Revoke B's Chat permission. A's original receipt must still
			// resolve, even after A clears its own current model selection.
			before := keys.reads.Load()
			f.grants.acquisitionOnly.Store(true)
			call(tenants[0], "POST", base[0]+"/messages", sendKey, body[0], 403)
			require.JSONEq(t, string(replies[1]), string(call(tenants[1], "POST", base[1]+"/messages", sendKey, body[1], 200)))
			f.grants.acquisitionOnly.Store(false)
			current, _, err := service.Current(ctx, "A")
			require.NoError(t, err)
			_, err = service.ChooseModelPurpose(ctx, "A", "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: current.ID, Purpose: string(ai.OperationCommerceGoalDecision), Clear: true}, func(context.Context) error { return nil })
			require.NoError(t, err)
			require.Equal(t, "UNSELECTED", m.CommerceRouteState(ctx, "A"))
			require.Equal(t, "SELECTED", m.CommerceRouteState(ctx, "B"))
			after := read(tenants[1], base[1])
			require.Nil(t, after.Offer)
			require.False(t, after.Plain)
			require.NotNil(t, read(tenants[0], base[0]).Offer)
			call(tenants[1], "POST", base[1]+"/messages", uuid.NewString(), body[1], 409)
			for i, x := range tenants {
				require.JSONEq(t, string(replies[i]), string(call(x, "POST", base[i]+"/messages", sendKey, body[i], 200)))
			}
			require.JSONEq(t, string(lost), string(call(tenants[1], "POST", base[1]+"/messages", lostKey, lostBody, 200)))
			require.Equal(t, before, keys.reads.Load())
			require.EqualValues(t, 3, counts.Load())
			require.EqualValues(t, 3, creates.Load())
			require.Zero(t, unexpected.Load())
		},
	})
}
