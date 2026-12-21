package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func (b deliveryRequestBody) matchesTrial(trial *imageagent.ProductImageTrialScope) bool {
	if trial == nil {
		return !b.FixedTrial && !b.ExistingFillOnly
	}
	return b.FixedTrial && b.TaskKey == trial.TaskKey && b.ExistingFillOnly == (trial.ExistingFill != nil)
}

type imageDeliveryTaskView struct {
	TaskID         string                  `json:"taskId"`
	ContextID      string                  `json:"contextId"`
	Source         deliverySourceBody      `json:"source"`
	Plan           asset.DeliveryReusePlan `json:"plan"`
	Delivery       *asset.DeliveryRecord   `json:"delivery,omitempty"`
	ReviewRecorded bool                    `json:"reviewRecorded"`
	ReviewChanged  bool                    `json:"reviewChanged,omitempty"`
	Progress       string                  `json:"progress,omitempty"`
	NeedsAttention []string                `json:"needsAttention,omitempty"`
}

func (m fullImageModule) handleImageDeliveryTask(c *gin.Context, ctx context.Context, source asset.SourceSelectionRequest, body deliveryRequestBody, action string) {
	app := m.application
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || app.imageTasks == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	fresh, err := app.imageTasks.freshImageTaskIdentity(ctx, authz.PermissionWorkbenchTaskRead)
	if err != nil || fresh.TenantID != identity.TenantID || fresh.UserID != identity.UserID ||
		fresh.EffectiveMemberID != identity.EffectiveMemberID {
		writeDeliveryError(c, asset.ErrSourceApprovalForbidden)
		return
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, fresh)
	if body.Slot != nil || body.Spec != "" || body.ActionID != "" || body.Slots != nil ||
		(action != "delivery-task-review" && body.PreviewDigests != nil) ||
		(action == "delivery-task-review" && len(body.PreviewDigests) == 0) {
		writeDeliveryError(c, asset.ErrDeliveryInput)
		return
	}
	scope := aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	selected, err := app.delivery.Materials.ReadDeliverySource(ctx, source)
	if err == nil && c.Request.Method != http.MethodGet {
		err = app.delivery.Materials.VerifyDeliveryControl(ctx, selected, asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec})
	}
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	if selected.TenantID != fresh.TenantID || selected.ActorID != fresh.UserID || selected.MemberID != fresh.EffectiveMemberID {
		writeDeliveryError(c, asset.ErrSourceApprovalForbidden)
		return
	}
	store := app.imageTasks.store
	var task aiworkbench.BusinessTask
	if action == "delivery-start" {
		if !acquisitionHTTPUUID(body.TaskKey) || body.Count == nil || body.Basis == nil || (body.FixedTrial && body.Consent == nil) || (body.ExistingFillOnly && !body.FixedTrial) {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		input := aiworkbench.ImageTaskInput{Source: source, Count: *body.Count, Basis: *body.Basis, Consent: body.Consent}
		publicStart := app.autonomous.publicPlanningAvailable(ctx, identity.TenantID)
		taskKey := body.TaskKey
		if input.Consent != nil {
			trial := app.autonomous.newImageTrial(ctx, scope, selected)
			if !body.matchesTrial(trial) || trial != nil && publicStart {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			if !matchesImagePlanningAuthorization(*input.Consent, trial) {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			if trial != nil {
				if strings.TrimSpace(input.Consent.Brief) != "" {
					writeDeliveryError(c, asset.ErrDeliveryInput)
					return
				}
			}
		}
		var replay bool
		task, replay, err = store.CreateImageTask(ctx, scope, taskKey, selected.MemberID, input, func(ctx context.Context) (aiworkbench.ImageTaskIntent, error) {
			// CreateImageTask checks the exact prior request before calling
			// this preparation step. Current model access governs creation only.
			if !app.deliveryTaskStartEnabled {
				return aiworkbench.ImageTaskIntent{}, asset.ErrDeliveryBatchDisabled
			}
			if !publicStart {
				if !app.imageTasks.ordinaryTaskAdmission(identity.TenantID) {
					return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrNotFound
				}
				ordinary, err := app.imageTasks.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchTaskRead)
				if err != nil || ordinary.TenantID != fresh.TenantID || ordinary.UserID != fresh.UserID ||
					ordinary.EffectiveMemberID != fresh.EffectiveMemberID {
					return aiworkbench.ImageTaskIntent{}, asset.ErrSourceApprovalForbidden
				}
			}
			style, err := readProductImageStyle(ctx, app.memberConfiguration, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID})
			if err != nil {
				return aiworkbench.ImageTaskIntent{}, err
			}
			intent := aiworkbench.ImageTaskIntent{Version: aiworkbench.ImageTaskIntentVersion, Key: taskKey,
				MemberID: selected.MemberID, ProductKey: selected.ProductKey, Input: input, Style: style}
			if input.Consent != nil {
				if reuse, ok, err := app.autonomous.confirmedOriginalIntent(ctx, scope, selected, intent); err != nil || ok {
					return reuse, err
				}
				prepared, err := app.autonomous.prepareIntent(ctx, scope, selected, intent, body)
				if err == nil && publicStart && !prepared.Autonomous.PlatformPlanningDefault {
					return aiworkbench.ImageTaskIntent{}, aiworkbench.ErrUnavailable
				}
				return prepared, err
			}
			intent.Plan, err = app.delivery.PlanReuse(ctx, source, input.Basis, input.Count)
			return intent, err
		})
		if replay && (!publicStart || !app.deliveryTaskStartEnabled) {
			action = "delivery-task"
		}
	} else if action == "delivery-start-status" {
		key := c.Param("task_key")
		if !acquisitionHTTPUUID(key) {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		task, err = store.ReadTaskByExecution(ctx, scope, key)
	} else {
		taskID := c.Param("task_id")
		if !acquisitionHTTPUUID(taskID) {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		task, err = store.ReadImageTask(ctx, scope, taskID)
	}
	if err != nil {
		switch {
		case errors.Is(err, asset.ErrDeliveryBatchDisabled), errors.Is(err, asset.ErrDeliveryInput),
			errors.Is(err, asset.ErrSourceApprovalForbidden), errors.Is(err, asset.ErrDeliveryPointsInsufficient):
			writeDeliveryError(c, err)
		default:
			writeAIWorkbenchError(c, err)
		}
		return
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil || task.Kind != aiworkbench.ImageTaskKind || intent.Input.Source != source ||
		intent.MemberID != selected.MemberID || intent.ProductKey != selected.ProductKey {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	// Reusing a trial key may never turn a reuse-only authorization into generation.
	if body.TaskKey != "" && body.ExistingFillOnly != (intent.Autonomous != nil && intent.Autonomous.ExistingFill != nil) {
		writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
		return
	}
	// Lookup only returns the frozen start receipt. Even a replay through
	// the normal start handler may enqueue an interrupted handoff.
	if action == "delivery-start-status" {
		if intent.Key != c.Param("task_key") {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		c.JSON(http.StatusOK, gin.H{"contextId": source.ItemID, "taskId": task.ID,
			"request": deliveryRequestBody{ExistingFillOnly: intent.Autonomous != nil && intent.Autonomous.ExistingFill != nil, TaskKey: intent.Key, Source: body.Source, Count: &intent.Input.Count, Basis: &intent.Input.Basis, Consent: intent.Input.Consent}})
		return
	}
	view := imageDeliveryTaskView{TaskID: task.ID, Source: body.Source, ContextID: source.ItemID, Plan: intent.Plan}
	if intent.Autonomous != nil {
		m.handleAutonomousImageTask(c, ctx, task, intent, selected, body, action, view)
		return
	}
	if action == "delivery-task-advance" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if action == "delivery-task-review" && len(intent.ConfirmedPreviewDigests) != 0 &&
		!slices.Equal(body.PreviewDigests, intent.ConfirmedPreviewDigests) {
		writeDeliveryError(c, asset.ErrDeliveryPreviewChanged)
		return
	}
	review, err := store.ConfirmImageTaskSelection(ctx, scope, task.ID, selected.MemberID, nil)
	if err != nil && !errors.Is(err, aiworkbench.ErrNotFound) {
		writeAIWorkbenchError(c, err)
		return
	}
	selection := asset.DeliverySelection{Spec: asset.ImageDeliveryBatchSpec, Source: source, Slots: intent.Plan.Slots}
	if action == "delivery-task-review" || action == "delivery-task-resume" {
		record, err := confirmOriginalImageDeliveryTask(ctx, app.delivery, store, scope, task.ID, selected.MemberID, selection, review, body.PreviewDigests)
		if err != nil {
			if errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) || errors.Is(err, aiworkbench.ErrInvalid) || errors.Is(err, aiworkbench.ErrUnavailable) {
				writeAIWorkbenchError(c, err)
			} else {
				writeDeliveryError(c, err)
			}
			return
		}
		view.Delivery, view.ReviewRecorded = &record, true
	} else if review.Action.Key != "" {
		view.ReviewRecorded = true
		record, err := readImageTaskFile(ctx, app.delivery, selection, review)
		switch {
		case err == nil:
			view.Delivery = &record
		case errors.Is(err, asset.ErrDeliveryNotFound):
			view.ReviewChanged = review.Action.State == aiworkbench.TaskActionFailed
		default:
			writeDeliveryError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, view)
}

type imageTaskFileDelivery interface {
	Confirm(context.Context, asset.DeliveryConfirm) (asset.DeliveryRecord, error)
	ConfirmNewTaskReview(context.Context, asset.DeliverySelection, []string, func(context.Context) (string, error)) (asset.DeliveryRecord, error)
	Status(context.Context, asset.SourceSelectionRequest, string) (asset.DeliveryRecord, error)
}

type imageTaskReviewStore interface {
	ConfirmImageTaskSelection(context.Context, aiworkbench.Scope, string, string, []string) (workstore.ImageTaskReview, error)
	FinishTaskAction(context.Context, aiworkbench.Scope, string, aiworkbench.TaskActionState, ...string) error
}

func confirmOriginalImageDeliveryTask(ctx context.Context, delivery imageTaskFileDelivery, store imageTaskReviewStore,
	scope aiworkbench.Scope, taskID, memberID string, selection asset.DeliverySelection, review workstore.ImageTaskReview, previews []string) (asset.DeliveryRecord, error) {
	var record asset.DeliveryRecord
	var err error
	if review.Action.Key == "" {
		if previews == nil {
			return record, aiworkbench.ErrNotFound
		}
		record, err = delivery.ConfirmNewTaskReview(ctx, selection, previews, func(ctx context.Context) (string, error) {
			review, err = store.ConfirmImageTaskSelection(ctx, scope, taskID, memberID, previews)
			return review.FileActionID, err
		})
	} else {
		if previews != nil && !slices.Equal(previews, review.PreviewDigests) {
			return record, aiworkbench.ErrIdempotencyConflict
		}
		if review.Action.State == aiworkbench.TaskActionFailed {
			record, err = readImageTaskFile(ctx, delivery, selection, review)
			if errors.Is(err, asset.ErrDeliveryNotFound) {
				return record, asset.ErrDeliveryPreviewChanged
			}
			if err != nil || (record.State != asset.DeliveryPending && record.State != asset.DeliveryClosing) {
				return record, err
			}
		}
		record, err = delivery.Confirm(ctx, asset.DeliveryConfirm{ActionID: review.FileActionID, PreviewDigests: review.PreviewDigests, Selection: selection})
	}
	if err != nil {
		// A confirmed selection may predate a file reservation after an
		// interruption. Only a proven preview mismatch can mark it changed.
		if review.Action.Key != "" && errors.Is(err, asset.ErrDeliveryPreviewChanged) {
			if _, statusErr := readImageTaskFile(ctx, delivery, selection, review); errors.Is(statusErr, asset.ErrDeliveryNotFound) {
				_ = store.FinishTaskAction(ctx, scope, review.Action.Key, aiworkbench.TaskActionFailed, "REVISION_MISMATCH")
			}
		}
		return asset.DeliveryRecord{}, err
	}
	if !record.MatchesConfirmation(asset.DeliveryConfirm{ActionID: review.FileActionID, PreviewDigests: review.PreviewDigests, Selection: selection}) {
		return asset.DeliveryRecord{}, asset.ErrApprovalConflict
	}
	if review.Action.State == aiworkbench.TaskActionFailed {
		return record, nil
	}
	if err := store.FinishTaskAction(ctx, scope, review.Action.Key, aiworkbench.TaskActionComplete); err != nil {
		// A concurrent recovery may have checked for the file just before it
		// was reserved. Once the exact original file exists it owns status.
		if errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			current, readErr := store.ConfirmImageTaskSelection(ctx, scope, taskID, memberID, nil)
			if readErr == nil && current.Action.State == aiworkbench.TaskActionFailed &&
				current.FileActionID == review.FileActionID && slices.Equal(current.PreviewDigests, review.PreviewDigests) {
				return record, nil
			}
		}
		return asset.DeliveryRecord{}, err
	}
	return record, nil
}

func readImageTaskFile(ctx context.Context, delivery imageTaskFileDelivery, selection asset.DeliverySelection, review workstore.ImageTaskReview) (asset.DeliveryRecord, error) {
	record, err := delivery.Status(ctx, selection.Source, review.FileActionID)
	if err == nil && !record.MatchesConfirmation(asset.DeliveryConfirm{ActionID: review.FileActionID, PreviewDigests: review.PreviewDigests, Selection: selection}) {
		return asset.DeliveryRecord{}, asset.ErrApprovalConflict
	}
	return record, err
}

func (a *aiWorkbenchApplication) imageDeliveryTaskView(ctx context.Context, scope aiworkbench.Scope, task aiworkbench.BusinessTask) (workbenchTaskView, error) {
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil {
		return workbenchTaskView{}, aiworkbench.ErrUnavailable
	}
	// Keep the rest of the task list available when current access has changed.
	unavailable := workbenchTaskView{ID: task.ID, Kind: task.Kind, Title: "商品图片当前不可访问", CreatedAt: task.CreatedAt,
		State: aiworkbench.TaskPaused, ProjectionAvailable: true, Reason: "IMAGE_SOURCE_UNAVAILABLE"}
	if a.imageRuntime == nil || a.imageRuntime.restrictedOrganization != "" && a.imageRuntime.restrictedOrganization != scope.OrganizationID {
		return unavailable, nil
	}
	identity, err := a.freshImageTaskIdentity(ctx, authz.PermissionImageAgentRead)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID ||
		identity.EffectiveMemberID != intent.MemberID {
		return unavailable, nil
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	delivery := a.imageRuntime.delivery
	source, err := delivery.Materials.ReadDeliverySource(ctx, intent.Input.Source)
	if err != nil || source.MemberID != intent.MemberID || source.ProductKey != intent.ProductKey ||
		source.ActorID != scope.ActorID || source.TenantID != scope.OrganizationID {
		return unavailable, nil
	}
	view := workbenchTaskView{ID: task.ID, Kind: task.Kind, Title: task.Title, GoalSummary: task.GoalSummary,
		CreatedAt: task.CreatedAt, ProjectionAvailable: true, State: aiworkbench.TaskWaitingConfirmation,
		OperationID: intent.Input.Source.ItemID, ProductKey: intent.ProductKey, TargetPlatform: "product",
		ProductDetailsAvailable: true, ImageSourceKind: intent.Input.Source.ContextKind, ImageSource: &deliverySourceBody{
			PublicationID: intent.Input.Source.OriginalPublicationID, OriginalVersion: strconv.FormatUint(intent.Input.Source.OriginalSnapshotVersion, 10),
			EffectiveVersion: strconv.FormatUint(intent.Input.Source.EffectiveCatalogVersion, 10), ApplyReceiptID: intent.Input.Source.ApplyReceiptID}}
	if intent.Autonomous != nil {
		runtime := a.imageRuntime.autonomous
		if !runtime.available() {
			return unavailable, nil
		}
		if reviewed, err := a.store.ReadMixedImageReview(ctx, task); err == nil {
			view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_DELIVERY_PENDING"
			if record, _, err := runtime.readMixedImageFile(ctx, task, reviewed); err == nil && record.State == asset.DeliveryReady {
				view.State, view.Reason = aiworkbench.TaskCompleted, ""
			}
			return view, nil
		} else if !errors.Is(err, aiworkbench.ErrNotFound) {
			return unavailable, nil
		}
		if source.HistoricalSource {
			view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_AUTONOMOUS_ATTENTION"
			return view, nil
		}
		progress, _, _ := runtime.projectAutonomousImages(ctx, task, intent, false, false)
		switch progress {
		case "ready":
			view.State = aiworkbench.TaskWaitingConfirmation
		case "attention", "retry_ready":
			view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_AUTONOMOUS_ATTENTION"
		default:
			view.State = aiworkbench.TaskRunning
		}
		return view, nil
	}
	if len(intent.Plan.Slots) == 0 {
		view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_MATERIALS_NOT_AVAILABLE"
	}
	review, err := a.store.ConfirmImageTaskSelection(ctx, scope, task.ID, source.MemberID, nil)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return unavailable, nil
	}
	selection := asset.DeliverySelection{Spec: asset.ImageDeliveryBatchSpec, Source: intent.Input.Source, Slots: intent.Plan.Slots}
	record, err := readImageTaskFile(ctx, delivery, selection, review)
	switch {
	case err == nil && record.State == asset.DeliveryReady:
		view.State = aiworkbench.TaskCompleted
	case errors.Is(err, asset.ErrDeliveryNotFound) && review.Action.State == aiworkbench.TaskActionFailed:
		view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_DELIVERY_PREVIEW_CHANGED"
	case err == nil || errors.Is(err, asset.ErrDeliveryNotFound):
		view.State, view.Reason = aiworkbench.TaskPaused, "IMAGE_DELIVERY_PENDING"
	default:
		return unavailable, nil
	}
	return view, nil
}
