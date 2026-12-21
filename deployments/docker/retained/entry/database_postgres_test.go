//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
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
