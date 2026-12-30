package productsourcing

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type listingFeatureFixture struct {
	owner, runtime *gorm.DB
	manifest       string
	database       string
	baseTables     []string
}

func TestSupplyFeaturePreservesNonemptyProductAndRejectsDrift(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:17.2-alpine", tcpostgres.WithDatabase("installer_tests"), tcpostgres.WithUsername("test_admin"), tcpostgres.WithPassword("isolated-admin"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	admin := openSupplyFeatureTestDB(t, dsn)
	require.NoError(t, admin.Exec(`CREATE ROLE acquisition_owner LOGIN PASSWORD 'isolated-owner' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE source_acquisition_runtime LOGIN PASSWORD 'isolated-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE data_services_runtime LOGIN PASSWORD 'isolated-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE product_research_runtime LOGIN PASSWORD 'isolated-runtime' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
CREATE ROLE retained_reader NOLOGIN`).Error)
	newFixture := func(t *testing.T, options ...func(*acquisitionInitManifest)) listingFeatureFixture {
		t.Helper()
		name := "supply_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		require.NoError(t, admin.Exec("CREATE DATABASE "+name+" OWNER acquisition_owner").Error)
		parsed, err := url.Parse(dsn)
		require.NoError(t, err)
		parsed.Path, parsed.User = "/"+name, url.UserPassword("acquisition_owner", "isolated-owner")
		owner := openSupplyFeatureTestDB(t, parsed.String())
		port, err := strconv.Atoi(parsed.Port())
		require.NoError(t, err)
		manifest := acquisitionInitManifest{SchemaVersion: 1, Collections: true, CompletionDrafts: true}
		for _, option := range options {
			option(&manifest)
		}
		manifest.Database.Host, manifest.Database.Port = "127.0.0.1", port
		manifest.Database.User, manifest.Database.Password, manifest.Database.Database = "acquisition_owner", "isolated-owner", name
		path := filepath.Join(t.TempDir(), "owner.json")
		writeSupplyFeatureManifest(t, path, manifest)
		require.NoError(t, InitializeAcquisitionDatabase(ctx, path, name))
		seedSupplyFeatureRows(t, owner)
		require.NoError(t, owner.Exec("GRANT SELECT ON product_collection_items TO retained_reader").Error)
		var tables []string
		require.NoError(t, owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
		if len(options) == 0 {
			require.Len(t, tables, 14)
		}
		manifest.SupplyChain = true
		writeSupplyFeatureManifest(t, path, manifest)
		parsed.User = url.UserPassword(acquisitionstore.RuntimeRole, "isolated-runtime")
		return listingFeatureFixture{owner: owner, runtime: openSupplyFeatureTestDB(t, parsed.String()), manifest: path, database: name, baseTables: tables}
	}

	t.Run("Walmart draft mode reuses existing Listing owner only", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database))
		var manifest acquisitionInitManifest
		raw, err := os.ReadFile(f.manifest)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &manifest))
		require.Error(t, EnableListing(ctx, f.manifest, f.database, false, true), "explicit opt-in in the owner manifest")
		require.Error(t, EnableListing(ctx, f.manifest, f.database, true, true), "only one maintenance mode is allowed")
		manifest.WalmartReuseDrafts = true
		writeSupplyFeatureManifest(t, f.manifest, manifest)
		const table = "public.listing_target_copy_draft_revisions"
		caps := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true}
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, caps))
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		require.Error(t, EnableListing(ctx, f.manifest, "wrong_database", false, true))
		require.Error(t, EnableListing(ctx, f.manifest, f.database), "plain Supply installation must not silently opt in")
		require.Error(t, f.runtime.Exec("SELECT id FROM "+table+" LIMIT 0").Error)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database, false, true))
		require.NoError(t, EnableListing(ctx, f.manifest, f.database, false, true), "owner operation is idempotent")
		caps.WalmartReuseDrafts = true
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, caps))
		require.NoError(t, f.runtime.Exec("SELECT id FROM "+table+" LIMIT 0").Error)
		require.Error(t, f.runtime.Exec("UPDATE "+table+" SET revision=1 WHERE false").Error)
		require.Error(t, f.runtime.Exec("DELETE FROM "+table+" WHERE false").Error)
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})

	t.Run("Shopify channel trial initializes the restricted serving role", func(t *testing.T) {
		f := newFixture(t, func(m *acquisitionInitManifest) { m.SupplyChain = true; m.ShopifyChannelTrial = true })
		caps := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true, ShopifyChannelTrial: true}
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, caps))
		const dispatches = "public.listing_shopify_dispatches"
		require.Error(t, f.runtime.Exec("UPDATE "+dispatches+" SET epoch=2").Error)
		require.Error(t, f.runtime.Exec("DELETE FROM "+dispatches).Error)
		require.NoError(t, f.runtime.Exec("UPDATE "+dispatches+" SET response_observed=true WHERE false").Error)
		require.Error(t, f.runtime.Exec("UPDATE public.listing_shopify_frozen_generations SET sealed_locally=true").Error)
		require.Error(t, InitializeAcquisitionDatabase(ctx, f.manifest, f.database), "the isolated capability cannot be added by rerunning a fresh initializer")
	})

	for _, tc := range []struct {
		name      string
		configure func(*acquisitionInitManifest)
	}{
		{"plans", func(m *acquisitionInitManifest) { m.AcquisitionPlans = true }},
		{"market", func(m *acquisitionInitManifest) { m.SupplyMarket = true }},
		{"image read", func(m *acquisitionInitManifest) { m.ImageSets = true }},
		{"combined", func(m *acquisitionInitManifest) {
			m.AcquisitionPlans = true
			m.SupplyMarket = true
			m.ImageSets = true
			m.DataServices = true
			m.SupplierReview = true
		}},
	} {
		t.Run("declared installed capabilities/"+tc.name, func(t *testing.T) {
			f := newFixture(t, tc.configure)
			if tc.name == "combined" {
				require.NoError(t, f.owner.Exec(`INSERT INTO product_acquisition_rule_templates VALUES ('org','actor','member','aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',1,false,'{"synthetic":true}',repeat('a',64));
INSERT INTO supply_market_records VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','org','actor','member','selected','DRAFT',1,'{"synthetic":true}',now());`).Error)
			}
			before := listingFeatureSnapshot(t, f.owner, f.baseTables)
			var m acquisitionInitManifest
			raw, err := os.ReadFile(f.manifest)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &m))
			caps := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, AcquisitionPlans: m.AcquisitionPlans, SupplyMarket: m.SupplyMarket, ImageSets: m.ImageSets}
			require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, caps))
			var wg sync.WaitGroup
			errs := make(chan error, 2)
			for range 2 {
				wg.Add(1)
				go func() { defer wg.Done(); errs <- EnableListing(ctx, f.manifest, f.database) }()
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables), "all saved synthetic facts and original ACLs must survive")
			caps.SupplyChain = true
			require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, caps))
			if m.DataServices {
				require.NoError(t, acquisitionstore.VerifyDataServicesOwnerPermissions(ctx, f.owner, false))
			}
			if m.SupplierReview {
				parsed, err := url.Parse(dsn)
				require.NoError(t, err)
				parsed.Path = "/" + f.database
				parsed.User = url.UserPassword(researchstore.RuntimeRole, "isolated-runtime")
				require.NoError(t, researchstore.VerifyRuntimePermissions(ctx, openSupplyFeatureTestDB(t, parsed.String())))
			}
			var tables []string
			require.NoError(t, f.owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
			installed := listingFeatureSnapshot(t, f.owner, tables)
			require.NoError(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, installed, listingFeatureSnapshot(t, f.owner, tables), "reentry is read-only verification")
		})
	}

	t.Run("fresh combined Listing and market share one Review installation", func(t *testing.T) {
		f := newFixture(t, func(m *acquisitionInitManifest) {
			m.SupplyChain = true
			m.AcquisitionPlans = true
			m.SupplyMarket = true
			m.ImageSets = true
		})
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true, AcquisitionPlans: true, SupplyMarket: true, ImageSets: true}))
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database))
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})

	t.Run("Google plans use the current Product role with append-only access", func(t *testing.T) {
		f := newFixture(t)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database))
		config, err := readAcquisitionInitManifest(f.manifest, f.database, os.ErrInvalid)
		require.NoError(t, err)
		config.GoogleMerchant = true
		writeSupplyFeatureManifest(t, f.manifest, config)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database))
		require.NoError(t, EnableListing(ctx, f.manifest, f.database), "explicit owner replay retains the existing plans and grants")
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, acquisitionstore.RuntimeCapabilities{
			Collections: true, CompletionDrafts: true, SupplyChain: true,
		}))
		_, err = submissionstore.NewGooglePlanStore(ctx, f.runtime)
		require.NoError(t, err)
		var unsafe bool
		require.NoError(t, f.runtime.Raw("SELECT has_table_privilege(current_user, ?, 'UPDATE') OR has_table_privilege(current_user, ?, 'DELETE')",
			submissionstore.GooglePlanTable, submissionstore.GooglePlanTable).Scan(&unsafe).Error)
		require.False(t, unsafe)
	})

	t.Run("declared capabilities never install or repair retained dependencies", func(t *testing.T) {
		for _, tc := range []struct{ name, change string }{
			{"missing table", "DROP TABLE supply_market_events"},
			{"missing privilege", "REVOKE UPDATE ON product_acquisition_plans FROM source_acquisition_runtime"},
			{"schema drift", "ALTER TABLE supply_market_records DROP COLUMN revision"},
			{"wrong optional owner", "ALTER TABLE supply_market_events OWNER TO retained_reader"},
			{"missing independent capability", "DROP TABLE data_service_custom_events"},
			{"column escalation", "GRANT UPDATE(input_hash) ON product_acquisition_rule_commands TO source_acquisition_runtime"},
			{"grant option", "GRANT SELECT ON supply_market_records TO source_acquisition_runtime WITH GRANT OPTION"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newFixture(t, func(m *acquisitionInitManifest) {
					m.AcquisitionPlans = true
					m.SupplyMarket = true
					m.DataServices = true
				})
				parsed, err := url.Parse(dsn)
				require.NoError(t, err)
				parsed.Path = "/" + f.database
				inspect := openSupplyFeatureTestDB(t, parsed.String())
				require.NoError(t, inspect.Exec(tc.change).Error)
				var tables []string
				require.NoError(t, f.owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
				before := listingFeatureSnapshot(t, inspect, tables)
				require.Error(t, EnableListing(ctx, f.manifest, f.database))
				require.Equal(t, before, listingFeatureSnapshot(t, inspect, tables))
				var count int64
				require.NoError(t, f.owner.Raw("SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count).Error)
				require.EqualValues(t, len(tables), count)
			})
		}
	})

	t.Run("omitted retained capabilities are rejected", func(t *testing.T) {
		f := newFixture(t, func(m *acquisitionInitManifest) { m.AcquisitionPlans = true; m.SupplyMarket = true })
		var m acquisitionInitManifest
		raw, err := os.ReadFile(f.manifest)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &m))
		m.AcquisitionPlans = false
		m.SupplyMarket = false
		writeSupplyFeatureManifest(t, f.manifest, m)
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		require.Error(t, EnableListing(ctx, f.manifest, f.database))
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})

	t.Run("atomic concurrent install and receipt verification preserve all existing facts and grants", func(t *testing.T) {
		f := newFixture(t)
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		require.NoError(t, acquisitionstore.VerifyOwnerRuntimePermissions(ctx, f.owner, acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true}))
		require.Error(t, EnableListing(ctx, f.manifest, "wrong_database"))
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- EnableListing(ctx, f.manifest, f.database) }()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
		capabilities := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true}
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, capabilities))
		require.Error(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.owner, capabilities), "maintenance verification must not admit serving as owner")
		var tables []string
		require.NoError(t, f.owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
		require.Len(t, tables, 30)
		require.Contains(t, tables, "listing_target_split_commands")
		require.Contains(t, tables, "listing_preparation_upload_plans")
		require.Contains(t, tables, "listing_preparation_upload_plan_items")
		require.NoError(t, f.owner.Exec(`INSERT INTO product_title_operations VALUES ('org','actor','retained-command','fingerprint','retained-response')`).Error)
		installed := listingFeatureSnapshot(t, f.owner, tables)
		require.NoError(t, EnableListing(ctx, f.manifest, f.database), "lost success response can verify without re-installation")
		require.Equal(t, installed, listingFeatureSnapshot(t, f.owner, tables))
		var denied bool
		require.NoError(t, f.runtime.Raw(`SELECT NOT has_table_privilege(current_user,'product_title_operations','SELECT,INSERT,UPDATE,DELETE') AND NOT has_table_privilege(current_user,'listing_target_records','UPDATE,DELETE')`).Scan(&denied).Error)
		require.True(t, denied)
	})

	for _, alreadyReadable := range []bool{false, true} {
		name := "existing Review without Supply"
		if alreadyReadable {
			name += " with proposal read grant"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			seedSupplyFeatureReview(t, f.owner)
			if alreadyReadable {
				require.NoError(t, f.owner.Exec("GRANT SELECT ON product_title_proposals TO source_acquisition_runtime").Error)
			}
			retained := append(append([]string{}, f.baseTables...), "product_title_operations")
			before := listingFeatureSnapshot(t, f.owner, retained)
			// The only admitted Review ACL addition is the existing Supply SELECT.
			// Keep the original proposal snapshot except for that exact ACL delta.
			require.NoError(t, f.owner.Exec("GRANT SELECT ON product_title_proposals TO source_acquisition_runtime").Error)
			wantProposal := listingFeatureSnapshot(t, f.owner, []string{"product_title_proposals"})
			if !alreadyReadable {
				require.NoError(t, f.owner.Exec("REVOKE SELECT ON product_title_proposals FROM source_acquisition_runtime").Error)
			}
			require.NoError(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, before, listingFeatureSnapshot(t, f.owner, retained))
			require.Equal(t, wantProposal, listingFeatureSnapshot(t, f.owner, []string{"product_title_proposals"}))
			require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, f.runtime, acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true}))
			var tables []string
			require.NoError(t, f.owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
			require.Len(t, tables, 30)
			require.Contains(t, tables, "listing_target_split_commands")
			require.Contains(t, tables, "listing_preparation_upload_plans")
			require.Contains(t, tables, "listing_preparation_upload_plan_items")
			installed := listingFeatureSnapshot(t, f.owner, tables)
			require.NoError(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, installed, listingFeatureSnapshot(t, f.owner, tables))
		})
	}

	for _, tc := range []struct {
		name, change string
		installed    bool
	}{
		{"Review proposals alone", "DROP TABLE product_title_operations", false},
		{"Review operations alone", "DROP TABLE product_title_proposals", false},
		{"retained Review column drift", "ALTER TABLE product_title_operations ALTER COLUMN fingerprint TYPE varchar(16)", false},
		{"retained Review constraint drift", "ALTER TABLE product_title_proposals DROP CONSTRAINT ck_product_title_proposals_state_payload", false},
		{"retained Review index drift", "DROP INDEX ix_product_title_proposals_actionable_owner", false},
		{"retained Review wrong owner", "ALTER TABLE product_title_proposals OWNER TO retained_reader", false},
		{"retained Review unexpected write", "GRANT UPDATE ON product_title_proposals TO source_acquisition_runtime", false},
		{"retained Review operation read", "GRANT SELECT ON product_title_operations TO source_acquisition_runtime", false},
		{"retained Review column write", "GRANT UPDATE(payload) ON product_title_proposals TO source_acquisition_runtime", false},
		{"retained Review grant option", "GRANT SELECT ON product_title_proposals TO source_acquisition_runtime WITH GRANT OPTION", false},
		{"retained Review with partial Supply", "CREATE TABLE listing_target_records(id integer)", false},
		{"installed Supply cannot replace missing Review", "DROP TABLE product_title_operations; DROP TABLE product_title_proposals", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			seedSupplyFeatureReview(t, f.owner)
			if tc.installed {
				require.NoError(t, EnableListing(ctx, f.manifest, f.database))
			}
			parsed, err := url.Parse(dsn)
			require.NoError(t, err)
			parsed.Path = "/" + f.database
			// The fixture administrator can model a foreign owner without
			// granting the maintenance role membership or adoption rights.
			inspect := openSupplyFeatureTestDB(t, parsed.String())
			require.NoError(t, inspect.Exec(tc.change).Error)
			var tables []string
			require.NoError(t, inspect.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
			before := listingFeatureSnapshot(t, inspect, tables)
			require.Error(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, before, listingFeatureSnapshot(t, inspect, tables))
			var count int64
			require.NoError(t, f.owner.Raw("SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count).Error)
			require.Len(t, tables, int(count), "refusal must not leave new tables")
		})
	}

	for _, tc := range []struct {
		name, change string
		installed    bool
	}{
		{"partial installation", "CREATE TABLE product_title_operations(id integer)", false},
		{"missing old grant", "REVOKE INSERT ON listing_completion_draft_records FROM source_acquisition_runtime", false},
		{"old column drift", "ALTER TABLE listing_preparations RENAME COLUMN revision TO drifted", false},
		{"old index missing", "DROP INDEX preparation_source_page", false},
		{"old grant option", "GRANT SELECT ON product_collection_items TO source_acquisition_runtime WITH GRANT OPTION", false},
		{"old column grant option", "GRANT SELECT(publication_id) ON product_collection_items TO source_acquisition_runtime WITH GRANT OPTION", false},
		{"unexpected sequence privilege", "CREATE SEQUENCE retained_sequence; GRANT USAGE ON retained_sequence TO source_acquisition_runtime", false},
		{"Review column drift", "ALTER TABLE product_title_operations ALTER COLUMN fingerprint TYPE varchar(8)", true},
		{"Review constraint drift", "ALTER TABLE product_title_proposals DROP CONSTRAINT ck_product_title_proposals_state_payload", true},
		{"Review index missing", "DROP INDEX ix_product_title_proposals_actionable_owner", true},
		{"only previous eleven tables", "DROP TABLE listing_walmart_feed_observations; DROP TABLE listing_walmart_sku_bindings", true},
		{"Walmart constraint drift", "ALTER TABLE listing_walmart_sku_bindings DROP CONSTRAINT listing_walmart_sku_bindings_market_check", true},
		{"Walmart observation mutation", "GRANT UPDATE ON listing_walmart_feed_observations TO source_acquisition_runtime", true},
		{"missing Walmart grant", "REVOKE INSERT ON listing_walmart_feed_observations FROM source_acquisition_runtime", true},
		{"new column grant", "GRANT UPDATE(body_json) ON listing_target_records TO source_acquisition_runtime", true},
		{"new grant option", "GRANT SELECT ON listing_target_records TO source_acquisition_runtime WITH GRANT OPTION", true},
		{"new column grant option", "GRANT SELECT(body_json) ON listing_target_records TO source_acquisition_runtime WITH GRANT OPTION", true},
		{"missing new grant", "REVOKE INSERT ON listing_target_records FROM source_acquisition_runtime", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.installed {
				require.NoError(t, EnableListing(ctx, f.manifest, f.database))
			}
			require.NoError(t, f.owner.Exec(tc.change).Error)
			var tables []string
			require.NoError(t, f.owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
			before := listingFeatureSnapshot(t, f.owner, tables)
			require.Error(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, before, listingFeatureSnapshot(t, f.owner, tables), "refusal must not repair a drift or an ACL")
			var count int64
			require.NoError(t, f.owner.Raw("SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count).Error)
			require.Len(t, tables, int(count))
		})
	}

	t.Run("feature manifest cannot invent missing capabilities or omit its required baseline", func(t *testing.T) {
		f := newFixture(t)
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		raw, err := os.ReadFile(f.manifest)
		require.NoError(t, err)
		for _, change := range []func(*acquisitionInitManifest){
			func(m *acquisitionInitManifest) { m.CompletionDrafts = false },
			func(m *acquisitionInitManifest) { m.SupplyChain = false },
			func(m *acquisitionInitManifest) { m.DataServices = true },
			func(m *acquisitionInitManifest) { m.ImageSets = true },
			func(m *acquisitionInitManifest) { m.AcquisitionPlans = true },
			func(m *acquisitionInitManifest) { m.Database.User = acquisitionstore.RuntimeRole },
		} {
			var manifest acquisitionInitManifest
			require.NoError(t, json.Unmarshal(raw, &manifest))
			change(&manifest)
			writeSupplyFeatureManifest(t, f.manifest, manifest)
			require.Error(t, EnableListing(ctx, f.manifest, f.database))
		}
		require.Error(t, EnableListing(nil, f.manifest, f.database))
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})

	t.Run("a different maintenance identity cannot adopt the existing owner", func(t *testing.T) {
		f := newFixture(t)
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		var manifest acquisitionInitManifest
		raw, err := os.ReadFile(f.manifest)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &manifest))
		manifest.Database.User, manifest.Database.Password = "test_admin", "isolated-admin"
		writeSupplyFeatureManifest(t, f.manifest, manifest)
		require.Error(t, EnableListing(ctx, f.manifest, f.database), "even a cluster administrator is not the current table owner")
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})

	for _, retainedReview := range []bool{false, true} {
		name := "late permission refusal rolls back every new table and grant"
		if retainedReview {
			name += " with retained Review"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			retained := append([]string{}, f.baseTables...)
			if retainedReview {
				seedSupplyFeatureReview(t, f.owner)
				retained = append(retained, "product_title_proposals", "product_title_operations")
			}
			require.NoError(t, f.owner.Exec("ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT UPDATE ON TABLES TO source_acquisition_runtime").Error)
			before := listingFeatureSnapshot(t, f.owner, retained)
			require.Error(t, EnableListing(ctx, f.manifest, f.database))
			require.Equal(t, before, listingFeatureSnapshot(t, f.owner, retained))
			var count int64
			require.NoError(t, f.owner.Raw("SELECT count(*) FROM pg_tables WHERE schemaname='public'").Scan(&count).Error)
			require.EqualValues(t, len(retained), count)
			require.NoError(t, f.owner.Exec("ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE UPDATE ON TABLES FROM source_acquisition_runtime").Error)
			require.NoError(t, EnableListing(ctx, f.manifest, f.database), "a rolled-back attempt can be safely retried")
		})
	}

	t.Run("cancelled lock wait has no persisted effect", func(t *testing.T) {
		f := newFixture(t)
		before := listingFeatureSnapshot(t, f.owner, f.baseTables)
		lock := f.owner.Begin()
		require.NoError(t, lock.Error)
		defer lock.Rollback()
		require.NoError(t, lock.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error)
		require.Error(t, cancelBlockedProductCall(t, ctx, lock, "advisory", func(probe context.Context) error {
			return EnableListing(probe, f.manifest, f.database)
		}))
		require.Equal(t, before, listingFeatureSnapshot(t, f.owner, f.baseTables))
	})
}

func seedSupplyFeatureReview(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, reviewstore.InstallSchema(db))
	record := review.Record{ID: "99999999-9999-4999-8999-999999999999", Org: "org", Owner: "actor", State: "pending", Revision: 1,
		Input: review.CreateInput{ProductKey: "own-product", BaseVersion: 1}, BasePublicationID: "publication", Policy: "retained-policy", Before: "original title", Title: "reviewed title"}
	payload, err := json.Marshal(record)
	require.NoError(t, err)
	response, err := json.Marshal(record.View())
	require.NoError(t, err)
	require.NoError(t, db.Exec("INSERT INTO product_title_proposals VALUES (?,?,?,?,?)", record.Org, record.ID, record.Owner, record.State, payload).Error)
	require.NoError(t, db.Exec("INSERT INTO product_title_operations VALUES (?,?,?,?,?)", record.Org, record.Owner, "retained-command", "fingerprint", response).Error)
	require.NoError(t, db.Exec(`GRANT SELECT,INSERT,UPDATE ON product_title_proposals TO retained_reader;
GRANT SELECT,INSERT ON product_title_operations TO retained_reader`).Error)
}

func openSupplyFeatureTestDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return db
}

func writeSupplyFeatureManifest(t *testing.T, path string, manifest acquisitionInitManifest) {
	t.Helper()
	raw, err := json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
}

func seedSupplyFeatureRows(t *testing.T, db *gorm.DB) {
	t.Helper()
	// Valid FK-linked retained facts; image URLs and structured zero values are
	// opaque saved content to this installer, never fetched or rewritten.
	require.NoError(t, db.Exec(`
INSERT INTO product_snapshot_versions(tenant_id,product_key,version,publication_id,payload_hash,snapshot_json) VALUES ('org','own-product',1,'publication',repeat('1',64),'{"images":["https://images.example.org/retained.png"]}');
INSERT INTO product_collection_batches VALUES ('org','actor','member','11111111-1111-4111-8111-111111111111','retained','own',1,now(),NULL);
INSERT INTO product_collection_items VALUES ('org','actor','member','22222222-2222-4222-8222-222222222222','11111111-1111-4111-8111-111111111111','own-product','publication',1,'own','own-operation',1,now(),NULL);
INSERT INTO listing_preparations VALUES ('org','actor','member','33333333-3333-4333-8333-333333333333','44444444-4444-4444-8444-444444444444',repeat('2',64),'{}','11111111-1111-4111-8111-111111111111',1,'retained preparation',1,1,now());
INSERT INTO listing_preparation_sources VALUES ('org','actor','member','55555555-5555-4555-8555-555555555555','33333333-3333-4333-8333-333333333333','22222222-2222-4222-8222-222222222222',1,'own-product','publication',1,'own','own-operation');
INSERT INTO listing_completion_draft_records VALUES ('org','actor','member','66666666-6666-4666-8666-666666666666','55555555-5555-4555-8555-555555555555','77777777-7777-4777-8777-777777777777',1,'{"version":1}','{"title":"retained","structured":{"skus":[{"price":0,"stock":0}]}}',repeat('3',64),now());
INSERT INTO listing_completion_draft_heads VALUES ('org','actor','member','55555555-5555-4555-8555-555555555555','66666666-6666-4666-8666-666666666666','77777777-7777-4777-8777-777777777777',1);
INSERT INTO listing_completion_draft_commands VALUES ('org','actor','member','88888888-8888-4888-8888-888888888888',repeat('3',64),'{}','66666666-6666-4666-8666-666666666666','55555555-5555-4555-8555-555555555555','77777777-7777-4777-8777-777777777777',1);`).Error)
}

func listingFeatureSnapshot(t *testing.T, db *gorm.DB, tables []string) map[string]string {
	t.Helper()
	result := map[string]string{}
	for _, table := range tables {
		var snapshot string
		query := `SELECT jsonb_build_object('rows',(SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)), '[]') FROM ` + table + ` t),
 'owner',pg_get_userbyid(c.relowner),'acl',c.relacl::text,
 'columns',(SELECT jsonb_agg(jsonb_build_array(a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,a.attacl::text) ORDER BY a.attnum) FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
 'constraints',(SELECT jsonb_agg(pg_get_constraintdef(k.oid) ORDER BY k.conname) FROM pg_constraint k WHERE k.conrelid=c.oid),
 'indexes',(SELECT jsonb_agg(pg_get_indexdef(i.indexrelid) ORDER BY i.indexrelid::regclass::text) FROM pg_index i WHERE i.indrelid=c.oid))::text
 FROM pg_class c WHERE c.oid=to_regclass(?)`
		require.NoError(t, db.Raw(query, "public."+table).Scan(&snapshot).Error)
		result[table] = snapshot
	}
	return result
}
