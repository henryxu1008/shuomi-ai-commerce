package orgresourceadapter

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	store "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func prepaidCommerce(t *testing.T) (*gorm.DB, *store.GormInvocationRecorder, *GormModelInvocationRepository, ai.InvocationRecord, ai.InvocationTaskBudget) {
	t.Helper()
	ctx := t.Context()
	resource, native := openSQLiteStore(t), openSQLiteStore(t)
	_, _, auth, f, grant := commerceFixture(t, resource, native)
	rec, err := store.NewDirectSettlementInvocationRecorder(prepareCommerceDirect(t, native))
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, rec, auth)
	require.NoError(t, err)
	rec.SetUsageSettler(repo)
	f.SettlementVersion = ai.InvocationDirectSettlementV1
	f.ReserveBeforeSend = true
	ok, err := rec.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.NoError(t, err)
	require.True(t, ok)
	return resource, rec, repo, f, grant
}

func TestPrepaidDirectSettlement(t *testing.T) {
	ctx := t.Context()
	resource, rec, repo, f, grant := prepaidCommerce(t)
	require.NoError(t, resource.Model(&organizationResourceBucketRow{}).Where("organization_id=?", f.TenantID).Update("available", 30).Error)
	require.NoError(t, resource.Model(&memberAIPointLimitRow{}).Where("organization_id=?", f.TenantID).Update("monthly_limit", 30).Error)
	got, err := rec.ReadModelInvocation(ctx, f.TenantID, f.InvocationID)
	require.NoError(t, err)
	require.True(t, got.ReserveBeforeSend)
	require.Error(t, rec.CheckCommerceGoalSpend(ctx, f))
	for range 2 {
		require.NoError(t, rec.ReserveAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, 20, f.StartedAt))
	}
	require.NoError(t, rec.CheckCommerceGoalSpend(ctx, f))
	check := func(available, reserved, consumed int64) {
		t.Helper()
		var b organizationResourceBucketRow
		require.NoError(t, resource.Take(&b).Error)
		require.Equal(t, []int64{available, reserved, consumed}, []int64{b.Available, b.Reserved, b.Consumed})
	}
	check(0, 30, 0)
	next := f
	next.InvocationID += "-next"
	_, err = rec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendPending)
	next.MaximumCompletionTokens = 15
	f.Outcome = ai.InvocationUsageObservedFailed
	f.UsageKnown = true
	f.OutputHash = "invalid-output"
	f.FinishedAt = f.StartedAt.Add(time.Second)
	f.PromptTokens, f.CompletionTokens, f.TotalTokens = 3, 2, 5
	f.BillableUsage = &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 3, OutputText: 2}
	wrong := f
	wrong.ReserveBeforeSend = false
	require.Error(t, rec.RecordInvocation(ctx, wrong))
	check(0, 30, 0)
	for range 2 {
		require.NoError(t, rec.RecordInvocation(ctx, f))
	}
	check(23, 0, 7)
	_, err = rec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient, "next round would exceed the original 45 total")
	u, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
	require.NoError(t, err)
	require.EqualValues(t, 7, u.SettledMicropoints)
	require.NoError(t, resource.Model(&organizationResourceReservationRow{}).Where("owner_attempt_id=?", f.InvocationID).Update("settlement_operation_id", nil).Error)
	require.Error(t, repo.ConfirmDirectModelSettlement(ctx, f.TenantID, f.InvocationID))
	require.Error(t, repo.SettleAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, 5, f.FinishedAt))
	check(23, 0, 7)
}

func TestPrepaidDirectReleaseBeforeGeneration(t *testing.T) {
	for _, code := range []string{"reservation_failed_before_dispatch", "rejected_before_dispatch"} {
		t.Run(code, func(t *testing.T) {
			ctx := t.Context()
			db, rec, repo, f, _ := prepaidCommerce(t)
			if code == "rejected_before_dispatch" {
				require.NoError(t, rec.ReserveAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, 20, f.StartedAt))
			}
			f.Outcome, f.UsageKnown, f.EstimatedCostKnown, f.ErrorCode = ai.InvocationFailed, true, true, code
			f.FinishedAt = f.StartedAt.Add(time.Second)
			if code == "rejected_before_dispatch" {
				rec.SetUsageSettler(nil)
				require.Error(t, rec.RecordInvocation(ctx, f))
				rec.SetUsageSettler(repo)
				repo.now = func() time.Time { return f.FinishedAt.Add(time.Minute) }
				count, err := repo.RecoverDue(ctx)
				require.NoError(t, err)
				require.Equal(t, 1, count)
			}
			for range 2 {
				require.NoError(t, rec.RecordInvocation(ctx, f))
			}
			fact, err := rec.ReadModelInvocation(ctx, f.TenantID, f.InvocationID)
			require.NoError(t, err)
			require.NoError(t, repo.confirmModelInvocationNoDispatchRelease(ctx, fact))
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.EqualValues(t, 100, bucket.Available)
			require.Zero(t, bucket.Reserved)
			require.Zero(t, bucket.Consumed)
		})
	}
	_, f, _ := platformCommerceFixture(t, openSQLiteStore(t), openSQLiteStore(t))
	f.ReserveBeforeSend = true
	f.Outcome, f.UsageKnown, f.EstimatedCostKnown, f.ErrorCode = ai.InvocationFailed, true, true, ai.CommerceCountWithoutGenerationCode
	f.FinishedAt = f.StartedAt.Add(time.Second)
	amount, release, err := modelPointTerminal(f)
	require.NoError(t, err)
	require.True(t, release)
	require.Zero(t, amount)
	f.EstimatedCostKnown = false
	_, release, err = modelPointTerminal(f)
	require.Error(t, err)
	require.False(t, release)
}

func TestPrepaidNativeRecoveryNeedsOriginalHold(t *testing.T) {
	for _, scenario := range []string{"missing hold", "known usage", "lost receipt", "overrun", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			db, native := openSQLiteStore(t), openSQLiteStore(t)
			_, _, _, auth, f := modelPointFixtureWithDatabases(t, db, native, time.Now().UTC().Truncate(time.Microsecond), ai.OperationProductContentDecision)
			rec, err := store.NewDirectSettlementInvocationRecorder(prepareCommerceDirect(t, native))
			require.NoError(t, err)
			repo, err := NewGormModelInvocationRepository(db, TransactionConfig{}, rec, auth)
			require.NoError(t, err)
			rec.SetUsageSettler(repo)
			f.InvocationID = "native-charge"
			f.BillingMode, f.SettlementVersion, f.ReserveBeforeSend = ai.ModelPlatformPoints, ai.InvocationDirectSettlementV1, true
			ok, err := rec.ClaimInvocation(ctx, f)
			require.NoError(t, err)
			require.True(t, ok)
			if scenario != "missing hold" {
				require.NoError(t, rec.ReserveAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, 20, f.StartedAt))
			}
			repo.now = func() time.Time { return f.StartedAt.Add(time.Hour) }
			var bucket organizationResourceBucketRow
			if scenario == "unknown" {
				count, err := repo.RecoverDue(ctx)
				require.NoError(t, err)
				require.Zero(t, count)
				require.NoError(t, db.Take(&bucket).Error)
				require.EqualValues(t, 30, bucket.Reserved)
				require.Zero(t, bucket.Consumed)
				return
			}
			f.Outcome, f.UsageKnown, f.FinishedAt = ai.InvocationUsageObservedFailed, true, f.StartedAt.Add(time.Second)
			f.PromptTokens, f.CompletionTokens, f.TotalTokens = 3, 2, 5
			expected := directModelReceipt{Actual: 7, Charged: 7}
			if scenario == "overrun" {
				f.PromptTokens, f.CompletionTokens, f.TotalTokens = 9, 12, 21
				expected = directModelReceipt{Actual: 33, Charged: 30, Platform: 3}
			}
			f.BillableUsage = syntheticUncachedUsage(int64(f.PromptTokens), int64(f.CompletionTokens))
			if scenario == "lost receipt" {
				rec.SetUsageSettler(lostDirectSettlementReply{repo})
				require.ErrorContains(t, rec.RecordInvocation(ctx, f), "settlement acknowledgement lost")
			} else {
				rec.SetUsageSettler(nil)
				require.NoError(t, rec.RecordInvocation(ctx, f))
			}
			count, err := repo.RecoverDue(ctx)
			if scenario == "missing hold" {
				require.Error(t, err)
				require.Zero(t, count)
				require.Error(t, repo.ConfirmDirectModelSettlement(ctx, f.TenantID, f.InvocationID))
				require.NoError(t, db.Take(&bucket).Error)
				require.EqualValues(t, 100, bucket.Available)
				require.Zero(t, bucket.Consumed)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, count)
			count, err = repo.RecoverDue(ctx)
			require.NoError(t, err)
			require.Zero(t, count)
			fact, err := rec.ReadModelInvocation(ctx, f.TenantID, f.InvocationID)
			require.NoError(t, err)
			receipt, err := repo.readDirectModelSettlement(ctx, fact)
			require.NoError(t, err)
			require.Equal(t, expected, receipt)
			require.NoError(t, db.Take(&bucket).Error)
			require.Equal(t, expected.Charged, bucket.Consumed)
			require.Zero(t, bucket.Reserved)
		})
	}
}
