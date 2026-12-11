package httpapi

import (
	"context"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

// Only the task-mode request to the original preview endpoint may carry a
// task-scoped material. A standalone delivery must use its normal materials.
func existingImagePreviewAllowed(action string, body deliveryRequestBody) bool {
	hasExisting := false
	for _, slot := range body.Slots {
		id := slot.Material.ExistingTaskID
		if id != "" {
			if hasExisting || action != "delivery-preview" || id != body.ExistingTaskID ||
				slot.Edit != (asset.DeliveryEdit{Operation: asset.DeliveryDirect}) {
				return false
			}
			hasExisting = true
		}
	}
	return body.ExistingTaskID == "" || hasExisting && acquisitionHTTPUUID(body.ExistingTaskID)
}

func matchesExistingImageGap(slot imageagent.PlannedImageSlot, fill *imageagent.ProductImageExistingFill) bool {
	return fill != nil && slot.Action == "check" && slot.ConfirmedGap && slot.GoalID == fill.GoalID
}

func (r *autonomousImageRuntime) readTaskExistingImage(ctx context.Context, source asset.SourceSelection, taskID string) ([]byte, error) {
	if !r.available() || r.readExistingFill == nil || source.HistoricalSource || source.ContextKind != asset.ImageDeliveryCollectionSource {
		return nil, asset.ErrSourceApprovalForbidden
	}
	scope := aiworkbench.Scope{OrganizationID: source.TenantID, ActorID: source.ActorID}
	task, err := r.app.imageTasks.store.ReadTask(ctx, scope, taskID)
	if err != nil || task.Kind != aiworkbench.ImageTaskKind {
		return nil, asset.ErrSourceApprovalForbidden
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	expected := asset.SourceSelectionRequest{ContextKind: source.ContextKind, ItemID: source.ItemID,
		OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion,
		EffectiveCatalogVersion: source.EffectiveCatalogVersion, ApplyReceiptID: source.ApplyReceiptID, TargetPlatform: "product"}
	if err != nil || intent.Autonomous == nil || intent.Autonomous.ExistingFill == nil ||
		intent.Input.Source != expected || intent.ProductKey != source.ProductKey || intent.MemberID != source.MemberID {
		return nil, asset.ErrSourceApprovalForbidden
	}
	receipt, err := r.app.imageTasks.store.ReadImagePlanningReceipt(ctx, task)
	if err != nil {
		return nil, asset.ErrSourceApprovalForbidden
	}
	if _, err := r.settledPlanning(ctx, task, intent, receipt); err != nil {
		return nil, asset.ErrSourceApprovalForbidden
	}
	fill := intent.Autonomous.ExistingFill
	plan, err := receipt.DecodePlan(*intent.Autonomous)
	if err != nil || len(plan.GenerationSlots()) != 0 ||
		!slices.ContainsFunc(plan.Slots, func(slot imageagent.PlannedImageSlot) bool { return matchesExistingImageGap(slot, fill) }) {
		return nil, asset.ErrSourceApprovalForbidden
	}
	return r.readExistingFill(ctx, source, fill.Media)
}
