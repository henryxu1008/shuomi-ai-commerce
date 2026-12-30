//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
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
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

func exerciseGoalRoutes(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, s *httptest.Server, g *goalWire, r goalRouteAccounts, check func(goalNegativeFixture, *witnessGoalSecrets)) {
	t.Helper()
	require.NoError(t, ps.InstallSchema(f.owner))
	st, e := ps.New(f.owner)
	require.NoError(t, e)
	auth := &projectSources{resolver: app.agent.resolver, policy: app.agent.authorizer}
	projects := &pc.Service{Store: st, Authorize: auth.authorize}
	project, e := st.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "美国收纳样本", Goal: "核对现有资料", Kind: "PRODUCT_RESEARCH"}}, nil)
	require.NoError(t, e)
	owner := newSavedGoalOwner(t, f.owner, project.ID)
	owners := researchProjects{service: projects, auth: auth}
	owner.research.Projects = owners
	app.agent.authorizer.SetRolePolicyReader(goalAgentCustomModule{})
	// Pricing registration prepares the direct-settlement columns and indexes.
	invocations, err := led.NewStartupInvocationRecorder(ctx, f.owner)
	require.NoError(t, err)
	require.True(t, invocations.DirectSettlementPrepared())
	resource, err := points.NewGormModelInvocationRepository(f.owner, points.TransactionConfig{}, invocations, app.agent)
	require.NoError(t, err)
	invocations.SetUsageSettler(resource)
	keys := &witnessGoalSecrets{Store: r.f.channels}
	rr, e := governed.NewManagedOrganizationRouteResolver(keys, q.SharedTextReader{Service: r.f.service})
	require.NoError(t, e)
	exec := &governed.Executor{Ledger: invocations, Admission: app.agent.textAdmission, Resolve: rr.WithPlainReplyMetadata(keys).Resolve, AuthorizeInvocation: app.agent.AuthorizeModelInvocation, Authorize: func(ctx context.Context, in ai.TextInputIdentity) error {
		return app.agent.AuthorizeModelInvocation(ctx, ai.InvocationRecord{Operation: in.Operation, TenantID: in.OrganizationID, UserID: in.ActorID, MemberID: in.MemberID})
	}, BaseTransport: g}
	settings := aiworkbench.CommerceGoalSettings{OrganizationID: "B", ProjectID: project.ID, DisclosureRevision: "test-source-grant-1", MaxMicropoints: 100_000_000, Limits: agent.Limits{Steps: 12, ModelCalls: 4, Tokens: 250000, CostMicros: 1000000, Currency: "USD", Runtime: time.Minute}}
	deployment := aiworkbench.CommerceGoalDeployment{Task: settings}
	for _, x := range []struct {
		owner string
		m     cred.Metadata
	}{{cred.PlatformOwner, r.platformMeta}, {"B", r.ownedMeta}} {
		deployment.Destinations = append(deployment.Destinations, aiworkbench.CommerceGoalDestination{Owner: x.owner, ConnectionID: x.m.ConnectionID, CredentialVersion: x.m.Reference, EndpointDigest: x.m.EndpointDigest})
	}
	grants := configuredCommerceDestination{deployment}
	risk := &loopbackAccountGrant{records: invocations, connection: r.platformMeta.ConnectionID}
	models, e := NewGovernedCommerceGoalModels(settings, r.f.service, exec, grants, resource, risk)
	require.NoError(t, e)
	require.NoError(t, app.attachCommerceGoals(models, owners, owner.research, analysis.Inspector{Research: owner.research, Products: selection.Inspector{Collections: owner.products}}, app.agent.store))
	// Use only the fixture's original member limit and initial allocation. No
	// balance, counter, usage event or terminal receipt is written by this test.
	balance := func() goalBalance { return readGoalBalance(t, f) }
	create := func() string {
		raw := workbenchCreateFixtureBody(t, s, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var c struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(raw), 200), &c))
		return workbenchChatBase + "/" + c.Conversation.ID
	}
	read := func(base string) ([]byte, goalChatRead) {
		raw := titleListingHTTP(t, s, "GET", base, "", nil, 200)
		var v goalChatRead
		require.NoError(t, json.Unmarshal(raw, &v))
		return raw, v
	}
	// The two newer choices are qualified already; the live category default
	// still points to the original third model. Do not fall back to either.
	r.qualify(t)
	current, _, err := r.f.service.ReadCategory(ctx, "B", d.ModelCategoryText)
	require.NoError(t, err)
	require.Equal(t, r.legacy, current.Reference)
	require.NotEqual(t, r.legacy, r.platformRef)
	require.NotEqual(t, r.legacy, r.ownedRef)
	choices, err := r.f.service.ModelPurposes(ctx, "B", string(ai.OperationCommerceGoalDecision))
	require.NoError(t, err)
	ready := map[d.ModelBindingReference]bool{}
	for _, o := range choices.Options {
		ready[o.Reference] = o.Ready
	}
	require.True(t, ready[r.platformRef])
	require.True(t, ready[r.ownedRef])
	require.False(t, ready[r.legacy])
	empty := create()
	_, notReady := read(empty)
	require.Nil(t, notReady.Offer)
	require.True(t, notReady.Unavailable)
	noMoney := balance()
	staleRequest, err := json.Marshal(map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": strings.Repeat("1", 64)})
	require.NoError(t, err)
	code, _, err := acquisitionHTTPRequest(s, "POST", empty+"/messages", "admin", "B", uuid.NewString(), string(staleRequest))
	require.NoError(t, err)
	require.Equal(t, 409, code)
	_, third := read(empty)
	require.Empty(t, third.Messages)
	require.Equal(t, noMoney, balance())
	require.Zero(t, keys.reads.Load())
	require.Zero(t, g.count())
	n := goalNegativeFixture{t: t, ctx: ctx, f: f, app: app, invocations: invocations, resource: resource, s: s, g: g, model: r.platform, create: create, balance: balance, read: read}
	if check != nil {
		r.choose(t, r.platformRef)
		check(n, keys)
		return
	}
	var firstBound int64
	noPlatformOwner, e := NewGovernedCommerceGoalModels(settings, r.f.service, exec, grants, resource)
	require.NoError(t, e)
	for _, v := range []struct {
		model string
		ref   d.ModelBindingReference
		mode  ai.ModelBillingMode
	}{{r.platform, r.platformRef, ai.ModelPlatformPoints}, {r.owned, r.ownedRef, ai.ModelUsageOnly}} {
		during := make(chan goalBalance, 2)
		g.serve(func(n int, w http.ResponseWriter, b []byte) {
			during <- balance()
			chooseFromLocalObservation(t, w, n, b)
		})
		qualified := r.choose(t, v.ref)
		start := balance()
		beforeKeys := keys.reads.Load()
		old := app.commerceGoals.models
		app.commerceGoals.models = *noPlatformOwner
		_, withoutRisk := read(create())
		if v.mode == ai.ModelPlatformPoints {
			require.True(t, withoutRisk.Unavailable)
			require.Nil(t, withoutRisk.Offer)
		} else {
			require.NotNil(t, withoutRisk.Offer)
			require.Equal(t, ai.ModelUsageOnly, withoutRisk.Offer.BillingMode)
		}
		app.commerceGoals.models = old
		base := create()
		_, opened := read(base)
		require.NotNil(t, opened.Offer, "model=%s q=%+v", v.model, qualified.TextProfiles)
		identity := agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
		conversation := strings.TrimPrefix(base, workbenchChatBase+"/")
		approved, eligible, err := models.Resolve(ctx, identity, conversation)
		require.NoError(t, err)
		require.True(t, eligible)
		offer := opened.Offer
		require.Equal(t, approved.OfferRevision(identity, conversation), offer.Revision)
		require.Equal(t, fmt.Sprint(approved.MaxMicropoints), offer.MaxMicropoints)
		require.Equal(t, v.model, offer.Model)
		require.Equal(t, v.mode, offer.BillingMode)
		require.Equal(t, beforeKeys, keys.reads.Load())
		key := uuid.NewString()
		body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": offer.Revision}
		raw := titleListingHTTP(t, s, "POST", base+"/messages", key, body, 200)
		var ack struct{ State, UserMessageID, AssistantMessageID string }
		require.NoError(t, json.Unmarshal(raw, &ack))
		run, found, e := app.agent.store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, ack.UserMessageID, ack.UserMessageID)
		require.NoError(t, e)
		require.True(t, found, string(raw))
		require.Equal(t, "COMPLETE", ack.State, "ack=%s run=%s stopped=%s sends=%d reads=%d", raw, run.State.RunID, run.State.StopReason, g.count(), keys.reads.Load()-beforeKeys)
		facts, e := invocations.ReadCommerceGoalInvocations(ctx, "B", "admin", "member-B-admin", run.State.RunID)
		require.NoError(t, e)
		require.Len(t, facts, 2)
		requireGoalEnvelope(t, g, v.model, 2)
		if v.mode == ai.ModelPlatformPoints {
			firstBound, e = facts[0].OfficialTariff.ReserveTextMicropoints(facts[0].MaximumPromptTokens, facts[0].MaximumCompletionTokens)
			require.NoError(t, e)
			require.Positive(t, firstBound)
		}
		ids := map[string]bool{}
		var settled int64
		attempts := map[string]bool{}
		for _, step := range run.State.History {
			if step.InvocationID != "" {
				require.Equal(t, agent.StepCallID(run.State.RunID, step.Step), step.InvocationID)
				attempts[step.InvocationID] = true
			}
		}
		require.Len(t, attempts, 2)
		for _, fact := range facts {
			require.True(t, attempts[fact.InvocationID])
			require.False(t, ids[fact.InvocationID])
			ids[fact.InvocationID] = true
			grant, err := invocations.ReadCommerceGoalGrant(ctx, fact)
			require.NoError(t, err)
			require.Equal(t, ai.InvocationTaskBudget{MaxMicropoints: approved.MaxMicropoints, Qualification: approved.Qualification}, grant)
			replay, found, err := invocations.FindInvocation(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, fact.InputHash)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, fact.InvocationID, replay.InvocationID)
			require.Equal(t, fact.TotalTokens, replay.TotalTokens)
			b, err := json.Marshal(replay)
			require.NoError(t, err)
			require.NotContains(t, string(b), grant.Qualification)
			for _, name := range []string{"taskbudget", "maxmicropoints", "qualification"} {
				require.NotContains(t, strings.ToLower(string(b)), `"`+name+`"`)
			}
			wrong := fact
			wrong.MemberID = "another-member"
			_, err = invocations.ReadCommerceGoalGrant(ctx, wrong)
			require.Error(t, err)
			require.Equal(t, ai.InvocationSucceeded, fact.Outcome)
			require.Equal(t, v.mode, fact.BillingMode)
			require.True(t, fact.UsageKnown)
			require.Equal(t, 80, fact.PromptTokens)
			require.Equal(t, 14, fact.CompletionTokens)
			require.Equal(t, 94, fact.TotalTokens)
			if v.mode == ai.ModelPlatformPoints {
				require.Equal(t, ai.InvocationDirectSettlementV1, fact.SettlementVersion)
				require.NotNil(t, fact.BillableUsage)
				p, e := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
				require.NoError(t, e)
				require.Positive(t, p)
				settled += p
			}
		}
		usage, e := resource.ReadCommerceGoalUsage(ctx, "B", "admin", "member-B-admin", run.State.RunID)
		require.NoError(t, e)
		require.Equal(t, 2, usage.KnownRounds)
		require.Zero(t, usage.PendingRounds)
		require.Equal(t, settled, usage.ActualMicropoints)
		require.Zero(t, usage.PlatformMicropoints)
		require.Equal(t, settled, usage.SettledMicropoints)
		after := balance()
		require.Equal(t, start.Available-settled, after.Available)
		require.Equal(t, start.Consumed+settled, after.Consumed)
		require.Equal(t, start.Reserved, after.Reserved)
		require.Equal(t, start.MemberConsumed+settled, after.MemberConsumed)
		require.Equal(t, start.MemberReserved, after.MemberReserved)
		beforeFirst, beforeSecond := <-during, <-during
		if v.mode == ai.ModelUsageOnly {
			require.Equal(t, start, beforeFirst)
			require.Equal(t, start, beforeSecond)
			require.Equal(t, start, after)
		} else {
			for i, duringCall := range []goalBalance{beforeFirst, beforeSecond} {
				require.True(t, facts[i].ReserveBeforeSend)
				bound, err := facts[i].ReservedDispatchMicropoints()
				require.NoError(t, err)
				require.Positive(t, bound)
				committed := int64(i) * settled / 2
				require.Equal(t, start.Available-committed-bound, duringCall.Available)
				require.Equal(t, start.Reserved+bound, duringCall.Reserved)
				require.Equal(t, start.MemberReserved+bound, duringCall.MemberReserved)
				require.Equal(t, start.Consumed+committed, duringCall.Consumed)
				require.Equal(t, start.Reservations+int64(i)+1, duringCall.Reservations)
			}
			require.Equal(t, start.Reservations+2, after.Reservations)
			require.Equal(t, start.HoldEvents+4, after.HoldEvents)
			require.Equal(t, start.NonDirect+2, after.NonDirect)
			require.Equal(t, start.DirectReceipts+2, after.DirectReceipts)
		}
		raw, done := read(base)
		require.NotContains(t, string(raw), "heldMicropoints")
		require.Len(t, done.Messages, 2)
		require.NotNil(t, done.Messages[0].Usage, string(raw))
		require.Equal(t, "settled", done.Messages[0].Usage.State)
		require.Equal(t, 2, done.Messages[0].Usage.ModelCalls)
		require.Equal(t, fmt.Sprint(settled), done.Messages[0].Usage.SettledMicropoints)
		require.NotNil(t, done.Messages[1].CommerceGoal)
		require.Contains(t, done.Messages[1].CommerceGoal.Text, goalReply)
		replay := titleListingHTTP(t, s, "POST", base+"/messages", key, body, 200)
		require.Contains(t, string(replay), ack.UserMessageID)
		_, _ = read(base)
		require.Equal(t, 2, g.count())
		require.Equal(t, after, balance())
	}
	r.choose(t, r.platformRef)
	n.invalid()
	n.denied(r, keys)
	n.withdrawOnClaim(nil, nil)
	n.withdrawOnClaim(func() { r.choose(t, r.ownedRef) }, func() { r.choose(t, r.platformRef) })
	n.unaffordableFirst(r, settings, grants, exec, risk, keys)
	n.blocked(r, settings, grants, exec, firstBound, risk)
	n.settlementUnavailable(t)
	n.overrun()
	n.shortfall()
	n.unknown()
	r.choose(t, r.ownedRef)
	n.sourceArchived(func() {
		_, err := st.Commit(ctx, pc.Scope{OrganizationID: "B", ActorID: "admin"}, uuid.NewString(), pc.Command{Operation: "archive", ID: project.ID, Expected: project.Revision}, nil)
		require.NoError(t, err)
	})
}

func readGoalBalance(t *testing.T, f *acquisitionHTTPFixture) goalBalance {
	t.Helper()
	var b goalBalance
	require.NoError(t, f.owner.Table("saas_organization_resource_buckets").Select("available, consumed, reserved").Where("organization_id='B' AND resource_type='ai_point'").Take(&b).Error)
	require.NoError(t, f.owner.Raw("SELECT COALESCE(SUM(reserved),0), COALESCE(SUM(consumed),0) FROM saas_member_ai_point_months WHERE organization_id='B' AND member_id='member-B-admin'").Row().Scan(&b.MemberReserved, &b.MemberConsumed))
	require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id='B'").Count(&b.Reservations).Error)
	require.NoError(t, f.owner.Table("saas_organization_resource_events").Where("organization_id='B' AND (reserved_delta<>0 OR reason IN ('model_point_reserved','model_point_released'))").Count(&b.HoldEvents).Error)
	require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id='B' AND operation_type LIKE 'model_point_%' AND operation_type <> 'model_point_actual_finalize'").Count(&b.NonDirect).Error)
	require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id='B' AND operation_type='model_point_actual_finalize' AND state='succeeded'").Count(&b.DirectReceipts).Error)
	return b
}
