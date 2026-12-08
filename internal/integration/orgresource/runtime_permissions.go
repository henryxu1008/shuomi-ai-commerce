package orgresourceadapter

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

const RuntimeRole = "commercial_owner_runtime"

// GrantEstimatedTextRiskRuntimePermissions is used by the schema owner after
// creating the risk tables, in the same transaction as their preparation.
func GrantEstimatedTextRiskRuntimePermissions(tx *gorm.DB) error {
	return tx.Exec(`
GRANT SELECT ON TABLE public.saas_model_text_risk_controls TO commercial_owner_runtime;
GRANT UPDATE (tripped) ON TABLE public.saas_model_text_risk_controls TO commercial_owner_runtime;
GRANT SELECT, INSERT ON TABLE public.saas_model_text_risk_holds TO commercial_owner_runtime;
GRANT UPDATE (closed_at, platform_micropoints) ON TABLE public.saas_model_text_risk_holds TO commercial_owner_runtime;
`).Error
}

// The role is shared with the existing commercial owner. This check admits
// only the resource owner's required DML on its own tables, not arbitrary
// subscription/billing grants. It never grants, migrates, or changes a role.
const resourceRuntimePermissionQuery = `WITH owned(table_name,mutable) AS (VALUES
 ('saas_organization_resource_buckets',true),
 ('saas_organization_resource_operations',true),
 ('saas_organization_resource_reservations',true),
 ('saas_organization_resource_debts',true),
 ('saas_member_ai_point_limits',true),
 ('saas_member_ai_point_months',true),
 ('saas_member_resource_positions',true),
 ('saas_organization_resource_source_claims',false),
 ('saas_organization_resource_events',false),
 ('saas_organization_resource_audit_logs',false))
 ,unit_columns(table_name,check_name) AS (VALUES
 ('saas_organization_resource_buckets','chk_bucket_quantity_unit'),
 ('saas_organization_resource_debts','chk_debt_quantity_unit'),
 ('saas_organization_resource_reservations','chk_reservation_quantity_unit'),
 ('saas_organization_resource_source_claims','chk_source_claim_quantity_unit'),
 ('saas_organization_resource_events','chk_event_quantity_unit'),
 ('saas_member_ai_point_limits','chk_limit_quantity_unit'),
 ('saas_member_ai_point_months','chk_month_quantity_unit'))
 SELECT current_user::text,
 session_user=current_user
 AND current_schemas(false)=ARRAY['public']::name[]
 AND pg_my_temp_schema()=0
 AND has_database_privilege(current_user,current_database(),'CONNECT')
 AND has_schema_privilege(current_user,'public','USAGE')
 AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin
   AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls)
 AND NOT EXISTS(SELECT 1 FROM owned WHERE to_regclass(format('public.%I',table_name)) IS NULL)
 AND NOT EXISTS(SELECT 1 FROM unit_columns u WHERE NOT EXISTS(
 SELECT 1 FROM pg_attribute a WHERE a.attrelid=to_regclass(format('public.%I',u.table_name))
 AND a.attname='quantity_unit' AND a.attnum>0 AND NOT a.attisdropped AND a.attnotnull
 AND format_type(a.atttypid,a.atttypmod)='character varying(32)')
 OR NOT EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conrelid=to_regclass(format('public.%I',u.table_name))
 AND c.conname=u.check_name AND c.contype='c' AND c.convalidated
 AND position('ai-micropoint-v1' in pg_get_constraintdef(c.oid))>0))
 AND NOT EXISTS(SELECT 1 FROM owned WHERE
   NOT coalesce(has_table_privilege(current_user,format('public.%I',table_name),'SELECT'),false)
   OR NOT coalesce(has_table_privilege(current_user,format('public.%I',table_name),'INSERT'),false)
   OR (mutable AND NOT coalesce(has_table_privilege(current_user,format('public.%I',table_name),'UPDATE'),false)))
 AND has_sequence_privilege(current_user,'public.saas_organization_resource_audit_logs_id_seq','USAGE')
 AND has_sequence_privilege(current_user,'public.saas_organization_resource_audit_logs_id_seq','SELECT'),
 has_database_privilege(current_user,current_database(),'CREATE')
 OR has_schema_privilege(current_user,'public','CREATE')
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=(SELECT oid FROM pg_roles WHERE rolname=current_user))
 OR EXISTS(SELECT 1 FROM owned o JOIN pg_class c ON c.oid=to_regclass(format('public.%I',o.table_name))
   WHERE c.relkind<>'r' OR c.relrowsecurity OR c.relforcerowsecurity
   OR c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user)
   OR has_table_privilege(current_user,c.oid,'DELETE,TRUNCATE,TRIGGER,REFERENCES')
   OR has_any_column_privilege(current_user,c.oid,'REFERENCES')
   OR (NOT o.mutable AND has_any_column_privilege(current_user,c.oid,'UPDATE')))
 OR has_sequence_privilege(current_user,'public.saas_organization_resource_audit_logs_id_seq','UPDATE')`

// A retained installation can continue strict settlement without these
// tables. Once prepared, the runtime can append and close holds and trip the
// control. Only the schema owner may publish or adjust the active policy.
const modelTextRiskRuntimePermissionQuery = `WITH ids AS (
 SELECT to_regclass('public.saas_model_text_risk_controls') AS control, to_regclass('public.saas_model_text_risk_holds') AS holds
)
SELECT CASE WHEN control IS NULL AND holds IS NULL THEN true
 WHEN control IS NULL OR holds IS NULL THEN false
 ELSE has_table_privilege(current_user,control,'SELECT')
  AND has_column_privilege(current_user,control,'tripped','UPDATE')
  AND NOT has_any_column_privilege(current_user,control,'INSERT')
  AND has_table_privilege(current_user,holds,'SELECT')
  AND has_table_privilege(current_user,holds,'INSERT')
  AND has_column_privilege(current_user,holds,'closed_at','UPDATE')
  AND has_column_privilege(current_user,holds,'platform_micropoints','UPDATE')
  AND NOT EXISTS (
   SELECT 1 FROM pg_class c WHERE c.oid IN (control,holds)
   AND (c.relkind<>'r' OR c.relrowsecurity OR c.relforcerowsecurity OR c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user)
    OR has_table_privilege(current_user,c.oid,'DELETE,TRUNCATE,TRIGGER,REFERENCES')
    OR has_any_column_privilege(current_user,c.oid,'REFERENCES'))
  )
  AND NOT EXISTS (
   SELECT 1 FROM pg_attribute a WHERE a.attrelid IN (control,holds) AND a.attnum>0 AND NOT a.attisdropped
   AND has_column_privilege(current_user,a.attrelid,a.attnum,'UPDATE')
   AND NOT (a.attrelid=control AND a.attname='tripped' OR a.attrelid=holds AND a.attname IN ('closed_at','platform_micropoints'))
  )
 END FROM ids`

func VerifyRuntimePermissions(ctx context.Context, db *gorm.DB) error {
	invalid := errors.New("organization resource runtime permissions unavailable")
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return invalid
	}
	pool, err := db.DB()
	if err != nil {
		return invalid
	}
	var role string
	var required, forbidden bool
	if err := pool.QueryRowContext(ctx, resourceRuntimePermissionQuery).Scan(&role, &required, &forbidden); err != nil || role != RuntimeRole || !required || forbidden {
		return invalid
	}
	if err := pool.QueryRowContext(ctx, modelTextRiskRuntimePermissionQuery).Scan(&required); err != nil || !required {
		return invalid
	}
	return nil
}
