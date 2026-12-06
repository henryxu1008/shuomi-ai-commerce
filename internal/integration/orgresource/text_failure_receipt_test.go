package orgresourceadapter

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

func TestTextFailurePointReceiptVerifiesOriginalFinalization(t *testing.T) {
	for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision} {
		t.Run(string(op), func(t *testing.T) {
			ctx := context.Background()
			db, recorder, repo, _, fact := modelPointFixture(t, op)
			require.NoError(t, recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 20, fact.StartedAt))
			_, err := repo.ReadTextFailurePointReceipt(ctx, fact)
			require.ErrorIs(t, err, orgresource.ErrOwnerNotTerminal)
			fact.Outcome = aicapability.InvocationUsageObservedFailed
			fact.ErrorCategory = aicapability.ErrorStructuredOutputInvalid
			fact.ErrorCode = aicapability.TextOutputEmptyCode
			fact.FinishedAt = fact.StartedAt.Add(time.Second)
			fact.UsageKnown = true
			fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 6, 5, 11
			fact.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: fact.OfficialTariff.UsageVersion, Complete: true, InputText: 6, OutputText: 5}
			require.NoError(t, recorder.RecordInvocation(ctx, fact))
			want, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
			require.NoError(t, err)
			for range 2 {
				got, err := repo.ReadTextFailurePointReceipt(ctx, fact)
				require.NoError(t, err)
				require.EqualValues(t, orgresource.ReservationCommitted, got.State)
				require.Equal(t, want, got.Micropoints)
			}
			wrongMember := fact
			wrongMember.MemberID = "other"
			_, err = repo.ReadTextFailurePointReceipt(ctx, wrongMember)
			require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.Equal(t, want, bucket.Consumed)
			require.NoError(t, db.Model(&organizationResourceOperationRow{}).Where("operation_id = ?", modelPointKey("finalize", fact.InvocationID)).Update("state", "processing").Error)
			_, err = repo.ReadTextFailurePointReceipt(ctx, fact)
			require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
		})
	}
}

func TestTextFailurePointReceiptRequiresVerifiedNoDispatchRelease(t *testing.T) {
	ctx := context.Background()
	db, recorder, repo, _, fact := modelPointFixture(t, aicapability.OperationAIWorkbenchChatPlan)
	fact.Outcome = aicapability.InvocationFailed
	fact.ErrorCode = "reservation_failed_before_dispatch"
	fact.ErrorCategory = aicapability.ErrorMemberPointLimit
	fact.FinishedAt = fact.StartedAt.Add(time.Second)
	fact.UsageKnown = true
	require.NoError(t, recorder.RecordInvocation(ctx, fact))
	read, err := recorder.ReadModelInvocation(ctx, fact.TenantID, fact.InvocationID)
	require.NoError(t, err)
	require.True(t, read.NotSent())
	require.Equal(t, aicapability.ErrorMemberPointLimit, read.ErrorCategory)
	got, err := repo.ReadTextFailurePointReceipt(ctx, fact)
	require.NoError(t, err)
	require.EqualValues(t, orgresource.ReservationReleased, got.State)
	require.Zero(t, got.Micropoints)
	require.NoError(t, db.Model(&organizationResourceOperationRow{}).Where("operation_id = ?", modelPointKey("finalize", fact.InvocationID)).Update("state", "processing").Error)
	_, err = repo.ReadTextFailurePointReceipt(ctx, fact)
	require.ErrorIs(t, err, orgresource.ErrInvalidOwnerProof)
}
