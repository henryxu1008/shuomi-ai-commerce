//go:build integration

package routeconfiguration

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

// Only the disposable invocation ledger is real. The sender must hold a
// durable claim and have released both advisory locks before its single POST.
func TestOpenAIImageProbeSpendAndReplayPostgres(t *testing.T) {
	ctx := t.Context()
	db, ledger := ownedTestLedger(t)
	allow := func(context.Context) bool { return true }
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewGray(image.Rect(0, 0, 1024, 1024))))
	encoded := base64.StdEncoding.EncodeToString(img.Bytes())
	const model = "image-future"
	rate := testrates.Observation{Price: testrates.Price{Provider: "openai", Model: model, Snapshot: model + "-2026-12-01"},
		ImageCandidate: true, ImageTokens: testrates.ImageTokenRate{TextInput: 5e6, ImageInput: 8e6, ImageOutput: 32e6}}
	for _, owner := range []string{cred.PlatformOwner, "enterprise"} {
		owned := owner != cred.PlatformOwner
		op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
		if owned {
			op.Organization = owner
		}
		conn := ai.ScopedCommandID("uc-", "fixture", owner, "operator", "image")
		m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Provider: "openai", Account: "default", Channel: cred.OfficialOpenAIChannel,
			BaseURL: cred.OfficialOpenAIBaseURL, Region: "global", Revision: 1, KeyPresent: true, Enabled: true}.WithIdentity()
		target := textTestTarget{meta: m, source: "registered-text", version: "model-v1", registration: 1, model: model, enterpriseOpenAI: true}
		secrets := scopedDirectoryStore{owner: {meta: m, key: "synthetic"}}
		// The owned reader checks the authorization window before resolving
		// a key. Keep it live so credential rotation is the only initial veto.
		now := time.Now()
		p := &TextTests{ledger: ledger, secrets: secrets, cfg: TextTestConfig{
			Operator: op, OwnedText: true, OpenAIEnterpriseText: true, UnifiedText: true,
			From: now.Add(-time.Hour), Until: now.Add(time.Hour),
		}}
		if owned {
			target.source = cred.OfficialMiniTemplate
			p.secrets = &ownedTestSecrets{scopedDirectoryStore: secrets}
		}
		claim := func(kind string) (ai.InvocationRecord, textTestQuote) {
			target.ability = kind
			key, now := uuid.NewString(), time.Now().UTC().Truncate(time.Microsecond)
			q, why := p.quoteFor(target, key, rate, op, owned)
			require.Empty(t, why)
			ev := &ai.TextTestEvidence{Project: op.Project, RequestKey: key, OfferID: q.id, CredentialRevision: 1, RegistrationRevision: 1, Expires: now.Add(time.Minute),
				Ability: kind, ImageSnapshot: rate.Snapshot, ImageRates: openAIImageRates(rate), WorstMicros: q.worst}
			f := ai.InvocationRecord{PlatformVerification: &ai.PlatformVerificationEvidence{ConnectionID: conn, EndpointSHA: m.EndpointDigest,
				Account: ai.TextTestAccount("openai"), Reference: q.id, ClaimRevision: q.id, PriceID: q.id, TextTest: ev},
				InvocationID: ai.TextTestInvocationID(key), TenantID: op.Organization, MemberID: op.Member, UserID: op.Actor,
				Operation: ai.OperationPlatformModelVerification, Capability: ai.CapabilityPlatformModelVerification, BillingMode: ai.ModelPlatformVerification,
				PromptVersion: ai.TextTestVersion, PolicyVersion: "policy", ConfigurationVersion: target.version,
				ModelID: model, ProviderID: "openai", CredentialReference: m.Reference, Currency: q.currency,
				InputHash: q.wire.Digest(), StartedAt: now, Attempt: 1, Outcome: ai.InvocationDispatched}
			if owned {
				ev.Owned = ownedTestEvidence(target, rate)
				f.InvocationID = ai.OwnedTextTestInvocationID(owner, key)
				f.Operation, f.Capability, f.BillingMode, f.PromptVersion = ai.OperationOwnedTextVerification, ai.CapabilityOwnedTextVerification, ai.ModelUsageOnly, ai.OwnedTextTestVersion
				f.PlatformVerification.Account = ai.OwnedTextTestAccount(owner, "openai")
			}
			return f, q
		}
		calls := 0
		var reply string
		p.transport = unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "Bearer synthetic", r.Header.Get("Authorization"))
			require.Equal(t, "https://api.openai.com/v1/images/edits", r.URL.String())
			var ready bool
			require.NoError(t, db.Raw("SELECT outcome='dispatched' AND shared_dispatch_account IS NOT NULL AND pg_try_advisory_xact_lock(hashtextextended('model-shared-dispatch:'||shared_dispatch_account,0)) AND pg_try_advisory_xact_lock(hashtextextended(?,0)) FROM ai_invocations WHERE invocation_id=?",
				"channel-current:"+owner+":"+target.meta.ConnectionID, r.Header.Get("X-Client-Request-Id")).Scan(&ready).Error)
			require.True(t, ready)
			return ownedTestResponse("application/json", reply), nil
		})
		f, q := claim("editing")
		_, err := ledger.ClaimTextTest(ctx, f, func(context.Context) bool { return false })
		require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
		ok, err := ledger.ClaimTextTest(ctx, f, allow)
		require.NoError(t, err)
		require.True(t, ok)
		secrets[owner].meta.Revision++
		secrets[owner].meta = secrets[owner].meta.WithIdentity()
		require.True(t, p.send(ctx, target, q, &f, allow))
		require.Equal(t, ai.InvocationFailed, f.Outcome)
		require.Equal(t, "rejected_before_dispatch", f.ErrorCode)
		require.NoError(t, ledger.RecordInvocation(ctx, f))
		require.Zero(t, calls)
		secrets[owner].meta = m
		f, q = claim("editing")
		var wg sync.WaitGroup
		var claimed [2]bool
		var errs [2]error
		for i := range claimed {
			wg.Go(func() { claimed[i], errs[i] = ledger.ClaimTextTest(ctx, f, allow) })
		}
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.NotEqual(t, claimed[0], claimed[1])
		require.Error(t, ledger.CommitTextTestCount(ctx, f, 10, allow))
		next, _ := claim("generation")
		_, err = ledger.ClaimTextTest(ctx, next, allow)
		require.ErrorIs(t, err, ai.ErrPlatformVerificationPayerBusy)
		target.ability = "editing"
		send := func(body string) TextTestView {
			reply = body
			before := calls
			require.True(t, p.send(ctx, target, q, &f, allow))
			require.Equal(t, before+1, calls, "expected one simulated edit for %s", owner)
			require.NoError(t, ledger.RecordInvocation(ctx, f))
			key := f.PlatformVerification.TextTest.RequestKey
			v, found, err := p.receipt(ctx, op, conn, model, key, "editing", nil, owned)
			require.NoError(t, err)
			require.True(t, found)
			_, _, err = p.receipt(ctx, op, conn, model, key, "generation", nil, owned)
			require.ErrorIs(t, err, d.ErrConflict)
			return v
		}
		response := func(n int, data string) string {
			return fmt.Sprintf(`{"data":[{"b64_json":%q}],"usage":{"input_tokens":148,"output_tokens":%d,"total_tokens":%d,"input_tokens_details":{"text_tokens":11,"image_tokens":137}}}`, data, n, 148+n)
		}
		v := send(response(824, "bad"))
		require.Equal(t, "failed", v.Status)
		require.Equal(t, "probe_reply_unverified", v.Reason)
		require.EqualValues(t, 27519, v.CostMicros)
		require.Zero(t, v.Images)
		_, err = ledger.ClaimTextTest(ctx, next, allow)
		require.ErrorIs(t, err, store.ErrOpenAITextProbeBudget)
		age := func() {
			require.NoError(t, db.Exec("UPDATE ai_invocations SET shared_usage_observed_at=clock_timestamp()-interval '2 minutes' WHERE invocation_id=?", f.InvocationID).Error)
		}
		age()
		f, q = claim("editing")
		ok, err = ledger.ClaimTextTest(ctx, f, allow)
		require.NoError(t, err)
		require.True(t, ok)
		v = send(response(3400, encoded))
		require.Equal(t, "failed", v.Status)
		require.Equal(t, ai.OpenAIImageTestOverrun, v.Reason)
		require.EqualValues(t, 109951, v.CostMicros)
		require.Zero(t, v.Images)
		age()
		stopped, err := ledger.OpenAIImageTestStopped(ctx, owner, conn)
		require.NoError(t, err)
		require.True(t, stopped)
		stopped, err = ledger.OpenAIImageTestStopped(ctx, "another", conn)
		require.NoError(t, err)
		require.False(t, stopped)
		_, err = ledger.ClaimTextTest(ctx, next, allow)
		require.ErrorIs(t, err, ai.ErrSharedPlatformSendStopped)
		conn = ai.ScopedCommandID("uc-", "fixture", owner, "operator", "other")
		m.ConnectionID = conn
		m = m.WithIdentity()
		target.meta, secrets[owner].meta = m, m
		f, q = claim("editing")
		ok, err = ledger.ClaimTextTest(ctx, f, allow)
		require.NoError(t, err)
		require.True(t, ok)
		initial := f
		prior := *f.PlatformVerification
		initial.PlatformVerification = &prior
		v = send(`{"usage":{"input_tokens":3,"output_tokens":196,"total_tokens":199}}`)
		require.Equal(t, "unknown", v.Status)
		require.Zero(t, v.CostMicros)
		ok, err = ledger.ClaimTextTest(ctx, initial, allow)
		require.NoError(t, err)
		require.False(t, ok)
		next, _ = claim("generation")
		_, err = ledger.ClaimTextTest(ctx, next, allow)
		require.ErrorIs(t, err, ai.ErrPlatformVerificationPayerBusy)
		require.Equal(t, 3, calls)
	}
}
