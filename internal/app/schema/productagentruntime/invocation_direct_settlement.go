package productagentruntime

import (
	"context"
	"errors"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"gorm.io/gorm"
)

const InvocationDirectSettlementTarget = "invocation-direct-settlement"

// PrepareInvocationDirectSettlement adds only the settlement retry marker to
// the original invocation ledger. Existing rows and audit grants are preserved.
func PrepareInvocationDirectSettlement(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepare(ctx, db, InvocationDirectSettlementTarget, "product_agent_owner", func(tx *gorm.DB, result *Result) error {
		result.Tables = []string{"ai_invocations"}
		result.Roles = []string{"product_agent_runtime"}
		if err := tx.Exec("LOCK TABLE public.ai_invocations IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := verifyRole(tx, "product_agent_runtime"); err != nil {
			return err
		}
		legacy, err := invocationContract(tx)
		if err != nil {
			return err
		}
		verify := func(spec relationContract) error {
			if err := verifyRelation(tx, spec); err != nil {
				return err
			}
			ready, err := verifyGrants(tx, runGrants(spec)[:1])
			if err != nil {
				return err
			}
			if !ready {
				return errors.New("invocation runtime grants differ")
			}
			return nil
		}
		prepared := invocationContractWithSettlement(legacy)
		if tx.Migrator().HasColumn("ai_invocations", aistore.InvocationSettlementDueColumn) {
			result.Outcome = "ALREADY_READY"
			return verify(existingInvocationContract(tx, legacy))
		}
		if err := verify(legacy); err != nil {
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
		return verify(prepared)
	})
}
