package store

import (
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func probeResponse(f *ai.InvocationRecord, status int, reason string, at time.Time) {
	f.ErrorCode = reason
	p := f.PlatformVerification
	p.Sent = true
	p.TextTest.ResponseStatus, p.TextTest.ReturnedAt = status, at
}

func TestProviderResponseWindow(t *testing.T) {
	for _, owned := range []bool{false, true} {
		for _, ability := range []string{"", "vision", "generation", "editing"} {
			db := textTestLedger(t)
			f, _ := imageProbe(ability, owned)
			at := f.StartedAt.Add(95 * time.Second)
			probeResponse(&f, 200, "probe_usage_unverified", at)
			require.NoError(t, validateTextTestUsage(f))
			insertProbe(t, db, f)
			next, _ := imageProbe(ability, owned)
			next.ModelID = "another"
			other := "generation"
			if f.PlatformVerification.TextTest.ImageTest() {
				other = "vision"
			}
			unrelated, _ := imageProbe(other, owned)
			require.NoError(t, checkTextTestBudget(db, unrelated, at))
			end := at.Add(time.Minute)
			require.Equal(t, &end, NewTextTestAfter(f))
			require.ErrorIs(t, checkTextTestBudget(db, next, end.Add(-time.Microsecond)), ai.ErrPlatformVerificationPayerBusy)
			require.NoError(t, checkTextTestBudget(db, next, end))
			require.NoError(t, checkTextTestBudget(db, f, end))
		}
	}
}

func TestVisionUnpricedCacheOverrunBlocksLaterTests(t *testing.T) {
	for _, owned := range []bool{false, true} {
		f := textTestFixture()
		if owned {
			f = ownedTestFixture()
		}
		f.MaximumPromptTokens = 4096
		p := f.PlatformVerification
		p.Sent = true
		q := p.TextTest
		q.Ability, q.VisionSnapshot, q.WorstMicros, q.InputCount, q.CachedMicros = "vision", f.ModelID, 3216, 33, 0
		f.ErrorCode = "probe_usage_bound_exceeded"
		require.NoError(t, validateTextTestUsage(f))
		require.Nil(t, NewTextTestAfter(f))
		db := textTestLedger(t)
		insertProbe(t, db, f)
		require.ErrorIs(t, checkTextTestBudget(db, openAIImageProbe("editing", owned), q.Expires.Add(time.Hour)), ai.ErrPlatformVerificationPayerBusy)
	}
}

func TestProviderRejectionReservesWorstCase(t *testing.T) {
	for _, owned := range []bool{false, true} {
		db := textTestLedger(t)
		f, _ := imageProbe("", owned)
		now := f.StartedAt.Add(time.Second)
		probeResponse(&f, 429, "probe_rate_limit", now)
		insertProbe(t, db, f)
		require.Equal(t, &now, NewTextTestAfter(f))
		next, _ := imageProbe("vision", owned)
		require.NoError(t, checkTextTestBudget(db, next, now))
		other, _ := imageProbe("vision", owned)
		probeResponse(&other, 403, "probe_permission", now)
		insertProbe(t, db, other)
		paid, _ := imageProbe("", owned)
		observeImageProbe(&paid)
		price, ok := ai.TestReceiptCost(paid)
		require.True(t, ok)
		insertProbe(t, db, paid)
		next.PlatformVerification.TextTest.WorstMicros = 70000 - 2*3261 - price
		require.NoError(t, checkTextTestBudget(db, next, now))
		next.PlatformVerification.TextTest.WorstMicros++
		require.ErrorIs(t, checkTextTestBudget(db, next, now), ErrOpenAITextProbeBudget)
		next.PlatformVerification.TextTest.WorstMicros = 70000
		require.ErrorIs(t, checkTextTestBudget(db, next, now.Add(time.Minute)), ErrOpenAITextProbeBudget)
		require.NoError(t, checkTextTestBudget(db, next, now.Add(2*time.Minute)))
		img := openAIImageProbe("generation", owned)
		probeResponse(&img, 401, "probe_authentication", now)
		insertProbe(t, db, img)
		edit := openAIImageProbe("editing", owned)
		require.ErrorIs(t, checkTextTestBudget(db, edit, now), ErrOpenAITextProbeBudget)
		require.NoError(t, checkTextTestBudget(db, edit, now.Add(2*time.Minute)))
	}
}

func TestResponseEvidenceRequiresMatchingObservation(t *testing.T) {
	f, _ := imageProbe("editing", true)
	initial := invocationRowFromRecord(f)
	probeResponse(&f, 200, "probe_usage_unverified", f.StartedAt.Add(time.Second))
	sent := invocationRowFromRecord(f)
	require.True(t, samePointDispatchMetadata(initial, sent))
	probeResponse(&f, 401, "probe_authentication", f.StartedAt.Add(time.Second))
	require.False(t, samePointDispatchMetadata(sent, invocationRowFromRecord(f)))
	for _, tc := range []struct {
		status int
		reason string
	}{
		{401, "probe_usage_unverified"}, {202, "probe_usage_unverified"}, {0, "probe_usage_unverified"}, {200, "probe_unknown"}, {504, "probe_provider_error"}, {429, "probe_usage_bound_exceeded"}, {200, "probe_image_budget_exceeded"}, {500, "probe_authentication"},
	} {
		probeResponse(&f, tc.status, tc.reason, f.StartedAt)
		require.Error(t, validateTextTestUsage(f), tc)
		require.Nil(t, NewTextTestAfter(f))
	}
	probeResponse(&f, 400, "probe_invalid_request", f.StartedAt.Add(-time.Second))
	require.Error(t, validateTextTestUsage(f))
	probeResponse(&f, 400, "probe_invalid_request", time.Time{})
	require.Error(t, validateTextTestUsage(f))
	probeResponse(&f, 200, "probe_usage_unverified", f.StartedAt)
	f.PlatformVerification.Sent = false
	require.Error(t, validateTextTestUsage(f))
}

func TestLateProbeUsageCannotGrantOrEraseOverrun(t *testing.T) {
	f, _ := imageProbe("", false)
	probeResponse(&f, 403, "probe_permission", f.StartedAt)
	refused := invocationRowFromRecord(f)
	q := f.PlatformVerification.TextTest
	q.ReturnedAt, q.ResponseStatus = time.Time{}, 0
	f.ErrorCode = ""
	observeImageProbe(&f)
	require.NoError(t, validateTextTestUsage(f))
	require.False(t, samePointDispatchMetadata(refused, invocationRowFromRecord(f)))

	over := returnedTextProbe(false)
	over.ErrorCode = "probe_usage_bound_exceeded"
	over.PlatformVerification.TextTest.CachedMicros = 0
	require.NoError(t, validateTextTestUsage(over))
	before := invocationRowFromRecord(over)
	over.ErrorCode = "probe_reply_unverified"
	over.FinishedAt = over.StartedAt.Add(time.Second)
	over.UsageKnown, over.Outcome = true, ai.InvocationUsageObservedFailed
	over.PromptTokens, over.CompletionTokens, over.TotalTokens = 33, 2, 35
	over.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 33, OutputText: 2}
	require.NoError(t, validateTextTestUsage(over))
	require.False(t, samePointDispatchMetadata(before, invocationRowFromRecord(over)))
}

func TestPresetResponseWindowNoProviderRequestID(t *testing.T) {
	for _, id := range append(providerpreset.Templates(), providerpreset.PlatformGRSaiTextSetup) {
		profile, ok := providerpreset.PlatformTextProfile(id)
		if !ok {
			continue
		}
		f := textTestFixture()
		f.ProviderID, f.Currency, f.ModelID = profile.BillingService, profile.Currency, "new-text"
		f.MaximumPromptTokens, f.MaximumCompletionTokens = 1024, 128
		p := f.PlatformVerification
		p.Account = ai.TextTestAccount(f.ProviderID)
		p.EndpointSHA = verificationSchemaDigest(profile.BaseURL())
		q := p.TextTest
		q.WorstMicros, ok = ai.TextTestCost(1024, 128, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
		require.True(t, ok)
		probeResponse(&f, 503, "probe_provider_error", f.StartedAt)
		require.NoError(t, validateTextTestUsage(f), id)
		end := q.Expires.Add(time.Minute)
		require.Equal(t, &end, NewTextTestAfter(f), id)
	}
}
