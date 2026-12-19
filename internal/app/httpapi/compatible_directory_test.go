package httpapi

import (
	"context"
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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type compatibleDirectoryFixture struct {
	channelModelQuery
	calls int
	fail  bool
}

func (f *compatibleDirectoryFixture) ListCompatibleDirectory(ctx context.Context, org, id string, revision int64, authorize func(context.Context) bool) (qualified.ProviderResult, error) {
	if !authorize(ctx) || f.fail {
		return qualified.ProviderResult{}, qualified.ErrModelQueryForbidden
	}
	f.calls++
	return qualified.ProviderResult{Status: "listed", CheckedAt: time.Now().UTC(), Models: []string{"tenant/one"}}, nil
}

func TestCompatibleDirectoryLiveGrantAndRefresh(t *testing.T) {
	const org = "org-a"
	const conn = "uc-11111111-1111-8111-8111-111111111111"
	roles := []string{"platform_admin", authz.EnterpriseRoleKey(org, 1)}
	grant := authidentity.OrganizationGrant{OrganizationID: org, ProjectID: "project", AuthorizationID: "member", Roles: roles}
	id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: "member", Roles: roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: time.Now().Add(time.Minute)}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	store := &directoryScopeStore{}
	settings := &d.RegisteredChatSettings{OrganizationID: org, Configurable: true, AllowManualChatCompletions: true, Management: &credential.Management{}, Reader: &compatibleChatRepo{}, Writer: &compatibleChatRepo{}, Metadata: store, Registrations: store}
	q := &compatibleDirectoryFixture{}
	m := modelRoutePricingModule{choices: newDirectoryChoices(), authorizer: auth, organizationResolver: workbenchcontext.NewResolver(mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}, "project", "v1", nil), services: ModelRoutePricingDependencies{Shared: &d.SharedModelService{RegisteredChat: settings}, ModelQuery: q}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	route := m.compatibleDirectoryRoute()
	router.Handle(route.Method, route.Path, route.Handler)
	submit := func(body string, want int) {
		req := httptest.NewRequest(http.MethodPost, modelRouteBase+"/managed-channels/"+conn+"/compatible-model-directory", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer synthetic-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		if want == 200 {
			require.Contains(t, w.Body.String(), `"checkedAt"`)
		}
	}
	const good = `{"expectedMemberId":"member","expectedRevision":"1"}`
	auth.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test"})
	submit(good, 403)
	auth.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test", "ai-channels"})
	submit(`{"expectedMemberId":"member","expectedRevision":"1","baseUrl":"https://elsewhere.invalid"}`, 400)
	submit(`{"expectedMemberId":"someone","expectedRevision":"1"}`, 409)
	settings.AllowManualChatCompletions = false
	submit(good, 403)
	settings.AllowManualChatCompletions = true
	require.Zero(t, q.calls)
	submit(good, 200)
	require.Equal(t, 1, q.calls)
	require.True(t, m.choices.compatible(id, conn, 1, "tenant/one"))
	require.False(t, m.choices.compatible(id, conn, 1, "tenant/two"))
	q.fail = true
	submit(good, 403)
	require.False(t, m.choices.compatible(id, conn, 1, "tenant/one"))
}

type compatibleChatRepo struct{ d.Repository }
