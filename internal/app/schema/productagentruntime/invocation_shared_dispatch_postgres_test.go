package productagentruntime

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
)

func TestPrepareInvocationSharedDispatchPreservesOriginalLedger(t *testing.T) {
	f := newPrepareFixture(t, "run")
	ctx := t.Context()
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	installOriginalInvocationAuditReader(t, f.db)

	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.Error(t, err, "direct settlement must be prepared explicitly first")
	require.False(t, f.db.Migrator().HasColumn("ai_invocations", aistore.SharedDispatchAccountColumn))

	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	require.False(t, f.db.Migrator().HasColumn("ai_invocations", aistore.SharedDispatchAccountColumn))
	runtime := f.role(t, "product_agent_runtime")
	recorder, err := aistore.NewStartupInvocationRecorder(ctx, runtime)
	require.NoError(t, err)
	fact := aicapability.InvocationRecord{
		InvocationID: "retained-owned-invocation", TenantID: "org", UserID: "actor", MemberID: "member", InputHash: "original",
		StartedAt: time.Now().UTC().Truncate(time.Microsecond), Operation: aicapability.OperationAIWorkbenchChatPlan,
		Capability: aicapability.CapabilityAIWorkbenchChatPlanning, ProviderID: "openai", ModelID: "gpt-5.4-mini-2026-03-17",
		BillingMode: aicapability.ModelUsageOnly, RoutingKey: "um-fixture", PolicyVersion: "openai-text-v1",
		ConfigurationVersion: "fixture-route", CredentialReference: "fixture-key-version",
		MaximumPromptTokens: 100, MaximumCompletionTokens: 100, Outcome: aicapability.InvocationDispatched,
	}
	claimed, err := recorder.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.True(t, claimed)
	var original, originalACL string
	require.NoError(t, f.db.Raw("SELECT xmin::text || ':' || to_jsonb(v)::text FROM public.ai_invocations v WHERE invocation_id=?", fact.InvocationID).Scan(&original).Error)
	require.NoError(t, f.db.Raw("SELECT relacl::text FROM pg_class WHERE oid='public.ai_invocations'::regclass").Scan(&originalACL).Error)

	result, err := PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, InvocationSharedDispatchTarget, result.Target)
	require.Equal(t, "CREATED", result.Outcome)
	require.Equal(t, []string{"ai_invocations"}, result.Tables)
	require.Equal(t, []string{"product_agent_runtime"}, result.Roles)
	require.NoError(t, VerifyInvocationRecoveryRuntime(ctx, runtime))
	require.NoError(t, runtime.Exec("UPDATE public.ai_invocations SET shared_dispatch_account=NULL, shared_usage_observed_at=NULL WHERE false").Error)
	require.Error(t, runtime.Exec("UPDATE public.ai_invocations SET billing_mode='platform_points' WHERE false").Error)
	require.Error(t, runtime.Exec("DELETE FROM public.ai_invocations WHERE false").Error)

	var after, afterACL string
	require.NoError(t, f.db.Raw(`SELECT xmin::text || ':' || (to_jsonb(v)-ARRAY['shared_dispatch_account','shared_usage_observed_at'])::text
		FROM public.ai_invocations v WHERE invocation_id=? AND shared_dispatch_account IS NULL AND shared_usage_observed_at IS NULL`, fact.InvocationID).Scan(&after).Error)
	require.Equal(t, original, after)
	require.NoError(t, f.db.Raw("SELECT relacl::text FROM pg_class WHERE oid='public.ai_invocations'::regclass").Scan(&afterACL).Error)
	require.Equal(t, originalACL, afterACL)

	reader, err := aistore.NewStartupInvocationRecorder(ctx, runtime)
	require.NoError(t, err)
	recovered, found, err := reader.FindInvocation(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, fact.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, aicapability.InvocationDispatched, recovered.Outcome)
	require.False(t, recovered.UsageKnown)
	claimed, err = reader.ClaimInvocation(ctx, fact)
	require.NoError(t, err)
	require.False(t, claimed, "the original key cannot claim another send")

	shared := fact
	shared.InvocationID, shared.AgentRunID = "new-shared-invocation", "product-run"
	shared.Operation, shared.Capability = aicapability.OperationProductContentDecision, aicapability.CapabilityProductEnrichText
	shared.BillingMode, shared.SettlementVersion = aicapability.ModelPlatformPoints, aicapability.InvocationDirectSettlementV1
	shared.Currency = "CNY"
	shared.OfficialTariff = aicapability.OfficialModelTariff{
		UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "fixture-price", FXVersion: "fixture-fx",
		Model: fact.ModelID, Channel: "fixture-channel", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
		UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10_000, OutputText: 20_000},
	}
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 100_000, MaxInFlight: 1}
	current := func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return policy, nil }
	claimed, err = reader.ClaimSharedPlatformDispatch(ctx, shared, policy, current)
	require.NoError(t, err)
	require.True(t, claimed)
	recovered, found, err = reader.FindInvocation(ctx, shared.TenantID, shared.MemberID, shared.InvocationID, shared.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, aicapability.InvocationDispatched, recovered.Outcome)
	require.False(t, recovered.UsageKnown)
	claimed, err = reader.ClaimSharedPlatformDispatch(ctx, shared, policy, current)
	require.NoError(t, err)
	require.False(t, claimed, "the original shared key only recovers the existing invocation")

	result, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "ALREADY_READY", result.Outcome)
	result, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)
	require.Equal(t, "ALREADY_READY", result.Outcome)
}

func TestPrepareInvocationSharedDispatchRejectsDriftWithoutRepair(t *testing.T) {
	f := newPrepareFixture(t, "run")
	ctx := t.Context()
	_, err := PrepareRun(ctx, f.db)
	require.NoError(t, err)
	_, err = PrepareInvocationDirectSettlement(ctx, f.db)
	require.NoError(t, err)

	require.NoError(t, f.db.Exec("ALTER TABLE public.ai_invocations ADD COLUMN shared_usage_observed_at timestamptz").Error)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.Error(t, err)
	require.False(t, f.db.Migrator().HasColumn("ai_invocations", aistore.SharedDispatchAccountColumn))
	require.NoError(t, f.db.Exec("ALTER TABLE public.ai_invocations DROP COLUMN shared_usage_observed_at").Error)

	require.NoError(t, f.db.Exec("REVOKE UPDATE (settlement_due_at) ON public.ai_invocations FROM product_agent_runtime").Error)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.ErrorContains(t, err, "runtime grants differ")
	require.False(t, f.db.Migrator().HasColumn("ai_invocations", aistore.SharedDispatchAccountColumn))
	require.NoError(t, f.db.Exec("GRANT UPDATE (settlement_due_at) ON public.ai_invocations TO product_agent_runtime").Error)

	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.NoError(t, err)
	require.NoError(t, f.db.Exec("REVOKE UPDATE (shared_usage_observed_at) ON public.ai_invocations FROM product_agent_runtime").Error)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.ErrorContains(t, err, "runtime grants differ")
	runtime := f.role(t, "product_agent_runtime")
	require.Error(t, runtime.Exec("UPDATE public.ai_invocations SET shared_usage_observed_at=NULL WHERE false").Error)
	require.NoError(t, f.db.Exec("GRANT UPDATE (shared_usage_observed_at) ON public.ai_invocations TO product_agent_runtime").Error)

	require.NoError(t, f.db.Exec("DROP INDEX public.idx_ai_invocations_shared_dispatch_account").Error)
	require.NoError(t, f.db.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at)").Error)
	_, err = PrepareInvocationSharedDispatch(ctx, f.db)
	require.Error(t, err)
	var partial bool
	require.NoError(t, f.db.Raw("SELECT indpred IS NOT NULL FROM pg_index WHERE indexrelid='public.idx_ai_invocations_shared_dispatch_account'::regclass").Scan(&partial).Error)
	require.False(t, partial, "wrong indexes are rejected without repair")
}
