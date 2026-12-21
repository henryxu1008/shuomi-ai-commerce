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

func TestListingAttemptStartupGuardPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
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

	_, err = db.Exec(ctx, "CREATE TABLE public.listing_submission_execution_attempts (status text, finished_at timestamptz)")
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
