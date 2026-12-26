package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestPlatformChannelPriceWritesRequireTheSameNativeAuthorization(t *testing.T) {
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	m := modelRoutePricingModule{authorizer: a, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
		MaintainerOrganization: "platform-org", ProjectID: "project",
	}}}
	request := func(org, project string) int {
		id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
			EffectiveMemberID: "member", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
			OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "member", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
		rr := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rr)
		req := httptest.NewRequest(http.MethodPost, modelRouteBase+"/platform-prices/publish", strings.NewReader("{}"))
		ctx.Request = req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), id))
		m.serve(ctx, "publish", true)
		return rr.Code
	}
	require.Equal(t, http.StatusForbidden, request("other-org", "project"))
	require.Equal(t, http.StatusForbidden, request("platform-org", "other-project"))
	require.Equal(t, http.StatusServiceUnavailable, request("platform-org", "project"), "native maintainer reaches the pricing owner")
}

func TestPreparedLocalPlatformModelOwnerDoesNotGrantAuthority(t *testing.T) {
	// The local installer uses the already bootstrapped organization, not a new
	// platform privilege. The user's actual role/grant/member is still required.
	const org, project = "local-bootstrap-org", "local-bootstrap-project"
	p := &PlatformModelChannels{MaintainerOrganization: org, ProjectID: project}
	identity := func() authidentity.AuthenticatedIdentity {
		return authidentity.AuthenticatedIdentity{UserID: "operator", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
			EffectiveMemberID: "original-grant", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
			OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "original-grant", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
	}
	require.True(t, p.allows(identity()))
	for name, mutate := range map[string]func(*authidentity.AuthenticatedIdentity){
		"ordinary enterprise admin in same organization": func(i *authidentity.AuthenticatedIdentity) { i.Roles = []string{"listingkit_admin"} },
		"other effective organization":                   func(i *authidentity.AuthenticatedIdentity) { i.EffectiveOrganizationID = "other" },
		"other home organization":                        func(i *authidentity.AuthenticatedIdentity) { i.HomeOrganizationID = "other" },
		"other project":                                  func(i *authidentity.AuthenticatedIdentity) { i.OrganizationGrants[0].ProjectID = "other" },
		"changed member":                                 func(i *authidentity.AuthenticatedIdentity) { i.EffectiveMemberID = "new-grant" },
		"revoked grant":                                  func(i *authidentity.AuthenticatedIdentity) { i.OrganizationGrants = nil },
		"revoked grant role": func(i *authidentity.AuthenticatedIdentity) {
			i.OrganizationGrants[0].Roles = []string{"listingkit_admin"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			i := identity()
			mutate(&i)
			require.False(t, p.allows(i))
		})
	}
}

func TestPlatformStoreRouteChoiceApprovalRequiresNativeMaintainer(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	const maintainer = "platform-org"
	module := modelRoutePricingModule{authorizer: authorizer, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
		MaintainerOrganization: maintainer, ProjectID: "project", Service: &qualified.PlatformChannels{},
	}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		org := c.GetHeader("X-Fixture-Org")
		id := authidentity.AuthenticatedIdentity{
			UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
			EffectiveMemberID: "member", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
			OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "member", OrganizationID: org, ProjectID: "project", Roles: []string{"platform_admin"}}},
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	request := func(org, member string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, modelRouteBase+"/platform-store-route-choice/publish",
			strings.NewReader(`{"expectedMemberId":"`+member+`","expectedRevision":"NONE","enabled":false}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "approval-request")
		req.Header.Set("X-Fixture-Org", org)
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		return reply
	}
	require.Equal(t, http.StatusForbidden, request("other-org", "member").Code)
	require.Equal(t, http.StatusConflict, request(maintainer, "stale-member").Code)
	require.Equal(t, http.StatusServiceUnavailable, request(maintainer, "member").Code, "the purpose has no binding by default")
}

func TestPlatformStoreRouteChoiceRejectsAChangedConfirmation(t *testing.T) {
	target := choiceApprovalFixture("target-enterprise", credential.Metadata{
		ConnectionID: "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa",
		BaseURL:      "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
		Account:      "payer", Reference: "original-reference",
	}, "price", "price-v1", time.Now().UTC().Add(time.Hour))
	service := &qualified.PlatformChannels{Reader: bailianVerificationReadFixture{}, StoreRouteChoiceApprovalTarget: &target}
	m := modelRoutePricingModule{services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{Service: service}}}
	id := authidentity.AuthenticatedIdentity{UserID: "actor", EffectiveMemberID: "member"}
	request := func(method, action, body string) *httptest.ResponseRecorder {
		reply := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(reply)
		ctx.Request = httptest.NewRequest(method, modelRouteBase+"/platform-store-route-choice", strings.NewReader(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Request.Header.Set("Idempotency-Key", "original-request")
		m.serveBailianStoreRouteChoiceApproval(ctx, id, action, "original-request", gin.H{})
		return reply
	}
	preview := request(http.MethodGet, "store-route-choice-approval", "")
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	var visible struct {
		Target struct {
			Version  string
			Approval d.BailianStoreRouteChoiceApproval
		}
	}
	require.NoError(t, json.Unmarshal(preview.Body.Bytes(), &visible))
	require.Len(t, visible.Target.Version, 64)
	require.Equal(t, "target-enterprise", visible.Target.Approval.OrganizationID)
	body := `{"expectedMemberId":"member","expectedRevision":"NONE","enabled":true,"expectedTargetVersion":"` + visible.Target.Version + `"}`
	require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "store-route-choice-approval-publish", body).Code, "the confirmed target reaches the original writer")
	target.PriceVersion = "price-v2"
	conflict := request(http.MethodPost, "store-route-choice-approval-publish", body)
	require.Equal(t, http.StatusConflict, conflict.Code)
}

func TestPlatformProductImageWithdrawalMustBeExplicit(t *testing.T) {
	m := modelRoutePricingModule{services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
		Service: &qualified.PlatformChannels{},
	}}}
	id := authidentity.AuthenticatedIdentity{UserID: "actor", EffectiveMemberID: "member"}
	request := func(defaultField string) int {
		rr := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rr)
		ctx.Request = httptest.NewRequest(http.MethodPost, modelRouteBase+"/platform-product-image-default/publish",
			strings.NewReader(`{"expectedMemberId":"member","expectedRevision":"NONE"`+defaultField+`}`))
		ctx.Request.Header.Set("Content-Type", "application/json")
		m.servePlatformChannel(ctx, id, "product-image-publication", "request-key", gin.H{})
		return rr.Code
	}
	for _, field := range []string{"", `,"default":null`, `,"default":{}`, `,"default":{"enabled":null}`} {
		require.Equal(t, http.StatusBadRequest, request(field))
	}
	require.Equal(t, http.StatusServiceUnavailable, request(`,"default":{"enabled":false}`), "explicit withdrawal reaches the publication owner")
}

type bailianVerificationReadFixture map[d.Scope]d.Revision

func (f bailianVerificationReadFixture) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	if record, ok := f[scope]; ok {
		return record, nil
	}
	return d.Revision{}, d.ErrNotFound
}

func TestPlatformSellingPointsVerificationReadsOriginalReference(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	const org, project = "platform-org", "project"
	const connection = "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1"
	id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
		EffectiveMemberID: "member", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
		OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "member", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
	records := bailianVerificationReadFixture{}
	service := &qualified.PlatformChannels{Reader: records}
	module := modelRoutePricingModule{authorizer: authorizer, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
		Service: service, MaintainerOrganization: org, ProjectID: project,
	}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	request := func(method, path string, versions ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, modelRouteBase+"/platform-channels/"+connection+"/"+path, nil)
		if method == http.MethodPost {
			body := `{"expectedMemberId":"member","credentialRevision":"1","intent":{"action":"start"},"verificationReference":"ai.models.platform-bailian-verification.` + strings.Repeat("a", 64) + `"}`
			req = httptest.NewRequest(method, req.URL.String(), strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "verification-request")
		}
		for _, version := range versions {
			req.Header.Add("X-Project-Selling-Points-Verification-Version", version)
		}
		reply := httptest.NewRecorder()
		router.ServeHTTP(reply, req)
		return reply
	}
	for _, stage := range []struct{ endpoint, mode string }{
		{"bailian-selling-points-plan-verification", d.BailianSellingPointsPlanVerificationMode},
		{"bailian-selling-points-content-verification", d.BailianSellingPointsContentVerificationMode},
	} {
		_, version := d.BailianSellingPointsProbe(stage.mode)
		record := &d.BailianVerification{ConnectionID: connection, Mode: stage.mode, Model: credential.BailianResponsesModel, Status: "unconfirmed",
			CredentialReference: "prior-credential", ProbeVersion: version, SchemaSHA256: strings.Repeat("a", 64), PriceID: "old-price", PriceVersion: "old-rate"}
		scope := d.BailianSellingPointsVerificationScope(connection, record.CredentialReference, version, record.SchemaSHA256, record.PriceID, record.PriceVersion)
		records[scope] = d.Revision{ID: "original", Scope: scope, Payload: d.Payload{BailianVerification: record}}
		query := "?verificationReference=" + scope.Capability
		read := request(http.MethodGet, stage.endpoint+query)
		require.Equal(t, http.StatusOK, read.Code, read.Body.String())
		require.Contains(t, read.Body.String(), "unconfirmed")
		require.Contains(t, read.Body.String(), scope.Capability)
		for _, invalid := range [][]string{{""}, {"1"}, {"2, 2"}, {"2", "2"}} {
			require.Equal(t, http.StatusBadRequest, request(http.MethodGet, stage.endpoint+query, invalid...).Code)
			require.Equal(t, http.StatusBadRequest, request(http.MethodPost, stage.endpoint, invalid...).Code)
		}
		negotiated := request(http.MethodGet, stage.endpoint+query, "2")
		if stage.mode == d.BailianSellingPointsContentVerificationMode {
			require.Equal(t, http.StatusOK, negotiated.Code)
			require.Equal(t, read.Body.String(), negotiated.Body.String(), "old references remain readable when opted in")
			require.Equal(t, http.StatusForbidden, request(http.MethodPost, stage.endpoint, "2").Code, "a valid header reaches the original write authorization")
		} else {
			require.Equal(t, http.StatusBadRequest, negotiated.Code)
		}
		for _, invalid := range []string{"?", query + "&mode=other", query + "&verificationReference=" + scope.Capability, "?verificationReference=%ZZ"} {
			require.Equal(t, http.StatusBadRequest, request(http.MethodGet, stage.endpoint+invalid).Code)
		}
		require.Equal(t, http.StatusBadRequest, request(http.MethodPost, stage.endpoint+query).Code)
		require.Equal(t, http.StatusBadRequest, request(http.MethodGet, "bailian-product-planning-verification"+query).Code)
	}
	const contentEndpoint = "bailian-selling-points-content-verification"
	record := &d.BailianVerification{ConnectionID: connection, Mode: d.BailianSellingPointsContentVerificationMode, Model: credential.BailianResponsesModel,
		CredentialReference: "prior-credential", ProbeVersion: d.BailianSellingPointsContentFollowUpVersion,
		SchemaSHA256: strings.Repeat("a", 64), PriceID: "old-price", PriceVersion: "old-rate", Status: "verified",
		Normal: &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true, InputTokens: 35, OutputTokens: 28}}
	scope := d.BailianSellingPointsVerificationScope(connection, record.CredentialReference, record.ProbeVersion, record.SchemaSHA256, record.PriceID, record.PriceVersion)
	records[scope] = d.Revision{ID: "follow-up", Scope: scope, Payload: d.Payload{BailianVerification: record}}
	query := "?verificationReference=" + scope.Capability
	read := request(http.MethodGet, contentEndpoint+query)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	require.Contains(t, read.Body.String(), `"outputTokens":28`)
	for _, field := range []string{"evidence", "quote", "previousAttempt"} {
		require.NotContains(t, read.Body.String(), field)
	}
}
