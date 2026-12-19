//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

func TestOneClickMini(t *testing.T) {
	for _, tc := range []struct {
		count          int
		code           int
		status, reason string
		creates        int64
	}{
		{24, 200, "verified", "", 1}, {129, 200, "failed", "input-count-exceeded", 0}, {24, 403, "unknown", "probe_permission", 1},
	} {
		t.Run(fmt.Sprint(tc.count, "-", tc.code), func(t *testing.T) {
			ctx := t.Context()
			f := newResponsesFixture(t)
			const org, project, member, user = "fixture-maintainer-org", "fixture-maintainer-project", "fixture-maintainer-member", "fixture-maintainer-user"
			const model = aicapability.OpenAIFixedMiniDiagnosticModel
			const synthetic = "fixture-mini-key-not-a-real-secret"
			f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
			require.NoError(t, led.AutoMigrateInvocationLedger(f.db))
			for _, row := range []string{
				"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
				"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
				"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
				"ALTER TABLE public.ai_invocations DROP CONSTRAINT ai_invocations_billing_mode_check, ADD CONSTRAINT ai_invocations_billing_mode_check CHECK ((billing_mode = ANY (ARRAY['platform_points'::text, 'usage_only'::text, 'platform_verification'::text])))",
			} {
				require.NoError(t, f.db.Exec(row).Error)
			}
			// Run with the real restricted runtime role and a synthetic price.
			db, _, seal := fixedMiniV2Fixture(t, &f)
			ledger, err := led.NewStartupInvocationRecorder(ctx, db)
			require.NoError(t, err)
			require.True(t, ledger.SharedPlatformDispatchPrepared(ctx))
			now := time.Now().UTC().Truncate(time.Second)
			pi := d.PlatformPricesInput{ExpectedRevision: d.NoRevision}
			r, e := f.management.CreateRegistration(ctx, cred.PlatformOwner, user, uuid.NewString(), cred.RegistrationInput{Template: cred.OfficialMiniTemplate, Name: "OpenAI", APIKey: synthetic})
			require.NoError(t, e)
			conn := r.Connection.ConnectionID
			conns := []string{conn}
			const id = "synthetic-price"
			pi.Prices = []d.PublishedModelPrice{{ID: id, PlatformConnectionID: conn, Provider: "openai", Model: model, Channel: cred.OfficialOpenAIChannel, Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: "openai-text-v1",
				Rates: aicapability.OfficialModelRates{InputText: 750000, CachedInputText: 75000, OutputText: 4500000}, VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour), SourceURL: "https://developers.openai.com/api/docs/models/gpt-5.4-mini"}}
			pub, e := f.prices.Publish(ctx, user, uuid.NewString(), pi)
			require.NoError(t, e)
			_, e = f.platform.Publish(ctx, user, uuid.NewString(), qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: conn, PriceID: id, Organizations: []string{}}})
			require.NoError(t, e)
			admission := qualified.FixedMiniActivation{Operator: qualified.PlatformOpenAITextProbeOperator{Organization: org, Project: project, Member: member, Actor: user}, ConnectionID: conn, CredentialRevision: 1, PriceID: id, PriceVersion: pub.Payload.PlatformPrices.Prices[0].Version,
				ValidFrom: now.Add(-time.Second), ValidUntil: now.Add(10 * time.Minute), PriceFence: seal}
			var counts, creates atomic.Int64
			tr := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "Bearer "+synthetic, req.Header.Get("Authorization"))
				var raw string
				code := 200
				fact, found, err := ledger.FindOpenAITextProbe(ctx, org, aicapability.OpenAIFixedMiniInvocationID(conn))
				require.NoError(t, err)
				require.True(t, found)
				receipt := fact.PlatformVerification.OpenAI.Mini
				switch req.URL.Path {
				case "/v1/responses/input_tokens":
					deadline, ok := req.Context().Deadline()
					require.True(t, ok)
					require.True(t, time.Until(deadline) > 2*time.Second)
					require.Zero(t, receipt.InputCount)
					counts.Add(1)
					if tc.code == 200 && tc.count == 24 {
						time.Sleep(1200 * time.Millisecond)
					}
					raw = fmt.Sprintf(`{"object":"response.input_tokens","input_tokens":%d}`, tc.count)
				case "/v1/responses":
					creates.Add(1)
					if tc.code == 200 {
						deadline, ok := req.Context().Deadline()
						require.True(t, ok)
						require.Greater(t, time.Until(deadline), 7*time.Second)
					}
					require.Equal(t, int64(tc.count), receipt.InputCount)
					code = tc.code
					raw = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":24,"output_tokens":2,"total_tokens":26}}`, model)
				default:
					t.Fatalf("unexpected outgoing path")
				}
				return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})
			probe, e := admission.Open(ctx, ledger, f.platform.Catalog.Prices, f.channels, tr)
			require.NoError(t, e)
			f.platform.OpenAIFixedMiniDiagnostic = probe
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
			code, quote := read(0, "")
			require.Equal(t, 200, code)
			require.NotNil(t, quote.Offer)
			require.Equal(t, int64(240), quote.Offer.WorstCaseUSDMicros)
			require.Zero(t, counts.Load())
			require.Zero(t, creates.Load())
			original := viewer.UserID
			viewer.UserID = "other"
			denied, _ := read(0, "")
			require.Equal(t, 403, denied)
			viewer.UserID = original
			key := uuid.NewString()
			code, result := hit(ctx, "POST", path(0), key, cmd(quote))
			require.Equal(t, 200, code)
			require.Equal(t, tc.status, result.Status)
			require.Equal(t, tc.reason, result.Reason)
			for i := 0; i < 2; i++ {
				code, result = hit(ctx, "POST", path(0), key, cmd(quote))
				require.Equal(t, 200, code)
				require.Equal(t, tc.status, result.Status)
			}
			code, result = read(0, key)
			require.Equal(t, 200, code)
			require.Equal(t, tc.status, result.Status)
			_, taken := read(0, "")
			require.Equal(t, "original-test-record-exists", taken.Reason)
			require.Equal(t, int64(1), counts.Load())
			require.Equal(t, tc.creates, creates.Load())
		})
	}
}
