//go:build integration

package productsourcing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/gorm"
)

func TestRetainedResearchInstallation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:17.2-alpine", tcpostgres.WithDatabase("installer_tests"), tcpostgres.WithUsername("test_admin"), tcpostgres.WithPassword("fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	admin := openSupplyFeatureTestDB(t, dsn)
	for _, role := range []string{"acquisition_owner", "source_acquisition_runtime", "product_review_runtime", "product_research_runtime", "data_services_runtime"} {
		require.NoError(t, admin.Exec("CREATE ROLE "+role+" LOGIN PASSWORD 'fixture'").Error)
	}
	const name = "product_acquisition"
	require.NoError(t, admin.Exec("CREATE DATABASE product_acquisition OWNER acquisition_owner").Error)
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	open := func(role string) *gorm.DB {
		u.Path = "/" + name
		u.User = url.UserPassword(role, "fixture")
		return openSupplyFeatureTestDB(t, u.String())
	}
	owner := open("acquisition_owner")
	m := acquisitionInitManifest{SchemaVersion: 1, Collections: true, CompletionDrafts: true, SupplyChain: true, ShopifyChannelTrial: true, ImageSets: true}
	m.Database.Host = "127.0.0.1"
	m.Database.Port, err = strconv.Atoi(u.Port())
	require.NoError(t, err)
	m.Database.User, m.Database.Password, m.Database.Database = "acquisition_owner", "fixture", name
	path := filepath.Join(t.TempDir(), "owner.json")
	writeSupplyFeatureManifest(t, path, m)
	require.NoError(t, InitializeAcquisitionDatabase(ctx, path, name))
	_, err = productagentruntime.PrepareReview(ctx, owner)
	require.NoError(t, err)
	seedSupplyFeatureRows(t, owner)
	require.Error(t, InitializeAcquisitionDatabase(ctx, path, name))
	m.DataServices = true
	writeSupplyFeatureManifest(t, path, m)
	privateAlignmentFile(t, path)
	var addr string
	var port int
	require.NoError(t, owner.Raw("SELECT host(inet_server_addr()),inet_server_port()").Row().Scan(&addr, &port))
	run := func() (string, error) { return EnableRetainedResearch(ctx, path, name, addr, port, false) }
	_, err = EnableRetainedResearch(ctx, path, name, addr, port+1, false)
	require.Error(t, err)
	_, err = EnableRetainedResearch(ctx, path, "other", addr, port, false)
	require.Error(t, err)
	for _, drift := range [][2]string{
		{"CREATE VIEW research_commands AS SELECT 1", "DROP VIEW research_commands"},
		{"CREATE TABLE data_service_commands(n int)", "DROP TABLE data_service_commands"},
		{"ALTER DEFAULT PRIVILEGES GRANT SELECT ON TABLES TO PUBLIC", "ALTER DEFAULT PRIVILEGES REVOKE SELECT ON TABLES FROM PUBLIC"},
		{"GRANT SELECT ON product_snapshot_versions TO product_research_runtime", "REVOKE SELECT ON product_snapshot_versions FROM product_research_runtime"},
		{"GRANT SELECT ON product_collection_items TO PUBLIC", "REVOKE SELECT ON product_collection_items FROM PUBLIC"},
	} {
		require.NoError(t, owner.Exec(drift[0]).Error)
		_, err = run()
		require.Error(t, err, drift[0])
		require.NoError(t, owner.Exec(drift[1]).Error)
	}
	require.NoError(t, admin.Exec("GRANT product_review_runtime TO data_services_runtime").Error)
	_, err = run()
	require.Error(t, err)
	require.NoError(t, admin.Exec("REVOKE product_review_runtime FROM data_services_runtime").Error)
	status, err := EnableRetainedResearch(ctx, path, name, addr, port, true)
	require.NoError(t, err)
	require.Equal(t, "absent", status)
	product := open("source_acquisition_runtime")
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	live := liveRolesFunc(func(context.Context, string, string) ([]string, error) { return []string{"listingkit_admin"}, nil })
	authority, err := collection.NewContextAuthorizer(live, permissions)
	require.NoError(t, err)
	repository, err := collectionstore.NewRepository(ctx, product, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) { return NewOwnProductWriter(tx, authority) })
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(product, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	sources, err := NewPublishedAcquisitionReader(ctx, product, live, permissions)
	require.NoError(t, err)
	service, err := collection.NewService(repository, authority, sources)
	require.NoError(t, err)
	service.WithSnapshots(snapshots)
	actor := acquisitionIdentity("supply-org", "supply-actor")

	ownKey := uuid.NewString()
	ownInput := collection.OwnProduct{Title: "原始自有商品", Attributes: map[string]string{"材质": "棉", "适用季节": "夏季"}, Images: []string{"https://images.example.org/original.png"}, Variants: []collection.OwnVariant{{SourceID: "red-s", Title: "红色 / S", SKU: "RED-S", Attributes: map[string]string{"颜色": "红色", "尺码": "S"}, Currency: "CNY", Price: 0, Stock: new(0), Images: []string{"https://images.example.org/red.png"}}, {SourceID: "blue-m", Title: "蓝色 / M", SKU: "BLUE-M", Attributes: map[string]string{"颜色": "蓝色", "尺码": "M"}, Currency: "CNY", Price: 12.5, Stock: new(8), Images: []string{"https://images.example.org/blue.png"}}}}
	own, err := service.Mutate(actor, ownKey, collection.Mutation{Action: "create_product", Product: &ownInput})
	require.NoError(t, err)
	detail, err := service.ReadItem(actor, own.ItemID)
	require.NoError(t, err)
	require.Equal(t, "原始自有商品", detail.Product.Title)

	// Restore into another synthetic database using the pre-existing roles.
	code, _, err := pg.Exec(ctx, []string{"pg_dump", "-U", "test_admin", "-Fc", "-f", "/tmp/product.dump", name})
	require.NoError(t, err)
	require.Zero(t, code)
	require.NoError(t, admin.Exec("CREATE DATABASE restored OWNER acquisition_owner").Error)
	require.NoError(t, admin.Exec("REVOKE ALL ON DATABASE restored FROM PUBLIC; GRANT CONNECT ON DATABASE restored TO source_acquisition_runtime,product_review_runtime").Error)
	code, _, err = pg.Exec(ctx, []string{"pg_restore", "--exit-on-error", "-U", "test_admin", "-d", "restored", "/tmp/product.dump"})
	require.NoError(t, err)
	require.Zero(t, code)
	u.Path = "/restored"
	u.User = url.UserPassword("acquisition_owner", "fixture")
	restored := openSupplyFeatureTestDB(t, u.String())
	var tables []string
	require.NoError(t, owner.Raw("SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename").Scan(&tables).Error)
	compareRestoredRows := func() {
		for _, table := range tables {
			var before, after string
			statement := "SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)), '[]')::text FROM " + table + " t"
			require.NoError(t, owner.Raw(statement).Scan(&before).Error)
			require.NoError(t, restored.Raw(statement).Scan(&after).Error)
			require.Equal(t, before, after, table)
		}
	}
	compareRestoredRows()
	var digest string
	// pg_restore rewrites some varchar-array expressions. Compare them with
	// the original bounded PostgreSQL parser. Installation still requires the
	// exact untouched catalog and never repairs a restored target.
	baseline, recovered := listingFeatureSnapshot(t, owner, tables), listingFeatureSnapshot(t, restored, tables)
	for _, table := range tables {
		var before, after map[string]any
		require.NoError(t, json.Unmarshal([]byte(baseline[table]), &before))
		require.NoError(t, json.Unmarshal([]byte(recovered[table]), &after))
		for key, equal := range map[string]func(string, string) bool{"constraints": pgschema.SchemaConstraintEqual, "indexes": pgschema.SchemaIndexEqual} {
			a, _ := before[key].([]any)
			b, _ := after[key].([]any)
			require.Len(t, b, len(a))
			for i := range a {
				require.True(t, equal(b[i].(string), a[i].(string)), table)
			}
			delete(before, key)
			delete(after, key)
		}
		require.Equal(t, before, after, table)
	}
	// Inject failures after DDL, during grants and just before verification.
	for _, prefix := range []string{"CREATE TABLE IF NOT EXISTS research_opportunities", "GRANT CONNECT ON DATABASE product_acquisition", "GRANT USAGE ON SCHEMA public TO product_research_runtime"} {
		broken := open("acquisition_owner")
		fired := false
		require.NoError(t, broken.Callback().Raw().After("gorm:raw").Register("fixture_failure", func(d *gorm.DB) {
			if strings.HasPrefix(strings.TrimSpace(d.Statement.SQL.String()), prefix) {
				fired = true
				if strings.Contains(prefix, "product_research_runtime") {
					_, e := d.Statement.ConnPool.ExecContext(ctx, "REVOKE SELECT ON research_commands FROM product_research_runtime")
					require.NoError(t, e)
				} else {
					d.AddError(errors.New("fixture error"))
				}
			}
		}))
		_, err = installRetainedResearch(ctx, broken, addr, port, false)
		require.Error(t, err)
		require.True(t, fired, prefix)
		require.NoError(t, owner.Raw(retainedCatalog).Scan(&digest).Error)
		require.Equal(t, retainedBefore, digest)
		compareRestoredRows()
	}
	dispatch := shopifyguard.Dispatch{Organization: "org", ShopKey: uuid.NewString(), AttemptID: uuid.NewString(), Generation: 1, Epoch: 1}
	writer := product.Begin()
	require.NoError(t, writer.Error)
	defer writer.Rollback()
	require.NoError(t, shopifyguard.AdmitDispatch(writer, dispatch))
	require.NoError(t, writer.Exec("INSERT INTO product_snapshot_versions(tenant_id,product_key,version,publication_id,payload_hash,snapshot_json) VALUES ('org','concurrent',1,'concurrent-publication',repeat('2',64),'{}')").Error)
	// Hold the first commit until the other installer is waiting on the
	// transaction lock. The first server commit succeeds but its ACK is lost.
	lost := open("acquisition_owner").Session(&gorm.Session{NewDB: true, Initialized: true})
	pool, err := lost.DB()
	require.NoError(t, err)
	committing, release := make(chan struct{}), make(chan struct{})
	lost.Statement.ConnPool = &lostReplyPool{pool, committing, release}
	first := make(chan error, 1)
	go func() { _, err := installRetainedResearch(ctx, lost, addr, port, false); first <- err }()
	select {
	case <-committing:
	case err := <-first:
		t.Fatalf("did not reach commit: %v", err)
	case <-time.After(15 * time.Second):
		t.Fatal("commit timeout")
	}
	second := make(chan error, 1)
	go func() {
		s, err := run()
		if err == nil && s != "installed" {
			err = errors.New("second writer did not observe committed installation")
		}
		second <- err
	}()
	waiting := assert.Eventually(t, func() bool {
		var blocked bool
		return admin.Raw("SELECT EXISTS(SELECT FROM pg_locks WHERE locktype='advisory' AND NOT granted)").Scan(&blocked).Error == nil && blocked
	}, 10*time.Second, 50*time.Millisecond)
	close(release)
	require.True(t, waiting)
	require.ErrorContains(t, <-first, "commit unconfirmed")
	require.NoError(t, <-second)
	require.NoError(t, writer.Commit().Error)
	require.Error(t, shopifyguard.AdmitDispatch(product, dispatch))
	var count int
	require.NoError(t, product.Raw("SELECT count(*) FROM product_snapshot_versions").Scan(&count).Error)
	require.Equal(t, 3, count)
	replay, err := service.Mutate(actor, ownKey, collection.Mutation{Action: "create_product", Product: &ownInput})
	require.NoError(t, err)
	require.Equal(t, own.ItemID, replay.ItemID)
	after, err := service.ReadItem(actor, own.ItemID)
	require.NoError(t, err)
	require.Equal(t, detail, after)

	status, err = EnableRetainedResearch(ctx, path, name, addr, port, true)
	require.NoError(t, err)
	require.Equal(t, "installed", status)
	ds, rs := open("data_services_runtime"), open("product_research_runtime")
	require.NoError(t, acquisitionstore.VerifyDataServicesRuntimePermissions(ctx, ds))
	require.NoError(t, researchstore.VerifyRuntimePermissions(ctx, rs))
	require.Error(t, researchstore.VerifyRuntimePermissions(ctx, owner))
	require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, product, acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true, ShopifyChannelTrial: true, ImageSets: true}))
	require.NoError(t, open("product_review_runtime").Exec("SELECT * FROM product_source_publications LIMIT 0").Error)
	require.Error(t, rs.Exec("SELECT * FROM product_collection_items LIMIT 0").Error)
	require.Error(t, ds.Exec("SELECT * FROM research_commands LIMIT 0").Error)
	require.Error(t, rs.Exec("CREATE TABLE escalation(id int)").Error)
	for _, drift := range [][2]string{
		{"ALTER INDEX research_candidate_history RENAME TO incorrect", "ALTER INDEX incorrect RENAME TO research_candidate_history"},
		{"ALTER TABLE research_commands ADD COLUMN bad text", "ALTER TABLE research_commands DROP COLUMN bad"},
		{"ALTER TABLE research_commands ADD CONSTRAINT extra CHECK(true)", "ALTER TABLE research_commands DROP CONSTRAINT extra"},
		{"GRANT SELECT ON research_commands TO data_services_runtime", "REVOKE SELECT ON research_commands FROM data_services_runtime"},
		{"GRANT SELECT ON data_service_quota TO data_services_runtime WITH GRANT OPTION", "REVOKE GRANT OPTION FOR SELECT ON data_service_quota FROM data_services_runtime"},
		{"REVOKE SELECT ON research_commands FROM product_research_runtime", "GRANT SELECT ON research_commands TO product_research_runtime"},
	} {
		require.NoError(t, owner.Exec(drift[0]).Error)
		_, err = run()
		require.Error(t, err, drift[0])
		require.NoError(t, owner.Exec(drift[1]).Error)
	}
	_, err = run()
	require.NoError(t, err)
}

type lostReplyPool struct {
	*sql.DB
	committing, release chan struct{}
}

func (p *lostReplyPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	tx, err := p.DB.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &lostReplyTx{tx, p, ctx}, nil
}

type lostReplyTx struct {
	*sql.Tx
	pool *lostReplyPool
	ctx  context.Context
}

func (tx *lostReplyTx) Commit() error {
	close(tx.pool.committing)
	select {
	case <-tx.pool.release:
	case <-tx.ctx.Done():
		return tx.ctx.Err()
	}
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	return errors.New("simulated loss of commit response")
}
