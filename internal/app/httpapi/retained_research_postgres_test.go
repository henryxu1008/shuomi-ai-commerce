//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	ph "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/dataservice"
	dh "github.com/henryxu1008/shuomi-ai-commerce/internal/dataservice/httpapi"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	commercialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/commercialbilling"
	ks "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	acq "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	cs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	js "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	rs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	rh "github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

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
	require.NoError(t, owner.Exec("CREATE ROLE commercial_owner_runtime LOGIN PASSWORD 'fixture'").Error)
	require.NoError(t, owner.Exec("CREATE DATABASE commercial").Error)
	commercial := open("commercial", "fixture_owner")
	require.NoError(t, commercial.Exec("REVOKE ALL ON DATABASE commercial FROM PUBLIC;REVOKE CREATE ON SCHEMA public FROM PUBLIC").Error)
	require.NoError(t, commercialstore.AutoMigrate(commercial))
	require.NoError(t, resourceadapter.AutoMigrate(commercial))
	require.NoError(t, commercial.Exec("GRANT CONNECT ON DATABASE commercial TO commercial_owner_runtime; GRANT USAGE ON SCHEMA public TO commercial_owner_runtime; GRANT SELECT ON ALL TABLES IN SCHEMA public TO commercial_owner_runtime").Error)
	for _, table := range []string{"saas_organization_resource_buckets", "saas_organization_resource_operations", "saas_organization_resource_reservations", "saas_organization_resource_debts", "saas_member_ai_point_limits", "saas_member_ai_point_months", "saas_member_resource_positions"} {
		require.NoError(t, commercial.Exec("GRANT INSERT,UPDATE ON public."+table+" TO commercial_owner_runtime").Error)
	}
	for _, table := range []string{"saas_organization_resource_source_claims", "saas_organization_resource_events", "saas_organization_resource_audit_logs"} {
		require.NoError(t, commercial.Exec("GRANT INSERT ON public."+table+" TO commercial_owner_runtime").Error)
	}
	require.NoError(t, commercial.Exec("GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO commercial_owner_runtime").Error)
	require.NoError(t, resourceadapter.GrantEstimatedTextRiskRuntimePermissions(commercial))

	id := authidentity.AuthenticatedIdentity{UserID: "admin", TenantID: "B", EffectiveOrganizationID: "B", EffectiveMemberID: "member-B-admin", TokenExpiresAt: time.Now().Add(time.Hour), Roles: []string{"listingkit_admin"}}
	var inactive, wrongMember atomic.Bool
	iam := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/zitadel.authorization.v2.AuthorizationService/ListAuthorizations":
			member := "member-B-admin"
			if wrongMember.Load() {
				member = "replaced"
			}
			w.Write([]byte(`{"pagination":{"totalResult":"1"},"authorizations":[{"id":"` + member + `","project":{"id":"project"},"organization":{"id":"B","name":"Org"},"user":{"id":"admin"},"state":"STATE_ACTIVE","roles":[{"key":"listingkit_admin"}]}]}`))
		case "/v2/users/admin":
			if inactive.Load() {
				w.Write([]byte(`{"user":{"userId":"admin","state":"USER_STATE_INACTIVE"}}`))
				return
			}
			w.Write([]byte(`{"user":{"userId":"admin","state":"USER_STATE_ACTIVE"}}`))
		default:
			t.Errorf("unexpected IAM route %s", r.URL.Path)
			http.Error(w, "unexpected", 500)
		}
	}))
	defer iam.Close()
	grants := &titleGrants{}
	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	deps.organizationResolver = workbenchcontext.NewResolver(grants, "project", "v1", nil)
	factories := currentApplicationFactories{
		buildWorkbench: func(*config.Config, *logrus.Logger) (workbenchContextBuildResult, error) {
			return workbenchContextBuildResult{module: currentApplicationTestModule{name: "workbench", routes: currentWorkbenchApplicationRoutes[:4]}, authDependencies: &deps}, nil
		},
		buildSourceAccount: func(_ *gorm.DB, a *authz.ListingKitAuthorizer) (modulecontract.Module, error) {
			return currentApplicationTestModule{name: "source", routes: currentWorkbenchApplicationRoutes[5:]}, nil
		},
		buildCommercial: func(*gorm.DB, *gorm.DB, *authz.ListingKitAuthorizer) (modulecontract.Module, error) {
			return currentApplicationTestModule{name: "commercial", routes: currentWorkbenchApplicationRoutes[4:5]}, nil
		},
	}
	cfg := currentApplicationTestConfig()
	cfg.ListingKit.Zitadel.TenantDirectoryToken = "fixture"
	cfg.ListingKit.Zitadel.AuthorizationAPIURL = iam.URL
	cfg.ListingKit.Zitadel.IssuerURL = iam.URL
	server, err := buildCurrentApplication(ctx, &gorm.DB{}, cfg, logrus.New(), factories, WithCommercialOwnerDatabase(open("commercial", "commercial_owner_runtime")), WithProductAcquisition(product), WithProductCollections(), WithProjectCenter(open("ai_projects", ps.RuntimeRole)), WithDataServices(DataServicesDependencies{ProductDB: data}), WithMarketResearch(researchDB))
	require.NoError(t, err)
	api := httptest.NewServer(server.Handler)
	defer api.Close()
	access := &sheinResearchAccess{scope: collection.Scope{ActorID: id.UserID, OrganizationID: id.TenantID, MemberID: id.EffectiveMemberID}}
	policy, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	repo, err := cs.NewRepository(ctx, product, func(tx *gorm.DB) (cs.OwnPublisher, error) { return productsourcing.NewOwnProductWriter(tx, access) })
	require.NoError(t, err)
	reader, err := productsourcing.NewPublishedAcquisitionReader(ctx, product, &fixture1688Roles{}, policy)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(product, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	collections, err := collection.NewService(repo, access, reader)
	require.NoError(t, err)
	collections.WithSnapshots(snapshots)
	call := func(path, body string, want int) string {
		method, key := "GET", ""
		if body != "" {
			method = "POST"
			key = uuid.NewString()
		}
		code, raw, err := acquisitionHTTPRequest(api, method, path, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, want, code, path+" "+string(raw))
		return string(raw)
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
	second, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Second synthetic own product"}})
	require.NoError(t, err)
	other, err := collections.ReadItem(actor, second.ItemID)
	require.NoError(t, err)
	comparison := selectionInput{ContextID: uuid.NewString()}
	for _, item := range []collection.Item{original.Item, other.Item} {
		comparison.Candidates = append(comparison.Candidates, selectionChoice{ItemID: item.ID, ExpectedRevision: fmt.Sprint(item.Revision), OriginalPublicationID: item.Source.PublicationID, OriginalVersion: fmt.Sprint(item.Source.Version)})
	}
	input, err := json.Marshal(comparison)
	require.NoError(t, err)
	facts := call(productSelectionBase+"/inspect", string(input), 200)
	require.Contains(t, facts, original.Item.ID)
	require.Contains(t, facts, other.Item.ID)
	// A collection item claiming Amazon data without a saved job cannot be linked.
	reject(publishComparisonFixture(t, actor, product, access.scope, access, repo), 400)
	key, err := json.Marshal(dataservice.KeyInput{Name: "fixture", ExpiresAt: time.Now().Add(time.Hour).UTC(), DailyRows: 5, MonthlyCostFen: 100, Permissions: []string{dataservice.PermissionResult}})
	require.NoError(t, err)
	call(dh.ConsoleBase+"/keys", string(key), 200)
	call(dh.ConsoleBase+"/custom", `{"name":"fixture","query":{"site":"jp","mode":"keyword","keyword":"bottle","limit":20},"purpose":"comparison","format":"csv"}`, 200)
	ref := `{"configurationSnapshotRef":{"Kind":"agent-configuration-v1","ID":"` + uuid.NewString() + `","Digest":"` + strings.Repeat("a", 64) + `"}}`
	call(path+"/analysis/runs", ref, 503)
	call(productSelectionBase+"/contexts/"+uuid.NewString()+"/runs", ref, 503)
	wrongMember.Store(true)
	call(dh.ConsoleBase+"/keys", "", 403)
	wrongMember.Store(false)
	inactive.Store(true)
	call(dh.ConsoleBase+"/custom", "", 403)
	inactive.Store(false)
	for _, c := range []struct {
		actor, org string
		want       int
	}{{"bad", "B", 401}, {"admin", "A", 404}, {"admin2", "B", 404}} {
		code, _, err := acquisitionHTTPRequest(api, "GET", path, c.actor, c.org, "", "")
		require.NoError(t, err)
		require.Equal(t, c.want, code)
	}
	grants.revoked.Store(true)
	call(productSelectionBase+"/inspect", string(input), 403)
	call(path, "", 403)
	call(ph.Base+"/"+receipt.ID, "", 403)
	call(dh.ConsoleBase+"/keys", "", 403)
	call(dh.ConsoleBase+"/custom", "", 403)
	for _, table := range []string{"saas_organization_resource_reservations", "saas_organization_resource_events", "saas_organization_resource_operations"} {
		var n int64
		require.NoError(t, commercial.Table(table).Count(&n).Error)
		require.Zero(t, n)
	}
	for _, table := range []string{"data_service_credentials", "data_service_custom_requests"} {
		var n int64
		require.NoError(t, owner.Table(table).Count(&n).Error)
		require.EqualValues(t, 1, n)
	}
	for _, table := range []string{"data_acquisition_jobs", "data_service_quota", "research_commands"} {
		var count int64
		require.NoError(t, owner.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
}
