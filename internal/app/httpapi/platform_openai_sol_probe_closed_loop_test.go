//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

// This is the real formal endpoint and payer ledger in disposable Postgres,
// with an in-process supplier fake and an independently injected fake reviewed
// wire/tariff. It never attaches a network transport or a production credential.
func TestPlatformSolFormalProbeConfirmationAndUnknownClosedLoop(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member, actor = "sol-probe-fixture-org", "sol-probe-fixture-project", "sol-probe-fixture-member", "sol-probe-fixture-actor"
	const model = governed.OpenAISolCountModel
	const authToken = "sol-probe-fixture-only"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	now := time.Now().UTC()
	require.NoError(t, aistore.AutoMigrateInvocationLedger(f.db))
	for _, sql := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
		"ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check, ADD CONSTRAINT ai_invocations_billing_mode_check CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))",
	} {
		require.NoError(t, f.db.Exec(sql).Error)
	}
	ledger, err := aistore.NewStartupInvocationRecorder(ctx, f.db)
	require.NoError(t, err)
	require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
	type target struct {
		conn         credential.ManagedConnection
		row          d.PlatformTextModel
		registration d.Revision
		key          string
	}
	create := func(name, key string) target {
		a, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, actor, uuid.NewString(), credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: name, APIKey: key})
		require.NoError(t, err)
		revision, err := f.platform.PublishModel(ctx, actor, uuid.NewString(), q.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: a.Connection.Revision,
			RegisteredText: true, ModelAction: "register", CapabilityProfile: credential.OpenAIResponsesTemplate, Channel: d.PlatformChannel{ConnectionID: a.Connection.ConnectionID},
			TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}}}, func(context.Context) bool { return true })
		require.NoError(t, err)
		require.Len(t, revision.Payload.PlatformChannel.TextModels, 1)
		m := revision.Payload.PlatformChannel.TextModels[0]
		require.Empty(t, m.PriceID)
		require.Empty(t, m.Organizations)
		return target{conn: a.Connection, row: m, registration: revision, key: key}
	}
	known := create("Sol fixture verified", "fake-sol-verified-only")
	lost := create("Sol fixture unknown", "fake-sol-unknown-only")
	barred := create("Sol fixture blocked", "fake-sol-never-send")
	targets := []target{known, lost, barred}
	fixtureProof, syntheticTariff := aicapability.SyntheticSolProbeReviewedBounds(t, now)
	wire, ok := governed.NewOpenAITextProbeWire(model, 32)
	require.True(t, ok)
	require.Equal(t, aicapability.SyntheticSolProbeWireSHA, wire.Digest())
	worst, ok := syntheticTariff.Cost(128, 32)
	require.True(t, ok)
	require.EqualValues(t, 736, worst)
	grant := q.PlatformOpenAITextProbeGrant{Version: "sol-isolated-fixture-grant", ValidFrom: now, ValidUntil: now.Add(2 * time.Minute), LimitUSDMicros: 3 * worst}
	for _, a := range targets {
		grant.Targets = append(grant.Targets, q.PlatformOpenAITextProbeTarget{ConnectionID: a.conn.ConnectionID, CredentialRevision: a.conn.Revision, Model: model,
			BoundsProofVersion: aicapability.SyntheticSolProbeProofVersion, WireSHA: wire.Digest(), MaximumInputTokens: 128, MaximumOutputTokens: 32, Price: syntheticTariff})
	}
	require.True(t, grant.ValidForReceiptRead())
	require.False(t, grant.Validate())
	var sentKnown, sentLost, counted, secretReads atomic.Int64
	fakeSourceStarted, releaseFakeSource := make(chan struct{}), make(chan struct{})
	browserMode := os.Getenv("RUN_PLATFORM_SOL_PROBE_EDGE") == "1"
	actual := &q.PlatformOpenAITextProbe{OriginalResponsesReceipts: true, Grant: grant, Ledger: ledger, Secrets: countOpenAIProbeSecret{inner: f.channels, refs: &secretReads},
		Transport: platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(raw)
			if r.Method != "POST" || r.URL.String() != credential.OfficialOpenAIBaseURL+"/responses" || hex.EncodeToString(sum[:]) != aicapability.SyntheticSolProbeWireSHA ||
				r.GetBody != nil || !aicapability.IsScopedCommandID("oaip-", r.Header.Get("X-Client-Request-Id")) {
				t.Error("fake supplier received an unreviewed or replayable request")
				return nil, errors.New("unreviewed fixture wire")
			}
			switch r.Header.Get("Authorization") {
			case "Bearer " + known.key:
				sentKnown.Add(1)
				if !browserMode {
					close(fakeSourceStarted)
					select {
					case <-releaseFakeSource:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
				}
			case "Bearer " + lost.key:
				sentLost.Add(1)
				return nil, io.ErrUnexpectedEOF
			default:
				t.Error("fake supplier received a credential outside the fixture")
				return nil, errors.New("wrong fixture account")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}, "X-Request-Id": []string{"fake-sol-receipt"}},
				Body: io.NopCloser(strings.NewReader(`{"object":"response","id":"resp_fake_sol","model":"gpt-6.2-sol","status":"completed","service_tier":"default","store":false,"background":false,"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":24,"output_tokens":2,"total_tokens":26}}`))}, nil
		}),
	}
	f.platform.OpenAITextProbe = actual
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	maintainer := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	load := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{maintainer}}
	mod := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(load, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	identity := authidentity.AuthenticatedIdentity{UserID: actor, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: maintainer.Roles,
		OrganizationGrants: []authidentity.OrganizationGrant{maintainer}, TokenExpiresAt: now.Add(time.Hour)}
	router := gin.New()
	router.Use(func(x *gin.Context) {
		if x.GetHeader("Authorization") != "Bearer "+authToken {
			x.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		x.Request = x.Request.WithContext(authidentity.WithAuthenticatedIdentity(x.Request.Context(), identity))
	})
	for _, r := range mod.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	request := func(a target, method, suffix, key string, payload any) *httptest.ResponseRecorder {
		var b []byte
		if payload != nil {
			var err error
			b, err = json.Marshal(payload)
			require.NoError(t, err)
		}
		r := httptest.NewRequest(method, modelRouteBase+"/platform-channels/"+a.conn.ConnectionID+"/openai-text-probe"+suffix, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+authToken)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Expected-Member-ID", identity.EffectiveMemberID)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		return rec
	}
	decode := func(r *httptest.ResponseRecorder) q.PlatformOpenAITextProbeView {
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var payload struct{ Result q.PlatformOpenAITextProbeView }
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &payload))
		return payload.Result
	}
	receipt := func(a target, key string) *httptest.ResponseRecorder {
		return request(a, http.MethodGet, "/receipts/"+key, "", nil)
	}
	read := func(a target) q.PlatformOpenAITextProbeView {
		return decode(request(a, http.MethodGet, "?model="+model, "", nil))
	}
	confirm := func(a target, key, offer string) *httptest.ResponseRecorder {
		return request(a, http.MethodPost, "", key, map[string]string{
			"model": model, "modelVersion": a.row.Version, "credentialRevision": "1", "offerId": offer, "expectedMemberId": member})
	}
	op := q.PlatformOpenAITextProbeOperator{Actor: actor, Organization: org, Member: member, Project: project}
	authorize := func(context.Context) bool { return true }
	for _, a := range targets[:2] {
		readTarget := func(ctx context.Context) (q.OpenAISolCountTarget, string, error) {
			target, err := f.platform.ObserveOpenAISolCountTarget(ctx, op, a.conn.ConnectionID, authorize)
			return target, "fixture-count-not-reviewed-tariff", err
		}
		countTarget, version, err := readTarget(ctx)
		require.NoError(t, err)
		key := uuid.NewString()
		preparation, err := q.NewOpenAISolCountPreparation(q.OpenAISolCountPlan{Target: countTarget, Version: version, RequestKey: key, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(50 * time.Second)},
			func(_ context.Context, tgt q.OpenAISolCountTarget, count governed.OpenAISolCountWire) ([]byte, error) {
				counted.Add(1)
				if tgt != countTarget || count.CreateSHA != aicapability.SyntheticSolProbeWireSHA || count.Endpoint != governed.OpenAISolCountEndpoint {
					t.Error("fake counting received the wrong target or wire")
				}
				return []byte(`{"object":"response.input_tokens","input_tokens":24}`), nil
			})
		require.NoError(t, err)
		result, err := preparation.Prepare(ctx, op, key, readTarget)
		require.NoError(t, err)
		require.Equal(t, "counted-no-generation-proof", result.Status)
		require.EqualValues(t, 24, result.InputTokens)
		blocked := read(a)
		require.Equal(t, "unproven-input-bound", blocked.Reason)
		require.Nil(t, blocked.Offer)
	}
	require.EqualValues(t, 2, counted.Load())
	require.Zero(t, secretReads.Load())
	require.Zero(t, sentKnown.Load())
	require.Zero(t, sentLost.Load())

	// Only this test-only independent installation creates an offer, not the
	// Count response/body. The owner may quote, but no send before confirmation.
	actual.Grant.Bounds = fixtureProof
	require.True(t, actual.Grant.Validate())
	ready := map[string]*q.PlatformOpenAITextProbeOffer{}
	for _, a := range targets {
		got := read(a)
		require.Equal(t, "ready", got.Status)
		require.NotNil(t, got.Offer)
		require.Equal(t, worst, got.Offer.WorstCaseUSDMicros)
		ready[a.conn.ConnectionID] = got.Offer
	}
	require.Equal(t, http.StatusConflict, confirm(lost, uuid.NewString(), ready[known.conn.ConnectionID].ID).Code)
	require.Zero(t, secretReads.Load())
	if browserMode {
		backend := httptest.NewServer(router)
		defer backend.Close()
		runModelSettingsBrowserFixture(t, backend.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
			"PLATFORM_MODELS_FIXTURE_SOL_PROBE=1", "PLATFORM_MODELS_FIXTURE_CONNECTION="+known.conn.ConnectionID,
			"PLATFORM_MODELS_FIXTURE_SECOND="+lost.conn.ConnectionID)
	} else {
		knownKey := uuid.NewString()
		firstDone := make(chan *httptest.ResponseRecorder, 1)
		go func() { firstDone <- confirm(known, knownKey, ready[known.conn.ConnectionID].ID) }()
		select {
		case <-fakeSourceStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("fake source never received the original request")
		}
		require.Equal(t, "checking", decode(receipt(known, knownKey)).Status)
		require.Equal(t, http.StatusConflict, confirm(known, uuid.NewString(), ready[known.conn.ConnectionID].ID).Code)
		require.Equal(t, http.StatusConflict, confirm(lost, knownKey, ready[lost.conn.ConnectionID].ID).Code)
		close(releaseFakeSource)
		verified := decode(<-firstDone)
		require.Equal(t, "verified", verified.Status)
		require.Equal(t, "OK", verified.Response)
		require.EqualValues(t, 26, verified.Usage.Total)
		require.Equal(t, "original-confirmation-required", read(known).Reason)
		require.Equal(t, verified, decode(receipt(known, knownKey)))
		require.Equal(t, http.StatusConflict, confirm(known, knownKey, ready[known.conn.ConnectionID].ID).Code)
		require.Equal(t, http.StatusNotFound, receipt(lost, knownKey).Code)
		require.Equal(t, http.StatusNotFound, receipt(known, uuid.NewString()).Code)
		listHasNoPrivateMarker := func() {
			req := httptest.NewRequest(http.MethodGet, modelRouteBase+"/platform-channels", nil)
			req.Header.Set("Authorization", "Bearer "+authToken)
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			require.Equal(t, http.StatusOK, out.Code, out.Body.String())
			var list struct{ Channels []q.PlatformChannelView }
			require.NoError(t, json.Unmarshal(out.Body.Bytes(), &list))
			require.Len(t, list.Channels, 3)
			for _, account := range list.Channels {
				require.Empty(t, account.VerifiedOpenAITextProbes)
			}
		}
		listHasNoPrivateMarker()
		other := maintainer
		other.AuthorizationID = "same-role-other-member"
		identity.UserID = "same-role-other-user"
		identity.EffectiveMemberID = other.AuthorizationID
		identity.OrganizationGrants = []authidentity.OrganizationGrant{other}
		load.grants = identity.OrganizationGrants
		listHasNoPrivateMarker()
		require.Equal(t, http.StatusNotFound, receipt(known, knownKey).Code)
		identity.UserID = actor
		identity.EffectiveMemberID = member
		identity.OrganizationGrants = []authidentity.OrganizationGrant{maintainer}
		load.grants = identity.OrganizationGrants
		require.Equal(t, verified, decode(receipt(known, knownKey)))
		identity.OrganizationGrants = nil
		require.Equal(t, http.StatusForbidden, receipt(known, knownKey).Code)
		identity.OrganizationGrants = []authidentity.OrganizationGrant{maintainer}
		unknownKey := uuid.NewString()
		unknown := decode(confirm(lost, unknownKey, ready[lost.conn.ConnectionID].ID))
		require.Equal(t, "unknown", unknown.Status)
		require.Equal(t, "probe_unknown", unknown.Reason)
		require.Nil(t, unknown.Offer)
		require.Nil(t, unknown.Usage)
		require.Equal(t, unknown, decode(receipt(lost, unknownKey)))
		require.Equal(t, http.StatusConflict, confirm(lost, unknownKey, ready[lost.conn.ConnectionID].ID).Code)
		require.Equal(t, http.StatusConflict, confirm(lost, uuid.NewString(), ready[lost.conn.ConnectionID].ID).Code)
	}
	require.EqualValues(t, 1, sentKnown.Load())
	require.EqualValues(t, 1, sentLost.Load())
	require.EqualValues(t, 2, secretReads.Load())
	// That same payer may not try a different account while UNKNOWN is open.
	blocked := decode(confirm(barred, uuid.NewString(), ready[barred.conn.ConnectionID].ID))
	require.Equal(t, "prior-test-awaits-verification", blocked.Reason)
	require.EqualValues(t, 2, secretReads.Load())

	// Reconstitute the original authoritative record with a fresh ledger reader.
	// This is a stable invocation-level read; not a per-browser-key receipt API.
	restarted, err := aistore.NewStartupInvocationRecorder(ctx, f.db)
	require.NoError(t, err)
	f.platform.OpenAITextProbe = &q.PlatformOpenAITextProbe{OriginalResponsesReceipts: true, Grant: grant, Ledger: restarted}
	require.Equal(t, "original-confirmation-required", read(lost).Reason)
	require.Nil(t, read(lost).Offer)
	require.Equal(t, "original-confirmation-required", read(known).Reason)
	for i, a := range targets {
		meta, err := f.channels.Metadata(ctx, credential.PlatformOwner, a.conn.ConnectionID)
		require.NoError(t, err)
		ref := aicapability.OpenAITextProbeReference(a.conn.ConnectionID, meta.Reference, meta.EndpointDigest, model, a.row.Version)
		fact, found, err := restarted.FindOpenAITextProbe(ctx, org, aicapability.OpenAITextProbeInvocationID(ref))
		require.NoError(t, err)
		require.Equal(t, i < 2, found)
		if found {
			require.Equal(t, aicapability.ModelPlatformVerification, fact.BillingMode)
			require.Equal(t, aicapability.OpenAITextProbeAccount, fact.PlatformVerification.Account)
			require.Equal(t, actor, fact.UserID)
			require.Equal(t, member, fact.MemberID)
			require.Equal(t, wire.Digest(), fact.InputHash)
			require.True(t, fact.PlatformVerification.Sent)
			confirm := fact.PlatformVerification.OpenAI.Confirmation
			require.NotNil(t, confirm)
			require.Equal(t, project, confirm.Project)
			require.EqualValues(t, 1, confirm.RegistrationRevision)
			require.Equal(t, ready[a.conn.ConnectionID].ID, confirm.OfferID)
			rr := receipt(a, confirm.RequestKey)
			require.NotContains(t, rr.Body.String(), meta.Reference)
			require.NotContains(t, rr.Body.String(), fact.InputHash)
			require.NotContains(t, rr.Body.String(), confirm.OfferID)
			original := decode(rr)
			require.True(t, original.OriginalReceipt)
			var ack struct {
				RequestKey string `json:"requestKey"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &ack))
			require.Equal(t, confirm.RequestKey, ack.RequestKey)
			require.EqualValues(t, worst, fact.PlatformVerification.OpenAI.WorstCaseUSDMicros)
			if i == 0 {
				require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
				require.True(t, fact.UsageKnown)
				require.Equal(t, "verified", original.Status)
				// A credential rotation never carries the old receipt forward as
				// current status, but the live original actor can still read it.
				rotated, err := f.management.Publish(ctx, credential.PlatformOwner, actor, a.conn.ConnectionID, uuid.NewString(),
					credential.ManagementInput{Action: "set-key", ExpectedRevision: a.conn.Revision, APIKey: "fixture-sol-rotated"})
				require.NoError(t, err)
				closedReader := f.platform.OpenAITextProbe
				stillApproved := *actual
				stillApproved.Grant.Version = "later-fixture-grant"
				stillApproved.Grant.Targets = append([]q.PlatformOpenAITextProbeTarget(nil), actual.Grant.Targets...)
				stillApproved.Grant.Targets[0].CredentialRevision = rotated.Connection.Revision
				f.platform.OpenAITextProbe = &stillApproved
				require.True(t, stillApproved.Grant.Validate())
				rotateStatus := read(a)
				require.Nil(t, rotateStatus.Offer)
				require.Equal(t, "original-confirmation-required", rotateStatus.Reason)
				require.Equal(t, original, decode(receipt(a, confirm.RequestKey)))
				expired := *actual
				expired.Grant.ValidFrom = now.Add(-30 * time.Second)
				expired.Grant.ValidUntil = now.Add(-time.Second)
				f.platform.OpenAITextProbe = &expired
				require.True(t, expired.Grant.Validate())
				require.Nil(t, read(barred).Offer)
				require.Equal(t, original, decode(receipt(a, confirm.RequestKey)))
				f.platform.OpenAITextProbe = closedReader
			} else {
				require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
				require.False(t, fact.UsageKnown)
				require.Equal(t, "unknown", original.Status)
			}
		}
		unchanged, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(a.conn.ConnectionID))
		require.NoError(t, err)
		require.Equal(t, a.registration, unchanged)
	}
}
