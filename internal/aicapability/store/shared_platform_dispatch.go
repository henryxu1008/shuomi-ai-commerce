package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"gorm.io/gorm"
)

const (
	SharedDispatchAccountColumn = "shared_dispatch_account"
	SharedUsageObservedColumn   = "shared_usage_observed_at"
	SharedDispatchAccountIndex  = "idx_ai_invocations_shared_dispatch_account"
)

// ClaimSharedPlatformDispatch uses the original invocation table. The live
// policy callback must resolve the payer and current authorization/balance
// through their owners, without acquiring a Workbench command row lock.
func (r *GormInvocationRecorder) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	isProbe := validPlatformProbeIdentity(fact) && fact.PlatformVerification.OpenAI == nil && fact.PlatformVerification.TextTest == nil && fact.PlatformVerification.Account == policy.Account
	isVision := fact.Operation == aicapability.OperationProductImagePlanning
	isDirect := fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 && fact.AllowsDirectModelSettlement() &&
		(fact.Operation == aicapability.OperationProductContentDecision || isVision || fact.IsDirectStoreRouteDecision())
	if ctx == nil || r == nil || !r.sharedPlatformDispatch || current == nil || !policy.Valid() || !isProbe && !isDirect {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	// Bound the transaction independently of the model's execution deadline,
	// including the lock wait and reads of current cross-owner authority.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var claimed bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := authoritativeInvocationPrimary(tx); err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "model-shared-dispatch:"+policy.Account).Error; err != nil {
			return err
		}
		if isProbe {
			check, err := readInvocationBillingCheck(tx)
			if err != nil {
				return err
			}
			if check != InvocationPlatformVerificationBillingModeCheck {
				return aicapability.ErrSharedPlatformSendStopped
			}
		}
		scoped := *r
		scoped.db = tx
		// A pre-existing original key is a readback, including while the
		// payer is stopped. Never classify it as a new unsent invocation.
		if _, found, err := scoped.findInvocation(ctx, fact.TenantID, fact.MemberID, fact.InvocationID, fact.InputHash, isProbe); err != nil || found {
			return err
		}
		// A globally occupied key under a different membership must never
		// be reported as a new, temporarily blocked request.
		var existing int64
		if err := tx.Model(&invocationRow{}).Where("invocation_id = ?", fact.InvocationID).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return fmt.Errorf("shared platform original invocation identity conflict")
		}
		live, err := current(ctx)
		if err != nil {
			if errors.Is(err, aicapability.ErrPlatformVerificationPayerBusy) || errors.Is(err, aicapability.ErrSharedPlatformSendPending) {
				return aicapability.ErrSharedPlatformSendStopped
			}
			return err
		}
		// Higher concurrency requires a separate proof that an unresolved
		// dispatched fact is still live. This admitted slice only allows one.
		if live != policy || policy.MaxInFlight != 1 {
			return aicapability.ErrSharedPlatformSendStopped
		}
		var minimum []int64
		if isProbe && fact.PlatformVerification.BailianPlain != nil {
			e := fact.PlatformVerification
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "channel-current:"+credential.PlatformOwner+":"+e.ConnectionID).Error; err != nil {
				return err
			}
			if err := requirePlatformPriceHead(ctx, tx, e.BailianPlain.PriceHead); err != nil {
				return err
			}
			var now time.Time
			if err := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error; err != nil {
				return err
			}
			fresh, err := current(ctx)
			if err != nil || fresh != policy || now.IsZero() || !now.Before(e.BailianPlain.AuthorizationUntil) ||
				now.Before(e.BailianPlain.PriceFrom) || !now.Before(e.BailianPlain.PriceUntil) {
				return aicapability.ErrSharedPlatformSendStopped
			}
			minimum = append(minimum, e.BailianPlain.WorstCaseMicropoints)
		}
		if err := checkSharedDispatchActivity(tx, policy, minimum...); err != nil {
			return err
		}
		acquired, err := scoped.claimInvocation(ctx, fact)
		if err != nil || !acquired {
			return err
		}
		result := tx.Model(&invocationRow{}).Where("tenant_id = ? AND invocation_id = ? AND shared_dispatch_account IS NULL", fact.TenantID, fact.InvocationID).
			UpdateColumn(SharedDispatchAccountColumn, policy.Account)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return aicapability.ErrSharedPlatformSendStopped
		}
		claimed = true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if errors.Is(err, errSharedPayerInFlight) {
		if isProbe {
			return false, aicapability.ErrPlatformVerificationPayerBusy
		}
		return false, aicapability.ErrSharedPlatformSendPending
	}
	return err == nil && claimed, err
}

var errSharedPayerInFlight = errors.New("shared payer has in-flight or unsettled usage")

func checkSharedDispatchActivity(tx *gorm.DB, policy aicapability.SharedPlatformSendPolicy, minimum ...int64) error {
	var now time.Time
	if err := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error; err != nil {
		return err
	}
	var active struct {
		InFlight          int
		SettlementPending bool
	}
	if err := tx.Raw("SELECT count(*) FILTER (WHERE outcome = ?) AS in_flight, count(settlement_due_at) > 0 AS settlement_pending FROM public.ai_invocations WHERE shared_dispatch_account = ? AND (outcome = ? OR settlement_due_at IS NOT NULL)",
		aicapability.InvocationDispatched, policy.Account, aicapability.InvocationDispatched).Scan(&active).Error; err != nil {
		return err
	}
	if now.IsZero() {
		return aicapability.ErrSharedPlatformSendStopped
	}
	var overrun bool
	if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM public.ai_invocations WHERE shared_dispatch_account=? AND error_code='probe_usage_bound_exceeded')", policy.Account).Scan(&overrun).Error; err != nil {
		return err
	}
	if overrun || active.SettlementPending || active.InFlight >= policy.MaxInFlight {
		return errSharedPayerInFlight
	}
	// Bound one authorization read. Excess evidence fails closed instead
	// of being truncated into a smaller spend total.
	const maxObserved = 10_000
	rows, err := tx.Model(&invocationRow{}).
		Where("shared_dispatch_account = ? AND shared_usage_observed_at >= ?", policy.Account, now.Add(-policy.Window)).
		Order("shared_usage_observed_at, invocation_id").Limit(maxObserved + 1).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	left := policy.ActualLimitMicropoints
	for count := 0; rows.Next(); count++ {
		if count == maxObserved {
			return aicapability.ErrSharedPlatformSendStopped
		}
		var row invocationRow
		if err := tx.ScanRows(rows, &row); err != nil {
			return err
		}
		fact, err := validateModelFact(row)
		if err != nil {
			return err
		}
		if fact.BillableUsage == nil || !fact.UsageKnown || fact.PlatformVerification != nil && fact.PlatformVerification.Account != policy.Account {
			return aicapability.ErrSharedPlatformSendStopped
		}
		actual, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
		if err != nil {
			return err
		}
		if actual >= left {
			return aicapability.ErrSharedPlatformSendStopped
		}
		left -= actual
	}
	if len(minimum) > 1 || len(minimum) == 1 && (minimum[0] <= 0 || left < minimum[0]) {
		return aicapability.ErrSharedPlatformSendStopped
	}
	return rows.Err()
}

func verifySharedPlatformDispatch(ctx context.Context, db *gorm.DB) error {
	var prepared bool
	err := db.WithContext(ctx).Raw(
		`SELECT EXISTS (
			SELECT 1 FROM pg_catalog.pg_index i
			JOIN pg_catalog.pg_class c ON c.oid = i.indexrelid
			JOIN pg_catalog.pg_am am ON am.oid = c.relam
			WHERE i.indrelid = pg_catalog.to_regclass('public.ai_invocations')
				AND c.relname = ? AND i.indisvalid AND i.indisready
				AND am.amname = 'btree' AND NOT i.indisunique AND NOT i.indisexclusion
				AND i.indnatts = 2 AND i.indnkeyatts = 2
				AND pg_catalog.pg_get_indexdef(i.indexrelid,1,true) = 'shared_dispatch_account'
				AND pg_catalog.pg_get_indexdef(i.indexrelid,2,true) = 'shared_usage_observed_at'
				AND pg_catalog.pg_get_expr(i.indpred,i.indrelid) = '(shared_dispatch_account IS NOT NULL)'
				AND 2 = (SELECT count(*) FROM pg_catalog.pg_attribute a
					WHERE a.attrelid=i.indrelid AND a.attnum>0 AND NOT a.attisdropped
					AND NOT a.attnotnull AND NOT a.atthasdef AND a.attidentity='' AND a.attgenerated=''
					AND a.atttypmod = -1 AND
					((a.attname='shared_dispatch_account' AND a.atttypid='pg_catalog.text'::regtype)
					OR (a.attname='shared_usage_observed_at' AND a.atttypid='pg_catalog.timestamptz'::regtype)))
		)`, SharedDispatchAccountIndex).Scan(&prepared).Error
	if err != nil {
		return err
	}
	if !prepared {
		return fmt.Errorf("prepared shared model dispatch schema differs")
	}
	return nil
}
