//go:build integration

package httpapi

import (
	"context"
	"fmt"

	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// This bootstrap represents the already existing bounded LOGIN price owner
// and original runtime/writer grants on a disposable PostgreSQL. It is not
// part of the V2 install or retirement under test.
func prepareFixedMiniV2NativeFixture(t *testing.T, f *responsesFixture) {
	t.Helper()
	require.NoError(t, f.db.Exec(`ALTER ROLE product_agent_owner LOGIN;
		ALTER ROLE product_agent_runtime LOGIN PASSWORD 'v2-fixture-only';
		ALTER ROLE model_route_config_writer LOGIN PASSWORD 'v2-fixture-only';
		ALTER TABLE public.ai_route_config_current OWNER TO product_agent_owner;
		ALTER TABLE public.ai_route_config_revisions OWNER TO product_agent_owner;
		GRANT SELECT ON public.ai_channel_registrations TO product_agent_runtime,model_route_config_writer;
		GRANT SELECT,INSERT ON public.ai_invocations TO product_agent_runtime;
		DO $fixture$ DECLARE cols text; BEGIN
		SELECT string_agg(pg_catalog.quote_ident(attname), ',') INTO cols
			FROM pg_catalog.pg_attribute WHERE attrelid='public.ai_invocations'::regclass AND attnum>0 AND NOT attisdropped AND attname<>'billing_mode';
		EXECUTE 'GRANT UPDATE(' || cols || ') ON public.ai_invocations TO product_agent_runtime';
		END $fixture$;`).Error)
	require.NoError(t, f.db.Exec(routestore.GrantSQL("product_agent_runtime", false)+routestore.GrantSQL("model_route_config_writer", true)).Error)
}

// The disposable test uses the same explicit, transaction-scoped preparation
// as an operator, with the test database target and its original price tables.
func installFixedMiniV2Transaction(ctx context.Context, tx *gorm.DB, seal *aicapability.FixedMiniPriceFenceV2Seal) error {
	var target aistore.FixedMiniPriceFenceV2Target
	err := tx.WithContext(ctx).Raw(`SELECT current_database(), oid, 'public.ai_route_config_current'::regclass::oid,
		'public.ai_route_config_revisions'::regclass::oid FROM pg_catalog.pg_database WHERE datname=current_database()`).Row().Scan(&target.Database, &target.DatabaseOID, &target.CurrentOID, &target.RevisionsOID)
	if err != nil {
		return err
	}
	return aistore.PrepareFixedMiniPriceFenceV2(ctx, tx, target, seal)
}

func fixedMiniV2Fixture(t *testing.T, f *responsesFixture) (*gorm.DB, *gorm.DB, aicapability.FixedMiniPriceFenceV2Seal) {
	t.Helper()
	prepareFixedMiniV2NativeFixture(t, f)
	snapshot := func() string {
		var out string
		require.NoError(t, f.db.Raw("SELECT jsonb_object_agg(relname, jsonb_build_array(relacl,relowner))::text FROM pg_catalog.pg_class WHERE oid IN ('public.ai_route_config_current'::regclass,'public.ai_route_config_revisions'::regclass)").Row().Scan(&out))
		return out
	}
	before := snapshot()
	var seal aicapability.FixedMiniPriceFenceV2Seal
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		return installFixedMiniV2Transaction(t.Context(), tx, &seal)
	}))
	require.Equal(t, before, snapshot(), "the new objects must not change any previous price owner or table ACL")
	open := func(role string) *gorm.DB {
		dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=%s password=v2-fixture-only dbname=issue347 sslmode=disable", f.postgresPort, role)
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(4)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	run := open("product_agent_runtime")
	var restricted bool
	require.NoError(t, run.Raw("SELECT NOT has_schema_privilege(current_user,'mini_price_fence_v2','USAGE') AND has_function_privilege(current_user,'public.lock_platform_fixed_mini_price_head_v2()','EXECUTE')").Row().Scan(&restricted))
	require.True(t, restricted)
	writer := open("model_route_config_writer")
	require.ErrorContains(t, run.Exec("UPDATE public.ai_route_config_current SET revision_id='' WHERE false").Error, "permission denied")
	require.ErrorContains(t, run.Exec("UPDATE public.ai_route_config_revisions SET payload='{}'::jsonb WHERE false").Error, "permission denied")
	require.ErrorContains(t, writer.Exec("UPDATE public.ai_route_config_revisions SET payload='{}'::jsonb WHERE false").Error, "permission denied")
	read, err := routestore.New(run)
	require.NoError(t, err)
	write, err := routestore.New(writer)
	require.NoError(t, err)
	f.platform.Reader, f.platform.Writer = read, write
	f.prices.Repository = write
	f.platform.Catalog.Prices = &d.PlatformPricesService{Repository: read}
	return run, writer, seal
}
