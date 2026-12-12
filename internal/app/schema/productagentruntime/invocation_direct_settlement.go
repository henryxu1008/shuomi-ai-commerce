package productagentruntime

import (
	"context"
	"errors"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"gorm.io/gorm"
)

const (
	InvocationDirectSettlementTarget = "invocation-direct-settlement"
	InvocationSharedDispatchTarget   = "invocation-shared-dispatch"
)

// PrepareInvocationDirectSettlement adds only the settlement retry marker to
// the original invocation ledger. Existing rows and audit grants are preserved.
func PrepareInvocationDirectSettlement(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepareInvocationLedger(ctx, db, InvocationDirectSettlementTarget, func(tx *gorm.DB, result *Result, base relationContract) error {
		if tx.Migrator().HasColumn("ai_invocations", aistore.InvocationSettlementDueColumn) {
			result.Outcome = "ALREADY_READY"
			return verifyInvocationPreparation(tx, existingInvocationContract(tx, base))
		}
		if err := verifyInvocationPreparation(tx, base); err != nil {
			return err
		}
		for _, sql := range []string{
			"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz",
			"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
			"GRANT UPDATE (settlement_due_at) ON public.ai_invocations TO product_agent_runtime",
		} {
			if err := tx.Exec(sql).Error; err != nil {
				return err
			}
		}
		result.Outcome = "CREATED"
		return verifyInvocationPreparation(tx, invocationContractWithSettlement(base))
	})
}

// PrepareInvocationSharedDispatch extends a prepared direct ledger with the
// shared payer observations. Existing or partial shapes must already comply.
func PrepareInvocationSharedDispatch(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepareInvocationLedger(ctx, db, InvocationSharedDispatchTarget, func(tx *gorm.DB, result *Result, base relationContract) error {
		direct := invocationContractWithSettlement(base)
		if tx.Migrator().HasColumn("ai_invocations", aistore.SharedDispatchAccountColumn) {
			result.Outcome = "ALREADY_READY"
			return verifyInvocationPreparation(tx, invocationContractWithSharedDispatch(direct))
		}
		if err := verifyInvocationPreparation(tx, direct); err != nil {
			return err
		}
		for _, sql := range []string{
			"ALTER TABLE public.ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
			"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
			"GRANT UPDATE (shared_dispatch_account, shared_usage_observed_at) ON public.ai_invocations TO product_agent_runtime",
		} {
			if err := tx.Exec(sql).Error; err != nil {
				return err
			}
		}
		result.Outcome = "CREATED"
		return verifyInvocationPreparation(tx, invocationContractWithSharedDispatch(direct))
	})
}

func prepareInvocationLedger(ctx context.Context, db *gorm.DB, target string, change func(*gorm.DB, *Result, relationContract) error) (Result, error) {
	return prepare(ctx, db, target, "product_agent_owner", func(tx *gorm.DB, result *Result) error {
		result.Tables = []string{"ai_invocations"}
		result.Roles = []string{"product_agent_runtime"}
		if err := tx.Exec("LOCK TABLE public.ai_invocations IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := verifyRole(tx, "product_agent_runtime"); err != nil {
			return err
		}
		base, err := invocationContract(tx)
		if err != nil {
			return err
		}
		return change(tx, result, base)
	})
}

func verifyInvocationPreparation(db *gorm.DB, spec relationContract) error {
	if err := verifyRelation(db, spec); err != nil {
		return err
	}
	ready, err := verifyGrants(db, runGrants(spec)[:1])
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("invocation runtime grants differ")
	}
	return nil
}
