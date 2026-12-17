package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type platformNameRouteFixture struct {
	credential.RegistrationReader
	credential.RegistrationWriter
	calls []credential.PlatformAccountNameBinding
}

func (*platformNameRouteFixture) Registrations(context.Context, string) ([]credential.Registration, error) {
	return nil, nil
}

func (f *platformNameRouteFixture) RenamePlatformAccount(ctx context.Context, b credential.PlatformAccountNameBinding, input credential.RenameRegistrationInput, guard func(context.Context) bool) (credential.Registration, error) {
	if !guard(ctx) {
		return credential.Registration{}, credential.ErrPlatformAccountWriteForbidden
	}
	f.calls = append(f.calls, b)
	return credential.Registration{OrganizationID: b.OwnerID, ConnectionID: b.ConnectionID, Name: input.Name, Revision: input.ExpectedRevision + 1}, nil
}

func (f *platformNameRouteFixture) PlatformAccountNameReceipt(ctx context.Context, b credential.PlatformAccountNameBinding, guard func(context.Context) bool) (credential.Registration, error) {
	if !guard(ctx) {
		return credential.Registration{}, credential.ErrPlatformAccountWriteForbidden
	}
	f.calls = append(f.calls, b)
	return credential.Registration{OrganizationID: b.OwnerID, ConnectionID: b.ConnectionID, Name: "Team Account", Revision: 2}, nil
}

func TestPlatformAccountNameRouteRequiresLiveMaintainerAndOriginalMember(t *testing.T) {
	a, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	f := &platformNameRouteFixture{}
	m := modelRoutePricingModule{authorizer: a, organizationResolver: &mountedCapturingOrganizationResolver{}, services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{MaintainerOrganization: "fixture-maintainer", ProjectID: "fixture-project", Service: &qualified.PlatformChannels{Catalog: &qualified.SharedCatalog{Catalog: &qualified.Catalog{}}, Management: (&credential.Management{}).WithRegistrations(f, f)}}}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		org := c.GetHeader("X-Fixture-Organization")
		id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: "member", Roles: []string{"platform_admin"}, TokenExpiresAt: time.Now().Add(time.Minute), OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: org, ProjectID: "fixture-project", AuthorizationID: "member", Roles: []string{"platform_admin"}}}}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range m.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	t.Run("list matches the strict BFF contract with rename enabled", func(t *testing.T) {
		list := func(org string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodGet, modelRouteBase+"/platform-channels", nil)
			req.Header.Set("X-Fixture-Organization", org)
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			return out
		}
		require.Equal(t, http.StatusForbidden, list("other-org").Code)
		got := list("fixture-maintainer")
		require.Equal(t, http.StatusOK, got.Code, got.Body.String())
		expected, err := os.ReadFile("testdata/platform-channels-maintainer.json")
		require.NoError(t, err)
		require.JSONEq(t, string(expected), got.Body.String())
	})
	const conn = "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa"
	request := func(method, org, member, token string, duplicates bool) *httptest.ResponseRecorder {
		url := modelRouteBase + "/platform-channels/" + conn + "/name"
		body := ""
		if method == http.MethodGet {
			url += "/receipts/original"
		} else {
			body = `{"expectedMemberId":"` + member + `","input":{"name":"Team Account","expectedRevision":"1"}}`
		}
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Fixture-Organization", org)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if method == http.MethodGet {
			req.Header.Set("X-Expected-Member-ID", member)
		} else {
			req.Header.Set("Idempotency-Key", "original")
			if duplicates {
				req.Header.Add("Idempotency-Key", "unknown")
			}
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	require.Equal(t, http.StatusForbidden, request(http.MethodPost, "other-org", "member", "fixture-token", false).Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodPost, "fixture-maintainer", "member", "", false).Code)
	require.Equal(t, http.StatusConflict, request(http.MethodPost, "fixture-maintainer", "old-member", "fixture-token", false).Code)
	require.Equal(t, http.StatusBadRequest, request(http.MethodPost, "fixture-maintainer", "member", "fixture-token", true).Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, "fixture-maintainer", "old-member", "fixture-token", false).Code)
	require.Empty(t, f.calls)
	post := request(http.MethodPost, "fixture-maintainer", "member", "fixture-token", false)
	require.Equal(t, http.StatusOK, post.Code, post.Body.String())
	read := request(http.MethodGet, "fixture-maintainer", "member", "fixture-token", false)
	require.Equal(t, http.StatusOK, read.Code, read.Body.String())
	require.Contains(t, read.Body.String(), `"name":"Team Account"`)
	require.Len(t, f.calls, 2)
	require.Equal(t, f.calls[0], f.calls[1])
	require.Equal(t, credential.PlatformAccountNameBinding{OwnerID: credential.PlatformOwner, MaintainerOrganizationID: "fixture-maintainer", ActorID: "actor", MemberID: "member", ConnectionID: conn, RequestKey: "original"}, f.calls[0])
}
