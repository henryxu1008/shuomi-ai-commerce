package httpapi

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

type imagePlanningContinuationEffects interface {
	GetSlotExternalEffectV3(context.Context, imageagent.SlotExternalEffectIdentity) (imageagent.SlotEffectV3Attempt, error)
	ReadGenerationFact(context.Context, imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error)
}

// A stale continuation page must never fall through to a new vision request.
func matchesImagePlanningAuthorization(consent aiworkbench.AutonomousImageConsent, trial *imageagent.ProductImageTrialScope) bool {
	return consent.ReusePriorPlanning == (trial != nil && trial.PriorPlanningTaskID != "")
}

func (r *autonomousImageRuntime) readImagePlanningForTask(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) (aiworkbench.ImagePlanningReceipt, error) {
	if intent.Autonomous.PriorPlanningTaskID == "" {
		return r.app.imageTasks.store.ReadImagePlanningReceipt(ctx, task)
	}
	return r.readPriorImagePlanning(ctx, task.Scope, intent)
}

// A prior receipt was already verified and settled by readImagePlanningForTask.
// The new authorization only covers the remaining generation.
func (r *autonomousImageRuntime) imagePlanningCostForTask(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, receipt aiworkbench.ImagePlanningReceipt) (int64, error) {
	if intent.Autonomous.PriorPlanningTaskID != "" {
		return 0, nil
	}
	return r.settledPlanning(ctx, task, intent, receipt)
}

func (r *autonomousImageRuntime) readPriorImagePlanning(ctx context.Context, scope aiworkbench.Scope, intent aiworkbench.ImageTaskIntent) (aiworkbench.ImagePlanningReceipt, error) {
	var empty aiworkbench.ImagePlanningReceipt
	store := r.app.imageTasks.store
	prior, err := store.ReadTask(ctx, scope, intent.Autonomous.PriorPlanningTaskID)
	if err != nil {
		return empty, err
	}
	original, _, err := aiworkbench.DecodeImageTaskIntent(prior.ExecutionRequest)
	if err != nil || !sameImagePlanningContinuation(prior, original, intent, time.Now().Unix()) {
		return empty, aiworkbench.ErrUnavailable
	}
	receipt, err := store.ReadImagePlanningReceipt(ctx, prior)
	if err != nil {
		return empty, err
	}
	if _, err = r.settledPlanning(ctx, prior, original, receipt); err != nil {
		return empty, err
	}
	plan, err := receipt.DecodePlan(*original.Autonomous)
	if err != nil || !validContinuationImagePlan(plan, intent.Input.Count) {
		return empty, aiworkbench.ErrUnavailable
	}
	source := original.Input.Source
	run, err := r.app.service.GetPreparedImageSet(ctx, imageagent.ImageSourceContextKind(source.ContextKind), source.ItemID, original.Autonomous.GenerationKey)
	if err != nil {
		return empty, err
	}
	effects, ok := r.app.generationFacts.(imagePlanningContinuationEffects)
	if !ok {
		return empty, aiworkbench.ErrUnavailable
	}
	if err := requireUnsentImageContinuation(ctx, effects, run, prior, original, receipt, plan.GenerationSlots()[0].GoalID); err != nil {
		return empty, err
	}
	materials, ok := r.app.delivery.Materials.(imageapp.DeliveryMaterials)
	if !ok {
		return empty, aiworkbench.ErrUnavailable
	}
	if err := materials.VerifyProductImagePlanningOriginals(ctx, source, receipt.Basis.Originals, receipt.SourceContentSHA256); err != nil {
		return empty, err
	}
	return receipt, nil
}

func sameImagePlanningContinuation(prior aiworkbench.BusinessTask, original, next aiworkbench.ImageTaskIntent, now int64) bool {
	old := original.Autonomous
	current := next.Autonomous
	return old != nil && current != nil && old.PriorPlanningTaskID == "" && old.ExistingFill == nil && current.ExistingFill == nil &&
		prior.ID == current.PriorPlanningTaskID && next.Key == imageagent.ProductImagePlanningContinuationKey(prior.ID) &&
		old.ExpiresUnix <= now && old.ExpectedPlanningOutputVersion() == imageagent.ProductImageObservationPlanVersion &&
		current.ExpectedPlanningOutputVersion() == old.ExpectedPlanningOutputVersion() &&
		original.Input.Consent != nil && next.Input.Consent != nil && next.Input.Consent.ReusePriorPlanning && original.Input.Consent.Brief == next.Input.Consent.Brief &&
		original.Input.Source == next.Input.Source && original.Input.Count == next.Input.Count && original.Input.Basis == next.Input.Basis &&
		original.ProductKey == next.ProductKey && original.MemberID == next.MemberID &&
		reflect.DeepEqual(original.Style, next.Style) && reflect.DeepEqual(old.Goals, current.Goals)
}

func validContinuationImagePlan(plan imageagent.ProductImagePlan, count int) bool {
	if len(plan.Slots) != count || len(plan.GenerationSlots()) != 1 {
		return false
	}
	for _, slot := range plan.Slots {
		if slot.Action != "generate" && slot.Action != "reuse" {
			return false
		}
	}
	return true
}

func requireUnsentImageContinuation(ctx context.Context, effects imagePlanningContinuationEffects, p imageagent.RunProjection,
	prior aiworkbench.BusinessTask, original aiworkbench.ImageTaskIntent, receipt aiworkbench.ImagePlanningReceipt, goalID string) error {
	if p.Run.Status != imageagent.RunStatusBlocked || p.Run.Block == nil ||
		p.Run.Block.Code != imageagent.BudgetQuoteUnavailableCode || p.Run.Block.SlotID != goalID ||
		p.Run.TenantID != prior.Scope.OrganizationID || p.Run.UserID != prior.Scope.ActorID || p.Run.MemberID != original.MemberID ||
		p.Run.BusinessTaskID != original.Input.Source.ItemID || p.Plan.Revision != 1 || p.Run.ActivePlanRevision != 1 ||
		p.Run.IdempotencyKey != original.Autonomous.GenerationKey || p.Plan.IdempotencyKey != original.Autonomous.GenerationKey ||
		p.PendingCommand != nil || len(p.RecoverableEffects) != 0 || len(p.Slots) != 1 || len(p.Plan.Slots) != 1 ||
		imageagent.ValidateImageSetAdmission(p.Run, p.Plan) != nil {
		return aiworkbench.ErrUnavailable
	}
	grant := p.Plan.Set.Autonomous
	slot := p.Slots[0]
	if grant == nil || !grant.PlatformTrial || grant.TaskID != prior.ID || grant.GenerationKey != original.Autonomous.GenerationKey ||
		grant.IntentDigest != prior.ExecutionRequestDigest || grant.PlanOutputDigest != receipt.OutputDigest() ||
		grant.ExpiresUnix != original.Autonomous.ExpiresUnix || p.Plan.Slots[0].ID != goalID ||
		slot.Slot.ID != goalID || slot.Slot.Status != imageagent.SlotStatusBlocked ||
		slot.ErrorCode != imageagent.BudgetQuoteUnavailableCode || len(slot.Candidates) != 0 ||
		slot.Closure == nil || slot.Closure.Kind != "not_dispatched" || !slot.Closure.Valid(slot.Attempt) {
		return aiworkbench.ErrUnavailable
	}
	identity := imageagent.SlotExternalEffectIdentity{
		RunScope:     imageagent.RunScope{TenantID: p.Run.TenantID, OwnerUserID: p.Run.UserID, RunID: p.Run.ID},
		PlanRevision: p.Plan.Revision, SlotID: goalID, Attempt: 1,
	}
	if _, err := effects.GetSlotExternalEffectV3(ctx, identity); !errors.Is(err, imageagent.ErrRunNotFound) {
		return aiworkbench.ErrUnavailable
	}
	if _, err := effects.ReadGenerationFact(ctx, identity); !errors.Is(err, imageagent.ErrRunNotFound) {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
