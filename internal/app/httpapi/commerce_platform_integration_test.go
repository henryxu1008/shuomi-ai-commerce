//go:build integration

package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/commercegoal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

// Exercise the registered platform account through the retained shared Chat.
// Only the provider and its public documents are simulated.
func TestRetainedPlatformCommerceChatActualDebit(t *testing.T) {
	t.Run("reply", func(t *testing.T) {
		retainedPlatformMessage(t, "Give a short reply.", `{"action":{"kind":"propose","text":"Platform Chat answer.","sources":[]}}`, "chat_reply")
	})
	t.Run("local discovery", func(t *testing.T) {
		ref := goalread.DiscoverRef()
		action := fmt.Sprintf(`{"action":{"kind":"tool","tool":{"id":%q,"version":%q},"from":null}}`, ref.ID, ref.Version)
		retainedPlatformMessage(t, "Consult my existing local research projects", action, "commerce_goal")
	})
}

func retainedPlatformMessage(t *testing.T, content, action, purpose string) {
	t.Helper()
	var counts, creates atomic.Int32
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		commerceTaskFunds: 200_000_000, plainReply: true,
		transport: func(*testing.T, *atomic.Int32) http.RoundTripper {
			return platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != "api.openai.com" || req.Header.Get("Authorization") != "Bearer synthetic-platform" {
					return nil, fmt.Errorf("unexpected Chat destination")
				}
				var wire map[string]json.RawMessage
				require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
				require.JSONEq(t, ai.CommerceDecisionFormatV2, string(wire["text"]))
				require.JSONEq(t, `"future-openai"`, string(wire["model"]))
				require.NotContains(t, string(wire["input"]), "private-project")
				require.NotContains(t, string(wire["input"]), "ordinaryHistory")
				require.NotContains(t, string(wire["input"]), "Platform Chat answer.")
				rec := httptest.NewRecorder()
				switch req.URL.Path {
				case "/v1/responses/input_tokens":
					counts.Add(1)
					rec.Header().Set("Content-Type", "application/json")
					fmt.Fprint(rec, `{"object":"response.input_tokens","input_tokens":80}`)
				case "/v1/responses":
					require.Equal(t, "true", string(wire["stream"]))
					require.Equal(t, creates.Load()+1, counts.Load())
					goalWireStreamReply(t, rec, int(creates.Add(1)), "future-openai", action)
				default:
					return nil, fmt.Errorf("unexpected Chat operation")
				}
				return rec.Result(), nil
			})
		},
		retainedStartup: func(t *testing.T, f *acquisitionHTTPFixture, original *productAgentApplication, chat AIWorkbenchDependencies, _ *collection.Service, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer) {
			ctx := t.Context()
			f.grants.orgByActor = map[string]string{"admin": "B"}
			auth.SetRolePolicyReader(nativeGoalRolePolicy{})
			a := original.content
			a.config.ContentOnly, a.config.ContentImageConfigurationOnly = true, true
			before := readGoalBalance(t, f)
			r := registeredGoalRouteAccounts(t, f, a, true)
			model := r.choose(t, r.platformRef)
			require.True(t, model.Text.CountedCommerceAction())
			require.Equal(t, before, readGoalBalance(t, f), "platform verification is platform-paid")
			ledger, err := led.NewStartupInvocationRecorder(ctx, f.owner)
			require.NoError(t, err)
			a.points, err = points.NewGormModelInvocationRepository(f.owner, points.TransactionConfig{}, ledger, a)
			require.NoError(t, err)
			ledger.SetUsageSettler(a.points)
			a.config.Ledger, a.config.ChannelCredentials = ledger, &witnessGoalSecrets{Store: r.f.channels}
			chat.RetainedFullDynamicCommerceGoal, chat.ChatTurnsEnabled = true, true
			chat.ChatIntentTextPolicies = map[string]governed.RoutePolicy{"B": fixtureChatIntentPolicy(chat.PlanningTextPolicies["B"])}
			chat.resolver, chat.authorizer = deps.organizationResolver, auth
			module, err := buildAIWorkbenchModule(ctx, chat, original)
			require.NoError(t, err)
			m := module.(aiWorkbenchModule)
			app := m.application
			require.Same(t, r.f.service, app.fullCommerceRouteOwner())
			require.NoError(t, ps.InstallSchema(f.owner))
			store, err := ps.New(f.owner)
			require.NoError(t, err)
			src := &projectSources{resolver: deps.organizationResolver, policy: auth}
			owners := researchProjects{service: &pc.Service{Store: store, Authorize: src.authorize}, auth: src}
			project, err := store.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "private-project", Goal: "local only", Kind: "PRODUCT_RESEARCH"}}, nil)
			require.NoError(t, err)
			owner := newSavedGoalOwner(t, f.owner, project.ID)
			owner.research.Projects = owners
			app.attachProjectScopes(store)
			models, err := newDynamicCommerceGoalModels(app, r.f.service, app.plan.text, a.points, nil)
			require.NoError(t, err)
			require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, a.store))
			s := httptest.NewServer(buildCurrentApplicationHTTPServer(m.routes, deps).Handler)
			defer s.Close()
			open := workbenchCreateFixtureBody(t, s, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			var c struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(open), 200), &c))
			base := workbenchChatBase + "/" + c.Conversation.ID
			read := func() goalChatRead {
				raw := titleListingHTTP(t, s, "GET", base+"?prepare=send", "", nil, 200)
				var v goalChatRead
				require.NoError(t, json.Unmarshal(raw, &v))
				require.NotNil(t, v.Offer, string(raw))
				return v
			}
			offer := read().Offer
			require.Equal(t, ai.ModelPlatformPoints, offer.BillingMode)
			require.NotEmpty(t, offer.RouteRevision)
			body := map[string]string{"content": content, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalRouteRevision": offer.RouteRevision}
			key := uuid.NewString()
			send := func() []byte { return titleListingHTTP(t, s, "POST", base+"/messages", key, body, 200) }
			raw := send()
			var ack goalReceipt
			require.NoError(t, json.Unmarshal(raw, &ack))
			require.Equal(t, "COMPLETE", ack.State, "ack=%s count=%d create=%d", raw, counts.Load(), creates.Load())
			run, found, err := a.store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, ack.UserMessageID, ack.UserMessageID)
			require.NoError(t, err)
			require.True(t, found)
			facts, err := ledger.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", run.State.RunID)
			require.NoError(t, err)
			require.Len(t, facts, 1)
			fact := facts[0]
			require.Equal(t, purpose, commercegoal.UsagePurpose(run, fact))
			if purpose == "commerce_goal" {
				require.True(t, hasGoalReads(run.State.History))
				require.Equal(t, agent.StopReason("message_goal_local_only"), run.State.StopReason)
			}
			require.Equal(t, ai.InvocationSucceeded, fact.Outcome)
			require.Equal(t, ai.InvocationDirectSettlementV1, fact.SettlementVersion)
			require.True(t, fact.ReserveBeforeSend)
			require.Equal(t, ai.CommerceDecisionSchemaV2, fact.PromptKey)
			require.Equal(t, 94, fact.TotalTokens)
			require.NotNil(t, fact.BillableUsage)
			debit, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
			require.NoError(t, err)
			require.EqualValues(t, 72424, debit)
			want := before
			want.Available -= debit
			want.Consumed += debit
			want.MemberConsumed += debit
			// The reserve and its release remain as evidence after finalization.
			want.Reservations++
			want.HoldEvents += 2
			want.NonDirect++
			want.DirectReceipts++
			require.Equal(t, want, readGoalBalance(t, f))
			require.JSONEq(t, string(raw), string(send()))
			messages := read().Messages
			require.Len(t, messages, 2)
			require.NotNil(t, messages[0].Usage)
			require.Equal(t, "settled", messages[0].Usage.State)
			require.Equal(t, fmt.Sprint(debit), messages[0].Usage.SettledMicropoints)
			require.EqualValues(t, 1, counts.Load())
			require.EqualValues(t, 1, creates.Load())
			require.Equal(t, want, readGoalBalance(t, f))
			if purpose == "chat_reply" {
				// A configured paid chat may continue, but the grant for carrying
				// previous ordinary answers applies only to enterprise-owned usage.
				key = uuid.NewString()
				body["content"] = "Another short question."
				body["commerceGoalRouteRevision"] = read().Offer.RouteRevision
				second := send()
				var next goalReceipt
				require.NoError(t, json.Unmarshal(second, &next))
				require.Equal(t, "COMPLETE", next.State)
				require.NotEqual(t, ack.UserMessageID, next.UserMessageID)
				require.JSONEq(t, string(second), string(send()))
				require.Len(t, read().Messages, 4)
				require.EqualValues(t, 2, counts.Load())
				require.EqualValues(t, 2, creates.Load())
				want.Available -= debit
				want.Consumed += debit
				want.MemberConsumed += debit
				// The reserve and its release remain as evidence after finalization.
				want.Reservations++
				want.HoldEvents += 2
				want.NonDirect++
				want.DirectReceipts++
				require.Equal(t, want, readGoalBalance(t, f))
			}
		},
	})
}
