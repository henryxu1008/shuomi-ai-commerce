//go:build integration

package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

// Inject an unavailable direct-debit commit, not an unavailable model. This
// injection lives only in this test's new random PostgreSQL database and the
// original invocation and commercial owners still execute their real SQL.
func (n goalNegativeFixture) settlementUnavailable(t *testing.T) {
	t.Helper()
	base, key, body := n.scope()
	before := n.balance()
	const insertFault = `CREATE FUNCTION test_commerce_debit_unavailable() RETURNS trigger LANGUAGE plpgsql AS $fault$
 BEGIN IF NEW.operation_type='model_point_actual_finalize' THEN RAISE EXCEPTION 'offline direct receipt not available'; END IF; RETURN NEW; END $fault$;
 CREATE TRIGGER test_commerce_debit_unavailable BEFORE INSERT ON saas_organization_resource_operations FOR EACH ROW EXECUTE FUNCTION test_commerce_debit_unavailable()`
	require.NoError(t, n.f.owner.Exec(insertFault).Error)
	remove := func() {
		require.NoError(t, n.f.owner.Exec("DROP TRIGGER IF EXISTS test_commerce_debit_unavailable ON saas_organization_resource_operations; DROP FUNCTION IF EXISTS test_commerce_debit_unavailable()").Error)
	}
	defer remove()
	n.g.serve(func(i int, w http.ResponseWriter, _ []byte) {
		goalWireReply(w, i, n.model, `{"action":{"kind":"interrupt","reason":"需要核实资料。"}}`)
	})
	ack := n.send(base, key, body)
	require.Equal(t, string(aiworkbench.PlanningUnknown), ack.State)
	_, facts, u := n.truth(ack.UserMessageID)
	require.Len(t, facts, 1)
	f := facts[0]
	grant, err := n.invocations.ReadCommerceGoalGrant(n.ctx, f)
	require.NoError(t, err)
	require.Positive(t, grant.MaxMicropoints)
	require.NotEmpty(t, grant.Qualification)
	wrong := f
	wrong.MaximumPromptTokens++
	_, err = n.invocations.ReadCommerceGoalGrant(n.ctx, wrong)
	require.Error(t, err)
	require.True(t, f.UsageKnown)
	require.NotNil(t, f.BillableUsage)
	require.Equal(t, 94, f.TotalTokens)
	require.Equal(t, ai.InvocationDirectSettlementV1, f.SettlementVersion)
	require.Equal(t, 1, u.PendingRounds)
	require.Equal(t, 1, u.AwaitingSettlementRounds)
	require.Zero(t, u.SettledMicropoints)
	held := n.balance()
	require.Greater(t, held.Reserved, before.Reserved)
	require.Equal(t, before.Available-held.Available, held.MemberReserved-before.MemberReserved)
	require.Equal(t, before.Consumed, held.Consumed)
	_, v := n.read(base)
	require.NotNil(t, v.Messages[0].Usage)
	require.Equal(t, "pending", v.Messages[0].Usage.State)
	require.Equal(t, 1, v.Messages[0].Usage.ModelCalls)
	n.send(base, key, body)
	require.Equal(t, 1, n.g.count())
	require.Equal(t, held, n.balance())
	remove()
	// Resubmit only the authoritative stored terminal fact to its owner. This
	// replays settlement, not the conversation, provider, or ADK tool.
	require.NoError(t, n.invocations.RecordInvocation(n.ctx, f))
	_, _, closed := n.truth(ack.UserMessageID)
	kept, err := n.invocations.ReadCommerceGoalGrant(n.ctx, f)
	require.NoError(t, err)
	require.Equal(t, grant, kept, "recovery reuses the immutable grant on the same original claim")
	require.Equal(t, 1, closed.KnownRounds)
	require.Zero(t, closed.PendingRounds)
	require.Positive(t, closed.SettledMicropoints)
	after := n.balance()
	require.Equal(t, before.Available-closed.SettledMicropoints, after.Available)
	require.Equal(t, before.DirectReceipts+1, after.DirectReceipts)
	require.Equal(t, before.Reserved, after.Reserved)
	require.Equal(t, before.MemberReserved, after.MemberReserved)
	require.NoError(t, n.invocations.RecordInvocation(n.ctx, f))
	_, finished := n.read(base)
	require.Len(t, finished.Messages, len(v.Messages))
	for _, m := range finished.Messages {
		require.Nil(t, m.CommerceGoal)
	}
	require.Equal(t, ack, n.send(base, key, body))
	require.NotNil(t, finished.Messages[0].Usage)
	require.Equal(t, "settled", finished.Messages[0].Usage.State, "the verified debit is settled even when the assistant's outcome remained inconclusive")
	require.Equal(t, 1, finished.Messages[0].Usage.ModelCalls)
	require.Equal(t, fmt.Sprint(closed.SettledMicropoints), finished.Messages[0].Usage.SettledMicropoints)
	require.Equal(t, 1, n.g.count())
	require.Equal(t, after, n.balance())
}
