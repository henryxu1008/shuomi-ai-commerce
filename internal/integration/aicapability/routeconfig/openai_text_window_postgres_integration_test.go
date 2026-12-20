//go:build integration

package routeconfiguration

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

// Exercise the real PostgreSQL payer lock with synthetic facts only. Move
// both frozen timestamps in the disposable database instead of sleeping.
func TestOpenAITextProbeReturnedWindowPostgres(t *testing.T) {
	ctx := t.Context()
	db, ledger := ownedTestLedger(t)
	p := TextTests{ledger: ledger}
	op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
	conn := ai.ScopedCommandID("uc-", "fixture", cred.PlatformOwner, op.Actor, "sol")
	m := cred.Metadata{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Provider: "openai", Account: "default", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Region: "global", Revision: 1, KeyPresent: true, Enabled: true}.WithIdentity()
	allow := func(context.Context) bool { return true }
	claim := func(model string) ai.InvocationRecord {
		now, key := time.Now().UTC().Truncate(time.Microsecond), uuid.NewString()
		offer := ai.ScopedCommandID("oaip-offer-", "test", op.Organization, op.Actor, key)
		ev := &ai.TextTestEvidence{RequestKey: key, Project: op.Project, OfferID: offer, CredentialRevision: 1, RegistrationRevision: 1, Expires: now.Add(time.Minute), InputMicros: 2000000, CachedMicros: 100000, OutputMicros: 10000000, WorstMicros: 2176}
		return ai.InvocationRecord{
			PlatformVerification: &ai.PlatformVerificationEvidence{ConnectionID: conn, EndpointSHA: m.EndpointDigest, Account: ai.TextTestAccount("openai"), Reference: offer, ClaimRevision: offer, PriceID: offer, TextTest: ev},
			InvocationID:         ai.TextTestInvocationID(key), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member, Attempt: 1,
			Operation: ai.OperationPlatformModelVerification, Capability: ai.CapabilityPlatformModelVerification, BillingMode: ai.ModelPlatformVerification,
			PromptVersion: ai.TextTestVersion, PolicyVersion: "fixture", ConfigurationVersion: "model-v1", ProviderID: m.Provider, ModelID: model, CredentialReference: m.Reference, Currency: "USD",
			InputHash: strings.Repeat("a", 64), StartedAt: now, Outcome: ai.InvocationDispatched, MaximumPromptTokens: 128, MaximumCompletionTokens: 192}
	}
	original := claim("gpt-6.2-sol")
	ok, err := ledger.ClaimTextTest(ctx, original, allow)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, ledger.CommitTextTestCount(ctx, original, 33, allow))
	f := original
	probe := *original.PlatformVerification
	ev := *probe.TextTest
	probe.Sent, ev.InputCount = true, 33
	probe.TextTest = &ev
	f.PlatformVerification = &probe
	f.ErrorCode, f.ProviderRequestID = "probe_usage_unverified", strings.Repeat("b", 64)
	require.NoError(t, ledger.RecordInvocation(ctx, f))
	receipt := func(at time.Time) {
		v, found, e := p.receipt(ctx, op, conn, original.ModelID, ev.RequestKey, "", nil, false)
		require.NoError(t, e)
		require.True(t, found)
		require.Equal(t, "unknown", v.Status)
		require.Equal(t, "probe_usage_unverified", v.Reason)
		require.Nil(t, v.Usage)
		require.NotNil(t, v.NewTestAfter)
		require.True(t, at.Equal(*v.NewTestAfter))
	}
	receipt(ev.Expires.Add(time.Minute))
	_, err = ledger.ClaimTextTest(ctx, claim("another"), allow)
	require.ErrorIs(t, err, ai.ErrPlatformVerificationPayerBusy)
	elapsed := 3 * time.Minute
	res := db.Exec("UPDATE ai_invocations SET started_at=?, official_tariff_json=replace(official_tariff_json,?,?) WHERE invocation_id=?", original.StartedAt.Add(-elapsed), ev.Expires.Format(time.RFC3339Nano), ev.Expires.Add(-elapsed).Format(time.RFC3339Nano), original.InvocationID)
	require.NoError(t, res.Error)
	require.EqualValues(t, 1, res.RowsAffected)
	receipt(ev.Expires.Add(time.Minute - elapsed))
	ok, err = ledger.ClaimTextTest(ctx, original, allow)
	require.NoError(t, err)
	require.False(t, ok)
	attempts := []ai.InvocationRecord{claim(original.ModelID), claim("another")}
	var wins [2]bool
	var errs [2]error
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() { wins[i], errs[i] = ledger.ClaimTextTest(ctx, attempts[i], allow) })
	}
	wg.Wait()
	require.NotEqual(t, wins[0], wins[1], "%v", errs)
	for i, won := range wins {
		if won {
			require.NoError(t, errs[i])
		} else {
			require.ErrorIs(t, errs[i], ai.ErrPlatformVerificationPayerBusy)
		}
	}
	receipt(ev.Expires.Add(time.Minute - elapsed))
}
