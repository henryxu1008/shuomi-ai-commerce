package orgresourceadapter

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

func TestEstimatedTextPostgresSerializesHoldsAndRetainsUnknown(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	db, recorder, repo, auth, template := modelPointFixtureWithDatabases(t, resource, native, now, aicapability.OperationProductContentDecision)
	repo.now = time.Now
	first := estimatedModelInvocationFixture(t, db, template, 1)
	second := first
	second.InvocationID, second.InputHash = "competing-invocation", "competing-input"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, fact := range []aicapability.InvocationRecord{first, second} {
		acquired, err := recorder.ClaimInvocation(ctx, fact)
		require.NoError(t, err)
		require.True(t, acquired)
	}
	type reservation struct {
		fact aicapability.InvocationRecord
		err  error
	}
	begin := make(chan struct{})
	results := make(chan reservation, 2)
	for _, fact := range []aicapability.InvocationRecord{first, second} {
		go func() {
			<-begin
			err := recorder.ReserveAIInvocationUsage(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, 10, fact.StartedAt)
			results <- reservation{fact, err}
		}()
	}
	close(begin)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, orgresource.ErrOwnerNotReservable)
	require.NoError(t, repo.AuthorizeEstimatedTextSend(ctx, winner.fact))
	auth.err = orgresource.ErrForbidden
	require.ErrorIs(t, repo.AuthorizeEstimatedTextSend(ctx, winner.fact), orgresource.ErrForbidden)
	auth.err = nil

	// Give the configured window time to elapse. The first invocation still
	// has no terminal usage; the next claim cannot inherit or erase its hold.
	time.Sleep(1100 * time.Millisecond)
	completed, err := repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Zero(t, completed)
	require.ErrorIs(t, recorder.ReserveAIInvocationUsage(ctx, loser.fact.TenantID, loser.fact.MemberID, loser.fact.InvocationID, 10, loser.fact.StartedAt), orgresource.ErrOwnerNotReservable)
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 10_000_000, bucket.Reserved)
	require.Zero(t, bucket.Consumed)

	final := winner.fact
	final.Outcome, final.UsageKnown, final.FinishedAt = aicapability.InvocationUsageObservedFailed, true, time.Now().UTC().Truncate(time.Microsecond)
	final.ErrorCode, final.ErrorCategory = aicapability.TextEstimatedUsageExceededCode, aicapability.ErrorStructuredOutputInvalid
	final.PromptTokens, final.CompletionTokens, final.TotalTokens = 9, 3, 12
	final.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 9, OutputText: 3}
	recorder.SetUsageSettler(rejectionSettlementFailure{GormModelInvocationRepository: repo})
	require.Error(t, recorder.RecordInvocation(ctx, final))
	durable, err := recorder.ReadModelInvocation(ctx, final.TenantID, final.InvocationID)
	require.NoError(t, err)
	require.True(t, durable.UsageKnown)
	require.Equal(t, 12, durable.TotalTokens)
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 10_000_000, bucket.Reserved)

	recorder.SetUsageSettler(repo)
	// Make the existing recovery check due after the fixture's simulated
	// acknowledgement failure without changing the original proof.
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).
		Where("owner_attempt_id = ?", final.InvocationID).Update("next_check_at", time.Now().Add(-time.Second)).Error)
	completed, err = repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, completed)
	require.NoError(t, recorder.RecordInvocation(ctx, final))
	require.NoError(t, db.Take(&bucket).Error)
	require.Zero(t, bucket.Reserved)
	require.EqualValues(t, 10_000_000, bucket.Consumed)
	var risk modelTextRiskHoldRow
	require.NoError(t, db.Take(&risk).Error)
	require.EqualValues(t, 2_000_000, risk.PlatformMicropoints)
	var control modelTextRiskControlRow
	require.NoError(t, db.Take(&control).Error)
	require.True(t, control.Tripped, "a confirmed wire cap anomaly stops admission even within the reserved deviation")
	require.ErrorIs(t, recorder.ReserveAIInvocationUsage(ctx, loser.fact.TenantID, loser.fact.MemberID, loser.fact.InvocationID, 10, loser.fact.StartedAt), orgresource.ErrOwnerNotReservable)
}
