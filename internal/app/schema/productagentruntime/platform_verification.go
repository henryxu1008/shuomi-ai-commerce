package productagentruntime

import (
	"context"
	"errors"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"gorm.io/gorm"
)

const InvocationPlatformVerificationTarget = "invocation-platform-verification"
const PlatformVerificationPriceFenceTarget = "platform-verification-price-fence"

// Explicit additive expansion on the original shared ledger. No startup
// path, data repair, extra grants or invocation writes.
func PrepareInvocationPlatformVerification(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepareInvocationLedger(ctx, db, InvocationPlatformVerificationTarget, func(tx *gorm.DB, result *Result, original relationContract) error {
		old := invocationContractWithSharedDispatch(invocationContractWithSettlement(original))
		mode, err := aistore.ReadInvocationBillingConstraint(ctx, tx)
		if err != nil {
			return err
		}
		switch mode {
		case aistore.InvocationPlatformVerificationBillingModeCheck:
			result.Outcome = "ALREADY_READY"
			return verifyInvocationPreparation(tx, invocationContractWithPlatformVerification(old))
		case aistore.InvocationBillingModeCheck:
			if err := verifyInvocationPreparation(tx, old); err != nil {
				return err
			}
		default:
			return errors.New("unrecognized original invocation billing constraint")
		}
		if err := tx.Exec(`ALTER TABLE public.ai_invocations
			DROP CONSTRAINT ai_invocations_billing_mode_check,
			ADD CONSTRAINT ai_invocations_billing_mode_check CHECK (billing_mode IN ('platform_points','usage_only','platform_verification'))`).Error; err != nil {
			return err
		}
		result.Outcome = "CREATED"
		return verifyInvocationPreparation(tx, invocationContractWithPlatformVerification(old))
	})
}

func invocationContractWithPlatformVerification(spec relationContract) relationContract {
	spec.Checks = map[string]string{aistore.InvocationBillingModeConstraint: aistore.InvocationPlatformVerificationBillingModeCheck}
	return spec
}

// This command must run as the verified no-login owner of the existing
// price-head relation. It does not widen any original route/current table ACL.
func PreparePlatformVerificationPriceFence(ctx context.Context, db *gorm.DB) (Result, error) {
	return prepare(ctx, db, PlatformVerificationPriceFenceTarget, "product_agent_owner", func(tx *gorm.DB, result *Result) error {
		if err := verifyRole(tx, "product_agent_runtime"); err != nil {
			return err
		}
		if err := routestore.VerifySchema(ctx, tx, false); err != nil {
			return err
		}
		created, err := aistore.PreparePlatformVerificationPriceFence(ctx, tx)
		if err != nil {
			return err
		}
		result.Tables = []string{"ai_route_config_current"}
		result.Roles = []string{"product_agent_runtime"}
		result.Outcome = "ALREADY_READY"
		if created {
			result.Outcome = "CREATED"
		}
		return nil
	})
}
