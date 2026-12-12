package orgresourceadapter

import (
	"context"
	"errors"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

type modelTestAuthorizer struct{ err error }

func (a *modelTestAuthorizer) AuthorizeModelInvocation(context.Context, aicapability.InvocationRecord) error {
	return a.err
}

func modelPointFixture(t *testing.T, operations ...aicapability.Operation) (*gorm.DB, *aistore.GormInvocationRecorder, *GormModelInvocationRepository, *modelTestAuthorizer, aicapability.InvocationRecord) {
	t.Helper()
	resource, native := openSQLiteStore(t), openSQLiteStore(t)
	now := time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC)
	return modelPointFixtureWithDatabases(t, resource, native, now, operations...)
}

func modelPointFixtureWithDatabases(t *testing.T, resource, native *gorm.DB, now time.Time, operations ...aicapability.Operation) (*gorm.DB, *aistore.GormInvocationRecorder, *GormModelInvocationRepository, *modelTestAuthorizer, aicapability.InvocationRecord) {
	t.Helper()
	require.NoError(t, AutoMigrate(resource))
	require.NoError(t, aistore.AutoMigrateInvocationLedger(native))
	fact := aicapability.InvocationRecord{InvocationID: "invocation", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Operation: aicapability.OperationProductAgentDecision, Outcome: aicapability.InvocationDispatched, StartedAt: now, MaximumPromptTokens: 10, MaximumCompletionTokens: 10, OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "synthetic", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "fixture-model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}}, ModelID: "fixture-model", Currency: "CNY"}
	if len(operations) == 1 {
		fact.Operation = operations[0]
	}
	if len(operations) == 1 && (operations[0] == aicapability.OperationAIWorkbenchChatPlan || operations[0] == aicapability.OperationAIWorkbenchChatIntent || operations[0] == aicapability.OperationAIWorkbenchStoreRoute || operations[0] == aicapability.OperationAIWorkbenchSkillAuthoring) {
		fact.Operation = operations[0]
		fact.Capability = aicapability.CapabilityAIWorkbenchChatPlanning
		fact.AgentRunID = ""
	}
	if fact.Operation == aicapability.OperationAIWorkbenchSkillAuthoring || fact.Operation == aicapability.OperationAIWorkbenchChatIntent {
		fact.ProviderID, fact.ModelID = "openai", aicapability.SingleImageMiniModel
		fact.OfficialTariff.Model, fact.OfficialTariff.Channel = fact.ModelID, "openai-direct"
	}
	balance := int64(100)
	if fact.Operation == aicapability.OperationProductImagePlanning {
		fact.AgentRunID, fact.BusinessTaskID = "", "workbench-image-task"
		fact.BillingMode = aicapability.ModelPlatformPoints
	}
	if fact.Operation == aicapability.OperationProductImageAnalysis || fact.Operation == aicapability.OperationProductImagePlanning {
		fact.Capability, fact.ModelID = aicapability.CapabilityProductImageAnalysis, aicapability.SingleImageMiniModel
		fact.OfficialTariff.Model, fact.OfficialTariff.Channel = fact.ModelID, "openai-direct"
		fact.OfficialTariff.Rates.CachedInputText = 1000
		fact.MaximumPromptTokens, fact.MaximumCompletionTokens = 5000, 64
		balance = 10000
	}
	recorder := aistore.NewGormInvocationRecorder(native)
	_, err := recorder.ClaimInvocation(context.Background(), fact)
	require.NoError(t, err)
	auth := &modelTestAuthorizer{}
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, recorder, auth)
	require.NoError(t, err)
	repo.now = func() time.Time { return now }
	limits, err := NewGormMemberLimitRepository(resource, TransactionConfig{})
	require.NoError(t, err)
	limits.now = repo.now
	_, err = limits.SetMonthlyLimit(context.Background(), orgresource.SetMemberLimitExecution{UnitVersion: "ai-micropoint-v1", OrganizationID: "org", MemberID: "member", ActorID: "admin", OperationID: "limit", Target: balance})
	require.NoError(t, err)
	require.NoError(t, resource.Omit("Reservations", "Debts").Create(&organizationResourceBucketRow{QuantityUnit: resourceQuantityUnit("ai_point"), OrganizationID: "org", ResourceType: "ai_point", Available: balance}).Error)
	recorder.SetUsageSettler(repo)
	return resource, recorder, repo, auth, fact
}

func TestProductImagePlanningNeedsOriginalCommittedPointsForGeneration(t *testing.T) {
	db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductImagePlanning)
	ctx := t.Context()
	read := func(task, output string) (int64, error) {
		return repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID,
			task, fact.InvocationID, fact.InputHash, output)
	}
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 5064, fact.StartedAt))
	_, err := read(fact.BusinessTaskID, "output")
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)

	fact.Outcome, fact.UsageKnown, fact.EstimatedCostKnown = aicapability.InvocationSucceeded, true, true
	fact.FinishedAt, fact.OutputHash = fact.StartedAt.Add(time.Second), "output"
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 30, 5, 35
	fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 30, CachedInputText: 10, OutputText: 5}
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	points, err := read(fact.BusinessTaskID, fact.OutputHash)
	require.NoError(t, err)
	require.EqualValues(t, 31, points)
	_, err = read("other-task", fact.OutputHash)
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
	_, err = read(fact.BusinessTaskID, "changed-output")
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 10000-31, bucket.Available)
}

func TestInvocationReservationInspectExposesUnexpectedSettlementOperation(t *testing.T) {
	db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductImageAnalysis)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 5064, fact.StartedAt))
	view, err := repo.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	require.Nil(t, view.SettlementOperationID)
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).Where("owner_attempt_id = ?", fact.InvocationID).Update("settlement_operation_id", "synthetic-unexpected").Error)
	view, err = repo.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	require.NotNil(t, view.SettlementOperationID)
	require.Equal(t, "synthetic-unexpected", *view.SettlementOperationID)
}

func TestSingleImagePointsUseOneOriginalReservationAndActualCachedUsage(t *testing.T) {
	db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductImageAnalysis)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 5064, fact.StartedAt))
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 5064, fact.StartedAt))
	var held organizationResourceBucketRow
	require.NoError(t, db.Take(&held).Error)
	require.EqualValues(t, 5128, held.Reserved)
	require.ErrorIs(t, repo.ReleaseAIInvocationUsage(ctx, "org", fact.InvocationID), orgresource.ErrOwnerNotTerminal, "a dispatched unknown image cannot release or replay")
	fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationUsageObservedFailed, true, fact.StartedAt.Add(time.Second)
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 30, 5, 35
	fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 30, CachedInputText: 10, OutputText: 5}
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	// Synthetic tariff: (30-10)*1 + 10*0.1 + 5*2 = 31 micro-points.
	// The image is already in P; there is no second per-image charge.
	require.EqualValues(t, 31, bucket.Consumed)
	require.EqualValues(t, 9969, bucket.Available)
	require.Zero(t, bucket.Reserved)
	var month memberAIPointMonthRow
	require.NoError(t, db.Take(&month).Error)
	require.EqualValues(t, 31, month.Consumed)
	require.Zero(t, month.Reserved)
	var reservation organizationResourceReservationRow
	require.NoError(t, db.Take(&reservation).Error)
	require.Equal(t, fact.AgentRunID, reservation.BusinessScope)
	require.Equal(t, string(orgresource.ReservationCommitted), reservation.State)
	var events []organizationResourceEventRow
	require.NoError(t, db.Find(&events).Error)
	require.Len(t, events, 2, "reserve and one settlement, including exact original-key replay")
}

func TestAdvisoryAgentsModelPointsUseOriginalRunAndSettleOnce(t *testing.T) {
	for _, op := range []aicapability.Operation{aicapability.OperationListingMaterialsDecision, aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision, aicapability.OperationShopDiagnosisDecision} {
		t.Run(string(op), func(t *testing.T) {
			db, recorder, _, _, fact := modelPointFixture(t, op)
			ctx := context.Background()
			require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, fact.StartedAt))
			require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, fact.StartedAt))
			var reservation organizationResourceReservationRow
			require.NoError(t, db.Where("owner_attempt_id=?", fact.InvocationID).Take(&reservation).Error)
			require.Equal(t, fact.AgentRunID, reservation.BusinessScope)
			fact.Outcome, fact.UsageKnown = aicapability.InvocationUsageObservedFailed, true
			fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
			fact.BillableUsage = syntheticUncachedUsage(3, 2)
			fact.FinishedAt = fact.StartedAt.Add(time.Second)
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.Zero(t, bucket.Reserved)
			require.EqualValues(t, 7, bucket.Consumed)
			require.EqualValues(t, 93, bucket.Available)

		})
	}
}

func TestAdvisoryReferenceUsageKeepsOriginalLedgerAndUnknownReservation(t *testing.T) {
	for _, op := range []aicapability.Operation{aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision} {
		for _, known := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/basic-totals-known=%t", op, known), func(t *testing.T) {
				db, recorder, repo, _, fact := modelPointFixture(t, op)
				ctx := context.Background()
				start := fact.StartedAt
				fact.InvocationID = "reference-invocation"
				fact.OfficialTariff.FXVersion = "cny-identity-v1"
				fact.OfficialTariff.UsageVersion = aicapability.ReferenceTextTotalsV1
				fact.OfficialTariff.PriceVersion = "reference-config-v1"
				_, err := recorder.ClaimInvocation(ctx, fact)
				require.NoError(t, err)
				require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, start))
				fingerprint := modelPointFingerprint(fact)
				fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, start.Add(time.Second)
				fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
				fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 3, OutputText: 2}
				if known {
					require.True(t, fact.OfficialTariff.IsReferenceEstimate())
				} else {
					fact.BillableUsage = nil
				}
				require.Equal(t, fingerprint, modelPointFingerprint(fact))
				err = recorder.RecordInvocation(ctx, fact)
				if known {
					require.NoError(t, err)
					require.NoError(t, recorder.RecordInvocation(ctx, fact))
				} else {
					require.Error(t, err)
					require.Error(t, repo.ReleaseAIInvocationUsage(ctx, fact.TenantID, fact.InvocationID))
				}
				var bucket organizationResourceBucketRow
				require.NoError(t, db.Take(&bucket).Error)
				if known {
					require.EqualValues(t, 7, bucket.Consumed)
					require.Zero(t, bucket.Reserved)
					require.EqualValues(t, 93, bucket.Available)
				} else {
					require.Zero(t, bucket.Consumed)
					require.EqualValues(t, 30, bucket.Reserved)
					require.EqualValues(t, 70, bucket.Available)
				}
				var events []organizationResourceEventRow
				require.NoError(t, db.Find(&events).Error)
				if known {
					require.Len(t, events, 2, "exact replay does not settle twice")
				} else {
					require.Len(t, events, 1, "only original reserve remains")
				}
			})
		}
	}
}

func TestReferenceZeroUsageSettlesAndRecoversThroughOriginalLedger(t *testing.T) {
	for _, outcome := range []aicapability.InvocationOutcome{aicapability.InvocationSucceeded, aicapability.InvocationUsageObservedFailed} {
		for _, recovery := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/recovery=%t", outcome, recovery), func(t *testing.T) {
				db, recorder, _, _, fact := modelPointFixture(t, aicapability.OperationProductResearchDecision)
				ctx := context.Background()
				fact.InvocationID = "reference-zero"
				fact.OfficialTariff.UsageVersion = aicapability.ReferenceTextTotalsV1
				_, err := recorder.ClaimInvocation(ctx, fact)
				require.NoError(t, err)
				require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, fact.StartedAt))
				fact.Outcome, fact.UsageKnown, fact.EstimatedCostKnown, fact.FinishedAt = outcome, true, true, fact.StartedAt.Add(time.Second)
				fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true}
				for _, mutate := range []func(*aicapability.InvocationRecord){
					func(r *aicapability.InvocationRecord) { r.BillableUsage = nil },
					func(r *aicapability.InvocationRecord) { r.BillableUsage.Complete = false },
					func(r *aicapability.InvocationRecord) { r.BillableUsage.MappingVersion = "openai-text-v1" },
					func(r *aicapability.InvocationRecord) { r.BillableUsage.InputText = 1 },
					func(r *aicapability.InvocationRecord) { r.InvocationID = "unclaimed-reference-zero" },
				} {
					bad, usage := fact, *fact.BillableUsage
					bad.BillableUsage = &usage
					mutate(&bad)
					require.Error(t, recorder.RecordInvocation(ctx, bad), "default, contradictory, foreign-policy or unclaimed zero is not observed zero")
				}
				var held organizationResourceBucketRow
				require.NoError(t, db.Take(&held).Error)
				require.EqualValues(t, 30, held.Reserved, "rejected proofs leave the original reservation intact")
				settle := recorder.RecordInvocation
				if recovery {
					settle = recorder.ResolveDispatchedInvocation
				}
				require.NoError(t, settle(ctx, fact))
				require.NoError(t, settle(ctx, fact), "original terminal/recovery replay settles once")
				var bucket organizationResourceBucketRow
				require.NoError(t, db.Take(&bucket).Error)
				require.Zero(t, bucket.Consumed)
				require.Zero(t, bucket.Reserved)
				require.EqualValues(t, 100, bucket.Available)
				var count int64
				require.NoError(t, db.Model(&organizationResourceEventRow{}).Count(&count).Error)
				require.EqualValues(t, 2, count)
			})
		}
	}
}

func TestPlannerModelPointsBindChatPlanScopeWithoutAgentRun(t *testing.T) {
	db, recorder, _, _, fact := modelPointFixture(t, aicapability.OperationAIWorkbenchChatPlan)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, fact.StartedAt))
	var reservation organizationResourceReservationRow
	require.NoError(t, db.Where("owner_attempt_id = ?", fact.InvocationID).Take(&reservation).Error)
	require.Equal(t, "chat-plan:"+fact.InvocationID, reservation.BusinessScope)
	fact.Outcome = aicapability.InvocationUsageObservedFailed
	fact.UsageKnown, fact.EstimatedCostKnown = true, true
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
	fact.BillableUsage = syntheticUncachedUsage(3, 2)
	fact.FinishedAt = fact.StartedAt.Add(time.Second)
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	var settled organizationResourceReservationRow
	require.NoError(t, db.Where("owner_attempt_id = ?", fact.InvocationID).Take(&settled).Error)
	require.Equal(t, "chat-plan:"+fact.InvocationID, settled.BusinessScope)
	require.Equal(t, string(orgresource.ReservationCommitted), settled.State)
}

func TestModelPointsActualUsageReturnsRemainderDebtFirstToOriginalMonth(t *testing.T) {
	db, recorder, r, auth, fact := modelPointFixture(t)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
	require.Error(t, recorder.ReserveAIInvocationUsage(ctx, "org", "other", fact.InvocationID, 20, fact.StartedAt))
	require.NoError(t, db.Create(&organizationResourceDebtRow{QuantityUnit: resourceQuantityUnit("ai_point"), OrganizationID: "org", ResourceType: "ai_point", Amount: 4}).Error)
	r.now = func() time.Time { return fact.StartedAt.Add(2 * time.Minute) }
	auth.err = orgresource.ErrForbidden
	fact.Outcome = aicapability.InvocationUsageObservedFailed
	fact.UsageKnown = true
	fact.PromptTokens = 3
	fact.CompletionTokens = 2
	fact.TotalTokens = 5
	fact.BillableUsage = syntheticUncachedUsage(3, 2)
	fact.FinishedAt = r.now()
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 89, bucket.Available)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 7, bucket.Consumed)
	var month memberAIPointMonthRow
	require.NoError(t, db.Take(&month).Error)
	require.Equal(t, orgresource.AIPointMonthStart(fact.StartedAt), month.MonthStart)
	require.Zero(t, month.Reserved)
	require.EqualValues(t, 7, month.Consumed)
	var debt organizationResourceDebtRow
	require.NoError(t, db.Take(&debt).Error)
	require.Zero(t, debt.Amount)
	var events []organizationResourceEventRow
	require.NoError(t, db.Order("created_at,event_id").Find(&events).Error)
	require.Len(t, events, 2)
	require.EqualValues(t, 23, events[1].GrossCredit)
	require.EqualValues(t, 4, events[1].DebtRepaid)
	require.EqualValues(t, 19, events[1].NetCredit)
	require.Error(t, r.SettleAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 999, fact.FinishedAt))
}

func TestEstimatedTextSettlesOriginalPointsAndManagedExposure(t *testing.T) {
	for _, tc := range []struct {
		actual, customer, released, deviation int
		tripped                               bool
	}{
		{6, 6, 4, 0, false},
		{10, 10, 0, 0, false},
		{12, 10, 0, 2, false},
		{15, 10, 0, 5, true},
	} {
		t.Run(fmt.Sprint(tc.actual), func(t *testing.T) {
			ctx := context.Background()
			db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductContentDecision)
			fact = estimatedModelInvocationFixture(t, db, fact, 86400)
			won, err := recorder.ClaimInvocation(ctx, fact)
			require.NoError(t, err)
			require.True(t, won)
			require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 10, fact.StartedAt))

			fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, fact.StartedAt.Add(time.Second)
			fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = tc.actual-1, 1, tc.actual
			fact.BillableUsage = &aicapability.BillableModelUsage{
				MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: int64(tc.actual - 1), OutputText: 1,
			}
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.EqualValues(t, tc.customer*1_000_000, bucket.Consumed)
			require.EqualValues(t, (90+tc.released)*1_000_000, bucket.Available)
			require.Zero(t, bucket.Reserved)
			var risk modelTextRiskHoldRow
			require.NoError(t, db.Take(&risk).Error)
			require.EqualValues(t, tc.deviation*1_000_000, risk.PlatformMicropoints)
			require.NotNil(t, risk.ClosedAt)
			var control modelTextRiskControlRow
			require.NoError(t, db.Take(&control).Error)
			require.Equal(t, tc.tripped, control.Tripped)
			require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, fact.TenantID, fact.InvocationID, fact.AgentRunID))
		})
	}
}

func estimatedModelInvocationFixture(t *testing.T, db *gorm.DB, fact aicapability.InvocationRecord, windowSeconds int64) aicapability.InvocationRecord {
	t.Helper()
	fact.InvocationID, fact.InputHash = "estimated-invocation", "estimated-input"
	fact.CacheStatus = aicapability.CacheStatusNotApplicable
	fact.BillingMode, fact.OfficialTariff.UsageVersion = aicapability.ModelPlatformPoints, aicapability.ReferenceTextTotalsV1
	fact.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 10000000000, OutputText: 10000000000}
	fact.MaximumPromptTokens, fact.MaximumCompletionTokens = 50, 2
	fact.TextEstimate = aicapability.TextEstimate{
		Capacity: aicapability.TextCapacityEvidence{
			Version: "fixture-capacity", PriceVersion: fact.OfficialTariff.PriceVersion, EndpointDigest: "fixture-endpoint", ValidUntil: 4_000_000_000,
			ContextTokens: 60, InputTokens: 50, OutputTokens: 20, WireBytes: 2000, ContextFraming: 1, OutputIncludesReasoning: true,
			EstimatePolicy: aicapability.TextEstimatePolicy{Version: "fixture-policy", Scope: "platform-account-model", HoldMicropoints: 2_000_000, InputMarginBPS: 1000},
		},
		EstimatedInput: 7, ReservedInput: 8, OutputLimit: 2, WireBytes: 2000,
		EstimatedMicropoints: 9_000_000, CustomerMicropoints: 10_000_000,
	}
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", fact.TenantID).Update("available", 100_000_000).Error)
	require.NoError(t, db.Model(&memberAIPointLimitRow{}).Where("organization_id = ?", fact.TenantID).Update("monthly_limit", 100_000_000).Error)
	control := modelTextRiskControlRow{ID: modelTextRiskControlID, PolicyVersion: "fixture-policy", Scope: "platform-account-model",
		HoldMicropoints: 2_000_000, PlatformLimit: 20_000_000, ScopeLimit: 20_000_000, WindowSeconds: windowSeconds, Enabled: true}
	require.NoError(t, db.Create(&control).Error)
	return fact
}

func TestModelPointsReleaseRequiresNativeNoDispatchAndFencesLateReserve(t *testing.T) {
	for _, scenario := range []string{"held-no-dispatch", "no-hold", "generic-failure", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			db, recorder, r, _, fact := modelPointFixture(t)
			ctx := context.Background()
			if scenario != "no-hold" {
				require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
			}
			if scenario != "unknown" {
				fact.Outcome = aicapability.InvocationFailed
				fact.FinishedAt = fact.StartedAt.Add(time.Second)
				fact.UsageKnown = true
				if scenario != "generic-failure" {
					fact.ErrorCode = "reservation_failed_before_dispatch"
				}
				err := recorder.RecordInvocation(ctx, fact)
				if scenario == "generic-failure" {
					require.ErrorIs(t, err, orgresource.ErrOwnerNotTerminal)
				} else {
					require.NoError(t, err)
				}
			}
			if scenario == "unknown" {
				require.ErrorIs(t, r.ReleaseAIInvocationUsage(ctx, "org", fact.InvocationID), orgresource.ErrOwnerNotTerminal)
			}
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			if scenario == "generic-failure" || scenario == "unknown" {
				require.EqualValues(t, 30, bucket.Reserved)
				require.EqualValues(t, 70, bucket.Available)
			} else {
				require.Zero(t, bucket.Reserved)
				require.EqualValues(t, 100, bucket.Available)
			}
			if scenario == "no-hold" {
				require.Error(t, r.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
			}
		})
	}
}

func TestConfirmNoDispatchRequiresDurableRelease(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			db, recorder, r, _, fact := modelPointFixture(t, aicapability.OperationAIWorkbenchStoreRoute)
			ctx := context.Background()
			if held {
				require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
			}
			require.Error(t, r.ConfirmModelInvocationNoDispatchRelease(ctx, "org", fact.InvocationID))
			fact.Outcome = aicapability.InvocationFailed
			fact.FinishedAt = fact.StartedAt.Add(time.Second)
			fact.UsageKnown = true
			fact.ErrorCode = "rejected_before_dispatch"
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			require.NoError(t, r.ConfirmModelInvocationNoDispatchRelease(ctx, "org", fact.InvocationID))
			require.NoError(t, db.Exec("UPDATE saas_organization_resource_operations SET state='processing' WHERE operation_id=?", modelPointKey("finalize", fact.InvocationID)).Error)
			require.Error(t, r.ConfirmModelInvocationNoDispatchRelease(ctx, "org", fact.InvocationID))
		})
	}
}

func TestNoDispatchFactDoesNotProveReleaseWhenFinalizationFails(t *testing.T) {
	db, recorder, r, _, fact := modelPointFixture(t, aicapability.OperationAIWorkbenchStoreRoute)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("reject_no_dispatch_audit", func(tx *gorm.DB) {
		if tx.Statement.Table == "saas_organization_resource_audit_logs" {
			tx.AddError(errors.New("synthetic release failure"))
		}
	}))
	fact.Outcome = aicapability.InvocationFailed
	fact.FinishedAt = fact.StartedAt.Add(time.Second)
	fact.UsageKnown = true
	fact.ErrorCode = "rejected_before_dispatch"
	require.Error(t, recorder.RecordInvocation(ctx, fact))
	read, err := recorder.ReadModelInvocation(ctx, "org", fact.InvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationFailed, read.Outcome)
	require.Error(t, r.ConfirmModelInvocationNoDispatchRelease(ctx, "org", fact.InvocationID))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.Greater(t, bucket.Reserved, int64(0))
	require.NoError(t, db.Callback().Create().Remove("reject_no_dispatch_audit"))
}

func TestModelPointsRecoverPersistedTerminalAfterSettlementRollback(t *testing.T) {
	db, recorder, r, auth, fact := modelPointFixture(t)
	ctx := context.Background()
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, "org", "member", fact.InvocationID, 20, fact.StartedAt))
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("reject_model_audit", func(tx *gorm.DB) {
		if tx.Statement.Table == "saas_organization_resource_audit_logs" {
			tx.AddError(errors.New("synthetic audit failure"))
		}
	}))
	fact.Outcome = aicapability.InvocationSucceeded
	fact.UsageKnown = true
	fact.PromptTokens = 3
	fact.TotalTokens = 3
	fact.BillableUsage = syntheticUncachedUsage(3, 0)
	fact.FinishedAt = fact.StartedAt.Add(time.Second)
	require.Error(t, recorder.RecordInvocation(ctx, fact))
	got, err := recorder.ReadModelInvocation(ctx, "org", fact.InvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationSucceeded, got.Outcome)
	require.NoError(t, db.Callback().Create().Remove("reject_model_audit"))
	restarted, err := NewGormModelInvocationRepository(db, TransactionConfig{}, recorder, auth)
	require.NoError(t, err)
	restarted.now = r.now
	auth.err = orgresource.ErrForbidden
	n, err := restarted.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	n, err = restarted.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 97, bucket.Available)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 3, bucket.Consumed)
}

func TestModelPointsAdmissionCannotExceedEitherLimitOrUseOldMonth(t *testing.T) {
	for _, scenario := range []string{"member-limit", "enterprise-balance", "revoked", "old-month"} {
		t.Run(scenario, func(t *testing.T) {
			db, recorder, r, auth, fact := modelPointFixture(t)
			switch scenario {
			case "member-limit":
				require.NoError(t, db.Model(&memberAIPointLimitRow{}).Where("organization_id = ?", "org").Update("monthly_limit", 29).Error)
			case "enterprise-balance":
				require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", "org").Update("available", 29).Error)
			case "revoked":
				auth.err = orgresource.ErrForbidden
			case "old-month":
				r.now = func() time.Time { return fact.StartedAt.Add(2 * time.Minute) }
			}
			require.Error(t, recorder.ReserveAIInvocationUsage(context.Background(), "org", "member", fact.InvocationID, 20, fact.StartedAt))
			var count int64
			require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&count).Error)
			require.Zero(t, count)
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.Zero(t, bucket.Reserved)
		})
	}
}

func TestModelPointsBoundedRecoveryAdvancesUnknownBeforeReadingProof(t *testing.T) {
	db, recorder, r, _, fact := modelPointFixture(t)
	ctx := context.Background()
	require.NoError(t, db.Model(&memberAIPointLimitRow{}).Where("organization_id = ?", "org").Update("monthly_limit", 3000).Error)
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", "org").Update("available", 3000).Error)
	for i := 0; i < 55; i++ {
		original := fact
		original.InvocationID = fmt.Sprintf("scan-%02d", i)
		_, err := recorder.ClaimInvocation(ctx, original)
		require.NoError(t, err)
		require.NoError(t, r.ReserveAIInvocationUsage(ctx, "org", "member", original.InvocationID, 20, original.StartedAt))
		require.NoError(t, db.Model(&organizationResourceReservationRow{}).Where("owner_attempt_id = ?", original.InvocationID).Update("next_check_at", fact.StartedAt.Add(time.Duration(i-55)*time.Second)).Error)
		if i >= 50 {
			recorder.SetUsageSettler(nil)
			original.Outcome = aicapability.InvocationSucceeded
			original.UsageKnown = true
			original.PromptTokens = 1
			original.TotalTokens = 1
			original.BillableUsage = syntheticUncachedUsage(1, 0)
			original.FinishedAt = original.StartedAt.Add(time.Second)
			require.NoError(t, recorder.RecordInvocation(ctx, original))
		}
	}
	n, err := r.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	n, err = r.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 5, n)
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 1500, bucket.Reserved)
	require.EqualValues(t, 5, bucket.Consumed)
}

// syntheticUncachedUsage is explicit synthetic provider evidence, not a fallback for absent partitions.
func syntheticUncachedUsage(input, output int64) *aicapability.BillableModelUsage {
	return &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: input, OutputText: output}
}

func TestGRSaiImageTrialUsesOriginalResourceAndCapsKnownOverage(t *testing.T) {
	for _, promptTokens := range []int{0, 8069, 25000} {
		t.Run(fmt.Sprint(promptTokens), func(t *testing.T) {
			db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductImagePlanning)
			ctx := t.Context()
			require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", fact.TenantID).Update("available", 0).Error)
			owner, err := NewGormRepository(db, TransactionConfig{})
			require.NoError(t, err)
			sponsor := trialRepositoryAuthorizer{orgresource.TrialAIGrantApproval{OrganizationID: fact.TenantID, OperatorID: "operator", EvidenceID: "trial-approval", GrantEnabled: true}}
			grant, err := orgresource.NewTrialAIGrantService(owner, sponsor)
			require.NoError(t, err)
			_, err = grant.Grant(ctx, orgresource.TrialAIGrantInput{OrganizationID: fact.TenantID, OperationID: "trial-grant",
				Principal: orgresource.Principal{ID: "operator", Kind: orgresource.PrincipalTrustedTrialOperator}})
			require.NoError(t, err)
			require.NoError(t, db.Model(&memberAIPointLimitRow{}).Where("organization_id = ? AND member_id = ?", fact.TenantID, fact.MemberID).
				Update("monthly_limit", 10_000_000).Error)
			fact.InvocationID, fact.ProviderID, fact.ModelID = "grsai-vision", "grsai", aicapability.GRSaiProductVisionModel
			fact.PromptKey, fact.PromptVersion = aicapability.ProductImageObservationSchema, aicapability.ProductImageObservationPrompt
			fact.OfficialTariff.Model, fact.OfficialTariff.Channel, fact.OfficialTariff.UsageVersion = fact.ModelID,
				"grsai-gemini-product-vision-trial", aicapability.ReferenceTextTotalsV1
			fact.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 600000, OutputText: 3500000}
			fact.MaximumPromptTokens, fact.MaximumCompletionTokens = 16384, 2048
			fact.CacheStatus = aicapability.CacheStatusNotApplicable
			profile := aicapability.ModelProfile{OfficialTariff: fact.OfficialTariff, EndpointIdentityDigest: "fixture", MaximumInputBytes: 3 << 20}
			capacity := aicapability.ProductImageTrialCapacity(profile, fact.TenantID, fact.BusinessTaskID, fact.StartedAt.Add(time.Minute).Unix())
			reserved, err := fact.OfficialTariff.ReserveTextMicropoints(16384, 2048)
			require.NoError(t, err)
			predicted, err := fact.OfficialTariff.ReserveTextMicropoints(8192, 2048)
			require.NoError(t, err)
			fact.TextEstimate = aicapability.TextEstimate{AllocationVersion: aicapability.ProductImageTrialAllocationV1, Capacity: capacity,
				EstimatedInput: 8192, ReservedInput: 16384, OutputLimit: 2048, WireBytes: capacity.WireBytes,
				EstimatedMicropoints: predicted, CustomerMicropoints: reserved}
			claimed, err := recorder.ClaimInvocation(ctx, fact)
			require.NoError(t, err)
			require.True(t, claimed)
			require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 18432, fact.StartedAt))
			require.NoError(t, repo.AuthorizeEstimatedTextSend(ctx, fact))
			if promptTokens == 0 {
				confirm := func(actor, task string) error {
					return repo.ConfirmProductImagePlanningNoDispatchRelease(ctx, fact.TenantID, actor, fact.MemberID, task, fact.InvocationID)
				}
				require.ErrorIs(t, confirm(fact.UserID, fact.BusinessTaskID), orgresource.ErrInvalidOwnerProof)
				fact.Outcome, fact.ErrorCode = aicapability.InvocationFailed, "rejected_before_dispatch"
				fact.FinishedAt, fact.UsageKnown, fact.EstimatedCostKnown = fact.StartedAt.Add(time.Second), true, true
				require.NoError(t, recorder.RecordInvocation(ctx, fact))
				require.NoError(t, recorder.RecordInvocation(ctx, fact))
				require.ErrorIs(t, confirm("other-actor", fact.BusinessTaskID), orgresource.ErrInvalidOwnerProof)
				require.ErrorIs(t, confirm(fact.UserID, "other-task"), orgresource.ErrInvalidOwnerProof)
				require.NoError(t, confirm(fact.UserID, fact.BusinessTaskID))
				var bucket organizationResourceBucketRow
				require.NoError(t, db.Take(&bucket).Error)
				require.Zero(t, bucket.Reserved)
				require.Zero(t, bucket.Consumed)
				return
			}
			fact.Outcome, fact.UsageKnown, fact.EstimatedCostKnown = aicapability.InvocationSucceeded, true, true
			fact.FinishedAt, fact.ProviderRequestID, fact.OutputHash = fact.StartedAt.Add(time.Second), "vendor-receipt", "output"
			fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = promptTokens, 215, promptTokens+215
			fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true,
				InputText: int64(promptTokens), OutputText: 215}
			if promptTokens > 16384 {
				fact.Outcome, fact.ErrorCode = aicapability.InvocationUsageObservedFailed, aicapability.TextEstimatedUsageExceededCode
			}
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.Zero(t, bucket.Reserved)
			used, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
			require.NoError(t, err)
			require.Equal(t, min(reserved, used), bucket.Consumed)
			var riskHolds int64
			require.NoError(t, db.Model(&modelTextRiskHoldRow{}).Count(&riskHolds).Error)
			require.Zero(t, riskHolds)
			final, err := repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID, fact.InputHash, fact.OutputHash)
			if promptTokens > 16384 {
				require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
			} else {
				require.NoError(t, err)
				require.Equal(t, used, final)
			}
		})
	}
}

func TestGRSaiVisionRiskIsIndependentOfText(t *testing.T) {
	db, _, _, _, fact := modelPointFixture(t, aicapability.OperationProductContentDecision)
	fact = estimatedModelInvocationFixture(t, db, fact, 86_400)
	textEstimate := fact.TextEstimate
	now := fact.StartedAt
	var textControl modelTextRiskControlRow
	require.NoError(t, db.Where("id = ?", modelTextRiskControlID).Take(&textControl).Error)

	visionControl := textControl
	visionControl.ID = aicapability.GRSaiPublicProductImageRiskScope
	visionControl.Scope = aicapability.GRSaiPublicProductImageRiskScope
	require.NoError(t, db.Create(&visionControl).Error)
	visionEstimate := textEstimate
	visionEstimate.AllocationVersion = aicapability.GRSaiPublicProductImageAllocationV1
	visionEstimate.Capacity.EstimatePolicy.Scope = visionControl.Scope

	textHold := modelTextRiskHoldRow{
		OrganizationID: "first", ReservationID: "text", DispatchFingerprint: "text-proof",
		PolicyVersion: textControl.PolicyVersion, Scope: textControl.Scope, HoldMicropoints: textControl.HoldMicropoints,
	}
	require.NoError(t, db.Create(&textHold).Error)
	require.ErrorIs(t, textControl.mayHold(db, textEstimate, now), orgresource.ErrOwnerNotReservable)
	require.NoError(t, visionControl.mayHold(db, visionEstimate, now))

	require.NoError(t, db.Model(&textHold).Updates(map[string]any{
		"closed_at": now, "platform_micropoints": textControl.PlatformLimit,
	}).Error)
	require.ErrorIs(t, textControl.mayHold(db, textEstimate, now), orgresource.ErrOwnerNotReservable)
	require.NoError(t, visionControl.mayHold(db, visionEstimate, now))

	require.NoError(t, db.Model(&textHold).Update("platform_micropoints", 0).Error)
	visionHold := modelTextRiskHoldRow{
		OrganizationID: "second", ReservationID: "vision", DispatchFingerprint: "vision-proof",
		PolicyVersion: "prior-vision-policy", Scope: visionControl.Scope, HoldMicropoints: visionControl.HoldMicropoints,
	}
	require.NoError(t, db.Create(&visionHold).Error)
	require.NoError(t, textControl.mayHold(db, textEstimate, now))
	require.ErrorIs(t, visionControl.mayHold(db, visionEstimate, now), orgresource.ErrOwnerNotReservable)

	require.NoError(t, db.Model(&visionHold).Updates(map[string]any{
		"closed_at": now, "platform_micropoints": visionControl.PlatformLimit,
	}).Error)
	require.NoError(t, textControl.mayHold(db, textEstimate, now))
	require.ErrorIs(t, visionControl.mayHold(db, visionEstimate, now), orgresource.ErrOwnerNotReservable)
}

func TestGRSaiPublicVisionUsesOriginalTaskSettlement(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationProductImagePlanning)
		testGRSaiPublicVisionUsesOriginalTaskSettlement(t, db, recorder, repo, fact)
	})
	t.Run("postgres", func(t *testing.T) {
		resource, native := rejectionPostgresDatabases(t)
		now := time.Now().UTC().Truncate(time.Microsecond)
		db, recorder, repo, _, fact := modelPointFixtureWithDatabases(t, resource, native, now, aicapability.OperationProductImagePlanning)
		testGRSaiPublicVisionUsesOriginalTaskSettlement(t, db, recorder, repo, fact)
	})
}

func TestGRSaiPublicVisionUnbilledRejectionReleasesOnlyOriginalHold(t *testing.T) {
	db, recorder, repo, authorizer, fact := modelPointFixture(t, aicapability.OperationProductImagePlanning)
	fact = estimatedModelInvocationFixture(t, db, fact, 86_400)
	fact.ProviderID, fact.ModelID = "grsai", aicapability.GRSaiProductVisionModel
	fact.PromptKey, fact.PromptVersion = aicapability.ProductImageEvidenceSchemaVersion, aicapability.GRSaiPublicProductImagePromptVersion
	fact.OfficialTariff.Model, fact.OfficialTariff.Channel = fact.ModelID, aicapability.GRSaiPublicProductImagePriceChannel
	fact.TextEstimate.AllocationVersion = aicapability.GRSaiPublicProductImageAllocationV1
	fact.TextEstimate.Capacity.Version = aicapability.GRSaiPublicProductImageAllocationV1
	fact.TextEstimate.Capacity.EstimatePolicy.Scope = aicapability.GRSaiPublicProductImageRiskScope
	fact.CredentialReference = "platform-credential"
	policy := fact.TextEstimate.Capacity.EstimatePolicy
	require.NoError(t, db.Create(&modelTextRiskControlRow{
		ID: policy.Scope, Scope: policy.Scope, PolicyVersion: policy.Version, HoldMicropoints: policy.HoldMicropoints,
		PlatformLimit: policy.HoldMicropoints, ScopeLimit: policy.HoldMicropoints, WindowSeconds: 86_400, Enabled: true,
	}).Error)
	ctx := t.Context()
	claimed, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID,
		fact.TextEstimate.ReservedInput+fact.TextEstimate.OutputLimit, fact.StartedAt))
	require.NoError(t, repo.AuthorizeEstimatedTextSend(ctx, fact))
	view, err := repo.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	sha := strings.Repeat("b", 64)
	proof := &aicapability.ProviderRejectionProof{
		Version: "grsai-public-image-planning-rejected-unbilled-v1", BindingDigest: aicapability.InvocationBindingDigest(fact),
		DispatchFingerprint: view.DispatchFingerprint, ReservationID: view.ReservationID, ReservedMicropoints: view.Quantity,
		MemberMonth: view.MemberMonth, OperatorID: "operator", ApprovalEvidenceID: "approval", OperationKey: aicapability.ProviderRejectionOperationKey(fact.InvocationID),
		ObservedAt: fact.StartedAt.Add(5 * time.Minute),
		Evidence: aicapability.ProviderRejectionEvidence{
			Source: "verified_control_plane", Reason: "grsai_request_rejected", HTTPStatus: 400, RejectedAt: fact.StartedAt.Add(44 * time.Second),
			RequestIDHash: sha, ProviderRecordDigest: sha, NoChargeReceiptHash: sha, NoChargeEvidenceDigest: sha, ProjectIdentityHash: sha,
			KeyIdentityHash: sha, CorrelationDigest: sha, MatchingRequests: 1, Handoffs: 1,
			GRSaiVision: &aicapability.GRSaiVisionRejectionEvidence{LocalResponseAt: fact.StartedAt.Add(45 * time.Second), LocalTransportDigest: sha,
				CredentialReference: fact.CredentialReference, KeyScopedReceipt: true, TerminalZeroUsage: true},
		},
	}
	proof.Digest = aicapability.ProviderRejectionDigest(*proof)
	fact.ProviderRejectionProof = proof
	fact.Outcome, fact.FinishedAt, fact.EstimatedCostKnown = aicapability.InvocationFailed, proof.Evidence.RejectedAt, true
	fact.ErrorCategory, fact.ErrorCode = aicapability.ErrorProviderRejected, aicapability.ProviderRejectedUnbilledCode
	proof.Evidence.GRSaiVision.KeyScopedReceipt = false
	proof.Digest = aicapability.ProviderRejectionDigest(*proof)
	require.Error(t, recorder.ResolveDispatchedInvocation(ctx, fact))
	proof.Evidence.GRSaiVision.KeyScopedReceipt = true
	proof.Digest = aicapability.ProviderRejectionDigest(*proof)
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, fact))
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, fact))
	authorizer.err = orgresource.ErrForbidden // No browser authority is carried by the image worker.
	require.Error(t, repo.ConfirmProductImagePlanningRejectedSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, "other-task", fact.InvocationID))
	require.NoError(t, repo.ConfirmProductImagePlanningRejectedSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Reserved)
	require.Zero(t, bucket.Consumed)
	var hold modelTextRiskHoldRow
	require.NoError(t, db.Where("reservation_id = ?", view.ReservationID).Take(&hold).Error)
	require.NotNil(t, hold.ClosedAt)
	require.Zero(t, hold.PlatformMicropoints)
}

func testGRSaiPublicVisionUsesOriginalTaskSettlement(t *testing.T, db *gorm.DB, recorder *aistore.GormInvocationRecorder,
	repo *GormModelInvocationRepository, fact aicapability.InvocationRecord,
) {
	t.Helper()
	fact = estimatedModelInvocationFixture(t, db, fact, 86_400)
	fact.ProviderID, fact.ModelID = "grsai", aicapability.GRSaiProductVisionModel
	fact.PromptKey, fact.PromptVersion = aicapability.ProductImageEvidenceSchemaVersion, aicapability.GRSaiPublicProductImagePromptVersion
	fact.OfficialTariff.Model, fact.OfficialTariff.Channel = fact.ModelID, aicapability.GRSaiPublicProductImagePriceChannel
	fact.TextEstimate.AllocationVersion = aicapability.GRSaiPublicProductImageAllocationV1
	fact.TextEstimate.Capacity.Version = aicapability.GRSaiPublicProductImageAllocationV1
	fact.TextEstimate.Capacity.EstimatePolicy.Scope = aicapability.GRSaiPublicProductImageRiskScope
	ctx := t.Context()
	claim, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claim)

	reserve := func() error {
		return recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, fact.TextEstimate.ReservedInput+fact.TextEstimate.OutputLimit, fact.StartedAt)
	}
	require.ErrorIs(t, reserve(), orgresource.ErrOwnerNotReservable)
	policy := fact.TextEstimate.Capacity.EstimatePolicy
	require.NoError(t, db.Create(&modelTextRiskControlRow{
		ID: policy.Scope, Scope: policy.Scope, PolicyVersion: policy.Version, HoldMicropoints: policy.HoldMicropoints,
		PlatformLimit: 20_000_000, ScopeLimit: 20_000_000, WindowSeconds: 86_400, Enabled: true,
	}).Error)
	require.NoError(t, reserve())
	require.NoError(t, repo.AuthorizeEstimatedTextSend(ctx, fact))

	read := func(task string) (int64, error) {
		return repo.ReadProductImagePlanningSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID,
			task, fact.InvocationID, fact.InputHash, fact.OutputHash)
	}
	_, err = read(fact.BusinessTaskID)
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)

	fact.Outcome, fact.UsageKnown, fact.EstimatedCostKnown = aicapability.InvocationSucceeded, true, true
	fact.FinishedAt, fact.ProviderRequestID, fact.OutputHash = fact.StartedAt.Add(time.Second), "vendor-receipt", "output"
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 9, 2, 11
	fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 9, OutputText: 2}
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	settled, err := read(fact.BusinessTaskID)
	require.NoError(t, err)
	require.Equal(t, fact.TextEstimate.CustomerMicropoints, settled)
	_, err = read("another-task")
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
	var hold modelTextRiskHoldRow
	require.NoError(t, db.Take(&hold).Error)
	require.EqualValues(t, 1_000_000, hold.PlatformMicropoints)
	require.NotNil(t, hold.ClosedAt)
}

func bailianVisionUnbilledRejectionFixture(t *testing.T, db *gorm.DB, recorder *aistore.GormInvocationRecorder, repo *GormModelInvocationRepository, fact aicapability.InvocationRecord) aicapability.InvocationRecord {
	t.Helper()
	fact.InvocationID = "bailian-invocation"
	fact.ProviderID, fact.ModelID = "bailian", aicapability.BailianProductVisionModel
	fact.PromptKey, fact.PromptVersion = aicapability.ProductImageEvidenceSchemaVersion, aicapability.GRSaiPublicProductImagePromptVersion
	fact.MaximumPromptTokens, fact.MaximumCompletionTokens = 15990, 2048
	fact.CredentialReference, fact.ConfigurationVersion = "bailian-platform-credential", "published-platform-route"
	fact.OfficialTariff.Model = fact.ModelID
	fact.OfficialTariff.Channel = aicapability.BailianProductVisionChannel
	fact.OfficialTariff.Currency, fact.OfficialTariff.CNYMicrosPerCurrencyUnit = "CNY", 1_000_000
	fact.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000}
	fact.Currency, fact.PolicyVersion = "CNY", fact.OfficialTariff.PriceVersion
	ctx := t.Context()
	const funded = 2_000_000
	limits, err := NewGormMemberLimitRepository(db, TransactionConfig{})
	require.NoError(t, err)
	limits.now = repo.now
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{
		UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: fact.TenantID, MemberID: fact.MemberID,
		ActorID: "admin", OperationID: "bailian-limit", Target: funded, ExpectedVersion: 1,
	})
	require.NoError(t, err)
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", fact.TenantID).Update("available", funded).Error)
	claimed, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID,
		fact.MaximumPromptTokens+fact.MaximumCompletionTokens, fact.StartedAt))
	view, err := repo.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	require.EqualValues(t, 1_832_160, view.Quantity)
	fact, found, err := recorder.FindInvocation(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, fact.InputHash)
	require.NoError(t, err)
	require.True(t, found)

	sha := strings.Repeat("b", 64)
	proof := &aicapability.ProviderRejectionProof{
		Version: aicapability.BailianPublicVisionRejectionProofV1, BindingDigest: aicapability.InvocationBindingDigest(fact),
		DispatchFingerprint: view.DispatchFingerprint, ReservationID: view.ReservationID, ReservedMicropoints: view.Quantity,
		MemberMonth: view.MemberMonth, OperatorID: "operator", ApprovalEvidenceID: "approval",
		OperationKey: aicapability.ProviderRejectionOperationKey(fact.InvocationID), ObservedAt: fact.StartedAt.Add(5 * time.Minute),
		Evidence: aicapability.ProviderRejectionEvidence{
			Source: "verified_control_plane", Reason: "bailian_access_denied", HTTPStatus: 403, RejectedAt: fact.StartedAt.Add(time.Second),
			RequestIDHash: sha, ProviderRecordDigest: sha, NoChargeReceiptHash: sha, NoChargeEvidenceDigest: sha,
			ProjectIdentityHash: sha, KeyIdentityHash: sha, CorrelationDigest: sha, MatchingRequests: 1, Handoffs: 1,
			BailianVision: &aicapability.BailianVisionRejectionEvidence{
				LocalResponseAt: fact.StartedAt.Add(time.Second), LocalTransportDigest: sha, LocalRequestIDHash: sha,
				CredentialReference: fact.CredentialReference, KeyScopedReceipt: true, ModelScopedZeroUsage: true, ModelScopedZeroCharge: true,
			},
		},
	}
	fact.ProviderRejectionProof = proof
	fact.Outcome, fact.FinishedAt, fact.EstimatedCostKnown = aicapability.InvocationFailed, proof.Evidence.RejectedAt, true
	fact.ErrorCategory, fact.ErrorCode = aicapability.ErrorProviderRejected, aicapability.ProviderRejectedUnbilledCode
	proof.Digest = aicapability.ProviderRejectionDigest(*proof)
	return fact
}

func TestBailianVisionUnbilledRejectionSettlesOnlyItsFixedReservation(t *testing.T) {
	db, recorder, repo, _, seed := modelPointFixture(t, aicapability.OperationProductImagePlanning)
	fact := bailianVisionUnbilledRejectionFixture(t, db, recorder, repo, seed)
	ctx := t.Context()
	proof := fact.ProviderRejectionProof
	missing := *proof
	missing.Evidence.BailianVision = nil
	missing.Digest = aicapability.ProviderRejectionDigest(missing)
	proposed := fact
	proposed.ProviderRejectionProof = &missing
	require.Error(t, recorder.ResolveDispatchedInvocation(ctx, proposed), "an HTTP status and aggregate bill are insufficient")
	for _, mutate := range []func(*aicapability.BailianVisionRejectionEvidence){
		func(e *aicapability.BailianVisionRejectionEvidence) { e.LocalRequestIDHash = strings.Repeat("a", 64) },
		func(e *aicapability.BailianVisionRejectionEvidence) { e.CredentialReference = "other-key" },
		func(e *aicapability.BailianVisionRejectionEvidence) { e.ModelScopedZeroUsage = false },
		func(e *aicapability.BailianVisionRejectionEvidence) { e.ModelScopedZeroCharge = false },
	} {
		wrong := *proof
		evidence := *proof.Evidence.BailianVision
		mutate(&evidence)
		wrong.Evidence.BailianVision = &evidence
		wrong.Digest = aicapability.ProviderRejectionDigest(wrong)
		proposed := fact
		proposed.ProviderRejectionProof = &wrong
		require.Error(t, recorder.ResolveDispatchedInvocation(ctx, proposed))
	}
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, fact))
	require.NoError(t, recorder.ResolveDispatchedInvocation(ctx, fact))
	require.Error(t, repo.ConfirmProductImagePlanningRejectedSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, "other-task", fact.InvocationID))
	require.NoError(t, repo.ConfirmProductImagePlanningRejectedSettlement(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.BusinessTaskID, fact.InvocationID))
	require.Error(t, repo.ReleaseAIInvocationUsage(ctx, fact.TenantID, fact.InvocationID))
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Reserved)
	require.Zero(t, bucket.Consumed)
	var events []organizationResourceEventRow
	require.NoError(t, db.Where("reserved_delta < 0").Find(&events).Error)
	require.Len(t, events, 1)
	require.EqualValues(t, 1_832_160, -events[0].ReservedDelta)
}
