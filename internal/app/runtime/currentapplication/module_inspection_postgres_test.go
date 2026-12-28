//go:build integration

package currentapplication

import (
	"context"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	projectstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	datastore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	jobstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Only the disposable fixture owner installs or changes grants. Inspection
// always connects through the application's read-only, role-specific pools.
func TestResearchInspectionPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("product"), tcpostgres.WithUsername("fixture_owner"), tcpostgres.WithPassword("fixture-only"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	owner := func(name string) *gorm.DB {
		t.Helper()
		u.Path = "/" + name
		db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	db := owner("product")
	require.NoError(t, db.Exec("CREATE DATABASE projects").Error)
	require.NoError(t, db.Exec(`CREATE ROLE ai_projects_runtime LOGIN PASSWORD 'fixture-only';
		CREATE ROLE source_acquisition_runtime LOGIN PASSWORD 'fixture-only';
		CREATE ROLE data_services_runtime LOGIN PASSWORD 'fixture-only';
		CREATE ROLE product_research_runtime LOGIN PASSWORD 'fixture-only'`).Error)
	projects := owner("projects")
	require.NoError(t, projectstore.InstallSchema(projects))
	require.NoError(t, projectstore.GrantRuntime(projects))
	for _, install := range []func(*gorm.DB) error{productsourcing.InstallAcquisitionSchema, collectionstore.InstallSchema, datastore.InstallSchema, jobstore.InstallSchema, datastore.InstallCustomSchema, researchstore.InstallSchema} {
		require.NoError(t, install(db))
	}
	require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, db, acquisitionstore.RuntimeCapabilities{Collections: true}))
	require.NoError(t, acquisitionstore.GrantDataServicesRuntimePermissions(ctx, db))
	require.NoError(t, db.Exec("GRANT CONNECT ON DATABASE product TO product_research_runtime").Error)
	require.NoError(t, researchstore.GrantRuntime(db))

	pool := func(name, role string) DatabaseConfig {
		return DatabaseConfig{Host: "127.0.0.1", Port: port, Database: name, User: role, Password: "fixture-only", MaxConnections: 1}
	}
	product := pool("product", acquisitionstore.RuntimeRole)
	cfg := &Config{
		ProductCollections: true, ProductAcquisitionDatabase: &product,
		ProjectCenter:  &ProjectCenterConfig{Database: pool("projects", projectstore.RuntimeRole)},
		MarketResearch: &ResearchConfig{Database: pool("product", researchstore.RuntimeRole)},
		DataServices:   &DataServicesConfig{Database: pool("product", acquisitionstore.DataServicesRuntimeRole)},
	}
	opens := map[string]int{}
	rows := InspectModules(ctx, cfg, func(ctx context.Context, c DatabaseConfig) (*gorm.DB, func(), error) {
		opens[c.User]++
		db, closePool, err := openReadOnlyInspectionPool(ctx, c)
		require.NoError(t, err)
		var readOnly bool
		require.NoError(t, db.Raw("SELECT current_setting('transaction_read_only')::boolean").Scan(&readOnly).Error)
		require.True(t, readOnly)
		return db, closePool, nil
	})
	for _, id := range []string{"projectCenter", "productCollections", "dataServices", "marketResearch"} {
		m := inspectedModule(t, rows, id)
		require.Equal(t, "verified", m.Installed, id)
		require.True(t, m.Ready, id)
	}
	require.Equal(t, map[string]int{projectstore.RuntimeRole: 1, acquisitionstore.RuntimeRole: 1, acquisitionstore.DataServicesRuntimeRole: 1, researchstore.RuntimeRole: 1}, opens)
	for _, id := range []string{"acquisitionPlans", "supplyCompletionDrafts"} {
		m := inspectedModule(t, rows, id)
		require.Equal(t, "passed", m.CheckStatus)
		require.Equal(t, "unverified", m.Installed)
		require.False(t, m.Ready)
	}
	inspect := func() ModuleInspection { return inspectedModule(t, InspectModules(ctx, cfg, nil), "marketResearch") }
	cfg.MarketResearch.Database.User = product.User
	require.Equal(t, "rejected", inspect().CheckStatus)
	cfg.MarketResearch.Database.User = researchstore.RuntimeRole
	cfg.MarketResearch.SupplierReview = true
	missing := inspect()
	require.False(t, missing.Ready)
	require.Contains(t, missing.Note, "货源")
	require.NoError(t, researchstore.InstallSupplierReviewSchema(db))
	require.True(t, inspect().Ready)
	require.NoError(t, db.Exec("REVOKE INSERT ON data_service_commands FROM data_services_runtime").Error)
	missing = inspect()
	require.False(t, missing.Ready)
	require.Contains(t, missing.Note, inspectedModule(t, rows, "dataServices").Label)
	require.NoError(t, db.Exec("GRANT INSERT ON data_service_commands TO data_services_runtime").Error)
	require.NoError(t, db.Exec("REVOKE INSERT ON research_commands FROM product_research_runtime").Error)
	require.Equal(t, "rejected", inspect().CheckStatus)
	require.NoError(t, db.Exec("GRANT INSERT ON research_commands TO product_research_runtime").Error)
	require.True(t, inspect().Ready)
	require.NoError(t, db.Exec("GRANT DELETE ON research_commands TO product_research_runtime").Error)
	require.Equal(t, "rejected", inspect().CheckStatus)
	require.NoError(t, db.Exec("REVOKE DELETE ON research_commands FROM product_research_runtime").Error)
	require.True(t, inspect().Ready)
	require.NoError(t, db.Exec("ALTER TABLE research_commands RENAME TO unavailable_commands").Error)
	require.Equal(t, "rejected", inspect().CheckStatus)
}
