package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"runtime"

	"github.com/jackc/pgx/v5"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
)

type dbConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
}
type trialConfig struct {
	Identity                   struct{ IssuerURL string }
	ProductAcquisitionDatabase dbConfig
	CommercialOwnerDatabase    dbConfig
	ProductAgent               struct{ Database dbConfig }
	ImageAgent                 struct {
		Database                           dbConfig
		TemporalAddress, TemporalNamespace string
	}
}

func (a appPolicy) loadApplication() (*trialConfig, error) {
	path := a.ConfigFile
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) || info.Size() > 2<<20 {
		return nil, errors.New("private application config did not pass admission")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("cannot read private application config")
	}
	var cfg trialConfig
	if json.Unmarshal(data, &cfg) != nil {
		return nil, errors.New("invalid private application config")
	}
	if cfg.Identity.IssuerURL != a.IdentityIssuer || cfg.ImageAgent.TemporalAddress != a.TemporalAddress ||
		cfg.ImageAgent.TemporalNamespace != a.TemporalNamespace {
		return nil, errors.New("application config and startup issuer/Temporal policy disagree")
	}
	return &cfg, nil
}

func (d dbConfig) validate(database, role string, port int) error {
	ip, err := netip.ParseAddr(d.Host)
	if err != nil || !ip.IsLoopback() || d.Port != port || d.Database != database || d.User != role || d.Password == "" {
		return fmt.Errorf("retained %s database target or runtime role changed", database)
	}
	return nil
}

func (d dbConfig) check(ctx context.Context, database, role string, port int, fn func(pgx.Tx) error) error {
	if err := d.validate(database, role, port); err != nil {
		return err
	}
	cfg, err := pgx.ParseConfig("postgres://retained@127.0.0.1/postgres?sslmode=disable&connect_timeout=3")
	if err != nil {
		return errors.New("database driver configuration unavailable")
	}
	cfg.Host, cfg.Port = d.Host, uint16(d.Port)
	cfg.Database, cfg.User, cfg.Password = d.Database, d.User, d.Password
	cfg.RuntimeParams = map[string]string{"default_transaction_read_only": "on", "statement_timeout": "5000", "application_name": "retained-startup"}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("%s read-only connection unavailable", database)
	}
	defer conn.Close(ctx)
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return fmt.Errorf("%s read-only transaction unavailable", database)
	}
	defer tx.Rollback(ctx)
	var identityOK bool
	if err := tx.QueryRow(ctx, "SELECT current_user=$1 AND current_database()=$2 AND current_setting('transaction_read_only')='on'", role, database).Scan(&identityOK); err != nil || !identityOK {
		return fmt.Errorf("%s read-only identity was not verified", database)
	}
	return fn(tx)
}

func noRows(ctx context.Context, tx pgx.Tx, capability string, queries ...string) error {
	for _, query := range queries {
		var count int64
		if tx.QueryRow(ctx, query).Scan(&count) != nil {
			return fmt.Errorf("%s guard unavailable", capability)
		}
		if count != 0 {
			return fmt.Errorf("%s has unfinished work", capability)
		}
	}
	return nil
}

func checkListingAttempts(ctx context.Context, tx pgx.Tx) error {
	var pending bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
	    SELECT 1 FROM public.listing_submission_execution_attempts
	    WHERE (status = ANY($1::text[]) AND finished_at IS NOT NULL) IS NOT TRUE
	)`, submission.TerminalExecutionStatuses()).Scan(&pending)
	if err != nil {
		return errors.New("listing and acquisition guard unavailable")
	}
	if pending {
		return errors.New("listing and acquisition has unfinished work")
	}
	return nil
}

func checkPreparationBatches(ctx context.Context, tx pgx.Tx) error {
	// Unknown is terminal for display and progress, but it is not evidence
	// that a cancelled operation drained without unverified external effects.
	definiteItems := []string{
		preparation.ItemSucceeded, preparation.ItemMissing, preparation.ItemReview,
		preparation.ItemDenied, preparation.ItemFailed, preparation.ItemCancelled,
	}
	var pending bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
	    SELECT 1 FROM public.listing_preparation_operations op
	    WHERE (
	        op.status = $1 OR (
	            op.status = $2 AND op.execution IN ('pending', 'started')
	            AND op.item_count > 0 AND op.completed_count = op.item_count
	            AND (
	                SELECT count(*) = op.item_count
	                  AND bool_and((item.member_id = op.member_id AND item.status = ANY($3::text[])) IS TRUE)
	                FROM public.listing_preparation_operation_items item
	                WHERE item.organization_id = op.organization_id
	                  AND item.actor_id = op.actor_id AND item.operation_id = op.id
	            )
	        )
	    ) IS NOT TRUE
	)`, preparation.OperationCompleted, preparation.OperationCancelled, definiteItems).Scan(&pending)
	if err != nil {
		return errors.New("listing preparation guard unavailable")
	}
	if pending {
		return errors.New("listing preparation has unfinished work")
	}
	return nil
}

func checkImageSlotEffects(ctx context.Context, tx pgx.Tx) error {
	// The store serializes a zero quote for the unbudgeted provider path.
	emptyQuote, err := json.Marshal(imageagent.SlotUsageQuote{})
	if err != nil {
		return errors.New("image work guard unavailable")
	}
	var pending bool
	err = tx.QueryRow(ctx, `WITH facts AS (
	    SELECT *,
	        COALESCE(octet_length(generation_fact_json),0) = 0 AS no_generation_fact,
	        CASE WHEN octet_length(generation_fact_json) > 0
	            THEN convert_from(generation_fact_json,'UTF8')::jsonb->>'State' END AS generation_state,
	        CASE WHEN octet_length(published_json) > 0
	            THEN convert_from(published_json,'UTF8')::jsonb END AS published,
	        (
	            budget_status = '' AND COALESCE(usage_quote_fingerprint,'') = ''
	            AND CASE WHEN octet_length(usage_quote_json) > 0
	                THEN convert_from(usage_quote_json,'UTF8')::jsonb = $7::jsonb ELSE true END
	            AND COALESCE(octet_length(usage_receipt_json),0) = 0
	            AND budget_settled_at IS NULL AND budget_released_at IS NULL AND budget_unknown_at IS NULL
	        ) AS unbudgeted
	    FROM public.image_agent_v3_slot_external_effects
	)
	SELECT EXISTS (
	    SELECT 1 FROM facts
	    WHERE (
	        (phase = $1 AND (
	            (budget_status = $3 AND generation_state = $5) OR (
	                unbudgeted AND (no_generation_fact OR generation_state = $5)
	                AND published_at IS NOT NULL AND COALESCE(publication_fingerprint,'') <> ''
	                AND length(COALESCE(result_fingerprint,'')) = 64
	                AND published->>'slot_id' = slot_id AND published->>'attempt' = attempt::text
	                AND CASE WHEN jsonb_typeof(published->'candidates') = 'array'
	                    THEN jsonb_array_length(published->'candidates') > 0 ELSE false END
	            )
	        )) OR (phase = $2 AND (
	            (budget_status = $4 AND generation_state = $6) OR (
	                unbudgeted AND (no_generation_fact OR generation_state = $6)
	                AND published_at IS NULL AND published IS NULL
	                AND COALESCE(result_fingerprint,'') = '' AND COALESCE(publication_fingerprint,'') = ''
	            )
	        ))
	    ) IS NOT TRUE
	)`, imageagent.SlotEffectV3PublicationComplete, imageagent.SlotEffectV3ProviderNotDispatched,
		imageagent.SlotBudgetCommitted, imageagent.SlotBudgetReleased, imageagent.GenerationSucceeded,
		imageagent.GenerationNoEffect, string(emptyQuote)).Scan(&pending)
	if err != nil {
		return errors.New("image work guard unavailable")
	}
	if pending {
		return errors.New("image work has unfinished work")
	}
	return nil
}

func (c trialConfig) checkDatabases(ctx context.Context, a appPolicy) error {
	if err := c.ProductAcquisitionDatabase.check(ctx, a.Databases.Acquisition, "source_acquisition_runtime", a.DatabasePort, func(tx pgx.Tx) error {
		if err := requireVisible(ctx, tx, "SELECT NOT row_security_active('public.listing_submission_execution_attempts') AND NOT row_security_active('public.listing_preparation_operations') AND NOT row_security_active('public.listing_preparation_operation_items') AND NOT row_security_active('public.product_acquisition_operations') AND NOT row_security_active('public.product_acquisition_charge_intents')", "listing and acquisition"); err != nil {
			return err
		}
		if err := checkListingAttempts(ctx, tx); err != nil {
			return err
		}
		if err := checkPreparationBatches(ctx, tx); err != nil {
			return err
		}
		return noRows(ctx, tx, "listing and acquisition",
			"SELECT count(*) FROM public.product_acquisition_operations WHERE state NOT IN ('published','failed')",
			"SELECT count(*) FROM public.product_acquisition_charge_intents WHERE terminal_kind=''")
	}); err != nil {
		return err
	}

	if err := c.ProductAgent.Database.check(ctx, a.Databases.ProductAgent, "product_agent_runtime", a.DatabasePort, func(tx pgx.Tx) error {
		if a.RetainedInvocationsSHA256 != "" {
			var preserved bool
			if tx.QueryRow(ctx, retainedInvocationsQuery, a.RetainedInvocationsSHA256, a.Databases.ProductAgent).Scan(&preserved) == nil && preserved {
				return nil
			}
		}
		if err := requireVisible(ctx, tx, "SELECT NOT row_security_active('public.ai_invocations')", "model invocation"); err != nil {
			return err
		}
		return noRows(ctx, tx, "model invocation", "SELECT count(*) FROM public.ai_invocations WHERE outcome='dispatched' OR settlement_due_at IS NOT NULL")
	}); err != nil {
		return err
	}

	if err := c.ImageAgent.Database.check(ctx, a.Databases.ImageAgent, "image_agent_runtime", a.DatabasePort, func(tx pgx.Tx) error {
		var visible bool
		if tx.QueryRow(ctx, "SELECT NOT row_security_active('public.image_agent_v2_runs') AND NOT row_security_active('public.image_agent_v3_slot_external_effects')").Scan(&visible) != nil || !visible {
			return errors.New("image work guard visibility unavailable")
		}
		if err := noRows(ctx, tx, "image work",
			"SELECT count(*) FROM public.image_agent_v2_runs WHERE (status IN ('awaiting_plan_approval','awaiting_final_approval','completed','blocked','failed','cancelled')) IS NOT TRUE"); err != nil {
			return err
		}
		return checkImageSlotEffects(ctx, tx)
	}); err != nil {
		return err
	}

	return c.CommercialOwnerDatabase.check(ctx, a.Databases.Commercial, "commercial_owner_runtime", a.DatabasePort, func(tx pgx.Tx) error {
		var visible bool
		if tx.QueryRow(ctx, "SELECT NOT row_security_active('public.saas_organization_resource_reservations')").Scan(&visible) != nil || !visible {
			return errors.New("commercial reservation guard visibility unavailable")
		}
		return noRows(ctx, tx, "commercial reservation", "SELECT count(*) FROM public.saas_organization_resource_reservations WHERE owner_type='amazon_data_v1' AND state IN ('reserved','reconciliation_required')")
	})
}

func requireVisible(ctx context.Context, tx pgx.Tx, sql, capability string) error {
	var visible bool
	if tx.QueryRow(ctx, sql).Scan(&visible) != nil || !visible {
		return fmt.Errorf("%s guard visibility unavailable", capability)
	}
	return nil
}

// Validate the existing approved inactive invocation shape before accepting
// an instance-supplied digest of exactly those rows. No caller-supplied SQL.
const retainedInvocationsQuery = `SELECT ( current_database()=$2 AND current_user='product_agent_runtime'
 AND current_setting('transaction_read_only')='on' AND NOT row_security_active('public.ai_invocations')
 AND count(*)=3
 AND count(*) FILTER (WHERE outcome='dispatched' AND started_at <= now()-interval '1 hour'
                      AND settlement_due_at IS NULL AND billing_mode='usage_only')=2
 AND count(*) FILTER (WHERE outcome='dispatched' AND started_at <= now()-interval '1 hour'
                      AND billing_mode='platform_verification' AND operation='platform.model.verification'
                      AND capability='platform.model.verification' AND provider_id='openai'
                      AND NOT usage_known AND shared_usage_observed_at IS NULL AND settlement_due_at IS NULL
                      AND NOT estimated_cost_known AND shared_dispatch_account<>'' AND provider_request_id<>''
                      AND error_code='probe_usage_unverified'
                      AND official_tariff_json::jsonb #>> '{probe,sent}'='true'
                      AND official_tariff_json::jsonb #>> '{probe,passed}'='false'
                      AND (official_tariff_json::jsonb #>> '{probe,textTest,expires}')::timestamptz < now())=1
 AND encode(sha256(convert_to(string_agg(encode(sha256(convert_to(to_jsonb(a)::text,'UTF8')),'hex'),'' ORDER BY invocation_id),'UTF8')),'hex')=
 $1
)
 FROM public.ai_invocations a WHERE outcome='dispatched' OR settlement_due_at IS NOT NULL`
