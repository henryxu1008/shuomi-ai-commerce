package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func (m fullImageModule) handleAutonomousImageTask(c *gin.Context, ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent,
	source asset.SourceSelection, body deliveryRequestBody, action string, view imageDeliveryTaskView) {
	r := m.application.autonomous
	if !r.available() {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	store := r.app.imageTasks.store
	review, readErr := store.ReadMixedImageReview(ctx, task)
	if readErr == nil {
		if review.Stale {
			r.handleStaleMixedReview(c, ctx, task, source, review, body, action, view)
			return
		}
		view.Plan.Slots, view.ReviewRecorded = review.Selection.Slots, true
		view.Progress = "reviewed"
		if action == "delivery-task-review" && (review.Partial != body.AcceptPartial || !slices.Equal(body.PreviewDigests, mixedPreviewDigests(review.Files))) {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		}
		if action == "delivery-task-review" || action == "delivery-task-resume" {
			record, err := r.completeMixedImageReview(ctx, task, review)
			if err != nil {
				r.reportMixedReviewError(c, ctx, task, review, err)
				return
			}
			view.Delivery = &record
		} else if record, _, err := r.readMixedImageFile(ctx, task, review); err == nil {
			view.Delivery = &record
		} else if !errors.Is(err, asset.ErrDeliveryNotFound) {
			writeDeliveryError(c, err)
			return
		}
		c.JSON(http.StatusOK, view)
		return
	}
	if !errors.Is(readErr, aiworkbench.ErrNotFound) {
		writeAIWorkbenchError(c, readErr)
		return
	}

	direct := intent.Autonomous.UsesDirectSettlement()
	if direct && !source.HistoricalSource && time.Now().Unix() < intent.Autonomous.ExpiresUnix &&
		(action == "delivery-start" || action == "delivery-task-advance" && !body.RetryPlanning) {
		if r.planningWorkerQueue == nil || r.planningWorkerQueue.Start(ctx, productImagePlanningJob(task, intent)) != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
	}
	if !direct && action == "delivery-start" {
		r.continuePlanning(ctx, task, intent, false)
	}
	retryStarted := false
	if body.RetryPlanning && !source.HistoricalSource && r.planningRetryAvailable(ctx, task, intent) {
		retryIntent := intent
		if intent.Autonomous.AllowsPublicPlanningRetry() {
			var err error
			retryIntent, err = r.authorizePublicPlanningRetryIntent(ctx, task, intent)
			if err != nil {
				writeDeliveryError(c, err)
				return
			}
		}
		retryStarted = r.continuePlanning(ctx, task, retryIntent, true)
	}
	if intent.Autonomous.AllowsPublicPlanningRetry() {
		intent = r.readPublicPlanningRetryIntent(ctx, task, intent)
	}
	advance := !direct && action == "delivery-task-advance" && !body.RetryPlanning
	if _, busy := r.inFlight.Load(task.ID); busy {
		advance = false
	}
	if source.HistoricalSource {
		view.Progress = "attention"
		view.NeedsAttention = []string{"商品资料已更新。请从商品详情按新版本重新准备图片。"}
	} else {
		view.Progress, view.Plan.Slots, view.NeedsAttention = r.projectAutonomousImages(ctx, task, intent, advance, false)
		if retryStarted && view.Progress == "retry_ready" {
			view.Progress, view.NeedsAttention = "planning", nil
		}
	}
	if view.Plan.Slots == nil {
		view.Plan.Slots = []asset.DeliverySlot{}
	}
	if action == "delivery-task-resume" {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action == "delivery-task-review" {
		actual := len(view.Plan.Slots)
		if body.AcceptPartial || actual != intent.Input.Count || len(body.PreviewDigests) != actual || view.Progress != "ready" {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		selection := asset.DeliverySelection{Source: intent.Input.Source, Slots: view.Plan.Slots, Spec: asset.ImageDeliveryBatchSpec}
		goals, err := r.mixedReviewGoals(ctx, task, intent)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		review, err := r.prepareMixedImageReview(ctx, goals, source, selection, body.PreviewDigests, false)
		if err == nil {
			review, err = store.BindMixedImageReview(ctx, task, review)
		}
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		record, err := r.completeMixedImageReview(ctx, task, review)
		if err != nil {
			r.reportMixedReviewError(c, ctx, task, review, err)
			return
		}
		view.Progress, view.ReviewRecorded, view.Delivery = "reviewed", true, &record
	}
	c.JSON(http.StatusOK, view)
}

// A stale review can be refreshed only after reading its private file key
// and any completed Asset approval. A replacement review keeps that file key.
func (r *autonomousImageRuntime) handleStaleMixedReview(c *gin.Context, ctx context.Context, task aiworkbench.BusinessTask,
	source asset.SourceSelection, previous workstore.MixedImageReview, body deliveryRequestBody, action string, view imageDeliveryTaskView) {
	if record, _, err := r.readMixedImageFile(ctx, task, previous); err == nil {
		if action == "delivery-task-resume" && (record.State == asset.DeliveryPending || record.State == asset.DeliveryClosing) {
			record, err = r.resumeMixedImageFile(ctx, record)
			if err != nil {
				writeDeliveryError(c, err)
				return
			}
		}
		view.Progress, view.ReviewRecorded, view.Delivery = "reviewed", true, &record
		c.JSON(http.StatusOK, view)
		return
	} else if !errors.Is(err, asset.ErrDeliveryNotFound) {
		writeDeliveryError(c, err)
		return
	}
	selection := previous.Selection
	if previous.Approval != nil {
		rebound, err := r.reboundMixedImages(ctx, task, previous)
		if err == nil {
			selection = rebound
		} else if !errors.Is(err, asset.ErrApprovedAssetsNotReady) {
			writeDeliveryError(c, err)
			return
		}
	}
	view.Progress, view.Plan.Slots = "ready", selection.Slots
	if previous.Partial {
		view.Progress = "attention"
	}
	view.NeedsAttention = []string{"文件预览已变化，请核对当前图片后重新确认。"}
	if action == "delivery-task-review" {
		intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
		if err != nil || intent.Autonomous == nil || body.AcceptPartial != previous.Partial || len(body.PreviewDigests) != len(selection.Slots) {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		goals, err := r.mixedReviewGoals(ctx, task, intent)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		review, err := r.prepareMixedImageReview(ctx, goals, source, selection, body.PreviewDigests, previous.Partial)
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		if review.Approval != nil && previous.Approval != nil {
			review.Approval.ActionID = previous.Approval.ActionID
			preview, err := r.app.selections.Preview(ctx, *review.Approval)
			if err != nil {
				writeDeliveryError(c, err)
				return
			}
			review.Approval.SelectionDigest = preview.Digest
		}
		review.ActionKey, review.FileActionID = previous.ActionKey, previous.FileActionID
		review, err = r.app.imageTasks.store.BindMixedImageReview(ctx, task, review)
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		record, err := r.completeMixedImageReview(ctx, task, review)
		if err != nil {
			r.reportMixedReviewError(c, ctx, task, review, err)
			return
		}
		view.Progress, view.ReviewRecorded, view.Delivery = "reviewed", true, &record
	}
	c.JSON(http.StatusOK, view)
}

func (r *autonomousImageRuntime) reportMixedReviewError(c *gin.Context, ctx context.Context, task aiworkbench.BusinessTask, review workstore.MixedImageReview, err error) {
	stale := errors.Is(err, asset.ErrDeliveryPreviewChanged)
	if errors.Is(err, asset.ErrApprovalConflict) && review.Approval != nil {
		_, readErr := r.app.approvals.ReadApprovalCommit(ctx, task.Scope.OrganizationID, review.Approval.ActionID)
		stale = errors.Is(readErr, asset.ErrApprovedAssetsNotReady)
	}
	if stale {
		_, fileErr := r.app.delivery.Status(ctx, review.Selection.Source, review.FileActionID)
		if errors.Is(fileErr, asset.ErrDeliveryNotFound) {
			_ = r.app.imageTasks.store.FinishTaskAction(ctx, task.Scope, review.ActionKey, aiworkbench.TaskActionFailed, "REVISION_MISMATCH")
			err = asset.ErrDeliveryPreviewChanged
		}
	}
	writeDeliveryError(c, err)
}

const imageDeliveryPointsMessage = "可用 AI 点数不足，请补充点数或联系管理员检查成员额度。"

func (r *autonomousImageRuntime) projectAutonomousImages(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, advance, retry bool) (string, []asset.DeliverySlot, []string) {
	direct := intent.Autonomous.UsesDirectSettlement()
	if direct {
		advance, retry = false, false
	}
	store := r.app.imageTasks.store
	receipt, err := r.readImagePlanningForTask(ctx, task, intent)
	if err != nil && intent.Autonomous.PriorPlanningTaskID != "" {
		return "attention", nil, []string{"暂时无法核对上次的原图判断，请稍后查看原任务。"}
	}
	if errors.Is(err, aiworkbench.ErrNotFound) && advance && (retry || !r.planningRetryAvailable(ctx, task, intent)) {
		modelErr := r.runPlanning(ctx, task, intent, retry)
		if errors.Is(modelErr, asset.ErrDeliveryPointsInsufficient) {
			return "attention", nil, []string{imageDeliveryPointsMessage}
		}
		receipt, err = store.ReadImagePlanningReceipt(ctx, task)
		if modelErr != nil && !errors.Is(modelErr, governed.ErrOutcomeUnknown) && errors.Is(err, aiworkbench.ErrNotFound) {
			invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
			if retry {
				invocation = aiworkbench.ImagePlanningRetryInvocationID(task.ID)
			}
			if fact, valid := r.imagePlanningInvocation(ctx, task, intent, invocation); valid && imagePlanningPointsRejected(fact) {
				return r.imagePlanningPointsStatus(ctx, task, intent, retry), nil, []string{imageDeliveryPointsMessage}
			}
			if retry || !r.planningRetryAvailable(ctx, task, intent) {
				return "attention", nil, []string{"无法完成原图判断，请检查商品资料或图片渠道。"}
			}
		}
	}
	if err != nil {
		if errors.Is(err, aiworkbench.ErrNotFound) {
			fact, valid := r.imagePlanningInvocation(ctx, task, intent, aiworkbench.ImagePlanningInvocationID(task.ID))
			if valid && imagePlanningPointsRejected(fact) {
				return r.imagePlanningPointsStatus(ctx, task, intent, false), nil, []string{imageDeliveryPointsMessage}
			}
			if r.planningRetryAvailable(ctx, task, intent) {
				if intent.Autonomous.AllowsPublicPlanningRetry() {
					return "retry_ready", nil, []string{"上次原图判断被拒绝，预留点数已退回。继续后将再次检查原图，并按实际用量扣点。"}
				}
				return "retry_ready", nil, []string{"上次原图检查未发送，预留点数已退回。可以继续原任务。"}
			}
		}
		if r.planningStopped(ctx, task, intent) {
			return "attention", nil, []string{"未能取得本次原图判断结果。请先核实结果和点数，补图尚未开始。"}
		}
		if direct {
			if message := r.workerPlanningAttention(ctx, task, intent); message != "" {
				return "attention", nil, []string{message}
			}
		}
		return "planning", nil, nil
	}
	plan, err := receipt.DecodePlan(*intent.Autonomous)
	if err != nil {
		return "attention", nil, []string{"无法核对图片方案。"}
	}
	spent, err := r.imagePlanningCostForTask(ctx, task, intent, receipt)
	if err != nil {
		if r.planningStopped(ctx, task, intent) {
			return "attention", nil, []string{"原图判断的费用尚待核实，补图未开始。"}
		}
		if direct {
			if message := r.workerPlanningAttention(ctx, task, intent); message != "" {
				return "attention", nil, []string{message}
			}
		}
		return "planning", nil, nil
	}
	var run imageagent.RunProjection
	var missing []string
	switch intent.CheckAuthorizedSingleFill(plan) {
	case aiworkbench.ErrSingleFillCount:
		return "attention", nil, []string{"未能确认只缺一张图。已保留原图判断，补图尚未开始。"}
	case aiworkbench.ErrSingleFillScene:
		return "attention", nil, []string{"补图方案与已授权场景不符。已保留原图判断，补图尚未开始。"}
	}
	if len(plan.GenerationSlots()) > 0 {
		if intent.Autonomous.ExistingFill != nil {
			return "attention", nil, []string{"本次只使用已有图片，请核对缺少的图位。"}
		}
		if advance {
			run, err = r.startMissingImages(ctx, task, intent, receipt, spent)
		} else {
			run, err = r.app.service.GetPreparedImageSet(ctx, imageagent.ImageSourceContextKind(intent.Input.Source.ContextKind), intent.Input.Source.ItemID, intent.Autonomous.GenerationKey)
		}
		switch {
		case errors.Is(err, asset.ErrDeliveryPointsInsufficient), pointsUnavailable(err), errors.Is(err, imageagent.ErrAutonomousImagePointsInsufficient):
			missing = append(missing, imageDeliveryPointsMessage)
		case err != nil && !errors.Is(err, imageagent.ErrRunNotFound):
			missing = append(missing, "补图未完成，请检查任务授权或图片渠道。")
		}
		if direct && (errors.Is(err, imageagent.ErrRunNotFound) || run.Run.Status == imageagent.RunStatusAwaitingPlanApproval) {
			if message := r.workerPlanningAttention(ctx, task, intent); message != "" {
				missing = append(missing, message)
			}
		}
	}
	slots, unresolved := autonomousReviewSlots(plan, run, task.ID, intent.Autonomous.ExistingFill)
	missing = append(missing, unresolved...)
	switch {
	case len(missing) != 0:
		return "attention", slots, missing
	case len(slots) == intent.Input.Count:
		return "ready", slots, nil
	default:
		return "generating", slots, nil
	}
}

func (r *autonomousImageRuntime) imagePlanningPointsStatus(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, retry bool) string {
	if !retry && r.planningRetryAvailable(ctx, task, intent) {
		return "retry_ready"
	}
	return "attention"
}

func imagePlanningPointsRejected(fact aicapability.InvocationRecord) bool {
	return fact.NotSent() && (fact.ErrorCategory == aicapability.ErrorOrganizationPointBalance ||
		fact.ErrorCategory == aicapability.ErrorMemberPointLimit)
}

func autonomousReviewSlots(plan imageagent.ProductImagePlan, run imageagent.RunProjection, taskID string, fill *imageagent.ProductImageExistingFill) ([]asset.DeliverySlot, []string) {
	slots := make([]asset.DeliverySlot, 0, len(plan.Slots))
	var messages []string
	candidates := make(map[string]asset.ImageSetChoice)
	pointsDenied := make(map[string]bool)
	closed := imageagent.ImageSetClosedRunStatus(run.Run.Status)
	if run.Plan.Set != nil && run.Plan.Set.Autonomous != nil && run.Plan.Set.Autonomous.TaskID == taskID {
		for _, item := range run.Slots {
			if item.Slot.Status == imageagent.SlotStatusBlocked && item.ErrorCode == imageagent.SlotPointsInsufficientCode {
				pointsDenied[item.Slot.ID] = true
			}
		}
		if digest, err := imageagent.ImageSetCandidateResultDigest(run); err == nil && digest == run.ResultDigest {
			for _, item := range run.Slots {
				if item.Slot.Status == imageagent.SlotStatusAccepted {
					candidates[item.Slot.ID] = asset.ImageSetChoice{Kind: "generated", RunID: run.Run.ID, SlotID: item.Slot.ID,
						Attempt: item.Attempt, AssetID: item.Candidates[0].AssetID, PlanRevision: run.Plan.Revision, ResultDigest: digest}
				}
			}
		}
	}
	for index, slot := range plan.Slots {
		switch slot.Action {
		case "reuse", "pad":
			slots = append(slots, asset.DeliverySlot{Material: asset.DeliveryMaterial{SourceID: slot.SourceID},
				Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}})
		case "generate":
			if candidate, ok := candidates[slot.GoalID]; ok {
				slots = append(slots, asset.DeliverySlot{Material: asset.DeliveryMaterial{Candidate: &candidate}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryDirect}})
			} else if closed {
				reason := "补图尚未达到可审核状态。"
				if pointsDenied[slot.GoalID] {
					reason = imageDeliveryPointsMessage
				}
				messages = append(messages, imageReviewSlotMessage(index, slot, reason))
			}
		case "check":
			if matchesExistingImageGap(slot, fill) {
				slots = append(slots, asset.DeliverySlot{Material: asset.DeliveryMaterial{ExistingTaskID: taskID},
					Edit: asset.DeliveryEdit{Operation: asset.DeliveryDirect}})
			} else {
				messages = append(messages, imageReviewSlotMessage(index, slot, slot.Reason))
			}
		}
	}
	return slots, messages
}

func imageReviewSlotMessage(index int, slot imageagent.PlannedImageSlot, reason string) string {
	definitions := agentconfig.CarouselContentTasks()
	if slot.Group == "detail" {
		definitions = agentconfig.DetailContentTasks()
	}
	title := fmt.Sprintf("第 %d 张", index+1)
	for _, definition := range definitions {
		if definition.Purpose == slot.Purpose {
			title += " · " + definition.Label
			break
		}
	}
	title += "："
	// Keep the existing response bound after adding the customer-visible title.
	if limit := 512 - len(title); len(reason) > limit {
		end := limit - len("…")
		for !utf8.RuneStart(reason[end]) {
			end--
		}
		reason = reason[:end] + "…"
	}
	return title + reason
}

func mixedPreviewDigests(files []asset.DeliveryFile) []string {
	out := make([]string, 0, len(files))
	for _, file := range files {
		out = append(out, file.PreviewDigest)
	}
	return out
}

func (r *autonomousImageRuntime) mixedReviewGoals(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) ([]imageagent.ProductImageGoal, error) {
	if intent.Style != nil {
		return intent.Autonomous.Goals, nil
	}
	receipt, err := r.readImagePlanningForTask(ctx, task, intent)
	if err != nil {
		return nil, err
	}
	plan, err := receipt.DecodePlan(*intent.Autonomous)
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	return plan.ResolvedGoals(receipt.Basis), nil
}

func (r *autonomousImageRuntime) prepareMixedImageReview(ctx context.Context, goals []imageagent.ProductImageGoal, source asset.SourceSelection,
	selection asset.DeliverySelection, previews []string, partial bool) (workstore.MixedImageReview, error) {
	file, err := uuid.NewRandom()
	if err != nil {
		return workstore.MixedImageReview{}, err
	}
	review := workstore.MixedImageReview{Selection: selection, FileActionID: file.String(), Partial: partial}
	for i := range selection.Slots {
		transformed, err := r.app.delivery.Preview(ctx, selection, i)
		if err != nil {
			return workstore.MixedImageReview{}, err
		}
		if transformed.File.PreviewDigest != previews[i] {
			return workstore.MixedImageReview{}, asset.ErrDeliveryPreviewChanged
		}
		review.Files = append(review.Files, transformed.File)
	}
	command, err := r.mixedImageApproval(ctx, goals, source, selection)
	if err != nil {
		return workstore.MixedImageReview{}, err
	}
	review.Approval = command
	return review, nil
}

func (r *autonomousImageRuntime) mixedImageApproval(ctx context.Context, goals []imageagent.ProductImageGoal, source asset.SourceSelection, selection asset.DeliverySelection) (*asset.ImageSetCommand, error) {
	var generated []asset.ImageSetChoice
	var binding asset.ImageSetResultBinding
	for _, slot := range selection.Slots {
		if c := slot.Material.Candidate; c != nil {
			generated = append(generated, *c)
			binding = asset.ImageSetResultBinding{RunID: c.RunID, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest}
		}
	}
	if len(generated) == 0 {
		return nil, nil
	}
	scope := asset.InventoryScope{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: source.EffectiveCatalogVersion}
	inventory, err := r.app.inventories.ReadImageSetInventory(ctx, scope)
	if err != nil || inventory.Scope != scope {
		return nil, asset.ErrApprovalConflict
	}
	approval, err := uuid.NewRandom()
	if err != nil {
		return nil, err
	}
	command := &asset.ImageSetCommand{ActionID: approval.String(), Source: selection.Source,
		ApprovingResult: binding, ExpectedHead: inventory.Head}
	positions := make(map[string]int)
	groups := make(map[string]string, len(goals))
	for _, goal := range goals {
		groups[goal.ID] = goal.Group
	}
	for _, previous := range inventory.Assets {
		if previous.Presentation == nil || inventory.ApprovalActionID == "" {
			return nil, asset.ErrApprovalConflict
		}
		group := previous.Presentation.Group
		positions[group] = max(positions[group], previous.Presentation.Order)
		command.Choices = append(command.Choices, asset.ImageSetChoice{Kind: "approved", ApprovalActionID: inventory.ApprovalActionID,
			AssetID: previous.ID, Presentation: *previous.Presentation, OfficialPlacement: previous.OfficialPlacement})
	}
	for _, candidate := range generated {
		group := groups[candidate.SlotID]
		if group == "" {
			return nil, asset.ErrApprovalConflict
		}
		positions[group]++
		candidate.Presentation = asset.ImagePresentation{Group: group, Order: positions[group]}
		command.Choices = append(command.Choices, candidate)
	}
	preview, err := r.app.selections.Preview(ctx, *command)
	if err != nil {
		return nil, err
	}
	command.SelectionDigest = preview.Digest
	return command, nil
}

func (r *autonomousImageRuntime) completeMixedImageReview(ctx context.Context, task aiworkbench.BusinessTask, review workstore.MixedImageReview) (asset.DeliveryRecord, error) {
	if record, matched, err := r.readMixedImageFile(ctx, task, review); err == nil {
		if record.State == asset.DeliveryPending || record.State == asset.DeliveryClosing {
			record, err = r.resumeMixedImageFile(ctx, record)
			if err != nil {
				return asset.DeliveryRecord{}, err
			}
		}
		return record, r.finishReadyMixedReview(ctx, task, matched, record)
	} else if !errors.Is(err, asset.ErrDeliveryNotFound) {
		return asset.DeliveryRecord{}, err
	}
	selection, err := r.reboundMixedImages(ctx, task, review)
	if errors.Is(err, asset.ErrApprovedAssetsNotReady) && review.Approval != nil {
		if _, writeErr := r.app.selections.Select(ctx, *review.Approval); writeErr != nil && !errors.Is(writeErr, asset.ErrApprovalConflict) {
			return asset.DeliveryRecord{}, writeErr
		}
		selection, err = r.reboundMixedImages(ctx, task, review)
		if errors.Is(err, asset.ErrApprovedAssetsNotReady) {
			return asset.DeliveryRecord{}, asset.ErrApprovalConflict
		}
	}
	if err != nil {
		return asset.DeliveryRecord{}, err
	}
	var digests []string
	for i := range selection.Slots {
		preview, err := r.app.delivery.Preview(ctx, selection, i)
		if err != nil {
			return asset.DeliveryRecord{}, err
		}
		if !sameReviewedImageBytes(preview.File, review.Files[i]) {
			return asset.DeliveryRecord{}, asset.ErrDeliveryPreviewChanged
		}
		digests = append(digests, preview.File.PreviewDigest)
	}
	confirmation := asset.DeliveryConfirm{ActionID: review.FileActionID, Selection: selection, PreviewDigests: digests}
	record, err := r.app.delivery.Confirm(ctx, confirmation)
	if err != nil {
		return asset.DeliveryRecord{}, err
	}
	if !record.MatchesConfirmation(confirmation) {
		return asset.DeliveryRecord{}, asset.ErrApprovalConflict
	}
	return record, r.finishReadyMixedReview(ctx, task, review, record)
}

// Call only after the file has been matched to this exact review revision.
func (r *autonomousImageRuntime) finishReadyMixedReview(ctx context.Context, task aiworkbench.BusinessTask, review workstore.MixedImageReview, record asset.DeliveryRecord) error {
	if record.State != asset.DeliveryReady || review.State != aiworkbench.TaskActionClaimed ||
		r.mixedFileMayBelongToEarlierReview(ctx, task, review, record) {
		return nil
	}
	store := r.app.imageTasks.store
	err := store.FinishTaskAction(ctx, task.Scope, review.ActionKey, aiworkbench.TaskActionComplete)
	if errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
		// A stale-review recovery may have marked this revision before the file was reserved.
		// The exact ready file still owns delivery status in that race.
		current, readErr := store.ReadMixedImageReviewBefore(ctx, task, review.Revision+1)
		if readErr == nil && current.ActionKey == review.ActionKey && current.Stale {
			return nil
		}
	}
	return err
}

// A file can be recovered by its reviewed bytes even when approving generated
// materials changed its preview digests. A completion write additionally needs
// to rule out earlier reviews that could have won the shared file key.
func (r *autonomousImageRuntime) mixedFileMayBelongToEarlierReview(ctx context.Context, task aiworkbench.BusinessTask,
	review workstore.MixedImageReview, record asset.DeliveryRecord) bool {
	if review.Approval == nil && slices.Equal(review.Files, record.Manifest.Files) {
		return false
	}
	for before := review.Revision; before > 1; {
		older, err := r.app.imageTasks.store.ReadMixedImageReviewBefore(ctx, task, before)
		if err != nil || older.Revision >= before {
			return true
		}
		if older.FileActionID == record.ActionID && slices.EqualFunc(older.Files, record.Manifest.Files, sameReviewedImageBytes) {
			return true
		}
		before = older.Revision
	}
	return false
}

func (r *autonomousImageRuntime) readMixedImageFile(ctx context.Context, task aiworkbench.BusinessTask, review workstore.MixedImageReview) (asset.DeliveryRecord, workstore.MixedImageReview, error) {
	record, err := r.app.delivery.Status(ctx, review.Selection.Source, review.FileActionID)
	if err != nil {
		return asset.DeliveryRecord{}, workstore.MixedImageReview{}, err
	}
	for {
		if r.fileMatchesMixedReview(ctx, task, record, review) {
			return record, review, nil
		}
		if review.Revision <= 1 {
			return asset.DeliveryRecord{}, workstore.MixedImageReview{}, asset.ErrApprovalConflict
		}
		older, err := r.app.imageTasks.store.ReadMixedImageReviewBefore(ctx, task, review.Revision)
		if err != nil || older.FileActionID != record.ActionID || older.Revision >= review.Revision {
			return asset.DeliveryRecord{}, workstore.MixedImageReview{}, asset.ErrApprovalConflict
		}
		review = older
	}
}

func (r *autonomousImageRuntime) resumeMixedImageFile(ctx context.Context, record asset.DeliveryRecord) (asset.DeliveryRecord, error) {
	return r.app.delivery.Confirm(ctx, asset.DeliveryConfirm{ActionID: record.ActionID, Selection: record.Selection,
		PreviewDigests: mixedPreviewDigests(record.Manifest.Files)})
}

func (r *autonomousImageRuntime) fileMatchesMixedReview(ctx context.Context, task aiworkbench.BusinessTask, record asset.DeliveryRecord, review workstore.MixedImageReview) bool {
	selection, err := r.reboundMixedImages(ctx, task, review)
	return err == nil && record.MatchesConfirmation(asset.DeliveryConfirm{
		ActionID: review.FileActionID, Selection: selection, PreviewDigests: mixedPreviewDigests(record.Manifest.Files)}) &&
		slices.EqualFunc(record.Manifest.Files, review.Files, sameReviewedImageBytes)
}

func sameReviewedImageBytes(left, right asset.DeliveryFile) bool {
	return left.InputSHA256 == right.InputSHA256 && left.OutputSHA256 == right.OutputSHA256 && left.Bytes == right.Bytes
}

func (r *autonomousImageRuntime) reboundMixedImages(ctx context.Context, task aiworkbench.BusinessTask, review workstore.MixedImageReview) (asset.DeliverySelection, error) {
	selection := review.Selection
	if review.Approval == nil {
		return selection, nil
	}
	commit, err := r.app.approvals.ReadApprovalCommit(ctx, task.Scope.OrganizationID, review.Approval.ActionID)
	if err != nil {
		return asset.DeliverySelection{}, err
	}
	if commit.TenantID != task.Scope.OrganizationID || commit.ProductKey != task.ProductKey || commit.ActionID != review.Approval.ActionID {
		return asset.DeliverySelection{}, asset.ErrApprovalConflict
	}
	winner, err := mixedImageApprovalWinner(review, commit, func(revision int64) (workstore.MixedImageReview, error) {
		return r.app.imageTasks.store.ReadMixedImageReviewBefore(ctx, task, revision)
	})
	if err != nil {
		return asset.DeliverySelection{}, err
	}
	command := *winner.Approval
	selection.Slots = slices.Clone(selection.Slots)
	for i, slot := range selection.Slots {
		candidate := slot.Material.Candidate
		if candidate == nil {
			continue
		}
		index := slices.IndexFunc(command.Choices, func(choice asset.ImageSetChoice) bool {
			return choice.Kind == "generated" && choice.RunID == candidate.RunID && choice.SlotID == candidate.SlotID &&
				choice.PlanRevision == candidate.PlanRevision && choice.Attempt == candidate.Attempt && choice.AssetID == candidate.AssetID && choice.ResultDigest == candidate.ResultDigest
		})
		if index < 0 {
			return asset.DeliverySelection{}, asset.ErrApprovalConflict
		}
		saved := commit.Assets[index]
		if saved.RunID != candidate.RunID || saved.SlotID != candidate.SlotID || saved.PlanRevision != candidate.PlanRevision || saved.Attempt != candidate.Attempt || saved.GenerationEvidence == nil {
			return asset.DeliverySelection{}, asset.ErrApprovalConflict
		}
		selection.Slots[i].Material = asset.DeliveryMaterial{ApprovalActionID: commit.ActionID, AssetID: saved.ID}
	}
	return selection, nil
}

func mixedImageApprovalWinner(review workstore.MixedImageReview, commit asset.ApprovalCommit,
	older func(int64) (workstore.MixedImageReview, error)) (workstore.MixedImageReview, error) {
	for {
		command := review.Approval
		if command != nil && commit.ImageSet != nil && commit.ActionID == command.ActionID &&
			commit.ImageSet.Digest == command.SelectionDigest && commit.ImageSet.RequestDigest == asset.ImageSetRequestDigest(*command) &&
			len(commit.Assets) == len(command.Choices) {
			return review, nil
		}
		if review.Revision <= 1 {
			break
		}
		prior, err := older(review.Revision)
		if err != nil || prior.FileActionID != review.FileActionID || prior.Revision >= review.Revision {
			break
		}
		review = prior
	}
	return workstore.MixedImageReview{}, asset.ErrApprovalConflict
}
