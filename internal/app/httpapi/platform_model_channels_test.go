package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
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
