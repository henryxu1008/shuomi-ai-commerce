package shopifyguard_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestFreshPODFixtureWitnessRejectsLegacyEvidenceAndUntrustedPool(t *testing.T) {
	dsn := os.Getenv("POD_PREP_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable loopback PostgreSQL via POD_PREP_TEST_DSN")
	}
	parsed, e := pgx.ParseConfig(dsn)
	if e != nil || parsed.Host != "127.0.0.1" || parsed.Database != "pod_prep_fixture" || parsed.User != "issue398_owner" {
		t.Fatal("refusing non-fixture database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	open := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	db := open()
	var existing int
	require.NoError(t, db.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Row().Scan(&existing))
	require.Zero(t, existing)
	for _, install := range []func(*gorm.DB) error{catalogstore.AutoMigrate, collectionstore.InstallSchema, prepstore.InstallSchema, recordstore.InstallSchema, effectsstore.InstallSchema, officialstore.InstallOfficialSchema} {
		require.NoError(t, install(db))
	}
	// Seed deliberately inconsistent legacy restore artifacts in a disposable
	// schema. They are owner-side evidence, never commands/attempts authorized
	// by the application. Reenable FK triggers before running the gate.
	for _, sample := range []struct {
		name, stmt string
		params     func() []any
	}{
		{"retained_target", "INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at) VALUES('org-z','other-actor','other-member',?,?,?,?,'shopify',1,?,?,'{}',now())", func() []any {
			return []any{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), collection.Digest("in"), collection.Digest("body")}
		}},
		{"unacquired_intent", "INSERT INTO listing_submission_official_intents(organization_id,actor_id,member_id,intent_key,record_id,kind,input_hash,body_hash,body_json) VALUES('org-z','other-actor','other-member',?,?,'publish',?,?,jsonb_build_object('kind','publish','target',jsonb_build_object('Platform','shopify')))", func() []any {
			return []any{uuid.NewString(), uuid.NewString(), collection.Digest("in"), collection.Digest("body")}
		}},
		{"orphaned_receipt", "INSERT INTO listing_submission_official_receipts(organization_id,actor_id,member_id,attempt_id,intent_key,store_id,subject_id,kind,body_hash,body_json) VALUES('org-z','other-actor','other-member',?,?,?,'legacy-subject','publish',?,jsonb_build_object('kind','publish','target',jsonb_build_object('Platform','shopify')))", func() []any {
			return []any{uuid.NewString(), uuid.NewString(), uuid.NewString(), collection.Digest("body")}
		}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			tx := db.WithContext(ctx).Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			require.NoError(t, tx.Exec("SET LOCAL session_replication_role=replica").Error)
			require.NoError(t, tx.Exec(sample.stmt, sample.params()...).Error)
			require.NoError(t, tx.Exec("SET LOCAL session_replication_role=origin").Error)
			require.ErrorIs(t, shopifyguard.CheckRetainedChannelHistory(tx), shopifyguard.ErrConflict)
		})
	}
	other := open()
	writer := other.WithContext(ctx).Begin()
	require.NoError(t, writer.Error)
	require.NoError(t, writer.Exec("LOCK TABLE public.listing_submission_official_intents IN ROW EXCLUSIVE MODE").Error)
	witness, e := shopifyguard.InstallFreshPODHistoryWitnessForTest(ctx, db)
	require.ErrorIs(t, e, shopifyguard.ErrUnavailable)
	require.Nil(t, witness)
	require.NoError(t, writer.Rollback().Error)
	enabled, e := shopifyguard.ChannelSchemaReady(ctx, db)
	require.NoError(t, e)
	require.False(t, enabled, "atomic install must leave no partial fixture tables on lock conflict")
	witness, e = shopifyguard.InstallFreshPODHistoryWitnessForTest(ctx, db)
	require.NoError(t, e)
	require.NotNil(t, witness)
	require.NoError(t, shopifyguard.VerifyLiveIsolation(db, witness))
	require.ErrorIs(t, shopifyguard.VerifyLiveIsolation(other, witness), shopifyguard.ErrUnavailable)
	// This is only a fixture-side adapter for a frozen case. It deliberately
	// never receives a Shopify writer or invokes Acquire / BeginShopifySend.
	type fixtureScope struct {
		Org, ProductKey, ShopKey, StoreID  string
		StoreVersion, ConnectionGeneration int64
	}
	accepted := fixtureScope{Org: "org-a", ProductKey: "user_input:pod_shopify_draft:" + uuid.NewString(), ShopKey: uuid.NewString(), StoreID: uuid.NewString(), StoreVersion: 2, ConnectionGeneration: 3}
	id := uuid.NewString()
	consume := func(pool *gorm.DB, request fixtureScope) error {
		if request != accepted {
			return shopifyguard.ErrConflict
		}
		if e := shopifyguard.VerifyLiveIsolation(pool, witness); e != nil {
			return e
		}
		return shopifyguard.RequireIsolated(pool).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if e := shopifyguard.Check(tx, request.Org, request.ShopKey, request.ConnectionGeneration, request.ProductKey); e != nil {
				return e
			}
			return shopifyguard.AdmitDispatch(tx, shopifyguard.Dispatch{Organization: request.Org, ShopKey: request.ShopKey, Generation: request.ConnectionGeneration, AttemptID: id, Epoch: 1})
		})
	}
	for _, edit := range []func(*fixtureScope){
		func(x *fixtureScope) { x.ShopKey = uuid.NewString() }, func(x *fixtureScope) { x.StoreVersion++ },
		func(x *fixtureScope) { x.ConnectionGeneration++ }, func(x *fixtureScope) { x.ProductKey += "x" },
		func(x *fixtureScope) { x.StoreID = uuid.NewString() }, func(x *fixtureScope) { x.Org = "other-tenant" },
	} {
		otherScope := accepted
		edit(&otherScope)
		require.ErrorIs(t, consume(db, otherScope), shopifyguard.ErrConflict)
	}
	require.ErrorIs(t, consume(other, accepted), shopifyguard.ErrUnavailable)
	require.NoError(t, consume(db, accepted))
	require.ErrorIs(t, consume(db, accepted), shopifyguard.ErrConflict)
	var sends int64
	require.NoError(t, db.Table("listing_shopify_dispatches").Count(&sends).Error)
	require.EqualValues(t, 1, sends)
}
