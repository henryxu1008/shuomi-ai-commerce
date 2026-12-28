//go:build integration

package routeconfiguration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only the disposable cluster is used. The account, current model, public
// documents and all outbound HTTP calls below are in-memory fixtures.
func ownedTestLedger(t *testing.T) (*gorm.DB, *store.GormInvocationRecorder) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	container, e := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("owned_text"), tcpostgres.WithUsername("test_owner"), tcpostgres.WithPassword("synthetic-only"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, e)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, e := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, e)
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, e)
	pool, e := db.DB()
	require.NoError(t, e)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, store.AutoMigrateInvocationLedger(db))
	for _, sql := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
		"ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check, ADD CONSTRAINT ai_invocations_billing_mode_check CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))",
	} {
		require.NoError(t, db.Exec(sql).Error)
	}
	ledger, e := store.NewStartupInvocationRecorder(ctx, db)
	require.NoError(t, e)
	require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
	return db, ledger
}

type ownedTestSecrets struct {
	scopedDirectoryStore
	cred.RegistrationWriter
	charged atomic.Int32
}

func (f *ownedTestSecrets) ResolveOwnedText(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	return f.scopedDirectoryStore.Resolve(ctx, m.OrganizationID, m.ConnectionID, m.Reference)
}
func (f *ownedTestSecrets) Resolve(context.Context, string, string, string) (cred.Secret, error) {
	panic("unexpected generic credential access")
}
func (f *ownedTestSecrets) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	f.charged.Add(1)
	return nil
}

func ownedTestResponse(media, body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {media}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestOwnedTextTestSignedOfferAndProofPostgres(t *testing.T) {
	ctx := t.Context()
	db, ledger := ownedTestLedger(t)
	const org, model, project = "enterprise", "gpt-5.4-mini", "model-test"
	conn := ai.ScopedCommandID("uc-", "fixture", org, "operator", "one")
	account := &scopedDirectoryAccount{
		reg:  cred.Registration{OrganizationID: org, ConnectionID: conn, Template: cred.OfficialMiniTemplate, Name: "enterprise account", Revision: 1},
		meta: cred.Metadata{OrganizationID: org, ConnectionID: conn, Account: "default", Provider: "openai", Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity(),
		key:  "synthetic-only",
	}
	f := &ownedTestSecrets{scopedDirectoryStore: scopedDirectoryStore{org: account}}
	ledger.SetUsageSettler(f)
	scope := d.OwnedTextDraftScope(org, conn, account.reg.Template)
	record := &d.EnterpriseBailianCatalogDraftRecord{Drafts: d.EnterpriseBailianModelDrafts{ConnectionID: conn, Models: []d.EnterpriseBailianModelDraft{{Model: model, Version: "model-v1", CredentialRevision: 1}}}, LastMemberID: "member"}
	rev := d.Revision{ID: "model-v1", Scope: scope, SchemaVersion: 1, Payload: d.Payload{EnterpriseBailianCatalogDrafts: record}}
	manager, e := cred.NewManagement(f, nil, nil)
	require.NoError(t, e)
	s := &PlatformChannels{ProjectID: project, MaintainerOrganization: "ops", FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"},
		Management: manager.WithRegistrations(f, f), Reader: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{scope: rev}},
		Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}}
	cfg := TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, BailianEnterpriseText: true, OpenAIEnterpriseText: true,
		Version: "fixture", From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Source: testrates.SourceVersion,
		Operator: PlatformOpenAITextProbeOperator{"ops", project, "platform-user", "platform-member"}, Accounts: []TextTestAccount{{conn, "openai", 1}}}
	op := PlatformOpenAITextProbeOperator{org, project, "operator", "member"}
	var counts, sends, docs atomic.Int32
	var revoked, unknown, echoAlias atomic.Bool
	public := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		docs.Add(1)
		if r.Header.Get("Authorization") != "" || r.Method != "GET" || r.URL.Host != "developers.openai.com" {
			return nil, fmt.Errorf("unexpected public request")
		}
		var body string
		switch r.URL.Path {
		case "/api/docs/pricing.md":
			body = `# Pricing

    Prices per 1M tokens.

Standard

### Standard pricing data

| Model | Short context input | Short context output | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| other | $2 | $10 | $0.10 | $2.5 | $5 | $4 | $15 | $0.2 | $5 | $10 |

| Model | Input | Output | Cached input |
| --- | --- | --- | --- |
| gpt-5.4-mini | $0.75 | $4.50 | $0.075 |
`
		case "/api/docs/models/gpt-5.4-mini.md":
			body = "Model ID: `gpt-5.4-mini`\n\n## Model details\n\n- Default snapshot: `" + ai.OpenAIFixedMiniDiagnosticModel + "`\n- Input modalities: text\n- Output modalities: text\n\n" +
				"## Pricing\n\n### Text tokens\n\n| Metric | Price | Unit |\n| --- | ---: | --- |\n| Input | $0.75 | 1M tokens |\n| Cached input | $0.075 | 1M tokens |\n| Output | $4.5 | 1M tokens |\n\n" +
				"## Endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n| Responses | `v1/responses` | Supported |\n"
		default:
			return nil, fmt.Errorf("unexpected public path")
		}
		return ownedTestResponse("text/markdown", body), nil
	})
	provider := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer "+account.key || r.URL.Host != "api.openai.com" || r.Method != "POST" {
			return nil, fmt.Errorf("unexpected credential or origin")
		}
		raw, e := io.ReadAll(r.Body)
		if e != nil || !strings.Contains(string(raw), "json_object") {
			return nil, fmt.Errorf("expected structured test")
		}
		switch r.URL.Path {
		case "/v1/responses/input_tokens":
			counts.Add(1)
			return ownedTestResponse("application/json", `{"object":"response.input_tokens","input_tokens":24}`), nil
		case "/v1/responses":
			sends.Add(1)
			var n int
			if e := db.Raw("SELECT count(*) FROM ai_invocations WHERE billing_mode='usage_only' AND outcome='dispatched' AND official_tariff_json::jsonb #>> '{probe,textTest,inputCount}'='24'").Scan(&n).Error; e != nil || n != 1 {
				return nil, fmt.Errorf("generation without prior durable count")
			}
			if unknown.Load() {
				return nil, io.ErrUnexpectedEOF
			}
			responseModel := ai.OpenAIFixedMiniDiagnosticModel
			if echoAlias.Load() {
				responseModel = model
			}
			return ownedTestResponse("application/json", fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, responseModel, `{"reply":"OK"}`)), nil
		}
		return nil, fmt.Errorf("unexpected provider path")
	})
	s.TextTests, e = NewTextTests(cfg, ledger, f, provider, public)
	require.NoError(t, e)
	allow := func(context.Context) bool { return !revoked.Load() }
	quote := func(key string) *FixedMiniInput {
		v, err := s.OwnedTextTest(ctx, op, conn, model, key, false, nil, allow)
		require.NoError(t, err)
		require.NotNil(t, v.Offer, "%+v", v)
		return &FixedMiniInput{PlatformOpenAITextProbeInput: PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
	}
	target, e := s.ownedTextTarget(ctx, org, conn, model)
	require.NoError(t, e)
	_, e = s.TextTests.ownedProof(ctx, target)
	require.ErrorIs(t, e, d.ErrNotFound)
	key := uuid.NewString()
	abort := op
	abort.Organization = "other"
	_, e = s.OwnedTextTest(ctx, abort, conn, model, key, false, nil, allow)
	require.ErrorIs(t, e, ErrModelQueryForbidden)
	require.Zero(t, docs.Load())
	cmd := quote(key)
	secondKey := uuid.NewString()
	second := quote(secondKey)
	require.Zero(t, sends.Load())
	revoked.Store(true)
	_, e = s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow)
	require.ErrorIs(t, e, ErrModelQueryForbidden)
	require.Zero(t, counts.Load())
	revoked.Store(false)
	var wg sync.WaitGroup
	var results [2]TextTestView
	var errs [2]error
	for i := range results {
		wg.Go(func() { results[i], errs[i] = s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow) })
	}
	wg.Wait()
	for i, v := range results {
		require.NoError(t, errs[i])
		require.Contains(t, []string{"verified", "unknown"}, v.Status, "%+v", v)
	}
	require.EqualValues(t, 1, counts.Load())
	require.EqualValues(t, 1, sends.Load())
	v, e := s.OwnedTextTest(ctx, op, conn, model, key, true, nil, allow)
	require.NoError(t, e)
	require.Equal(t, "verified", v.Status, "%+v", v)
	require.Empty(t, v.EnterprisePrice)
	require.EqualValues(t, 44, v.CostMicros)
	// An ordinary receipt must survive a cold price cache. Looking up the
	// current rate needs neither the provider credential nor a second send.
	cold := *s
	offline := true
	cold.TextTests, e = NewTextTests(cfg, ledger, f, provider, unifiedDirectoryRoundTrip(func(req *http.Request) (*http.Response, error) {
		if offline {
			return nil, io.ErrUnexpectedEOF
		}
		return public.RoundTrip(req)
	}))
	require.NoError(t, e)
	channel := cred.ManagedConnection{OrganizationID: org, ConnectionID: conn, Registration: &account.reg, Revision: 1, Enabled: true, KeyPresent: true}
	list := func() OwnedTextProvider {
		providers, err := cold.OwnedTextProviders(ctx, org, []cred.ManagedConnection{channel})
		require.NoError(t, err)
		return providers[conn]
	}
	beforeDocs := docs.Load()
	require.Equal(t, []PendingAbilityPrice{{model, rev.ID, []string{"text"}}}, list().PendingAbilityPrices)
	recoverRate := func(kind, version string, revision int64) (string, error) {
		return cold.RecoverAbilityPrice(ctx, op, conn, model, kind, version, revision, true, allow)
	}
	revoked.Store(true)
	_, e = recoverRate("text", rev.ID, 1)
	require.ErrorIs(t, e, ErrModelQueryForbidden)
	revoked.Store(false)
	for _, entry := range []struct {
		kind, version string
		credential    int64
	}{
		{"vision", rev.ID, 1}, {"text", "replaced", 1}, {"text", rev.ID, 2},
	} {
		status, err := recoverRate(entry.kind, entry.version, entry.credential)
		require.NoError(t, err)
		require.Equal(t, "changed", status)
	}
	require.Equal(t, beforeDocs, docs.Load())
	status, err := recoverRate("text", rev.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "pending", status)
	require.True(t, list().Models[0].Ready)
	pending, err := cold.AccountAbilities(ctx, op, conn, model, true, allow)
	require.NoError(t, err)
	require.True(t, pending.Text && pending.TextPricePending)
	require.Nil(t, pending.TextRate)
	offline = false
	for i := 0; i < 2; i++ {
		status, err = recoverRate("text", rev.ID, 1)
		require.NoError(t, err)
		require.Equal(t, "current", status)
	}
	require.Empty(t, list().PendingAbilityPrices)
	require.Equal(t, beforeDocs+2, docs.Load())
	detail, err := cold.AccountAbilities(ctx, op, conn, model, true, allow)
	require.NoError(t, err)
	require.False(t, detail.TextPricePending)
	require.Equal(t, &DirectoryRate{"USD", 750000, 4500000, 75000}, detail.TextRate)
	require.EqualValues(t, 1, sends.Load())
	require.EqualValues(t, 1, counts.Load())
	// A second tab can have received a valid quote before the first test.
	for _, in := range []*FixedMiniInput{nil, second} {
		skipped, err := s.OwnedTextTest(ctx, op, conn, model, secondKey, false, in, allow)
		require.NoError(t, err)
		require.Equal(t, "unavailable", skipped.Status)
		require.Equal(t, "already-verified", skipped.Reason)
		require.Nil(t, skipped.Offer)
		require.Nil(t, skipped.Usage)
		require.Zero(t, skipped.CostMicros)
	}
	require.EqualValues(t, 1, counts.Load())
	require.EqualValues(t, 1, sends.Load())
	proof, e := s.TextTests.ownedProof(ctx, target)
	require.NoError(t, e)
	require.Equal(t, ai.OpenAIFixedMiniDiagnosticModel, proof.Snapshot)
	require.NotEmpty(t, proof.Version)
	require.Greater(t, proof.MaxInput, int64(16384))
	var n int
	require.NoError(t, db.Raw("SELECT count(*) FROM ai_invocations WHERE tenant_id=? AND billing_mode='usage_only' AND settlement_due_at IS NULL AND shared_usage_observed_at IS NOT NULL AND shared_dispatch_account=? AND estimated_cost_known=false", org, ai.OwnedTextTestAccount(org, "openai")).Scan(&n).Error)
	require.Equal(t, 1, n)
	// The newer attempt has the same target, but no settled success. A cold
	// lookup must not pick the earlier success by filtering on outcome first.
	previous := target.meta
	for _, outcome := range []ai.InvocationOutcome{ai.InvocationFailed, ai.InvocationDispatched, ai.InvocationSucceeded} {
		t.Run("newer-"+string(outcome), func(t *testing.T) {
			tx := db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			res := tx.Exec(`INSERT INTO ai_invocations SELECT (jsonb_populate_record(NULL::ai_invocations,to_jsonb(i)||
				jsonb_build_object('invocation_id',?::text,'started_at',started_at+interval '1 second','outcome',?::text,
				    'shared_usage_observed_at',NULL,'settlement_due_at',now()))).*
				FROM ai_invocations i WHERE credential_reference=? AND outcome='succeeded'`, ai.TextTestInvocationID(uuid.NewString()), outcome, previous.Reference)
			require.NoError(t, res.Error)
			require.EqualValues(t, 1, res.RowsAffected)
			svc := cold
			svc.TextTests = &TextTests{cfg: cfg, ledger: store.NewGormInvocationRecorder(tx), rates: testrates.New(public)}
			require.Empty(t, svc.pendingAbilityPrices(ctx, []categoryModel{{target: target, text: true}}))
		})
	}
	account.meta.Revision++
	account.meta = account.meta.WithIdentity()
	current, e := s.ownedTextTarget(ctx, org, conn, model)
	require.NoError(t, e)
	_, e = s.TextTests.ownedProof(ctx, current)
	require.ErrorIs(t, e, d.ErrNotFound)
	old, e := s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow)
	require.NoError(t, e)
	require.Equal(t, "verified", old.Status)
	require.EqualValues(t, 1, old.CredentialRevision)
	require.EqualValues(t, 1, sends.Load())
	echoAlias.Store(true)
	key = uuid.NewString()
	cmd = quote(key)
	v, e = s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow)
	require.NoError(t, e)
	require.Equal(t, "failed", v.Status, "an echo of the requested alias does not attest the snapshot")
	require.EqualValues(t, 44, v.CostMicros)
	_, e = s.TextTests.ownedProof(ctx, current)
	require.ErrorIs(t, e, d.ErrNotFound)
	echoAlias.Store(false)
	unknown.Store(true)
	key = uuid.NewString()
	cmd = quote(key)
	v, e = s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow)
	require.NoError(t, e)
	require.Equal(t, "unknown", v.Status)
	key = uuid.NewString()
	cmd = quote(key)
	v, e = s.OwnedTextTest(ctx, op, conn, model, key, false, cmd, allow)
	require.NoError(t, e)
	require.Equal(t, "prior-test-awaits-verification", v.Reason)
	require.EqualValues(t, 3, sends.Load())
	require.Zero(t, f.charged.Load())
}
