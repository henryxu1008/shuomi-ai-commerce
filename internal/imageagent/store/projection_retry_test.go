package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

func TestCancelledImageSetRejectsProviderClaimOnce(t *testing.T) {
	ctx := context.Background()
	db := generationTestDatabase(t)
	repo := NewOrganizationRepository(db).(*gormRepository)
	reservation := v3Reservation("cancelled")
	scope := initializeSlotEffectRun(t, repo, reservation.Identity.RunID)
	projection, err := repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	// Seed the persisted cancellation read by the provider claim guard.
	projection.Plan = imageSetPlanForStore(t)
	projection.Plan.Set.Source.ContextKind = imageagent.ImageSourceListing
	projection.Plan.Set.Source.OwnProduct = true
	projection.PendingCommand = &imageagent.PendingCommandReceipt{
		ActionID: "cancel", Kind: "cancel", Status: "pending", PlanRevision: projection.Plan.Revision,
	}
	raw, err := marshalJSON(projection)
	require.NoError(t, err)
	require.NoError(t, scopedRunWhere(db.Model(&runRecord{}), scope).Update("admission_json", []byte(`{"ID":"admitted"}`)).Error)
	require.NoError(t, scopedWhere(db.Model(&projectionRecord{}), scope).Update("snapshot_json", raw).Error)

	reads := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:count-cancel-checks", func(tx *gorm.DB) {
		if tx.Statement.Table == (projectionRecord{}).TableName() {
			reads++
		}
	}))
	_, claimed, err := repo.ReserveSlotProviderV3(ctx, reservation)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.False(t, claimed)
	_, err = repo.GetSlotExternalEffectV3(ctx, reservation.Identity)
	require.ErrorIs(t, err, imageagent.ErrRunNotFound)
	require.Equal(t, 1, reads)
}

func TestProjectionTransactionRetriesOnlyDatabaseContention(t *testing.T) {
	db := generationTestDatabase(t)
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"blocked", fmt.Errorf("claim: %w", imageagent.ErrCommandBlocked), false},
		{"permission", fmt.Errorf("busy: %w", imageagent.ErrIdentityRequired), false},
		{"revision", fmt.Errorf("serialization: %w", imageagent.ErrRevisionConflict), false},
		{"message only", errors.New("database is locked"), false},
		{"constraint", &pgconn.PgError{Code: "23505", Message: "locked"}, false},
		{"serialization failure", fmt.Errorf("commit: %w", &pgconn.PgError{Code: "40001"}), true},
		{"deadlock", &pgconn.PgError{Code: "40P01"}, true},
		{"lock unavailable", &pgconn.PgError{Code: "55P03"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			err := withProjectionTransaction(context.Background(), db, func(*gorm.DB) error {
				attempts++
				if attempts == 1 {
					return tc.err
				}
				return nil
			})
			if tc.retry {
				require.NoError(t, err)
				require.Equal(t, 2, attempts)
			} else {
				require.ErrorIs(t, err, tc.err)
				require.Equal(t, 1, attempts)
			}
		})
	}
}

func TestInitializeRunRetriesContentionBeforeMappingCreateConflict(t *testing.T) {
	db := generationTestDatabase(t)
	repo := NewOrganizationRepository(db)
	inserts := 0
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:contended-run", func(tx *gorm.DB) {
		if tx.Statement.Table == (runRecord{}).TableName() {
			inserts++
			if inserts == 1 {
				tx.AddError(&pgconn.PgError{Code: "40001"})
			}
		}
	}))
	scope := initializeSlotEffectRun(t, repo, "contended-run")
	require.Equal(t, 2, inserts)
	projection, err := repo.GetProjection(context.Background(), scope)
	require.NoError(t, err)
	require.Equal(t, int64(1), projection.ProjectionVersion)
}

func TestProjectionTransactionStopsAfterPersistentContention(t *testing.T) {
	db := generationTestDatabase(t)
	conflict := &pgconn.PgError{Code: "40001"}
	attempts := 0
	err := withProjectionTransaction(context.Background(), db, func(*gorm.DB) error {
		attempts++
		return conflict
	})
	require.ErrorIs(t, err, conflict)
	require.Equal(t, 8, attempts)
}

func TestProjectionTransactionRetriesSQLiteWriteConflict(t *testing.T) {
	db := newConcurrentSQLite(t)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = pool.Close() })
	require.NoError(t, db.Exec("CREATE TABLE contention (id INTEGER PRIMARY KEY)").Error)
	holder := db.Begin()
	require.NoError(t, holder.Error)
	defer holder.Rollback()
	require.NoError(t, holder.Exec("INSERT INTO contention VALUES (1)").Error)

	attempts := 0
	err = withProjectionTransaction(context.Background(), db, func(tx *gorm.DB) error {
		attempts++
		writeErr := tx.Exec("INSERT INTO contention VALUES (2)").Error
		if attempts == 1 {
			require.Error(t, writeErr)
			require.NoError(t, holder.Rollback().Error)
			return fmt.Errorf("write: %w", writeErr)
		}
		return writeErr
	})
	require.NoError(t, err)
	require.Equal(t, 2, attempts)
}

func TestRecoverProjectionCommitPreservesNonDatabaseError(t *testing.T) {
	db := generationTestDatabase(t)
	repo := NewOrganizationRepository(db).(*gormRepository)
	reads := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:block-receipt", func(tx *gorm.DB) {
		reads++
		tx.AddError(imageagent.ErrCommandBlocked)
	}))
	_, found, err := repo.recoverProjectionCommit(context.Background(), v3Reservation("receipt").Identity.RunScope, "id", "fingerprint")
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.False(t, found)
	require.Equal(t, 1, reads)
}
