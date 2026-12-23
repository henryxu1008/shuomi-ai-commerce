//go:build integration

package httpapi

import (
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	limits "github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

// An empty wallet and an exhausted member allowance are observed through the
// real resource owner. No test UPDATE writes usage, balance, or a no-send fact.
func (n goalNegativeFixture) insufficientPoints(keys *witnessGoalSecrets) {
	t := n.t
	t.Helper()
	member, err := points.NewGormMemberLimitRepository(n.f.owner, points.TransactionConfig{})
	require.NoError(t, err)
	memberLimit := func(cap int64) {
		current, err := member.ReadMonthlyLimit(n.ctx, "B", "member-B-admin")
		require.NoError(t, err)
		_, err = member.SetMonthlyLimit(n.ctx, limits.SetMemberLimitExecution{UnitVersion: current.UnitVersion, OrganizationID: "B", MemberID: "member-B-admin", ActorID: "admin", OperationID: uuid.NewString(), ExpectedVersion: current.Version, Target: cap})
		require.NoError(t, err)
	}
	for _, stage := range []string{"member-empty", "one-settled-then-empty", "organization-empty"} {

		if stage == "member-empty" {
			memberLimit(0)
		} else {
			memberLimit(1_000_000)
		}
		limit, err := member.ReadMonthlyLimit(n.ctx, "B", "member-B-admin")
		require.NoError(t, err)
		before := n.balance()
		if stage == "member-empty" {
			require.Zero(t, limit.MonthlyLimit-limit.Consumed)
			require.Positive(t, before.Available)
		} else {
			require.Positive(t, limit.MonthlyLimit-limit.Consumed)
		}
		if stage == "organization-empty" {
			require.Zero(t, before.Available)
		}
		wantCalls := 0
		var wantDebited int64
		if stage == "one-settled-then-empty" {
			wantCalls = 1
			wantDebited = before.Available
			require.Positive(t, wantDebited)
		}
		base, key, cmd := n.scope()
		n.g.serve(func(i int, w http.ResponseWriter, b []byte) {
			if i != 1 || wantCalls != 1 {
				t.Errorf("unexpected provider request %d", i)
				w.WriteHeader(400)
				return
			}
			chooseFromLocalObservation(t, w, i, b)
		})
		ack := n.send(base, key, cmd)
		run, facts, usage := n.truth(ack.UserMessageID)
		require.Equal(t, agent.StopCost, run.State.StopReason, "state=%s, ledger=%+v", ack.State, usage)
		require.Empty(t, run.State.PendingInvocationID)
		require.Equal(t, "COMPLETE", ack.State)
		require.Len(t, facts, wantCalls+1)
		require.Equal(t, 1, usage.NotSentRounds)
		require.Zero(t, usage.PendingRounds)
		require.Equal(t, wantDebited, usage.SettledMicropoints)
		require.Equal(t, wantDebited, usage.ActualMicropoints)
		require.Zero(t, usage.PlatformMicropoints)
		require.Equal(t, wantCalls, n.g.count())
		wantText := "可用额度不足，任务未启动模型，没有产生本任务的模型费用。"
		state := "not_sent"
		if wantCalls != 0 {
			wantText = "剩余可用额度不足，这一轮没有发送。此前的调用仍按实际用量结算。"
			state = "settled"
		}
		raw, v := n.read(base)
		require.Len(t, v.Messages, 2)
		require.Equal(t, ack.UserMessageID, v.Messages[0].ID)
		require.Equal(t, ack.AssistantMessageID, v.Messages[1].ID)
		require.Contains(t, string(raw), wantText)
		require.NotNil(t, v.Messages[0].Usage)
		require.Equal(t, wantCalls, v.Messages[0].Usage.ModelCalls)
		require.Equal(t, state, v.Messages[0].Usage.State)
		require.Equal(t, fmt.Sprint(wantDebited), v.Messages[0].Usage.SettledMicropoints)
		after := n.balance()
		want := before
		want.Available -= wantDebited
		want.MemberConsumed += wantDebited
		want.Consumed += wantDebited
		want.DirectReceipts += int64(wantCalls)
		require.Equal(t, want, after, "same available/reserved/member/hold-event facts except the one confirmed direct charge")
		resolvedAtTerminal := keys.reads.Load()
		require.Equal(t, ack, n.send(base, key, cmd))
		_, again := n.read(base)
		require.Equal(t, v.Messages, again.Messages)
		require.Equal(t, wantCalls, n.g.count())
		require.Equal(t, resolvedAtTerminal, keys.reads.Load())
		require.Equal(t, after, n.balance())
		t.Logf("%s: provider calls=%d, charged=%d micropoints, original state=%s", stage, wantCalls, wantDebited, state)
	}
}
