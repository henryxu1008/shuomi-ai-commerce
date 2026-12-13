package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

// CheckSharedPlatformDispatch is an advisory read for proposals. It uses the
// original payer activity rules without taking the send lock or claiming an
// invocation. The final shared Claim remains authoritative.
func (r *GormInvocationRecorder) CheckSharedPlatformDispatch(ctx context.Context, policy aicapability.SharedPlatformSendPolicy) error {
	if ctx == nil || !policy.Valid() || policy.MaxInFlight != 1 || !r.SharedPlatformDispatchPrepared(ctx) {
		return aicapability.ErrSharedPlatformSendStopped
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		return checkSharedDispatchActivity(tx, policy)
	}, &sql.TxOptions{ReadOnly: true})
}
