package store

import (
	"context"
	"fmt"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type directModelReceiptVerifier interface {
	ConfirmDirectModelSettlement(context.Context, string, string) error
}

// NewDirectSettlementInvocationRecorder explicitly selects the prepared
// direct-debit schema. Existing running consumers keep their original recorder
// until the approved cutover.
func NewDirectSettlementInvocationRecorder(db *gorm.DB) (*GormInvocationRecorder, error) {
	if db == nil || !db.Migrator().HasColumn(&invocationRow{}, InvocationSettlementDueColumn) ||
		!db.Migrator().HasIndex(&invocationRow{}, InvocationSettlementDueIndex) {
		return nil, fmt.Errorf("direct model settlement schema is unavailable")
	}
	if db.Dialector.Name() == "postgres" {
		if err := VerifyModelPointInvocationStartupSchema(context.Background(), db); err != nil {
			return nil, err
		}
	}
	return &GormInvocationRecorder{db: db, directSettlement: true,
		sharedPlatformDispatch: db.Dialector.Name() == "postgres" && db.Migrator().HasColumn(&invocationRow{}, SharedDispatchAccountColumn)}, nil
}

// NewStartupInvocationRecorder keeps recovery available when the ledger has
// been explicitly prepared, independently of permission to send new work.
func NewStartupInvocationRecorder(ctx context.Context, db *gorm.DB) (*GormInvocationRecorder, error) {
	if err := VerifyModelPointInvocationStartupSchema(ctx, db); err != nil {
		return nil, err
	}
	prepared := db.Dialector.Name() == "postgres" &&
		db.WithContext(ctx).Migrator().HasColumn(&invocationRow{}, InvocationSettlementDueColumn)
	return &GormInvocationRecorder{db: db, directSettlement: prepared,
		sharedPlatformDispatch: prepared && db.WithContext(ctx).Migrator().HasColumn(&invocationRow{}, SharedDispatchAccountColumn)}, nil
}

func (r *GormInvocationRecorder) DirectSettlementPrepared() bool {
	return r != nil && r.directSettlement
}

// SharedPlatformDispatchPrepared combines startup shape verification with the
// current role's permissions on the original shared dispatch facts.
func (r *GormInvocationRecorder) SharedPlatformDispatchPrepared(ctx context.Context) bool {
	if r == nil || ctx == nil || !r.directSettlement || !r.sharedPlatformDispatch {
		return false
	}
	var allowed bool
	err := r.db.WithContext(ctx).Raw(`SELECT bool_and(
		pg_catalog.has_column_privilege(current_user, 'public.ai_invocations', column_name, 'SELECT') AND
		pg_catalog.has_column_privilege(current_user, 'public.ai_invocations', column_name, 'UPDATE'))
		FROM (VALUES (?::text), (?::text), (?::text)) AS required(column_name)`,
		SharedDispatchAccountColumn, SharedUsageObservedColumn, InvocationSettlementDueColumn).Scan(&allowed).Error
	return err == nil && allowed
}

func (r *GormInvocationRecorder) commitInvocationTerminal(ctx context.Context, row invocationRow, dueAt *time.Time, originalPricing string) (bool, error) {
	platformProbe := row.BillingMode != nil && *row.BillingMode == aicapability.ModelPlatformVerification
	if platformProbe && !r.sharedPlatformDispatch {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	write := func(tx *gorm.DB) *gorm.DB {
		match := tx.Model(&invocationRow{}).Where("invocation_id = ? AND outcome = ?", row.InvocationID, string(aicapability.InvocationDispatched))
		if platformProbe {
			match = match.Where("shared_dispatch_account IS NOT NULL AND shared_usage_observed_at IS NULL")
			if row.PromptVersion == aicapability.TextTestVersion {
				// An older terminal writer may have read before the count committed.
				match = match.Where("official_tariff_json = ?", originalPricing)
			}
			if row.Outcome == string(aicapability.InvocationDispatched) || row.Outcome == string(aicapability.InvocationFailed) {
				match = match.Where("official_tariff_json::jsonb #>> '{probe,sent}' = 'false'")
			} else {
				match = match.Where("COALESCE(provider_request_id, '') IN ('', ?)", row.ProviderRequestID)
			}
		}
		return match.Select("*").Omit("BillingMode").Updates(&row)
	}
	if dueAt == nil && !(platformProbe && row.UsageKnown) {
		result := write(r.db.WithContext(ctx))
		return result.RowsAffected == 1, result.Error
	}
	var acquired bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := write(tx)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		acquired = true
		markers := make(map[string]any, 2)
		if dueAt != nil {
			markers[InvocationSettlementDueColumn] = *dueAt
		}
		if r.sharedPlatformDispatch {
			markers[SharedUsageObservedColumn] = gorm.Expr("CASE WHEN shared_dispatch_account IS NOT NULL THEN clock_timestamp() ELSE NULL END")
		}
		result = tx.Model(&invocationRow{}).
			Where("tenant_id = ? AND invocation_id = ?", row.TenantID, row.InvocationID).
			UpdateColumns(markers)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return fmt.Errorf("could not mark direct model settlement due")
		}
		return nil
	})
	return acquired, err
}

func (r *GormInvocationRecorder) directSettlementDueAt(ctx context.Context, record aicapability.InvocationRecord) (*time.Time, error) {
	var due struct{ SettlementDueAt *time.Time }
	err := r.db.WithContext(ctx).Model(&invocationRow{}).Select("settlement_due_at").
		Where("tenant_id = ? AND invocation_id = ?", record.TenantID, record.InvocationID).Take(&due).Error
	return due.SettlementDueAt, err
}

// ClaimDueModelSettlements advances a bounded batch before the Resource call.
// Each invocation stays eligible if its worker stops before acknowledging it.
func (r *GormInvocationRecorder) ClaimDueModelSettlements(ctx context.Context, now time.Time) ([]aicapability.DueModelSettlement, error) {
	if !r.directSettlement {
		return nil, nil
	}
	next := now.UTC().Truncate(time.Microsecond).Add(30 * time.Second)
	var pending []aicapability.DueModelSettlement
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []struct {
			TenantID, InvocationID string
			SettlementDueAt        time.Time
		}
		err := tx.Model(&invocationRow{}).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Select("tenant_id", "invocation_id", "settlement_due_at").
			Where("settlement_due_at <= ?", now).
			Order("settlement_due_at, invocation_id").Limit(50).Find(&rows).Error
		if err != nil {
			return err
		}
		for _, row := range rows {
			result := tx.Model(&invocationRow{}).
				Where("tenant_id = ? AND invocation_id = ? AND settlement_due_at = ?", row.TenantID, row.InvocationID, row.SettlementDueAt).
				Update("settlement_due_at", next)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("model settlement claim changed")
			}
			pending = append(pending, aicapability.DueModelSettlement{TenantID: row.TenantID, InvocationID: row.InvocationID, DueAt: next})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pending, nil
}

// AcknowledgeModelSettlement is called only after Resource confirms the
// original committed receipt. A newer worker's due time remains untouched.
func (r *GormInvocationRecorder) AcknowledgeModelSettlement(ctx context.Context, due aicapability.DueModelSettlement) error {
	if !r.directSettlement {
		return fmt.Errorf("direct model settlement is unavailable")
	}
	return r.db.WithContext(ctx).Model(&invocationRow{}).
		Where("tenant_id = ? AND invocation_id = ? AND settlement_due_at = ?", due.TenantID, due.InvocationID, due.DueAt).
		Update("settlement_due_at", nil).Error
}
