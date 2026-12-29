//go:build integration

package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type forbidVisionPointCharge struct{ t *testing.T }

func (s forbidVisionPointCharge) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.t.Error("enterprise vision unexpectedly called the point settler")
	return nil
}

func TestDirectProductVisionReceiptsPostgres(t *testing.T) {
	ctx := t.Context()
	_, ledger := ownedTestLedger(t)
	ledger.SetUsageSettler(forbidVisionPointCharge{t})
	for _, op := range []ai.Operation{ai.OperationOwnProductIntake, ai.OperationProductImageAnalysis} {
		for _, outcome := range []ai.InvocationOutcome{ai.InvocationSucceeded, ai.InvocationUsageObservedFailed} {
			r := ai.InvocationRecord{InvocationID: uuid.NewString(), TenantID: "org", UserID: "actor", MemberID: "member", AgentRunID: uuid.NewString(), InputHash: "input", Operation: op, Capability: ai.CapabilityProductEnrichText, PromptVersion: ai.OwnIntakeImagePrompt, PromptKey: ai.OwnIntakeImageResult,
				ProviderID: "openai", ModelID: "future", RoutingKey: ai.ScopedCommandID("um-vision-", "test", "org", "conn", "model"), BillingMode: ai.ModelUsageOnly, CredentialReference: "cred", ConfigurationVersion: "current", PolicyVersion: "openai-text-v1", StartedAt: time.Now().UTC().Truncate(time.Microsecond), MaximumPromptTokens: 8192, MaximumCompletionTokens: 256, Outcome: ai.InvocationDispatched}
			if op == ai.OperationProductImageAnalysis {
				r.Capability, r.PromptVersion, r.PromptKey = ai.CapabilityProductImageAnalysis, ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
			}
			claimed, err := ledger.ClaimInvocation(ctx, r)
			require.NoError(t, err)
			require.True(t, claimed)
			claimed, err = ledger.ClaimInvocation(ctx, r)
			require.NoError(t, err)
			require.False(t, claimed)
			final := r
			final.PromptTokens, final.CompletionTokens, final.TotalTokens = 1000, 40, 1040
			final.UsageKnown, final.FinishedAt, final.Outcome, final.OutputHash = true, r.StartedAt.Add(time.Second), outcome, "out"
			final.BillableUsage = &ai.BillableModelUsage{Complete: true, MappingVersion: r.PolicyVersion, InputText: 1000, OutputText: 40}
			require.NoError(t, ledger.RecordInvocation(ctx, final))
			got, ok, err := ledger.FindInvocation(ctx, r.TenantID, r.MemberID, r.InvocationID, r.InputHash)
			require.NoError(t, err)
			require.True(t, ok)
			require.Equal(t, outcome, got.Outcome)
			require.Equal(t, ai.ModelUsageOnly, got.BillingMode)
			require.Equal(t, final.TotalTokens, got.TotalTokens)
			require.Zero(t, got.OfficialTariff)
			require.False(t, got.EstimatedCostKnown)
			_, found, err := ledger.FindInvocation(ctx, "other", r.MemberID, r.InvocationID, r.InputHash)
			require.NoError(t, err)
			require.False(t, found)
		}
	}
	facts, err := ledger.ListOwnedModelUsage(ctx, "org", "actor", "member", time.Time{}, "", 10)
	require.NoError(t, err)
	require.Len(t, facts, 4)
	var ids []string
	for _, fact := range facts {
		ids = append(ids, fact.InvocationID)
	}
	scoped, err := ledger.ReadModelPurposeInvocations(ctx, "org", "actor", "member", ids)
	require.NoError(t, err)
	require.Len(t, scoped, 4)
	foreign, err := ledger.ReadModelPurposeInvocations(ctx, "org", "other", "member", ids)
	require.NoError(t, err)
	require.Empty(t, foreign)
}
