package productagentruntime

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
)

type unexpectedProbeSettlement struct{ t *testing.T }

func (s unexpectedProbeSettlement) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.t.Fatal("platform verification reached enterprise reservation")
	return nil
}

func (s unexpectedProbeSettlement) ReleaseAIInvocationUsage(context.Context, string, string) error {
	s.t.Fatal("platform verification reached enterprise release")
	return nil
}

func (s unexpectedProbeSettlement) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.t.Fatal("platform verification reached enterprise accounting")
	return nil
}

func TestPlatformVerificationSharesDispatchAndObservesActualUsage(t *testing.T) {
	f := newPrepareFixture(t, "run")
	ctx := t.Context()
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	runtime := f.role(t, "product_agent_runtime")
	tariff := aicapability.OfficialModelTariff{
		UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "fixture-price", FXVersion: "fixture-fx",
		Model: "qwen4-max", Channel: "bailian-responses", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
		Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 1_000_000},
	}
	connection := aicapability.ScopedCommandID("uc-", "probe-fixture", "maintainer-org", "administrator", "fixture-command")
	probe := aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference:    routeconfig.BailianShortTaskVerificationScope(connection, "fixture-credential").Capability,
			ConnectionID: connection, ClaimRevision: "initial-cas-revision", Account: "fixture-same-payer",
			EndpointSHA: strings.Repeat("d", 64), PriceID: "original-price-id",
		},
		TenantID: "maintainer-org", UserID: "administrator", MemberID: "real-maintainer-grant",
		Operation: "platform.model.verification", Capability: "platform.model.verification",
		BillingMode: "platform_verification", ProviderID: "bailian", ModelID: tariff.Model,
		ConfigurationVersion: "original-start", CredentialReference: "fixture-credential",
		PromptVersion: "qwen4-max-responses-no-thinking-probe-v1", Attempt: 1,
		InputHash: strings.Repeat("a", 64), OfficialTariff: tariff, Currency: tariff.Currency,
		MaximumPromptTokens: 1536, MaximumCompletionTokens: 300,
		StartedAt: time.Now().UTC().Truncate(time.Microsecond), Outcome: aicapability.InvocationDispatched,
	}
	probe.InvocationID = aicapability.PlatformVerificationInvocationID(probe.PlatformVerification.Reference, probe.ConfigurationVersion, probe.PromptVersion, probe.Attempt)
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-same-payer", Window: time.Hour, ActualLimitMicropoints: 1_000, MaxInFlight: 1}
	current := func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return policy, nil }

	unprepared, err := aistore.NewStartupInvocationRecorder(ctx, runtime)
	require.NoError(t, err)
	_, err = unprepared.ClaimSharedPlatformDispatch(ctx, probe, policy, current)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)

	// Install the isolated candidate constraint after existing shared preparation.
	require.NoError(t, f.db.Exec(`ALTER TABLE public.ai_invocations
		DROP CONSTRAINT ai_invocations_billing_mode_check,
		ADD CONSTRAINT ai_invocations_billing_mode_check CHECK (billing_mode IN ('platform_points','usage_only','platform_verification'))`).Error)
	ledger, err := aistore.NewStartupInvocationRecorder(ctx, runtime)
	require.NoError(t, err)
	ledger.SetUsageSettler(unexpectedProbeSettlement{t})
	replica, err := aistore.NewStartupInvocationRecorder(ctx, f.role(t, "product_agent_runtime"))
	require.NoError(t, err)
	require.Error(t, runtime.Exec("UPDATE public.ai_invocations SET billing_mode='platform_points' WHERE false").Error)
	_, err = ledger.ClaimInvocation(ctx, probe)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.Error(t, ledger.RecordInvocation(ctx, probe))
	_, err = ledger.ClaimSharedPlatformDispatch(ctx, probe, policy, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		return aicapability.SharedPlatformSendPolicy{}, aicapability.ErrSharedPlatformSendStopped
	})
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	invalid := probe
	invalid.PromptVersion, invalid.Attempt = "qwen4-max-responses-product-planning-probe-v1", 2
	_, err = ledger.ClaimSharedPlatformDispatch(ctx, invalid, policy, current)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	borrowedReference := probe
	borrowedReference.CredentialReference = "wrong-credential"
	_, err = ledger.ClaimSharedPlatformDispatch(ctx, borrowedReference, policy, current)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped, "a probe cannot claim another credential's original reference")
	claimed, err := ledger.ClaimSharedPlatformDispatch(ctx, probe, policy, current)
	require.NoError(t, err)
	require.True(t, claimed)
	claimed, err = ledger.ClaimSharedPlatformDispatch(ctx, probe, policy, current)
	require.NoError(t, err)
	require.False(t, claimed)
	anotherAdministrator := probe
	anotherAdministrator.UserID, anotherAdministrator.MemberID = "another-administrator", "another-maintainer-grant"
	claimed, err = replica.ClaimSharedPlatformDispatch(ctx, anotherAdministrator, policy, current)
	require.False(t, claimed)
	require.Error(t, err)
	require.NotErrorIs(t, err, aicapability.ErrPlatformVerificationPayerBusy, "a claimed original slot may never reopen under a different administrator")

	product := probe
	product.InvocationID, product.AgentRunID = "ordinary-call", "original-run"
	product.TenantID, product.UserID, product.MemberID = "enterprise", "buyer", "buyer-grant"
	product.Operation, product.Capability = aicapability.OperationProductContentDecision, aicapability.CapabilityProductEnrichText
	product.PlatformVerification = nil
	product.BillingMode, product.SettlementVersion = aicapability.ModelPlatformPoints, aicapability.InvocationDirectSettlementV1
	_, err = replica.ClaimSharedPlatformDispatch(ctx, product, policy, current)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped, "unresolved probe holds the same payer across pools")
	require.NotErrorIs(t, err, aicapability.ErrPlatformVerificationPayerBusy)
	waiting := probe
	waitingEvidence := *probe.PlatformVerification
	waitingEvidence.Reference = routeconfig.BailianShortTaskVerificationScope(connection, "second-credential").Capability
	waiting.PlatformVerification = &waitingEvidence
	waiting.CredentialReference, waiting.ConfigurationVersion = "second-credential", "different-start"
	waiting.InvocationID = aicapability.PlatformVerificationInvocationID(waitingEvidence.Reference, waiting.ConfigurationVersion, waiting.PromptVersion, waiting.Attempt)
	_, err = replica.ClaimSharedPlatformDispatch(ctx, waiting, policy, current)
	require.ErrorIs(t, err, aicapability.ErrPlatformVerificationPayerBusy)
	foundWaiting, err := ledger.HasInvocationID(ctx, waiting.InvocationID)
	require.NoError(t, err)
	require.False(t, foundWaiting)
	other := policy
	other.Account = "independent-payer"
	claimed, err = ledger.ClaimSharedPlatformDispatch(ctx, product, other, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return other, nil })
	require.NoError(t, err)
	require.True(t, claimed)

	unknown := probe
	unknownEvidence := *probe.PlatformVerification
	unknownEvidence.Sent = true
	unknown.PlatformVerification = &unknownEvidence
	require.NoError(t, ledger.RecordInvocation(ctx, unknown))
	require.NoError(t, ledger.RecordInvocation(ctx, unknown))
	readUnknown, found, err := replica.FindPlatformVerificationInvocation(ctx, probe.TenantID, probe.MemberID, probe.InvocationID, probe.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, readUnknown.PlatformVerification.Sent)
	require.False(t, readUnknown.PlatformVerification.Passed)
	require.False(t, readUnknown.UsageKnown)
	_, err = ledger.ClaimSharedPlatformDispatch(ctx, waiting, policy, current)
	require.ErrorIs(t, err, aicapability.ErrPlatformVerificationPayerBusy)
	observed := unknown
	observed.Outcome, observed.FinishedAt = aicapability.InvocationUsageObservedFailed, probe.StartedAt.Add(time.Second)
	observed.OutputHash = strings.Repeat("c", 64)
	require.Error(t, ledger.RecordInvocation(ctx, observed), "unknown usage cannot release the payer")
	observed.UsageKnown = true
	observed.PromptTokens, observed.CompletionTokens, observed.TotalTokens = 1537, 0, 1537
	observed.BillableUsage = &aicapability.BillableModelUsage{
		MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: 1537,
	}
	require.Error(t, ledger.ResolveDispatchedInvocation(ctx, observed), "enterprise recovery cannot resolve a platform probe")
	require.NoError(t, ledger.RecordInvocation(ctx, observed))
	var first time.Time
	require.NoError(t, f.db.Raw("SELECT shared_usage_observed_at FROM ai_invocations WHERE invocation_id = ? AND settlement_due_at IS NULL", probe.InvocationID).Scan(&first).Error)
	require.False(t, first.IsZero())
	require.NoError(t, ledger.RecordInvocation(ctx, observed))
	var replay time.Time
	require.NoError(t, f.db.Raw("SELECT shared_usage_observed_at FROM ai_invocations WHERE invocation_id = ?", probe.InvocationID).Scan(&replay).Error)
	require.Equal(t, first, replay)
	recovered, found, err := replica.FindPlatformVerificationInvocation(ctx, probe.TenantID, probe.MemberID, probe.InvocationID, probe.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, observed.Outcome, recovered.Outcome)
	require.Equal(t, observed.ProviderRequestID, recovered.ProviderRequestID)
	require.Equal(t, observed.BillableUsage, recovered.BillableUsage)
	require.Equal(t, observed.PlatformVerification, recovered.PlatformVerification)
	require.Equal(t, tariff, recovered.OfficialTariff)
	_, found, err = ledger.FindInvocation(ctx, probe.TenantID, probe.MemberID, probe.InvocationID, probe.InputHash)
	require.NoError(t, err)
	require.False(t, found, "enterprise replay cannot read the platform probe")
	hidden, err := ledger.ListObservedUsage(ctx, probe.TenantID, "product", 10, nil)
	require.NoError(t, err)
	require.Empty(t, hidden.Items)
	_, err = ledger.ReadModelInvocation(ctx, probe.TenantID, probe.InvocationID)
	require.Error(t, err)
	product.InvocationID = "next-ordinary-call"
	_, err = ledger.ClaimSharedPlatformDispatch(ctx, product, policy, current)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped, "trusted failed probe counts toward the rolling stop")
	actual, err := tariff.SettlementMicropoints(*observed.BillableUsage)
	require.NoError(t, err)
	policy.ActualLimitMicropoints = actual + 1
	claimed, err = replica.ClaimSharedPlatformDispatch(ctx, waiting, policy, current)
	require.NoError(t, err)
	require.True(t, claimed, "a provably unclaimed original slot can be claimed once")
}
