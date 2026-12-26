package httpapi

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type managedProbeHTTPFixture struct{ credential.Metadata }

func (f managedProbeHTTPFixture) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	return credential.Secret{Metadata: f.Metadata, APIKey: "fixture"}, nil
}

func (f managedProbeHTTPFixture) Registration(context.Context, string, string) (credential.Registration, error) {
	return credential.Registration{ConnectionID: f.ConnectionID, OrganizationID: f.OrganizationID, Template: credential.BailianResponsesTemplate}, nil
}

func (f managedProbeHTTPFixture) Registrations(ctx context.Context, org string) ([]credential.Registration, error) {
	r, err := f.Registration(ctx, org, f.ConnectionID)
	return []credential.Registration{r}, err
}

type managedProbeHTTPMetadata struct{ meta credential.Metadata }

func (f managedProbeHTTPMetadata) Metadata(context.Context, string, string) (credential.Metadata, error) {
	return f.meta, nil
}

type managedProbeLedger struct {
	aicapability.SharedPlatformDispatchClaimer
	aicapability.InvocationRecorder
	reads int
	t     *testing.T
}

func (l *managedProbeLedger) FindPlatformVerificationInvocation(_ context.Context, org, member, id, wire string) (aicapability.InvocationRecord, bool, error) {
	l.reads++
	require.Equal(l.t, "platform", org)
	require.Equal(l.t, "original-grant", member)
	require.True(l.t, aicapability.IsScopedCommandID("pv-", id))
	require.Equal(l.t, strings.Repeat("a", 64), wire)
	return aicapability.InvocationRecord{}, false, nil
}

func TestPlatformVerificationHTTPRecoveryForAllFiveModes(t *testing.T) {
	org, project := "platform", "project"
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	connection := aicapability.ScopedCommandID("uc-", "probe-test", org, "new-admin", "connection")
	meta := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: credential.BailianResponsesProvider,
		Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion, Revision: 1, Enabled: true, KeyPresent: true,
		BaseURL: "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}.WithIdentity()
	id := authidentity.AuthenticatedIdentity{UserID: "new-admin", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
		EffectiveMemberID: "new-grant", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
		OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "new-grant", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
	store := bailianVerificationReadFixture{}
	ledger := &managedProbeLedger{t: t}
	service := &qualified.PlatformChannels{Reader: store, VerificationSecrets: managedProbeHTTPFixture{meta},
		BailianResponsesRegistration: true, Catalog: &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{
			Registrations: managedProbeHTTPFixture{meta}, Metadata: managedProbeHTTPMetadata{meta}}},
		SharedBailianVerification: &qualified.SharedBailianVerification{Ledger: ledger, Transport: managedProbeHTTPTransport{t},
			ResolvePolicy: func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error) {
				t.Fatal("receipt recovery must not read current payer policy")
				return aicapability.SharedPlatformSendPolicy{}, nil
			}}}
	module := modelRoutePricingModule{authorizer: auth, organizationResolver: &productReviewResolverStub{value: id},
		services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{MaintainerOrganization: org, ProjectID: project, Service: service}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	for _, tt := range []struct {
		endpoint, mode string
		scope          d.Scope
	}{
		{"bailian-verification", "", d.BailianVerificationScope(connection, meta.Reference)},
		{"bailian-short-task-verification", d.BailianShortTaskVerificationMode, d.BailianShortTaskVerificationScope(connection, meta.Reference)},
		{"bailian-product-planning-verification", d.BailianProductPlanningVerificationMode, d.BailianProductPlanningVerificationScope(connection, meta.Reference)},
		{"bailian-selling-points-plan-verification", d.BailianSellingPointsPlanVerificationMode, d.Scope{}},
		{"bailian-selling-points-content-verification", d.BailianSellingPointsContentVerificationMode, d.Scope{}},
	} {
		record := &d.BailianVerification{Mode: tt.mode, Status: "checking", ConnectionID: connection, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest,
			Model: credential.BailianResponsesModel, PriceID: "original", PriceVersion: "original-v1",
			SharedAttempt: &d.BailianSharedAttempt{StartID: "original-start", Pending: &d.BailianPendingProbe{Slot: 1, Organization: org, Actor: "original-admin", Member: "original-grant",
				ClaimRevision: "original-pending", WireHash: strings.Repeat("a", 64)}}}
		path, query := modelRouteBase+"/platform-channels/"+connection+"/"+tt.endpoint, ""
		body := `{"expectedMemberId":"new-grant","credentialRevision":"1","intent":{"action":"recover","revision":"original-pending"}}`
		if op, version := d.BailianSellingPointsProbe(tt.mode); op != "" {
			record.ProbeVersion, record.SchemaSHA256 = version, strings.Repeat("b", 64)
			tt.scope = d.BailianSellingPointsVerificationScope(connection, meta.Reference, version, record.SchemaSHA256, record.PriceID, record.PriceVersion)
			query = "?verificationReference=" + url.QueryEscape(tt.scope.Capability)
			body = strings.TrimSuffix(body, "}") + `,"verificationReference":"` + tt.scope.Capability + `"}`
		}
		store[tt.scope] = d.Revision{ID: "original-pending", Scope: tt.scope, PublishedAt: time.Now(), Payload: d.Payload{BailianVerification: record}}
		before := ledger.reads
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, httptest.NewRequest(http.MethodGet, path+query, nil))
		require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
		require.Contains(t, reply.Body.String(), `"recoveryAvailable":true`)
		require.Contains(t, reply.Body.String(), `"verificationRevision":"original-pending"`)
		require.Equal(t, before, ledger.reads)
		post := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		post.Header.Set("Authorization", "Bearer fixture")
		post.Header.Set("Content-Type", "application/json")
		post.Header.Set("Idempotency-Key", "restore-original")
		reply = httptest.NewRecorder()
		router.ServeHTTP(reply, post)
		require.Equal(t, http.StatusOK, reply.Code, reply.Body.String())
		require.Contains(t, reply.Body.String(), `"recoveryAvailable":true`)
		require.Equal(t, before+1, ledger.reads)
	}
}

type managedProbeHTTPTransport struct{ t *testing.T }

func (r managedProbeHTTPTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.t.Fatal("recovery must never send")
	return nil, nil
}

type writableProbeHTTPStore struct {
	d.Repository
	bailianVerificationReadFixture
	writes int
}

func (s *writableProbeHTTPStore) Current(ctx context.Context, scope d.Scope) (d.Revision, error) {
	return s.bailianVerificationReadFixture.Current(ctx, scope)
}

func (s *writableProbeHTTPStore) Publish(_ context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	current := s.bailianVerificationReadFixture[cmd.Scope].ID
	if current == "" {
		current = d.NoRevision
	}
	if current != cmd.Input.ExpectedRevision {
		return d.Revision{}, d.ErrConflict
	}
	s.writes++
	id := fmt.Sprintf("written-probe-%d", s.writes)
	payload, err := build(nil, id)
	if err != nil {
		return d.Revision{}, err
	}
	rev := d.Revision{ID: id, Scope: cmd.Scope, Payload: payload, Fingerprint: cmd.Fingerprint, PublishedAt: time.Now()}
	s.bailianVerificationReadFixture[cmd.Scope] = rev
	return rev, nil
}

type acceptingProbeHTTPLedger struct {
	managedProbeLedger
	claims int
}

func (l *acceptingProbeHTTPLedger) ClaimSharedPlatformDispatch(ctx context.Context, _ aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	l.claims++
	live, err := current(ctx)
	return err == nil && live == policy, err
}
func (l *acceptingProbeHTTPLedger) RecordInvocation(context.Context, aicapability.InvocationRecord) error {
	return nil
}

type countingProbeHTTPTransport struct{ calls int }

func (r *countingProbeHTTPTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.calls++
	return nil, errors.New("fixture supplier is offline")
}

func TestPlatformVerificationLegacySellingPointsUnknownBlocksV2WithoutHidingItsOriginalReceipt(t *testing.T) {
	org, project := "platform", "project"
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	connection := aicapability.ScopedCommandID("uc-", "probe-test", org, "admin", "legacy")
	meta := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: connection, Provider: credential.BailianResponsesProvider,
		Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion, Revision: 1, Enabled: true, KeyPresent: true,
		BaseURL: "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}.WithIdentity()
	id := authidentity.AuthenticatedIdentity{UserID: "admin", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
		EffectiveMemberID: "grant", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
		OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "grant", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
	store := &writableProbeHTTPStore{bailianVerificationReadFixture: make(bailianVerificationReadFixture)}
	ledger := &acceptingProbeHTTPLedger{}
	transport := &countingProbeHTTPTransport{}
	policy := aicapability.SharedPlatformSendPolicy{Account: "same-fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	service := &qualified.PlatformChannels{Reader: store, Writer: store, VerificationSecrets: managedProbeHTTPFixture{meta}, BailianResponsesRegistration: true,
		Catalog: &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Registrations: managedProbeHTTPFixture{meta}, Metadata: managedProbeHTTPMetadata{meta}},
			Prices: &d.PlatformPricesService{Repository: store}},
		SharedBailianVerification: &qualified.SharedBailianVerification{Ledger: ledger, Transport: transport, ResolvePolicy: func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error) {
			return policy, nil
		}}}
	now := time.Now().UTC()
	snapshot, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{{
		ID: "reference", PlatformConnectionID: connection, Provider: "qwen", Region: meta.Region, Channel: meta.Channel, Model: credential.BailianResponsesModel,
		Currency: "CNY", ServiceType: "standard-sync", UsageVersion: aicapability.ReferenceTextTotalsV1, SourceURL: "https://help.aliyun.com/zh/model-studio/qwen4-max",
		Rates: aicapability.OfficialModelRates{InputText: 10_000_000, OutputText: 30_000_000}, VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
	}}}, "price-snapshot", nil, now)
	require.NoError(t, err)
	channel := d.PlatformChannel{ConnectionID: connection}
	require.NoError(t, channel.SetTextModel(d.PlatformTextModelInput{PriceID: "reference", Model: credential.BailianResponsesModel}, "release"))
	store.bailianVerificationReadFixture[d.PlatformPricesScope()] = d.Revision{ID: "price-snapshot", Scope: d.PlatformPricesScope(), SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &snapshot}}
	release := d.PlatformChannelScope(connection)
	store.bailianVerificationReadFixture[release] = d.Revision{ID: "release", Scope: release, SchemaVersion: 1, Payload: d.Payload{PlatformChannel: &channel}}
	known := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true, InputTokens: 77, OutputTokens: 32, RequestHash: strings.Repeat("d", 64)}
	legacy := d.BailianVerification{ConnectionID: connection, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest, Model: credential.BailianResponsesModel,
		PriceID: "reference", PriceVersion: snapshot.Prices[0].Version, Status: "verified", Mode: d.BailianShortTaskVerificationMode, Normal: known, Capped: known}
	shortScope := d.BailianShortTaskVerificationScope(connection, meta.Reference)
	store.bailianVerificationReadFixture[shortScope] = d.Revision{ID: "short", Scope: shortScope, Payload: d.Payload{BailianVerification: &legacy}}
	mode := d.BailianSellingPointsContentVerificationMode
	operation, v1 := d.BailianSellingPointsProbe(mode)
	unknown := legacy
	unknown.Mode, unknown.Status, unknown.ProbeVersion = mode, "unconfirmed", v1
	unknown.SchemaSHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(operation))))
	unknown.Capped = nil
	unknown.Normal = &d.BailianVerificationSample{Sent: true}
	v1Scope := d.BailianSellingPointsVerificationScope(connection, meta.Reference, v1, unknown.SchemaSHA256, unknown.PriceID, unknown.PriceVersion)
	v2Scope := d.BailianSellingPointsVerificationScope(connection, meta.Reference, d.BailianSellingPointsContentFollowUpVersion, unknown.SchemaSHA256, unknown.PriceID, unknown.PriceVersion)
	store.bailianVerificationReadFixture[v1Scope] = d.Revision{ID: "legacy-v1", Scope: v1Scope, Payload: d.Payload{BailianVerification: &unknown}}
	module := modelRoutePricingModule{authorizer: authorizer, organizationResolver: &productReviewResolverStub{value: id},
		services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{MaintainerOrganization: org, ProjectID: project, Service: service}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	request := func(method, endpoint, query, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, modelRouteBase+"/platform-channels/"+connection+"/"+endpoint+query, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "confirmation")
		if endpoint == "bailian-selling-points-content-verification" {
			req.Header.Set("X-Project-Selling-Points-Verification-Version", "2")
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		return reply
	}
	endpoint := "bailian-selling-points-content-verification"
	body := `{"expectedMemberId":"grant","credentialRevision":"1","intent":{"action":"start"},"verificationReference":"` + v2Scope.Capability + `"}`
	result := request(http.MethodPost, endpoint, "", body)
	require.Zero(t, store.writes, "a legacy UNKNOWN must stop the shared v2 attempt before start")
	require.Zero(t, ledger.claims)
	require.Zero(t, transport.calls)
	require.Equal(t, http.StatusServiceUnavailable, result.Code, result.Body.String())
	require.NotContains(t, store.bailianVerificationReadFixture, v2Scope)
	result = request(http.MethodGet, endpoint, "", "")
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), v1Scope.Capability)
	require.NotContains(t, result.Body.String(), v2Scope.Capability)

	result = request(http.MethodPost, "bailian-verification", "", `{"expectedMemberId":"grant","credentialRevision":"1","intent":{"action":"start"}}`)
	require.Equal(t, http.StatusServiceUnavailable, result.Code, result.Body.String())
	require.Zero(t, store.writes)
	v2 := unknown
	v2.ProbeVersion, v2.Status, v2.Normal = d.BailianSellingPointsContentFollowUpVersion, "verified", known
	store.bailianVerificationReadFixture[v2Scope] = d.Revision{ID: "historical-v2", Scope: v2Scope, Payload: d.Payload{BailianVerification: &v2}}
	result = request(http.MethodGet, endpoint, "?verificationReference="+url.QueryEscape(v2Scope.Capability), "")
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), `"status":"verified"`)
	result = request(http.MethodPost, endpoint, "", body)
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	require.Contains(t, result.Body.String(), `"status":"verified"`)
	require.Zero(t, store.writes)
	require.Zero(t, ledger.claims)
	require.Zero(t, transport.calls)
}
