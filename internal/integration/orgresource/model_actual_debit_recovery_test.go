package orgresourceadapter

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type lostDirectSettlementReply struct{ *GormModelInvocationRepository }

func (s lostDirectSettlementReply) SettleAIInvocationUsage(ctx context.Context, org, member, id string, total int64, at time.Time) error {
	if err := s.GormModelInvocationRepository.SettleAIInvocationUsage(ctx, org, member, id, total, at); err != nil {
		return err
	}
	return errors.New("settlement acknowledgement lost")
}

func TestDirectModelSettlementRecoversOriginalReceiptPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	start := time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC)
	db, legacyRecorder, _, auth, old := modelPointFixtureWithDatabases(t, resource, native, start)
	ctx := t.Context()
	_, err := aistore.NewDirectSettlementInvocationRecorder(native)
	require.Error(t, err)
	require.NoError(t, legacyRecorder.ReserveAIInvocationUsage(ctx, old.TenantID, old.MemberID, old.InvocationID, 20, start))
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
	// Open the new runtime pool after preparing the isolated schema. The old
	// fixture pool has cached statements for the original relation shape.
	prepared, err := gorm.Open(native.Dialector, &gorm.Config{Logger: native.Logger})
	require.NoError(t, err)
	pool, err := prepared.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	recorder, err := aistore.NewDirectSettlementInvocationRecorder(prepared)
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(db, TransactionConfig{}, recorder, auth)
	require.NoError(t, err)
	repo.now = func() time.Time { return start }
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).
		Where("organization_id = ?", old.TenantID).Update("available", 10).Error)

	facts := make([]aicapability.InvocationRecord, 3)
	for i, id := range []string{"direct-first", "direct-second", "direct-third"} {
		fact := old
		fact.InvocationID, fact.InputHash = id, "input-"+id
		fact.Operation = aicapability.OperationProductContentDecision
		fact.BillingMode = aicapability.ModelPlatformPoints
		fact.SettlementVersion = aicapability.InvocationDirectSettlementV1
		ok, err := recorder.ClaimInvocation(ctx, fact)
		require.NoError(t, err)
		require.True(t, ok)
		fact.Outcome, fact.UsageKnown = aicapability.InvocationUsageObservedFailed, true
		fact.FinishedAt = start.Add(2 * time.Minute)
		fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
		fact.BillableUsage = syntheticUncachedUsage(3, 2)
		facts[i] = fact
	}

	// The original fact must survive a failed synchronous acknowledgement,
	// even though Resource already committed the first charge.
	recorder.SetUsageSettler(lostDirectSettlementReply{repo})
	require.ErrorContains(t, recorder.RecordInvocation(ctx, facts[0]), "settlement acknowledgement lost")
	recorder.SetUsageSettler(nil)
	require.NoError(t, recorder.RecordInvocation(ctx, facts[1]))

	// An expired worker that has a real receipt still cannot clear a newer
	// worker's claim. The pending row is discovered again after that lease.
	firstClaim, err := recorder.ClaimDueModelSettlements(ctx, facts[0].FinishedAt)
	require.NoError(t, err)
	require.Len(t, firstClaim, 2)
	secondClaim, err := recorder.ClaimDueModelSettlements(ctx, firstClaim[0].DueAt)
	require.NoError(t, err)
	require.Len(t, secondClaim, 2)
	require.Equal(t, facts[0].InvocationID, secondClaim[0].InvocationID)
	require.NoError(t, recorder.AcknowledgeModelSettlement(ctx, firstClaim[0]))
	repo.now = func() time.Time { return secondClaim[0].DueAt }
	recovered, err := repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, recovered)
	recorder.SetUsageSettler(repo)
	require.NoError(t, recorder.RecordInvocation(ctx, facts[2]))
	for _, fact := range facts {
		require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, fact.TenantID, fact.InvocationID, fact.AgentRunID))
		require.NoError(t, recorder.RecordInvocation(ctx, fact))
	}
	recovered, err = repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, recovered)

	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Available)
	require.EqualValues(t, 30, bucket.Reserved)
	require.EqualValues(t, 10, bucket.Consumed)
	var month memberAIPointMonthRow
	require.NoError(t, db.Take(&month).Error)
	require.True(t, month.MonthStart.Equal(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)))
	require.EqualValues(t, 10, month.Consumed)
	var count int64
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.Model(&organizationResourceEventRow{}).Where("source_type = ? AND reservation_id IS NULL", modelPointOwner).Count(&count).Error)
	require.EqualValues(t, 2, count)

	// The only reservation is the original one. Its ordinary finalization
	// preserves the old receipt and releases its own unused amount.
	old.Outcome, old.UsageKnown = aicapability.InvocationUsageObservedFailed, true
	old.FinishedAt = facts[0].FinishedAt
	old.PromptTokens, old.CompletionTokens, old.TotalTokens = 3, 2, 5
	old.BillableUsage = syntheticUncachedUsage(3, 2)
	require.NoError(t, recorder.RecordInvocation(ctx, old))
	require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, old.TenantID, old.InvocationID, old.AgentRunID))
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 23, bucket.Available)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 17, bucket.Consumed)

	// Two already-observed calls settle concurrently against the remaining
	// 23 points. Both may have been legal to send, but cannot overdraw it.
	var competing []aicapability.InvocationRecord
	for _, id := range []string{"direct-concurrent-first", "direct-concurrent-second"} {
		fact := facts[0]
		fact.InvocationID, fact.InputHash = id, "input-"+id
		ok, err := recorder.ClaimInvocation(ctx, aicapability.InvocationDispatchIdentity(fact))
		require.NoError(t, err)
		require.True(t, ok)
		fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 6, 4, 10
		fact.BillableUsage = syntheticUncachedUsage(6, 4)
		competing = append(competing, fact)
	}
	started := make(chan struct{})
	settled := make(chan error, len(competing))
	for _, fact := range competing {
		go func() {
			<-started
			settled <- recorder.RecordInvocation(ctx, fact)
		}()
	}
	close(started)
	for range competing {
		require.NoError(t, <-settled)
	}
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Available)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 40, bucket.Consumed)
	for _, fact := range competing {
		require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, fact.TenantID, fact.InvocationID, fact.AgentRunID))
	}

}
