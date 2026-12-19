//go:build integration

package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

// Browser -> Next BFF -> authenticated Gin -> disposable PostgreSQL. No vendor client is installed.
type fidelityProviderInspection struct {
	*platformBrowserDirectory
	checked atomic.Int32
	local   *q.ModelQuery
}

func (f *fidelityProviderInspection) InspectProvider(ctx context.Context, viewer, owner, conn string, rev int64, list bool, authorize func(context.Context) bool) (q.ProviderResult, error) {
	if list {
		result, err := f.platformBrowserDirectory.InspectProvider(ctx, viewer, owner, conn, rev, list, authorize)
		if err == nil {
			result.Models = append(result.Models, "gpt-6.2-sol")
		}
		return result, err
	}
	if viewer != f.owner || owner != c.PlatformOwner || conn != f.connection || rev != f.revision || !authorize(ctx) {
		return q.ProviderResult{}, q.ErrModelQueryForbidden
	}
	f.checked.Add(1)
	return f.local.InspectProvider(ctx, viewer, owner, conn, rev, false, authorize)
}
func TestProviderCapabilityWorkbenchEdge(t *testing.T) {
	if os.Getenv("RUN_PROVIDER_CAPABILITY_EDGE") != "1" {
		t.Skip("isolated Edge fixture only")
	}
	f := newResponsesFixture(t)
	ctx := t.Context()
	create := func(name string) (string, string) {
		r, e := f.management.CreateRegistration(ctx, c.PlatformOwner, "fixture-operator", uuid.NewString(), c.RegistrationInput{Template: c.OfficialMiniTemplate, Name: name, APIKey: "synthetic-offline-only"})
		require.NoError(t, e)
		id := r.Connection.ConnectionID
		baseline, e := f.platform.Publish(ctx, "fixture-operator", uuid.NewString(), q.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: id, Organizations: []string{}}})
		require.NoError(t, e)
		return id, baseline.Digest
	}
	a, aDigest := create("OpenAI \u5b98\u65b9")
	b, bDigest := create("OpenAI \u5907\u7528")
	const maintainer, project, member = "fixture-maintainer", "fixture-project", "fixture-member"
	f.platform.MaintainerOrganization, f.platform.ProjectID = maintainer, project
	directory := &fidelityProviderInspection{platformBrowserDirectory: &platformBrowserDirectory{owner: maintainer, connection: a, name: "gpt-4.1-2025-04-14", revision: 1}, local: f.service.Catalog.(*q.SharedCatalog).Managed.LocalProviderCheck()}
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: maintainer, ProjectID: project, Roles: []string{"platform_admin"}}
	mod := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(&mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}, project, "v1", nil),
		services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, ModelQuery: directory, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: maintainer, ProjectID: project}}}
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: maintainer, EffectiveOrganizationID: maintainer, TenantID: maintainer, EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: time.Now().Add(time.Hour)}
	g := gin.New()
	g.Use(func(x *gin.Context) {
		if x.GetHeader("Authorization") != "Bearer actor" {
			x.AbortWithStatus(401)
			return
		}
		x.Request = x.Request.WithContext(authidentity.WithAuthenticatedIdentity(x.Request.Context(), identity))
	})
	for _, r := range mod.routes() {
		g.Handle(r.Method, r.Path, r.Handler)
	}
	backend := httptest.NewServer(g)
	defer backend.Close()
	runModelSettingsBrowserFixture(t, backend.URL, "platform-provider-fidelity.fixture.config.ts", "PLATFORM_MODELS", "PROVIDER_FIXTURE_A="+a, "PROVIDER_FIXTURE_B="+b)
	require.EqualValues(t, 1, directory.checked.Load(), "only the toolbar checks the account; the selected model uses the read-only Responses precheck")
	require.EqualValues(t, 2, directory.calls.Load(), "only the two explicit directory reads")
	for id, digest := range map[string]string{a: aDigest, b: bDigest} {
		row, e := f.platform.Reader.Current(ctx, d.PlatformChannelScope(id))
		require.NoError(t, e)
		require.Equal(t, digest, row.Digest, "UI capability drafts must not change platform publications")
	}
}
