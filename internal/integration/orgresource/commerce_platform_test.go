package orgresourceadapter

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func platformCommerceFixture(t *testing.T, resource, native *gorm.DB) (*modelTestAuthorizer, ai.InvocationRecord, ai.InvocationTaskBudget) {
	t.Helper()
	_, _, auth, f, grant := commerceFixture(t, resource, native)
	f.SettlementVersion = ai.InvocationDirectSettlementV1
	f.PromptKey, f.PromptVersion = ai.CommerceDecisionSchemaV2, ai.CommerceDecisionPromptV2
	f.RoutingKey = ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "one"), f.ModelID)
	f.OfficialTariff.WireModel, f.OfficialTariff.Model = f.ModelID, "fixture-snapshot"
	grant.MaxCostMicros = 2
	require.True(t, f.ValidCommerceGoalBinding())
	return auth, f, grant
}

func TestPlatformCommerceRequiresOriginalBindingAndPreparedLedger(t *testing.T) {
	native := openSQLiteStore(t)
	_, f, grant := platformCommerceFixture(t, openSQLiteStore(t), native)
	for _, bad := range []string{"platform-channel", ai.ScopedCommandID("um-commerce-", "k", "org", "actor", "test"),
		ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "one"), "wrong-model")} {
		x := f
		x.RoutingKey = bad
		require.False(t, x.ValidCommerceGoalBinding())
	}
	unsent := f
	unsent.Outcome, unsent.ErrorCode = ai.InvocationFailed, ai.CommerceCountWithoutGenerationCode
	unsent.FinishedAt, unsent.UsageKnown, unsent.EstimatedCostKnown = f.StartedAt.Add(time.Second), true, true
	require.True(t, unsent.CommerceCountWithoutGeneration())
	unsent.UsageKnown = false
	require.False(t, unsent.CommerceCountWithoutGeneration())
	rec, err := aistore.NewDirectSettlementInvocationRecorder(prepareCommerceDirect(t, native))
	require.NoError(t, err)
	ok, err := rec.ClaimCommerceGoalInvocation(t.Context(), f, grant)
	require.Error(t, err)
	require.False(t, ok)
}

func TestPlatformCommercePayerAndRunProtectionPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	auth, f, grant := platformCommerceFixture(t, resource, native)
	ctx := t.Context()
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)
	first := prepareCommerceDirect(t, native)
	owner := func(db *gorm.DB) (*aistore.GormInvocationRecorder, *GormModelInvocationRepository) {
		r, err := aistore.NewStartupInvocationRecorder(ctx, db)
		require.NoError(t, err)
		repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, r, auth)
		require.NoError(t, err)
		require.False(t, r.CommercePlatformReady(ctx))
		r.SetUsageSettler(repo)
		require.True(t, r.CommercePlatformReady(ctx))
		return r, repo
	}
	left, repo := owner(first)
	right, _ := owner(native)
	other := f
	other.TenantID, other.AgentRunID, other.InvocationID = "other", "other-run", "other-invocation"
	other.RoutingKey = ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "alias"), f.ModelID)
	type race struct {
		f   ai.InvocationRecord
		ok  bool
		err error
	}
	out := make(chan race, 2)
	start := make(chan struct{})
	for rec, candidate := range map[*aistore.GormInvocationRecorder]ai.InvocationRecord{left: f, right: other} {
		go func() {
			<-start
			ok, err := rec.ClaimCommerceGoalInvocation(ctx, candidate, grant)
			out <- race{candidate, ok, err}
		}()
	}
	close(start)
	a, b := <-out, <-out
	if !a.ok {
		a, b = b, a
	}
	require.NoError(t, a.err)
	require.True(t, a.ok)
	require.ErrorIs(t, b.err, ai.ErrSharedPlatformSendPending)
	require.False(t, b.ok)
	claim := a.f
	send := func(fact ai.InvocationRecord, g ai.InvocationTaskBudget) error {
		return right.AdmitCommerceGoalSend(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.AgentRunID, fact.InvocationID, g)
	}
	require.NoError(t, send(claim, grant))
	changed := grant
	changed.MaxCostMicros++
	require.Error(t, send(claim, changed))
	require.Error(t, send(b.f, grant))
	wrong := claim
	wrong.TenantID = b.f.TenantID
	require.Error(t, send(wrong, grant))
	ok, err := right.ClaimCommerceGoalInvocation(ctx, claim, grant)
	require.NoError(t, err)
	require.False(t, ok)
	claim.Outcome, claim.ErrorCode = ai.InvocationFailed, ai.CommerceCountWithoutGenerationCode
	claim.FinishedAt, claim.UsageKnown, claim.EstimatedCostKnown = f.StartedAt.Add(time.Second), true, true
	require.NoError(t, left.RecordInvocation(ctx, claim))
	require.Error(t, send(claim, grant))
	read := func(f ai.InvocationRecord) ai.CommerceGoalUsage {
		u, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
		require.NoError(t, err)
		return u
	}
	count := read(claim)
	require.Equal(t, 1, count.CountWithoutGenerationRounds)
	require.Zero(t, count.ActualMicropoints)
	require.Zero(t, count.PendingRounds)

	f.InvocationID = "first-create"
	ok, err = left.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, left.CheckCommerceGoalSpend(ctx, f))
	terminal := func(f ai.InvocationRecord, n int) ai.InvocationRecord {
		f.Outcome, f.OutputHash, f.UsageKnown = ai.InvocationUsageObservedFailed, "invalid-output", true
		f.FinishedAt = f.StartedAt.Add(time.Second)
		f.PromptTokens, f.CompletionTokens, f.TotalTokens = n, n, 2*n
		f.BillableUsage = &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: int64(n), OutputText: int64(n)}
		return f
	}
	left.SetUsageSettler(rejectionSettlementFailure{GormModelInvocationRepository: repo, afterCommit: true})
	final := terminal(f, 3)
	require.Error(t, left.RecordInvocation(ctx, final))
	other.InvocationID = "other-after-count"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, other, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendPending)
	require.NoError(t, right.RecordInvocation(ctx, final))
	require.NoError(t, right.RecordInvocation(ctx, final))
	require.EqualValues(t, 9, read(f).SettledMicropoints)
	next := f
	next.InvocationID = "second-create"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, right.RecordInvocation(ctx, terminal(next, 1)))
	next.InvocationID = "third-create"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient, "two 1-micro rounds spent the original USD grant even with 33 micropoints left")
	next.AgentRunID = "next-run"
	lower := grant
	lower.MaxMicropoints = 41
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, lower)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped, "12 actual plus 30 possible across Runs exceed the shared window")
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, right.RecordInvocation(ctx, terminal(next, 20)))
	over := read(next)
	require.EqualValues(t, 30, over.SettledMicropoints)
	require.EqualValues(t, 30, over.PlatformMicropoints)
	require.NoError(t, native.Exec("UPDATE ai_invocations SET shared_usage_observed_at=clock_timestamp()-interval '2 minutes' WHERE shared_dispatch_account IS NOT NULL").Error)
	ok, err = right.ClaimCommerceGoalInvocation(ctx, other, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped, "a confirmed overrun survives expiry of the ordinary spend window")
}
