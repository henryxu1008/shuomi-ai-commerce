package orgresourceadapter

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func platformCommerceFixture(t *testing.T, resource, native *gorm.DB) (*modelTestAuthorizer, ai.InvocationRecord, ai.InvocationTaskBudget) {
	t.Helper()
	_, _, auth, f, grant := commerceFixture(t, resource, native)
	f.SettlementVersion = ai.InvocationDirectSettlementV1
	f.PromptKey, f.PromptVersion = ai.CommerceDecisionSchemaV2, ai.CommerceDecisionPromptV2
	f.RoutingKey = ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "one"), f.ModelID)
	f.OfficialTariff.WireModel, f.OfficialTariff.Model = f.ModelID, "fixture-snapshot"
	grant.MaxCostMicros = 2
	require.True(t, f.ValidCommerceGoalBinding())
	return auth, f, grant
}

func TestPlatformCommerceRequiresOriginalBindingAndPreparedLedger(t *testing.T) {
	native := openSQLiteStore(t)
	_, f, grant := platformCommerceFixture(t, openSQLiteStore(t), native)
	for _, bad := range []string{"platform-channel", ai.ScopedCommandID("um-commerce-", "k", "org", "actor", "test"),
		ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "one"), "wrong-model")} {
		x := f
		x.RoutingKey = bad
		require.False(t, x.ValidCommerceGoalBinding())
	}
	unsent := f
	unsent.Outcome, unsent.ErrorCode = ai.InvocationFailed, ai.CommerceCountWithoutGenerationCode
	unsent.FinishedAt, unsent.UsageKnown, unsent.EstimatedCostKnown = f.StartedAt.Add(time.Second), true, true
	require.True(t, unsent.CommerceCountWithoutGeneration())
	unsent.UsageKnown = false
	require.False(t, unsent.CommerceCountWithoutGeneration())
	rec, err := aistore.NewDirectSettlementInvocationRecorder(prepareCommerceDirect(t, native))
	require.NoError(t, err)
	ok, err := rec.ClaimCommerceGoalInvocation(t.Context(), f, grant)
	require.Error(t, err)
	require.False(t, ok)
}

func TestCommerceBoundedUsageAndPlatformBindings(t *testing.T) {
	_, f, grant := platformCommerceFixture(t, openSQLiteStore(t), openSQLiteStore(t))
	f.ProviderID = "anthropic"
	f.OfficialTariff.Channel = "anthropic-official-messages-v1"
	f.OfficialTariff.Model, f.OfficialTariff.WireModel = f.ModelID, ""
	f.OfficialTariff.UsageVersion = ai.ReferenceTextTotalsV1
	require.True(t, grant.ValidForCommerceGoal(f))
	for _, mutate := range []func(*ai.InvocationRecord){
		func(x *ai.InvocationRecord) { x.ProviderID = "openai" },
		func(x *ai.InvocationRecord) { x.OfficialTariff.Channel = "openai-direct" },
		func(x *ai.InvocationRecord) { x.OfficialTariff.Rates.CachedInputText = 1 },
		func(x *ai.InvocationRecord) { x.OfficialTariff.UsageVersion = "openai-text-v1" },
		func(x *ai.InvocationRecord) { x.OfficialTariff.WireModel = x.ModelID },
		func(x *ai.InvocationRecord) { x.OfficialTariff.Currency = "CNY" },
		func(x *ai.InvocationRecord) {
			x.PromptKey, x.PromptVersion = ai.CommerceDecisionSchema, ai.CommerceDecisionPrompt
		},
	} {
		x := f
		mutate(&x)
		require.False(t, x.ValidCommerceGoalBinding())
	}
	f.Outcome, f.ErrorCode, f.FinishedAt = ai.InvocationFailed, ai.CommerceCountWithoutGenerationCode, f.StartedAt.Add(time.Second)
	f.UsageKnown, f.EstimatedCostKnown = true, true
	require.False(t, f.CommerceCountWithoutGeneration(), "bounded text never sends a remote count")
	f.Outcome, f.ErrorCode, f.FinishedAt = ai.InvocationDispatched, "", time.Time{}
	f.UsageKnown, f.EstimatedCostKnown = false, false
	f.BillingMode, f.Currency, f.SettlementVersion = ai.ModelUsageOnly, "", ""
	f.OfficialTariff, f.PolicyVersion = ai.OfficialModelTariff{}, ai.ReferenceTextTotalsV1
	f.RoutingKey = ai.ScopedCommandID("um-commerce-", "k", "org", "actor", "test")
	grant.MaxMicropoints, grant.MaxCostMicros = 0, 0
	require.True(t, grant.ValidForCommerceGoal(f))
	f.ProviderID = "openai-compatible"
	require.False(t, grant.ValidForCommerceGoal(f))
}

func TestBoundedCommercePayerAndFrozenFXPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	auth, original, grant := platformCommerceFixture(t, resource, native)
	ctx := t.Context()
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)
	rec, err := aistore.NewStartupInvocationRecorder(ctx, prepareCommerceDirect(t, native))
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, rec, auth)
	require.NoError(t, err)
	rec.SetUsageSettler(repo)
	// The prior OpenAI account stays protected; a different supplier is not a
	// second alias for this payer.
	ok, err := rec.ClaimCommerceGoalInvocation(ctx, original, grant)
	require.NoError(t, err)
	require.True(t, ok)
	var payer string
	require.NoError(t, native.Raw("SELECT shared_dispatch_account FROM ai_invocations WHERE invocation_id=?", original.InvocationID).Scan(&payer).Error)
	require.Equal(t, "openai-platform-commerce-v2", payer)
	f := original
	f.ProviderID, f.AgentRunID, f.InvocationID = "bailian", "bounded-run", "bounded-first"
	f.OfficialTariff.Channel = providerpreset.PlatformBailianTextSetup
	f.OfficialTariff.Currency = "CNY"
	f.OfficialTariff.Model, f.OfficialTariff.WireModel = f.ModelID, ""
	f.OfficialTariff.UsageVersion = ai.ReferenceTextTotalsV1
	grant.CommerceFXMicros, grant.CommerceFXVersion = 7_000_000, "usd-fixture"
	f.PolicyVersion = ai.CommerceCostVersion(f.ProviderID, ai.PlatformTextConnection(f.RoutingKey), f.OfficialTariff.PriceVersion, grant.CommerceFXVersion)
	changed := grant
	changed.CommerceFXVersion = "altered"
	require.False(t, changed.ValidForCommerceGoal(f))
	changed = grant
	changed.CommerceFXMicros = 0
	require.False(t, changed.ValidForCommerceGoal(f))
	// The USD grant must cover the converted upper rate, rounded up, while
	// the point debit below uses the original CNY tariff exactly once.
	large, largeGrant := f, grant
	large.ProviderID, large.OfficialTariff.Channel = "deepseek", "deepseek-official-chat-v1"
	large.PolicyVersion = ai.CommerceCostVersion(large.ProviderID, ai.PlatformTextConnection(large.RoutingKey), large.OfficialTariff.PriceVersion, grant.CommerceFXVersion)
	large.AgentRunID, large.InvocationID = "large-run", "large-claim"
	large.OfficialTariff.Rates = ai.OfficialModelRates{InputText: 1_000_000, OutputText: 1_100_000}
	largeGrant.MaxMicropoints, largeGrant.MaxCostMicros = 3000, 3
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, large, largeGrant)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient)
	require.False(t, ok)
	largeGrant.MaxCostMicros = 4
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, large, largeGrant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, rec.CheckCommerceGoalSpend(ctx, large), "positive balance permits a bounded call without reservation")
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, rec.CheckCommerceGoalSpend(ctx, f))
	require.NoError(t, rec.AdmitCommerceGoalSend(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID, f.InvocationID, grant))
	changed = grant
	changed.CommerceFXMicros++
	require.Error(t, rec.AdmitCommerceGoalSend(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID, f.InvocationID, changed))
	alias := f
	alias.TenantID, alias.AgentRunID, alias.InvocationID = "second-org", "alias-run", "alias-invocation"
	conn := ai.ScopedCommandID("uc-", "channel", "platform", "admin", "another")
	alias.RoutingKey = ai.PlatformTextBindingID(conn, f.ModelID)
	alias.PolicyVersion = ai.CommerceCostVersion(alias.ProviderID, conn, alias.OfficialTariff.PriceVersion, grant.CommerceFXVersion)
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, alias, grant)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendPending)
	require.False(t, ok)
	final := f
	final.Outcome, final.OutputHash, final.UsageKnown = ai.InvocationSucceeded, "output", true
	final.FinishedAt = f.StartedAt.Add(time.Second)
	final.PromptTokens, final.CompletionTokens, final.TotalTokens = 3, 3, 6
	final.BillableUsage = &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 3, OutputText: 3}
	require.Error(t, rec.RecordInvocation(ctx, final))
	final.BillableUsage.MappingVersion = ai.ReferenceTextTotalsV1
	require.NoError(t, rec.RecordInvocation(ctx, final))
	require.NoError(t, rec.RecordInvocation(ctx, final))
	usage, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
	require.NoError(t, err)
	require.EqualValues(t, 9, usage.SettledMicropoints)
	require.Zero(t, usage.PendingRounds)
	next := f
	next.InvocationID = "bounded-next"
	_, err = rec.ClaimCommerceGoalInvocation(ctx, next, changed)
	require.Error(t, err)
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	// Existing direct settlement absorbs the portion beyond the remaining
	// balance, without turning that shortfall into a debt or a new allowance.
	large.Outcome, large.OutputHash, large.UsageKnown, large.FinishedAt = final.Outcome, final.OutputHash, true, final.FinishedAt
	large.PromptTokens, large.CompletionTokens, large.TotalTokens, large.BillableUsage = 3, 3, 6, final.BillableUsage
	require.NoError(t, rec.RecordInvocation(ctx, large))
	usage, err = repo.ReadCommerceGoalUsage(ctx, large.TenantID, large.UserID, large.MemberID, large.AgentRunID)
	require.NoError(t, err)
	require.EqualValues(t, 630, usage.ActualMicropoints)
	require.EqualValues(t, 91, usage.SettledMicropoints)
	require.EqualValues(t, 539, usage.PlatformMicropoints)
	require.Error(t, rec.CheckCommerceGoalSpend(ctx, next))
}

func TestPlatformCommercePayerAndRunProtectionPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	auth, f, grant := platformCommerceFixture(t, resource, native)
	ctx := t.Context()
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)
	first := prepareCommerceDirect(t, native)
	owner := func(db *gorm.DB) (*aistore.GormInvocationRecorder, *GormModelInvocationRepository) {
		r, err := aistore.NewStartupInvocationRecorder(ctx, db)
		require.NoError(t, err)
		repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, r, auth)
		require.NoError(t, err)
		require.False(t, r.CommercePlatformReady(ctx))
		r.SetUsageSettler(repo)
		require.True(t, r.CommercePlatformReady(ctx))
		return r, repo
	}
	left, repo := owner(first)
	right, _ := owner(native)
	other := f
	other.TenantID, other.AgentRunID, other.InvocationID = "other", "other-run", "other-invocation"
	other.RoutingKey = ai.PlatformTextBindingID(ai.ScopedCommandID("uc-", "channel", "platform", "admin", "alias"), f.ModelID)
	type race struct {
		f   ai.InvocationRecord
		ok  bool
		err error
	}
	out := make(chan race, 2)
	start := make(chan struct{})
	for rec, candidate := range map[*aistore.GormInvocationRecorder]ai.InvocationRecord{left: f, right: other} {
		go func() {
			<-start
			ok, err := rec.ClaimCommerceGoalInvocation(ctx, candidate, grant)
			out <- race{candidate, ok, err}
		}()
	}
	close(start)
	a, b := <-out, <-out
	if !a.ok {
		a, b = b, a
	}
	require.NoError(t, a.err)
	require.True(t, a.ok)
	require.ErrorIs(t, b.err, ai.ErrSharedPlatformSendPending)
	require.False(t, b.ok)
	claim := a.f
	send := func(fact ai.InvocationRecord, g ai.InvocationTaskBudget) error {
		return right.AdmitCommerceGoalSend(ctx, fact.TenantID, fact.UserID, fact.MemberID, fact.AgentRunID, fact.InvocationID, g)
	}
	require.NoError(t, send(claim, grant))
	changed := grant
	changed.MaxCostMicros++
	require.Error(t, send(claim, changed))
	require.Error(t, send(b.f, grant))
	wrong := claim
	wrong.TenantID = b.f.TenantID
	require.Error(t, send(wrong, grant))
	ok, err := right.ClaimCommerceGoalInvocation(ctx, claim, grant)
	require.NoError(t, err)
	require.False(t, ok)
	claim.Outcome, claim.ErrorCode = ai.InvocationFailed, ai.CommerceCountWithoutGenerationCode
	claim.FinishedAt, claim.UsageKnown, claim.EstimatedCostKnown = f.StartedAt.Add(time.Second), true, true
	require.NoError(t, left.RecordInvocation(ctx, claim))
	require.Error(t, send(claim, grant))
	read := func(f ai.InvocationRecord) ai.CommerceGoalUsage {
		u, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
		require.NoError(t, err)
		return u
	}
	count := read(claim)
	require.Equal(t, 1, count.CountWithoutGenerationRounds)
	require.Zero(t, count.ActualMicropoints)
	require.Zero(t, count.PendingRounds)

	f.InvocationID = "first-create"
	ok, err = left.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, left.CheckCommerceGoalSpend(ctx, f))
	terminal := func(f ai.InvocationRecord, n int) ai.InvocationRecord {
		f.Outcome, f.OutputHash, f.UsageKnown = ai.InvocationUsageObservedFailed, "invalid-output", true
		f.FinishedAt = f.StartedAt.Add(time.Second)
		f.PromptTokens, f.CompletionTokens, f.TotalTokens = n, n, 2*n
		f.BillableUsage = &ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: int64(n), OutputText: int64(n)}
		return f
	}
	left.SetUsageSettler(rejectionSettlementFailure{GormModelInvocationRepository: repo, afterCommit: true})
	final := terminal(f, 3)
	require.Error(t, left.RecordInvocation(ctx, final))
	other.InvocationID = "other-after-count"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, other, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendPending)
	require.NoError(t, right.RecordInvocation(ctx, final))
	require.NoError(t, right.RecordInvocation(ctx, final))
	require.EqualValues(t, 9, read(f).SettledMicropoints)
	next := f
	next.InvocationID = "second-create"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, right.RecordInvocation(ctx, terminal(next, 1)))
	next.InvocationID = "third-create"
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient, "two 1-micro rounds spent the original USD grant even with 33 micropoints left")
	next.AgentRunID = "next-run"
	lower := grant
	lower.MaxMicropoints = 41
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, lower)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped, "12 actual plus 30 possible across Runs exceed the shared window")
	ok, err = right.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, right.RecordInvocation(ctx, terminal(next, 20)))
	over := read(next)
	require.EqualValues(t, 30, over.SettledMicropoints)
	require.EqualValues(t, 30, over.PlatformMicropoints)
	require.NoError(t, native.Exec("UPDATE ai_invocations SET shared_usage_observed_at=clock_timestamp()-interval '2 minutes' WHERE shared_dispatch_account IS NOT NULL").Error)
	ok, err = right.ClaimCommerceGoalInvocation(ctx, other, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped, "a confirmed overrun survives expiry of the ordinary spend window")
}
