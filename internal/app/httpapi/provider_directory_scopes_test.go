package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

// The final secret read is deliberately unavailable. This exercises the real
// router, authorizer, projection and scope selection without any network I/O.
type directoryScopeStore struct {
	credential.RegistrationReader
	rows     map[string]credential.Metadata
	resolves []string
}

func (s *directoryScopeStore) Metadata(_ context.Context, owner, id string) (credential.Metadata, error) {
	row, ok := s.rows[owner]
	if !ok || row.ConnectionID != id {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return row, nil
}

func (s *directoryScopeStore) Registration(ctx context.Context, owner, id string) (credential.Registration, error) {
	row, err := s.Metadata(ctx, owner, id)
	return credential.Registration{OrganizationID: row.OrganizationID, ConnectionID: row.ConnectionID, Template: credential.OfficialMiniTemplate, Revision: 1}, err
}

func (s *directoryScopeStore) Resolve(_ context.Context, owner, id, ref string) (credential.Secret, error) {
	row, ok := s.rows[owner]
	if ok && row.ConnectionID == id && row.Reference == ref {
		s.resolves = append(s.resolves, owner)
	} else {
		s.resolves = append(s.resolves, "unexpected owner or version")
	}
	return credential.Secret{}, credential.ErrUnavailable
}

func TestProviderDirectoryBothRoutesSelectOnlyTheirOwnStoredScope(t *testing.T) {
	const org = "maintainer"
	const member = "member"
	const ent = "uc-11111111-1111-8111-8111-111111111111"
	const pf = "uc-22222222-2222-8222-8222-222222222222"
	row := func(owner, id string) credential.Metadata {
		return (credential.Metadata{OrganizationID: owner, ConnectionID: id, Revision: 1, Account: "test-account", Region: "global", Provider: "openai",
			BaseURL: credential.OfficialOpenAIBaseURL, Channel: credential.OfficialOpenAIChannel, Enabled: true, KeyPresent: true}).WithIdentity()
	}
	s := &directoryScopeStore{rows: map[string]credential.Metadata{org: row(org, ent), credential.PlatformOwner: row(credential.PlatformOwner, pf)}}
	q := (&qualified.ManagedDefinitions{Registrations: s, Metadata: s}).LocalProviderCheck()
	require.NoError(t, q.SetOfficialModelDirectory(qualified.OfficialModelDirectoryGrant{Scope: "enterprise", OrganizationID: org, ConnectionID: ent, Revision: 1, Template: credential.OfficialMiniTemplate}, s))
	require.NoError(t, q.SetOfficialModelDirectory(qualified.OfficialModelDirectoryGrant{Scope: "platform", OrganizationID: org, ConnectionID: pf, Revision: 1, Template: credential.OfficialMiniTemplate}, s))
	a, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	a.SetRolePolicyReader(modelQueryRoleFixture{"ai-credentials", "ai-connection-test", "ai-channels"})
	roles := []string{"platform_admin", authz.EnterpriseRoleKey(org, 1)}
	current := authidentity.OrganizationGrant{OrganizationID: org, ProjectID: "project", AuthorizationID: member, Roles: roles}
	resolver := workbenchcontext.NewResolver(mountedGrantLoader{grants: []authidentity.OrganizationGrant{current}}, "project", "v1", nil)
	m := modelRoutePricingModule{authorizer: a, organizationResolver: resolver,
		services: ModelRoutePricingDependencies{ModelQuery: q, PlatformChannels: &PlatformModelChannels{MaintainerOrganization: org, ProjectID: "project"}}}
	id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member,
		Roles: roles, OrganizationGrants: []authidentity.OrganizationGrant{current}, TokenExpiresAt: time.Now().Add(time.Minute)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), id)
	paired := make([]credential.ManagedConnection, 0, 2)
	for _, owner := range []string{org, credential.PlatformOwner} {
		r := s.rows[owner]
		reg, err := s.Registration(ctx, owner, r.ConnectionID)
		require.NoError(t, err)
		paired = append(paired, credential.ManagedConnection{OrganizationID: owner, ConnectionID: r.ConnectionID, Revision: r.Revision, BaseURL: r.BaseURL, Channel: r.Channel,
			Region: r.Region, Provider: r.Provider, Enabled: r.Enabled, KeyPresent: r.KeyPresent, Registration: &reg})
	}
	require.Equal(t, gin.H{"connectionId": ent, "revision": "1"}, m.providerOperations(ctx, id, false, paired)["directoryTarget"])
	require.Equal(t, gin.H{"connectionId": pf, "revision": "1"}, m.providerOperations(ctx, id, true, paired)["directoryTarget"])
	require.Empty(t, s.resolves)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), id))
	})
	for _, route := range m.providerOperationRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	request := func(family, connection, revision string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, modelRouteBase+"/"+family+"/"+connection+"/model-directory",
			strings.NewReader("{\"expectedMemberId\":\"member\",\"expectedRevision\":\""+revision+"\"}"))
		req.Header.Set("Authorization", "Bearer synthetic-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.NotContains(t, w.Body.String(), credential.PlatformOwner)
		return w.Code, w.Body.String()
	}
	for _, wrong := range [][2]string{{"managed-channels", pf}, {"platform-channels", ent}} {
		code, body := request(wrong[0], wrong[1], "1")
		require.Equal(t, http.StatusOK, code)
		require.Contains(t, body, "unsupported")
	}
	require.Empty(t, s.resolves)
	for _, allowed := range [][2]string{{"managed-channels", ent}, {"platform-channels", pf}} {
		code, body := request(allowed[0], allowed[1], "1")
		require.Equal(t, http.StatusConflict, code)
		require.NotContains(t, body, "models")
	}
	require.Equal(t, []string{org, credential.PlatformOwner}, s.resolves)

	id.Roles = []string{authz.EnterpriseRoleKey(org, 1)}
	code, _ := request("platform-channels", pf, "1")
	require.Equal(t, http.StatusForbidden, code)
	code, _ = request("managed-channels", ent, "2")
	require.Equal(t, http.StatusConflict, code)
	require.Len(t, s.resolves, 2)
}
