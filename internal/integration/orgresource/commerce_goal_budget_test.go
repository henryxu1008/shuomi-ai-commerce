package orgresourceadapter

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func commerceFixture(t *testing.T, resource, native *gorm.DB) (*aistore.GormInvocationRecorder, *GormModelInvocationRepository, *modelTestAuthorizer, aicapability.InvocationRecord, aicapability.InvocationTaskBudget) {
	t.Helper()
	_, rec, repo, auth, f := modelPointFixtureWithDatabases(t, resource, native, time.Now().UTC().Truncate(time.Microsecond))
	f.InvocationID = "commerce-1"
	f.Operation = aicapability.OperationCommerceGoalDecision
	f.Capability = aicapability.CapabilityAIWorkbenchChatPlanning
	f.BillingMode = aicapability.ModelPlatformPoints
	f.ProviderID = "openai"
	f.RoutingKey = "platform-channel"
	f.OfficialTariff.Channel = "openai-direct"
	f.Currency = "USD"
	f.OfficialTariff.Currency = f.Currency
	f.PolicyVersion = f.OfficialTariff.PriceVersion
	f.PromptKey = aicapability.CommerceDecisionSchema
	f.PromptVersion = aicapability.CommerceDecisionPrompt
	f.CredentialReference = "credential-non-secret-reference"
	f.ConfigurationVersion = "frozen-v1"
	grant := aicapability.InvocationTaskBudget{MaxMicropoints: 45, Qualification: strings.Repeat("a", 64)}
	return rec, repo, auth, f, grant
}

func prepareCommerceDirect(t *testing.T, native *gorm.DB) *gorm.DB {
	t.Helper()
	columnType := "timestamptz"
	if native.Dialector.Name() == "sqlite" {
		columnType = "timestamp"
	}
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at "+columnType).Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
	if native.Dialector.Name() == "postgres" {
		db, err := gorm.Open(native.Dialector, &gorm.Config{Logger: native.Logger})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	return native
}
func TestCommerceGoalTaskDirectDebitAndOriginalReadback(t *testing.T) {
	runCommerceDirect(t, openSQLiteStore(t), openSQLiteStore(t), false)
}
func TestCommerceGoalIndependentClientsDirectDebitPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	runCommerceDirect(t, resource, native, true)
}

func runCommerceDirect(t *testing.T, resource, native *gorm.DB, parallel bool) {
	old, _, auth, f, grant := commerceFixture(t, resource, native)
	ctx := t.Context()
	f.SettlementVersion = aicapability.InvocationDirectSettlementV1
	_, err := old.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.Error(t, err, "an unprepared recorder must not fall back to a financial hold")
	prepared := prepareCommerceDirect(t, native)
	rec, err := aistore.NewDirectSettlementInvocationRecorder(prepared)
	require.NoError(t, err)
	otherRec, err := aistore.NewDirectSettlementInvocationRecorder(prepared.Session(&gorm.Session{NewDB: true}))
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, rec, auth)
	require.NoError(t, err)
	require.False(t, rec.CommerceGoalDirectPrepared())
	rec.SetUsageSettler(repo)
	require.True(t, rec.CommerceGoalDirectPrepared())
	otherRepo, err := NewGormModelInvocationRepository(resource.Session(&gorm.Session{NewDB: true}), TransactionConfig{}, otherRec, auth)
	require.NoError(t, err)
	otherRec.SetUsageSettler(otherRepo)
	unclaimed := f
	unclaimed.InvocationID = "ordinary-claim-instead"
	acquired, err := rec.ClaimInvocation(ctx, unclaimed)
	require.Error(t, err)
	require.False(t, acquired)
	present, err := rec.HasInvocationID(ctx, unclaimed.InvocationID)
	require.NoError(t, err)
	require.False(t, present)
	unclaimed.Operation = aicapability.OperationAIWorkbenchChatPlan
	acquired, err = rec.ClaimCommerceGoalInvocation(ctx, unclaimed, grant)
	require.Error(t, err)
	require.False(t, acquired)
	present, err = rec.HasInvocationID(ctx, unclaimed.InvocationID)
	require.NoError(t, err)
	require.False(t, present)

	read := func() aicapability.CommerceGoalUsage {
		u, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
		require.NoError(t, err)
		return u
	}
	checkAcct := func(available, consumed int64) {
		var b organizationResourceBucketRow
		require.NoError(t, resource.Take(&b).Error)
		require.Equal(t, []int64{available, 0, consumed}, []int64{b.Available, b.Reserved, b.Consumed})
		var count int64
		require.NoError(t, resource.Model(&organizationResourceReservationRow{}).Count(&count).Error)
		require.Zero(t, count)
		require.NoError(t, resource.Model(&organizationResourceEventRow{}).Where("reserved_delta<>0 OR reason IN ?", []string{"model_point_reserve", "model_point_released"}).Count(&count).Error)
		require.Zero(t, count)
		require.NoError(t, resource.Model(&organizationResourceOperationRow{}).Where("operation_type = ?", "model_point_reserve").Count(&count).Error)
		require.Zero(t, count)
	}
	next := f
	next.InvocationID = "commerce-2"
	type contender struct {
		f   aicapability.InvocationRecord
		ok  bool
		err error
	}
	if parallel {
		start := make(chan struct{})
		out := make(chan contender, 2)
		for _, v := range []struct {
			r *aistore.GormInvocationRecorder
			f aicapability.InvocationRecord
		}{{rec, f}, {otherRec, next}} {
			go func() {
				<-start
				ok, err := v.r.ClaimCommerceGoalInvocation(ctx, v.f, grant)
				out <- contender{v.f, ok, err}
			}()
		}
		close(start)
		first, second := <-out, <-out
		if first.err != nil {
			first, second = second, first
		}
		require.NoError(t, first.err)
		require.True(t, first.ok)
		require.False(t, second.ok)
		require.ErrorIs(t, second.err, aicapability.ErrSharedPlatformSendPending)
		f, next = first.f, second.f
	} else {
		ok, err := rec.ClaimCommerceGoalInvocation(ctx, f, grant)
		require.NoError(t, err)
		require.True(t, ok)
	}
	for _, bad := range []aicapability.InvocationTaskBudget{
		{MaxMicropoints: grant.MaxMicropoints + 1, Qualification: grant.Qualification},
		{MaxMicropoints: grant.MaxMicropoints, Qualification: strings.Repeat("b", 64)},
	} {
		_, err := rec.ClaimCommerceGoalInvocation(ctx, f, bad)
		require.Error(t, err)
	}
	if ok, err := rec.ClaimInvocation(ctx, f); err == nil || ok {
		t.Fatal("generic claim must not authorize a commerce goal")
	}
	gotGrant, err := rec.ReadCommerceGoalGrant(ctx, f)
	require.NoError(t, err)
	require.Equal(t, grant, gotGrant)
	wrong := f
	wrong.UserID = "wrong"
	_, err = rec.ReadCommerceGoalGrant(ctx, wrong)
	require.Error(t, err)
	original, err := rec.ReadModelInvocation(ctx, f.TenantID, f.InvocationID)
	require.NoError(t, err)
	page, err := rec.ReadModelPurposeInvocations(ctx, f.TenantID, f.UserID, f.MemberID, []string{f.InvocationID})
	require.NoError(t, err)
	require.Equal(t, []aicapability.InvocationRecord{original}, page, "point event purposes must use the same invocation as the detail")
	otherPage, err := rec.ReadModelPurposeInvocations(ctx, f.TenantID, f.UserID, "other-member", []string{f.InvocationID})
	require.NoError(t, err)
	require.Empty(t, otherPage)
	wire, err := json.Marshal(original)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "TaskBudget")
	require.NotContains(t, string(wire), grant.Qualification)
	for _, change := range []func(*aicapability.InvocationRecord){
		func(x *aicapability.InvocationRecord) { x.CredentialReference = "different" },
		func(x *aicapability.InvocationRecord) { x.OfficialTariff.PriceVersion = "changed" },
		func(x *aicapability.InvocationRecord) { x.ModelID = "different" },
		func(x *aicapability.InvocationRecord) { x.RoutingKey = "different" },
	} {
		x := f
		x.InvocationID = "next"
		change(&x)
		_, err := rec.ClaimCommerceGoalInvocation(ctx, x, grant)
		require.Error(t, err)
	}
	ok, err := rec.ClaimCommerceGoalInvocation(ctx, f, grant)
	require.False(t, ok)
	require.NoError(t, err)
	otherUser := f
	otherUser.UserID = "unrelated"
	ok, err = rec.ClaimCommerceGoalInvocation(ctx, otherUser, grant)
	require.False(t, ok)
	require.Error(t, err)
	otherUsage, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, "unrelated", f.MemberID, f.AgentRunID)
	require.NoError(t, err)
	require.Zero(t, otherUsage.Rounds)
	auth.err = aicapability.ErrTextBudgetInsufficient
	require.Error(t, rec.CheckCommerceGoalSpend(ctx, f))
	auth.err = nil
	require.NoError(t, rec.CheckCommerceGoalSpend(ctx, f))
	checkAcct(100, 0)
	require.Error(t, rec.ReserveAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, 20, f.StartedAt))
	require.Error(t, rec.ReleaseAIInvocationUsage(ctx, f.TenantID, f.InvocationID))
	checkAcct(100, 0)
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	require.False(t, ok)
	checkAcct(100, 0)
	u := read()
	require.Equal(t, 1, u.PendingRounds)
	require.Zero(t, u.AwaitingSettlementRounds)
	require.Zero(t, u.ActualMicropoints)
	term := func(f aicapability.InvocationRecord, p, o int) aicapability.InvocationRecord {
		f.Outcome = aicapability.InvocationUsageObservedFailed
		f.UsageKnown = true
		f.OutputHash = "invalid-output"
		f.FinishedAt = f.StartedAt.Add(time.Second)
		f.PromptTokens = p
		f.CompletionTokens = o
		f.TotalTokens = p + o
		f.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: int64(p), OutputText: int64(o)}
		return f
	}
	final := term(f, 3, 2)
	rec.SetUsageSettler(directSettlementWithoutReceipt{repo})
	require.Error(t, rec.RecordInvocation(ctx, final))
	checkAcct(100, 0)
	u = read()
	require.Equal(t, 1, u.PendingRounds)
	require.Equal(t, 1, u.AwaitingSettlementRounds)
	require.Empty(t, u.ConfirmedIDs)
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	rec.SetUsageSettler(lostDirectSettlementReply{repo})
	require.Error(t, rec.RecordInvocation(ctx, final))
	checkAcct(93, 7)
	require.Equal(t, []string{f.InvocationID}, read().ConfirmedIDs)
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	require.NoError(t, otherRec.RecordInvocation(ctx, final))
	checkAcct(93, 7)
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, next, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, otherRec.CheckCommerceGoalSpend(ctx, next))
	checkAcct(93, 7)
	// Simulate another consumer spending the balance after the last read.
	require.NoError(t, resource.Model(&organizationResourceBucketRow{}).Where("organization_id=?", f.TenantID).Update("available", 3).Error)
	final = term(next, 5, 4)
	require.NoError(t, otherRec.RecordInvocation(ctx, final))
	checkAcct(0, 10)
	auth.err = aicapability.ErrTextBudgetInsufficient // revoking spend does not erase existing message receipts
	u = read()
	require.Equal(t, 2, u.KnownRounds)
	require.ElementsMatch(t, []string{f.InvocationID, next.InvocationID}, u.ConfirmedIDs)
	require.Zero(t, u.PendingRounds)
	require.EqualValues(t, 20, u.ActualMicropoints)
	require.EqualValues(t, 10, u.SettledMicropoints)
	require.EqualValues(t, 10, u.PlatformMicropoints)
	auth.err = nil
	third := f
	third.InvocationID = "commerce-3"
	// Task has 25 left after actual usage, below the strict round maximum 30.
	require.NoError(t, resource.Model(&organizationResourceBucketRow{}).Where("organization_id=?", f.TenantID).Update("available", 100).Error)
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, third, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, aicapability.ErrTextBudgetInsufficient)
	checkAcct(100, 10)
	// An explicit provider overrun is billed as observed, but never at the
	// customer's expense beyond the bound they authorized before dispatch.
	over := f
	over.AgentRunID = "overrun-task"
	over.InvocationID = "overrun-1"
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, over, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, otherRec.CheckCommerceGoalSpend(ctx, over))
	require.NoError(t, otherRec.RecordInvocation(ctx, term(over, 20, 20)))
	overUsage, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, over.AgentRunID)
	require.NoError(t, err)
	require.Equal(t, []int64{60, 30, 30}, []int64{overUsage.ActualMicropoints, overUsage.SettledMicropoints, overUsage.PlatformMicropoints})
	over.InvocationID = "overrun-2"
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, over, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, aicapability.ErrTextBudgetInsufficient)
	checkAcct(70, 40)
	// A pre-send balance denial is terminal NotSent rather than debiting,
	// reserving, or subsequently releasing any point.
	require.NoError(t, resource.Model(&organizationResourceBucketRow{}).Where("organization_id=?", f.TenantID).Update("available", 0).Error)
	ns := f
	ns.AgentRunID = "no-spend"
	ns.InvocationID = "no-spend-1"
	ok, err = otherRec.ClaimCommerceGoalInvocation(ctx, ns, grant)
	require.NoError(t, err)
	require.True(t, ok)
	require.Error(t, otherRec.CheckCommerceGoalSpend(ctx, ns))
	ns.Outcome = aicapability.InvocationFailed
	ns.ErrorCode = "rejected_before_dispatch"
	ns.FinishedAt = ns.StartedAt.Add(time.Second)
	ns.UsageKnown = true
	require.NoError(t, otherRec.RecordInvocation(ctx, ns))
	noSend, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, ns.AgentRunID)
	require.NoError(t, err)
	require.Empty(t, noSend.ConfirmedIDs)
	require.Equal(t, 1, noSend.NotSentRounds)
	require.Equal(t, 1, noSend.KnownRounds)
	checkAcct(0, 40)
	// Corruption in the isolated owner fixture must not silently authorize a
	// new round or let another grant claim an old debit.
	dbrow := func() *gorm.DB { return native.Table("ai_invocations").Where("invocation_id=?", f.InvocationID) }
	var raw string
	require.NoError(t, dbrow().Pluck("official_tariff_json", &raw).Error)
	for _, bad := range []string{"null", strings.Replace(raw, "commerce-goal-budget-v1", "commerce-goal-budget-v2", 1), strings.Replace(raw, grant.Qualification, "broken", 1)} {
		require.NotEqual(t, raw, bad)
		require.NoError(t, dbrow().UpdateColumn("official_tariff_json", bad).Error)
		_, err = rec.ReadCommerceGoalGrant(ctx, f)
		require.Error(t, err)
		ok, err = rec.ClaimCommerceGoalInvocation(ctx, third, grant)
		require.Error(t, err)
		require.False(t, ok)
		require.Error(t, repo.ConfirmDirectModelSettlement(ctx, f.TenantID, f.InvocationID))
	}
	otherGrant := strings.Replace(raw, grant.Qualification, strings.Repeat("e", 64), 1)
	require.NoError(t, dbrow().UpdateColumn("official_tariff_json", otherGrant).Error)
	require.Error(t, repo.ConfirmDirectModelSettlement(ctx, f.TenantID, f.InvocationID), "a syntactically valid but different grant cannot claim this existing debit")
	require.NoError(t, dbrow().UpdateColumn("official_tariff_json", raw).Error)
	require.NoError(t, repo.ConfirmDirectModelSettlement(ctx, f.TenantID, f.InvocationID))
	checkAcct(0, 40)
}
func TestCommerceGoalOwnedUsageNeverReservesPlatformPoints(t *testing.T) {
	resource, native := openSQLiteStore(t), openSQLiteStore(t)
	rec, repo, _, f, grant := commerceFixture(t, resource, native)
	f.BillingMode = aicapability.ModelUsageOnly
	grant.MaxMicropoints = 0
	f.Currency = ""
	f.OfficialTariff = aicapability.OfficialModelTariff{}
	f.RoutingKey = aicapability.ScopedCommandID("um-", "owned", "org", "actor", "model")
	f.PolicyVersion = "openai-text-v1"
	acq, err := rec.ClaimCommerceGoalInvocation(t.Context(), f, grant)
	require.True(t, acq)
	require.NoError(t, err)
	another := f
	another.InvocationID = "owned-next"
	ok, err := rec.ClaimCommerceGoalInvocation(t.Context(), another, grant)
	require.False(t, ok)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
	require.Error(t, repo.ReserveAIInvocationUsage(t.Context(), f.TenantID, f.MemberID, f.InvocationID, 20, f.StartedAt))
	f.Outcome = aicapability.InvocationSucceeded
	f.UsageKnown = true
	f.FinishedAt = f.StartedAt.Add(time.Second)
	f.OutputHash = "fixture-output"
	f.PromptTokens = 3
	f.CompletionTokens = 2
	f.TotalTokens = 5
	f.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: f.PolicyVersion, Complete: true, InputText: 3, OutputText: 2}
	require.NoError(t, rec.RecordInvocation(t.Context(), f))
	u, err := repo.ReadCommerceGoalUsage(t.Context(), f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
	require.NoError(t, err)
	require.Equal(t, 1, u.KnownRounds)
	require.Zero(t, u.SettledMicropoints)
	require.Zero(t, u.PlatformMicropoints)
	require.Equal(t, []string{f.InvocationID}, u.ConfirmedIDs)
	ok, err = rec.ClaimCommerceGoalInvocation(t.Context(), another, grant)
	require.NoError(t, err)
	require.True(t, ok)
	var count int64
	require.NoError(t, resource.Model(&organizationResourceReservationRow{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestCommerceGoalFirstGrantRaceAndZeroSettlementPostgres(t *testing.T) {
	resource, native := rejectionPostgresDatabases(t)
	_, _, auth, f, grant := commerceFixture(t, resource, native)
	f.SettlementVersion = aicapability.InvocationDirectSettlementV1
	prepared := prepareCommerceDirect(t, native)
	rec, err := aistore.NewDirectSettlementInvocationRecorder(prepared)
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, rec, auth)
	require.NoError(t, err)
	rec.SetUsageSettler(repo)
	x := f
	b := grant
	b.MaxMicropoints = 80
	x.InvocationID = "competing-grant"
	ctx := t.Context()
	start := make(chan struct{})
	type claimResult struct {
		f   aicapability.InvocationRecord
		ok  bool
		err error
	}
	results := make(chan claimResult, 2)
	for _, v := range []aicapability.InvocationRecord{f, x} {
		g := grant
		if v.InvocationID == x.InvocationID {
			g = b
		}
		go func() {
			<-start
			ok, err := rec.ClaimCommerceGoalInvocation(ctx, v, g)
			results <- claimResult{v, ok, err}
		}()
	}
	close(start)
	a, bad := <-results, <-results
	if a.err != nil {
		a, bad = bad, a
	}
	require.NoError(t, a.err)
	require.True(t, a.ok)
	require.Error(t, bad.err)
	require.False(t, bad.ok)
	f = a.f
	require.NoError(t, repo.CheckCommerceGoalSpend(ctx, f))
	f.Outcome = aicapability.InvocationSucceeded
	f.FinishedAt = f.StartedAt.Add(time.Second)
	f.UsageKnown = true
	f.OutputHash = "observed"
	f.BillableUsage = &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true}
	require.NoError(t, rec.RecordInvocation(ctx, f))
	u, err := repo.ReadCommerceGoalUsage(ctx, f.TenantID, f.UserID, f.MemberID, f.AgentRunID)
	require.NoError(t, err)
	require.Equal(t, 1, u.KnownRounds)
	require.Zero(t, u.PendingRounds)
	require.Zero(t, u.SettledMicropoints)
	require.Zero(t, u.NotSentRounds)
}
