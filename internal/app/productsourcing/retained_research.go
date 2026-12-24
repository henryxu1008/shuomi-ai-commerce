package productsourcing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	privateconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	keystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	jobstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"gorm.io/gorm"
)

// PostgreSQL 17.2, fixed Product/Review/Shopify footprint. Only metadata from
// the original installers is included. Never derive these from the destination.
const retainedBefore = "49f74bb9c3d8523638a5d92f7a8b20bbe99098543b628930854227f968b294cd"
const retainedAfter = "aaecdc247137f4f69feb67c9fb95716b85cd31028e4dac3b737e7899d7ebbad9"
const retainedCatalog = `WITH objects AS (
 SELECT c.* FROM pg_class c WHERE c.relnamespace='public'::regnamespace AND c.relkind<>'i'
), shapes AS (
 SELECT c.relname, jsonb_build_array(
 c.relkind,c.relpersistence,c.relrowsecurity,c.relforcerowsecurity,c.relispartition,c.relreplident,
 pg_get_userbyid(c.relowner),c.reloptions,
 (SELECT jsonb_agg(x::text ORDER BY x::text COLLATE "C") FROM unnest(c.relacl) x),
 (SELECT jsonb_agg(jsonb_build_array(a.attname,format_type(a.atttypid,a.atttypmod),a.attnotnull,
 a.attidentity,a.attgenerated,a.attndims,pg_get_expr(d.adbin,d.adrelid),a.attcollation::regcollation::text,a.attacl::text)
 ORDER BY a.attnum) FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
 WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
 (SELECT jsonb_agg(jsonb_build_array(k.conname,k.contype,k.convalidated,k.condeferrable,k.condeferred,
 k.connoinherit,pg_get_constraintdef(k.oid)) ORDER BY k.conname COLLATE "C") FROM pg_constraint k WHERE k.conrelid=c.oid),
 (SELECT jsonb_agg(jsonb_build_array(idx.relname,i.indisvalid,i.indisready,i.indisprimary,i.indisunique,
 pg_get_indexdef(i.indexrelid)) ORDER BY idx.relname COLLATE "C")
 FROM pg_index i JOIN pg_class idx ON idx.oid=i.indexrelid WHERE i.indrelid=c.oid),
 EXISTS(SELECT FROM pg_trigger WHERE tgrelid=c.oid AND NOT tgisinternal),
 EXISTS(SELECT FROM pg_rewrite WHERE ev_class=c.oid),
 EXISTS(SELECT FROM pg_inherits WHERE inhrelid=c.oid OR inhparent=c.oid),
 EXISTS(SELECT FROM pg_policy WHERE polrelid=c.oid)) AS shape
 FROM objects c
)
SELECT encode(sha256(convert_to(jsonb_build_array(
 (SELECT jsonb_agg(x::text ORDER BY x::text COLLATE "C") FROM pg_database d,unnest(d.datacl) x WHERE d.datname=current_database()),
 (SELECT jsonb_agg(x::text ORDER BY x::text COLLATE "C") FROM pg_namespace n,unnest(n.nspacl) x WHERE n.nspname='public'),
 jsonb_object_agg(relname,shape))::text,'UTF8')),'hex') FROM shapes`

// EnableRetainedResearch also supports inspection after an interrupted commit.
// Inspection never installs, even if the locked state is completely absent.
func EnableRetainedResearch(ctx context.Context, manifest, database, address string, port int, inspect bool) (string, error) {
	refused := errors.New("retained research requires the approved Product target and private owner manifest")
	if ctx == nil || database != "product_acquisition" || address == "" || port < 1 || port > 65535 {
		return "", refused
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if privateconfig.VerifyPrivateFiles(ctx, []string{manifest}) != nil {
		return "", refused
	}
	cfg, err := readAcquisitionInitManifest(manifest, database, refused)
	if err != nil || cfg.Database.User != "acquisition_owner" || !cfg.DataServices || !cfg.Collections || !cfg.CompletionDrafts || !cfg.SupplyChain || !cfg.ShopifyChannelTrial || !cfg.ImageSets || cfg.AcquisitionPlans || cfg.SupplyMarket || cfg.SupplierReview || cfg.GoogleMerchant || cfg.OfflineRecords || cfg.AdoptedSheinDrafts || cfg.POD {
		return "", refused
	}

	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: database, MaxConnections: 1, MaxIdleConnections: 1, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return "", refused
	}
	defer platformdatabase.Close(db)
	return installRetainedResearch(ctx, db, address, port, inspect)
}

func installRetainedResearch(ctx context.Context, db *gorm.DB, address string, port int, inspect bool) (string, error) {
	var status string
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec(`SET LOCAL lock_timeout='5s'; SET LOCAL statement_timeout='25s'; SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))`).Error != nil {
			return errors.New("Product installation lock unavailable")
		}
		state, err := retainedResearchState(ctx, tx, address, port)
		if err != nil {
			return err
		}
		if inspect || state == "installed" {
			status = state
			return nil
		}
		for _, install := range []func(*gorm.DB) error{keystore.InstallSchema, jobstore.InstallSchema, keystore.InstallCustomSchema, researchstore.InstallSchema} {
			if install(tx) != nil {
				return errors.New("research base DDL failed")
			}
		}
		if tx.Exec(`GRANT CONNECT ON DATABASE product_acquisition TO data_services_runtime,product_research_runtime;
GRANT USAGE ON SCHEMA public TO data_services_runtime`).Error != nil || acquisitionstore.GrantDataServicesTables(tx) != nil || researchstore.GrantBaseRuntime(tx) != nil {
			return errors.New("research base grants failed")
		}
		state, err = retainedResearchState(ctx, tx, address, port)
		if err != nil {
			return err
		}
		if state != "installed" {
			return errors.New("research base installation incomplete")
		}
		status = "added"
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted, ReadOnly: inspect})
	if err != nil {
		if status == "added" {
			return "", errors.New("commit unconfirmed; use --check-retained-research on the same target")
		}
		return "", err
	}
	return status, nil
}

func retainedResearchState(ctx context.Context, tx *gorm.DB, address string, port int) (string, error) {
	var safe bool
	if tx.Raw(`SELECT host(inet_server_addr())=? AND inet_server_port()=? AND current_schemas(false)=ARRAY['public']::name[]
 AND pg_my_temp_schema()=0 AND (SELECT nspowner='pg_database_owner'::regrole FROM pg_namespace WHERE nspname='public')
 AND NOT EXISTS(SELECT FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE r.rolname IN ('data_services_runtime','product_research_runtime'))
 AND NOT EXISTS(SELECT FROM pg_database d CROSS JOIN LATERAL aclexplode(d.datacl) a JOIN pg_roles r ON r.oid=a.grantee WHERE d.datname<>current_database() AND r.rolname IN ('data_services_runtime','product_research_runtime'))
  AND NOT EXISTS(SELECT FROM pg_default_acl)
 AND NOT EXISTS(SELECT FROM pg_namespace WHERE nspname NOT IN ('public','information_schema') AND nspname !~ '^pg_')
 AND NOT EXISTS(SELECT FROM pg_proc WHERE pronamespace='public'::regnamespace)
 AND NOT EXISTS(SELECT FROM pg_type WHERE typnamespace='public'::regnamespace AND typrelid=0 AND typelem=0)
 AND NOT EXISTS(SELECT FROM pg_event_trigger WHERE evtenabled<>'D')
 AND (SELECT count(*)=5 FROM pg_roles r WHERE rolname IN ('acquisition_owner','source_acquisition_runtime','product_review_runtime','product_research_runtime','data_services_runtime')
 AND r.rolcanlogin AND r.rolconnlimit<>0 AND (rolvaliduntil IS NULL OR rolvaliduntil>now())
 AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
 AND NOT EXISTS(SELECT FROM pg_auth_members WHERE member=r.oid OR roleid=r.oid))`, address, port).Scan(&safe).Error != nil || !safe || verifyShopifyPreparationOwner(tx, "product_acquisition", "acquisition_owner") != nil {
		return "", errors.New("Product target, roles or default privileges differ")
	}
	caps := acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true, SupplyChain: true, ShopifyChannelTrial: true, ImageSets: true}
	if acquisitionstore.VerifyShopifyChannelGrantBoundary(ctx, tx) != nil || acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, caps) != nil {
		return "", errors.New("retained Product or Shopify permissions differ")
	}
	var footprint string
	if tx.Raw(retainedCatalog).Scan(&footprint).Error != nil {
		return "", errors.New("cannot inspect retained catalog")
	}
	switch footprint {
	case retainedBefore:
		return "absent", nil
	case retainedAfter:
		if acquisitionstore.VerifyDataServicesOwnerPermissions(ctx, tx, false) != nil || researchstore.VerifySchema(ctx, tx) != nil || researchstore.VerifyOwnerPermissions(ctx, tx) != nil {
			return "", errors.New("research schema or runtime permissions differ")
		}
		return "installed", nil
	default:
		return "", fmt.Errorf("retained schema or ACL differs: %s", footprint)
	}
}
