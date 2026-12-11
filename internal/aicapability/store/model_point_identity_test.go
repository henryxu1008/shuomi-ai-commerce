package store

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"sync/atomic"
	"testing"
	"time"
)

func TestBailianProductImagePlanningClaimsAndRecordsOnePricedInvocation(t *testing.T) {
	ctx := t.Context()
	recorder := NewGormInvocationRecorder(newInvocationLedgerDB(t))
	now := time.Now().UTC().Truncate(time.Microsecond)
	original := aicapability.InvocationRecord{
		InvocationID: "bailian-vision-invocation", TenantID: "org", UserID: "actor", MemberID: "member",
		BusinessTaskID: "image-task", Operation: aicapability.OperationProductImagePlanning, Capability: aicapability.CapabilityProductImageAnalysis,
		ProviderID: "bailian", ModelID: aicapability.BailianProductVisionModel, BillingMode: aicapability.ModelPlatformPoints,
		StartedAt: now, Outcome: aicapability.InvocationDispatched, InputHash: "image-task-input",
		PromptKey: aicapability.ProductImageEvidenceSchemaVersion, PromptVersion: aicapability.GRSaiPublicProductImagePromptVersion,
		MaximumPromptTokens: 16000, MaximumCompletionTokens: aicapability.BailianProductVisionOutputTokens,
		Currency: "CNY", PolicyVersion: "published-price",
		OfficialTariff: aicapability.OfficialModelTariff{
			UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "published-price", FXVersion: "cny-identity-v1",
			Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: aicapability.BailianProductVisionModel,
			Channel: aicapability.BailianProductVisionChannel, UsageVersion: "openai-text-v1",
			Rates: aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000},
		},
	}
	for _, mutate := range []func(*aicapability.InvocationRecord){
		func(r *aicapability.InvocationRecord) { r.ProviderID = "grsai" },
		func(r *aicapability.InvocationRecord) { r.PromptKey = "other-schema" },
		func(r *aicapability.InvocationRecord) { r.BusinessTaskID = "" },
		func(r *aicapability.InvocationRecord) { r.OfficialTariff.Channel = "bailian-responses" },
		func(r *aicapability.InvocationRecord) { r.OfficialTariff.Rates.InputImage = 1 },
	} {
		invalid := original
		mutate(&invalid)
		won, err := recorder.ClaimInvocation(ctx, invalid)
		require.Error(t, err)
		require.False(t, won)
	}
	won, err := recorder.ClaimInvocation(ctx, original)
	require.NoError(t, err)
	require.True(t, won)
	won, err = recorder.ClaimInvocation(ctx, original)
	require.NoError(t, err)
	require.False(t, won)

	terminal := original
	terminal.Outcome, terminal.UsageKnown, terminal.FinishedAt = aicapability.InvocationSucceeded, true, now.Add(time.Second)
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 3513, 1260, 4773
	terminal.BillableUsage = &aicapability.BillableModelUsage{
		MappingVersion: "openai-text-v1", Complete: true, InputText: 3513, CachedInputText: 500, OutputText: 1260,
	}
	require.NoError(t, recorder.RecordInvocation(ctx, terminal))
	record, err := recorder.ReadModelInvocation(ctx, original.TenantID, original.InvocationID)
	require.NoError(t, err)
	require.Equal(t, terminal.BillableUsage, record.BillableUsage)
	require.Equal(t, original.OfficialTariff, record.OfficialTariff)
}

func TestModelPointTerminalCannotChangeFrozenTariffOrDispatchIdentity(t *testing.T) {
	recorder := NewGormInvocationRecorder(newInvocationLedgerDB(t))
	now := time.Now().UTC().Truncate(time.Microsecond)
	original := aicapability.InvocationRecord{InvocationID: "priced-invocation", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Operation: aicapability.OperationProductAgentDecision, Outcome: aicapability.InvocationDispatched, StartedAt: now, ProviderID: "grsai", ModelID: "gemini", MaximumPromptTokens: 100, MaximumCompletionTokens: 50, OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "synthetic-v1", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "gemini", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 20000, OutputText: 30000}}, Currency: "CNY"}
	won, err := recorder.ClaimInvocation(context.Background(), original)
	require.NoError(t, err)
	require.True(t, won)
	changedDispatch := original
	changedDispatch.OfficialTariff.Rates.OutputText++
	_, err = recorder.ClaimInvocation(context.Background(), changedDispatch)
	require.Error(t, err)
	terminal := original
	terminal.Outcome = aicapability.InvocationSucceeded
	terminal.FinishedAt = now.Add(time.Second)
	terminal.UsageKnown = true
	terminal.PromptTokens = 2
	terminal.CompletionTokens = 1
	terminal.TotalTokens = 3
	unclaimed := terminal
	unclaimed.InvocationID = "unclaimed-terminal"
	require.Error(t, recorder.RecordInvocation(context.Background(), unclaimed))
	for _, mutate := range []func(*aicapability.InvocationRecord){func(r *aicapability.InvocationRecord) { r.OfficialTariff.Rates.InputText++ }, func(r *aicapability.InvocationRecord) { r.MaximumPromptTokens++ }, func(r *aicapability.InvocationRecord) { r.ModelID = "other-model" }} {
		changed := terminal
		mutate(&changed)
		require.Error(t, recorder.RecordInvocation(context.Background(), changed))
	}
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	require.NoError(t, recorder.RecordInvocation(context.Background(), terminal))
	changed := terminal
	changed.PromptTokens++
	changed.TotalTokens++
	require.Error(t, recorder.RecordInvocation(context.Background(), changed))
	found, ok, err := recorder.FindInvocation(context.Background(), "org", "member", original.InvocationID, "input")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, original.OfficialTariff, found.OfficialTariff)
}

func TestModelPointConcurrentTerminalUsesOneImmutableWinner(t *testing.T) {
	db := newInvocationLedgerDB(t)
	recorder := NewGormInvocationRecorder(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	original := aicapability.InvocationRecord{InvocationID: "concurrent", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run", InputHash: "input", Operation: aicapability.OperationProductAgentDecision, Outcome: aicapability.InvocationDispatched, StartedAt: now, MaximumPromptTokens: 100, MaximumCompletionTokens: 50, OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "synthetic", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "fixture-model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, ModelID: "fixture-model", Currency: "CNY"}
	_, err := recorder.ClaimInvocation(context.Background(), original)
	require.NoError(t, err)
	var arrivals atomic.Int32
	gate := make(chan struct{})
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("terminal_test_barrier", func(tx *gorm.DB) {
		if row, ok := tx.Statement.Dest.(*invocationRow); ok && row.InvocationID == original.InvocationID && row.Outcome == string(aicapability.InvocationDispatched) {
			if arrivals.Add(1) == 2 {
				close(gate)
			}
			select {
			case <-gate:
			case <-tx.Statement.Context.Done():
			}
		}
	}))
	t.Cleanup(func() { db.Callback().Query().Remove("terminal_test_barrier") })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	results := make(chan error, 2)
	for _, tokens := range []int{3, 7} {
		terminal := original
		terminal.Outcome = aicapability.InvocationSucceeded
		terminal.FinishedAt = now.Add(time.Second)
		terminal.UsageKnown = true
		terminal.PromptTokens, terminal.TotalTokens = tokens, tokens
		go func() { results <- recorder.RecordInvocation(ctx, terminal) }()
	}
	a, b := <-results, <-results
	require.True(t, (a == nil) != (b == nil), "exactly one terminal writer wins: %v / %v", a, b)
	winner, found, err := recorder.FindInvocation(ctx, "org", "member", "concurrent", "input")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, aicapability.InvocationSucceeded, winner.Outcome)
	require.Contains(t, []int{3, 7}, winner.TotalTokens)
	require.NoError(t, recorder.RecordInvocation(ctx, winner))
}

func TestEstimatedInvocationPersistsTrustedUsageBeyondTheReservation(t *testing.T) {
	ctx := context.Background()
	recorder := NewGormInvocationRecorder(newInvocationLedgerDB(t))
	now := time.Now().UTC().Truncate(time.Microsecond)
	original := aicapability.InvocationRecord{
		InvocationID: "estimated-product-text", TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: "run",
		InputHash: "estimated-input", Operation: aicapability.OperationProductContentDecision, Outcome: aicapability.InvocationDispatched,
		BillingMode: aicapability.ModelPlatformPoints, ModelID: "fixture-model", StartedAt: now, Currency: "CNY",
		MaximumPromptTokens: 500, MaximumCompletionTokens: 50,
		OfficialTariff: aicapability.OfficialModelTariff{
			UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "fixture-price", FXVersion: "fixture-fx", Currency: "CNY",
			CNYMicrosPerCurrencyUnit: 1000000, Model: "fixture-model", Channel: "fixture", UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates: aicapability.OfficialModelRates{InputText: 1000000, OutputText: 1000000},
		},
		TextEstimate: aicapability.TextEstimate{
			Capacity: aicapability.TextCapacityEvidence{
				Version: "capacity-v1", PriceVersion: "fixture-price", EndpointDigest: "fixture-endpoint", ValidUntil: 4_000_000_000,
				ContextTokens: 600, InputTokens: 500, OutputTokens: 100, WireBytes: 2000, ContextFraming: 8, OutputIncludesReasoning: true,
				EstimatePolicy: aicapability.TextEstimatePolicy{Version: "fixture-risk", Scope: "platform-route", HoldMicropoints: 1000, InputMarginBPS: 1000},
			},
			EstimatedInput: 100, ReservedInput: 110, OutputLimit: 50, WireBytes: 2000,
			EstimatedMicropoints: 15000, CustomerMicropoints: 16000,
		},
	}
	won, err := recorder.ClaimInvocation(ctx, original)
	require.NoError(t, err)
	require.True(t, won)
	replayed, err := recorder.ReadModelInvocation(ctx, original.TenantID, original.InvocationID)
	require.NoError(t, err)
	require.Equal(t, original.TextEstimate, replayed.TextEstimate)

	terminal := original
	terminal.Outcome, terminal.UsageKnown, terminal.FinishedAt = aicapability.InvocationSucceeded, true, now.Add(time.Second)
	terminal.PromptTokens, terminal.CompletionTokens, terminal.TotalTokens = 150, 30, 180
	terminal.BillableUsage = &aicapability.BillableModelUsage{
		MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 150, OutputText: 30,
	}
	wrongPolicy := terminal
	wrongPolicy.TextEstimate.Capacity.EstimatePolicy.Version = "another-risk-policy"
	require.Error(t, recorder.RecordInvocation(ctx, wrongPolicy))
	require.NoError(t, recorder.RecordInvocation(ctx, terminal))
	replayed, err = recorder.ReadModelInvocation(ctx, original.TenantID, original.InvocationID)
	require.NoError(t, err)
	require.Equal(t, 180, replayed.TotalTokens)
	require.Equal(t, original.TextEstimate, replayed.TextEstimate)
}
