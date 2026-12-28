package acquisition

import (
	"context"
	offlinestore "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listingrecordstore"
	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	"strings"

	completionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/completiondraft"
	preparationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	planstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisitionplan"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	marketstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/supplymarket"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"gorm.io/gorm"
)

const RuntimeRole = "source_acquisition_runtime"

const preparationPrivileges = `,('listing_preparations','SELECT'),('listing_preparations','INSERT'),('listing_preparations','UPDATE'),('listing_preparation_sources','SELECT'),('listing_preparation_sources','INSERT')`
const preparationRuntimeGrant = "GRANT SELECT,INSERT,UPDATE ON public.listing_preparations TO source_acquisition_runtime; GRANT SELECT,INSERT ON public.listing_preparation_sources TO source_acquisition_runtime"
const planPrivileges = `,('product_acquisition_plans','SELECT'),('product_acquisition_plans','INSERT'),('product_acquisition_plans','UPDATE'),
 ('product_acquisition_plan_items','SELECT'),('product_acquisition_plan_items','INSERT'),('product_acquisition_plan_items','UPDATE'),
 ('product_acquisition_rule_templates','SELECT'),('product_acquisition_rule_templates','INSERT'),('product_acquisition_rule_templates','UPDATE'),
 ('product_acquisition_rule_commands','SELECT'),('product_acquisition_rule_commands','INSERT')`

type RuntimeCapabilities struct {
	WalmartReuseDrafts  bool
	AdoptedSheinDrafts  bool
	ShopifyChannelTrial bool
	OfflineRecords      bool
	CompletionDrafts    bool
	AcquisitionPlans    bool
	Collections         bool
	SupplyChain         bool
	SupplyMarket        bool
	POD                 bool
	PODCatalog          bool
	ImageSets           bool
	GoogleMerchant      bool
}

// Validate checks dependencies only. Database permissions and schema are verified separately.
func (c RuntimeCapabilities) Validate() error {
	if !c.Collections && (c.AdoptedSheinDrafts || c.OfflineRecords || c.SupplyChain || c.SupplyMarket || c.AcquisitionPlans || c.CompletionDrafts) {
		return sourcing.ErrAcquisitionUnavailable
	}
	if !c.SupplyMarket && (c.POD || c.PODCatalog) {
		return sourcing.ErrAcquisitionUnavailable
	}
	if !c.SupplyChain && (c.ShopifyChannelTrial || c.WalmartReuseDrafts) {
		return sourcing.ErrAcquisitionUnavailable
	}
	return nil
}

// GrantAcquisitionPlanPermissions is explicit owner maintenance. Existing
// Product grants are preserved; this cannot open execution tables or DDL.
func GrantAcquisitionPlanPermissions(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return sourcing.ErrAcquisitionUnavailable
	}
	var safe bool
	if db.WithContext(ctx).Raw(`SELECT current_database() NOT IN ('postgres','template0','template1') AND current_user<>?
 AND EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=? AND r.rolcanlogin AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid))`, RuntimeRole, RuntimeRole).Scan(&safe).Error != nil || !safe {
		return sourcing.ErrAcquisitionUnavailable
	}
	if _, err := planstore.NewRepository(ctx, db); err != nil {
		return err
	}
	if err := preparationstore.VerifySchema(ctx, db); err != nil {
		return err
	}
	for _, sql := range []string{
		"GRANT SELECT,INSERT,UPDATE ON public.product_acquisition_plans,public.product_acquisition_plan_items,public.product_acquisition_rule_templates TO source_acquisition_runtime",
		"GRANT SELECT,INSERT ON public.product_acquisition_rule_commands TO source_acquisition_runtime",
		preparationRuntimeGrant,
	} {
		if db.WithContext(ctx).Exec(sql).Error != nil {
			return sourcing.ErrAcquisitionUnavailable
		}
	}
	return nil
}

const collectionPrivileges = `,('product_collection_batches','SELECT'),('product_collection_batches','INSERT'),('product_collection_batches','UPDATE'),
 ('product_collection_items','SELECT'),('product_collection_items','INSERT'),('product_collection_items','UPDATE'),
 ('product_collection_operations','SELECT'),('product_collection_operations','INSERT')`

func runtimePermissionsFor(capability RuntimeCapabilities) string {
	admitted := strings.TrimSuffix(admittedPrivileges, ")")
	if capability.Collections {
		admitted += collectionPrivileges
	}
	if capability.CompletionDrafts {
		admitted += completionPrivileges
		if !capability.SupplyChain && !capability.AcquisitionPlans {
			admitted += preparationPrivileges
		}
	}
	if capability.AcquisitionPlans {
		admitted += planPrivileges
		if !capability.SupplyChain {
			admitted += preparationPrivileges
		}
	}
	if capability.SupplyChain {
		admitted += supplyPrivileges
	}
	if capability.SupplyMarket {
		admitted += marketPrivileges
		if !capability.SupplyChain {
			admitted += `,('product_title_proposals','SELECT')`
		}
	}
	if capability.PODCatalog {
		admitted += `,('product_pod_supplier_connections','SELECT'),('product_pod_supplier_connections','INSERT'),('product_pod_supplier_connections','UPDATE')`
	}
	if capability.POD {
		admitted += podPrivileges
		if !capability.SupplyChain {
			admitted += submissionPrivileges
		}
	}
	if capability.ImageSets && !capability.SupplyChain && !capability.SupplyMarket {
		admitted += ",('product_title_proposals','SELECT')"
	}
	if capability.WalmartReuseDrafts {
		admitted += ",('listing_target_copy_draft_revisions','SELECT'),('listing_target_copy_draft_revisions','INSERT')"
	}
	if capability.AdoptedSheinDrafts {
		admitted += ",('listing_adopted_shein_drafts','SELECT'),('listing_adopted_shein_drafts','INSERT')"
	}
	if capability.OfflineRecords {
		admitted += `,('listing_shein_records','SELECT'),('listing_shein_records','INSERT'),('listing_shein_record_operations','SELECT'),('listing_shein_record_operations','INSERT')`
	}
	if capability.ShopifyChannelTrial {
		admitted += ",('listing_shopify_frozen_generations','SELECT'),('listing_shopify_restricted_sources','SELECT'),('listing_shopify_dispatches','SELECT'),('listing_shopify_dispatches','INSERT')"
	}
	admitted += ")"
	query := strings.Replace(runtimePermissionQuery, admittedPrivileges, admitted, 1)
	if capability.SupplyChain {
		// Installed Google plans share the existing Product serving role. Each
		// Google route separately requires both privileges and its configured app.
		query = strings.Replace(query, "AND NOT EXISTS(SELECT 1 FROM admitted a WHERE",
			"AND NOT (n.nspname='public' AND c.relname='workbench_listing_google_upload_plans' AND p.privilege_type IN ('SELECT','INSERT')) AND NOT EXISTS(SELECT 1 FROM admitted a WHERE", 1)
	}
	if capability.ShopifyChannelTrial {
		query = strings.Replace(query, " AS required_privileges", `
			AND has_column_privilege(subject.runtime_role,'public.listing_shopify_dispatches','response_observed','UPDATE')
 AND NOT EXISTS (SELECT FROM pg_attribute WHERE attrelid='public.listing_shopify_dispatches'::regclass AND attname='delivery_response_v1' AND NOT has_column_privilege(subject.runtime_role,attrelid,attnum,'UPDATE'))
			AS required_privileges`, 1)
		query = strings.Replace(query, "AND NOT EXISTS(SELECT 1 FROM admitted a WHERE", `AND NOT (
			n.nspname='public' AND c.relname='listing_shopify_dispatches' AND p.privilege_type='UPDATE'
			AND NOT has_table_privilege(subject.runtime_role,c.oid,'UPDATE')
			AND NOT EXISTS(SELECT 1 FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped
				AND a.attname NOT IN ('response_observed','delivery_response_v1') AND has_column_privilege(subject.runtime_role,c.oid,a.attnum,'UPDATE'))
			) AND NOT EXISTS(SELECT 1 FROM admitted a WHERE`, 1)
	}
	return query
}

const marketPrivileges = `,('supply_market_records','SELECT'),('supply_market_records','INSERT'),('supply_market_records','UPDATE'),
 ('supply_market_events','SELECT'),('supply_market_events','INSERT'),
 ('supply_market_releases','SELECT'),('supply_market_releases','INSERT'),('supply_market_releases','UPDATE'),
 ('supply_market_commands','SELECT'),('supply_market_commands','INSERT'),
 ('supply_market_private_uploads','SELECT'),('supply_market_private_uploads','INSERT'),
 ('supply_market_categories','SELECT'),('supply_market_categories','INSERT'),('supply_market_categories','UPDATE')`
const podPrivileges = `,('product_pod_operations','SELECT'),('product_pod_operations','INSERT'),('product_pod_operations','UPDATE'),
 ('product_pod_fences','SELECT'),('product_pod_fences','INSERT'),('product_pod_fences','UPDATE'),('product_pod_fences','DELETE'),
 ('product_pod_commands','SELECT'),('product_pod_commands','INSERT')`
const submissionPrivileges = `,('listing_submission_execution_attempts','SELECT'),('listing_submission_execution_attempts','INSERT'),('listing_submission_execution_attempts','UPDATE'),
 ('listing_submission_target_fences','SELECT'),('listing_submission_target_fences','INSERT'),('listing_submission_target_fences','UPDATE')`

const supplyPrivileges = `,('listing_preparations','SELECT'),('listing_preparations','INSERT'),('listing_preparations','UPDATE'),
 ('listing_preparation_sources','SELECT'),('listing_preparation_sources','INSERT'),
 ('listing_preparation_targets','SELECT'),('listing_preparation_targets','INSERT'),('listing_preparation_targets','UPDATE'),
 ('listing_target_records','SELECT'),('listing_target_records','INSERT'),
 ('listing_target_record_commands','SELECT'),('listing_target_record_commands','INSERT'),
 ('listing_target_split_commands','SELECT'),('listing_target_split_commands','INSERT'),
 ('listing_preparation_operations','SELECT'),('listing_preparation_operations','INSERT'),('listing_preparation_operations','UPDATE'),
 ('listing_preparation_operation_items','SELECT'),('listing_preparation_operation_items','INSERT'),('listing_preparation_operation_items','UPDATE'),
 ('listing_preparation_upload_plans','SELECT'),('listing_preparation_upload_plans','INSERT'),('listing_preparation_upload_plans','UPDATE'),
 ('listing_preparation_upload_plan_items','SELECT'),('listing_preparation_upload_plan_items','INSERT'),('listing_preparation_upload_plan_items','UPDATE'),
 ('listing_submission_execution_attempts','SELECT'),('listing_submission_execution_attempts','INSERT'),('listing_submission_execution_attempts','UPDATE'),
 ('listing_submission_target_fences','SELECT'),('listing_submission_target_fences','INSERT'),('listing_submission_target_fences','UPDATE'),
 ('listing_submission_official_intents','SELECT'),('listing_submission_official_intents','INSERT'),
 ('listing_submission_official_receipts','SELECT'),('listing_submission_official_receipts','INSERT'),
 ('listing_walmart_sku_bindings','SELECT'),('listing_walmart_sku_bindings','INSERT'),('listing_walmart_sku_bindings','UPDATE'),('listing_walmart_feed_observations','SELECT'),('listing_walmart_feed_observations','INSERT'),
 ('product_title_proposals','SELECT')`

// Read-only readiness for the existing SRC-1/Catalog schema consumed by this
// module. This is not a schema installer or another owner of publication facts.
// Required columns, publication identities and bounds must exist before ingress.
const publicationSchemaQuery = `WITH shared(name,kind,required) AS (VALUES
 ('organization_id','character varying(128)',true),('publication_id','character varying(128)',true),
 ('input_hash','character varying(64)',true),('producer_kind','character varying(128)',true),
 ('producer_version','character varying(128)',true),('product_key','character varying(128)',true),
 ('expected_base_version','bigint',false),('catalog_version','bigint',true),
 ('catalog_publication_id','character varying(128)',true),('envelope_hash','character varying(64)',true),
 ('snapshot_hash','character varying(64)',true),('actor_id','character varying(128)',true),
 ('published_at','timestamp with time zone',true)),
 expected(table_name,name,kind,required) AS (
 SELECT t.table_name,s.* FROM (VALUES('product_source_publications'),('product_source_publication_receipts')) t(table_name) CROSS JOIN shared s
 UNION ALL VALUES
 ('product_source_publications','envelope_json','bytea',true),('product_source_publications','snapshot_json','bytea',true),
 ('product_snapshot_versions','tenant_id','character varying(128)',true),('product_snapshot_versions','product_key','character varying(128)',true),
 ('product_snapshot_versions','version','bigint',true),('product_snapshot_versions','publication_id','character varying(128)',true),
 ('product_snapshot_versions','payload_hash','character varying(64)',true),('product_snapshot_versions','snapshot_json','json',true),
 ('product_snapshot_heads','tenant_id','character varying(128)',true),('product_snapshot_heads','product_key','character varying(128)',true),
 ('product_snapshot_heads','current_version','bigint',true),('product_snapshot_heads','publication_id','character varying(128)',true)),
 actual AS (SELECT c.relname::text AS table_name,a.attname::text AS name,format_type(a.atttypid,a.atttypmod) AS kind,a.attnotnull AS required
 FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN (SELECT table_name FROM expected) AND a.attnum>0 AND NOT a.attisdropped),
 primary_keys(table_name,keys) AS (VALUES
 ('product_source_publications',ARRAY['organization_id','publication_id']),
 ('product_source_publication_receipts',ARRAY['organization_id','publication_id']),
 ('product_snapshot_versions',ARRAY['tenant_id','product_key','version']),
 ('product_snapshot_heads',ARRAY['tenant_id','product_key'])),
 checks(table_name,name,definition) AS (VALUES
 ('product_source_publications','ck_source_publication_envelope_size','CHECK (((octet_length(envelope_json) >= 1) AND (octet_length(envelope_json) <= 2097152)))'),
 ('product_source_publications','ck_source_publication_snapshot_size','CHECK (((octet_length(snapshot_json) >= 1) AND (octet_length(snapshot_json) <= 2097152)))'),
 ('product_source_publications','ck_source_publication_catalog_version','CHECK ((catalog_version > 0))'),
 ('product_source_publication_receipts','ck_source_receipt_catalog_version','CHECK ((catalog_version > 0))'))
 SELECT NOT EXISTS(SELECT 1 FROM expected e FULL JOIN actual a USING(table_name,name)
 WHERE e.kind IS DISTINCT FROM a.kind OR e.required IS DISTINCT FROM a.required)
 AND (SELECT count(*)=4 FROM primary_keys e JOIN pg_constraint c ON c.conrelid=to_regclass('public.'||e.table_name)
 WHERE c.contype='p' AND c.convalidated AND NOT c.condeferrable
 AND ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(number,position)
 JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.number ORDER BY k.position)=e.keys)
 AND EXISTS(SELECT 1 FROM pg_index i WHERE i.indrelid='public.product_snapshot_versions'::regclass
 AND i.indisunique AND i.indisvalid AND i.indisready AND i.indimmediate AND i.indpred IS NULL AND i.indexprs IS NULL
 AND ARRAY(SELECT a.attname::text FROM unnest(i.indkey) WITH ORDINALITY k(number,position)
 JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=k.number ORDER BY k.position)=ARRAY['tenant_id','product_key','publication_id'])
 AND (SELECT count(*)=4 FROM checks e JOIN pg_constraint c ON c.conrelid=to_regclass('public.'||e.table_name) AND c.conname=e.name
 WHERE c.contype='c' AND c.convalidated AND pg_get_constraintdef(c.oid)=e.definition)`

// These are table-level grants: column-only grants cannot satisfy a required
// operation, but forbidden column grants must still cause startup to fail.
const admittedPrivileges = `(VALUES
 ('product_acquisition_operations','SELECT'),('product_acquisition_operations','INSERT'),('product_acquisition_operations','UPDATE'),
 ('product_acquisition_charge_intents','SELECT'),('product_acquisition_charge_intents','INSERT'),('product_acquisition_charge_intents','UPDATE'),
 ('product_source_publications','SELECT'),('product_source_publications','INSERT'),
 ('product_source_publication_receipts','SELECT'),('product_source_publication_receipts','INSERT'),
 ('product_snapshot_versions','SELECT'),('product_snapshot_versions','INSERT'),
 ('product_snapshot_heads','SELECT'),('product_snapshot_heads','INSERT'),('product_snapshot_heads','UPDATE'))`

const currentRuntimeSubject = `(SELECT current_user::text AS runtime_role)`
const requiredTablePrivilege = `NOT has_table_privilege(subject.runtime_role,format('public.%I',table_name),privilege)`

const runtimePermissionQuery = `WITH admitted(table_name,privilege) AS ` + admittedPrivileges + `
 SELECT current_user::text AS role_name,
 session_user=current_user
 AND current_schemas(false)=ARRAY['public']::name[]
 AND pg_my_temp_schema()=0
 AND has_database_privilege(subject.runtime_role,current_database(),'CONNECT')
 AND has_schema_privilege(subject.runtime_role,'public','USAGE')
 AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=subject.runtime_role AND rolcanlogin
   AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls)
 AND NOT EXISTS(SELECT 1 FROM admitted WHERE ` + requiredTablePrivilege + `)
 AS required_privileges,
 has_database_privilege(subject.runtime_role,current_database(),'CREATE')
 OR has_database_privilege(subject.runtime_role,current_database(),'TEMPORARY')
 OR EXISTS(SELECT 1 FROM pg_auth_members WHERE member=(SELECT oid FROM pg_roles WHERE rolname=subject.runtime_role))
 OR EXISTS(SELECT 1 FROM pg_namespace n WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema'
   AND (has_schema_privilege(subject.runtime_role,n.oid,'CREATE') OR (n.nspname<>'public' AND has_schema_privilege(subject.runtime_role,n.oid,'USAGE'))))
 OR EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
   CROSS JOIN LATERAL aclexplode(acldefault('r',c.relowner)) p
   WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema'
   AND c.relkind IN ('r','p','v','m','f')
   AND CASE WHEN p.privilege_type IN ('SELECT','INSERT','UPDATE','REFERENCES')
     THEN has_any_column_privilege(subject.runtime_role,c.oid,p.privilege_type)
     ELSE has_table_privilege(subject.runtime_role,c.oid,p.privilege_type) END
   AND NOT EXISTS(SELECT 1 FROM admitted a WHERE n.nspname='public' AND a.table_name=c.relname AND a.privilege=p.privilege_type))
 OR EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
   WHERE n.nspname='public' AND c.relname IN (SELECT table_name FROM admitted)
   AND (c.relkind<>'r' OR c.relrowsecurity OR c.relforcerowsecurity OR c.relowner=(SELECT oid FROM pg_roles WHERE rolname=subject.runtime_role)))
 OR EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
   WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema'
   AND CASE WHEN c.relkind='S' THEN has_sequence_privilege(subject.runtime_role,c.oid,'USAGE,SELECT,UPDATE') ELSE false END) AS forbidden_privileges
 FROM ` + currentRuntimeSubject + ` subject`

// GrantRuntimePermissions is an explicit, dedicated-database initialization
// operation. The deployment owner provisions the login separately; this code
// never reads, generates or changes a runtime credential or another role.
func GrantRuntimePermissions(ctx context.Context, db *gorm.DB, capabilities ...RuntimeCapabilities) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return sourcing.ErrAcquisitionUnavailable
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(capabilities) > 1 {
			return sourcing.ErrAcquisitionUnavailable
		}
		enabled := len(capabilities) == 1 && capabilities[0].Collections
		supply := len(capabilities) == 1 && capabilities[0].SupplyChain
		images := len(capabilities) == 1 && capabilities[0].ImageSets
		market := len(capabilities) == 1 && capabilities[0].SupplyMarket
		pod := len(capabilities) == 1 && capabilities[0].POD
		podCatalog := len(capabilities) == 1 && capabilities[0].PODCatalog
		plans := len(capabilities) == 1 && capabilities[0].AcquisitionPlans
		completion := len(capabilities) == 1 && capabilities[0].CompletionDrafts
		shopifyChannel := len(capabilities) == 1 && capabilities[0].ShopifyChannelTrial
		if (supply || market || pod || podCatalog || plans || completion) && !enabled || (pod || podCatalog) && !market || shopifyChannel && !supply {
			return sourcing.ErrAcquisitionUnavailable
		}
		if enabled {
			if err := collectionstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
		}
		var roleSafe bool
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_roles r WHERE r.rolname=? AND r.rolcanlogin
 AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls
 AND NOT EXISTS(SELECT 1 FROM pg_auth_members m WHERE m.member=r.oid))`, RuntimeRole).Scan(&roleSafe).Error; err != nil || !roleSafe {
			return sourcing.ErrAcquisitionUnavailable
		}
		var database string
		if err := tx.Raw("SELECT current_database()").Scan(&database).Error; err != nil || database == "" || database == "postgres" || database == "template0" || database == "template1" {
			return sourcing.ErrAcquisitionUnavailable
		}
		quoted := "\"" + strings.ReplaceAll(database, "\"", "\"\"") + "\""
		statements := []string{
			"REVOKE ALL PRIVILEGES ON DATABASE " + quoted + " FROM PUBLIC,source_acquisition_runtime",
			"GRANT CONNECT ON DATABASE " + quoted + " TO source_acquisition_runtime",
			"REVOKE ALL PRIVILEGES ON SCHEMA public FROM PUBLIC,source_acquisition_runtime",
			"GRANT USAGE ON SCHEMA public TO source_acquisition_runtime",
			"REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM source_acquisition_runtime",
			"GRANT SELECT,INSERT,UPDATE ON public.product_acquisition_operations,public.product_acquisition_charge_intents,public.product_snapshot_heads TO source_acquisition_runtime",
			"GRANT SELECT,INSERT ON public.product_source_publications,public.product_source_publication_receipts,public.product_snapshot_versions TO source_acquisition_runtime",
		}
		if enabled {
			statements = append(statements,
				"GRANT SELECT,INSERT,UPDATE ON public.product_collection_batches,public.product_collection_items TO source_acquisition_runtime",
				"GRANT SELECT,INSERT ON public.product_collection_operations TO source_acquisition_runtime")
		}
		if supply {
			statements = append(statements, preparationRuntimeGrant, listingRecordRuntimeGrant, listingExecutionRuntimeGrant, listingReviewRuntimeGrant)
		}
		if shopifyChannel {
			if err := officialstore.VerifyShopifyChannelSchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, shopifyChannelReadGrant, shopifyChannelDispatchGrant)
		}
		if plans {
			if _, err := planstore.NewRepository(ctx, tx); err != nil {
				return err
			}
			if err := preparationstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, "GRANT SELECT,INSERT,UPDATE ON public.product_acquisition_plans,public.product_acquisition_plan_items,public.product_acquisition_rule_templates TO source_acquisition_runtime", "GRANT SELECT,INSERT ON public.product_acquisition_rule_commands TO source_acquisition_runtime")
			if !supply {
				statements = append(statements, preparationRuntimeGrant)
			}
		}
		if completion {
			if err := completionstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
			if err := preparationstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, completionRuntimeGrant)
			if !supply && !plans {
				statements = append(statements, preparationRuntimeGrant)
			}
		}
		if market {
			if err := marketstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, "GRANT SELECT,INSERT,UPDATE ON public.supply_market_records,public.supply_market_releases,public.supply_market_categories TO source_acquisition_runtime",
				"GRANT SELECT,INSERT ON public.supply_market_events,public.supply_market_commands,public.supply_market_private_uploads TO source_acquisition_runtime",
				"GRANT SELECT ON public.product_title_proposals TO source_acquisition_runtime")
		}
		if podCatalog {
			if err := podstore.VerifySupplierBindingSchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, "GRANT SELECT,INSERT,UPDATE ON public.product_pod_supplier_connections TO source_acquisition_runtime")
		}
		if pod {
			if err := podstore.VerifySchema(ctx, tx); err != nil {
				return err
			}
			statements = append(statements, "GRANT SELECT,INSERT,UPDATE ON public.product_pod_operations,public.listing_submission_execution_attempts,public.listing_submission_target_fences TO source_acquisition_runtime",
				"GRANT SELECT,INSERT ON public.product_pod_commands TO source_acquisition_runtime",
				"GRANT SELECT,INSERT,UPDATE,DELETE ON public.product_pod_fences TO source_acquisition_runtime")
		}
		if images && !supply && !market {
			statements = append(statements, "GRANT SELECT ON public.product_title_proposals TO source_acquisition_runtime")
		}
		if len(capabilities) == 1 && capabilities[0].GoogleMerchant {
			if !supply {
				return sourcing.ErrAcquisitionUnavailable
			}
			statements = append(statements, googlePlanRuntimeGrant)
		}
		if len(capabilities) == 1 && capabilities[0].WalmartReuseDrafts {
			if !supply || copydraftstore.VerifySchema(ctx, tx) != nil {
				return sourcing.ErrAcquisitionUnavailable
			}
			statements = append(statements, "GRANT SELECT,INSERT ON public.listing_target_copy_draft_revisions TO source_acquisition_runtime")
		}
		if len(capabilities) == 1 && capabilities[0].AdoptedSheinDrafts {
			statements = append(statements, "GRANT SELECT,INSERT ON public.listing_adopted_shein_drafts TO source_acquisition_runtime")
		}
		if len(capabilities) == 1 && capabilities[0].OfflineRecords {
			statements = append(statements, "GRANT SELECT,INSERT ON public.listing_shein_records,public.listing_shein_record_operations TO source_acquisition_runtime")
		}
		for _, statement := range statements {
			if err := tx.Exec(statement).Error; err != nil {
				return sourcing.ErrAcquisitionUnavailable
			}
		}
		return nil
	})
}

// VerifyRuntimePermissions reuses the current application's catalog-based
// least-privilege check, narrowed to the six Product acquisition tables.
// It performs no grant, repair, DDL, business write or provider access.
func VerifyRuntimePermissions(ctx context.Context, db *gorm.DB, capabilities ...RuntimeCapabilities) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return sourcing.ErrAcquisitionUnavailable
	}
	pool, err := db.DB()
	if err != nil {
		return sourcing.ErrAcquisitionUnavailable
	}
	maximum := pool.Stats().MaxOpenConnections
	if maximum < 1 || maximum > 8 {
		return sourcing.ErrAcquisitionUnavailable
	}
	var user string
	if len(capabilities) > 1 {
		return sourcing.ErrAcquisitionUnavailable
	}
	capability := RuntimeCapabilities{}
	if len(capabilities) == 1 {
		capability = capabilities[0]
	}
	if err := capability.Validate(); err != nil {
		return err
	}
	var required, forbidden bool
	if err := pool.QueryRowContext(ctx, runtimePermissionsFor(capability)).Scan(&user, &required, &forbidden); err != nil {
		return sourcing.ErrAcquisitionUnavailable
	}
	if user != RuntimeRole || !required || forbidden {
		return sourcing.ErrAcquisitionUnavailable
	}
	return verifyRuntimeSchema(ctx, db, capability)
}

func verifyRuntimeSchema(ctx context.Context, db *gorm.DB, capability RuntimeCapabilities) error {
	if capability.WalmartReuseDrafts {
		if err := copydraftstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.AdoptedSheinDrafts {
		if err := offlinestore.VerifyAdoptedSheinDraftSchema(ctx, db); err != nil {
			return err
		}
	}
	var schemaReady bool
	if err := db.WithContext(ctx).Raw(publicationSchemaQuery).Scan(&schemaReady).Error; err != nil || !schemaReady {
		return sourcing.ErrAcquisitionUnavailable
	}
	if capability.Collections {
		if err := collectionstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.AcquisitionPlans {
		if _, err := planstore.NewRepository(ctx, db); err != nil {
			return err
		}
		if err := preparationstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.CompletionDrafts {
		if err := completionstore.VerifySchema(ctx, db); err != nil {
			return err
		}
		if err := preparationstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.SupplyChain {
		if err := preparationstore.VerifySchema(ctx, db); err != nil {
			return err
		}
		if err := preparationstore.VerifyOperationSchema(ctx, db); err != nil {
			return err
		}
		if err := preparationstore.VerifyUploadPlanSchema(ctx, db); err != nil {
			return err
		}
		if err := recordstore.VerifySchema(ctx, db); err != nil {
			return err
		}
		if err := officialstore.VerifyOfficialSchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.ShopifyChannelTrial {
		if err := officialstore.VerifyShopifyChannelSchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.SupplyMarket {
		if err := marketstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.PODCatalog {
		if err := podstore.VerifySupplierBindingSchema(ctx, db); err != nil {
			return err
		}
	}
	if capability.POD {
		if err := podstore.VerifySchema(ctx, db); err != nil {
			return err
		}
	}
	_, err := NewRepository(ctx, db)
	return err
}
