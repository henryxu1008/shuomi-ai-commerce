package shopifyguard

import (
	"context"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
)

const openDispatchIndex = "CREATE INDEX listing_shopify_dispatches_open ON public.listing_shopify_dispatches USING btree (organization_id, shop_key, generation) WHERE (NOT response_observed)"

// CheckRetainedChannelHistory fences the actual writers for the caller's
// remaining Product transaction. An official intent can precede its attempt.
// NOWAIT avoids deadlocking a staged writer that already holds a target lock.
func CheckRetainedChannelHistory(tx *gorm.DB) error {
	if tx == nil {
		return ErrUnavailable
	}
	if _, open := tx.Statement.ConnPool.(gorm.TxCommitter); !open {
		return ErrUnavailable
	}
	if err := tx.Exec(`LOCK TABLE ONLY public.listing_submission_execution_attempts,
		ONLY public.listing_submission_target_fences, ONLY public.listing_submission_official_intents,
		ONLY public.listing_submission_official_receipts, ONLY public.listing_target_records,
		ONLY public.listing_preparation_targets IN SHARE ROW EXCLUSIVE MODE NOWAIT`).Error; err != nil {
		return ErrUnavailable
	}
	var prior bool
	if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM public.listing_submission_execution_attempts
			WHERE lower(platform)='shopify' OR lower(action) LIKE '%shopify%')
		OR EXISTS (SELECT 1 FROM public.listing_submission_target_fences WHERE lower(platform)='shopify')
		OR EXISTS (SELECT 1 FROM public.listing_preparation_targets WHERE site='shopify')
		OR EXISTS (SELECT 1 FROM public.listing_target_records
			WHERE site='shopify' OR body_json#>>'{merchant,platform}'='shopify'
			OR coalesce(body_json#>>'{merchant,shopify,shopKey}','')<>'')
		OR EXISTS (SELECT 1 FROM public.listing_submission_official_intents
			WHERE starts_with(kind,'shopify_') OR body_json->>'kind' IS DISTINCT FROM kind
			OR coalesce(lower(body_json#>>'{target,Platform}'),'') IN ('','shopify')
			OR body_json#>>'{binding,platform}'='shopify' OR body_json->'shopifyChannel' IS NOT NULL)
		OR EXISTS (SELECT 1 FROM public.listing_submission_official_receipts r
			LEFT JOIN public.listing_submission_execution_attempts a USING (organization_id,attempt_id)
			WHERE starts_with(r.kind,'shopify_') OR r.body_json->>'kind' IS DISTINCT FROM r.kind
			OR coalesce(lower(r.body_json#>>'{target,Platform}'),'') IN ('','shopify')
			OR a.platform IS DISTINCT FROM r.body_json#>>'{target,Platform}'
			OR r.body_json#>>'{binding,platform}'='shopify' OR r.body_json->'shopify' IS NOT NULL OR r.body_json->'shopifyChannel' IS NOT NULL)`).
		Scan(&prior).Error; err != nil || prior {
		return ErrConflict
	}
	return nil
}

// InstallChannelSchema uses the Product caller's transaction. The attempts
// lock protects the original no-history check even in the isolated caller.
func InstallChannelSchema(tx *gorm.DB) error {
	if tx == nil || tx.Dialector.Name() != "postgres" {
		return ErrUnavailable
	}
	if _, open := tx.Statement.ConnPool.(gorm.TxCommitter); !open {
		return ErrUnavailable
	}
	if err := tx.Exec("LOCK TABLE public.listing_submission_execution_attempts IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
		return ErrUnavailable
	}
	var prior bool
	if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM public.listing_submission_execution_attempts WHERE platform='shopify')").Row().Scan(&prior); err != nil {
		return ErrUnavailable
	}
	if prior {
		return ErrConflict
	}
	return tx.Exec(`CREATE TABLE public.listing_shopify_frozen_generations (
		id uuid PRIMARY KEY, organization_id text NOT NULL, shop_key uuid NOT NULL, generation bigint NOT NULL CHECK(generation>0),
		source_keys jsonb NOT NULL CHECK(jsonb_typeof(source_keys)='array'), sealed_locally boolean NOT NULL,
		UNIQUE(organization_id,shop_key,generation));
		CREATE TABLE public.listing_shopify_restricted_sources (
		organization_id text NOT NULL, source_key text NOT NULL, PRIMARY KEY(organization_id,source_key));
		CREATE TABLE public.listing_shopify_dispatches (
		organization_id text NOT NULL, shop_key uuid NOT NULL, generation bigint NOT NULL CHECK(generation>0),
		attempt_id uuid NOT NULL, epoch bigint NOT NULL CHECK(epoch>0), response_observed boolean NOT NULL DEFAULT false,
		PRIMARY KEY(organization_id,attempt_id));` + openDispatchIndex).Error
}

type channelTableContract struct {
	name        string
	columns     string
	constraints []string
}

// ChannelSchemaReady distinguishes an absent group from partial or drifting
// protection. It is for assembly and maintenance, outside the send hot path.
func DeliveryInstalled(db *gorm.DB) (bool, error) {
	var enabled bool
	err := db.Raw("SELECT EXISTS(SELECT FROM pg_attribute WHERE attrelid=to_regclass('public.listing_shopify_dispatches') AND attname='delivery_response_v1' AND NOT attisdropped)").Row().Scan(&enabled)
	return enabled, err
}

func ChannelSchemaReady(ctx context.Context, db *gorm.DB) (bool, error) {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return false, ErrUnavailable
	}
	db = db.WithContext(ctx)
	ready, err := installed(db)
	if err != nil {
		return false, err
	}
	var indexExists bool
	if err := db.Raw("SELECT to_regclass('public.listing_shopify_dispatches_open') IS NOT NULL").Scan(&indexExists).Error; err != nil || ready != indexExists {
		return false, ErrUnavailable
	}
	if !ready {
		return false, nil
	}
	delivery, err := DeliveryInstalled(db)
	if err != nil {
		return false, err
	}
	for _, table := range []channelTableContract{
		{commandTable, "id:uuid:,organization_id:text:,shop_key:uuid:,generation:bigint:,source_keys:jsonb:,sealed_locally:boolean:",
			[]string{"PRIMARY KEY (id)", "UNIQUE (organization_id, shop_key, generation)", "CHECK (generation > 0)", "CHECK (jsonb_typeof(source_keys) = 'array'::text)"}},
		{sourceTable, "organization_id:text:,source_key:text:",
			[]string{"PRIMARY KEY (organization_id, source_key)"}},
		{dispatchTable, "organization_id:text:,shop_key:uuid:,generation:bigint:,attempt_id:uuid:,epoch:bigint:,response_observed:boolean:false",
			[]string{"PRIMARY KEY (organization_id, attempt_id)", "CHECK (generation > 0)", "CHECK (epoch > 0)"}},
	} {
		if delivery && table.name == dispatchTable {
			table.columns += ",delivery_response_v1:jsonb:"
		}
		if err := verifyChannelTable(db, table); err != nil {
			return false, fmt.Errorf("%s: %w", table.name, err)
		}
	}
	var definition string
	if err := db.Raw(`SELECT pg_get_indexdef(i.indexrelid) FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid
		WHERE i.indexrelid=to_regclass('public.listing_shopify_dispatches_open')
		AND i.indrelid=to_regclass(?) AND c.relkind='i' AND i.indisvalid AND i.indisready AND i.indislive`, dispatchTable).
		Row().Scan(&definition); err != nil || !pgschema.SchemaIndexEqual(definition, openDispatchIndex) {
		return false, ErrUnavailable
	}
	return true, nil
}

func verifyChannelTable(db *gorm.DB, table channelTableContract) error {
	var valid bool
	if err := db.Raw(`SELECT c.relkind='r' AND c.relpersistence='p'
		AND c.relowner=(SELECT relowner FROM pg_class WHERE oid=to_regclass('public.listing_submission_execution_attempts'))
		AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity
		AND NOT EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid=c.oid OR inhparent=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_rewrite WHERE ev_class=c.oid)
		AND (SELECT string_agg(a.attname||':'||format_type(a.atttypid,a.atttypmod)||':'||coalesce(pg_get_expr(d.adbin,d.adrelid),''),',' ORDER BY a.attnum)
			FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
			WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped)=?
		AND NOT EXISTS (SELECT 1 FROM pg_attribute a LEFT JOIN pg_type t ON t.oid=a.atttypid WHERE a.attrelid=c.oid AND a.attnum>0 AND
			(a.attisdropped OR t.oid IS NULL OR a.attnotnull=(a.attname='delivery_response_v1') OR a.attidentity<>'' OR a.attgenerated<>'' OR a.attcollation<>t.typcollation))
		AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid=c.oid
			AND NOT (c.oid=to_regclass('public.listing_shopify_dispatches')
				AND i.indexrelid IS NOT DISTINCT FROM to_regclass('public.listing_shopify_dispatches_open'))
			AND NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.conindid=i.indexrelid AND k.contype IN ('p','u')))
		FROM pg_class c WHERE c.oid=to_regclass(?)`, table.columns, table.name).Scan(&valid).Error; err != nil || !valid {
		return ErrUnavailable
	}
	var constraints []struct {
		Definition string
		Valid      bool
	}
	if err := db.Raw(`SELECT pg_get_constraintdef(k.oid) AS definition,
		k.convalidated AND NOT k.condeferrable AND NOT k.condeferred AND k.conislocal
		AND (k.contype NOT IN ('p','u') OR (i.indisvalid AND i.indisready AND i.indislive AND i.indisunique AND i.indimmediate)) AS valid
		FROM pg_constraint k LEFT JOIN pg_index i ON i.indexrelid=k.conindid
		WHERE k.conrelid=to_regclass(?)`, table.name).Scan(&constraints).Error; err != nil || len(constraints) != len(table.constraints) {
		return ErrUnavailable
	}
	for _, wanted := range table.constraints {
		found := false
		for _, actual := range constraints {
			if actual.Valid && pgschema.SchemaConstraintEqual(actual.Definition, wanted) {
				found = true
				break
			}
		}
		if !found {
			return ErrUnavailable
		}
	}
	return nil
}
