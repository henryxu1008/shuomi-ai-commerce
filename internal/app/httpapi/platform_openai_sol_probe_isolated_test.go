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
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type disabledSolLedger struct {
	t     *testing.T
	reads int
}

func (x *disabledSolLedger) FindOpenAITextProbe(context.Context, string, string) (aicapability.InvocationRecord, bool, error) {
	x.reads++
	return aicapability.InvocationRecord{}, false, nil
}
func (x *disabledSolLedger) ClaimOpenAITextProbe(context.Context, aicapability.InvocationRecord, aicapability.OpenAITextProbeBudgetPolicy, func(context.Context) bool) (bool, error) {
	x.t.Error("unproven Sol request reached the payer ledger")
	return false, d.ErrUnavailable
}
func (x *disabledSolLedger) RecordInvocation(context.Context, aicapability.InvocationRecord) error {
	x.t.Error("unproven Sol request attempted to write a receipt")
	return d.ErrUnavailable
}
func (x *disabledSolLedger) Metadata(context.Context, string, string) (credential.Metadata, error) {
	x.t.Error("revoked precheck attempted to read account metadata")
	return credential.Metadata{}, d.ErrUnavailable
}

func (x *disabledSolLedger) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	x.t.Error("unproven Sol request attempted to resolve a credential")
	return credential.Secret{}, d.ErrUnavailable
}
func (x *disabledSolLedger) RoundTrip(*http.Request) (*http.Response, error) {
	x.t.Error("unproven Sol request attempted to contact a provider")
	return nil, d.ErrUnavailable
}

// Real enrolled account and real HTTP authorization, with throw-on-touch
// provider and payer implementations. A configured number is not proof:
// this is not an approval for any actual credential or payment.
func TestPlatformSolFormalProbeDeniesUnreviewedInputAndCost(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member, actor = "sol-fixture-org", "sol-fixture-project", "sol-fixture-member", "sol-fixture-actor"
	const model = "gpt-6.2-sol"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	now := time.Now().UTC()
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	grants := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	mod := modelRoutePricingModule{
		authorizer: auth, organizationResolver: workbenchcontext.NewResolver(grants, project, "v1", nil),
		services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}},
	}
	id := authidentity.AuthenticatedIdentity{UserID: actor, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: grant.Roles,
		OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: now.Add(time.Hour)}
	account, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, actor, uuid.NewString(), credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "Sol fixture account", APIKey: "fixture-only-never-live"})
	require.NoError(t, err)
	conn := account.Connection.ConnectionID
	reg, err := f.platform.PublishModel(ctx, actor, uuid.NewString(), q.PlatformPublishInput{
		Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, ModelAction: "register", RegisteredText: true,
		TextModel: &d.PlatformTextModelInput{Model: model}, CapabilityProfile: credential.OpenAIResponsesTemplate,
		ExpectedConnectionRevision: account.Connection.Revision, ExpectedRevision: d.NoRevision,
	}, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.Len(t, reg.Payload.PlatformChannel.TextModels, 1)
	row := reg.Payload.PlatformChannel.TextModels[0]
	require.Equal(t, model, row.Model)
	require.Empty(t, row.Organizations)
	require.Empty(t, row.PriceID)
	// The new isolated preflight is explicitly prepared, never run by a GET
	// and never translated into the formal probe's attested tariff or bounds.
	op := q.PlatformOpenAITextProbeOperator{Organization: org, Project: project, Actor: actor, Member: member}
	authorized := func(context.Context) bool { return true }
	target, err := f.platform.ObserveOpenAISolCountTarget(ctx, op, conn, authorized)
	require.NoError(t, err)
	require.Equal(t, row.Version, target.ModelVersion)
	require.EqualValues(t, 1, target.RegistrationRevision)
	const localPlanVersion = "fixture-standard-not-a-quote"
	countKey := uuid.NewString()
	reads := 0
	plan, err := q.NewOpenAISolCountPreparation(q.OpenAISolCountPlan{Target: target, RequestKey: countKey, Version: localPlanVersion, IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(45 * time.Second)},
		func(_ context.Context, selected q.OpenAISolCountTarget, wire governed.OpenAISolCountWire) ([]byte, error) {
			reads++
			if selected != target || wire.Endpoint != governed.OpenAISolCountEndpoint {
				t.Error("isolated check escaped its exact scope")
			}
			return []byte(`{"object":"response.input_tokens","input_tokens":18}`), nil
		})
	require.NoError(t, err)
	resolve := func(ctx context.Context) (q.OpenAISolCountTarget, string, error) {
		selected, err := f.platform.ObserveOpenAISolCountTarget(ctx, op, conn, authorized)
		return selected, localPlanVersion, err
	}
	_, err = plan.Receipt(ctx, op, countKey, resolve)
	require.ErrorIs(t, err, d.ErrNotFound)
	require.Zero(t, reads)
	counted, err := plan.Prepare(ctx, op, countKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "counted-no-generation-proof", counted.Status)
	require.EqualValues(t, 18, counted.InputTokens)
	require.Equal(t, localPlanVersion, counted.PlanVersion)
	require.Equal(t, 1, reads)
	recovered, err := plan.Receipt(ctx, op, countKey, resolve)
	require.NoError(t, err)
	require.Equal(t, counted, recovered)

	wire, ok := governed.NewOpenAITextProbeWire(model, 32)
	require.True(t, ok)
	nominal := aicapability.OpenAITextProbePrice{
		Model: model, ServiceTier: "default", Reference: "official-page-only", Version: "not-reviewed-for-generation",
		Source:    "https://developers.openai.com/api/docs/models/gpt-6.2-sol",
		ValidFrom: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute),
		InputUSDMicros: 2_000_000, OutputUSDMicros: 10_000_000,
	}
	number, ok := nominal.Cost(128, 32)
	require.True(t, ok)
	require.EqualValues(t, 576, number, "illustrative calculation only")
	probeGrant := q.PlatformOpenAITextProbeGrant{Version: "fixture-no-provider-proof", ValidFrom: nominal.ValidFrom, ValidUntil: nominal.ValidUntil,
		LimitUSDMicros: number, Targets: []q.PlatformOpenAITextProbeTarget{{ConnectionID: conn, CredentialRevision: account.Connection.Revision,
			Model: model, BoundsProofVersion: "operator-entered-label-not-a-proof", WireSHA: wire.Digest(), MaximumInputTokens: 128, MaximumOutputTokens: 32, Price: nominal}},
	}
	require.True(t, probeGrant.ValidForReceiptRead())
	require.False(t, probeGrant.Validate(), "model ID, official tariff, SDK digest and a configured input count cannot install vendor-bound evidence")
	stop := &disabledSolLedger{t: t}
	f.platform.OpenAITextProbe = &q.PlatformOpenAITextProbe{Grant: probeGrant, Ledger: stop, Secrets: stop, Transport: stop}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer sol-fixture" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, r := range mod.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	send := func(method, suffix, key string, input any) *httptest.ResponseRecorder {
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			require.NoError(t, err)
		}
		r := httptest.NewRequest(method, modelRouteBase+"/platform-channels/"+conn+"/openai-text-probe"+suffix, bytes.NewReader(body))
		r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), id))
		r.Header.Set("Authorization", "Bearer sol-fixture")
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	precheck := func(method, expectedMember, modelID, version, revision, tail string) *httptest.ResponseRecorder {
		params := url.Values{"model": {modelID}, "modelVersion": {version},
			"credentialRevision": {revision}, "registrationRevision": {"1"}}
		r := httptest.NewRequest(method, modelRouteBase+"/platform-channels/"+conn+"/openai-responses-precheck?"+params.Encode()+tail, nil)
		r.Header.Set("Authorization", "Bearer sol-fixture")
		r.Header.Set("X-Expected-Member-ID", expectedMember)
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	get := func(modelID, version string) q.PlatformOpenAIResponsesPrecheck {
		r := precheck(http.MethodGet, member, modelID, version, "1", "")
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		require.Equal(t, "no-store", r.Header().Get("Cache-Control"))
		for _, forbidden := range []string{"fixture-only-never-live", nominal.Source, wire.Digest(), "offer", "worstCase", "credentialReference"} {
			require.NotContains(t, r.Body.String(), forbidden)
		}
		var result struct {
			Result q.PlatformOpenAIResponsesPrecheck
		}
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &result))
		return result.Result
	}
	r := get(model, row.Version)
	require.Equal(t, "registered", r.ModelRegistration)
	require.Equal(t, "official-responses", r.LocalContract)
	require.Equal(t, "configured", r.Account)
	require.Equal(t, "not-active", r.Authorization)
	require.Equal(t, "unproven", r.TariffEvidence)
	r = get("not-enrolled-fixture", d.NoRevision)
	require.Equal(t, "not-registered", r.ModelRegistration)
	require.Equal(t, "not-checked", r.Authorization)
	require.Equal(t, "not-checked", r.TariffEvidence)
	for _, check := range []struct {
		method, who, version, revision, tail string
		code                                 int
	}{
		{http.MethodPost, member, row.Version, "1", "", http.StatusNotFound},
		{http.MethodGet, "different-member", row.Version, "1", "", http.StatusForbidden},
		{http.MethodGet, member, "stale-model-version", "1", "", http.StatusConflict},
		{http.MethodGet, member, row.Version, "2", "", http.StatusConflict},
		{http.MethodGet, member, row.Version, "01", "", http.StatusBadRequest},
		{http.MethodGet, member, row.Version, "1", "&registrationRevision=1", http.StatusBadRequest},
	} {
		require.Equal(t, check.code, precheck(check.method, check.who, model, check.version, check.revision, check.tail).Code)
	}
	// The signed browser identity/header still names the expected member,
	// but its live authorization has changed. Reject before touching metadata.
	metadata := f.platform.Catalog.Managed.Metadata
	f.platform.Catalog.Managed.Metadata = stop
	revoked := grant
	revoked.Roles = []string{"enterprise_admin"}
	grants.grants = []authidentity.OrganizationGrant{revoked}
	require.Equal(t, http.StatusForbidden, precheck(http.MethodGet, member, model, row.Version, "1", "").Code)
	grants.grants = []authidentity.OrganizationGrant{grant}
	f.platform.Catalog.Managed.Metadata = metadata
	t.Log("current member with only an enterprise role: precheck 403 before account metadata")

	require.Zero(t, stop.reads, "local precheck must not read the probe ledger")
	if strings.TrimSpace(os.Getenv("RUN_PLATFORM_OPENAI_PRECHECK_EDGE")) == "1" {
		backend := httptest.NewServer(router)
		defer backend.Close()
		runModelSettingsBrowserFixture(t, backend.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
			"PLATFORM_PROVIDER_FIDELITY_EVIDENCE=1", "PLATFORM_MODELS_FIXTURE_OPENAI_PRECHECK=1", "PLATFORM_MODELS_FIXTURE_CONNECTION="+conn)
		return
	}

	read := func() q.PlatformOpenAITextProbeView {
		rr := send(http.MethodGet, "?model="+model, "", nil)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		var decoded struct{ Result q.PlatformOpenAITextProbeView }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &decoded))
		return decoded.Result
	}
	blocked := read()
	require.Equal(t, model, blocked.Model)
	require.Equal(t, row.Version, blocked.ModelVersion)
	require.Equal(t, "unavailable", blocked.Status)
	require.Equal(t, "unproven-input-bound", blocked.Reason)
	require.Nil(t, blocked.Offer)
	bogusOffer := aicapability.ScopedCommandID("oaip-offer-", "fixture", org, actor, "not-an-approved-offer")
	rr := send(http.MethodPost, "", uuid.NewString(), map[string]string{
		"model": model, "modelVersion": row.Version, "credentialRevision": "1", "offerId": bogusOffer, "expectedMemberId": member,
	})
	require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
	require.Equal(t, blocked, read())
	require.Equal(t, 2, stop.reads, "default-off POST cannot reach even the ledger read or claim")
}
