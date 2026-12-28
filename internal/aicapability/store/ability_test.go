package store

import (
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func imageProbe(ability string, owned bool) (ai.InvocationRecord, cred.Metadata) {
	f := textTestFixture()
	org := cred.PlatformOwner
	if owned {
		f = ownedTestFixture()
		org = f.TenantID
	}
	p := f.PlatformVerification
	q := p.TextTest
	m := cred.Metadata{OrganizationID: org, ConnectionID: p.ConnectionID, Provider: "bailian", Region: "cn-beijing",
		Channel: cred.EnterpriseBailianCatalog, BaseURL: cred.EnterpriseBailianCatalogBase("llm-fixture"), Account: "default", Revision: 1, Enabled: true, KeyPresent: true}
	if !owned {
		m.Channel = "platform-bailian-text-setup-v1"
		m.BaseURL = cred.EnterpriseBailianInferenceBase(m.BaseURL)
	}
	m = m.WithIdentity()
	f.ProviderID, f.Currency, f.ModelID, f.CredentialReference = m.Provider, "CNY", "future-model", m.Reference
	p.EndpointSHA = m.EndpointDigest
	q.Ability, q.RequestKey = ability, uuid.NewString()
	f.InvocationID = ai.TextTestInvocationID(q.RequestKey)
	p.Account = ai.TextTestAccount(m.Provider)
	if owned {
		q.Owned.InferenceSHA = verificationSchemaDigest(cred.EnterpriseBailianInferenceBase(m.BaseURL))
		q.Owned.Snapshot, q.Owned.Template = "", cred.EnterpriseBailianCatalog
		f.InvocationID = ai.OwnedTextTestInvocationID(org, q.RequestKey)
		p.Account = ai.OwnedTextTestAccount(org, m.Provider)
	}
	if ability == "vision" || ability == "" {
		f.MaximumPromptTokens, f.MaximumCompletionTokens = 4096, 42
		q.WorstMicros = 3261
	} else {
		f.MaximumPromptTokens, f.MaximumCompletionTokens = 0, 0
		q.InputMicros, q.OutputMicros, q.CachedMicros = 0, 0, 0
		q.ImageMicros, q.WorstMicros = 400000, 400000
	}
	return f, m
}

func observeImageProbe(f *ai.InvocationRecord) {
	q := f.PlatformVerification.TextTest
	if q.ImageMicros == 0 {
		finishTextTest(f)
		q.InputCount = 0
		return
	}
	f.PlatformVerification.Sent, f.PlatformVerification.Passed, f.UsageKnown = true, true, true
	f.FinishedAt = f.StartedAt.Add(time.Second)
	f.Outcome = ai.InvocationSucceeded
	f.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.QwenImageCountV1, Complete: true, OutputImageItems: 1}
}

func insertProbe(t *testing.T, db *gorm.DB, f ai.InvocationRecord) {
	t.Helper()
	row := invocationRowFromRecord(f)
	require.NoError(t, db.Create(&row).Error)
	var known *time.Time
	if f.UsageKnown {
		known = &f.FinishedAt
	}
	require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?, shared_usage_observed_at=? WHERE invocation_id=?", f.PlatformVerification.Account, known, f.InvocationID).Error)
}

func openAIImageProbe(ability string, owned bool) ai.InvocationRecord {
	f := textTestFixture()
	if owned {
		f = ownedTestFixture()
	}
	f.ModelID = "image-future"
	f.MaximumPromptTokens, f.MaximumCompletionTokens = 0, 0
	q := f.PlatformVerification.TextTest
	q.Ability, q.ImageSnapshot = ability, "image-future-2026-12-01"
	q.InputMicros, q.OutputMicros, q.CachedMicros = 0, 0, 0
	q.WorstMicros = 100_000
	q.ImageRates = ai.OfficialModelRates{InputText: 5_000_000, InputImage: 8_000_000, OutputImage: 32_000_000}
	q.RequestKey = uuid.NewString()
	f.InvocationID = ai.TextTestInvocationID(q.RequestKey)
	if owned {
		q.Owned.Snapshot, q.Owned.MaxInput = q.ImageSnapshot, 0
		f.InvocationID = ai.OwnedTextTestInvocationID(f.TenantID, q.RequestKey)
	}
	return f
}

func observeOpenAIImageProbe(f *ai.InvocationRecord, output int) {
	f.PlatformVerification.Sent, f.PlatformVerification.Passed, f.UsageKnown = true, true, true
	f.Outcome, f.FinishedAt = ai.InvocationSucceeded, f.StartedAt.Add(time.Second)
	u := &ai.BillableModelUsage{MappingVersion: ai.OpenAIImageTokensV1, Complete: true, InputText: 11, OutputImage: int64(output)}
	if f.PlatformVerification.TextTest.Ability == "editing" {
		u.InputImage = 137
	}
	f.PromptTokens, f.CompletionTokens, f.BillableUsage = int(u.InputText+u.InputImage), output, u
	f.TotalTokens = f.PromptTokens + f.CompletionTokens
}

func TestOpenAIImageProbeValidatesFrozenRatesAndChargesInvalidResults(t *testing.T) {
	for _, owned := range []bool{false, true} {
		for _, kind := range []string{"generation", "editing"} {
			f := openAIImageProbe(kind, owned)
			require.NoError(t, validateUsage(f))
			reserved := invocationRowFromRecord(f)
			observeOpenAIImageProbe(&f, 1025) // estimate exceeded, spend remains within budget
			require.NoError(t, validateUsage(f))
			require.True(t, samePointDispatchMetadata(reserved, invocationRowFromRecord(f)))
			f.PlatformVerification.Passed = false
			f.Outcome, f.ErrorCode = ai.InvocationUsageObservedFailed, "probe_reply_unverified"
			got, err := validateModelFact(invocationRowFromRecord(f))
			require.NoError(t, err)
			cost, ok := ai.TestReceiptCost(got)
			require.True(t, ok)
			want := int64(32_855)
			if kind == "editing" {
				want += 1_096
			}
			require.Equal(t, want, cost)
			f.PlatformVerification.TextTest.Ability = map[string]string{"editing": "generation", "generation": "editing"}[kind]
			require.NoError(t, validateUsage(f), "input partitions are provider usage, not proof of an operation")
			require.False(t, samePointDispatchMetadata(reserved, invocationRowFromRecord(f)), "an operation cannot change under the same reservation")
			f.PlatformVerification.TextTest.Ability = kind
			f.PlatformVerification.TextTest.ImageRates.InputText++
			require.False(t, samePointDispatchMetadata(reserved, invocationRowFromRecord(f)))
		}
	}
	for _, mutate := range []func(*ai.InvocationRecord){
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ImageRates.InputImage = 0 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ImageRates.OutputImage = 50_000_000 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ImageSnapshot = "" },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Owned.Snapshot = "other" },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.WorstMicros-- },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ImageMicros = 1 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.InputCount = 1 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Ability = "unknown" },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Ability = "vision" },
		func(f *ai.InvocationRecord) { f.BillableUsage.Complete = false },
		func(f *ai.InvocationRecord) { f.BillableUsage.InputImage = 0 },
		func(f *ai.InvocationRecord) { f.BillableUsage.InputText++ },
		func(f *ai.InvocationRecord) { f.BillableUsage.OutputImageItems = 1 },
		func(f *ai.InvocationRecord) { f.TotalTokens++ },
		func(f *ai.InvocationRecord) { f.Currency = "CNY" },
	} {
		f := openAIImageProbe("editing", true)
		observeOpenAIImageProbe(&f, 824)
		mutate(&f)
		require.ErrorIs(t, validateUsage(f), ai.ErrInvalidInvocationUsage)
	}
}

func TestOpenAIImageTestMinutePoolSharedBetweenGenerationAndEditingOnly(t *testing.T) {
	for _, owned := range []bool{false, true} {
		db := textTestLedger(t)
		f := openAIImageProbe("generation", owned)
		observeOpenAIImageProbe(&f, 196)
		insertProbe(t, db, f)
		now := f.FinishedAt.Add(time.Second)
		next := openAIImageProbe("editing", owned)
		next.PlatformVerification.ConnectionID = ai.ScopedCommandID("uc-", "other", "org", "actor", "other")
		require.ErrorIs(t, checkTextTestBudget(db, next, now), ErrOpenAITextProbeBudget)
		require.NoError(t, checkTextTestBudget(db, next, now.Add(time.Minute)))
		require.NoError(t, checkTextTestBudget(db, openAIImageProbe("editing", !owned), now))
		text := textTestFixture()
		if owned {
			text = ownedTestFixture()
		}
		require.NoError(t, checkTextTestBudget(db, text, now))
		insertProbe(t, db, next)
		require.ErrorIs(t, checkTextTestBudget(db, next, now.Add(time.Hour)), ai.ErrPlatformVerificationPayerBusy)
	}
}

func TestOpenAIImageTestOverrunStopsOnlySameAccountBeyondMinute(t *testing.T) {
	for _, owned := range []bool{false, true} {
		db := textTestLedger(t)
		f := openAIImageProbe("editing", owned)
		observeOpenAIImageProbe(&f, 3400)
		require.Error(t, validateUsage(f))
		f.Outcome, f.ErrorCode, f.PlatformVerification.Passed = ai.InvocationUsageObservedFailed, "probe_reply_unverified", false
		require.Error(t, validateUsage(f))
		f.ErrorCode = ai.OpenAIImageTestOverrun
		require.NoError(t, validateUsage(f))
		cost, ok := ai.TestReceiptCost(f)
		require.True(t, ok)
		require.EqualValues(t, 109951, cost)
		insertProbe(t, db, f)
		now := f.FinishedAt.Add(time.Hour)
		next := openAIImageProbe("generation", owned)
		require.ErrorIs(t, checkTextTestBudget(db, next, now), ai.ErrSharedPlatformSendStopped)
		require.NoError(t, checkTextTestBudget(db, openAIImageProbe("generation", !owned), now))
		other := ai.ScopedCommandID("uc-", "other", "org", "actor", "two")
		next.PlatformVerification.ConnectionID = other
		require.NoError(t, checkTextTestBudget(db, next, now))
		text := textTestFixture()
		if owned {
			text = ownedTestFixture()
		}
		require.NoError(t, checkTextTestBudget(db, text, f.FinishedAt.Add(time.Second)))
	}
}

func TestAbilityProbeFrozenPriceAndUsage(t *testing.T) {
	require.EqualValues(t, 240, ai.TestAbilityLimit("openai", ai.OpenAIFixedMiniDiagnosticModel, ""))
	require.EqualValues(t, 10000, ai.TestAbilityLimit("openai", ai.OpenAIFixedMiniDiagnosticModel, "vision"))
	require.EqualValues(t, 100000, ai.TestAbilityLimit("openai", "future", "editing"))
	require.EqualValues(t, 700000, ai.TestAbilityLimit("bailian", "future", "generation"))
	require.Zero(t, ai.TestAbilityLimit("bailian", "future", "video"))
	for _, owned := range []bool{false, true} {
		for _, ability := range []string{"generation", "editing", "vision"} {
			f, _ := imageProbe(ability, owned)
			require.NoError(t, validateUsage(f))
			start := invocationRowFromRecord(f)
			_, ok := ai.TestReceiptCost(f)
			require.False(t, ok)
			observeImageProbe(&f)
			require.NoError(t, validateUsage(f))
			end := invocationRowFromRecord(f)
			require.True(t, samePointDispatchMetadata(start, end))
			got, e := validateModelFact(end)
			require.NoError(t, e)
			cost, ok := ai.TestReceiptCost(got)
			require.True(t, ok)
			if ability == "vision" {
				require.EqualValues(t, 14, cost)
				f.PlatformVerification.TextTest.ReplyOK = false
				require.Error(t, validateUsage(f))
				continue
			}
			require.EqualValues(t, 400000, cost)
			f.PlatformVerification.Passed = false
			f.Outcome, f.ErrorCode = ai.InvocationUsageObservedFailed, "probe_reply_unverified"
			require.NoError(t, validateUsage(f))
			cost, ok = ai.TestReceiptCost(f)
			require.True(t, ok)
			require.EqualValues(t, 400000, cost)
			f.PlatformVerification.TextTest.Ability = "vision"
			require.False(t, samePointDispatchMetadata(start, invocationRowFromRecord(f)))
			require.Error(t, validateUsage(f))
		}
	}
	for _, mutate := range []func(*ai.InvocationRecord){
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ImageMicros++ },
		func(f *ai.InvocationRecord) {
			q := f.PlatformVerification.TextTest
			q.ImageMicros, q.WorstMicros = 700001, 700001
		},
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.Ability = "video" },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.OutputMicros = 10 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.CachedTokens = 1 },
		func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.ReplyOK = true },
		func(f *ai.InvocationRecord) { f.BillableUsage.OutputImageItems = 2 },
		func(f *ai.InvocationRecord) { f.BillableUsage.MappingVersion = ai.GRSaiImageCountV1 },
		func(f *ai.InvocationRecord) { f.MaximumPromptTokens = 1 },
		func(f *ai.InvocationRecord) { f.PromptTokens = 1 },
		func(f *ai.InvocationRecord) { f.BillableUsage.InputText = 1 },
		func(f *ai.InvocationRecord) { f.Currency = "USD" },
	} {
		f, _ := imageProbe("editing", false)
		observeImageProbe(&f)
		mutate(&f)
		require.ErrorIs(t, validateUsage(f), ai.ErrInvalidInvocationUsage)
	}
}

func TestVisionMiniRequiresCountAndDoesNotRaiseTextLimit(t *testing.T) {
	f := textTestFixture()
	f.MaximumPromptTokens = 4096
	q := f.PlatformVerification.TextTest
	q.Ability, q.WorstMicros = "vision", 3216
	require.Error(t, validateUsage(f), "missing snapshot")
	q.VisionSnapshot = f.ModelID
	require.NoError(t, validateUsage(f))
	finishTextTest(&f)
	require.NoError(t, validateUsage(f))
	q.InputCount = 0
	require.Error(t, validateUsage(f))
	q.InputCount = 10
	q.Ability = ""
	require.Error(t, validateUsage(f))
}

func TestAbilityBudgetSharedAcrossAccountsSeparatedByUnit(t *testing.T) {
	db := textTestLedger(t)
	f, _ := imageProbe("generation", true)
	observeImageProbe(&f)
	insertProbe(t, db, f)
	now := f.FinishedAt.Add(time.Second)
	other, _ := imageProbe("editing", true)
	other.PlatformVerification.ConnectionID = ai.ScopedCommandID("uc-", "other", f.TenantID, "actor", "two")
	other.MemberID = "other"
	require.ErrorIs(t, checkTextTestBudget(db, other, now), ErrOpenAITextProbeBudget)
	require.NoError(t, checkTextTestBudget(db, other, now.Add(time.Minute)))
	platform, _ := imageProbe("editing", false)
	require.NoError(t, checkTextTestBudget(db, platform, now))
	text, _ := imageProbe("", true)
	require.NoError(t, checkTextTestBudget(db, text, now))
	vision, _ := imageProbe("vision", true)
	observeImageProbe(&vision)
	insertProbe(t, db, vision)
	text.PlatformVerification.TextTest.WorstMicros = 70000
	require.ErrorIs(t, checkTextTestBudget(db, text, now), ErrOpenAITextProbeBudget)
	unknown, _ := imageProbe("editing", true)
	insertProbe(t, db, unknown)
	require.ErrorIs(t, checkTextTestBudget(db, text, now.Add(time.Hour)), ai.ErrPlatformVerificationPayerBusy)
}

func TestAbilityProofOwnerScopeAndLatestOutcome(t *testing.T) {
	for _, owned := range []bool{true, false} {
		db := textTestLedger(t)
		r := NewGormInvocationRecorder(db)
		f, m := imageProbe("generation", owned)
		observeImageProbe(&f)
		insertProbe(t, db, f)
		read := func(m cred.Metadata, ability string, rev int64) bool {
			got, found, e := r.AbilityProof(t.Context(), m, f.ModelID, f.ConfigurationVersion, f.PolicyVersion, "project", ability, rev)
			require.NoError(t, e)
			if found {
				require.Equal(t, f.InvocationID, got.InvocationID)
			} else {
				require.Empty(t, got)
			}
			return found
		}
		require.True(t, read(m, "generation", 1))
		require.False(t, read(m, "generation", 2))
		require.False(t, read(m, "editing", 1))
		require.False(t, read(m, "", 1))
		other := m
		other.Revision++
		require.False(t, read(other.WithIdentity(), "generation", 1))
		if owned {
			other = m
			other.OrganizationID = "other"
			require.False(t, read(other.WithIdentity(), "generation", 1))
			q := f.PlatformVerification.TextTest
			_, found, e := r.OwnedTextTestProof(t.Context(), m, f.ModelID, f.ConfigurationVersion, f.PolicyVersion, q.Project, q.Owned.Template, q.Owned.InferenceSHA, q.RegistrationRevision)
			require.NoError(t, e)
			require.False(t, found)
		}
		later, _ := imageProbe("generation", owned)
		later.StartedAt = f.StartedAt.Add(5 * time.Second)
		observeImageProbe(&later)
		later.PlatformVerification.Passed = false
		later.Outcome, later.ErrorCode = ai.InvocationUsageObservedFailed, "probe_reply_unverified"
		insertProbe(t, db, later)
		require.False(t, read(m, "generation", 1))
	}
}

func TestPlatformTextPriceLinkOnlyCarriesItsOwnLatestReceipt(t *testing.T) {
	db := textTestLedger(t)
	r := NewGormInvocationRecorder(db)
	f, m := imageProbe("", false)
	observeImageProbe(&f)
	insertProbe(t, db, f)
	q := f.PlatformVerification.TextTest
	read := func(prior, key string, rev int64) bool {
		got, ok, err := r.PlatformTextTestProof(t.Context(), m, f.ModelID, "new-version", f.PolicyVersion, q.Project, rev, prior, key)
		require.NoError(t, err)
		if ok {
			require.Equal(t, f.InvocationID, got.InvocationID)
		} else {
			require.Empty(t, got)
		}
		return ok
	}
	require.True(t, read(f.ConfigurationVersion, q.RequestKey, 1))
	require.False(t, read(f.ConfigurationVersion, uuid.NewString(), 1))
	require.False(t, read("different-version", q.RequestKey, 1))
	require.False(t, read(f.ConfigurationVersion, q.RequestKey, 2))
	require.False(t, read("", "", 1))
	later, _ := imageProbe("", false)
	later.StartedAt = f.StartedAt.Add(5 * time.Second)
	later.ConfigurationVersion = "new-version"
	insertProbe(t, db, later)
	require.False(t, read(f.ConfigurationVersion, q.RequestKey, 1), "a newer pending test must supersede the old success")
}

func TestNewMediaProbeDoesNotReplaceOrGrantOriginalTextProof(t *testing.T) {
	db := textTestLedger(t)
	ledger := NewGormInvocationRecorder(db)
	text, m := imageProbe("", true)
	observeImageProbe(&text)
	insertProbe(t, db, text)
	media, _ := imageProbe("vision", true)
	media.StartedAt = text.StartedAt.Add(2 * time.Second)
	observeImageProbe(&media)
	insertProbe(t, db, media)
	q := text.PlatformVerification.TextTest
	proof, found, err := ledger.OwnedTextTestProof(t.Context(), m, text.ModelID, text.ConfigurationVersion, text.PolicyVersion, q.Project, q.Owned.Template, q.Owned.InferenceSHA, 1)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, *q.Owned, proof)
	for _, f := range []ai.InvocationRecord{text, media} {
		got, found, err := ledger.AbilityProof(t.Context(), m, f.ModelID, f.ConfigurationVersion, f.PolicyVersion, q.Project, f.PlatformVerification.TextTest.Ability, 1)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, f.InvocationID, got.InvocationID)
	}
	media.Outcome = ai.InvocationDispatched
	_, ok := ai.TestReceiptCost(media)
	require.False(t, ok)
}
