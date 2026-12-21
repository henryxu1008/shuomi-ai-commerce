//go:build integration

package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

func openStartupGuardPostgres(t *testing.T) (context.Context, *pgx.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	postgres, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("retained_fixture"),
		tcpostgres.WithUsername("retained_fixture"),
		tcpostgres.WithPassword("retained_fixture"),
		tcpostgres.BasicWaitStrategies(),
	)
	t.Cleanup(func() { require.NoError(t, testcontainers.TerminateContainer(postgres)) })
	require.NoError(t, err)
	dsn, err := postgres.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close(context.Background())) })

	return ctx, db
}

func TestListingAttemptStartupGuardPostgres(t *testing.T) {
	ctx, db := openStartupGuardPostgres(t)
	_, err := db.Exec(ctx, "CREATE TABLE public.listing_submission_execution_attempts (status text, finished_at timestamptz)")
	require.NoError(t, err)
	for _, fixture := range []struct {
		name, rows string
		pending    bool
	}{
		{"terminals", "('succeeded', now()), ('failed_definitive', now()), ('cancelled', now()), ('not_sent', now())", false},
		{"claimed", "('claimed', NULL), ('cancelled', now())", true},
		{"outcome unknown", "('outcome_unknown', NULL), ('failed_definitive', now())", true},
		{"unfinalized terminal", "('failed_definitive', NULL)", true},
		{"unrecognized", "('new_state', now())", true},
		{"missing status", "(NULL, now())", true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			_, err := db.Exec(ctx, "TRUNCATE public.listing_submission_execution_attempts")
			require.NoError(t, err)
			_, err = db.Exec(ctx, "INSERT INTO public.listing_submission_execution_attempts VALUES "+fixture.rows)
			require.NoError(t, err)
			tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
			require.NoError(t, err)
			defer tx.Rollback(ctx)
			if err := checkListingAttempts(ctx, tx); fixture.pending {
				require.ErrorContains(t, err, "unfinished work")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestPreparationBatchStartupGuardPostgres(t *testing.T) {
	ctx, db := openStartupGuardPostgres(t)
	_, err := db.Exec(ctx, `CREATE TABLE public.listing_preparation_operations (
        organization_id text, actor_id text, member_id text, id text, status text,
        execution text, item_count bigint, completed_count bigint
    );
    CREATE TABLE public.listing_preparation_operation_items (
        organization_id text, actor_id text, member_id text, operation_id text, status text
    )`)
	require.NoError(t, err)
	for _, fixture := range []struct {
		name, operation, items string
		pending                bool
	}{
		{"cancelled before execution", "('org','actor','member','op','cancelled','pending',2,2)",
			"('org','actor','member','op','cancelled'), ('org','actor','member','op','cancelled')", false},
		{"cancelled and drained", "('org','actor','member','op','cancelled','started',3,3)",
			"('org','actor','member','op','succeeded'), ('org','actor','member','op','failed'), ('org','actor','member','op','cancelled')", false},
		{"cancelled with active child", "('org','actor','member','op','cancelled','started',2,1)",
			"('org','actor','member','op','cancelled'), ('org','actor','member','op','running')", true},
		{"cancelled with excess running child", "('org','actor','member','op','cancelled','started',1,1)",
			"('org','actor','member','op','cancelled'), ('org','actor','member','op','running')", true},
		{"cancelled with uncertain child", "('org','actor','member','op','cancelled','started',1,1)",
			"('org','actor','member','op','unknown')", true},
		{"cancelled with uncertain execution", "('org','actor','member','op','cancelled','start_unknown',1,1)",
			"('org','actor','member','op','cancelled')", true},
		{"cancelled with foreign member", "('org','actor','member','op','cancelled','started',1,1)",
			"('org','actor','another-member','op','cancelled')", true},
		{"cancelled with missing item", "('org','actor','member','op','cancelled','started',2,2)",
			"('org','actor','member','op','cancelled')", true},
		{"still running", "('org','actor','member','op','running','started',1,0)",
			"('org','actor','member','op','running')", true},
		{"completed", "('org','actor','member','op','completed','started',1,1)",
			"('org','actor','member','op','succeeded')", false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			_, err := db.Exec(ctx, "TRUNCATE public.listing_preparation_operations, public.listing_preparation_operation_items")
			require.NoError(t, err)
			_, err = db.Exec(ctx, "INSERT INTO public.listing_preparation_operations VALUES "+fixture.operation)
			require.NoError(t, err)
			_, err = db.Exec(ctx, "INSERT INTO public.listing_preparation_operation_items VALUES "+fixture.items)
			require.NoError(t, err)
			tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
			require.NoError(t, err)
			defer tx.Rollback(ctx)
			if err := checkPreparationBatches(ctx, tx); fixture.pending {
				require.ErrorContains(t, err, "unfinished work")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestImageSlotStartupGuardPostgres(t *testing.T) {
	ctx, db := openStartupGuardPostgres(t)
	_, err := db.Exec(ctx, `CREATE TABLE public.image_agent_v3_slot_external_effects (
        slot_id text, attempt int, phase text, budget_status text, generation_fact_json bytea,
        usage_quote_fingerprint text, usage_quote_json bytea, usage_receipt_json bytea,
        budget_settled_at timestamptz, budget_released_at timestamptz, budget_unknown_at timestamptz,
        published_at timestamptz, publication_fingerprint text, result_fingerprint text, published_json bytea
    )`)
	require.NoError(t, err)
	emptyQuote, err := json.Marshal(imageagent.SlotUsageQuote{})
	require.NoError(t, err)
	const published = `{"slot_id":"fixture-slot","attempt":1,"candidates":[{"asset_id":"fixture-asset"}]}`
	for _, fixture := range []struct {
		name, phase, budget, fact, quote, quoteJSON, receipt, publication string
		unknownBudget, pending                                            bool
	}{
		{name: "unbudgeted not dispatched", phase: "provider_not_dispatched", quoteJSON: string(emptyQuote)},
		{name: "unbudgeted not dispatched with fact", phase: "provider_not_dispatched", fact: `{"State":"no_generation"}`},
		{name: "unbudgeted published", phase: "publication_complete", quoteJSON: string(emptyQuote), publication: published},
		{name: "unbudgeted published with fact", phase: "publication_complete", publication: published, fact: `{"State":"provider_succeeded"}`},
		{name: "budgeted not dispatched", phase: "provider_not_dispatched", budget: "released", quote: "quote", fact: `{"State":"no_generation"}`},
		{name: "budgeted published", phase: "publication_complete", budget: "committed", quote: "quote", receipt: "usage", fact: `{"State":"provider_succeeded"}`, publication: published},
		{name: "provider claimed", phase: "provider_claimed", pending: true},
		{name: "published without receipt", phase: "publication_complete", pending: true},
		{name: "claimed budget", phase: "publication_complete", budget: "reserved", publication: published, pending: true},
		{name: "hidden quote", phase: "provider_not_dispatched", quote: "quote", pending: true},
		{name: "hidden quote JSON", phase: "provider_not_dispatched", quoteJSON: `{"Fingerprint":"quote"}`, pending: true},
		{name: "unresolved receipt", phase: "provider_not_dispatched", receipt: "usage", pending: true},
		{name: "unresolved budget", phase: "provider_not_dispatched", unknownBudget: true, pending: true},
		{name: "unknown generation", phase: "provider_not_dispatched", fact: `{"State":"unknown"}`, pending: true},
		{name: "invalid generation evidence", phase: "publication_complete", publication: published, fact: `{}`, pending: true},
		{name: "invalid publication evidence", phase: "publication_complete", publication: `{}`, pending: true},
		{name: "wrong publication identity", phase: "publication_complete", publication: `{"slot_id":"other-slot","attempt":1,"candidates":[{}]}`, pending: true},
		{name: "not dispatched with publication evidence", phase: "provider_not_dispatched", publication: published, pending: true},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			_, err := db.Exec(ctx, "TRUNCATE public.image_agent_v3_slot_external_effects")
			require.NoError(t, err)
			_, err = db.Exec(ctx, `INSERT INTO public.image_agent_v3_slot_external_effects (
                slot_id, attempt, phase, budget_status, generation_fact_json, usage_quote_fingerprint, usage_quote_json,
                usage_receipt_json, budget_unknown_at, published_at, publication_fingerprint, result_fingerprint, published_json
            ) VALUES (
                'fixture-slot', 1, $1, $2, NULLIF($3::bytea, ''::bytea), $4, NULLIF($5::bytea, ''::bytea), NULLIF($6::bytea, ''::bytea),
                CASE WHEN $7::boolean THEN now() END, CASE WHEN octet_length($8::bytea)>0 THEN now() END,
                CASE WHEN octet_length($8::bytea)>0 THEN 'publication-proof' END, CASE WHEN octet_length($8::bytea)>0 THEN repeat('a',64) END,
                NULLIF($8::bytea, ''::bytea)
            )`, fixture.phase, fixture.budget, []byte(fixture.fact), fixture.quote, []byte(fixture.quoteJSON), []byte(fixture.receipt), fixture.unknownBudget, []byte(fixture.publication))
			require.NoError(t, err)
			tx, err := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
			require.NoError(t, err)
			defer tx.Rollback(ctx)
			if err := checkImageSlotEffects(ctx, tx); fixture.pending {
				require.ErrorContains(t, err, "unfinished work")
			} else {
				require.NoError(t, err)
			}
		})
	}
}
