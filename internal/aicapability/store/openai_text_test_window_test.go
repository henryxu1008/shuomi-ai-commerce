package store

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func returnedTextProbe(owned bool) ai.InvocationRecord {
	f := textTestFixture()
	if owned {
		f = ownedTestFixture()
	}
	p := f.PlatformVerification
	f.ModelID = "gpt-6.2-sol"
	f.MaximumCompletionTokens = 192
	p.Sent = true
	q := p.TextTest
	if owned {
		q.Owned.Snapshot = f.ModelID
	}
	q.InputCount, q.InputMicros, q.CachedMicros, q.OutputMicros, q.WorstMicros = 33, 2000000, 100000, 10000000, 2176
	f.ProviderRequestID = strings.Repeat("d", 64)
	f.ErrorCode = "probe_usage_unverified"
	return f
}

func TestReturnedOpenAIProbeBudgetWindow(t *testing.T) {
	for _, owned := range []bool{false, true} {
		db := textTestLedger(t)
		old := returnedTextProbe(owned)
		original := invocationRowFromRecord(old)
		require.NoError(t, validateTextTestUsage(old))
		require.NoError(t, db.Create(&original).Error)
		require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?", old.PlatformVerification.Account).Error)
		next := textTestFixture()
		if owned {
			next = ownedTestFixture()
		}
		after := old.PlatformVerification.TextTest.Expires.Add(time.Minute)
		require.ErrorIs(t, checkTextTestBudget(db, next, after.Add(-time.Microsecond)), ai.ErrPlatformVerificationPayerBusy)
		require.NoError(t, checkTextTestBudget(db, next, after))
		next.ModelID = old.ModelID
		require.NoError(t, checkTextTestBudget(db, next, after.Add(time.Second)))
		var saved invocationRow
		require.NoError(t, db.Take(&saved).Error)
		restored, err := validateModelFact(saved)
		require.NoError(t, err)
		require.Equal(t, old.PlatformVerification, restored.PlatformVerification)
		require.Equal(t, old.ErrorCode, restored.ErrorCode)
		require.Equal(t, ai.InvocationDispatched, restored.Outcome)
		require.False(t, restored.UsageKnown)
		for _, field := range []string{"shared_usage_observed_at", "settlement_due_at"} {
			require.NoError(t, db.Exec("UPDATE ai_invocations SET "+field+"=?", old.StartedAt).Error)
			require.ErrorIs(t, checkTextTestBudget(db, next, after), ai.ErrPlatformVerificationPayerBusy)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET "+field+"=NULL").Error)
		}
	}
}

func TestUnpricedOpenAIProbeOverrunStillBlocks(t *testing.T) {
	for _, owned := range []bool{false, true} {
		old := returnedTextProbe(owned)
		old.PlatformVerification.TextTest.CachedMicros = 0
		old.ErrorCode = "probe_usage_bound_exceeded"
		require.NoError(t, validateTextTestUsage(old))
		require.Nil(t, NewTextTestAfter(old))
		old.PlatformVerification.TextTest.CachedMicros = 100000
		require.Error(t, validateTextTestUsage(old))
	}
}

func TestReturnedOpenAIProbeUnresolvedStillBlocks(t *testing.T) {
	for name, change := range map[string]func(*ai.InvocationRecord){
		"unknown": func(f *ai.InvocationRecord) { f.ErrorCode = "probe_unknown" },
		"unsent": func(f *ai.InvocationRecord) {
			f.PlatformVerification.Sent = false
			f.ProviderRequestID = ""
			f.ErrorCode = ""
		},
		"no response":     func(f *ai.InvocationRecord) { f.ProviderRequestID = "" },
		"no count":        func(f *ai.InvocationRecord) { f.PlatformVerification.TextTest.InputCount = 0 },
		"different payer": func(f *ai.InvocationRecord) { f.PlatformVerification.Account = "another" },
		"wrong mode":      func(f *ai.InvocationRecord) { f.BillingMode = ai.ModelUsageOnly },
		"media": func(f *ai.InvocationRecord) {
			f.PlatformVerification.TextTest.Ability = "vision"
			f.PlatformVerification.TextTest.VisionSnapshot = f.ModelID
		},
		"overrun": func(f *ai.InvocationRecord) { f.ErrorCode = "probe_usage_bound_exceeded" },
	} {
		t.Run(name, func(t *testing.T) {
			db := textTestLedger(t)
			old := returnedTextProbe(false)
			payer := old.PlatformVerification.Account
			change(&old)
			row := invocationRowFromRecord(old)
			require.NoError(t, db.Create(&row).Error)
			require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_dispatch_account=?", payer).Error)
			require.Error(t, checkTextTestBudget(db, textTestFixture(), old.StartedAt.Add(time.Hour)))
		})
	}
}
