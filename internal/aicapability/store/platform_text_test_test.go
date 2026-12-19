package store

import (
	"context"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlatformPresetLedgerRequiresFrozenOriginCurrencyAndLimit(t *testing.T) {
	for _, id := range providerpreset.Templates() {
		profile, ok := providerpreset.PlatformTextProfile(id)
		if !ok {
			continue
		}
		f := textTestFixture()
		f.ProviderID, f.Currency, f.ModelID = profile.BillingService, profile.Currency, "new-text-2027"
		f.MaximumPromptTokens, f.MaximumCompletionTokens = 1024, 128
		p := f.PlatformVerification
		p.Account = ai.TextTestAccount(f.ProviderID)
		p.EndpointSHA = verificationSchemaDigest(profile.BaseURL())
		q := p.TextTest
		q.WorstMicros, ok = ai.TextTestCost(1024, 128, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
		require.True(t, ok)
		require.NoError(t, validatePlatformProbeUsage(f), id)
		f.Currency = map[string]string{"USD": "CNY", "CNY": "USD"}[profile.Currency]
		require.Error(t, validatePlatformProbeUsage(f))
		f.Currency = profile.Currency
		p.EndpointSHA = verificationSchemaDigest(credential.OfficialOpenAIBaseURL)
		require.Error(t, validatePlatformProbeUsage(f))
		p.EndpointSHA = verificationSchemaDigest(profile.BaseURL())
		q.InputMicros = 1_000_000_000
		q.WorstMicros, ok = ai.TextTestCost(1024, 128, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
		require.True(t, ok)
		require.Error(t, validatePlatformProbeUsage(f))
	}
}

func textTestFixture() ai.InvocationRecord {
	now := time.Now().UTC().Truncate(time.Microsecond)
	key := "00112233-4455-4677-8899-aabbccddeeff"
	offer := ai.ScopedCommandID("oaip-offer-", "offer", "organization", "actor", key)
	return ai.InvocationRecord{
		InvocationID: ai.TextTestInvocationID(key), TenantID: "organization", UserID: "actor", MemberID: "member",
		StartedAt: now, BillingMode: ai.ModelPlatformVerification, Outcome: ai.InvocationDispatched, Attempt: 1,
		Capability: ai.CapabilityPlatformModelVerification, Operation: ai.OperationPlatformModelVerification,
		ModelID: ai.OpenAIFixedMiniDiagnosticModel, ProviderID: "openai", Currency: "USD",
		CredentialReference: "channel-credential-v1:fixture", InputHash: strings.Repeat("a", 64),
		PromptVersion: ai.TextTestVersion, PolicyVersion: "test-prices-v1", ConfigurationVersion: "model-registration-v1",
		MaximumPromptTokens: 128, MaximumCompletionTokens: 32,
		PlatformVerification: &ai.PlatformVerificationEvidence{
			Reference: offer, ClaimRevision: offer, PriceID: offer, Account: ai.TextTestAccount("openai"),
			ConnectionID: ai.ScopedCommandID("uc-", "owner", credential.PlatformOwner, "actor", "fixture"),
			EndpointSHA:  verificationSchemaDigest(credential.OfficialOpenAIBaseURL),
			TextTest: &ai.TextTestEvidence{RequestKey: key, Project: "project", OfferID: offer,
				CredentialRevision: 1, RegistrationRevision: 1, Expires: now.Add(time.Minute),
				InputMicros: 750000, OutputMicros: 4500000, CachedMicros: 75000, WorstMicros: 240},
		},
	}
}

func TestTextTestCannotBypassClaim(t *testing.T) {
	ctx := context.Background()
	f := textTestFixture()
	require.NoError(t, validatePlatformProbeUsage(f))
	r := NewGormInvocationRecorder(newInvocationLedgerDB(t))
	ok, err := r.ClaimInvocation(ctx, f)
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
	ok, err = r.ClaimTextTest(ctx, f, func(context.Context) bool { return true })
	require.False(t, ok)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
	require.Error(t, r.RecordInvocation(ctx, f))
}

func finishTextTest(f *ai.InvocationRecord) {
	p := f.PlatformVerification
	p.Sent, p.Passed = true, true
	p.TextTest.ReplyOK = true
	p.TextTest.InputCount = 10
	p.TextTest.CachedTokens = 5
	f.Outcome = ai.InvocationSucceeded
	f.FinishedAt = f.StartedAt.Add(time.Second)
	f.UsageKnown = true
	f.PromptTokens, f.CompletionTokens, f.TotalTokens = 10, 2, 12
	f.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 10, OutputText: 2}
}

func TestTextTestFrozenEvidenceAndObservedUsage(t *testing.T) {
	f := textTestFixture()
	zero := invocationRowFromRecord(f)
	f.PlatformVerification.TextTest.InputCount = 10
	initial := invocationRowFromRecord(f)
	finishTextTest(&f)
	require.NoError(t, validatePlatformProbeUsage(f))
	final := invocationRowFromRecord(f)
	require.False(t, samePointDispatchMetadata(zero, final))
	require.True(t, samePointDispatchMetadata(initial, final))
	receipt, err := validateModelFact(final)
	require.NoError(t, err)
	require.Equal(t, f.PlatformVerification, receipt.PlatformVerification)
	receipt.PlatformVerification.TextTest.CachedMicros++
	require.False(t, samePointDispatchMetadata(initial, invocationRowFromRecord(receipt)))
	for _, mutate := range []func(*ai.InvocationRecord){
		func(f *ai.InvocationRecord) {
			f.PlatformVerification.TextTest.RequestKey = "00112233-4455-4677-8899-aabbccddee00"
		},
		func(f *ai.InvocationRecord) { f.PlatformVerification.OpenAI = &ai.OpenAITextProbeEvidence{} },
		func(f *ai.InvocationRecord) {
			f.PlatformVerification.BailianPlain = &ai.BailianPlainChatVerificationEvidence{}
		},
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.WorstMicros-- },
		func(f *ai.InvocationRecord) { f.MaximumCompletionTokens++ },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.CachedTokens = 20 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.InputCount = 0 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.InputCount = 129 },
		func(f *ai.InvocationRecord) { f.Currency = "CNY" },
		func(f *ai.InvocationRecord) { f.PlatformVerification.Passed = false },
		func(f *ai.InvocationRecord) { f.PlatformVerification.EndpointSHA = strings.Repeat("c", 64) },
		func(f *ai.InvocationRecord) { f.BillableUsage.InputText++ },
		func(f *ai.InvocationRecord) { f.OutputHash = "reply" },
		func(f *ai.InvocationRecord) { f.UserID = "" },
		func(f *ai.InvocationRecord) { f.BillingMode = ai.ModelPlatformPoints },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Expires = f.StartedAt },
	} {
		invalid := textTestFixture()
		finishTextTest(&invalid)
		mutate(&invalid)
		require.ErrorIs(t, validatePlatformProbeUsage(invalid), ai.ErrInvalidInvocationUsage)
	}
}

func TestTextTestCountMustCommitBeforeGeneration(t *testing.T) {
	db := textTestLedger(t)
	f := textTestFixture()
	row := invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?", f.PlatformVerification.Account).Error)
	r := NewGormInvocationRecorder(db)
	require.ErrorIs(t, r.CommitTextTestCount(t.Context(), f, 10, func(context.Context) bool { return true }), ai.ErrSharedPlatformSendStopped)
	r.sharedPlatformDispatch = true
	final := f
	probe := *f.PlatformVerification
	evidence := *probe.TextTest
	probe.TextTest = &evidence
	final.PlatformVerification = &probe
	finishTextTest(&final)
	require.ErrorContains(t, r.RecordInvocation(t.Context(), final), "frozen billing identity conflict")
	for _, n := range []int64{-1, 0, 129} {
		require.ErrorIs(t, r.CommitTextTestCount(t.Context(), f, n, func(context.Context) bool { return true }), ai.ErrSharedPlatformSendStopped)
	}
	commit := func(origin ai.InvocationRecord, n int64) error {
		return db.Transaction(func(tx *gorm.DB) error { return commitTextTestCountRow(tx, origin, n) })
	}
	changed := f
	changed.InputHash = strings.Repeat("e", 64)
	require.Error(t, commit(changed, 10))
	require.NoError(t, commit(f, 10))
	require.Zero(t, f.PlatformVerification.TextTest.InputCount)
	require.Error(t, commit(f, 10))
	require.Error(t, commit(f, 11))
	frozen, found, err := r.FindPlatformVerificationInvocation(t.Context(), f.TenantID, f.MemberID, f.InvocationID, f.InputHash)
	require.NoError(t, err)
	require.True(t, found)
	require.EqualValues(t, 10, frozen.PlatformVerification.TextTest.InputCount)
	require.False(t, frozen.PlatformVerification.Sent)
	require.Equal(t, ai.InvocationDispatched, frozen.Outcome)
	before := invocationRowFromRecord(frozen)
	require.True(t, samePointDispatchMetadata(before, invocationRowFromRecord(final)))
	frozen.PlatformVerification.Sent = true
	frozen.ErrorCode = "probe_unknown"
	require.NoError(t, validateTextTestUsage(frozen))
	require.True(t, samePointDispatchMetadata(before, invocationRowFromRecord(frozen)))
	frozen.PlatformVerification.Sent = false
	frozen.ErrorCode = "rejected_before_dispatch"
	frozen.Outcome = ai.InvocationFailed
	frozen.FinishedAt = f.StartedAt.Add(time.Second)
	require.NoError(t, validateTextTestUsage(frozen))
	require.True(t, samePointDispatchMetadata(before, invocationRowFromRecord(frozen)))
	frozen.PlatformVerification.TextTest.InputCount = 0
	require.False(t, samePointDispatchMetadata(before, invocationRowFromRecord(frozen)))
}
func TestTextTestUnknownAndRejected(t *testing.T) {
	f := textTestFixture()
	f.PlatformVerification.Sent = true
	f.PlatformVerification.TextTest.InputCount = 9
	f.ErrorCode = "probe_unknown"
	require.NoError(t, validatePlatformProbeUsage(f))
	f.ErrorCode = "rejected_before_dispatch"
	require.Error(t, validatePlatformProbeUsage(f))
	f.PlatformVerification.Sent = false
	f.Outcome = ai.InvocationFailed
	f.FinishedAt = f.StartedAt.Add(time.Second)
	require.NoError(t, validatePlatformProbeUsage(f))
	f.PlatformVerification.TextTest.InputCount = 0
	f.ErrorCode = "input-count-failed"
	require.NoError(t, validatePlatformProbeUsage(f))
	f.ErrorCode = "upstream raw error"
	require.Error(t, validatePlatformProbeUsage(f))
}
func TestTextTestObservedFailure(t *testing.T) {
	f := textTestFixture()
	finishTextTest(&f)
	f.PlatformVerification.Passed = false
	f.PlatformVerification.TextTest.ReplyOK = false
	f.Outcome = ai.InvocationUsageObservedFailed
	f.ErrorCode = "probe_truncated"
	require.NoError(t, validatePlatformProbeUsage(f))
	f.CompletionTokens, f.TotalTokens, f.BillableUsage.OutputText = 33, 43, 33
	require.Error(t, validatePlatformProbeUsage(f))
	f.ErrorCode = "probe_usage_bound_exceeded"
	require.NoError(t, validatePlatformProbeUsage(f))
}
func TestTextTestBeijingAndFutureModels(t *testing.T) {
	f := textTestFixture()
	f.ModelID = "future-text-model"
	f.MaximumCompletionTokens = 192
	q := f.PlatformVerification.TextTest
	q.WorstMicros = 960
	require.NoError(t, validatePlatformProbeUsage(f))
	f.Currency, f.ProviderID = "CNY", "bailian"
	f.PlatformVerification.Account = ai.TextTestAccount("bailian")
	f.PlatformVerification.EndpointSHA = strings.Repeat("c", 64)
	f.MaximumPromptTokens, f.MaximumCompletionTokens = 4096, 42
	q.WorstMicros = 3261
	require.NoError(t, validatePlatformProbeUsage(f))
	q.InputMicros = 20_000_000
	q.WorstMicros = 82_109
	require.Error(t, validatePlatformProbeUsage(f))
}

// This in-memory fixture mirrors the existing Postgres verification extension.
func textTestLedger(t *testing.T) *gorm.DB {
	t.Helper()
	db := newInvocationLedgerDB(t)
	var definition string
	require.NoError(t, db.Raw("SELECT sql FROM sqlite_master WHERE type='table' AND name='ai_invocations'").Scan(&definition).Error)
	require.NoError(t, db.Exec("ALTER TABLE ai_invocations RENAME TO original_ledger").Error)
	require.NoError(t, db.Exec(strings.Replace(definition, "'usage_only'", "'usage_only','platform_verification'", 1)).Error)
	for _, column := range []string{"shared_dispatch_account TEXT", "shared_usage_observed_at DATETIME", "settlement_due_at DATETIME"} {
		require.NoError(t, db.Exec("ALTER TABLE ai_invocations ADD COLUMN "+column).Error)
	}
	return db
}

func TestTextTestBudgetAndOriginalReceipt(t *testing.T) {
	db := textTestLedger(t)
	f := textTestFixture()
	now := f.StartedAt.Add(time.Second)
	finishTextTest(&f)
	row := invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	mark := func(account string, at time.Time) {
		require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?,shared_usage_observed_at=?", account, at).Error)
	}
	mark(f.PlatformVerification.Account, now)
	r := NewGormInvocationRecorder(db)
	old, found, err := r.FindPlatformVerificationInvocation(t.Context(), f.TenantID, f.MemberID, f.InvocationID, "")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, f.PlatformVerification, old.PlatformVerification)
	_, found, err = r.FindPlatformVerificationInvocation(t.Context(), f.TenantID, "other-member", f.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = r.FindInvocation(t.Context(), f.TenantID, f.MemberID, f.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)

	// 5 ordinary input, 5 cached, 2 output cost 13.125 micros rounded to 14.
	next := textTestFixture()
	next.PlatformVerification.TextTest.WorstMicros = 9986
	require.NoError(t, checkTextTestBudget(db, next, now))
	next.PlatformVerification.TextTest.WorstMicros++
	require.ErrorIs(t, checkTextTestBudget(db, next, now), ErrOpenAITextProbeBudget)
	require.NoError(t, checkTextTestBudget(db, next, now.Add(time.Minute+time.Second)))
	require.NoError(t, db.Exec("UPDATE ai_invocations SET settlement_due_at=?", now).Error)
	require.ErrorIs(t, checkTextTestBudget(db, next, now.Add(time.Minute+time.Second)), ai.ErrPlatformVerificationPayerBusy)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET settlement_due_at=NULL").Error)
	mark("elsewhere", now)
	require.NoError(t, checkTextTestBudget(db, next, now))
	mark(f.PlatformVerification.Account, now.Add(-time.Hour))
	require.NoError(t, db.Exec("UPDATE ai_invocations SET error_code='probe_usage_bound_exceeded'").Error)
	require.ErrorIs(t, checkTextTestBudget(db, next, now), ai.ErrPlatformVerificationPayerBusy)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET error_code='',outcome=?", ai.InvocationDispatched).Error)
	require.ErrorIs(t, checkTextTestBudget(db, next, now), ai.ErrPlatformVerificationPayerBusy)
}

func TestTextTestLegacyBeijingPayerPending(t *testing.T) {
	db := textTestLedger(t)
	f := textTestFixture()
	f.ProviderID = "bailian"
	f.PlatformVerification.Account = ai.TextTestAccount("bailian")
	row := invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account='earlier-beijing-payer'").Error)
	require.ErrorIs(t, checkTextTestBudget(db, f, f.StartedAt), ai.ErrPlatformVerificationPayerBusy)
	require.NoError(t, checkTextTestBudget(db, textTestFixture(), f.StartedAt))
}
