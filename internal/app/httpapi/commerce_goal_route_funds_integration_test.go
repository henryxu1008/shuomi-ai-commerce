//go:build integration

package httpapi

import (
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	points "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	limits "github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

// A positive but insufficient wallet and an exhausted member allowance use the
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
	for _, stage := range []string{"member-empty", "member-short", "organization-short"} {

		if stage == "member-empty" {
			memberLimit(0)
		} else {
			if stage == "member-short" {
				memberLimit(1)
			} else {
				memberLimit(200_000_000)
			}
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
		require.Positive(t, before.Available)
		base, key, cmd := n.scope()
		n.g.serve(nil)
		ack := n.send(base, key, cmd)
		run, facts, usage := n.truth(ack.UserMessageID)
		require.Equal(t, agent.StopCost, run.State.StopReason, "state=%s, ledger=%+v", ack.State, usage)
		require.Empty(t, run.State.PendingInvocationID)
		require.Equal(t, "COMPLETE", ack.State)
		require.Len(t, facts, 1)
		require.Equal(t, 1, usage.NotSentRounds)
		require.Zero(t, usage.PendingRounds)
		require.Equal(t, int64(0), usage.SettledMicropoints)
		require.Equal(t, int64(0), usage.ActualMicropoints)
		require.Zero(t, usage.PlatformMicropoints)
		require.Equal(t, 0, n.g.count())
		wantText := "可用额度不足，任务未启动模型，没有产生本任务的模型费用。"
		state := "not_sent"
		raw, v := n.read(base)
		require.Len(t, v.Messages, 2)
		require.Equal(t, ack.UserMessageID, v.Messages[0].ID)
		require.Equal(t, ack.AssistantMessageID, v.Messages[1].ID)
		require.Contains(t, string(raw), wantText)
		require.NotNil(t, v.Messages[0].Usage)
		require.Equal(t, 0, v.Messages[0].Usage.ModelCalls)
		require.Equal(t, state, v.Messages[0].Usage.State)
		require.Equal(t, "0", v.Messages[0].Usage.SettledMicropoints)
		after := n.balance()
		want := before
		want.NonDirect += 2 // failed reservation and confirmed no-send receipt
		require.Equal(t, want, after)
		resolvedAtTerminal := keys.reads.Load()
		require.Equal(t, ack, n.send(base, key, cmd))
		_, again := n.read(base)
		require.Equal(t, v.Messages, again.Messages)
		require.Equal(t, 0, n.g.count())
		require.Equal(t, resolvedAtTerminal, keys.reads.Load())
		require.Equal(t, after, n.balance())
		require.Equal(t, "reservation_failed_before_dispatch", facts[0].ErrorCode)
	}
}
