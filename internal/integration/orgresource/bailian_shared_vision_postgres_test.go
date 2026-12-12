package orgresourceadapter

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
)

func TestBailianVisionSharesExistingTextPayerPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	ctx := t.Context()
	_, _, _, _, text := modelPointFixtureWithDatabases(t, resource, native, time.Now().UTC())
	for _, ddl := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
	} {
		require.NoError(t, native.Exec(ddl).Error)
	}
	recorder, err := aistore.NewStartupInvocationRecorder(ctx, native)
	require.NoError(t, err)
	text.InvocationID, text.Operation = "shared-text", aicapability.OperationProductContentDecision
	text.BusinessTaskID = "original-content-task"
	text.BillingMode, text.SettlementVersion = aicapability.ModelPlatformPoints, aicapability.InvocationDirectSettlementV1
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 100_000, MaxInFlight: 1}
	current := func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return policy, nil }
	claimed, err := recorder.ClaimSharedPlatformDispatch(ctx, text, policy, current)
	require.NoError(t, err)
	require.True(t, claimed)

	vision := text
	vision.InvocationID, vision.AgentRunID, vision.BusinessTaskID = "shared-visual", "", "original-image-task"
	vision.Operation, vision.Capability = aicapability.OperationProductImagePlanning, aicapability.CapabilityProductImageAnalysis
	vision.ProviderID, vision.ModelID = "bailian", aicapability.BailianProductVisionModel
	vision.PromptVersion, vision.PromptKey = aicapability.GRSaiPublicProductImagePromptVersion, aicapability.ProductImageEvidenceSchemaVersion
	vision.PolicyVersion = vision.OfficialTariff.PriceVersion
	vision.OfficialTariff.Model, vision.OfficialTariff.Channel = vision.ModelID, aicapability.BailianProductVisionChannel
	vision.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000}
	checks := 0
	claimed, err = recorder.ClaimSharedPlatformDispatch(ctx, vision, policy, func(ctx context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		checks++
		return current(ctx)
	})
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	require.False(t, claimed)
	require.Equal(t, 1, checks, "the exact visual tuple reaches the shared payer check")
	_, found, err := recorder.FindInvocation(ctx, vision.TenantID, vision.MemberID, vision.InvocationID, vision.InputHash)
	require.NoError(t, err)
	require.False(t, found)

	other := policy
	other.Account = "other-fixture-payer"
	otherCurrent := func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return other, nil }
	wrongProvider := vision
	wrongProvider.ProviderID = "fixture-other-provider"
	claimed, err = recorder.ClaimSharedPlatformDispatch(ctx, wrongProvider, other, otherCurrent)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.False(t, claimed)
	claimed, err = recorder.ClaimSharedPlatformDispatch(ctx, vision, other, otherCurrent)
	require.NoError(t, err)
	require.True(t, claimed)
	claimed, err = recorder.ClaimSharedPlatformDispatch(ctx, vision, other, otherCurrent)
	require.NoError(t, err)
	require.False(t, claimed)

	t.Run("existing visual key under a different member is not pending", func(t *testing.T) {
		conflict := vision
		conflict.MemberID = "other-member"
		claimed, err := recorder.ClaimSharedPlatformDispatch(ctx, conflict, other, otherCurrent)
		require.False(t, claimed)
		require.ErrorContains(t, err, "original invocation identity conflict")
		require.NotErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	})

	t.Run("existing product content key under a different member is not pending", func(t *testing.T) {
		conflict := text
		conflict.MemberID = "other-member"
		claimed, err := recorder.ClaimSharedPlatformDispatch(ctx, conflict, policy, current)
		require.False(t, claimed)
		require.ErrorContains(t, err, "original invocation identity conflict")
		require.NotErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	})

	t.Run("restart reads the original claimed content key within its task and run", func(t *testing.T) {
		restarted, err := aistore.NewStartupInvocationRecorder(ctx, native)
		require.NoError(t, err)
		originals, err := restarted.ReadProductContentRunInvocations(ctx, text.TenantID, text.UserID, text.MemberID, text.BusinessTaskID, text.AgentRunID)
		require.NoError(t, err)
		require.Len(t, originals, 1)
		require.Equal(t, text.InvocationID, originals[0].InvocationID)
		require.Equal(t, aicapability.InvocationDispatched, originals[0].Outcome)
		require.False(t, originals[0].UsageKnown)
		for index := range 5 {
			scope := []string{text.TenantID, text.UserID, text.MemberID, text.BusinessTaskID, text.AgentRunID}
			scope[index] = "other-owner"
			originals, err := restarted.ReadProductContentRunInvocations(ctx, scope[0], scope[1], scope[2], scope[3], scope[4])
			require.NoError(t, err)
			require.Empty(t, originals)
		}
	})

	t.Run("only a confirmed payer conflict is pending", func(t *testing.T) {
		newVision := vision
		newVision.InvocationID = "unclaimed-visual"
		claimed, err := recorder.ClaimSharedPlatformDispatch(ctx, newVision, policy, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
			return policy, fmt.Errorf("policy unavailable: %w", aicapability.ErrSharedPlatformSendPending)
		})
		require.False(t, claimed)
		require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
		require.NotErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	})
}
