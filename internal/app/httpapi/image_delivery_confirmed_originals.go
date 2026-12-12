package httpapi

import (
	"context"
	"errors"
	"reflect"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func (r *autonomousImageRuntime) confirmedOriginalIntent(ctx context.Context, scope aiworkbench.Scope, source asset.SourceSelection, intent aiworkbench.ImageTaskIntent) (aiworkbench.ImageTaskIntent, bool, error) {
	if r == nil || r.app == nil || source.HistoricalSource || intent.Input.Consent == nil || intent.Input.Consent.SingleFill {
		return intent, false, nil
	}
	trial := r.newImageTrial(ctx, scope, source)
	if trial != nil && trial.PriorPlanningTaskID != "" {
		return intent, false, nil
	}
	store := r.app.imageTasks.store
	prior, err := store.LastReviewedOriginalImageTask(ctx, scope, intent)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return intent, false, nil
	}
	if err != nil {
		return intent, false, err
	}
	approved, _, err := aiworkbench.DecodeImageTaskIntent(prior.ExecutionRequest)
	if err != nil {
		return intent, false, err
	}
	if approved.Autonomous == nil || approved.Autonomous.ExistingFill != nil ||
		!sameOriginalReviewGoal(approved, intent, trial) {
		return intent, false, nil
	}
	review, err := store.ReadMixedImageReview(ctx, prior)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return intent, false, nil
	}
	if err != nil || review.Stale {
		return intent, false, err
	}
	file, err := r.app.delivery.Status(ctx, review.Selection.Source, review.FileActionID)
	if errors.Is(err, asset.ErrDeliveryNotFound) {
		return intent, false, nil
	}
	if err != nil {
		return intent, false, err
	}
	return confirmedOriginalSelection(ctx, r.app.delivery, intent, review, file)
}

func sameOriginalReviewGoal(previous, current aiworkbench.ImageTaskIntent, trial *imageagent.ProductImageTrialScope) bool {
	if previous.Input.Source != current.Input.Source || previous.Input.Count != current.Input.Count ||
		previous.Input.Basis != current.Input.Basis || previous.Input.Consent == nil || current.Input.Consent == nil ||
		previous.Input.Consent.Brief != current.Input.Consent.Brief || previous.ProductKey != current.ProductKey ||
		previous.MemberID != current.MemberID || !reflect.DeepEqual(previous.Style, current.Style) {
		return false
	}
	trialOutput := previous.Autonomous.ExpectedPlanningOutputVersion() == imageagent.ProductImageObservationPlanVersion
	if trial == nil {
		return !trialOutput
	}
	return trial.ExistingFill == nil && trialOutput && reflect.DeepEqual(previous.Autonomous.Goals, trial.Goals)
}

func confirmedOriginalSelection(ctx context.Context, delivery *asset.ImageDeliveryService, intent aiworkbench.ImageTaskIntent, review workstore.MixedImageReview,
	file asset.DeliveryRecord) (aiworkbench.ImageTaskIntent, bool, error) {
	selection := review.Selection
	plan := asset.DeliveryReusePlan{Requested: intent.Input.Count, Slots: selection.Slots}
	if review.Partial || review.Approval != nil || selection.Source != intent.Input.Source ||
		selection.Spec != asset.ImageDeliveryBatchSpec || len(review.Files) != intent.Input.Count ||
		len(plan.Slots) != intent.Input.Count || !plan.ValidFor(asset.DeliveryReuseOriginals, intent.Input.Count) ||
		file.State != asset.DeliveryReady || !file.MatchesConfirmation(asset.DeliveryConfirm{
		ActionID: review.FileActionID, Selection: selection, PreviewDigests: mixedPreviewDigests(review.Files),
	}) {
		return intent, false, nil
	}
	for i, reviewed := range review.Files {
		preview, err := delivery.Preview(ctx, selection, i)
		if err != nil {
			return intent, false, err
		}
		if preview.File != reviewed {
			return intent, false, nil
		}
	}
	intent.Version, intent.Plan = aiworkbench.ConfirmedImageReuseIntentVersion, plan
	intent.ConfirmedPreviewDigests = mixedPreviewDigests(review.Files)
	return intent, true, nil
}
