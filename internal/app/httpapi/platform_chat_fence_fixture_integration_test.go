//go:build integration

package httpapi

import (
	"fmt"
	"testing"

	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only the disposable Chromium fixture uses these synthetic roles/passwords.
// Verification sends are made by a real login with no price-write rights;
// price mutations use the existing separate SQL writer.
func fencePlatformOrdinaryChatFixture(t *testing.T, f *responsesFixture) *gorm.DB {
	t.Helper()
	require.NoError(t, f.db.Exec(`ALTER ROLE product_agent_runtime LOGIN PASSWORD 'ordinary-fixture-role';
		ALTER ROLE model_route_config_writer LOGIN PASSWORD 'ordinary-fixture-role';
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
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		_, err := aistore.PreparePlatformVerificationPriceFence(t.Context(), tx)
		return err
	}))
	var name string
	require.NoError(t, f.db.Raw("SELECT current_database()").Scan(&name).Error)
	require.Regexp(t, "^(issue347|issue398_http_[a-f0-9]{32})$", name)
	open := func(role string) *gorm.DB {
		dsn := fmt.Sprintf("host=127.0.0.1 port=%d user=%s password=ordinary-fixture-role dbname=%s sslmode=disable", f.postgresPort, role, name)
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		pool.SetMaxOpenConns(4) // read the current quote while its claim holds a distinct connection
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	run := open("product_agent_runtime")
	require.NoError(t, aistore.VerifyPlatformVerificationPriceFence(t.Context(), run))
	require.ErrorContains(t, run.Exec("UPDATE public.ai_route_config_current SET revision_id='' WHERE false").Error, "permission denied")
	read, e := routestore.New(run)
	require.NoError(t, e)
	write, e := routestore.New(open("model_route_config_writer"))
	require.NoError(t, e)
	f.platform.Reader, f.platform.Writer = read, write
	f.prices.Repository = write
	f.platform.Catalog.Prices = &d.PlatformPricesService{Repository: read}
	return run
}
