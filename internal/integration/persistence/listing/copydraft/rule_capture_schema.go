package copydraftpersistence

import (
	"context"
	"gorm.io/gorm"
)

const RuleCaptureTable = "listing_walmart_copy_rule_evidence"
const RuleCaptureColumns = `organization_id,actor_id,member_id,command_key,phase,claim_sequence,record_id,target_id,lineage_hash,draft_id,revision,
 product_type,spec_version,binding_hash,input_hash,state,created_at,observed_at,rule_hash,raw_hash,header_json,schema_bytes`

// Called only on the isolated Listing schema-owner connection. Serving code
// verifies but cannot create or modify the append-only table.
func InstallRuleCaptureSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return errSchemaUnavailable
	}
	return db.Exec(ruleCaptureSchema).Error
}

const ruleCaptureSchema = `CREATE TABLE IF NOT EXISTS public.listing_walmart_copy_rule_evidence(
 organization_id varchar(128) NOT NULL,actor_id varchar(128) NOT NULL,member_id varchar(128) NOT NULL,
 command_key uuid NOT NULL,phase smallint NOT NULL,claim_sequence bigint NOT NULL CHECK(claim_sequence>0),record_id uuid NOT NULL,target_id uuid NOT NULL,
 lineage_hash varchar(64) NOT NULL CHECK(lineage_hash ~ '^[0-9a-f]{64}$'),draft_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision BETWEEN 1 AND 9007199254740990),
 product_type varchar(200) NOT NULL CHECK(octet_length(product_type) BETWEEN 1 AND 200),
 spec_version varchar(128) NOT NULL CHECK(octet_length(spec_version) BETWEEN 1 AND 128),
 binding_hash varchar(64) NOT NULL CHECK(binding_hash ~ '^[0-9a-f]{64}$'),
 input_hash varchar(64) NOT NULL CHECK(input_hash ~ '^[0-9a-f]{64}$'),
 state varchar(16) NOT NULL,created_at timestamptz NOT NULL,
 observed_at timestamptz,rule_hash varchar(64),raw_hash varchar(64),header_json jsonb,schema_bytes bytea,
 PRIMARY KEY(organization_id,actor_id,member_id,command_key,phase),
 UNIQUE(organization_id,actor_id,member_id,record_id,phase),
 UNIQUE(organization_id,actor_id,member_id,target_id,lineage_hash,claim_sequence,phase),
 FOREIGN KEY(organization_id,actor_id,member_id,draft_id) REFERENCES public.listing_target_copy_draft_revisions(organization_id,actor_id,member_id,id),
 CHECK((state='pending' AND phase=0) OR (state IN ('stored','not_saved') AND phase=1)),
 CHECK((state='stored' AND observed_at IS NOT NULL AND observed_at<=created_at
   AND rule_hash IS NOT NULL AND rule_hash ~ '^[0-9a-f]{64}$' AND raw_hash IS NOT NULL AND raw_hash ~ '^[0-9a-f]{64}$'
   AND header_json IS NOT NULL AND jsonb_typeof(header_json)='object' AND octet_length(header_json::text)<=4096
   AND schema_bytes IS NOT NULL AND octet_length(schema_bytes) BETWEEN 1 AND 2097152)
 OR (state<>'stored' AND observed_at IS NULL AND rule_hash IS NULL AND raw_hash IS NULL AND header_json IS NULL AND schema_bytes IS NULL))
);
CREATE INDEX IF NOT EXISTS listing_walmart_copy_evidence_latest ON public.listing_walmart_copy_rule_evidence
 (organization_id,actor_id,member_id,target_id,lineage_hash,product_type,claim_sequence DESC) WHERE state='stored';
CREATE INDEX IF NOT EXISTS listing_walmart_copy_evidence_active ON public.listing_walmart_copy_rule_evidence
 (organization_id,actor_id,member_id,target_id,lineage_hash,claim_sequence DESC) WHERE phase=0;`

const verifyRuleCapture = `WITH expected(kind,columns,reference,reference_columns) AS (VALUES
 ('p',ARRAY['organization_id','actor_id','member_id','command_key','phase'],NULL::text,NULL::text[]),
 ('u',ARRAY['organization_id','actor_id','member_id','record_id','phase'],NULL,NULL),
 ('u',ARRAY['organization_id','actor_id','member_id','target_id','lineage_hash','claim_sequence','phase'],NULL,NULL),
 ('f',ARRAY['organization_id','actor_id','member_id','draft_id'],'listing_target_copy_draft_revisions',ARRAY['organization_id','actor_id','member_id','id'])
) SELECT NOT EXISTS (SELECT 1 FROM expected e WHERE NOT EXISTS(SELECT 1 FROM pg_constraint c
 WHERE c.conrelid=to_regclass('public.listing_walmart_copy_rule_evidence') AND c.contype::text=e.kind AND c.convalidated AND NOT c.condeferrable
 AND ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(id,pos) JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.id ORDER BY k.pos)=e.columns
 AND (e.reference IS NULL OR (c.confrelid=to_regclass('public.'||e.reference)
 AND ARRAY(SELECT a.attname::text FROM unnest(c.confkey) WITH ORDINALITY k(id,pos) JOIN pg_attribute a ON a.attrelid=c.confrelid AND a.attnum=k.id ORDER BY k.pos)=e.reference_columns))))`

func VerifyRuleCaptureSchema(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errSchemaUnavailable
	}
	var ready bool
	if db.WithContext(ctx).Exec("SELECT "+RuleCaptureColumns+" FROM public."+RuleCaptureTable+" LIMIT 0").Error != nil ||
		db.WithContext(ctx).Raw(verifyRuleCapture).Scan(&ready).Error != nil || !ready {
		return errSchemaUnavailable
	}
	return nil
}

// Fail closed on an owner or a widened runtime role. Column UPDATE is also
// unacceptable, even when UPDATE is absent at the table level.
func VerifyRuleCaptureRuntime(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errSchemaUnavailable
	}
	const table = "public." + RuleCaptureTable
	var ok bool
	if db.WithContext(ctx).Raw(`SELECT has_table_privilege(current_user,c.oid,'SELECT') AND has_table_privilege(current_user,c.oid,'INSERT')
 AND NOT has_table_privilege(current_user,c.oid,'DELETE,TRUNCATE,TRIGGER,REFERENCES')
 AND NOT has_any_column_privilege(current_user,c.oid,'UPDATE')
 AND NOT pg_has_role(current_user,c.relowner,'MEMBER')
 AND NOT pg_has_role(session_user,c.relowner,'MEMBER')
 FROM pg_catalog.pg_class c WHERE c.oid=pg_catalog.to_regclass(?) AND c.relkind='r'`, table).Row().Scan(&ok) != nil || !ok {
		return errSchemaUnavailable
	}
	return nil
}
