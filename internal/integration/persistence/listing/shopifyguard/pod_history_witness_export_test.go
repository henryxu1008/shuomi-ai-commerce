package shopifyguard

import (
	"context"
	"gorm.io/gorm"
)

// A test-binary-only composition of the two existing gates. Never linked into
// a serving binary and carries no capability to admit a canonical POD send.
func InstallFreshPODHistoryWitnessForTest(ctx context.Context, db *gorm.DB) (*LiveIsolation, error) {
	if ctx == nil || db == nil {
		return nil, ErrUnavailable
	}
	pool, err := db.DB()
	if err != nil {
		return nil, ErrUnavailable
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := CheckRetainedChannelHistory(tx); e != nil {
			return e
		}
		return InstallChannelSchema(tx)
	})
	if err != nil {
		return nil, err
	}
	return newLiveIsolation(pool), nil
}
