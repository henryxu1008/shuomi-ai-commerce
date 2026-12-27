package store

import (
	"context"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"gorm.io/gorm"
)

// One server-owned business payer across all OpenAI account aliases, tenants
// and replicas. Verification traffic keeps its separate, smaller probe budget.
const commercePayer = "openai-platform-commerce-v2"

func (r *GormInvocationRecorder) CommercePlatformReady(ctx context.Context) bool {
	if !r.CommerceGoalDirectPrepared() || !r.SharedPlatformDispatchPrepared(ctx) {
		return false
	}
	_, ok := r.usageSettler.(directModelReceiptVerifier)
	return ok
}

func commerceReferenceCost(f ai.InvocationRecord, actual bool) (int64, bool) {
	input, output, cached := f.MaximumPromptTokens, f.MaximumCompletionTokens, int64(0)
	if actual {
		input, output, cached = f.BillableUsage.InputText, f.BillableUsage.OutputText, f.BillableUsage.CachedInputText
	}
	rates := f.OfficialTariff.Rates
	return ai.TextTestCost(input, output, cached, rates.InputText, rates.OutputText, rates.CachedInputText)
}

// Called under the payer and Run transaction locks, before the only insert.
// A known bound overrun requires reconciliation even after the window rolls.
func checkCommercePayer(tx *gorm.DB, grant ai.InvocationTaskBudget, maximum int64) error {
	policy := ai.SharedPlatformSendPolicy{Account: commercePayer, Window: time.Minute, MaxInFlight: 1, ActualLimitMicropoints: grant.MaxMicropoints}
	if err := checkSharedDispatchActivity(tx, policy, maximum); err != nil {
		if errors.Is(err, errSharedPayerInFlight) {
			return ai.ErrSharedPlatformSendPending
		}
		return err
	}
	// Check only after ruling out active work. A concurrent settlement
	// cannot finish between this read and the active-work check.
	var overrun bool
	if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM public.ai_invocations WHERE shared_dispatch_account=?
		AND (prompt_tokens > maximum_prompt_tokens OR completion_tokens > maximum_completion_tokens))`, commercePayer).Scan(&overrun).Error; err != nil {
		return err
	}
	if overrun {
		return ai.ErrSharedPlatformSendStopped
	}
	return nil
}

// AdmitCommerceGoalSend revalidates only the original claim. It does not
// issue a permit on replay or clear the durable unknown on transport cleanup.
func (r *GormInvocationRecorder) AdmitCommerceGoalSend(ctx context.Context, org, user, member, run, invocation string, grant ai.InvocationTaskBudget) error {
	if !r.CommercePlatformReady(ctx) {
		return ai.ErrSharedPlatformSendStopped
	}
	var row invocationRow
	if err := commerceRun(r.db.WithContext(ctx), org, user, member, run).
		Where("invocation_id=? AND outcome=? AND shared_dispatch_account=? AND settlement_due_at IS NULL", invocation, ai.InvocationDispatched, commercePayer).
		Take(&row).Error; err != nil {
		return err
	}
	f, err := validateModelFact(row)
	original, ok := decodeCommerceTaskPricing(row)
	if err != nil || !ok || original.Budget != grant || f.PromptKey != ai.CommerceDecisionSchemaV2 || f.BillingMode != ai.ModelPlatformPoints {
		return ai.ErrSharedPlatformSendStopped
	}
	return nil
}
