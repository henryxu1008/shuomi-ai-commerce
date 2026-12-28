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
)

func ownedTestFixture() ai.InvocationRecord {
	f := textTestFixture()
	f.BillingMode = ai.ModelUsageOnly
	f.Operation, f.Capability, f.PromptVersion = ai.OperationOwnedTextVerification, ai.CapabilityOwnedTextVerification, ai.OwnedTextTestVersion
	p := f.PlatformVerification
	p.Account = ai.OwnedTextTestAccount(f.TenantID, f.ProviderID)
	p.TextTest.Owned = &ai.OwnedTextTestEvidence{Template: credential.OfficialMiniTemplate, InferenceSHA: p.EndpointSHA, Snapshot: f.ModelID, MaxInput: 272000, SourceSHA: strings.Repeat("a", 64)}
	f.InvocationID = ai.OwnedTextTestInvocationID(f.TenantID, p.TextTest.RequestKey)
	return f
}

func TestBoundedCommerceProofBindsExactAccountAndOrigin(t *testing.T) {
	for _, owned := range []bool{false, true} {
		for _, channel := range append(providerpreset.Templates(), providerpreset.PlatformBailianTextSetup, providerpreset.PlatformGRSaiTextSetup) {
			d, ok := providerpreset.PlatformTextProfile(channel)
			f := textTestFixture()
			if owned {
				f = ownedTestFixture()
			}
			f.ProviderID, f.ModelID, f.Currency = d.BillingService, "future-model", d.Currency
			f.MaximumPromptTokens, f.MaximumCompletionTokens = ai.CommerceActionTestInput, ai.CommerceActionTestOutput
			p := f.PlatformVerification
			q := p.TextTest
			q.Ability = ai.CommerceActionTestAbilityV2
			endpoint, infer := d.BaseURL(), d.BaseURL()
			template := "registered-text"
			if !ok {
				require.Equal(t, providerpreset.PlatformBailianTextSetup, channel)
				f.ProviderID, f.Currency = "bailian", "CNY"
				endpoint = credential.EnterpriseBailianCatalogBase("llm-test")
				infer = credential.EnterpriseBailianInferenceBase(endpoint)
				if owned {
					channel = credential.EnterpriseBailianCatalog
				} else {
					endpoint = infer
					template = channel
				}
			}
			p.EndpointSHA = verificationSchemaDigest(endpoint)
			e := &ai.OwnedTextTestEvidence{Template: template, InferenceSHA: verificationSchemaDigest(infer), Snapshot: f.ModelID, MaxInput: 32000, SourceSHA: strings.Repeat("c", 64)}
			e.CommerceCapacity = ai.NewBoundedCommerceCapacity(f.ProviderID, channel, f.ModelID, p.EndpointSHA, e.InferenceSHA, f.Currency, e.SourceSHA, e.MaxInput, f.StartedAt)
			if owned {
				p.Account = ai.OwnedTextTestAccount(f.TenantID, f.ProviderID)
				e.Template, q.Owned, f.PolicyVersion = channel, e, ai.OwnedCommerceActionTestPolicyV2
			} else {
				p.Account = ai.TextTestAccount(f.ProviderID)
				q.PlatformCommerce, f.PolicyVersion = e, ai.PlatformCommerceActionTestPolicy
			}
			q.WorstMicros, ok = ai.TextTestCost(f.MaximumPromptTokens, f.MaximumCompletionTokens, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
			require.True(t, ok)
			if f.ProviderID != "bailian" && !d.SupportsBoundedCommerce() {
				require.Error(t, validateTextTestUsage(f), channel)
				continue
			}
			require.NoError(t, validateTextTestUsage(f), channel)
			original := invocationRowFromRecord(f)
			finishTextTest(&f)
			q.InputCount = 0
			row := invocationRowFromRecord(f)
			require.True(t, samePointDispatchMetadata(original, row))
			got, err := validateModelFact(row)
			require.NoError(t, err)
			require.Equal(t, f.PlatformVerification, got.PlatformVerification)
			for _, mutate := range []func(){
				func() { q.InputCount++ },
				func() { q.Ability = ai.CommerceActionTestAbility },
				func() { e.Template = "wrong-owner" },
				func() { e.Snapshot = "wrong-model" },
				func() { e.CommerceCapacity.Channel = "wrong-channel" },
				func() { e.CommerceCapacity = ai.CommerceModelCapacity{} },
				func() { e.InferenceSHA = strings.Repeat("a", 64) },
				func() { f.MaximumCompletionTokens++ },
				func() { f.PolicyVersion = "wrong-policy" },
				func() { p.EndpointSHA = strings.Repeat("b", 64) },
			} {
				oldF, oldP, oldQ, oldE := f, *p, *q, *e
				mutate()
				require.Error(t, validateTextTestUsage(f), channel)
				f, *p, *q, *e = oldF, oldP, oldQ, oldE
			}
		}
	}
}

func TestStrictPlatformReceiptIsNotOwnedOrOrdinaryText(t *testing.T) {
	newFact := func() ai.InvocationRecord {
		f := textTestFixture()
		f.ModelID = "new-registered-text"
		f.MaximumPromptTokens, f.MaximumCompletionTokens = ai.CommerceActionTestInput, ai.CommerceActionTestOutput
		f.PolicyVersion = ai.PlatformCommerceActionTestPolicy
		q := f.PlatformVerification.TextTest
		q.Ability = ai.CommerceActionTestAbilityV2
		q.PlatformCommerce = &ai.OwnedTextTestEvidence{Template: "registered-text", InferenceSHA: f.PlatformVerification.EndpointSHA, Snapshot: f.ModelID, MaxInput: 272000, SourceSHA: strings.Repeat("b", 64)}
		q.WorstMicros, _ = ai.TextTestCost(f.MaximumPromptTokens, f.MaximumCompletionTokens, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
		return f
	}
	f := newFact()
	require.NoError(t, validateTextTestUsage(f))
	f.PlatformVerification.TextTest.InputCount = 10
	initial := invocationRowFromRecord(f)
	finishTextTest(&f)
	row := invocationRowFromRecord(f)
	require.True(t, samePointDispatchMetadata(initial, row))
	got, err := validateModelFact(row)
	require.NoError(t, err)
	require.Equal(t, f.PlatformVerification, got.PlatformVerification)
	got.PlatformVerification.TextTest.PlatformCommerce.Snapshot = "new-snapshot"
	require.False(t, samePointDispatchMetadata(initial, invocationRowFromRecord(got)))
	for _, mutate := range []func(*ai.InvocationRecord, *ai.TextTestEvidence){
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { q.Owned = q.PlatformCommerce },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { q.PlatformCommerce = nil },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { q.Ability = "" },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { q.Ability = ai.CommerceActionTestAbility },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) {
			q.PlatformCommerce.InferenceSHA = strings.Repeat("c", 64)
		},
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) {
			q.PlatformCommerce.CommerceCapacity.Snapshot = f.ModelID
		},
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) {
			f.PolicyVersion = ai.OwnedCommerceActionTestPolicyV2
		},
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { f.BillingMode = ai.ModelUsageOnly },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { f.MaximumPromptTokens++ },
		func(f *ai.InvocationRecord, q *ai.TextTestEvidence) { q.ReplyOK = false },
	} {
		bad := newFact()
		finishTextTest(&bad)
		mutate(&bad, bad.PlatformVerification.TextTest)
		require.Error(t, validateTextTestUsage(bad))
	}
}

func TestOwnedTextTestEvidenceIsDistinctAndImmutable(t *testing.T) {
	f := ownedTestFixture()
	ctx := t.Context()
	r := NewGormInvocationRecorder(textTestLedger(t))
	require.NoError(t, validateTextTestUsage(f))
	require.Error(t, validatePlatformProbeUsage(f))
	require.NotEqual(t, ai.TextTestInvocationID(f.PlatformVerification.TextTest.RequestKey), f.InvocationID)
	require.NotEqual(t, ai.OwnedTextTestInvocationID("other", f.PlatformVerification.TextTest.RequestKey), f.InvocationID)
	ok, err := r.ClaimInvocation(ctx, f)
	require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
	require.False(t, ok)
	require.Error(t, r.RecordInvocation(ctx, f))
	ok, err = r.ClaimTextTest(ctx, f, func(context.Context) bool { return true })
	require.Error(t, err)
	require.False(t, ok)
	f.PlatformVerification.TextTest.InputCount = 10
	original := invocationRowFromRecord(f)
	finishTextTest(&f)
	row := invocationRowFromRecord(f)
	require.True(t, samePointDispatchMetadata(original, row))
	got, err := validateModelFact(row)
	require.NoError(t, err)
	require.Equal(t, f.PlatformVerification, got.PlatformVerification)
	got.PlatformVerification.TextTest.Owned.MaxInput--
	require.False(t, samePointDispatchMetadata(original, invocationRowFromRecord(got)))
	for _, change := range []func(*ai.InvocationRecord){
		func(f *ai.InvocationRecord) { f.PlatformVerification.Account = ai.TextTestAccount("openai") },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Owned = nil },
		func(f *ai.InvocationRecord) {
			f.PlatformVerification.TextTest.Owned.InferenceSHA = strings.Repeat("b", 64)
		},
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Owned.Snapshot = "alias" },
		func(f *ai.InvocationRecord) { f.TenantID = "other" },
		func(f *ai.InvocationRecord) { f.BillingMode = ai.ModelPlatformVerification },
		func(f *ai.InvocationRecord) { f.PromptVersion = ai.TextTestVersion },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ReplyOK = false },
	} {
		bad := ownedTestFixture()
		finishTextTest(&bad)
		change(&bad)
		require.Error(t, validateUsage(bad))
	}
}

func TestOwnedTextTestBudgetAndReadIsolation(t *testing.T) {
	db := textTestLedger(t)
	f := ownedTestFixture()
	finishTextTest(&f)
	row := invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	now := f.StartedAt.Add(time.Second)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?,shared_usage_observed_at=?", f.PlatformVerification.Account, now).Error)
	r := NewGormInvocationRecorder(db)
	ctx := t.Context()
	_, found, err := r.FindOwnedTextTest(ctx, f.TenantID, f.MemberID, f.InvocationID)
	require.NoError(t, err)
	require.True(t, found)
	for _, s := range [][2]string{{"other", f.MemberID}, {f.TenantID, "other"}} {
		_, found, err = r.FindOwnedTextTest(ctx, s[0], s[1], f.InvocationID)
		require.NoError(t, err)
		require.False(t, found)
	}
	_, found, err = r.FindPlatformVerificationInvocation(ctx, f.TenantID, f.MemberID, f.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)
	_, found, err = r.FindInvocation(ctx, f.TenantID, f.MemberID, f.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)
	records, err := r.ListOwnedModelUsage(ctx, f.TenantID, f.UserID, f.MemberID, time.Time{}, "", 25)
	require.NoError(t, err)
	require.Empty(t, records)
	next := ownedTestFixture()
	next.MemberID = "second"
	next.PlatformVerification.ConnectionID = ai.ScopedCommandID("uc-", "different", f.TenantID, "actor", "second")
	next.PlatformVerification.TextTest.CredentialRevision++
	next.PlatformVerification.TextTest.WorstMicros = 9987
	require.ErrorIs(t, checkTextTestBudget(db, next, now), ErrOpenAITextProbeBudget)
	require.NoError(t, checkTextTestBudget(db, next, now.Add(time.Minute+time.Second)))
	require.NoError(t, db.Exec("UPDATE ai_invocations SET outcome = ?", ai.InvocationDispatched).Error)
	require.ErrorIs(t, checkTextTestBudget(db, next, now.Add(time.Hour)), ai.ErrPlatformVerificationPayerBusy)
	require.NoError(t, checkTextTestBudget(db, textTestFixture(), now))
	next.PlatformVerification.Account = ai.OwnedTextTestAccount("other", next.ProviderID)
	require.NoError(t, checkTextTestBudget(db, next, now))
}

func TestOwnedBeijingTestDoesNotSharePlatformPayer(t *testing.T) {
	f := ownedTestFixture()
	f.ProviderID, f.Currency, f.ModelID = "bailian", "CNY", "future-text-model"
	f.MaximumPromptTokens, f.MaximumCompletionTokens = 4096, 42
	p := f.PlatformVerification
	p.Account = ai.OwnedTextTestAccount(f.TenantID, f.ProviderID)
	base := credential.EnterpriseBailianCatalogBase("llm-fixture")
	p.EndpointSHA = verificationSchemaDigest(base)
	q := p.TextTest
	q.WorstMicros = 3261
	q.Owned.Template, q.Owned.Snapshot = credential.EnterpriseBailianCatalog, ""
	q.Owned.InferenceSHA = p.EndpointSHA
	require.Error(t, validateTextTestUsage(f))
	q.Owned.InferenceSHA = verificationSchemaDigest(credential.EnterpriseBailianInferenceBase(base))
	require.NoError(t, validateTextTestUsage(f))
	db := textTestLedger(t)
	platform := textTestFixture()
	platform.ProviderID = f.ProviderID
	platform.PlatformVerification.Account = ai.TextTestAccount(f.ProviderID)
	row := invocationRowFromRecord(platform)
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?", platform.PlatformVerification.Account).Error)
	require.ErrorIs(t, checkTextTestBudget(db, platform, f.StartedAt), ai.ErrPlatformVerificationPayerBusy)
	require.NoError(t, checkTextTestBudget(db, f, f.StartedAt))
	row = invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=? WHERE invocation_id=?", p.Account, f.InvocationID).Error)
	require.ErrorIs(t, checkTextTestBudget(db, f, f.StartedAt), ai.ErrPlatformVerificationPayerBusy)
}
