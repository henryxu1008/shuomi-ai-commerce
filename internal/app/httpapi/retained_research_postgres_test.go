//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	ph "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	ds "github.com/henryxu1008/shuomi-ai-commerce/internal/app/dataservices"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/dataservice"
	dh "github.com/henryxu1008/shuomi-ai-commerce/internal/dataservice/httpapi"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	ks "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	acq "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	cs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	js "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	rs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	rh "github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type retainedDataAccess struct {
	*sheinResearchAccess
	policy *authz.ListingKitAuthorizer
}

func (a retainedDataAccess) Resolve(ctx context.Context, p string) (collection.Scope, error) {
	return a.scope, a.Check(ctx, a.scope, p)
}
func (a retainedDataAccess) Check(ctx context.Context, s collection.Scope, p string) error {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || a.denied || s != a.scope || s.ActorID != id.UserID || s.MemberID != id.EffectiveMemberID || s.OrganizationID != id.TenantID || !authz.AllowedOrganization(ctx, a.policy, id.UserID, id.TenantID, id.Roles, p) {
		return dataservice.ErrForbidden
	}
	return nil
}

// The IAM directory is synthetic. The three modules share their normal HTTP
// handlers, Casbin permissions and distinct PostgreSQL serving connections.
func TestRetainedResearchHTTP(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:17.2-alpine", tcpostgres.WithDatabase("product_acquisition"), tcpostgres.WithUsername("fixture_owner"), tcpostgres.WithPassword("fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	open := func(name, role string) *gorm.DB {
		u, e := url.Parse(dsn)
		require.NoError(t, e)
		u.User = url.UserPassword(role, "fixture")
		u.Path = "/" + name
		db, e := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(4)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	owner := open("product_acquisition", "fixture_owner")
	for _, role := range []string{acq.RuntimeRole, rs.RuntimeRole, ps.RuntimeRole, acq.DataServicesRuntimeRole} {
		require.NoError(t, owner.Exec("CREATE ROLE "+role+" LOGIN PASSWORD 'fixture'").Error)
	}
	require.NoError(t, owner.Exec("CREATE DATABASE ai_projects").Error)
	po := open("ai_projects", "fixture_owner")
	require.NoError(t, po.Exec("REVOKE ALL ON DATABASE ai_projects FROM PUBLIC; GRANT CONNECT ON DATABASE ai_projects TO ai_projects_runtime").Error)
	require.NoError(t, ps.InstallSchema(po))
	require.NoError(t, ps.GrantRuntime(po))
	for _, install := range []func(*gorm.DB) error{productsourcing.InstallAcquisitionSchema, cs.InstallSchema, ks.InstallSchema, js.InstallSchema, ks.InstallCustomSchema, rs.InstallSchema, rs.GrantRuntime} {
		require.NoError(t, install(owner))
	}
	require.NoError(t, acq.GrantRuntimePermissions(ctx, owner, acq.RuntimeCapabilities{Collections: true}))
	require.NoError(t, acq.GrantDataServicesRuntimePermissions(ctx, owner))
	require.NoError(t, owner.Exec("GRANT CONNECT ON DATABASE product_acquisition TO product_research_runtime").Error)
	product, data, researchDB := open("product_acquisition", acq.RuntimeRole), open("product_acquisition", acq.DataServicesRuntimeRole), open("product_acquisition", rs.RuntimeRole)
	require.NoError(t, verifySameProductDatabase(ctx, product, data))
	require.NoError(t, verifySameProductDatabase(ctx, product, researchDB))
	require.NoError(t, acq.VerifyDataServicesRuntimePermissions(ctx, data))
	id := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour), Roles: []string{"listingkit_admin"}}
	resolver := &productReviewResolverStub{value: id}
	policy, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	access := retainedDataAccess{&sheinResearchAccess{scope: collection.Scope{ActorID: "actor", OrganizationID: "org", MemberID: "member"}}, policy}
	m, err := ds.NewModule(ctx, ds.Dependencies{ProductDB: data, Access: access, Live: access, Specialist: access, ExecutionEnabled: false})
	require.NoError(t, err)
	require.Nil(t, m.Runner())
	repo, err := cs.NewRepository(ctx, product, func(tx *gorm.DB) (cs.OwnPublisher, error) { return productsourcing.NewOwnProductWriter(tx, access) })
	require.NoError(t, err)
	reader, err := productsourcing.NewPublishedAcquisitionReader(ctx, product, &fixture1688Roles{}, policy)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(product, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	collections, err := collection.NewService(repo, access, reader)
	require.NoError(t, err)
	collections.WithSnapshots(snapshots)
	proj, err := buildProjectCenter(ctx, open("ai_projects", ps.RuntimeRole), routeAuthDependencies{organizationResolver: resolver}, policy, nil, nil, nil, nil)
	require.NoError(t, err)
	rm, err := composeMarketResearch(ctx, researchDB, proj.(projectModule), collections, m, false)
	require.NoError(t, err)
	routes := append(m.BuildRoutes(), ph.Routes(proj.(projectModule).handler)...)
	routes = append(routes, rh.Routes(rm.(researchModule).handler)...)
	router := gin.New()
	for _, r := range routes {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	call := func(path, body string, want int) string {
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(authidentity.WithAuthenticatedIdentity(ctx, id))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer fixture")
		if body != "" {
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, path+" "+w.Body.String())
		return w.Body.String()
	}
	var receipt struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(call(ph.Base, `{"title":"Research","goal":"Compare","kind":"PRODUCT_RESEARCH"}`, 200)), &receipt))
	require.NotEmpty(t, receipt.ID)
	path := rh.Base + "/" + receipt.ID
	call(ph.Base+"/"+receipt.ID, "", 200)
	call(path, "", 200)
	call(dh.ConsoleBase+"/keys", "", 200)
	call(dh.ConsoleBase+"/custom", "", 200)
	call(dh.ConsoleBase+"/amazon/jobs", "{}", 503)
	actor := authidentity.WithAuthenticatedIdentity(ctx, id)
	own, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Synthetic own product"}})
	require.NoError(t, err)
	original, err := collections.ReadItem(actor, own.ItemID)
	require.NoError(t, err)
	reject := func(item collection.Item, status int) {
		selected := research.Selection{ItemID: item.ID, Revision: item.Revision, PublicationID: item.Source.PublicationID, Version: item.Source.Version}
		require.True(t, research.ValidSelection(selected))
		body, err := json.Marshal(research.Command{Action: "link", Selections: []research.Selection{selected}})
		require.NoError(t, err)
		call(path+"/commands", string(body), status)
	}
	reject(original.Item, 404)
	// A collection item claiming Amazon data without a saved job cannot be linked.
	reject(publishComparisonFixture(t, actor, product, access.scope, access, repo), 400)
	resolver.value.EffectiveMemberID = "other"
	call(path, "", 403)
	resolver.value = id
	resolver.value.TenantID = "other"
	call(path, "", 403)
	resolver.value = id
	resolver.value.Roles = nil
	call(path, "", 403)
	call(ph.Base+"/"+receipt.ID, "", 403)
	access.denied = true
	call(dh.ConsoleBase+"/keys", "", 403)
	call(dh.ConsoleBase+"/custom", "", 403)
	for _, table := range []string{"data_acquisition_jobs", "data_service_quota", "research_commands"} {
		var count int64
		require.NoError(t, owner.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
}
