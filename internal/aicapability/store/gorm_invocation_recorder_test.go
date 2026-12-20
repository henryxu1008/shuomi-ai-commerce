package store

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

var sqliteSequence atomic.Uint64

func TestTerminalConnectionIsScopedToOriginalInvocationAndPool(t *testing.T) {
	db, separate := newInvocationLedgerDB(t), newInvocationLedgerDB(t)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	recorder := NewGormInvocationRecorder(db)
	request, cancel := context.WithCancel(context.Background())
	defer cancel()
	reserved, release, err := recorder.ReserveInvocationTerminal(request, "org", "call")
	require.NoError(t, err)
	defer release()
	cancel()
	ctx, done := context.WithTimeout(context.WithoutCancel(reserved), time.Second)
	defer done()
	require.Same(t, db, recorder.InvocationTerminalDB(ctx, "different", "call", db))
	require.Same(t, db, recorder.InvocationTerminalDB(ctx, "org", "different", db))
	require.Same(t, db, NewGormInvocationRecorder(db).InvocationTerminalDB(ctx, "org", "call", db))
	require.Same(t, separate, recorder.InvocationTerminalDB(ctx, "org", "call", separate))
	require.NoError(t, recorder.InvocationTerminalDB(ctx, "org", "call", db).Exec("SELECT 1").Error)
	require.Equal(t, 1, pool.Stats().InUse)
	release()
	require.Zero(t, pool.Stats().InUse)
}

func TestInvocationClaimGrantsOnlyOneDispatch(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	record := aicapability.InvocationRecord{InvocationID: "agent-run:step:1", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "agent-run", InputHash: "input", StartedAt: time.Now().UTC(), Outcome: aicapability.InvocationDispatched, Operation: aicapability.OperationProductAgentDecision}
	var winners atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acquired, err := recorder.ClaimInvocation(context.Background(), record)
			if err != nil {
				t.Error(err)
			}
			if acquired {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()
	require.EqualValues(t, 1, winners.Load())
	changed := record
	changed.InputHash = "different"
	acquired, err := recorder.ClaimInvocation(context.Background(), changed)
	require.Error(t, err)
	require.False(t, acquired)
	changed = record
	changed.TenantID = "other"
	acquired, err = recorder.ClaimInvocation(context.Background(), changed)
	require.Error(t, err)
	require.False(t, acquired)
	terminal := record
	terminal.Outcome = aicapability.InvocationSucceeded
	terminal.FinishedAt = time.Now().UTC()
	terminal.UsageKnown = true
	terminal.PromptTokens = 3
	terminal.CompletionTokens = 2
	terminal.TotalTokens = 5
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	acquired, err = recorder.ClaimInvocation(context.Background(), record)
	require.NoError(t, err)
	require.False(t, acquired)
}

func TestDispatchedDiagnosticKeepsUnknownReservationAndDispatchIdentity(t *testing.T) {
	recorder := NewGormInvocationRecorder(newInvocationLedgerDB(t))
	settler := &recordingInvocationUsageSettler{}
	recorder.SetUsageSettler(settler)
	record := aicapability.InvocationRecord{InvocationID: "diagnosed-unknown", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", StartedAt: time.Now().UTC(), Outcome: aicapability.InvocationDispatched, Operation: aicapability.OperationProductAgentDecision}
	won, err := recorder.ClaimInvocation(context.Background(), record)
	require.NoError(t, err)
	require.True(t, won)
	record.ErrorCode = "provider_http_429"
	require.NoError(t, recorder.RecordInvocation(context.Background(), record))
	found, ok, err := recorder.FindInvocation(context.Background(), record.TenantID, record.MemberID, record.InvocationID, record.InputHash)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationDispatched, found.Outcome)
	require.Equal(t, "provider_http_429", found.ErrorCode)
	require.False(t, found.UsageKnown)
	require.True(t, found.FinishedAt.IsZero())
	require.Zero(t, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
	won, err = recorder.ClaimInvocation(context.Background(), record)
	require.NoError(t, err)
	require.False(t, won)
}

func TestAgentObservedInvalidOutputSettlesCurrentUsage(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	settler := &recordingInvocationUsageSettler{}
	recorder.SetUsageSettler(settler)
	record := aicapability.InvocationRecord{InvocationID: "agent-invalid", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", StartedAt: time.Now().UTC(), Outcome: aicapability.InvocationDispatched, Operation: aicapability.OperationProductAgentDecision}
	acquired, err := recorder.ClaimInvocation(context.Background(), record)
	require.NoError(t, err)
	require.True(t, acquired)
	record.Outcome = aicapability.InvocationUsageObservedFailed
	record.FinishedAt = time.Now().UTC()
	record.UsageKnown = true
	record.PromptTokens = 3
	record.CompletionTokens = 2
	record.TotalTokens = 5
	record.ErrorCode = "invalid_agent_output"
	require.NoError(t, recorder.RecordInvocation(context.Background(), record))
	require.Equal(t, 1, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
}

func TestGormInvocationRecorderRoundTripSafeNormalizedMetadata(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	startedAt := time.Date(2026, 8, 6, 14, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	finishedAt := startedAt.Add(1500 * time.Millisecond)

	err := recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: " invocation-1 ", ParentInvocationID: " parent-1 ", AgentRunID: " run-1 ", TenantID: " tenant-1 ", UserID: " user-1 ", MemberID: " member-1 ", BusinessTaskID: " task-1 ", TraceID: " trace-1 ",
		Capability: " product.image.scene ", Operation: " product_image_generate ", RouteMode: " active ", RouteOutcome: " routed ", ProviderID: " openai ", ModelID: " gpt-image-1 ", RequestedRoutingKey: " request-key ", RoutingKey: " route-key ", CredentialReference: " credential-ref ",
		PolicyVersion: " policy-v1 ", ConfigurationVersion: " config-v1 ", PromptKey: " prompt-key ", PromptVersion: " prompt-v1 ", PromptScope: " tenant ", PromptHash: " prompt-hash ",
		StartedAt: startedAt, FinishedAt: finishedAt, Attempt: 2, FallbackIndex: 1, PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, ImageCount: 2, EstimatedCostMicros: 400, Currency: " usd ",
		Outcome: " succeeded ", ErrorCategory: " ", RouteErrorCategory: " policy_denied ", ErrorCode: " ", ProviderRequestID: " request-1 ", UpstreamJobID: " job-1 ", InputHash: " input-hash ", OutputHash: " output-hash ", CacheStatus: aicapability.CacheStatusHit,
	})
	require.NoError(t, err)

	var row invocationRow
	require.NoError(t, db.Where("invocation_id = ?", "invocation-1").First(&row).Error)
	require.Equal(t, "tenant-1", row.TenantID)
	require.Equal(t, "member-1", row.MemberID)
	require.Equal(t, "product.image.scene", row.Capability)
	require.Equal(t, "active", row.RouteMode)
	require.Equal(t, "usd", row.Currency)
	require.Equal(t, "policy_denied", row.RouteErrorCategory)
	require.Equal(t, int64(1500), row.LatencyMilliseconds)
	require.Equal(t, time.UTC, row.StartedAt.Location())
	require.Equal(t, time.UTC, row.FinishedAt.Location())
	require.Equal(t, startedAt.UTC(), row.StartedAt)
	require.Equal(t, finishedAt.UTC(), row.FinishedAt)
	require.Equal(t, "request-1", row.ProviderRequestID)
	require.Equal(t, "job-1", row.UpstreamJobID)
	require.Equal(t, "hit", row.CacheStatus)
}

func TestInvocationLedgerHasNoSensitivePayloadColumns(t *testing.T) {
	db := newInvocationLedgerDB(t)
	columns, err := db.Migrator().ColumnTypes(&invocationRow{})
	require.NoError(t, err)
	present := make(map[string]bool, len(columns))
	for _, column := range columns {
		present[column.Name()] = true
	}
	for _, banned := range []string{"api_key", "prompt", "raw_prompt", "response", "raw_response", "image_bytes", "cookie", "authorization"} {
		require.Falsef(t, present[banned], "sensitive column %q must not exist", banned)
	}
}

func TestGormInvocationRecorderDefaultsBlankCacheStatusToNotApplicable(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	require.NoError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{InvocationID: "invocation-default-cache"}))

	var row invocationRow
	require.NoError(t, db.Where("invocation_id = ?", "invocation-default-cache").First(&row).Error)
	require.Equal(t, "not_applicable", row.CacheStatus)
}

func TestGormInvocationRecorderDurableDispatchBoundaryIsUpdatedByFinalFact(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	started := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	record := aicapability.InvocationRecord{InvocationID: "invocation-dispatch", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-1", StartedAt: started, Outcome: aicapability.InvocationDispatched}
	require.NoError(t, recorder.RecordInvocation(context.Background(), record))
	found, ok, err := recorder.FindInvocation(context.Background(), "tenant-1", "member-1", "invocation-dispatch", "input-1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationDispatched, found.Outcome)

	record.FinishedAt = started.Add(time.Second)
	record.Outcome = aicapability.InvocationSucceeded
	require.NoError(t, recorder.RecordInvocation(context.Background(), record))
	found, ok, err = recorder.FindInvocation(context.Background(), "tenant-1", "member-1", "invocation-dispatch", "input-1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationSucceeded, found.Outcome)
}

func TestGormInvocationRecorderRetainsReservationForUnknownUsageSuccess(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)

	require.NoError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-unknown-usage",
		TenantID:     "tenant-1",
		UserID:       "user-1",
		MemberID:     "member-1",
		Outcome:      aicapability.InvocationSucceeded,
		UsageKnown:   false,
	}))
	require.Zero(t, settler.releaseCalls)
	require.Zero(t, settler.settleCalls)
}

func TestGormInvocationRecorderRecoversDispatchedFailureWithoutRedispatch(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	started := time.Date(2026, 9, 21, 3, 0, 0, 0, time.UTC)
	require.NoError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-recover-failed", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-1", StartedAt: started, Outcome: aicapability.InvocationDispatched,
	}))
	require.NoError(t, recorder.ResolveDispatchedInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-recover-failed", TenantID: "tenant-1", MemberID: "member-1", InputHash: "input-1", FinishedAt: started.Add(time.Minute), Outcome: aicapability.InvocationFailed,
	}))
	found, ok, err := recorder.FindInvocation(context.Background(), "tenant-1", "member-1", "invocation-recover-failed", "input-1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationFailed, found.Outcome)
	require.Equal(t, 1, settler.releaseCalls)
	require.Zero(t, settler.settleCalls)
}

func TestGormInvocationRecorderRecoversDispatchedSuccessOnlyWithObservedUsage(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	started := time.Date(2026, 9, 21, 4, 0, 0, 0, time.UTC)
	require.NoError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-recover-success", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-2", StartedAt: started, Outcome: aicapability.InvocationDispatched,
	}))
	require.ErrorContains(t, recorder.ResolveDispatchedInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-recover-success", TenantID: "tenant-1", MemberID: "member-1", InputHash: "input-2", FinishedAt: started.Add(time.Minute), Outcome: aicapability.InvocationSucceeded,
	}), "observed token usage")
	require.NoError(t, recorder.ResolveDispatchedInvocation(context.Background(), aicapability.InvocationRecord{
		InvocationID: "invocation-recover-success", TenantID: "tenant-1", MemberID: "member-1", InputHash: "input-2", FinishedAt: started.Add(time.Minute), Outcome: aicapability.InvocationSucceeded,
		PromptTokens: 7, CompletionTokens: 5, TotalTokens: 12, UsageKnown: true,
	}))
	require.Equal(t, 1, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
}

func TestGormInvocationRecorderObservedFailedNativeOutputSettlesAndReplaysWithoutRelease(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	started := time.Date(2026, 9, 21, 5, 0, 0, 0, time.UTC)
	base := aicapability.InvocationRecord{InvocationID: "review-observed-failed", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-3", Operation: aicapability.OperationProductAgentDecision, StartedAt: started, Outcome: aicapability.InvocationDispatched}
	require.NoError(t, recorder.RecordInvocation(context.Background(), base))
	terminal := base
	terminal.FinishedAt = started.Add(time.Minute)
	terminal.Outcome = aicapability.InvocationUsageObservedFailed
	terminal.UsageKnown = true
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 7, 5, 12
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	require.Equal(t, 1, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	require.Equal(t, 2, settler.settleCalls, "commercial owner makes same-fact settlement idempotent")
	require.Zero(t, settler.releaseCalls)
	changedUsage := terminal
	changedUsage.PromptTokens, changedUsage.TotalTokens = 8, 13
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), changedUsage), "identity conflict")
	changedMetadata := terminal
	changedMetadata.ErrorCode = "different_review_failure"
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), changedMetadata), "identity conflict")
	found, ok, err := recorder.FindInvocation(context.Background(), "tenant-1", "member-1", "review-observed-failed", "input-3")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationUsageObservedFailed, found.Outcome)
	require.Equal(t, 12, found.TotalTokens)
	require.Empty(t, found.ErrorCode)
	require.Equal(t, 2, settler.settleCalls, "conflicting replay must not reach commercial owner")
	terminal.Outcome = aicapability.InvocationSucceeded
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), terminal), "outcome conflict")
}

func TestGormInvocationRecoveryRequiresObservedNativeOutputUsageForFailedOutput(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	started := time.Date(2026, 9, 21, 6, 0, 0, 0, time.UTC)
	base := aicapability.InvocationRecord{InvocationID: "review-recover-invalid", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-4", Operation: aicapability.OperationProductAgentDecision, StartedAt: started, Outcome: aicapability.InvocationDispatched}
	require.NoError(t, recorder.RecordInvocation(context.Background(), base))
	terminal := aicapability.InvocationRecord{InvocationID: base.InvocationID, TenantID: base.TenantID, MemberID: base.MemberID, InputHash: base.InputHash, FinishedAt: started.Add(time.Minute), Outcome: aicapability.InvocationUsageObservedFailed}
	require.ErrorContains(t, recorder.ResolveDispatchedInvocation(context.Background(), terminal), "observed token usage")
	terminal.UsageKnown = true
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 7, 5, 12
	require.NoError(t, recorder.ResolveDispatchedInvocation(context.Background(), terminal))
	require.Equal(t, 1, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
	require.NoError(t, recorder.ResolveDispatchedInvocation(context.Background(), terminal))
	require.Equal(t, 2, settler.settleCalls)
	terminal.Outcome = aicapability.InvocationFailed
	require.ErrorContains(t, recorder.ResolveDispatchedInvocation(context.Background(), terminal), "outcome conflict")
}

func TestObservedFailedNativeOutputSettlementFailureKeepsDurableTerminalForRetry(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{settleErr: errors.New("commercial database unavailable")}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	started := time.Date(2026, 9, 21, 7, 0, 0, 0, time.UTC)
	record := aicapability.InvocationRecord{InvocationID: "review-settle-retry", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-5", Operation: aicapability.OperationProductAgentDecision, StartedAt: started, Outcome: aicapability.InvocationDispatched}
	require.NoError(t, recorder.RecordInvocation(context.Background(), record))
	record.Outcome = aicapability.InvocationUsageObservedFailed
	record.FinishedAt = started.Add(time.Minute)
	record.UsageKnown = true
	record.PromptTokens, record.CompletionTokens, record.TotalTokens = 7, 5, 12
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), record), "commercial database unavailable")
	found, ok, err := recorder.FindInvocation(context.Background(), "tenant-1", "member-1", record.InvocationID, record.InputHash)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, aicapability.InvocationUsageObservedFailed, found.Outcome)
	require.Zero(t, settler.releaseCalls)
	settler.settleErr = nil
	require.NoError(t, recorder.RecordInvocation(context.Background(), found))
	require.Equal(t, 2, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
}

func TestObservedFailedNativeOutputRequiresExistingDispatchedNativeOutput(t *testing.T) {
	db := newInvocationLedgerDB(t)
	settler := &recordingInvocationUsageSettler{}
	recorder := NewGormInvocationRecorder(db)
	recorder.SetUsageSettler(settler)
	terminal := aicapability.InvocationRecord{InvocationID: "unreserved-invalid-review", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", Operation: aicapability.OperationProductAgentDecision, InputHash: "input-6", Outcome: aicapability.InvocationUsageObservedFailed, FinishedAt: time.Now().UTC(), UsageKnown: true, PromptTokens: 7, CompletionTokens: 5, TotalTokens: 12}
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), terminal), "durable dispatched")
	require.Zero(t, settler.settleCalls)
	var count int64
	require.NoError(t, db.Model(&invocationRow{}).Where("invocation_id = ?", terminal.InvocationID).Count(&count).Error)
	require.Zero(t, count)
	terminal.Outcome = aicapability.InvocationDispatched
	terminal.Operation = aicapability.Operation("productimage_scene_generate")
	terminal.FinishedAt = time.Time{}
	terminal.UsageKnown = false
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 0, 0, 0
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	terminal.Outcome = aicapability.InvocationUsageObservedFailed
	terminal.FinishedAt = time.Now().UTC()
	terminal.UsageKnown = true
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 7, 5, 12
	terminal.Operation = aicapability.OperationProductAgentDecision
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), terminal), "identity conflict")
	require.Zero(t, settler.settleCalls)
}

func TestObservedFailedNativeOutputRecoveryPreservesDispatchedProvenance(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	started := time.Date(2026, 9, 21, 8, 0, 0, 0, time.UTC)
	base := aicapability.InvocationRecord{
		InvocationID: "review-preserve-provenance", TenantID: "tenant-1", UserID: "user-1", MemberID: "member-1", InputHash: "input-7", Operation: aicapability.OperationProductAgentDecision,
		AgentRunID: "run-1", BusinessTaskID: "receipt-1", StartedAt: started, Outcome: aicapability.InvocationDispatched,
		ProviderID: "provider-a", ModelID: "review-model-a", RoutingKey: "route-a", CredentialReference: "credential-ref-a", ConfigurationVersion: "config-a", PromptKey: "product-image-review", RouteOutcome: aicapability.RouteOutcomeActive,
	}
	require.NoError(t, recorder.RecordInvocation(context.Background(), base))
	terminal := aicapability.InvocationRecord{InvocationID: base.InvocationID, TenantID: base.TenantID, MemberID: base.MemberID, InputHash: base.InputHash, FinishedAt: started.Add(time.Minute), Outcome: aicapability.InvocationUsageObservedFailed, UsageKnown: true, PromptTokens: 7, CompletionTokens: 5, TotalTokens: 12, ErrorCode: "invalid_review_output"}
	require.NoError(t, recorder.ResolveDispatchedInvocation(context.Background(), terminal))
	found, ok, err := recorder.FindInvocation(context.Background(), base.TenantID, base.MemberID, base.InvocationID, base.InputHash)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, base.RoutingKey, found.RoutingKey)
	require.Equal(t, base.CredentialReference, found.CredentialReference)
	require.Equal(t, base.ConfigurationVersion, found.ConfigurationVersion)
	require.Equal(t, base.PromptKey, found.PromptKey)
	require.Equal(t, base.RouteOutcome, found.RouteOutcome)
	require.Equal(t, "invalid_review_output", found.ErrorCode)
}

type recordingInvocationUsageSettler struct {
	releaseCalls int
	settleCalls  int
	settleErr    error
}

func (s *recordingInvocationUsageSettler) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.settleCalls++
	return s.settleErr
}

func (s *recordingInvocationUsageSettler) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	return nil
}

func (s *recordingInvocationUsageSettler) ReleaseAIInvocationUsage(context.Context, string, string) error {
	s.releaseCalls++
	return nil
}

func TestGormInvocationRecorderRejectsMissingDatabaseBlankIDAndNegativeCounters(t *testing.T) {
	require.EqualError(t, AutoMigrateInvocationLedger(nil), "ai invocation ledger database is nil")
	require.EqualError(t, (*GormInvocationRecorder)(nil).RecordInvocation(context.Background(), aicapability.InvocationRecord{InvocationID: "x"}), "ai invocation recorder database is nil")

	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	require.EqualError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{}), "invocation_id is required")
	require.EqualError(t, recorder.RecordInvocation(context.Background(), aicapability.InvocationRecord{InvocationID: "x", PromptTokens: -1}), "invocation usage and cost counters must not be negative")
}

func newInvocationLedgerDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:ai-invocation-ledger-%d?mode=memory&cache=shared", sqliteSequence.Add(1))
	db, err := gorm.Open(sqlite.Dialector{DriverName: "sqlite", DSN: dsn}, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, AutoMigrateInvocationLedger(db))
	return db
}

// Synthetic rows belong only to this test's isolated SQLite database.
func TestRetiredModelReviewFactsCannotEnterCurrentRecovery(t *testing.T) {
	mutations := map[string]func(*invocationRow){
		"score":      func(r *invocationRow) { r.ReviewScore = 0.5 },
		"human":      func(r *invocationRow) { r.ReviewNeedsHuman = true },
		"reasons":    func(r *invocationRow) { r.ReviewReasonsJSON = "[]" },
		"operation":  func(r *invocationRow) { r.Operation = "productimage_review" },
		"capability": func(r *invocationRow) { r.Capability = "productimage.scene_generation" },
	}
	terminalMutations := make(map[string]func(*invocationRow))
	for name, mutate := range mutations {
		m := mutate
		terminalMutations[name+"/terminal"] = func(r *invocationRow) {
			m(r)
			r.Outcome = string(aicapability.InvocationSucceeded)
			r.FinishedAt = r.StartedAt.Add(time.Second)
			r.UsageKnown = true
			r.PromptTokens, r.CompletionTokens, r.TotalTokens = 7, 5, 12
		}
	}
	for name, mutate := range terminalMutations {
		mutations[name] = mutate
	}

	for name, mutate := range mutations {
		for _, entry := range []string{"find", "read_model", "record", "record_dispatched", "resolve", "claim"} {
			t.Run(name+"/"+entry, func(t *testing.T) {
				db := newInvocationLedgerDB(t)
				settler := &recordingInvocationUsageSettler{}
				recorder := NewGormInvocationRecorder(db)
				recorder.SetUsageSettler(settler)
				start := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
				fact := aicapability.InvocationRecord{InvocationID: "fixture-retired", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Operation: aicapability.OperationProductAgentDecision, Outcome: aicapability.InvocationDispatched, StartedAt: start, MaximumPromptTokens: 10, MaximumCompletionTokens: 10, OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "fixture", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "fixture-model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}}, ModelID: "fixture-model", Currency: "CNY"}
				row := invocationRowFromRecord(fact)
				mutate(&row)
				require.NoError(t, db.Create(&row).Error)
				var before invocationRow
				require.NoError(t, db.Take(&before).Error)
				terminal := fact
				terminal.Outcome, terminal.UsageKnown, terminal.FinishedAt = aicapability.InvocationSucceeded, true, start.Add(time.Second)
				terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 7, 5, 12
				var err error
				switch entry {
				case "find":
					_, _, err = recorder.FindInvocation(context.Background(), "org", "member", fact.InvocationID, "input")
				case "read_model":
					_, err = recorder.ReadModelInvocation(context.Background(), "org", fact.InvocationID)
				case "record":
					err = recorder.RecordInvocation(context.Background(), terminal)
				case "record_dispatched":
					err = recorder.RecordInvocation(context.Background(), fact)
				case "resolve":
					err = recorder.ResolveDispatchedInvocation(context.Background(), terminal)
				case "claim":
					_, err = recorder.ClaimInvocation(context.Background(), fact)
				}
				require.Error(t, err)
				var after invocationRow
				require.NoError(t, db.Take(&after).Error)
				require.Equal(t, before, after, "retired raw fact must not be overwritten or normalized")
				require.Zero(t, settler.settleCalls)
				require.Zero(t, settler.releaseCalls)
			})
		}
	}
}

func TestRetiredModelReviewIdentityCannotCreateCurrentFact(t *testing.T) {
	for _, identity := range []struct {
		capability aicapability.Capability
		operation  aicapability.Operation
	}{{"productimage.scene_generation", aicapability.OperationProductAgentDecision}, {aicapability.CapabilityProductEnrichText, "productimage_review"}} {
		db := newInvocationLedgerDB(t)
		settler := &recordingInvocationUsageSettler{}
		recorder := NewGormInvocationRecorder(db)
		recorder.SetUsageSettler(settler)
		fact := aicapability.InvocationRecord{InvocationID: "retired-new", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Capability: identity.capability, Operation: identity.operation, Outcome: aicapability.InvocationDispatched, StartedAt: time.Now().UTC()}
		require.Error(t, recorder.RecordInvocation(context.Background(), fact))
		_, err := recorder.ClaimInvocation(context.Background(), fact)
		require.Error(t, err)
		var count int64
		require.NoError(t, db.Model(&invocationRow{}).Count(&count).Error)
		require.Zero(t, count)
		require.Zero(t, settler.settleCalls)
		require.Zero(t, settler.releaseCalls)
	}
}

func TestRetiredModelReviewCASWinnerCannotBeSettled(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	settler := &recordingInvocationUsageSettler{}
	recorder.SetUsageSettler(settler)
	start := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	fact := aicapability.InvocationRecord{InvocationID: "fixture-winner", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Operation: aicapability.OperationProductAgentDecision, Outcome: aicapability.InvocationDispatched, StartedAt: start}
	require.NoError(t, recorder.RecordInvocation(context.Background(), fact))
	injected := false
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("fixture:retired-winner", func(tx *gorm.DB) {
		if injected {
			return
		}
		injected = true
		tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE ai_invocations SET review_score = ?, outcome = ? WHERE invocation_id = ?", 0.5, string(aicapability.InvocationSucceeded), fact.InvocationID)
	}))
	fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationSucceeded, true, start.Add(time.Second)
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 7, 5, 12
	require.ErrorContains(t, recorder.RecordInvocation(context.Background(), fact), "retired model review fact")
	require.True(t, injected)
	var raw invocationRow
	require.NoError(t, db.Take(&raw).Error)
	require.Equal(t, 0.5, raw.ReviewScore)
	require.Equal(t, string(aicapability.InvocationSucceeded), raw.Outcome)
	require.Zero(t, settler.settleCalls)
	require.Zero(t, settler.releaseCalls)
}

func TestOwnedInvocationReplaysOriginalUsageWithoutCommercialSettlement(t *testing.T) {
	t.Run("text", func(t *testing.T) { checkOwnedReplay(t, false) })
	t.Run("intake", func(t *testing.T) { checkOwnedReplay(t, true) })
}
func checkOwnedReplay(t *testing.T, proposal bool) {
	ctx := context.Background()
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	settler := &recordingInvocationUsageSettler{settleErr: fmt.Errorf("commercial path must not run")}
	recorder.SetUsageSettler(settler)
	started := time.Now().UTC().Truncate(time.Microsecond)
	fact := aicapability.InvocationRecord{
		InvocationID: "owned-invocation", TenantID: "org", UserID: "actor", MemberID: "member", InputHash: "original",
		StartedAt: started, Operation: aicapability.OperationAIWorkbenchChatPlan, Capability: aicapability.CapabilityAIWorkbenchChatPlanning,
		ProviderID: "openai", ModelID: "gpt-5.4-mini-2026-03-17", BillingMode: aicapability.ModelUsageOnly,
		RoutingKey: "um-fixture", PolicyVersion: "openai-text-v1", ConfigurationVersion: "fixture-route", CredentialReference: "fixture-key-version",
		MaximumPromptTokens: 100, MaximumCompletionTokens: 100, Outcome: aicapability.InvocationDispatched,
	}
	if proposal {
		wrong := fact
		wrong.PromptVersion = aicapability.IntakeProposalPrompt
		wrong.PromptKey = aicapability.IntakeProposalOutput
		_, e := recorder.ClaimInvocation(ctx, wrong)
		require.Error(t, e)
		fact.AgentRunID = "intake-run"
		fact.Capability = aicapability.CapabilityProductEnrichText
		fact.Operation = aicapability.OperationOwnProductIntake
		_, e = recorder.ClaimInvocation(ctx, fact)
		require.Error(t, e)
		fact.PromptVersion = aicapability.IntakeProposalPrompt
		fact.PromptKey = aicapability.IntakeProposalOutput

	}
	acquired, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, acquired)

	// Read the same fact after rebuilding the runtime. A missing reply remains
	// unresolved and reading it cannot write to either owner.
	reader := NewGormInvocationRecorder(db)
	reader.SetUsageSettler(settler)
	original, found, err := reader.FindInvocation(ctx, "org", "member", fact.InvocationID, fact.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, aicapability.InvocationDispatched, original.Outcome)
	require.False(t, original.UsageKnown)
	require.Equal(t, aicapability.ModelUsageOnly, original.BillingMode)
	acquired, err = reader.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.False(t, acquired)

	terminal := original
	terminal.Outcome, terminal.FinishedAt = aicapability.InvocationSucceeded, started.Add(time.Second)
	terminal.OutputHash, terminal.UsageKnown = "safe-result-digest", true
	terminal.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true}
	tampered := terminal
	tampered.BillingMode = ""
	require.Error(t, reader.RecordInvocation(ctx, tampered))
	require.NoError(t, reader.ResolveDispatchedInvocation(ctx, terminal))
	require.NoError(t, reader.ResolveDispatchedInvocation(ctx, terminal))
	tampered = terminal
	tampered.OutputHash = "different"
	require.Error(t, reader.ResolveDispatchedInvocation(ctx, tampered))
	require.Zero(t, settler.releaseCalls)
	require.Zero(t, settler.settleCalls)

	facts, err := reader.ListOwnedModelUsage(ctx, "org", "actor", "member", time.Time{}, "", 30)
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.True(t, facts[0].UsageKnown)
	require.Zero(t, facts[0].TotalTokens)
	require.False(t, facts[0].EstimatedCostKnown)
	for _, scope := range [][3]string{{"other-org", "actor", "member"}, {"org", "other-actor", "member"}, {"org", "actor", "replaced-member"}} {
		facts, err = reader.ListOwnedModelUsage(ctx, scope[0], scope[1], scope[2], time.Time{}, "", 30)
		require.NoError(t, err)
		require.Empty(t, facts)
	}
}
