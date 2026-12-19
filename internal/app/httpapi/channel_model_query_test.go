package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type modelQueryRoleFixture []string

func (f modelQueryRoleFixture) RoleModules(_ context.Context, _ string, keys []string) (map[string][]string, error) {
	result := map[string][]string{}
	for _, key := range keys {
		result[key] = f
	}
	return result, nil
}

func TestModelQueryRouteRequiresBothPermissionsAndAnExactInput(t *testing.T) {
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	m := modelRoutePricingModule{authorizer: a}
	const path = modelRouteBase + "/connections/:id/model-query"
	router := gin.New()
	id := authidentity.AuthenticatedIdentity{UserID: "user", TenantID: "org-a", EffectiveOrganizationID: "org-a", EffectiveMemberID: "member", Roles: []string{authz.EnterpriseRoleKey("org-a", 1)}, TokenExpiresAt: time.Now().Add(time.Minute)}
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	found := false
	for _, r := range m.routes() {
		if r.Path != path {
			continue
		}
		found = true
		require.Equal(t, "POST", r.Method)
		require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, r.OrganizationAccessPolicy)
		require.Equal(t, "workbench.ai.connection.test", r.Permission)
		require.NoError(t, validateModelRouteDescriptor(r))
		router.Handle(r.Method, r.Path, r.Handler)
	}
	require.True(t, found)
	request := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, modelRouteBase+"/connections/openai/model-query", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	body := `{"expectedMemberId":"member","expectedRevision":"3","reference":{"id":"mini","version":"v1"}}`
	for _, modules := range [][]string{nil, {"ai-credentials"}, {"ai-connection-test"}} {
		a.SetRolePolicyReader(modelQueryRoleFixture(modules))
		require.Equal(t, 403, request("POST", body).Code)
	}
	a.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test"})
	require.Equal(t, 404, request("GET", "").Code)
	require.Equal(t, 404, request("HEAD", "").Code)
	bad := strings.Replace(body, "member\"", "other-member\"", 1)
	require.Equal(t, 409, request("POST", bad).Code)
	for _, field := range []string{"project", "apiKey", "model", "url", "tenantId"} {
		require.Equal(t, 400, request("POST", strings.TrimSuffix(body, "}")+`,"`+field+`":"forged"}`).Code)
	}
	require.Equal(t, 503, request("POST", body).Code)
}

type modelQueryHTTPFixture struct {
	before func(int)
	sends  int
}

func (f *modelQueryHTTPFixture) Target(credential.ManagedConnection) *d.ModelBindingReference {
	return nil
}
func (f *modelQueryHTTPFixture) Check(ctx context.Context, _ string, _ string, _ int64, _ d.ModelBindingReference, allow func(context.Context) bool) (qualified.ModelQueryResult, error) {
	for gate := 1; gate <= 3; gate++ {
		f.before(gate)
		if !allow(ctx) {
			return qualified.ModelQueryResult{}, qualified.ErrModelQueryForbidden
		}
		if gate == 2 {
			f.sends++
		}
	}
	return qualified.ModelQueryResult{Model: qualified.OpenAIQueryModel, Status: "found", CheckedAt: time.Now().UTC()}, nil
}

func TestMountedModelQueryRechecksGrantedRoleAndMemberBeforeSendAndReply(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		changedAt                int
		dropModule, switchMember bool
		status, sends            int
	}{
		{"live success", 0, false, false, 200, 1},
		{"role revoked before send", 2, true, false, 403, 0},
		{"role revoked before reply", 3, true, false, 403, 1},
		{"member replaced before send", 2, false, true, 403, 0},
		{"member replaced before reply", 3, false, true, 403, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			a.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test"})
			grants := []authidentity.OrganizationGrant{{OrganizationID: "org-a", ProjectID: "project", AuthorizationID: "original", Roles: []string{authz.EnterpriseRoleKey("org-a", 1)}}}
			resolver := workbenchcontext.NewResolver(mountedGrantLoader{grants: grants}, "project", "v1", nil)
			f := &modelQueryHTTPFixture{before: func(at int) {
				if at != tc.changedAt {
					return
				}
				if tc.dropModule {
					a.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials"})
				}
				if tc.switchMember {
					grants[0].AuthorizationID = "replacement"
				}
			}}
			m := modelRoutePricingModule{authorizer: a, organizationResolver: resolver, services: ModelRoutePricingDependencies{ModelQuery: f}}
			r := gin.New()
			id := authidentity.AuthenticatedIdentity{UserID: "user", HomeOrganizationID: "org-a", TokenExpiresAt: time.Now().Add(time.Minute)}
			mountRoutesWithAuthDependencies(r, []httproute.Descriptor{m.modelQueryRoute()}, routeAuthDependencies{
				authorizer: a, workbenchVerifier: mountedVerifierStub{identity: id}, organizationResolver: resolver,
			})
			req := httptest.NewRequest("POST", modelRouteBase+"/connections/openai/model-query", strings.NewReader(`{"expectedMemberId":"original","expectedRevision":"3","reference":{"id":"mini","version":"v1"}}`))
			req.Header.Set("Authorization", "Bearer current-request-token")
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Equal(t, tc.sends, f.sends)
			require.Equal(t, tc.status == 200, strings.Contains(w.Body.String(), qualified.OpenAIQueryModel))
		})
	}
}

type providerHTTPFixture struct {
	modelQueryHTTPFixture
	owner, viewer string
}

func (f *providerHTTPFixture) DirectoryTarget(string, string, credential.ManagedConnection) bool {
	return true
}
func (f *providerHTTPFixture) InspectProvider(ctx context.Context, viewer, owner, id string, rev int64, list bool, authorize func(context.Context) bool) (qualified.ProviderResult, error) {
	f.owner = owner
	f.viewer = viewer
	if !authorize(ctx) {
		return qualified.ProviderResult{}, qualified.ErrModelQueryForbidden
	}
	if list {
		f.sends++
	}
	return qualified.ProviderResult{Status: "empty", CheckedAt: time.Now().UTC()}, nil
}
func TestProviderRoutesRequireLiveRoleAndNarrowInput(t *testing.T) {
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	a.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test", "ai-channels"})
	grants := []authidentity.OrganizationGrant{{OrganizationID: "org-a", ProjectID: "project", AuthorizationID: "original", Roles: []string{authz.EnterpriseRoleKey("org-a", 1)}}}
	resolver := workbenchcontext.NewResolver(mountedGrantLoader{grants: grants}, "project", "v1", nil)
	f := &providerHTTPFixture{}
	m := modelRoutePricingModule{authorizer: a, organizationResolver: resolver, services: ModelRoutePricingDependencies{ModelQuery: f}}
	r := gin.New()
	id := authidentity.AuthenticatedIdentity{UserID: "user", HomeOrganizationID: "org-a", TokenExpiresAt: time.Now().Add(time.Minute)}
	mountRoutesWithAuthDependencies(r, m.providerOperationRoutes(), routeAuthDependencies{authorizer: a, workbenchVerifier: mountedVerifierStub{identity: id}, organizationResolver: resolver})
	const path = "/managed-channels/uc-11111111-1111-8111-8111-111111111111/"
	const body = `{"expectedMemberId":"original","expectedRevision":"3"}`
	request := func(p, b string) int {
		req := httptest.NewRequest("POST", modelRouteBase+p, strings.NewReader(b))
		req.Header.Set("Authorization", "Bearer current-request-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	require.Equal(t, 200, request(path+"configuration-check", body))
	require.Zero(t, f.sends)
	require.Equal(t, 200, request(path+"model-directory", body))
	require.Equal(t, "org-a", f.owner)
	require.Equal(t, "org-a", f.viewer)
	require.Equal(t, 409, request(path+"model-directory", strings.Replace(body, "original", "replaced", 1)))
	require.Equal(t, 400, request(path+"model-directory?origin=custom", body))
	for _, bad := range []string{body + strings.Repeat(" ", 1024), strings.TrimSuffix(body, "}") + `,"apiKey":"forged"}`, strings.TrimSuffix(body, "}") + `,"expectedRevision":"3"}`} {
		require.Equal(t, 400, request(path+"model-directory", bad))
	}
	require.Equal(t, 403, request(strings.Replace(path, "managed", "platform", 1)+"model-directory", body))
	a.SetRolePolicyReader(modelQueryRoleFixture{"ai-connection-test", "ai-credentials"})
	require.Equal(t, 403, request(path+"model-directory", body))
	a.SetRolePolicyReader(modelQueryRoleFixture{"ai-connection-test", "ai-channels"})
	require.Equal(t, 403, request(path+"model-directory", body))
	require.Equal(t, 1, f.sends)
}

func TestProviderDirectoryPlatformUsesLiveNativeMaintainerNotStorageOwner(t *testing.T) {
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	const org = "maintainer"
	const member = "principal"
	const path = modelRouteBase + "/platform-channels/uc-11111111-1111-8111-8111-111111111111/model-directory"
	for _, tc := range []struct {
		name, home, project, role, authorization string
		status                                   int
	}{
		{"current", org, "project", "platform_admin", member, 200},
		{"delegated", "other", "project", "platform_admin", member, 403},
		{"reassigned", org, "project", "platform_admin", "reassigned", 403},
		{"revoked", org, "project", "listingkit_admin", member, 403},
		{"foreign-project", org, "elsewhere", "platform_admin", member, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := &providerHTTPFixture{}
			stored := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: "project", Roles: []string{"platform_admin"}}
			current := authidentity.OrganizationGrant{AuthorizationID: tc.authorization, OrganizationID: org, ProjectID: tc.project, Roles: []string{tc.role}}
			m := modelRoutePricingModule{authorizer: a, organizationResolver: workbenchcontext.NewResolver(mountedGrantLoader{grants: []authidentity.OrganizationGrant{current}}, "project", "v1", nil),
				services: ModelRoutePricingDependencies{ModelQuery: query, PlatformChannels: &PlatformModelChannels{MaintainerOrganization: org, ProjectID: "project"}}}
			router := gin.New()
			router.Use(func(c *gin.Context) {
				id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: tc.home, EffectiveOrganizationID: org, EffectiveMemberID: member,
					Roles: stored.Roles, OrganizationGrants: []authidentity.OrganizationGrant{stored}, TokenExpiresAt: time.Now().Add(time.Minute)}
				c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
			})
			for _, route := range m.providerOperationRoutes() {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			req := httptest.NewRequest("POST", path, strings.NewReader(`{"expectedMemberId":"principal","expectedRevision":"3"}`))
			req.Header.Set("Authorization", "Bearer fixture-token")
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			require.Equal(t, tc.status, res.Code)
			require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
			if res.Code != 200 {
				require.Zero(t, query.sends)
				require.NotContains(t, res.Body.String(), "result")
				return
			}
			require.Equal(t, org, query.viewer)
			require.Equal(t, credential.PlatformOwner, query.owner)
			require.Equal(t, 1, query.sends)
			require.NotContains(t, res.Body.String(), credential.PlatformOwner)
		})
	}
}
