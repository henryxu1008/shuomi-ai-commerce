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

type directSettlementWithoutReceipt struct{ *GormModelInvocationRepository }

func (s directSettlementWithoutReceipt) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	return nil
}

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

	// An unconfirmed provider outcome stays dispatched and can later be
	// resolved under the same invocation without a new claim or send.
	late := facts[0]
	late.InvocationID, late.InputHash = "direct-late-usage", "input-direct-late-usage"
	dispatch := aicapability.InvocationDispatchIdentity(late)
	ok, err := recorder.ClaimInvocation(ctx, dispatch)
	require.NoError(t, err)
	require.True(t, ok)
	unknown := dispatch
	unknown.Outcome, unknown.FinishedAt = aicapability.InvocationSucceeded, late.FinishedAt
	require.Error(t, recorder.RecordInvocation(ctx, unknown))
	inconsistent := unknown
	inconsistent.Outcome, inconsistent.ErrorCode = aicapability.InvocationFailed, "rejected_before_dispatch"
	inconsistent.ProviderRequestID = "synthetic-provider-receipt"
	require.Error(t, recorder.RecordInvocation(ctx, inconsistent))
	inconsistent.UsageKnown = true
	require.Error(t, recorder.RecordInvocation(ctx, inconsistent))
	persisted, err := recorder.ReadModelInvocation(ctx, late.TenantID, late.InvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationDispatched, persisted.Outcome)
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, late))
	require.NoError(t, repo.ConfirmDirectModelSettlement(ctx, late.TenantID, late.InvocationID))
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, late))
	changed := late
	changed.PromptTokens, changed.CompletionTokens, changed.TotalTokens = 4, 2, 6
	changed.BillableUsage = syntheticUncachedUsage(4, 2)
	require.ErrorContains(t, recorder.ResolveDispatchedInvocation(ctx, changed), "identity conflict")

	// Receipt presence matters even when the observed usage itself is zero.
	zero := facts[0]
	zero.InvocationID, zero.InputHash = "direct-zero-usage", "input-direct-zero-usage"
	ok, err = recorder.ClaimInvocation(ctx, aicapability.InvocationDispatchIdentity(zero))
	require.NoError(t, err)
	require.True(t, ok)
	zero.Outcome = aicapability.InvocationSucceeded
	zero.PromptTokens, zero.CompletionTokens, zero.TotalTokens = 0, 0, 0
	zero.BillableUsage = syntheticUncachedUsage(0, 0)
	recorder.SetUsageSettler(directSettlementWithoutReceipt{repo})
	require.Error(t, recorder.RecordInvocation(ctx, zero))
	require.Error(t, repo.ConfirmDirectModelSettlement(ctx, zero.TenantID, zero.InvocationID))
	recorder.SetUsageSettler(repo)
	recovered, err = repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, recovered)
	require.NoError(t, repo.ConfirmDirectModelSettlement(ctx, zero.TenantID, zero.InvocationID))
	require.NoError(t, recorder.RecordInvocation(ctx, zero))
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 40, bucket.Consumed)

	rejected := aicapability.InvocationDispatchIdentity(late)
	rejected.InvocationID, rejected.InputHash = "direct-not-sent", "input-direct-not-sent"
	ok, err = recorder.ClaimInvocation(ctx, rejected)
	require.NoError(t, err)
	require.True(t, ok)
	rejected.Outcome, rejected.ErrorCode = aicapability.InvocationFailed, "rejected_before_dispatch"
	rejected.UsageKnown, rejected.FinishedAt = true, late.FinishedAt
	require.NoError(t, recorder.RecordInvocation(ctx, rejected))
	recovered, err = repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, recovered)

}

func bailianImagePlanningFixture(t *testing.T) (*gorm.DB, *aistore.GormInvocationRecorder, *GormModelInvocationRepository, aicapability.InvocationRecord) {
	t.Helper()
	start := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	native := openSQLiteStore(t)
	db, _, _, auth, fact := modelPointFixtureWithDatabases(t, openSQLiteStore(t), native, start, aicapability.OperationProductImagePlanning)
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
	recorder, err := aistore.NewDirectSettlementInvocationRecorder(native)
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(db, TransactionConfig{}, recorder, auth)
	require.NoError(t, err)
	repo.now = func() time.Time { return start }
	recorder.SetUsageSettler(repo)

	fact.InvocationID = "direct-bailian-image-planning"
	fact.ProviderID, fact.ModelID = "bailian", aicapability.BailianProductVisionModel
	fact.PromptKey, fact.PromptVersion = aicapability.ProductImageEvidenceSchemaVersion, aicapability.GRSaiPublicProductImagePromptVersion
	fact.OfficialTariff.Model, fact.OfficialTariff.Channel = fact.ModelID, aicapability.BailianProductVisionChannel
	fact.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000}
	fact.PolicyVersion = fact.OfficialTariff.PriceVersion
	fact.SettlementVersion = aicapability.InvocationDirectSettlementV1
	return db, recorder, repo, fact
}

func TestPrepaidBailianImagePlanningReadsSameTaskCharge(t *testing.T) {
	ctx := t.Context()
	_, recorder, repo, fact := bailianImagePlanningFixture(t)
	fact.ReserveBeforeSend = true
	fact.MaximumPromptTokens, fact.MaximumCompletionTokens = 50, 10
	claim, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claim)
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 60, fact.StartedAt))
	view, err := repo.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	require.EqualValues(t, 6700, view.Quantity)
	fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, fact.StartedAt.Add(time.Second)
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
	fact.BillableUsage = syntheticUncachedUsage(3, 2)
	fact.ProviderRequestID, fact.OutputHash = "synthetic-response", "synthetic-output"
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	points, err := repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID, fact.InputHash, fact.OutputHash)
	require.NoError(t, err)
	require.EqualValues(t, 780, points)
}

func TestDirectBailianImagePlanningReadsSameTaskChargeWithoutReservation(t *testing.T) {
	ctx := t.Context()
	db, recorder, repo, fact := bailianImagePlanningFixture(t)
	claim, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claim)
	fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, fact.StartedAt.Add(time.Second)
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3513, 1260, 4773
	fact.BillableUsage = syntheticUncachedUsage(3513, 1260)
	fact.ProviderRequestID, fact.OutputHash = "synthetic-response", "synthetic-output"
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	require.NoError(t, recorder.RecordInvocation(ctx, fact))

	points, err := repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID, fact.InputHash, fact.OutputHash)
	require.NoError(t, err)
	require.EqualValues(t, 10_000, points, "reported points are the original customer charge, capped to the available balance")
	_, err = repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, "other-task", fact.InvocationID, fact.InputHash, fact.OutputHash)
	require.Error(t, err)
	_, err = repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID, "wrong-input", fact.OutputHash)
	require.Error(t, err)
	_, err = repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID, fact.InputHash, "wrong-output")
	require.Error(t, err)
	var holds int64
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&holds).Error)
	require.Zero(t, holds)
	var debitEvents []organizationResourceEventRow
	require.NoError(t, db.Find(&debitEvents).Error)
	require.Len(t, debitEvents, 1)
	require.Zero(t, debitEvents[0].ReservedDelta)
	require.Nil(t, debitEvents[0].ReservationID)
	require.Equal(t, points, debitEvents[0].ConsumedDelta)
}
