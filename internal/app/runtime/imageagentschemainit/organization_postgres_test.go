package imageagentschemainit

import (
	"context"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"

	"github.com/google/uuid"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	assetpersistence "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var trialDBNamePattern = regexp.MustCompile(`(?:^|\s)dbname=([^\s]+)`)

func TestOrganizationImageAgentInitCreatesOnlyCurrentOwnerTablesPostgres(t *testing.T) {
	dsn := os.Getenv("ISSUE487_TEST_DSN")
	owned := false
	if dsn == "" && (os.Getenv("CI") != "" || os.Getenv("ISSUE1089_OWNED_POSTGRES") != "") {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		c, e := tcpostgres.Run(ctx, "postgres:17-alpine", tcpostgres.WithDatabase("issue1089_image"), tcpostgres.WithUsername("issue1089_owner"), tcpostgres.WithPassword("synthetic-image"), tcpostgres.BasicWaitStrategies())
		require.NoError(t, e)
		t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
		port, e := c.MappedPort(ctx, "5432/tcp")
		require.NoError(t, e)
		dsn = "host=127.0.0.1 port=" + port.Port() + " user=issue1089_owner password=synthetic-image dbname=issue1089_image sslmode=disable"
		owned = true
	}
	if !owned && (dsn == "" || os.Getenv("ISSUE487_EXCLUSIVE_POSTGRES") != "ISOLATED_TRIAL_ONLY") {
		t.Skip("requires an explicitly exclusive issue 487 PostgreSQL cluster")
	}
	match := trialDBNamePattern.FindStringSubmatch(dsn)
	if len(match) != 2 || match[1] == "postgres" || match[1] == "template0" || match[1] == "template1" {
		t.Fatal("test DSN must name an explicit non-system database")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	adminPool, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminPool.Close() })
	name := "issue487_orginit_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:16]
	require.NoError(t, admin.Exec(`CREATE DATABASE "`+name+`"`).Error)
	trialDSN := strings.Replace(dsn, "dbname="+match[1], "dbname="+name, 1)
	var trialPool *gorm.DB
	t.Cleanup(func() {
		if trialPool != nil {
			pool, poolErr := trialPool.DB()
			if poolErr == nil {
				_ = pool.Close()
			}
		}
		if dropErr := admin.Exec(`DROP DATABASE "` + name + `"`).Error; dropErr != nil {
			t.Errorf("drop exact temporary database %s: %v", name, dropErr)
		}
	})
	trialPool, err = gorm.Open(postgres.Open(trialDSN), &gorm.Config{})
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, aistore.AutoMigrateInvocationLedger(trialPool))
	require.NoError(t, trialPool.Exec("ALTER TABLE ai_invocations DROP COLUMN billing_mode").Error)
	require.NoError(t, trialPool.Exec(`INSERT INTO ai_invocations(invocation_id,tenant_id,outcome) VALUES('retained-receipt','retained-org','unknown')`).Error)
	require.Error(t, migrateEmptyOrganizationImageAgent(ctx, trialPool), "the original empty initializer must stay strict")
	require.NoError(t, trialPool.Exec("CREATE TABLE unrelated(id text)").Error)
	require.Error(t, prepareLedgerOnlyOrganizationImageAgent(ctx, trialPool))
	require.False(t, trialPool.Migrator().HasTable("image_agent_v2_runs"))
	require.NoError(t, trialPool.Exec("DROP TABLE unrelated").Error)
	require.NoError(t, trialPool.Exec("ALTER TABLE ai_invocations RENAME COLUMN invocation_id TO wrong_id").Error)
	require.Error(t, prepareLedgerOnlyOrganizationImageAgent(ctx, trialPool))
	require.False(t, trialPool.Migrator().HasTable("image_agent_v2_runs"))
	require.NoError(t, trialPool.Exec("ALTER TABLE ai_invocations RENAME COLUMN wrong_id TO invocation_id").Error)
	require.NoError(t, prepareLedgerOnlyOrganizationImageAgent(ctx, trialPool))
	var retained string
	require.NoError(t, trialPool.Raw(`SELECT outcome FROM ai_invocations WHERE invocation_id='retained-receipt' AND tenant_id='retained-org'`).Scan(&retained).Error)
	require.Equal(t, "unknown", retained)
	require.False(t, trialPool.Migrator().HasColumn("ai_invocations", "billing_mode"))
	require.Error(t, prepareLedgerOnlyOrganizationImageAgent(ctx, trialPool), "mixed or installed databases require verification, not another initialization")
	var names []string
	require.NoError(t, trialPool.Raw(`SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename`).Scan(&names).Error)
	want := []string{
		"ai_invocations",
		"image_agent_v2_asset_catalog", "image_agent_v2_asset_catalog_manifests", "image_agent_v2_attempts", "image_agent_v2_events", "image_agent_v2_plans", "image_agent_v2_projection_commits", "image_agent_v2_projection_snapshots", "image_agent_v2_runs", "image_agent_v2_slots", "image_agent_v3_slot_external_effects",
		"product_approval_receipts", "product_approved_assets", "product_approved_inventory_heads", "product_approved_inventory_version_heads",
	}
	require.False(t, trialPool.Migrator().HasTable("image_agent_v2_slot_external_effects"))
	require.False(t, trialPool.Migrator().HasTable("ai_client_credentials"))
	require.False(t, trialPool.Migrator().HasTable("ai_channel_connections"))
	slices.Sort(want)
	require.Equal(t, want, names)
	var indexes []string
	require.NoError(t, trialPool.Raw(`SELECT indexname FROM pg_indexes WHERE schemaname='public' AND indexname IN ('image_agent_org_run_identity','image_agent_org_idempotency') ORDER BY indexname`).Scan(&indexes).Error)
	require.Equal(t, []string{"image_agent_org_idempotency", "image_agent_org_run_identity"}, indexes)
	require.Error(t, migrateEmptyOrganizationImageAgent(ctx, trialPool), "nonempty owner database must not be reinitialized")
	pool, err := trialPool.DB()
	require.NoError(t, err)
	require.NoError(t, pool.Close())
	trialPool, err = gorm.Open(postgres.Open(trialDSN), &gorm.Config{})
	require.NoError(t, err)
	var after []string
	require.NoError(t, trialPool.Raw(`SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename`).Scan(&after).Error)
	require.Equal(t, names, after, "restart must read the same owner tables without migration")
}

func TestPrepareAssetOnlyOrganizationImageAgentPostgres(t *testing.T) {
	dsn := os.Getenv("ISSUE487_TEST_DSN")
	owned := false
	if dsn == "" && (os.Getenv("CI") != "" || os.Getenv("ISSUE1089_OWNED_POSTGRES") != "") {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		c, err := tcpostgres.Run(ctx, "postgres:17-alpine", tcpostgres.WithDatabase("issue1089_asset"), tcpostgres.WithUsername("issue1089_owner"), tcpostgres.WithPassword("synthetic-owner"), tcpostgres.BasicWaitStrategies())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
		port, err := c.MappedPort(ctx, "5432/tcp")
		require.NoError(t, err)
		dsn = "host=127.0.0.1 port=" + port.Port() + " user=issue1089_owner password=synthetic-owner dbname=issue1089_asset sslmode=disable"
		owned = true
	}
	match := trialDBNamePattern.FindStringSubmatch(dsn)
	if !owned && (dsn == "" || os.Getenv("ISSUE487_EXCLUSIVE_POSTGRES") != "ISOLATED_TRIAL_ONLY") {
		t.Skip("requires an explicitly exclusive issue 487 PostgreSQL cluster")
	}
	if len(match) != 2 || match[1] == "postgres" || match[1] == "template0" || match[1] == "template1" {
		t.Fatal("test DSN must name an explicit non-system database")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	adminPool, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminPool.Close() })
	assetOwnerRole := "issue1639_owner_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
	require.NoError(t, admin.Exec(`CREATE ROLE "`+assetOwnerRole+`" LOGIN PASSWORD 'synthetic-asset-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)

	var roleCount int64
	require.NoError(t, admin.Raw(`SELECT count(*) FROM pg_roles WHERE rolname IN ('image_agent_runtime','supply_asset_runtime')`).Scan(&roleCount).Error)
	require.Zero(t, roleCount, "the owned test cluster must start without test runtime roles")
	require.NoError(t, admin.Exec(`CREATE ROLE image_agent_runtime LOGIN PASSWORD 'synthetic-image-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)
	require.NoError(t, admin.Exec(`CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'synthetic-asset-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`).Error)

	newDatabase := func(label string) (*gorm.DB, string) {
		name := "issue1639_asset_only_" + label + "_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:10]
		require.NoError(t, admin.Exec(`CREATE DATABASE "`+name+`"`).Error)
		trialDSN := strings.Replace(dsn, "dbname="+match[1], "dbname="+name, 1)
		trialDSN = strings.Replace(trialDSN, "user=issue1089_owner", "user="+assetOwnerRole, 1)
		trialDSN = strings.Replace(trialDSN, "password=synthetic-owner", "password=synthetic-asset-owner", 1)
		require.NoError(t, admin.Exec(`ALTER DATABASE "`+name+`" OWNER TO "`+assetOwnerRole+`"`).Error)
		pool, openErr := gorm.Open(postgres.Open(trialDSN), &gorm.Config{})
		require.NoError(t, openErr)
		t.Cleanup(func() {
			if sqlPool, poolErr := pool.DB(); poolErr == nil {
				_ = sqlPool.Close()
			}
			if dropErr := admin.Exec(`DROP DATABASE "` + name + `" WITH (FORCE)`).Error; dropErr != nil {
				t.Errorf("drop exact test database %s: %v", name, dropErr)
			}
		})
		return pool, trialDSN
	}

	ctx := context.Background()
	assetDB, assetDSN := newDatabase("valid")
	require.NoError(t, assetpersistence.AutoMigrate(assetDB))
	require.NoError(t, assetpersistence.GrantSourceRuntimePermissions(ctx, assetDB))
	require.NoError(t, assetDB.Exec(`INSERT INTO product_approved_assets (tenant_id,run_id,plan_revision,slot_id,attempt,action_id,asset_id,origin_kind,origin_identity,product_key,target_platform,source_snapshot_version,payload_json) VALUES ('org-1639','run-1',1,'main',1,'action-1','asset-1','image_set','origin-1','product-1','product',1,'{"id":"keep-me"}')`).Error)

	require.NoError(t, prepareAssetOnlyOrganizationImageAgent(ctx, assetDB))
	var retained string
	require.NoError(t, assetDB.Raw(`SELECT payload_json::text FROM product_approved_assets WHERE tenant_id='org-1639' AND asset_id='asset-1'`).Scan(&retained).Error)
	require.Contains(t, retained, "keep-me")
	var runtimeTables int64
	require.NoError(t, assetDB.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename LIKE 'image_agent_v%'`).Scan(&runtimeTables).Error)
	require.Greater(t, runtimeTables, int64(0))
	require.Error(t, prepareAssetOnlyOrganizationImageAgent(ctx, assetDB), "a second invocation must reject the now mixed owner instead of repairing it")

	require.NoError(t, admin.Exec("CREATE ROLE account_audit_image_reader LOGIN PASSWORD 'synthetic-audit'").Error)
	require.NoError(t, assetDB.Exec("GRANT SELECT (asset_id) ON public.product_approved_assets TO account_audit_image_reader").Error)
	require.Error(t, grantImageAuditReader(ctx, assetDB))
	var allowed bool
	require.NoError(t, assetDB.Raw("SELECT has_database_privilege('account_audit_image_reader',current_database(),'CONNECT')").Scan(&allowed).Error)
	require.False(t, allowed)
	require.NoError(t, assetDB.Exec("REVOKE SELECT (asset_id) ON public.product_approved_assets FROM account_audit_image_reader").Error)
	require.NoError(t, grantImageAuditReader(ctx, assetDB))
	require.NoError(t, grantImageAuditReader(ctx, assetDB))
	auditDSN := strings.Replace(strings.Replace(assetDSN, "user="+assetOwnerRole, "user=account_audit_image_reader", 1), "password=synthetic-asset-owner", "password=synthetic-audit", 1)
	audit, err := gorm.Open(postgres.Open(auditDSN), &gorm.Config{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = closeDB(audit) })
	require.NoError(t, audit.Exec("SELECT 1 FROM public.ai_invocations LIMIT 1").Error)
	require.Error(t, audit.Exec("SELECT 1 FROM public.product_approved_assets LIMIT 1").Error)
	require.Error(t, audit.Exec("DELETE FROM public.ai_invocations WHERE FALSE").Error)
	require.NoError(t, assetDB.Exec("GRANT UPDATE ON public.ai_invocations TO PUBLIC").Error)
	require.Error(t, grantImageAuditReader(ctx, assetDB))
	require.NoError(t, assetDB.Exec("REVOKE UPDATE ON public.ai_invocations FROM PUBLIC").Error)
	imageRuntimeDSN := strings.Replace(assetDSN, "user="+assetOwnerRole, "user=image_agent_runtime", 1)
	imageRuntimeDSN = strings.Replace(imageRuntimeDSN, "password=synthetic-asset-owner", "password=synthetic-image-runtime", 1)
	imageRuntimeDB, err := gorm.Open(postgres.Open(imageRuntimeDSN), &gorm.Config{})
	require.NoError(t, err)
	imageRuntimePool, err := imageRuntimeDB.DB()
	require.NoError(t, err)
	imageRuntimePool.SetMaxOpenConns(2)
	require.NoError(t, imagestore.VerifyOrganizationRuntimePermissions(ctx, imageRuntimeDB))
	t.Cleanup(func() { _ = imageRuntimePool.Close() })

	assetRuntimeDSN := strings.Replace(assetDSN, "user="+assetOwnerRole, "user=supply_asset_runtime", 1)
	assetRuntimeDSN = strings.Replace(assetRuntimeDSN, "password=synthetic-asset-owner", "password=synthetic-asset-runtime", 1)
	assetRuntimeDB, err := gorm.Open(postgres.Open(assetRuntimeDSN), &gorm.Config{})
	require.NoError(t, err)
	assetRuntimePool, err := assetRuntimeDB.DB()
	require.NoError(t, err)
	assetRuntimePool.SetMaxOpenConns(2)
	require.NoError(t, assetpersistence.VerifySourceRuntimePermissions(ctx, assetRuntimeDB), "Image Agent setup must preserve the existing Asset runtime contract")
	t.Cleanup(func() { _ = assetRuntimePool.Close() })

	pregrantedDB, _ := newDatabase("pregranted")
	require.NoError(t, assetpersistence.AutoMigrate(pregrantedDB))
	require.NoError(t, pregrantedDB.Exec(`GRANT SELECT ON public.product_approved_assets TO image_agent_runtime`).Error)
	require.Error(t, prepareAssetOnlyOrganizationImageAgent(ctx, pregrantedDB), "unexpected pre-existing Image Agent grants must block before the grant helper can revoke them")
	require.False(t, pregrantedDB.Migrator().HasTable("image_agent_v2_runs"))
	var stillGranted bool
	require.NoError(t, pregrantedDB.Raw(`SELECT has_table_privilege('image_agent_runtime','public.product_approved_assets','SELECT')`).Scan(&stillGranted).Error)
	require.True(t, stillGranted, "rejected preparation must leave existing Image Agent grants untouched")

	unknownDB, _ := newDatabase("unknown")
	require.NoError(t, assetpersistence.AutoMigrate(unknownDB))
	require.NoError(t, unknownDB.Exec(`CREATE TABLE unrelated_test_fact (id text primary key)`).Error)
	require.Error(t, prepareAssetOnlyOrganizationImageAgent(ctx, unknownDB))
	require.False(t, unknownDB.Migrator().HasTable("image_agent_v2_runs"), "unknown schema must be rejected before Image Agent tables are created")

	partialDB, _ := newDatabase("partial")
	require.NoError(t, assetpersistence.AutoMigrate(partialDB))
	require.NoError(t, partialDB.Exec(`CREATE TABLE image_agent_v2_runs (run_id text primary key)`).Error)
	require.Error(t, prepareAssetOnlyOrganizationImageAgent(ctx, partialDB))
	require.False(t, partialDB.Migrator().HasTable("ai_invocations"), "partial Image Agent schema must be rejected before the invocation ledger is created")
}
