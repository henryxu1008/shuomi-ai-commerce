package officialpersistence

import (
	"context"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
	"strings"
)

var OfficialTables = []string{"listing_submission_official_intents", "listing_submission_official_receipts", WalmartSKUStateTable, WalmartObservationTable}

func InstallOfficialSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return submission.ErrExecutionUnavailable
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS listing_submission_official_intents (
 organization_id varchar(128) NOT NULL, actor_id varchar(128) NOT NULL, member_id varchar(128) NOT NULL,
 intent_key varchar(128) NOT NULL, record_id uuid NOT NULL, kind varchar(16) NOT NULL CHECK(kind IN ('publish','image','global_create','shelf_on','shopify_release','shopify_request','shopify_activate','shopify_channel')),
 input_hash varchar(64) NOT NULL CHECK(input_hash ~ '^[0-9a-f]{64}$'), body_hash varchar(64) NOT NULL CHECK(body_hash ~ '^[0-9a-f]{64}$'), body_json jsonb NOT NULL,
 PRIMARY KEY(organization_id,intent_key),
 FOREIGN KEY(organization_id,actor_id,record_id) REFERENCES listing_target_records(organization_id,actor_id,id));
CREATE TABLE IF NOT EXISTS listing_submission_official_receipts (
 organization_id varchar(128) NOT NULL, actor_id varchar(128) NOT NULL, member_id varchar(128) NOT NULL,
 attempt_id uuid NOT NULL, intent_key varchar(128) NOT NULL, store_id uuid NOT NULL, subject_id varchar(128) NOT NULL,
 kind varchar(16) NOT NULL CHECK(kind IN ('publish','image','global_create','shelf_on','shopify_release','shopify_request','shopify_activate','shopify_channel')), body_hash varchar(64) NOT NULL CHECK(body_hash ~ '^[0-9a-f]{64}$'), body_json jsonb NOT NULL,
 PRIMARY KEY(organization_id,attempt_id),
 FOREIGN KEY(organization_id,intent_key) REFERENCES listing_submission_official_intents(organization_id,intent_key),
 FOREIGN KEY(organization_id,attempt_id) REFERENCES listing_submission_execution_attempts(organization_id,attempt_id));
CREATE UNIQUE INDEX IF NOT EXISTS listing_submission_official_permanent_effect ON listing_submission_official_receipts(organization_id,store_id,subject_id) WHERE subject_id NOT LIKE 'temu-local-image-v2-%' AND subject_id NOT LIKE 'walmart-offer-us-%';`).Error; err != nil {
		return err
	}
	return installWalmartSchema(db)
}
func VerifyOfficialSchema(ctx context.Context, db *gorm.DB) error {
	return verifyOfficialSchema(ctx, db, false)
}

func VerifyShopifyChannelSchema(ctx context.Context, db *gorm.DB) error {
	if err := submissionstore.VerifyShopifyChannelSchema(ctx, db); err != nil {
		return submissionstore.SchemaFailure(err)
	}
	enabled, err := shopifyguard.ChannelSchemaReady(ctx, db)
	if err != nil || !enabled {
		return submissionstore.SchemaFailure(err)
	}
	return verifyOfficialSchema(ctx, db, true)
}

func verifyOfficialSchema(ctx context.Context, db *gorm.DB, requireChannel bool) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return submission.ErrExecutionUnavailable
	}
	if err := submissionstore.VerifySchema(ctx, db); err != nil {
		return submissionstore.SchemaFailure(err)
	}
	if err := recordstore.VerifySchema(ctx, db); err != nil {
		return submissionstore.SchemaFailure(err)
	}
	for _, query := range []string{
		"SELECT organization_id,actor_id,member_id,intent_key,record_id,kind,input_hash,body_hash,body_json FROM listing_submission_official_intents LIMIT 0",
		"SELECT organization_id,actor_id,member_id,attempt_id,intent_key,store_id,subject_id,kind,body_hash,body_json FROM listing_submission_official_receipts LIMIT 0",
	} {
		if err := db.WithContext(ctx).Exec(query).Error; err != nil {
			return submissionstore.SchemaFailure(err)
		}
	}
	var kinds []struct {
		Name       string
		Valid      bool
		Relation   string
		Definition string
	}
	if err := db.WithContext(ctx).Raw(`SELECT c.conrelid::regclass::text AS relation,c.conname AS name,c.convalidated AND NOT c.condeferrable AS valid, pg_get_constraintdef(c.oid) AS definition FROM pg_constraint c
 WHERE c.conrelid IN (to_regclass('listing_submission_official_intents'),to_regclass('listing_submission_official_receipts'))
 AND c.contype='c' AND EXISTS(SELECT FROM pg_attribute a WHERE a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey) AND a.attname='kind')`).Scan(&kinds).Error; err != nil {
		return submissionstore.SchemaFailure(err)
	}
	const legacyKindCheck = `CHECK (((kind)::text = ANY ((ARRAY['publish'::character varying, 'image'::character varying, 'global_create'::character varying, 'shelf_on'::character varying])::text[])))`
	channelKindCheck := `CHECK (((kind)::text = ANY ((ARRAY['publish'::character varying, 'image'::character varying, 'global_create'::character varying, 'shelf_on'::character varying, 'shopify_release'::character varying, 'shopify_request'::character varying, 'shopify_activate'::character varying, 'shopify_channel'::character varying])::text[])))`
	delivery, err := shopifyguard.DeliveryInstalled(db.WithContext(ctx))
	if err != nil {
		return submissionstore.SchemaFailure(err)
	}
	if delivery {
		channelKindCheck = strings.Replace(channelKindCheck, "'shopify_channel'::character varying", "'shopify_channel'::character varying, 'shopify_repair'::character varying", 1)
	}
	legacy, channel := map[string]bool{}, map[string]bool{}
	if len(kinds) != 2 {
		return submission.ErrExecutionUnavailable
	}
	for _, c := range kinds {
		if !c.Valid || c.Name != strings.TrimPrefix(c.Relation, "public.")+"_kind_check" {
			return submission.ErrExecutionUnavailable
		}
		if pgschema.SchemaConstraintEqual(c.Definition, legacyKindCheck) {
			legacy[c.Relation] = true
		}
		if pgschema.SchemaConstraintEqual(c.Definition, channelKindCheck) {
			channel[c.Relation] = true
		}
	}
	if len(channel) != 2 && (requireChannel || len(legacy) != 2) {
		return submission.ErrExecutionUnavailable
	}
	var ready bool
	err = db.WithContext(ctx).Raw(`WITH expected(relation,kind,columns,reference,reference_columns) AS (VALUES
 ('listing_submission_official_intents','p',ARRAY['organization_id','intent_key'],NULL::text,NULL::text[]),
 ('listing_submission_official_intents','f',ARRAY['organization_id','actor_id','record_id'],'listing_target_records',ARRAY['organization_id','actor_id','id']),
 ('listing_submission_official_receipts','p',ARRAY['organization_id','attempt_id'],NULL,NULL),

 ('listing_submission_official_receipts','f',ARRAY['organization_id','intent_key'],'listing_submission_official_intents',ARRAY['organization_id','intent_key']),
 ('listing_submission_official_receipts','f',ARRAY['organization_id','attempt_id'],'listing_submission_execution_attempts',ARRAY['organization_id','attempt_id'])
 ) SELECT NOT EXISTS(SELECT 1 FROM expected e WHERE NOT EXISTS(SELECT 1 FROM pg_constraint c
 WHERE c.conrelid=to_regclass(e.relation) AND c.contype::text=e.kind AND c.convalidated AND NOT c.condeferrable
 AND ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY AS k(id,position)
 JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.id ORDER BY k.position)=e.columns
 AND (e.reference IS NULL OR (c.confrelid=to_regclass(e.reference)
 AND ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY AS k(id,position)
 JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.id ORDER BY k.position)=e.reference_columns))))`).Scan(&ready).Error
	if err != nil || !ready {
		return submissionstore.SchemaFailure(err)
	}
	// Only native local image receipts may have multiple generations. A fresh
	// schema must retain the exact permanent-effect index and reject the old
	// unconditional unique constraint, which would make G4 renewal unusable.
	err = db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_index i
 WHERE i.indrelid=to_regclass('listing_submission_official_receipts') AND i.indisunique AND i.indisvalid AND NOT i.indisprimary
 AND ARRAY(SELECT a.attname::text FROM unnest(i.indkey) WITH ORDINALITY AS k(id,position)
 JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=k.id ORDER BY k.position)=ARRAY['organization_id','store_id','subject_id']
 AND pg_get_expr(i.indpred,i.indrelid)=?) AND NOT EXISTS(SELECT 1 FROM pg_constraint c
 WHERE c.conrelid=to_regclass('listing_submission_official_receipts') AND c.contype='u'
 AND ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY AS k(id,position)
 JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.id ORDER BY k.position)=ARRAY['organization_id','store_id','subject_id'])`, `(((subject_id)::text !~~ 'temu-local-image-v2-%'::text) AND ((subject_id)::text !~~ 'walmart-offer-us-%'::text))`).Scan(&ready).Error
	if err != nil || !ready {
		return submissionstore.SchemaFailure(err)
	}
	return verifyWalmartSchema(ctx, db)
}
