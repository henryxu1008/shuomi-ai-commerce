//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type platformProbeRoundTrip func(*http.Request) (*http.Response, error)

func (f platformProbeRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAIPlatformTextSelfVerificationSignedHTTP(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member = "openai-probe-maintainer", "openai-probe-project", "openai-probe-member"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	require.NoError(t, aistore.AutoMigrateInvocationLedger(f.db))
	for _, sql := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
		"ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check, ADD CONSTRAINT ai_invocations_billing_mode_check CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))",
	} {
		require.NoError(t, f.db.Exec(sql).Error)
	}
	ledgerDB := f.db
	if os.Getenv("RUN_PLATFORM_PLAIN_CHAT_VERIFY_BROWSER") == "1" || os.Getenv("RUN_PLATFORM_BAILIAN_PLAIN_CHAT_VERIFY_BROWSER") == "1" {
		ledgerDB = fencePlatformOrdinaryChatFixture(t, &f)
	}
	ledger, err := aistore.NewStartupInvocationRecorder(ctx, ledgerDB)
	require.NoError(t, err)
	require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
	const synthetic = "fixture-only-openai-platform-never-live"
	create := func(label string) credential.ManagedConnection {
		result, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, "fixture-actor", uuid.NewString(),
			credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: label, APIKey: synthetic})
		require.NoError(t, err)
		return result.Connection
	}
	first, second := create("First official account"), create("Second official account")
	models := []string{"fixture-probe-output-A", "fixture-probe-missing-usage", "fixture-probe-other-account"}
	conns := []credential.ManagedConnection{first, first, second}
	lifecycle := os.Getenv("RUN_PLATFORM_ACCOUNT_LIFECYCLE_BROWSER") == "1"
	if lifecycle {
		models[0] = "gpt-4.1-2025-04-14"
	}
	if !lifecycle && os.Getenv("RUN_PLATFORM_OPENAI_PROBE_BROWSER") != "1" &&
		os.Getenv("RUN_PLATFORM_PLAIN_CHAT_VERIFY_BROWSER") != "1" && os.Getenv("RUN_PLATFORM_BAILIAN_PLAIN_CHAT_VERIFY_BROWSER") != "1" {
		models = append(models, models[0], models[1])
		conns = append(conns, second, second)
	}
	versions := make([]string, len(models))
	revs := map[string]string{}
	now := time.Now().UTC()
	g := qualified.PlatformOpenAITextProbeGrant{Version: "synthetic-platform-ceiling", ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), LimitUSDMicros: 600}
	for i, m := range models {
		c := conns[i]
		if !lifecycle || i != 0 {
			rev := revs[c.ConnectionID]
			if rev == "" {
				rev = d.NoRevision
			}
			record, err := f.platform.PublishModel(ctx, "fixture-actor", uuid.NewString(), qualified.PlatformPublishInput{
				ExpectedRevision: rev, RegisteredText: true, ModelAction: "register", CapabilityProfile: credential.OpenAIResponsesTemplate,
				ExpectedConnectionRevision: c.Revision, Channel: d.PlatformChannel{ConnectionID: c.ConnectionID},
				TextModel: &d.PlatformTextModelInput{Model: m, Organizations: []string{}},
			}, func(context.Context) bool { return true })
			require.NoError(t, err)
			revs[c.ConnectionID] = record.ID
			for _, saved := range record.Payload.PlatformChannel.TextModels {
				if saved.Model == m {
					versions[i] = saved.Version
				}
			}
		}
		wire, ok := governed.NewOpenAITextProbeWire(m, 32)
		require.True(t, ok)
		g.Targets = append(g.Targets, qualified.PlatformOpenAITextProbeTarget{ConnectionID: c.ConnectionID, CredentialRevision: c.Revision,
			Model: m, MaximumInputTokens: 64, MaximumOutputTokens: 32, BoundsProofVersion: "synthetic-wire-bound-v1", WireSHA: wire.Digest(),
			Price: aicapability.OpenAITextProbePrice{Reference: "synthetic-verified-reference-v1", Version: "supplier-rate-v1", Model: m, ServiceTier: "default",
				Source: "https://developers.openai.com/api/docs/pricing", ValidFrom: now.Add(-2 * time.Hour), ValidUntil: now.Add(2 * time.Hour),
				InputUSDMicros: 1_000_000, OutputUSDMicros: 2_000_000}})
	}
	noProof := g
	require.True(t, noProof.ValidForReceiptRead())
	require.False(t, noProof.Validate())
	g.Bounds = aicapability.SyntheticOpenAIProbeBounds(t)
	require.True(t, g.Validate())
	tampered := func(edit func(*qualified.PlatformOpenAITextProbeTarget)) qualified.PlatformOpenAITextProbeGrant {
		bad := g
		bad.Targets = append([]qualified.PlatformOpenAITextProbeTarget(nil), g.Targets...)
		edit(&bad.Targets[0])
		require.False(t, bad.Validate())
		return bad
	}
	understated := tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.MaximumInputTokens = 1 })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.MaximumInputTokens = 63 })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.MaximumInputTokens = 128 })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) {
		x.MaximumOutputTokens = 16
		w, _ := governed.NewOpenAITextProbeWire(x.Model, 16)
		x.WireSHA = w.Digest()
	})
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) {
		x.Model = "unapproved-model"
		x.Price.Model = x.Model
		w, _ := governed.NewOpenAITextProbeWire(x.Model, 32)
		x.WireSHA = w.Digest()
	})
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.BoundsProofVersion = "arbitrary-label" })
	// A valid URL, evidence ID, version and digest cannot certify the numbers.
	underpriced := tampered(func(x *qualified.PlatformOpenAITextProbeTarget) {
		x.Price.InputUSDMicros, x.Price.OutputUSDMicros = 1, 1
	})
	require.True(t, underpriced.ValidForReceiptRead())
	cheap, ok := underpriced.Targets[0].Price.Cost(64, 32)
	require.True(t, ok)
	require.EqualValues(t, 1, cheap)
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.InputUSDMicros-- })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.OutputUSDMicros++ })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.Version = "supplier-rate-v2" })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.Reference = "another-reference" })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) {
		x.Price.Source = "https://developers.openai.com/api/docs/models/" + x.Model
	})
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.ValidFrom = now.Add(-48 * time.Hour) })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.ValidUntil = now.Add(48 * time.Hour) })
	narrowed := g
	narrowed.Targets = append([]qualified.PlatformOpenAITextProbeTarget(nil), g.Targets...)
	narrowed.Targets[0].Price.ValidFrom, narrowed.Targets[0].Price.ValidUntil = g.ValidFrom, g.ValidUntil
	require.True(t, narrowed.Validate())
	wrongPrice := tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.Model = models[1] })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.ServiceTier = "priority" })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.Version = "" })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.ValidUntil = g.ValidUntil.Add(-time.Second) })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.Price.Source = "https://example.invalid/pricing" })
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) {
		x.Price.Source = "https://developers.openai.com/api/docs/models/another-model"
	})
	tampered(func(x *qualified.PlatformOpenAITextProbeTarget) { x.WireSHA = g.Targets[1].WireSHA })
	claims := map[string]d.Revision{}
	for _, c := range conns {
		r, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(c.ConnectionID))
		require.NoError(t, e)
		claims[c.ConnectionID] = r
	}
	var sends, secretReads atomic.Int64
	touching := make(chan struct{})
	unblock := make(chan struct{})
	sim := httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		var p map[string]any
		if e := json.NewDecoder(r.Body).Decode(&p); e != nil {
			http.Error(w, "bad fixture", 400)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer "+synthetic ||
			p["store"] != false || p["background"] != false || p["service_tier"] != "default" || p["max_output_tokens"] != float64(32) ||
			p["tools"] != nil || p["input"] != "Reply only with OK." {
			http.Error(w, "bad fixture", 400)
			t.Error("unexpected outbound scope")
			return
		}
		model, _ := p["model"].(string)
		response := map[string]any{"id": "resp_synthetic", "model": model, "status": "completed", "service_tier": "default",
			"output": []any{map[string]any{"type": "message", "role": "assistant", "status": "completed",
				"content": []any{map[string]any{"type": "output_text", "text": "OK"}}}}}
		if model == models[0] {
			close(touching)
			select {
			case <-unblock:
			case <-r.Context().Done():
				return
			}
			response["usage"] = map[string]int{"input_tokens": 24, "output_tokens": 2, "total_tokens": 26}
		} else if model != models[1] {
			http.Error(w, "bad fixture", 400)
			t.Error("unexpected model")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "synthetic-provider-opaque")
		_ = json.NewEncoder(w).Encode(response)
	}))
	defer sim.Close()
	stub, _ := url.Parse(sim.URL)
	transport := sim.Client().Transport
	f.platform.OpenAITextProbe = &qualified.PlatformOpenAITextProbe{Grant: g, Ledger: ledger, Secrets: countOpenAIProbeSecret{inner: f.channels, refs: &secretReads},
		Transport: platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			require.Equal(t, credential.OfficialOpenAIBaseURL+"/responses", req.URL.String())
			safe := req.Clone(req.Context())
			safe.URL.Scheme, safe.URL.Host, safe.Host = stub.Scheme, stub.Host, stub.Host
			return transport.RoundTrip(safe)
		})}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	who := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	load := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{who}}
	module := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(load, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	router := gin.New()
	for _, r := range module.selectionRoutes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	viewer := authidentity.AuthenticatedIdentity{UserID: "probe-operator", HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org,
		EffectiveMemberID: member, Roles: who.Roles, OrganizationGrants: []authidentity.OrganizationGrant{who}, TokenExpiresAt: now.Add(time.Hour)}
	handler := func(id authidentity.AuthenticatedIdentity, method, path, key string, payload any) *httptest.ResponseRecorder {
		var b []byte
		if payload != nil {
			b, _ = json.Marshal(payload)
		}
		req := httptest.NewRequest(method, modelRouteBase+path, bytes.NewReader(b))
		req = req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), id))
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if os.Getenv("RUN_PLATFORM_BAILIAN_PLAIN_CHAT_VERIFY_BROWSER") == "1" {
		close(unblock)
		runPlatformBailianPlainChatVerification(t, f, module, viewer, ledger, handler)
		require.Zero(t, sends.Load())
		require.Zero(t, secretReads.Load())
		return
	}
	if os.Getenv("RUN_PLATFORM_PLAIN_CHAT_VERIFY_BROWSER") == "1" {
		close(unblock)
		runPlatformPlainChatVerification(t, f, module, viewer, ledger, first, second, models, synthetic, handler)
		require.Zero(t, sends.Load())
		require.Zero(t, secretReads.Load())
		return
	}
	if lifecycle {
		close(unblock)
		runPlatformAccountLifecycle(t, f, module, viewer, first, models[0])
		require.EqualValues(t, 1, sends.Load(), "only the explicit connection test reaches the fake provider")
		require.EqualValues(t, 1, secretReads.Load())
		return
	}
	if os.Getenv("RUN_PLATFORM_OPENAI_PROBE_BROWSER") == "1" {
		close(unblock)
		browser := gin.New()
		browser.Use(func(c *gin.Context) {
			if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
		})
		for _, r := range module.routes() {
			browser.Handle(r.Method, r.Path, r.Handler)
		}
		backend := httptest.NewServer(browser)
		defer backend.Close()
		runModelSettingsBrowserFixture(t, backend.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
			"PLATFORM_MODELS_FIXTURE_OPENAI_PROBE=1", "PLATFORM_MODELS_FIXTURE_CONNECTION="+first.ConnectionID,
			"PLATFORM_MODELS_FIXTURE_SECOND="+second.ConnectionID, "PLATFORM_MODELS_FIXTURE_MODEL_A="+models[0],
			"PLATFORM_MODELS_FIXTURE_MODEL_B="+models[1], "PLATFORM_MODELS_FIXTURE_MODEL_C="+models[2])
		require.EqualValues(t, 2, sends.Load(), "two explicit fixture runs only; no background, repeat or cross-account sends")
		require.EqualValues(t, 2, secretReads.Load())
		for id, before := range claims {
			after, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(id))
			require.NoError(t, e)
			require.Equal(t, before, after)
		}
		return
	}
	urlFor := func(c string) string { return "/platform-channels/" + c + "/openai-text-probe" }
	type result struct {
		Result qualified.PlatformOpenAITextProbeView `json:"result"`
	}
	decode := func(rec *httptest.ResponseRecorder) qualified.PlatformOpenAITextProbeView {
		t.Helper()
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var r result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &r))
		return r.Result
	}
	read := func(i int) qualified.PlatformOpenAITextProbeView {
		return decode(handler(viewer, http.MethodGet, urlFor(conns[i].ConnectionID)+"?model="+url.QueryEscape(models[i]), "", nil))
	}
	start := func(i int, offer *qualified.PlatformOpenAITextProbeOffer, key string) *httptest.ResponseRecorder {
		return handler(viewer, http.MethodPost, urlFor(conns[i].ConnectionID), key, map[string]any{
			"model": models[i], "modelVersion": versions[i], "credentialRevision": "1", "offerId": offer.ID, "expectedMemberId": member,
		})
	}
	a, b, c := read(0), read(1), read(2)
	require.Equal(t, "ready", a.Status)
	require.Equal(t, int64(128), a.Offer.WorstCaseUSDMicros)
	require.Zero(t, sends.Load())
	require.Zero(t, secretReads.Load())
	wrong := viewer
	wrong.EffectiveOrganizationID = "another-tenant"
	require.Equal(t, 403, handler(wrong, http.MethodGet, urlFor(first.ConnectionID)+"?model="+models[0], "", nil).Code)
	require.Equal(t, 409, start(0, b.Offer, uuid.NewString()).Code)
	// A filtered relation does not prove a test never reached the server.
	require.NoError(t, f.db.Exec("ALTER TABLE public.ai_invocations ENABLE ROW LEVEL SECURITY").Error)
	unavailable := handler(viewer, http.MethodGet, urlFor(first.ConnectionID)+"?model="+models[0], "", nil)
	require.NotEqual(t, http.StatusOK, unavailable.Code)
	require.NoError(t, f.db.Exec("ALTER TABLE public.ai_invocations DISABLE ROW LEVEL SECURITY").Error)
	for _, altered := range []authidentity.OrganizationGrant{
		{AuthorizationID: member, OrganizationID: org, ProjectID: "wrong-project", Roles: who.Roles},
		{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"listingkit_viewer"}},
	} {
		load.grants = []authidentity.OrganizationGrant{altered}
		require.Equal(t, 403, handler(viewer, http.MethodGet, urlFor(first.ConnectionID)+"?model="+models[0], "", nil).Code)
		require.Equal(t, 403, start(0, a.Offer, uuid.NewString()).Code)
	}
	load.grants = []authidentity.OrganizationGrant{who}
	for _, grant := range []qualified.PlatformOpenAITextProbeGrant{noProof, understated} {
		f.platform.OpenAITextProbe.Grant = grant
		view := read(0)
		require.Nil(t, view.Offer)
		require.Equal(t, "unproven-input-bound", view.Reason)
		require.Equal(t, 409, start(0, a.Offer, uuid.NewString()).Code)
	}
	for _, grant := range []qualified.PlatformOpenAITextProbeGrant{wrongPrice, underpriced} {
		f.platform.OpenAITextProbe.Grant = grant
		view := read(0)
		require.Nil(t, view.Offer)
		require.Equal(t, "no-priced-approval", view.Reason)
		require.Equal(t, 409, start(0, a.Offer, uuid.NewString()).Code)
	}
	f.platform.OpenAITextProbe.Grant = g
	require.Zero(t, sends.Load())
	require.Zero(t, secretReads.Load())
	key := uuid.NewString()
	resultA := make(chan *httptest.ResponseRecorder, 1)
	go func() { resultA <- start(0, a.Offer, key) }()
	select {
	case <-touching:
	case <-time.After(5 * time.Second):
		t.Fatal("synthetic TLS request not reached")
	}
	same := decode(start(0, a.Offer, uuid.NewString()))
	require.Equal(t, "checking", same.Status)
	meta, err := f.channels.Metadata(ctx, credential.PlatformOwner, first.ConnectionID)
	require.NoError(t, err)
	ref := aicapability.OpenAITextProbeReference(first.ConnectionID, meta.Reference, meta.EndpointDigest, models[0], versions[0])
	original, found, err := ledger.FindOpenAITextProbe(ctx, org, aicapability.OpenAITextProbeInvocationID(ref))
	require.NoError(t, err)
	require.True(t, found)
	// Even an internally consistent lower charge with a live scope and matching
	// grant fingerprint cannot get past the payer lock for an unclaimed target.
	forged := original
	forged.ModelID = models[1]
	forged.MaximumPromptTokens = 1
	forged.ConfigurationVersion = versions[1]
	forged.InputHash = g.Targets[1].WireSHA
	proof := *original.PlatformVerification
	evidence := *proof.OpenAI
	proof.Reference = aicapability.OpenAITextProbeReference(first.ConnectionID, meta.Reference, meta.EndpointDigest, forged.ModelID, forged.ConfigurationVersion)
	forged.InvocationID = aicapability.OpenAITextProbeInvocationID(proof.Reference)
	evidence.Price = g.Targets[1].Price
	evidence.ModelRevision = forged.ConfigurationVersion
	evidence.WireSHA = forged.InputHash
	evidence.WorstCaseUSDMicros, _ = evidence.Price.Cost(forged.MaximumPromptTokens, forged.MaximumCompletionTokens)
	proof.OpenAI = &evidence
	forged.PlatformVerification = &proof
	checked := false
	admitted, err := ledger.ClaimOpenAITextProbe(ctx, forged, g.Policy(), func(context.Context) bool { checked = true; return true })
	require.True(t, checked)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.False(t, admitted)
	// Keep the reviewed wire, token bounds, source, revision and grant ID.
	// Even a self-consistent 1 microdollar fact cannot bypass the payer lock.
	forged.MaximumPromptTokens = 64
	evidence.Price.InputUSDMicros, evidence.Price.OutputUSDMicros = 1, 1
	evidence.WorstCaseUSDMicros, _ = evidence.Price.Cost(forged.MaximumPromptTokens, forged.MaximumCompletionTokens)
	require.EqualValues(t, 1, evidence.WorstCaseUSDMicros)
	checked = false
	admitted, err = ledger.ClaimOpenAITextProbe(ctx, forged, g.Policy(), func(context.Context) bool { checked = true; return true })
	require.True(t, checked)
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.False(t, admitted)
	_, found, err = ledger.FindOpenAITextProbe(ctx, org, forged.InvocationID)
	require.NoError(t, err)
	require.False(t, found)
	policy := aicapability.SharedPlatformSendPolicy{Account: aicapability.OpenAITextProbeAccount, Window: time.Hour, ActualLimitMicropoints: 1000, MaxInFlight: 1}
	claimed, err := ledger.ClaimSharedPlatformDispatch(ctx, original, policy, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		t.Error("old platform account policy must never see an OpenAI fee fact")
		return policy, nil
	})
	require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
	require.False(t, claimed)
	busy := decode(start(2, c.Offer, uuid.NewString()))
	require.Equal(t, "prior-test-awaits-verification", busy.Reason)
	close(unblock)
	passed := decode(<-resultA)
	require.Equal(t, "verified", passed.Status)
	require.Equal(t, "OK", passed.Response)
	require.Equal(t, 26, passed.Usage.Total)
	require.Equal(t, passed, read(0))
	require.Equal(t, passed, decode(start(0, a.Offer, key)))
	require.EqualValues(t, 1, sends.Load())
	require.EqualValues(t, 1, secretReads.Load())
	// Lose the trusted proof after the payer claim and secret read. Even on the
	// same model in a different authorized account, the final send must stop.
	originalProbe := f.platform.OpenAITextProbe
	for _, i := range []int{3, 4} {
		revoked := *originalProbe
		var revokedReads atomic.Int64
		revoked.Secrets = countOpenAIProbeSecret{inner: f.channels, refs: &revokedReads, after: func() {
			if i == 3 {
				revoked.Grant = noProof
				return
			}
			// The original approved model and wire still match; only the rates
			// change after decryption, before the final transport gate.
			revoked.Grant.Targets = append([]qualified.PlatformOpenAITextProbeTarget(nil), g.Targets...)
			price := &revoked.Grant.Targets[i].Price
			price.InputUSDMicros, price.OutputUSDMicros = 1, 1
		}}
		revoked.Transport = platformProbeRoundTrip(func(*http.Request) (*http.Response, error) {
			t.Fatal("stale proof reached transport")
			return nil, nil
		})
		f.platform.OpenAITextProbe = &revoked
		lastOffer := read(i).Offer
		require.NotNil(t, lastOffer)
		denied := decode(start(i, lastOffer, uuid.NewString()))
		require.Equal(t, "failed", denied.Status)
		require.Equal(t, "rejected_before_dispatch", denied.Reason)
		require.EqualValues(t, 1, revokedReads.Load())
		f.platform.OpenAITextProbe = originalProbe
		require.Equal(t, denied, read(i))
		require.EqualValues(t, 1, sends.Load())
	}
	// Extending a spent grant under the same designation cannot authorize another call.
	raised := g
	raised.LimitUSDMicros++
	f.platform.OpenAITextProbe.Grant = raised
	newOffer := read(1).Offer
	require.NotEqual(t, b.Offer.ID, newOffer.ID)
	require.Equal(t, "test-budget-exhausted", decode(start(1, newOffer, uuid.NewString())).Reason)
	require.EqualValues(t, 1, sends.Load())
	require.EqualValues(t, 1, secretReads.Load())
	f.platform.OpenAITextProbe.Grant = g
	x := decode(start(1, b.Offer, uuid.NewString()))
	require.Equal(t, "unknown", x.Status)
	require.Equal(t, "probe_usage_unverified", x.Reason)
	require.Nil(t, x.Usage)
	require.Equal(t, x, decode(start(1, b.Offer, uuid.NewString())))
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, secretReads.Load())
	require.Equal(t, "prior-test-awaits-verification", decode(start(2, c.Offer, uuid.NewString())).Reason)
	require.EqualValues(t, 2, sends.Load())
	// The original UNKNOWN is still readable without a current proof, secrets or transport.
	active := f.platform.OpenAITextProbe
	for _, grant := range []qualified.PlatformOpenAITextProbeGrant{noProof, underpriced} {
		f.platform.OpenAITextProbe = &qualified.PlatformOpenAITextProbe{Grant: grant, Ledger: ledger}
		require.Equal(t, x, read(1))
		require.Equal(t, x, decode(start(1, b.Offer, uuid.NewString())))
	}
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, secretReads.Load())
	f.platform.OpenAITextProbe = active
	rotated, err := f.management.Publish(ctx, credential.PlatformOwner, "fixture-actor", first.ConnectionID, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: first.Revision, APIKey: "synthetic-rotated-probe-key"})
	require.NoError(t, err)
	require.Equal(t, first.Revision+1, rotated.Connection.Revision)
	current := read(0)
	require.Equal(t, first.Revision+1, current.CredentialRevision)
	require.Equal(t, "no-priced-approval", current.Reason)
	require.Empty(t, current.Response)
	require.Equal(t, 409, start(0, a.Offer, key).Code, "old receipt is not returned for the replacement credential")
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, secretReads.Load())
	for id, before := range claims {
		after, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(id))
		require.NoError(t, e)
		require.Equal(t, before, after)
	}
	require.Empty(t, f.platform.OpenAITextEvidence, "diagnostic never promotes a business model qualification")
	var rows []struct {
		Outcome            string
		OfficialTariffJSON string
	}
	require.NoError(t, f.db.Table("ai_invocations").Where("provider_id=?", "openai").Order("started_at").Select("outcome,official_tariff_json").Scan(&rows).Error)
	require.Len(t, rows, 4)
	require.Equal(t, "succeeded", rows[0].Outcome)
	require.Equal(t, "failed", rows[1].Outcome)
	require.Equal(t, "failed", rows[2].Outcome)
	require.Equal(t, "dispatched", rows[3].Outcome)
	for _, row := range rows {
		require.NotContains(t, row.OfficialTariffJSON, synthetic)
		require.NotContains(t, row.OfficialTariffJSON, "Reply only")
		require.Contains(t, row.OfficialTariffJSON, "openai-platform-responses-text-v1")
	}
}

type countOpenAIProbeSecret struct {
	inner credential.SecretReader
	refs  *atomic.Int64
	after func()
}

func (f countOpenAIProbeSecret) Resolve(ctx context.Context, org, id, reference string) (credential.Secret, error) {
	f.refs.Add(1)
	secret, err := f.inner.Resolve(ctx, org, id, reference)
	if err == nil && f.after != nil {
		f.after()
	}
	return secret, err
}
