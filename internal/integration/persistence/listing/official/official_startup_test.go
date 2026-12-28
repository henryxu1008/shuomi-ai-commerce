package officialpersistence

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestOfficialStartupPreservesPrivateSchemaCause(t *testing.T) {
	pool, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer pool.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err = NewOfficialRepository(expired, db)
	require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
	require.EqualError(t, err, submission.ErrExecutionUnavailable.Error())
	require.ErrorIs(t, err, context.DeadlineExceeded)
	_, err = submissionstore.NewOfficialEffectsRepository(expired, db)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
	require.ErrorIs(t, verifyWalmartSchema(expired, db), context.DeadlineExceeded)
	cause := &pgconn.PgError{Code: "42501", Message: "private role and relation"}
	mock.ExpectBegin().WillReturnError(cause)
	_, err = NewOfficialRepository(t.Context(), db)
	require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
	require.ErrorIs(t, err, cause)
	require.EqualError(t, err, submission.ErrExecutionUnavailable.Error())
	require.NoError(t, mock.ExpectationsWereMet())
}
