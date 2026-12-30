//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/stretchr/testify/require"
)

type goalNegativeFixture struct {
	invocations *led.GormInvocationRecorder
	resource    *points.GormModelInvocationRepository
	t           *testing.T
	ctx         context.Context
	f           *acquisitionHTTPFixture
	app         *aiWorkbenchApplication
	s           *httptest.Server
	g           *goalWire
	model       string
	create      func() string
	read        func(string) ([]byte, goalChatRead)
	balance     func() goalBalance
}
type goalReceipt struct{ State, UserMessageID, AssistantMessageID string }

type withdrawGoalGrant struct {
	parent   CommerceGoalDisclosure
	observed func() bool
}

func (g withdrawGoalGrant) AdmitsCommerceGoalDestination(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) bool {
	return g.parent.AdmitsCommerceGoalDestination(ctx, id, p)
}
func (g withdrawGoalGrant) AuthorizeCommerceGoalDisclosure(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding, o []agent.Observation) error {
	if err := g.parent.AuthorizeCommerceGoalDisclosure(ctx, id, p, b, o); err != nil {
		return err
	}
	if g.observed() {
		return agent.ErrUnavailable
	}
	return nil
}

// Cut precisely after the original Invocation owner commits its claim and
// before any HTTP body is allowed out. No synthetic billing or dispatch record.
func (n goalNegativeFixture) withdrawOnClaim(change func(), restore func()) {
	t := n.t
	t.Helper()
	base, key, body := n.scope()
	start := n.balance()
	n.g.serve(nil)
	old := n.app.commerceGoals.models.disclosure
	var baseCount int64
	count := func() int64 {
		var c int64
		require.NoError(t, n.f.owner.Table("ai_invocations").Where("tenant_id=? AND operation=?", "B", string(ai.OperationCommerceGoalDecision)).Count(&c).Error)
		return c
	}
	baseCount = count()
	observed := false
	n.app.commerceGoals.models.disclosure = withdrawGoalGrant{old, func() bool {
		if !observed && count() > baseCount {
			observed = true
			if change != nil {
				change()
			}
		}
		return observed && change == nil
	}}
	defer func() { n.app.commerceGoals.models.disclosure = old }()
	ack := n.send(base, key, body)
	if restore != nil {
		restore()
	}
	_, facts, u := n.truth(ack.UserMessageID)
	require.True(t, observed, "final send must recheck disclosure after the real claim")
	require.Zero(t, n.g.count())
	require.Len(t, facts, 1)
	require.True(t, facts[0].NotSent())
	require.Equal(t, 1, u.NotSentRounds)
	require.Zero(t, u.SettledMicropoints)
	require.Equal(t, u.SettledMicropoints, u.ActualMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	after := n.balance()
	require.Equal(t, start.Available, after.Available)
	require.Equal(t, start.Reserved, after.Reserved)
	require.Equal(t, start.MemberReserved, after.MemberReserved)
	require.Equal(t, start.Consumed, after.Consumed)
	require.Equal(t, start.MemberConsumed, after.MemberConsumed)
	require.Equal(t, start.DirectReceipts, after.DirectReceipts)
	require.Equal(t, start.NonDirect+2, after.NonDirect)
	require.Equal(t, ack, n.send(base, key, body))
	require.Zero(t, n.g.count())
}

func (n goalNegativeFixture) scope() (string, string, map[string]string) {
	base := n.create()
	_, v := n.read(base)
	require.NotNil(n.t, v.Offer)
	return base, uuid.NewString(), map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": v.Offer.Revision}
}
func (n goalNegativeFixture) send(base, key string, body map[string]string) goalReceipt {
	raw := titleListingHTTP(n.t, n.s, "POST", base+"/messages", key, body, 200)
	var a goalReceipt
	require.NoError(n.t, json.Unmarshal(raw, &a))
	require.NotEmpty(n.t, a.UserMessageID, string(raw))
	return a
}
func (n goalNegativeFixture) truth(msg string) (agent.Record, []ai.InvocationRecord, ai.CommerceGoalUsage) {
	t := n.t
	t.Helper()
	rec, ok, e := n.app.agent.store.LookupContext(n.ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agent.MessageGoalContextKind, msg, msg)
	require.NoError(t, e)
	require.True(t, ok)
	facts, e := n.invocations.ReadCommerceGoalInvocations(n.ctx, "B", "admin", "member-B-admin", rec.State.RunID)
	require.NoError(t, e)
	usage, e := n.resource.ReadCommerceGoalUsage(n.ctx, "B", "admin", "member-B-admin", rec.State.RunID)
	require.NoError(t, e)
	return rec, facts, usage
}
func (n goalNegativeFixture) invalid() {
	t := n.t
	t.Helper()
	base, key, body := n.scope()
	start := n.balance()
	n.g.serve(func(i int, w http.ResponseWriter, _ []byte) {
		goalWireReply(w, i, n.model, `{"action":{"kind":"tool","tool":{"id":"not.in.the.menu","version":"v1.0.0"},"from":null}}`)
	})
	ack := n.send(base, key, body)
	require.Equal(t, string(aiworkbench.PlanningInvalidOutput), ack.State)
	run, facts, u := n.truth(ack.UserMessageID)
	require.Equal(t, agent.StopInvalidOutput, run.State.StopReason)
	require.Len(t, facts, 1)
	require.Equal(t, ai.InvocationUsageObservedFailed, facts[0].Outcome)
	require.True(t, facts[0].UsageKnown)
	require.Equal(t, 94, facts[0].TotalTokens)
	require.Positive(t, u.SettledMicropoints)
	require.Equal(t, u.SettledMicropoints, u.ActualMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	require.Equal(t, start.Available-u.SettledMicropoints, n.balance().Available)
	var tools int64
	require.NoError(t, n.f.owner.Table("product_agent_tool_calls").Where("run_id=?", run.State.RunID).Count(&tools).Error)
	require.Zero(t, tools)
	require.Equal(t, ack, n.send(base, key, body))
	require.Equal(t, 1, n.g.count())
}
func (n goalNegativeFixture) denied(r goalRouteAccounts, keys *witnessGoalSecrets) {
	t := n.t
	base, key, body := n.scope()
	start := n.balance()
	before := keys.reads.Load()
	n.g.serve(nil)
	c := r.f.platform.Catalog
	admitted := c.CommerceDecisionEvidence
	c.CommerceDecisionEvidence = nil
	defer func() { c.CommerceDecisionEvidence = admitted }()
	raw, e := json.Marshal(body)
	require.NoError(t, e)
	status, _, e := acquisitionHTTPRequest(n.s, "POST", base+"/messages", "admin", "B", key, string(raw))
	require.NoError(t, e)
	require.Equal(t, 409, status)
	_, v := n.read(base)
	require.Empty(t, v.Messages)
	require.True(t, v.Unavailable)
	require.Nil(t, v.Offer)
	require.Equal(t, before, keys.reads.Load())
	require.Zero(t, n.g.count())
	require.Equal(t, start, n.balance())
}
func (n goalNegativeFixture) unaffordableFirst(r goalRouteAccounts, set aiworkbench.CommerceGoalSettings, grants CommerceGoalDisclosure, exec *governed.Executor, risk *loopbackAccountGrant, keys *witnessGoalSecrets) {
	t := n.t
	t.Helper()
	set.MaxMicropoints = 1
	m, err := NewGovernedCommerceGoalModels(set, r.f.service, exec, grants, n.resource, risk)
	require.NoError(t, err)
	orig := n.app.commerceGoals.models
	n.app.commerceGoals.models = *m
	defer func() { n.app.commerceGoals.models = orig }()
	start := n.balance()
	beforeKeys := keys.reads.Load()
	n.g.serve(nil)
	base, key, body := n.scope()
	ack := n.send(base, key, body)
	run, facts, u := n.truth(ack.UserMessageID)
	require.Equal(t, agent.StopCost, run.State.StopReason)
	require.Empty(t, run.State.History)
	require.Empty(t, facts)
	require.Zero(t, u.Rounds)
	require.Zero(t, n.g.count())
	require.Equal(t, beforeKeys, keys.reads.Load())
	require.Equal(t, start, n.balance())
	_, view := n.read(base)
	require.NotNil(t, view.Messages[0].Usage)
	require.Equal(t, "not_sent", view.Messages[0].Usage.State)
	require.Equal(t, 0, view.Messages[0].Usage.ModelCalls)
	require.Equal(t, "0", view.Messages[0].Usage.SettledMicropoints)
	require.NotEqual(t, string(aiworkbench.PlanningUnknown), ack.State)
	n.send(base, key, body)
	require.Equal(t, start, n.balance())
	require.Zero(t, n.g.count())
}
func (n goalNegativeFixture) blocked(r goalRouteAccounts, set aiworkbench.CommerceGoalSettings, grants CommerceGoalDisclosure, exec *governed.Executor, firstBound int64, risk *loopbackAccountGrant) {
	t := n.t
	t.Helper()
	base := n.create()
	start := n.balance()
	require.Greater(t, start.Available, firstBound)
	// The first round was permitted at this exact upper bound under the same route and
	// first input; the second bound no longer fits after actual spending. Nothing is held.
	set.MaxMicropoints = firstBound
	m, e := NewGovernedCommerceGoalModels(set, r.f.service, exec, grants, n.resource, risk)
	require.NoError(t, e)
	previous := n.app.commerceGoals.models
	n.app.commerceGoals.models = *m
	defer func() { n.app.commerceGoals.models = previous }()
	_, opened := n.read(base)
	require.NotNil(t, opened.Offer)
	key := uuid.NewString()
	body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion, "commerceGoalApproval": opened.Offer.Revision}
	n.g.serve(func(i int, w http.ResponseWriter, b []byte) { chooseFromLocalObservation(t, w, i, b) })
	ack := n.send(base, key, body)
	run, facts, u := n.truth(ack.UserMessageID)
	require.Equal(t, agent.StopCost, run.State.StopReason, "ack=%+v fact-count=%d", ack, len(facts))
	require.NotEmpty(t, facts)
	for _, f := range facts {
		grant, err := n.invocations.ReadCommerceGoalGrant(n.ctx, f)
		require.NoError(t, err)
		require.Equal(t, firstBound, grant.MaxMicropoints, "the refused second round cannot widen the first grant")
	}
	_, final := n.read(base)
	require.NotNil(t, final.Messages[0].Usage)
	require.Equal(t, "settled", final.Messages[0].Usage.State)
	require.Equal(t, 1, final.Messages[0].Usage.ModelCalls)
	require.Equal(t, 1, n.g.count())
	require.Positive(t, u.SettledMicropoints)
	require.Equal(t, u.SettledMicropoints, u.ActualMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	require.Equal(t, start.Available-u.SettledMicropoints, n.balance().Available)
	require.Equal(t, ack, n.send(base, key, body))
	require.Equal(t, 1, n.g.count())
}
