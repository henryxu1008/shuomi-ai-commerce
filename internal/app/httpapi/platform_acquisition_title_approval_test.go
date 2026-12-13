package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

func TestAcquisitionTitleMaintenanceRequiresLiveAuthorizationForExistingReceipts(t *testing.T) {
	const org, project, key = "platform-org", "project", "original-command"
	id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org,
		EffectiveMemberID: "member", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute),
		OrganizationGrants: []authidentity.OrganizationGrant{{AuthorizationID: "member", OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}}}
	scope := d.BailianAcquisitionTitleScope()
	revision := d.Revision{Scope: scope, ID: "current-revision", ActorID: id.UserID, Key: key, SchemaVersion: 1,
		Payload: d.Payload{BailianAcquisitionTitleApproval: &d.BailianAcquisitionTitleApproval{OrganizationID: "fixture-enterprise"}}}
	writer := &acquisitionTitleEarlyReceipt{revision: revision}
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	revoked := false
	resolver := storeChoiceApprovalResolver(func(_ context.Context, _ httproute.OrganizationAccessPolicy, in workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
		if revoked {
			return authidentity.AuthenticatedIdentity{}, workbenchcontext.ErrOrganizationAccessRevoked
		}
		return in.Identity, nil
	})
	module := modelRoutePricingModule{authorizer: authorizer, organizationResolver: resolver,
		services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{
			MaintainerOrganization: org, ProjectID: project,
			Service: &qualified.PlatformChannels{Reader: bailianVerificationReadFixture{scope: revision}, Writer: writer},
		}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, descriptor := range module.selectionRoutes() {
		router.Handle(descriptor.Method, descriptor.Path, descriptor.Handler)
	}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, modelRouteBase+"/platform-acquisition-title"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer fixture")
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", key)
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	const requestBody = `{"expectedMemberId":"member","expectedRevision":"previous-revision","enabled":false}`
	current := request(http.MethodGet, "", "")
	require.Equal(t, http.StatusOK, current.Code, current.Body.String())
	require.Contains(t, current.Body.String(), `"target":null`)
	require.Equal(t, http.StatusOK, request(http.MethodGet, "/receipts/"+key, "").Code)
	require.Equal(t, http.StatusOK, request(http.MethodPost, "/publish", requestBody).Code)
	require.Equal(t, 2, writer.calls)

	revoked = true
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, "", "").Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, "/receipts/"+key, "").Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodPost, "/publish", requestBody).Code)
	require.Equal(t, 2, writer.calls)
}

type acquisitionTitleEarlyReceipt struct {
	d.Repository
	revision d.Revision
	calls    int
}

func (s *acquisitionTitleEarlyReceipt) Receipt(context.Context, d.Scope, string) (d.Revision, error) {
	s.calls++
	return s.revision, nil
}

func (s *acquisitionTitleEarlyReceipt) Publish(context.Context, d.Command, func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	s.calls++
	return s.revision, nil
}
