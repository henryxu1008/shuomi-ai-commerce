//go:build integration

package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	limits "github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

// The supplier reports credible, attributable use above the agreed maximum.
// No tool is run from this response and the customer's debit is capped.
func (n goalNegativeFixture) overrun() {
	t := n.t
	t.Helper()
	base, key, body := n.scope()
	before := n.balance()
	n.g.serve(func(i int, w http.ResponseWriter, _ []byte) {
		goalWireUsageReply(w, i, n.model, `{"action":{"kind":"tool","tool":{"id":"product.research.goal_discover","version":"v1.0.0"},"from":null}}`, 180000, 1500)
	})
	ack := n.send(base, key, body)
	run, facts, u := n.truth(ack.UserMessageID)
	require.Len(t, facts, 1)
	f := facts[0]
	require.True(t, f.UsageKnown)
	require.Equal(t, 181500, f.TotalTokens)
	require.NotNil(t, f.BillableUsage)
	actual, err := f.OfficialTariff.SettlementMicropoints(*f.BillableUsage)
	require.NoError(t, err)
	bound, err := f.OfficialTariff.ReserveTextMicropoints(f.MaximumPromptTokens, f.MaximumCompletionTokens)
	require.NoError(t, err)
	require.Greater(t, actual, bound)
	require.Equal(t, actual, u.ActualMicropoints)
	require.Equal(t, bound, u.SettledMicropoints)
	require.Equal(t, actual-bound, u.PlatformMicropoints)
	t.Logf("trusted supplier overrun: observed=%d tokens, actual=%d customer=%d platform=%d micropoints", f.TotalTokens, actual, bound, u.PlatformMicropoints)
	require.Zero(t, u.PendingRounds)
	require.Equal(t, 1, u.KnownRounds)
	require.Equal(t, ai.ModelPlatformPoints, u.BillingMode)
	var audits int64
	require.NoError(t, n.f.owner.Table("product_agent_tool_calls").Where("run_id=?", run.State.RunID).Count(&audits).Error)
	require.Zero(t, audits)
	_, view := n.read(base)
	require.NotNil(t, view.Messages[0].Usage)
	require.Equal(t, "settled", view.Messages[0].Usage.State)
	after := n.balance()
	require.Equal(t, before.Available-bound, after.Available)
	require.Equal(t, before.HoldEvents+2, after.HoldEvents)
	n.send(base, key, body)
	require.Equal(t, 1, n.g.count())
	require.Equal(t, after, n.balance())
}

// An administrator cuts the member's limit while the one outbound request
// is outstanding. An existing hold cannot be spent a second time or revoked.
func (n goalNegativeFixture) shortfall() {
	t := n.t
	t.Helper()
	base, key, body := n.scope()
	before := n.balance()
	owner, err := points.NewGormMemberLimitRepository(n.f.owner, points.TransactionConfig{})
	require.NoError(t, err)
	initial, err := owner.ReadMonthlyLimit(n.ctx, "B", "member-B-admin")
	require.NoError(t, err)
	defer func() {
		current, err := owner.ReadMonthlyLimit(n.ctx, "B", "member-B-admin")
		require.NoError(t, err)
		_, err = owner.SetMonthlyLimit(n.ctx, limits.SetMemberLimitExecution{UnitVersion: initial.UnitVersion, OrganizationID: "B", MemberID: "member-B-admin", OperationID: uuid.NewString(), ActorID: "admin", ExpectedVersion: current.Version, Target: initial.MonthlyLimit})
		require.NoError(t, err)
	}()
	n.g.serve(func(i int, w http.ResponseWriter, _ []byte) {
		if i != 1 {
			t.Error("unexpected extra provider request")
			w.WriteHeader(400)
			return
		}
		if _, err := owner.SetMonthlyLimit(n.ctx, limits.SetMemberLimitExecution{UnitVersion: initial.UnitVersion, OrganizationID: "B", MemberID: "member-B-admin", OperationID: uuid.NewString(), ActorID: "admin", ExpectedVersion: initial.Version, Target: initial.Consumed + 5}); !errors.Is(err, limits.ErrMemberLimitExceeded) {
			t.Errorf("expected the active hold to protect the member limit, got %v", err)
			w.WriteHeader(400)
			return
		}
		goalWireReply(w, i, n.model, `{"action":{"kind":"interrupt","reason":"需要补充资料。"}}`)
	})
	ack := n.send(base, key, body)
	require.Equal(t, "COMPLETE", ack.State)
	raw, v := n.read(base)
	require.Len(t, v.Messages, 2)
	require.Equal(t, ack.AssistantMessageID, v.Messages[1].ID)
	require.Contains(t, string(raw), "需要补充资料。")
	require.NotNil(t, v.Messages[0].Usage)
	require.Equal(t, "settled", v.Messages[0].Usage.State)
	_, facts, u := n.truth(ack.UserMessageID)
	require.Len(t, facts, 1)
	require.True(t, facts[0].UsageKnown)
	require.Greater(t, u.SettledMicropoints, int64(5))
	require.Equal(t, u.ActualMicropoints, u.SettledMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	require.Zero(t, u.PendingRounds)
	after := n.balance()
	require.Equal(t, before.Available-u.SettledMicropoints, after.Available)
	require.Equal(t, before.MemberConsumed+u.SettledMicropoints, after.MemberConsumed)
	require.Equal(t, before.HoldEvents+2, after.HoldEvents)
	require.Equal(t, before.Reservations+1, after.Reservations)
	require.Equal(t, before.MemberReserved, after.MemberReserved)
	require.Equal(t, before.Reserved, after.Reserved)
	require.Equal(t, before.DirectReceipts+1, after.DirectReceipts)
	n.send(base, key, body)
	require.Equal(t, 1, n.g.count())
	require.Equal(t, after, n.balance())
}

func (n goalNegativeFixture) unknown() {
	t := n.t
	t.Helper()
	base, key, body := n.scope()
	start := n.balance()
	received, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	n.g.serve(func(_ int, w http.ResponseWriter, _ []byte) {
		close(received)
		select {
		case <-release:
		case <-time.After(20 * time.Second):
		}
		h := w.(http.Hijacker)
		conn, _, e := h.Hijack()
		if e == nil {
			_ = conn.Close()
		}
	})
	type result struct {
		code int
		b    []byte
		e    error
	}
	done := make(chan result, 1)
	wire, _ := json.Marshal(body)
	go func() {
		c, b, e := acquisitionHTTPRequest(n.s, "POST", base+"/messages", "admin", "B", key, string(wire))
		done <- result{c, b, e}
	}()
	select {
	case <-received:
	case res := <-done:
		t.Fatalf("first command did not reach loopback: %d %s %v", res.code, res.b, res.e)
	case <-time.After(20 * time.Second):
		t.Fatal("missing first provider request")
	}
	held := n.balance()
	require.Greater(t, held.Reserved, start.Reserved)
	require.Equal(t, start.Available-held.Available, held.Reserved-start.Reserved)
	require.Equal(t, held.Reserved-start.Reserved, held.MemberReserved-start.MemberReserved)
	require.Equal(t, start.Reservations+1, held.Reservations)
	_, view := n.read(base)
	require.Len(t, view.Messages, 1)
	msg := view.Messages[0].ID
	_, pendingFacts, _ := n.truth(msg)
	require.Len(t, pendingFacts, 1)
	pendingGrant, err := n.invocations.ReadCommerceGoalGrant(n.ctx, pendingFacts[0])
	require.NoError(t, err)
	other := n.send(base, key, body)
	require.Equal(t, msg, other.UserMessageID)
	require.Equal(t, 1, n.g.count())
	close(release)
	res := <-done
	require.NoError(t, res.e)
	require.Equal(t, 200, res.code)
	require.Contains(t, string(res.b), string(aiworkbench.PlanningUnknown))
	_, facts, u := n.truth(msg)
	require.Len(t, facts, 1)
	kept, err := n.invocations.ReadCommerceGoalGrant(n.ctx, facts[0])
	require.NoError(t, err)
	require.Equal(t, pendingGrant, kept, "an unknown upstream result must preserve the original unaltered task grant")
	require.False(t, facts[0].UsageKnown)
	require.Equal(t, 1, u.PendingRounds)
	require.Zero(t, u.ActualMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	require.Zero(t, u.SettledMicropoints)
	after := n.balance()
	require.Equal(t, start.Consumed, after.Consumed)
	require.Equal(t, held, after, "unknown result must retain the original hold")
	_, v := n.read(base)
	require.NotNil(t, v.Messages[0].Usage)
	require.True(t, strings.EqualFold("unknown", v.Messages[0].Usage.State))
	require.Zero(t, v.Messages[0].Usage.ModelCalls)
	require.Equal(t, string(aiworkbench.PlanningUnknown), n.send(base, key, body).State)
	require.Equal(t, 1, n.g.count())
	require.Equal(t, after, n.balance())
	// A different task key cannot evade an unresolved request on the same
	// shared synthetic platform account; its original id remains pending.
	otherBase, otherKey, otherBody := n.scope()
	otherAck := n.send(otherBase, otherKey, otherBody)
	require.NotEqual(t, msg, otherAck.UserMessageID)
	require.NotEqual(t, "COMPLETE", otherAck.State)
	require.Equal(t, 1, n.g.count())
	// This distinct attempt takes and releases only its own hold before
	// the shared account gate denies dispatch. The pending one is intact.
	want := after
	want.Reservations++
	want.HoldEvents += 2
	want.NonDirect += 2
	require.Equal(t, want, n.balance())
}
