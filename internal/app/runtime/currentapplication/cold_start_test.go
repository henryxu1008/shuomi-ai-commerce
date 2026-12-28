package currentapplication

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestColdStartAndIndependentRollback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failed := errors.New("fixture failed with private connection string")
		stop := errors.New("reached listener")
		runAttempt := func(parent context.Context, delay time.Duration, failure error, want error) {
			t.Helper()
			var logs bytes.Buffer
			log := logrus.New()
			log.SetOutput(&logs)
			db := &gorm.DB{}
			closed, listen := 0, 0
			start := time.Now()
			err := Run(parent, runtimeTestConfig(), log, Dependencies{
				IdentityPreflight: func(ctx context.Context, _ IdentityConfig) error {
					time.Sleep(2 * time.Second)
					return ctx.Err()
				},
				OpenSourceAccount: func(context.Context, DatabaseConfig) (*gorm.DB, error) { return db, nil },
				CloseDatabase:     func(d *gorm.DB) error { require.Same(t, db, d); closed++; return nil },
				NewApplication: func(ctx context.Context, _ *gorm.DB, _ *coreconfig.Config, _ *logrus.Logger) (*http.Server, error) {
					select {
					case <-time.After(delay):
						if failure != nil {
							return nil, failure
						}
					case <-ctx.Done():
						// Even an uncooperative constructor cannot turn expiry into a listener.
					}
					return &http.Server{}, nil
				},
				Listen: func(string, string) (net.Listener, error) { listen++; return nil, stop },
			})
			require.ErrorIs(t, err, want)
			require.Equal(t, 1, closed)
			require.NotContains(t, logs.String(), "private connection string")
			if want == stop {
				require.Equal(t, 1, listen)
				return
			}
			require.Zero(t, listen)
			if want == failed {
				require.Contains(t, logs.String(), "stage=assembly")
				require.Contains(t, logs.String(), "elapsed_ms=3000")
				require.Contains(t, logs.String(), "remaining_ms=")
			}
			if want == context.DeadlineExceeded {
				deadline := start.Add(30 * time.Second)
				if earlier, ok := parent.Deadline(); ok && earlier.Before(deadline) {
					deadline = earlier
				}
				require.Equal(t, deadline, time.Now())
			}
		}
		shorter, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		runAttempt(shorter, 14*time.Second, nil, context.DeadlineExceeded)
		runAttempt(t.Context(), 14*time.Second, nil, stop)
		runAttempt(t.Context(), time.Minute, nil, context.DeadlineExceeded)
		runAttempt(t.Context(), time.Second, failed, failed)
	})
}

func TestStartupDiagnosticsKeepOnlyFailureClass(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for _, tt := range []struct {
		stage  string
		err    error
		reason string
	}{
		{"referrals", context.DeadlineExceeded, "insufficient_time"},
		{"supply_chain", context.DeadlineExceeded, "deadline"},
		{"supply_chain", &pgconn.PgError{Code: "42501", Message: "private role"}, "permission_denied"},
		{"supply_chain", &pgconn.PgError{Code: "42703", Message: "private column"}, "schema_mismatch"},
		{"supply_chain", &pgconn.PgError{Code: "55P03", Message: "private relation"}, "lock_unavailable"},
		{"supply_chain", errors.New("private unclassified cause"), "unavailable"},
	} {
		var logs bytes.Buffer
		log := logrus.New()
		log.SetOutput(&logs)
		LogStartupStage(ctx, log, tt.stage, time.Now(), tt.err)
		require.Contains(t, logs.String(), "reason="+tt.reason)
		require.NotContains(t, logs.String(), "private")
	}
}
