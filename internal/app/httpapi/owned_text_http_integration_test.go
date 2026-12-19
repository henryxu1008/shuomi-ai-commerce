//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type withoutConnectionTest struct{}

func (withoutConnectionTest) RoleModules(_ context.Context, org string, _ []string) (map[string][]string, error) {
	return map[string][]string{authz.EnterpriseRoleKey(org, 1): {"ai-channels", "ai-credentials"}}, nil
}

func newOwnedTextHTTPClient(t *testing.T, f responsesFixture, op qualified.PlatformOpenAITextProbeOperator, canTest bool) func(int, string, string, string, string, any) string {
	t.Helper()
	grants := []authidentity.OrganizationGrant{{AuthorizationID: op.Member, OrganizationID: op.Organization, ProjectID: op.Project, Roles: []string{"listingkit_admin"}}}
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	m := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(&mountedGrantLoader{grants: grants}, op.Project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Credentials: f.management, PlatformChannels: &PlatformModelChannels{Service: f.platform, ProjectID: op.Project}}}
	if !canTest {
		grants[0].Roles = []string{authz.EnterpriseRoleKey(op.Organization, 1)}
		auth.SetRolePolicyReader(withoutConnectionTest{})
	}
	router := gin.New()
	for _, r := range m.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	return func(want int, org, method, path, key string, body any) string {
		t.Helper()
		id := authidentity.AuthenticatedIdentity{UserID: op.Actor, HomeOrganizationID: org, EffectiveOrganizationID: org, TenantID: org, EffectiveMemberID: op.Member, Roles: grants[0].Roles, OrganizationGrants: grants, TokenExpiresAt: time.Now().Add(time.Hour)}
		var b []byte
		if body != nil {
			var err error
			b, err = json.Marshal(body)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, modelRouteBase+"/managed-channels"+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("X-Expected-Member-ID", op.Member)
		req.Header.Set("X-Requested-Organization-ID", org)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), id)))
		require.Equal(t, want, response.Code, "%s %s %s", method, path, response.Body.String())
		require.NotContains(t, response.Body.String(), "synthetic-owned")
		return response.Body.String()
	}
}
