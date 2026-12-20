//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type miniDelayedSecret struct{ inner cred.SecretReader }

func (s miniDelayedSecret) Resolve(ctx context.Context, org, conn, ref string) (cred.Secret, error) {
	<-ctx.Done()
	// Even a buggy resolver that returns a key after cancellation cannot send.
	return s.inner.Resolve(context.WithoutCancel(ctx), org, conn, ref)
}

func TestFixedMiniFormalDiagnostic(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member, user = "fixture-maintainer-org", "fixture-maintainer-project", "fixture-maintainer-member", "fixture-maintainer-user"
	const model = aicapability.OpenAIFixedMiniDiagnosticModel
	const synthetic = "fixture-mini-key-not-a-real-secret"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	ledger := fixturePlatformTestLedger(t, &f)
	var err error
	now := time.Now().UTC().Truncate(time.Second)
	wire, ok := governed.NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniResponsesVersion)
	require.True(t, ok)
	legacy, ok := governed.NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniDiagnosticVersion)
	require.True(t, ok)
	require.NotEqual(t, wire.Digest(), legacy.Digest())
	g := qualified.FixedMiniGrant{Version: "synthetic-mini-budget-1",
		ValidFrom: now.Add(-30 * time.Second), ValidUntil: now.Add(45 * time.Minute), LimitUSDMicros: 768}
	pi := d.PlatformPricesInput{ExpectedRevision: d.NoRevision}
	conns := []string{}
	for i := 0; i < 6; i++ {
		r, e := f.management.CreateRegistration(ctx, cred.PlatformOwner, user, uuid.NewString(), cred.RegistrationInput{Template: cred.OfficialMiniTemplate, Name: "OpenAI 同名隔离账号", APIKey: synthetic})
		require.NoError(t, e)
		conn := r.Connection.ConnectionID
		conns = append(conns, conn)
		pi.Prices = append(pi.Prices, d.PublishedModelPrice{ID: fmt.Sprint("synthetic-mini-price-", i), PlatformConnectionID: conn, Provider: "openai", Model: model, Channel: cred.OfficialOpenAIChannel,
			Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000},
			VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour), SourceURL: "https://developers.openai.com/api/docs/pricing"})
	}
	pub, e := f.prices.Publish(ctx, user, uuid.NewString(), pi)
	require.NoError(t, e)
	reviews := map[string]aicapability.OpenAITextProbePrice{}
	for i, conn := range conns {
		id := fmt.Sprint("synthetic-mini-price-", i)
		_, e = f.platform.Publish(ctx, user, uuid.NewString(), qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: conn, PriceID: id, Organizations: []string{}}})
		require.NoError(t, e)
		for _, line := range pub.Payload.PlatformPrices.Prices {
			if line.ID == id {
				v := aicapability.OpenAITextProbePrice{Reference: line.ID, Version: line.Version, Model: model, ServiceTier: "default", Source: line.SourceURL, ValidFrom: line.EffectiveFrom, ValidUntil: line.EffectiveUntil, InputUSDMicros: line.Rates.InputText, OutputUSDMicros: line.Rates.OutputText}
				reviews[id] = v
				version, digest := "", wire.Digest()
				if i == 0 {
					version, digest = aicapability.OpenAIFixedMiniDiagnosticVersion, legacy.Digest()
				}
				g.Targets = append(g.Targets, qualified.FixedMiniTargetApproval{MiniProtocol: version, PlatformOpenAITextProbeTarget: qualified.PlatformOpenAITextProbeTarget{ConnectionID: conn, CredentialRevision: 1, Model: model, MaximumInputTokens: 128, MaximumOutputTokens: 32, WireSHA: digest, BoundsProofVersion: id, Price: v}})
			}
		}
	}
	require.Len(t, g.Targets, len(conns))
	review := func(digest, version string, in, out int64) (aicapability.OpenAITextProbePrice, bool) {
		p, ok := reviews[version]
		return p, ok && (digest == wire.Digest() || digest == legacy.Digest()) && in == 128 && out == 32
	}
	var sends, secretReads atomic.Int64
	var unavailable atomic.Bool
	probe := &qualified.FixedMiniDiagnostic{Grant: g, Ledger: ledger, Prices: f.platform.Catalog.Prices, Secrets: countOpenAIProbeSecret{inner: f.channels, refs: &secretReads},
		Transport: platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			sends.Add(1)
			if req.URL.String() != cred.OfficialOpenAIBaseURL+"/chat/completions" && req.URL.String() != cred.OfficialOpenAIBaseURL+"/responses" || req.GetBody != nil || req.Header.Get("Authorization") != "Bearer "+synthetic || req.Context().Err() != nil {
				return nil, errors.New("blocked non-fixture wire")
			}
			if req.URL.Path == "/v1/responses" {
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.JSONEq(t, fmt.Sprintf(`{"model":%q,"instructions":"Reply with plain text. Do not use tools.","input":"Reply only with OK.","max_output_tokens":32,"store":false,"background":false,"service_tier":"default"}`, model), string(raw))
			} else {
				var b struct {
					Model    string
					Messages []aicapability.PlainReplyMessage
					Max      int `json:"max_completion_tokens"`
					Store    *bool
					Tier     string `json:"service_tier"`
				}
				dec := json.NewDecoder(req.Body)
				dec.DisallowUnknownFields()
				if dec.Decode(&b) != nil || b.Model != model || len(b.Messages) != 2 || b.Messages[1].Content != "Reply only with OK." || b.Max != 32 || b.Store == nil || *b.Store || b.Tier != "default" {
					t.Error("unexpected Mini wire")
					return nil, errors.New("unexpected wire")
				}
			}
			if unavailable.Load() {
				return nil, context.DeadlineExceeded
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
		})}
	// Use a process-local synthetic server response; no actual RoundTripper or socket.
	baseWire := probe.Transport
	probe.Transport = platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		r, e := baseWire.RoundTrip(req)
		if e != nil {
			return nil, e
		}
		if req.URL.Path == "/v1/responses" {
			r.Header.Set("Content-Type", "application/json")
			r.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":24,"output_tokens":2,"total_tokens":26}}`, model)))
		} else {
			r.Body = newSyntheticMiniBody(model)
		}
		return r, nil
	})
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	loader := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	m := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(loader, project, "v1", nil), services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	viewer := authidentity.AuthenticatedIdentity{UserID: user, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: now.Add(time.Hour)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(401)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, r := range m.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	hit := func(callCtx context.Context, method, part, key string, input any) (int, qualified.PlatformOpenAITextProbeView) {
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		req := httptest.NewRequest(method, modelRouteBase+part, bytes.NewReader(body)).WithContext(callCtx)
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("X-Expected-Member-ID", member)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		var result struct {
			Result qualified.PlatformOpenAITextProbeView
		}
		if rr.Code == 200 {
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		}
		return rr.Code, result.Result
	}
	path := func(i int) string { return "/platform-channels/" + conns[i] + "/openai-fixed-mini-diagnostic" }
	read := func(i int, key string) (int, qualified.PlatformOpenAITextProbeView) {
		suffix := "?model=" + model
		if key != "" {
			suffix += "&requestKey=" + key
		}
		return hit(ctx, "GET", path(i)+suffix, "", nil)
	}
	cmd := func(v qualified.PlatformOpenAITextProbeView) any {
		require.NotNil(t, v.Offer)
		return map[string]string{"model": model, "expectedMemberId": member, "modelVersion": v.ModelVersion,
			"credentialRevision": fmt.Sprint(v.CredentialRevision), "offerId": v.Offer.ID, "quoteToken": v.Offer.QuoteToken}
	}
	code, _ := read(0, "")
	require.Equal(t, 404, code)
	f.platform.OpenAIFixedMiniDiagnostic = probe
	code, noOffer := read(0, "")
	require.Equal(t, 200, code)
	require.Nil(t, noOffer.Offer)
	require.Equal(t, "unproven-input-bound", noOffer.Reason)
	require.Zero(t, secretReads.Load())
	probe.Grant.MiniReview = review
	probe.MiniQuoteSigner, err = qualified.NewFixedMiniQuoteSigner(50 * time.Second)
	require.NoError(t, err)
	normalSigner := probe.MiniQuoteSigner
	probe.MiniQuoteSigner, err = qualified.NewFixedMiniQuoteSigner(1800 * time.Millisecond)
	require.NoError(t, err)
	_, expire := read(0, "")
	require.NotNil(t, expire.Offer)
	require.NotNil(t, expire.Offer.QuoteExpires)
	expiredCommand := cmd(expire)
	time.Sleep(time.Until(*expire.Offer.QuoteExpires) + 35*time.Millisecond)
	require.True(t, probe.Grant.Policy().Active(time.Now()))
	require.True(t, reviews[probe.Grant.Targets[0].BoundsProofVersion].Active(time.Now()))
	status, _ := hit(ctx, "POST", path(0), uuid.NewString(), expiredCommand)
	require.Equal(t, 409, status)
	require.Zero(t, secretReads.Load())
	require.Zero(t, sends.Load(), "the short signed quote alone expired")
	probe.MiniQuoteSigner = normalSigner
	_, a := read(0, "")
	_, b := read(1, "")
	_, c := read(2, "")
	_, dOffer := read(3, "")
	_, eOffer := read(4, "")
	require.EqualValues(t, 192, a.Offer.WorstCaseUSDMicros)
	// No price proof from ordinary Chat, Responses or product images qualifies fixed Mini.
	for _, p := range []string{"openai-text-probe", "openai-plain-chat-verification"} {
		code, result := hit(ctx, "GET", "/platform-channels/"+conns[0]+"/"+p+"?model="+model, "", nil)
		require.NotEqual(t, 200, code)
		require.Nil(t, result.Offer)
	}
	setVersion := func(i int, version string) func() {
		original := probe.Grant
		probe.Grant.Targets = append([]qualified.FixedMiniTargetApproval(nil), original.Targets...)
		for j := range probe.Grant.Targets {
			x := &probe.Grant.Targets[j]
			if x.ConnectionID == conns[i] {
				x.MiniProtocol = version
				x.WireSHA = wire.Digest()
				if version == aicapability.OpenAIFixedMiniDiagnosticVersion {
					x.WireSHA = legacy.Digest()
				}
			}
		}
		return func() { probe.Grant = original }
	}
	require.Equal(t, aicapability.OpenAIFixedMiniDiagnosticVersion, a.MiniProtocol)
	require.Equal(t, aicapability.OpenAIFixedMiniResponsesVersion, b.MiniProtocol)
	keyA := uuid.NewString()
	restore := setVersion(0, "")
	code, _ = hit(ctx, "POST", path(0), keyA, cmd(a))
	require.Equal(t, 409, code, "a v1 quote is not approval for v2")
	require.Zero(t, sends.Load())
	restore()
	var wg sync.WaitGroup
	commands := cmd(a)
	var statuses [6]int
	var causes [6]string
	require.NotNil(t, a.Offer.QuoteExpires)
	waveStarted := time.Now()
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, v := hit(ctx, "POST", path(0), keyA, commands)
			statuses[i], causes[i] = code, v.Reason
		}()
	}
	wg.Wait()
	t.Logf("fixed Mini confirm wave: HTTP=%v reasons=%q elapsed=%s quote-remaining=%s secret-reads=%d sends=%d",
		statuses, causes, time.Since(waveStarted).Round(time.Millisecond), time.Until(*a.Offer.QuoteExpires).Round(time.Millisecond), secretReads.Load(), sends.Load())
	require.EqualValues(t, 1, sends.Load())
	code, done := read(0, keyA)
	require.Equal(t, 200, code)
	require.Equal(t, "verified", done.Status)
	require.Equal(t, "OK", done.Response)
	restore = setVersion(0, "")
	code, historical := read(0, keyA)
	require.Equal(t, 200, code)
	require.Equal(t, done, historical, "the original-key receipt still describes v1")
	code, _ = hit(ctx, "POST", path(0), uuid.NewString(), cmd(a))
	require.Equal(t, 404, code)
	require.EqualValues(t, 1, sends.Load(), "new version cannot reacquire the original slot")
	restore()
	require.EqualValues(t, 26, done.Usage.Total)
	code, _ = read(1, keyA)
	require.Equal(t, 404, code)
	code, locked := read(0, "")
	require.Equal(t, 200, code)
	require.Empty(t, locked.Response)
	require.Nil(t, locked.Offer)
	code, _ = hit(ctx, "POST", path(0), uuid.NewString(), cmd(a))
	require.Equal(t, 404, code)
	code, replay := hit(ctx, "POST", path(0), keyA, cmd(a))
	require.Equal(t, 200, code)
	require.Equal(t, done, replay)
	loader.grants = nil
	code, _ = read(0, keyA)
	require.Equal(t, 403, code)
	loader.grants = []authidentity.OrganizationGrant{grant}
	viewer.UserID = "different-admin"
	code, _ = read(0, keyA)
	require.Equal(t, 404, code)
	viewer.UserID = user
	// Closed price/approval, withdrawal and shorter parent timeout are checked before work.
	oldGrant := probe.Grant
	probe.Grant.ValidUntil = now.Add(-time.Second)
	code, expired := read(0, keyA)
	require.Equal(t, 200, code)
	require.Equal(t, done, expired)
	code, stale := read(1, "")
	require.Equal(t, 200, code)
	require.Nil(t, stale.Offer)
	probe.Grant = oldGrant
	deadline, cancel := context.WithTimeout(ctx, 0)
	defer cancel()
	hit(deadline, "POST", path(1), uuid.NewString(), cmd(b))
	require.EqualValues(t, 1, sends.Load())
	code, _ = hit(ctx, "POST", path(1), keyA, cmd(b))
	require.Equal(t, 409, code, "an original key must not migrate to another approved account")
	code, _ = hit(ctx, "POST", path(1), uuid.NewString(), cmd(a))
	require.Equal(t, 409, code, "an offer is not portable between same-named accounts")
	require.EqualValues(t, 1, sends.Load())
	keyB := uuid.NewString()
	code, doneB := hit(ctx, "POST", path(1), keyB, cmd(b))
	require.Equal(t, 200, code)
	require.Equal(t, "verified", doneB.Status)
	oldSecrets := probe.Secrets
	probe.Secrets = miniDelayedSecret{inner: f.channels}
	short, cancelShort := context.WithTimeout(ctx, 900*time.Millisecond)
	keyC := uuid.NewString()
	_, _ = hit(short, "POST", path(2), keyC, cmd(c))
	cancelShort()
	probe.Secrets = oldSecrets
	require.EqualValues(t, 2, sends.Load(), "absolute short parent deadline also spans reading the credential")
	code, neverSent := read(2, keyC)
	require.Equal(t, 200, code)
	require.Equal(t, "failed", neverSent.Status)
	code, doneD := hit(ctx, "POST", path(3), uuid.NewString(), cmd(dOffer))
	require.Equal(t, 200, code)
	require.Equal(t, "verified", doneD.Status)
	code, exhausted := hit(ctx, "POST", path(4), uuid.NewString(), cmd(eOffer))
	require.Equal(t, 200, code)
	require.Equal(t, "test-budget-exhausted", exhausted.Reason)
	require.EqualValues(t, 3, sends.Load())
	// Separate epoch can exercise UNKNOWN without assigning a second allowance
	// after an unsettled attempt. UNKNOWN blocks any further grant/connection.
	probe.Grant.Version = "synthetic-mini-budget-2"
	_, aa := read(4, "")
	unavailable.Store(true)
	keyUnknown := uuid.NewString()
	code, unknown := hit(ctx, "POST", path(4), keyUnknown, cmd(aa))
	require.Equal(t, 200, code)
	require.Equal(t, "unknown", unknown.Status)
	code, orig := read(4, keyUnknown)
	require.Equal(t, 200, code)
	require.Equal(t, "unknown", orig.Status)
	restore = setVersion(4, aicapability.OpenAIFixedMiniDiagnosticVersion)
	code, originalV2 := read(4, keyUnknown)
	require.Equal(t, 200, code)
	require.Equal(t, orig, originalV2)
	require.Equal(t, aicapability.OpenAIFixedMiniResponsesVersion, originalV2.MiniProtocol)
	code, _ = hit(ctx, "POST", path(4), uuid.NewString(), cmd(aa))
	require.Equal(t, 404, code, "UNKNOWN under v2 never switches to a v1 send")
	require.EqualValues(t, 4, sends.Load())
	restore()
	// The ordinary configuration no longer installs the old paid diagnostic.
	// Its original receipts are still readable, including an unresolved one.
	noNetwork := platformProbeRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("a history lookup cannot access credentials, prices or a provider")
		return nil, nil
	})
	deployment := qualified.TextTestConfig{Version: "ordinary-tests", Source: "official-public-v1", From: now.Add(-time.Hour), Until: now.Add(time.Hour),
		Operator: qualified.PlatformOpenAITextProbeOperator{Organization: org, Project: project, Actor: user, Member: member},
		Accounts: []qualified.TextTestAccount{{ConnectionID: conns[1], Provider: "openai", CredentialRevision: 1}}}
	ordinary, e := qualified.NewTextTests(deployment, ledger, f.channels, noNetwork, noNetwork)
	require.NoError(t, e)
	f.platform.OpenAIFixedMiniDiagnostic = nil
	f.platform.TextTests = ordinary
	count := secretReads.Load()
	code, saved := read(1, keyB)
	require.Equal(t, 200, code)
	require.Equal(t, doneB, saved)
	require.Nil(t, saved.Offer)
	code, oldUnknown := read(4, keyUnknown)
	require.Equal(t, 200, code)
	require.Equal(t, orig, oldUnknown)
	code, _ = read(1, keyUnknown)
	require.Equal(t, 404, code)
	code, _ = read(1, "")
	require.Equal(t, 404, code)
	code, _ = hit(ctx, "POST", path(1), keyB, cmd(b))
	require.Equal(t, 409, code)
	viewer.UserID = "different-admin"
	code, _ = read(1, keyB)
	require.Equal(t, 403, code)
	viewer.UserID = user
	loader.grants = nil
	code, _ = read(1, keyB)
	require.Equal(t, 403, code)
	loader.grants = []authidentity.OrganizationGrant{grant}
	require.Equal(t, count, secretReads.Load())
	f.platform.OpenAIFixedMiniDiagnostic = probe
	f.platform.TextTests = nil
	code, _ = hit(ctx, "POST", path(4), uuid.NewString(), cmd(aa))
	require.Equal(t, 404, code)
	rotated, e := f.management.Publish(ctx, cred.PlatformOwner, user, conns[4], uuid.NewString(), cred.ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: synthetic})
	require.NoError(t, e)
	require.EqualValues(t, 2, rotated.Connection.Revision)
	f.platform.TextTests = ordinary
	code, _ = read(4, keyUnknown)
	require.Equal(t, 404, code)
	f.platform.TextTests = nil
	code, _ = read(4, keyUnknown)
	require.Equal(t, 404, code)
	_, fresh := read(5, "")
	probe.Grant.Version = "synthetic-mini-budget-3"
	_, fresh = read(5, "")
	code, held := hit(ctx, "POST", path(5), uuid.NewString(), cmd(fresh))
	require.Equal(t, 200, code)
	require.Equal(t, "prior-test-awaits-verification", held.Reason)
	require.EqualValues(t, 4, sends.Load())
	var billing []string
	require.NoError(t, f.db.Raw("SELECT DISTINCT billing_mode FROM public.ai_invocations").Scan(&billing).Error)
	require.Equal(t, []string{"platform_verification"}, billing)
	rows, e := f.platform.List(ctx)
	require.NoError(t, e)
	for _, row := range rows {
		require.Empty(t, row.VerifiedTextModels)
		require.Empty(t, row.VerifiedOpenAITextProbes)
		require.Empty(t, row.Publication.Organizations)
	}
}
func newSyntheticMiniBody(model string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"fixture","object":"chat.completion","model":%q,"service_tier":"default","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`, model)))
}

func fixturePlatformTestLedger(t *testing.T, f *responsesFixture) *led.GormInvocationRecorder {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, led.AutoMigrateInvocationLedger(f.db))
	for _, row := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
		"ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check, ADD CONSTRAINT ai_invocations_billing_mode_check CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))",
	} {
		require.NoError(t, f.db.Exec(row).Error)
	}
	// Exercise the same owner-verified, read-only price fence used by the local deployment.
	db := fencePlatformOrdinaryChatFixture(t, f)
	ledger, err := led.NewStartupInvocationRecorder(ctx, db)
	require.NoError(t, err)
	require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
	return ledger
}
