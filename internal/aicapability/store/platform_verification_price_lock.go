package store

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

const platformPriceHeadFunction = "public.lock_platform_verification_price_head_v1()"
const platformPriceHeadBody = `SELECT revision_id::text
FROM public.ai_route_config_current
WHERE organization_id = 'platform-ai-models' AND capability = 'ai.models.official-prices'
FOR SHARE`

var errPlatformPriceHeadFence = errors.New("prepared platform verification price head fence unavailable")

// This capability can only lock and return a single existing price head. The
// exact owner, text and ACL are part of the contract, not inferred from a name.
func VerifyPlatformVerificationPriceFence(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errPlatformPriceHeadFence
	}
	var valid bool
	err := db.WithContext(ctx).Raw(`SELECT
		c.relkind='r' AND c.relpersistence='p' AND NOT c.relrowsecurity
		AND h.relkind='r' AND h.relpersistence='p' AND NOT h.relrowsecurity AND h.relowner=c.relowner
		AND NOT EXISTS (
			SELECT 1 FROM pg_catalog.pg_roles a
			WHERE a.oid<>h.relowner AND NOT a.rolsuper
			AND (a.rolcanlogin OR EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.roleid=a.oid))
			AND (pg_catalog.has_any_column_privilege(a.oid,h.oid,'UPDATE')
				OR pg_catalog.has_table_privilege(a.oid,h.oid,'DELETE,TRUNCATE,TRIGGER')))
		AND p.proowner=c.relowner AND NOT (o.rolcanlogin OR o.rolsuper OR o.rolcreatedb OR o.rolcreaterole OR o.rolreplication OR o.rolbypassrls)
		AND l.lanname='sql' AND p.prokind='f' AND p.pronargs=0 AND p.prorettype='pg_catalog.text'::regtype
		AND NOT p.proretset AND p.prosecdef AND NOT p.proleakproof AND p.provolatile='v' AND p.proparallel='u'
		AND p.proconfig=ARRAY['search_path=pg_catalog']::text[] AND p.prosrc=?
		AND p.proacl IS NOT NULL AND r.rolcanlogin
		AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
		AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.member=r.oid OR m.roleid=r.oid)
		AND pg_catalog.has_function_privilege(r.oid,p.oid,'EXECUTE')
		AND NOT pg_catalog.has_function_privilege(r.oid,p.oid,'EXECUTE WITH GRANT OPTION')
		AND NOT EXISTS (SELECT 1 FROM pg_catalog.aclexplode(p.proacl) a
			WHERE a.grantor<>p.proowner OR a.grantee NOT IN (p.proowner,r.oid) OR a.privilege_type<>'EXECUTE')
		AND EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conrelid=c.oid AND k.conname='ai_route_config_current_scope'
			AND k.contype='p' AND k.convalidated AND pg_catalog.pg_get_constraintdef(k.oid)='PRIMARY KEY (organization_id, capability)')
		AND pg_catalog.has_table_privilege(r.oid,c.oid,'SELECT') AND NOT pg_catalog.has_any_column_privilege(r.oid,c.oid,'INSERT,UPDATE,REFERENCES')
		AND NOT pg_catalog.has_table_privilege(r.oid,c.oid,'DELETE,TRUNCATE,TRIGGER')
		AND NOT pg_catalog.has_schema_privilege(r.oid,c.relnamespace,'CREATE')
		FROM pg_catalog.pg_proc p
		JOIN pg_catalog.pg_language l ON l.oid=p.prolang
		JOIN pg_catalog.pg_class c ON c.oid=pg_catalog.to_regclass('public.ai_route_config_current')
		JOIN pg_catalog.pg_class h ON h.oid=pg_catalog.to_regclass('public.ai_route_config_revisions')
		JOIN pg_catalog.pg_roles o ON o.oid=c.relowner
		JOIN pg_catalog.pg_roles r ON r.rolname='product_agent_runtime'
		WHERE p.oid=pg_catalog.to_regprocedure(?)`, platformPriceHeadBody, platformPriceHeadFunction).Scan(&valid).Error
	if err != nil || !valid {
		return errPlatformPriceHeadFence
	}
	return nil
}

// PreparePlatformVerificationPriceFence is only for an explicit schema-owner
// transaction. It never replaces a drifted object, changes table grants or
// installs a missing route table.
func PreparePlatformVerificationPriceFence(ctx context.Context, tx *gorm.DB) (bool, error) {
	if ctx == nil || tx == nil || tx.Dialector.Name() != "postgres" {
		return false, errPlatformPriceHeadFence
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return false, errPlatformPriceHeadFence
	}
	tx = tx.WithContext(ctx)
	var ownerOK bool
	if err := tx.Raw(`SELECT r.rolname=current_user AND NOT (r.rolcanlogin OR r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
		AND c.relkind='r' AND c.relpersistence='p' AND NOT c.relrowsecurity
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_roles r ON r.oid=c.relowner
		WHERE c.oid=pg_catalog.to_regclass('public.ai_route_config_current')`).Scan(&ownerOK).Error; err != nil || !ownerOK {
		return false, errPlatformPriceHeadFence
	}
	var exists bool
	if err := tx.Raw("SELECT pg_catalog.to_regprocedure(?) IS NOT NULL", platformPriceHeadFunction).Scan(&exists).Error; err != nil {
		return false, errPlatformPriceHeadFence
	}
	if exists {
		return false, VerifyPlatformVerificationPriceFence(ctx, tx)
	}
	if err := tx.Exec(`CREATE FUNCTION ` + platformPriceHeadFunction + ` RETURNS text
		LANGUAGE sql VOLATILE PARALLEL UNSAFE SECURITY DEFINER SET search_path=pg_catalog
		AS $shuomi$` + platformPriceHeadBody + `$shuomi$`).Error; err != nil {
		return false, errPlatformPriceHeadFence
	}
	if err := tx.Exec("REVOKE ALL ON FUNCTION " + platformPriceHeadFunction + " FROM PUBLIC").Error; err != nil {
		return false, errPlatformPriceHeadFence
	}
	if err := tx.Exec("GRANT EXECUTE ON FUNCTION " + platformPriceHeadFunction + " TO product_agent_runtime").Error; err != nil {
		return false, errPlatformPriceHeadFence
	}
	return true, VerifyPlatformVerificationPriceFence(ctx, tx)
}

func requirePlatformPriceHead(ctx context.Context, tx *gorm.DB, expected string) error {
	if expected == "" || VerifyPlatformVerificationPriceFence(ctx, tx) != nil {
		return aicapability.ErrSharedPlatformSendStopped
	}
	var roleOK bool
	if tx.Raw("SELECT current_user='product_agent_runtime' AND current_user=session_user").Scan(&roleOK).Error != nil || !roleOK {
		return aicapability.ErrSharedPlatformSendStopped
	}
	var observed string
	if tx.Raw("SELECT COALESCE("+platformPriceHeadFunction+",'')").Scan(&observed).Error != nil || observed != expected {
		return aicapability.ErrSharedPlatformSendStopped
	}
	return nil
}
