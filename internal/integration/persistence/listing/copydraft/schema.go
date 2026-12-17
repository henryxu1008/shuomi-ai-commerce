package copydraftpersistence

import (
	"context"

	"errors"
	"gorm.io/gorm"
)

const Table = "listing_target_copy_draft_revisions"
const qualified = "public." + Table

// Columns describes the retained row layout, not its business content.
const Columns = `organization_id,actor_id,member_id,item_id,product_key,platform,store_id,market,language,
	id,command_key,input_hash,target_proof,source_receipt_id,source_version,revision,origin_json,content_json,origin_hash,content_hash,created_at`

var errSchemaUnavailable = errors.New("copy draft storage schema unavailable")

const schema = `CREATE TABLE IF NOT EXISTS public.listing_target_copy_draft_revisions(
 organization_id varchar(128) NOT NULL,actor_id varchar(128) NOT NULL,member_id varchar(128) NOT NULL,
 item_id uuid NOT NULL,product_key varchar(128) NOT NULL,store_id uuid NOT NULL,
 platform varchar(16) NOT NULL CHECK(platform='walmart'),
 market varchar(24) NOT NULL CHECK(market='walmart-us'),
 language varchar(24) NOT NULL CHECK(language='en-US'),
 id uuid NOT NULL, command_key uuid NOT NULL,
 input_hash varchar(64) NOT NULL CHECK(input_hash ~ '^[0-9a-f]{64}$'),
 target_proof varchar(64) NOT NULL CHECK(target_proof ~ '^[0-9a-f]{64}$'),
 source_receipt_id uuid NOT NULL, source_version bigint NOT NULL CHECK(source_version>0),
 revision bigint NOT NULL CHECK(revision BETWEEN 1 AND 9007199254740991),
 origin_json jsonb NOT NULL CHECK(jsonb_typeof(origin_json)='object' AND octet_length(origin_json::text)<=4096),
 content_json jsonb NOT NULL CHECK(jsonb_typeof(content_json)='object' AND octet_length(content_json::text)<=65536),
 origin_hash varchar(64) NOT NULL CHECK(origin_hash ~ '^[0-9a-f]{64}$'),
 content_hash varchar(64) NOT NULL CHECK(content_hash ~ '^[0-9a-f]{64}$'),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(organization_id,actor_id,member_id,item_id,product_key,platform,store_id,market,language,revision),
 UNIQUE(organization_id,actor_id,member_id,command_key),
 UNIQUE(organization_id,actor_id,member_id,id),
 FOREIGN KEY(organization_id,actor_id,item_id) REFERENCES public.product_collection_items(organization_id,actor_id,id),
 FOREIGN KEY(organization_id,product_key,source_version) REFERENCES public.product_snapshot_versions(tenant_id,product_key,version),
 FOREIGN KEY(organization_id,source_receipt_id) REFERENCES public.listing_submission_official_receipts(organization_id,attempt_id)
)`

// InstallSchema is a schema owner operation. Application assembly only verifies.
func InstallSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return errSchemaUnavailable
	}
	return db.Exec(schema).Error
}

const verify = `WITH expected(kind,columns,reference,reference_columns) AS (VALUES
 ('p',ARRAY['organization_id','actor_id','member_id','item_id','product_key','platform','store_id','market','language','revision'],NULL::text,NULL::text[]),
 ('u',ARRAY['organization_id','actor_id','member_id','command_key'],NULL,NULL),
 ('u',ARRAY['organization_id','actor_id','member_id','id'],NULL,NULL),
 ('f',ARRAY['organization_id','actor_id','item_id'],'product_collection_items',ARRAY['organization_id','actor_id','id']),
 ('f',ARRAY['organization_id','product_key','source_version'],'product_snapshot_versions',ARRAY['tenant_id','product_key','version']),
 ('f',ARRAY['organization_id','source_receipt_id'],'listing_submission_official_receipts',ARRAY['organization_id','attempt_id'])
) SELECT NOT EXISTS (SELECT 1 FROM expected e WHERE NOT EXISTS(SELECT 1 FROM pg_constraint c
 WHERE c.conrelid=to_regclass('public.listing_target_copy_draft_revisions') AND c.contype::text=e.kind AND c.convalidated AND NOT c.condeferrable
 AND ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(id,pos) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.id ORDER BY k.pos)=e.columns
 AND (e.reference IS NULL OR (c.confrelid=to_regclass('public.'||e.reference)
 AND ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(id,pos) JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.id ORDER BY k.pos)=e.reference_columns))))`

func VerifySchema(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errSchemaUnavailable
	}
	var ready bool
	if db.WithContext(ctx).Exec("SELECT "+Columns+" FROM "+qualified+" LIMIT 0").Error != nil ||
		db.WithContext(ctx).Raw(verify).Scan(&ready).Error != nil || !ready {
		return errSchemaUnavailable
	}
	return nil
}
