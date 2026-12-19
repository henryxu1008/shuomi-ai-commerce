package store

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

// FixedMiniPriceFenceV2Target pins the already reviewed local price tables
// before the separate database owner creates any new object.
type FixedMiniPriceFenceV2Target struct {
	Database                              string
	DatabaseOID, CurrentOID, RevisionsOID uint32
}

// PrepareFixedMiniPriceFenceV2 is an explicit database preparation step,
// never regular startup. The caller must roll back the supplied transaction
// on all errors. Existing price owners, data and table grants are untouched.
// The output seal may be used only after a nil return and confirmed commit.
func PrepareFixedMiniPriceFenceV2(ctx context.Context, tx *gorm.DB, target FixedMiniPriceFenceV2Target, seal *aicapability.FixedMiniPriceFenceV2Seal) error {
	if ctx == nil || ctx.Err() != nil || tx == nil || tx.Dialector.Name() != "postgres" || seal == nil ||
		target.Database == "" || target.DatabaseOID == 0 || target.CurrentOID == 0 || target.RevisionsOID == 0 || target.CurrentOID == target.RevisionsOID {
		return errPlatformPriceHeadFence
	}
	*seal = aicapability.FixedMiniPriceFenceV2Seal{}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok || tx.Config == nil || tx.DisableNestedTransaction {
		return errPlatformPriceHeadFence
	}
	// Use a savepoint, so even an outer caller that handles the error cannot
	// commit a partial price fence or have to clean up a partial privilege.
	return tx.WithContext(ctx).Transaction(func(inner *gorm.DB) error {
		return prepareFixedMiniPriceFenceV2(inner, ctx, target, seal)
	})
}

func prepareFixedMiniPriceFenceV2(tx *gorm.DB, ctx context.Context, target FixedMiniPriceFenceV2Target, seal *aicapability.FixedMiniPriceFenceV2Seal) error {
	var exact bool
	if err := tx.Raw(`SELECT pg_catalog.current_database()=? AND NOT pg_catalog.pg_is_in_recovery()
		AND EXISTS(SELECT 1 FROM pg_catalog.pg_database d WHERE d.datname=pg_catalog.current_database() AND d.oid=?)
		AND pg_catalog.to_regclass('public.ai_route_config_current')::oid=?
		AND pg_catalog.to_regclass('public.ai_route_config_revisions')::oid=?`,
		target.Database, target.DatabaseOID, target.CurrentOID, target.RevisionsOID).Row().Scan(&exact); err != nil || !exact {
		return errPlatformPriceHeadFence
	}
	if err := tx.Exec(`CREATE ROLE fixed_mini_fence_schema_owner NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
	CREATE ROLE fixed_mini_fence_definer NOLOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
	CREATE SCHEMA mini_price_fence_v2 AUTHORIZATION fixed_mini_fence_schema_owner;
	REVOKE ALL ON SCHEMA mini_price_fence_v2 FROM PUBLIC;
	GRANT USAGE ON SCHEMA mini_price_fence_v2 TO product_agent_owner,fixed_mini_fence_definer;
	CREATE VIEW mini_price_fence_v2.price_head_lock_cell WITH (security_barrier=true) AS
	  SELECT revision_id FROM public.ai_route_config_current
	  WHERE organization_id='platform-ai-models' AND capability='ai.models.official-prices' OFFSET 0;
	ALTER VIEW mini_price_fence_v2.price_head_lock_cell OWNER TO product_agent_owner;
	REVOKE ALL ON mini_price_fence_v2.price_head_lock_cell FROM PUBLIC;
	GRANT SELECT,UPDATE(revision_id) ON mini_price_fence_v2.price_head_lock_cell TO fixed_mini_fence_definer;`).Error; err != nil {
		return err
	}
	if err := tx.Raw(`SELECT
	  'mini_price_fence_v2'::regnamespace::oid, 'mini_price_fence_v2.price_head_lock_cell'::regclass::oid,
	  'public.ai_route_config_current'::regclass::oid, 'public.ai_route_config_revisions'::regclass::oid,
	  'fixed_mini_fence_schema_owner'::regrole::oid,'fixed_mini_fence_definer'::regrole::oid,'product_agent_owner'::regrole::oid,'product_agent_runtime'::regrole::oid`).
		Row().Scan(&seal.NamespaceOID, &seal.ViewOID, &seal.CurrentOID, &seal.RevisionsOID, &seal.SchemaOwnerOID, &seal.FunctionOwnerOID, &seal.PriceOwnerOID, &seal.RuntimeOID); err != nil {
		return err
	}
	definition, err := FixedMiniPriceFenceV2Definition(*seal)
	if err != nil {
		return err
	}
	if err = tx.Exec(definition).Error; err != nil {
		return err
	}
	if err = tx.Exec(`ALTER FUNCTION public.lock_platform_fixed_mini_price_head_v2() OWNER TO fixed_mini_fence_definer;
	REVOKE ALL ON FUNCTION public.lock_platform_fixed_mini_price_head_v2() FROM PUBLIC;
	GRANT EXECUTE ON FUNCTION public.lock_platform_fixed_mini_price_head_v2() TO product_agent_runtime`).Error; err != nil {
		return err
	}
	if err := tx.Raw("SELECT 'public.lock_platform_fixed_mini_price_head_v2()'::regprocedure::oid").Row().Scan(&seal.FunctionOID); err != nil {
		return err
	}
	return VerifyFixedMiniPriceFenceV2Metadata(ctx, tx, *seal)
}
