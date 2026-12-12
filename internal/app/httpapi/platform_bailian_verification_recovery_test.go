package httpapi

import (
	"context"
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
		body := `{"expectedMemberId":"new-grant","credentialRevision":"1"}`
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
