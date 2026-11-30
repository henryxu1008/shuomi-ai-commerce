package shopifyguard

import (
	"context"
	"database/sql"
	"sync/atomic"

	"gorm.io/gorm"
)

// UnusedMediaRecovery is independent of the original installation witness.
// Only the verified pool may consume it, and only to construct one journal.
type UnusedMediaRecovery struct{ state *unusedMediaRecoveryState }

type unusedMediaRecoveryState struct {
	pool     *sql.DB
	consumed atomic.Bool
}

func InspectUnusedMediaRecovery(ctx context.Context, db *gorm.DB, expectedDatabase string) (*UnusedMediaRecovery, error) {
	if expectedDatabase == "" {
		return nil, ErrUnavailable
	}
	if err := VerifyIsolatedMediaServingPool(ctx, db); err != nil {
		return nil, err
	}
	database, unused, err := inspectUnusedMedia(db.WithContext(ctx))
	if err != nil || database != expectedDatabase {
		return nil, ErrUnavailable
	}
	if !unused {
		return nil, nil
	}
	pool, err := db.DB()
	if err != nil {
		return nil, ErrUnavailable
	}
	return &UnusedMediaRecovery{state: &unusedMediaRecoveryState{pool: pool}}, nil
}

func (r *UnusedMediaRecovery) Consume(db *gorm.DB) error {
	if r == nil || r.state == nil || db == nil {
		return ErrUnavailable
	}
	pool, err := db.DB()
	if err != nil || pool != r.state.pool || !r.state.consumed.CompareAndSwap(false, true) {
		return ErrUnavailable
	}
	return nil
}

// CheckUnusedMediaRecovery rechecks before the first plan is reserved. The
// caller must already hold the generation and source locks inside this transaction.
func CheckUnusedMediaRecovery(tx *gorm.DB) error {
	if tx == nil || tx.Statement == nil {
		return ErrUnavailable
	}
	if _, open := tx.Statement.ConnPool.(gorm.TxCommitter); !open {
		return ErrUnavailable
	}
	_, unused, err := inspectUnusedMedia(tx)
	if err != nil {
		return ErrUnavailable
	}
	if !unused {
		return ErrConflict
	}
	return nil
}

func inspectUnusedMedia(db *gorm.DB) (string, bool, error) {
	var database string
	var unused bool
	err := db.Raw(`SELECT current_database(),
		NOT EXISTS (SELECT 1 FROM public.listing_submission_execution_attempts WHERE platform='shopify')
		AND NOT EXISTS (SELECT 1 FROM `+MediaSyncPlanTable+`)
		AND NOT EXISTS (SELECT 1 FROM `+MediaSyncStepTable+`)
		AND NOT EXISTS (SELECT 1 FROM `+dispatchTable+`)
		AND NOT EXISTS (SELECT 1 FROM `+commandTable+`)
		AND NOT EXISTS (SELECT 1 FROM `+sourceTable+`)`).Row().Scan(&database, &unused)
	return database, unused, err
}
