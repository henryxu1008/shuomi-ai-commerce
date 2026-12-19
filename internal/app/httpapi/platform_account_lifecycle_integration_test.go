//go:build integration

package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

// Only run from TestOpenAIPlatformTextSelfVerificationSignedHTTP with
// RUN_PLATFORM_ACCOUNT_LIFECYCLE_BROWSER=1. The signed purpose qualification
// is deliberately independent of the small connection test. No live keys.
func runPlatformAccountLifecycle(t *testing.T, f responsesFixture, module modelRoutePricingModule, viewer authidentity.AuthenticatedIdentity, first credential.ManagedConnection, model string) {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	meta, err := f.channels.Metadata(ctx, credential.PlatformOwner, first.ConnectionID)
	require.NoError(t, err)
	const op = aicapability.OperationAIWorkbenchChatPlan
	f.platform.OpenAITextEvidence = []qualified.OpenAITextEvidence{{
		ConnectionID: first.ConnectionID, CredentialReference: meta.Reference, Model: model, ServiceTier: "default",
		OpenAIWirePolicy: governed.OpenAIRegisteredResponsesPolicy, Version: "external-fixture-proof",
		Purposes: []aicapability.Operation{op}, MaximumPromptTokens: 2048, MaximumCompletionTokens: 256,
	}}
	require.NoError(t, qualified.ValidateOpenAITextEvidence(f.platform.OpenAITextEvidence))
	reference := d.PublishedModelPrice{ID: "fixture-reference", Provider: "openai", PlatformConnectionID: first.ConnectionID, Model: model,
		Channel: credential.OfficialOpenAIChannel, Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	fx := d.PublishedFXRate{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_001, SourceURL: "https://www.chinamoney.com.cn/",
		RateDate: now.Format(time.DateOnly), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	_, err = f.prices.Publish(ctx, "fixture-operator", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{reference}, FX: []d.PublishedFXRate{fx}})
	require.NoError(t, err)
	var credentialReads atomic.Int64
	secrets := countOpenAIProbeSecret{inner: f.channels, refs: &credentialReads}
	policies := qualified.SharedTextReader{Service: f.service}
	resolver, err := governed.NewManagedOrganizationRouteResolver(secrets, policies)
	require.NoError(t, err)
	input := aicapability.TextInputIdentity{OrganizationID: "org-a", ActorID: "org-a-actor", MemberID: "org-a-member", Operation: op}
	assertPlainDenied := func(org string, r *governed.OrganizationRouteResolver) {
		t.Helper()
		before := credentialReads.Load()
		plain := plainReplyRoute(org)
		plain.ActorID, plain.MemberID = org+"-actor", org+"-member"
		if _, err := r.Resolve(ctx, plain); !errors.Is(err, governed.ErrNotDispatched) || credentialReads.Load() != before {
			t.Error("platform ordinary reply must be denied without reading any credential")
		}
	}
	var resolved, probed atomic.Bool
	assertPlainDenied("org-a", resolver)
	module.services.ModelQuery = &platformBrowserDirectory{owner: viewer.EffectiveOrganizationID, connection: first.ConnectionID, revision: first.Revision, name: model}
	handlers := map[string]http.Handler{}
	register := func(actor authidentity.AuthenticatedIdentity, token string) {
		isolated := module
		isolated.organizationResolver = workbenchcontext.NewResolver(&mountedGrantLoader{grants: actor.OrganizationGrants}, f.platform.ProjectID, "v1", nil)
		router := gin.New()
		router.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), actor))
			c.Next()
			if c.Writer.Status() != http.StatusOK || c.Request.Method != http.MethodPost {
				return
			}
			if strings.HasSuffix(c.Request.URL.Path, "/openai-text-probe") {
				assertPlainDenied("org-a", resolver)
				probed.Store(true)
			}
			if strings.HasSuffix(c.Request.URL.Path, "/enterprise/text-choice/select") {
				route, e := resolver.Resolve(ctx, input)
				if actor.EffectiveOrganizationID != "org-a" || e != nil || route.Profile.ModelID != model || route.Profile.AdapterPolicyVersion != governed.OpenAIRegisteredResponsesPolicy || route.CredentialOwner != credential.PlatformOwner {
					t.Error("chosen account, model, payer or purpose did not resolve")
					return
				}
				// A has actually selected the model. The admitted planning route is
				// not interchangeable with the ordinary reply on the same operation.
				assertPlainDenied("org-a", resolver)
				assertPlainDenied("org-b", resolver)
				policy, err := policies.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "org-a", Operation: op, ChatPlainReply: true})
				if err != nil || policy.CredentialOwner != credential.PlatformOwner {
					t.Error("expected the existing planning policy only")
				}
				lifecycleAssertPlainPolicyDrift(t, secrets, policy, assertPlainDenied)
				resolved.Store(true)
			}
		})
		for _, r := range isolated.routes() {
			router.Handle(r.Method, r.Path, r.Handler)
		}
		handlers["Bearer "+token] = router
	}
	register(viewer, "synthetic-fixture")
	for _, org := range []string{"org-a", "org-b"} {
		grant := authidentity.OrganizationGrant{AuthorizationID: org + "-member", OrganizationID: org, ProjectID: f.platform.ProjectID, Roles: []string{"listingkit_admin"}}
		register(authidentity.AuthenticatedIdentity{UserID: org + "-actor", HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org, EffectiveMemberID: grant.AuthorizationID, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: now.Add(time.Hour)}, org+"-fixture")
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler, ok := handlers[r.Header.Get("Authorization")]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer backend.Close()
	runModelSettingsBrowserFixture(t, backend.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
		"PLATFORM_MODELS_FIXTURE_LIFECYCLE=1", "PLATFORM_MODELS_FIXTURE_CONNECTION="+first.ConnectionID, "PLATFORM_MODELS_FIXTURE_MODEL_A="+model)
	require.True(t, probed.Load())
	require.True(t, resolved.Load())
	assertPlainDenied("org-a", resolver)
	_, err = resolver.Resolve(ctx, input)
	require.ErrorIs(t, err, governed.ErrNotDispatched, "after withdrawal no automatic fallback")
	options, err := f.service.TextChoices(ctx, "org-b")
	require.NoError(t, err)
	require.Empty(t, options.Options)
}

type lifecyclePolicyReader struct{ policy governed.RoutePolicy }

func (r lifecyclePolicyReader) ReadPolicy(_ context.Context, _ governed.RouteKey) (governed.RoutePolicy, error) {
	return r.policy, nil
}

// Keep the drift check explicitly at the resolver seam. Testing an expired
// price here does not certify a future platform ordinary-chat consumer.
func lifecycleAssertPlainPolicyDrift(t *testing.T, secrets credential.SecretReader, base governed.RoutePolicy, check func(string, *governed.OrganizationRouteResolver)) {
	t.Helper()
	for _, drift := range []func(*governed.RoutePolicy){
		func(p *governed.RoutePolicy) {
			p.AdmittedCredentialVersion = "channel-credential-v1:" + strings.Repeat("0", 64)
		},
		func(p *governed.RoutePolicy) { p.Profile.OfficialTariff.PriceVersion = "stale-reference" },
	} {
		policy := base
		drift(&policy)
		r, err := governed.NewManagedOrganizationRouteResolver(secrets, lifecyclePolicyReader{policy: policy})
		if err != nil {
			t.Error(err)
			continue
		}
		check("org-a", r)
	}
}
