package httpapi

import (
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"context"
	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

func (a *fullImageApplication) deliveryOptions(ctx context.Context, identity imageagent.ExecutionIdentity, binding imageagent.ImageSourceBinding) gin.H {
	approved := make([]gin.H, 0)
	managed := make([]gin.H, 0)
	source := asset.SourceSelection{ContextKind: string(binding.ContextKind), TenantID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.MemberID,
		ItemID: binding.OperationID, ProductKey: binding.ProductID, OriginalPublicationID: binding.OriginalPublicationID, OriginalSnapshotVersion: binding.OriginalVersion,
		EffectiveCatalogVersion: binding.EffectiveVersion, ApplyReceiptID: binding.ApplyReceiptID}
	if materials, ok := a.delivery.Materials.(imageapp.DeliveryMaterials); ok {
		originals, err := materials.ManagedOriginals(ctx, source)
		if err == nil {
			for _, image := range originals {
				managed = append(managed, gin.H{"id": image.ID, "displayUrl": image.URL, "width": image.Width, "height": image.Height})
			}
		}
	}
	scope := asset.InventoryScope{TenantID: identity.TenantID, ProductKey: binding.ProductID, TargetPlatform: "product", SourceSnapshotVersion: binding.EffectiveVersion}
	inventory, err := a.inventories.ReadImageSetInventory(ctx, scope)
	if err == nil && inventory.Scope == scope && inventory.ApprovalActionID != "" {
		images, err := imageapp.ReadApprovedDeliveryImages(ctx, a.approvals, source, inventory.ApprovalActionID)
		if err == nil {
			for _, image := range images {
				approved = append(approved, gin.H{"approvalActionId": inventory.ApprovalActionID, "assetId": image.ID, "displayUrl": image.URL, "width": image.Width, "height": image.Height})
			}
		}
	}
	options := gin.H{"spec": asset.ImageDeliverySpec, "width": asset.ImageDeliverySide, "height": asset.ImageDeliverySide,
		"maxBytes": asset.ImageDeliveryFileLimit, "writeEnabled": !a.executionDisabled, "approved": approved, "managedOriginals": managed}
	if a.delivery.BatchEnabled {
		options["batchSpec"] = asset.ImageDeliveryBatchSpec
	}
	if a.imageTasks != nil {
		options["taskSupported"] = true
		if a.deliveryTaskStartEnabled && a.delivery.BatchEnabled &&
			(a.imageTasks.ordinaryTaskAdmission(identity.TenantID) || a.autonomous.publicPlanningAvailable(ctx, identity.TenantID)) {
			options["taskStartSupported"] = true
			if a.autonomous.available() {
				if count, singleFill := a.autonomous.deliveryPlanningOptions(ctx, identity, binding); count != 0 {
					options["autonomousSupported"] = true
					options["autonomousMaxImages"] = count
					if singleFill {
						options["singleFillSupported"] = true
					}
					if trial := a.autonomous.newImageTrial(ctx, aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, source); trial != nil {
						options["fixedTrialGoal"] = true
						options["fixedTrialTaskKey"] = trial.TaskKey
						if trial.ExistingFill != nil {
							options["existingFillTrial"] = true
						}
						if trial.PriorPlanningTaskID != "" {
							options["planningContinuationTrial"] = true
						}
					}
				}
			}
		}
	}
	return options
}

func (m fullImageModule) deliveryRoutes() []httproute.Descriptor {
	var routes []httproute.Descriptor
	for _, owner := range m.routeOwners() {
		if !owner.kind.SupportsProductDelivery() {
			continue
		}
		for _, spec := range []struct{ method, path, name string }{
			{http.MethodPost, "/delivery/plan", "delivery-plan"},
			{http.MethodPost, "/delivery/start", "delivery-start"},
			{http.MethodGet, "/delivery/starts/:task_key", "delivery-start-status"},
			{http.MethodGet, "/delivery/tasks/:task_id", "delivery-task"},
			{http.MethodPost, "/delivery/tasks/:task_id/advance", "delivery-task-advance"},
			{http.MethodPost, "/delivery/tasks/:task_id/review", "delivery-task-review"},
			{http.MethodPost, "/delivery/tasks/:task_id/resume", "delivery-task-resume"},
			{http.MethodPost, "/delivery/preview", "delivery-preview"},
			{http.MethodPost, "/delivery/confirm", "delivery-confirm"},
			{http.MethodGet, "/delivery/actions/:action_id", "delivery-status"},
			{http.MethodGet, "/delivery/actions/:action_id/download", "delivery-download"},
			{http.MethodPost, "/delivery/actions/:action_id/close", "delivery-close"},
		} {
			permission := authz.PermissionImageAgentWrite
			if spec.method == http.MethodGet {
				permission = authz.PermissionImageAgentRead
			}
			routes = append(routes, httproute.Descriptor{Method: spec.method, Path: owner.base + spec.path,
				Module: m.Name(), Permission: permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity,
				OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: 30 * time.Second,
				Handler: func(c *gin.Context) { m.handle(c, owner.kind, c.Param(owner.param), spec.name) },
			})
		}
	}
	return routes
}

type deliverySourceBody struct {
	PublicationID    string `json:"publicationId"`
	OriginalVersion  string `json:"originalVersion"`
	EffectiveVersion string `json:"effectiveVersion"`
	ApplyReceiptID   string `json:"applyReceiptId,omitempty"`
}

func (s deliverySourceBody) selection(kind imageagent.ImageSourceContextKind, contextID string) (asset.SourceSelectionRequest, error) {
	original, err := fullImageCatalogVersion(s.OriginalVersion)
	if err != nil || original == 0 || s.PublicationID == "" || len(s.PublicationID) > 128 {
		return asset.SourceSelectionRequest{}, asset.ErrDeliveryInput
	}
	effective, err := fullImageCatalogVersion(s.EffectiveVersion)
	if err != nil || effective < original ||
		(s.ApplyReceiptID == "" && effective != original) || (s.ApplyReceiptID != "" && (!acquisitionHTTPUUID(s.ApplyReceiptID) || effective == original)) {
		return asset.SourceSelectionRequest{}, asset.ErrDeliveryInput
	}
	return asset.SourceSelectionRequest{ContextKind: string(kind), ItemID: contextID,
		OriginalPublicationID: s.PublicationID, OriginalSnapshotVersion: original, EffectiveCatalogVersion: effective,
		ApplyReceiptID: s.ApplyReceiptID, TargetPlatform: "product"}, nil
}

type deliveryRequestBody struct {
	ExistingFillOnly bool                                `json:"existingFillOnly,omitempty"`
	FixedTrial       bool                                `json:"fixedTrial,omitempty"`
	RetryPlanning    bool                                `json:"retryPlanning,omitempty"`
	AcceptPartial    bool                                `json:"acceptPartial,omitempty"`
	Consent          *aiworkbench.AutonomousImageConsent `json:"consent,omitempty"`
	Spec             string                              `json:"spec,omitempty"`
	Source           deliverySourceBody                  `json:"source"`
	Slots            []asset.DeliverySlot                `json:"slots,omitempty"`
	PreviewDigests   []string                            `json:"previewDigests,omitempty"`
	ActionID         string                              `json:"actionId,omitempty"`
	Slot             *int                                `json:"slot,omitempty"`
	Basis            *asset.DeliveryReuseSource          `json:"basis,omitempty"`
	Count            *int                                `json:"count,omitempty"`
	TaskKey          string                              `json:"taskKey,omitempty"`
	ExistingTaskID   string                              `json:"existingTaskId,omitempty"`
}

func (m fullImageModule) handleDelivery(c *gin.Context, kind imageagent.ImageSourceContextKind, contextID, action string) {
	app := m.application
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if app.delivery == nil {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	ctx, err := m.bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		writeFullImageError(c, err, false)
		return
	}
	var body deliveryRequestBody
	if c.Request.Method == http.MethodGet {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		query := c.Request.URL.Query()
		for key, values := range query {
			if len(values) != 1 || key != "publicationId" && key != "originalVersion" && key != "effectiveVersion" && key != "applyReceiptId" {
				writeDeliveryError(c, asset.ErrDeliveryInput)
				return
			}
		}
		body.Source = deliverySourceBody{query.Get("publicationId"), query.Get("originalVersion"), query.Get("effectiveVersion"), query.Get("applyReceiptId")}
	} else {
		if c.Request.URL.RawQuery != "" || readFullImageJSON(c.Request, &body) != nil {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
	}
	source, err := body.Source.selection(kind, contextID)
	if err != nil {
		writeDeliveryError(c, err)
		return
	}
	if (action != "delivery-plan" && action != "delivery-start" && (body.Basis != nil || body.Count != nil)) ||
		(action != "delivery-start" && (body.TaskKey != "" || body.Consent != nil || body.FixedTrial || body.ExistingFillOnly)) ||
		(action != "delivery-task-review" && body.AcceptPartial) {
		writeDeliveryError(c, asset.ErrDeliveryInput)
		return
	}
	if c.Request.Method == http.MethodPost && action != "delivery-close" {
		release, err := app.capacity.Acquire(ctx, 1)
		if err != nil {
			writeFullImageError(c, err, false)
			return
		}
		defer release()
	}
	if body.RetryPlanning && action != "delivery-task-advance" {
		writeDeliveryError(c, asset.ErrDeliveryInput)
		return
	}
	if !existingImagePreviewAllowed(action, body) {
		writeDeliveryError(c, asset.ErrDeliveryInput)
		return
	}
	selection := asset.DeliverySelection{Source: source, Slots: body.Slots, Spec: body.Spec}
	switch action {
	case "delivery-start", "delivery-start-status", "delivery-task", "delivery-task-advance", "delivery-task-review", "delivery-task-resume":
		m.handleImageDeliveryTask(c, ctx, source, body, action)
	case "delivery-plan":
		if body.Basis == nil || body.Count == nil || body.Slot != nil || body.Spec != "" || body.ActionID != "" || body.Slots != nil || body.PreviewDigests != nil {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		plan, err := app.delivery.PlanReuse(ctx, source, *body.Basis, *body.Count)
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"contextId": contextID, "requested": plan.Requested, "slots": plan.Slots})
	case "delivery-preview":
		if body.Slot == nil || body.ActionID != "" || len(body.PreviewDigests) != 0 {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		image, err := app.delivery.Preview(ctx, selection, *body.Slot)
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.Header("X-Image-Delivery-SHA256", image.File.OutputSHA256)
		c.Header("X-Image-Delivery-Preview", image.File.PreviewDigest)
		c.Header("Content-Length", strconv.Itoa(len(image.PNG)))
		c.Data(http.StatusOK, "image/png", image.PNG)
	case "delivery-confirm":
		if body.Slot != nil {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		record, err := app.delivery.Confirm(ctx, asset.DeliveryConfirm{Selection: selection, PreviewDigests: body.PreviewDigests, ActionID: body.ActionID})
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.JSON(http.StatusOK, record)
	case "delivery-status":
		record, err := app.delivery.Status(ctx, source, c.Param("action_id"))
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.JSON(http.StatusOK, record)
	case "delivery-download":
		raw, spec, err := app.delivery.Download(ctx, source, c.Param("action_id"))
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.Header("Content-Disposition", `attachment; filename="product-images.zip"`)
		if spec == asset.ImageDeliveryBatchSpec {
			c.Header("X-Image-Delivery-Spec", spec)
		}
		c.Header("Content-Length", strconv.Itoa(len(raw)))
		c.Data(http.StatusOK, "application/zip", raw)
	case "delivery-close":
		if body.Spec != "" || body.Slot != nil || len(body.Slots) != 0 || len(body.PreviewDigests) != 0 || body.ActionID != "" {
			writeDeliveryError(c, asset.ErrDeliveryInput)
			return
		}
		record, err := app.delivery.Close(ctx, source, c.Param("action_id"))
		if err != nil {
			writeDeliveryError(c, err)
			return
		}
		c.JSON(http.StatusOK, record)
	}
}

func writeDeliveryError(c *gin.Context, err error) {
	status, code := http.StatusBadRequest, "IMAGE_DELIVERY_INPUT"
	switch {
	case errors.Is(err, asset.ErrDeliveryInput):
	case errors.Is(err, asset.ErrDeliveryPointsInsufficient):
		status, code = http.StatusConflict, "IMAGE_DELIVERY_POINTS_INSUFFICIENT"
	case errors.Is(err, asset.ErrDeliveryBatchDisabled):
		status, code = http.StatusConflict, "IMAGE_DELIVERY_BATCH_DISABLED"
	case errors.Is(err, asset.ErrDeliveryImage):
		code = "IMAGE_DELIVERY_FORMAT"
	case errors.Is(err, asset.ErrDeliveryCrop):
		code = "IMAGE_DELIVERY_CROP"
	case errors.Is(err, asset.ErrDeliveryDirect):
		code = "IMAGE_DELIVERY_DIRECT"
	case errors.Is(err, asset.ErrDeliverySize):
		code = "IMAGE_DELIVERY_SIZE"
	case errors.Is(err, asset.ErrDeliveryNotFound):
		status, code = http.StatusNotFound, "IMAGE_DELIVERY_NOT_FOUND"
	case errors.Is(err, asset.ErrDeliveryPreviewChanged):
		status, code = http.StatusConflict, "IMAGE_DELIVERY_PREVIEW_CHANGED"
	case errors.Is(err, asset.ErrDeliveryPending):
		status, code = http.StatusConflict, "IMAGE_DELIVERY_PENDING"
	case errors.Is(err, asset.ErrDeliveryArchive), errors.Is(err, asset.ErrDeliveryObjectMissing):
		status, code = http.StatusServiceUnavailable, "IMAGE_DELIVERY_FILE_UNAVAILABLE"
	default:
		writeFullImageError(c, err, false)
		return
	}
	c.JSON(status, gin.H{"code": code})
}

// Only a complete public carousel for the current own product may replace
// the default view. Do not project SKU, color, detail or historical images.
func (a *fullImageApplication) selectedProductGallery(ctx context.Context, id imageagent.ExecutionIdentity, prepared imageagent.ImageSetPreparation) []gin.H {
	b := prepared.Source
	scope := asset.InventoryScope{TenantID: id.TenantID, ProductKey: b.ProductID, TargetPlatform: "product", SourceSnapshotVersion: b.EffectiveVersion}
	current, err := a.inventories.ReadImageSetInventory(ctx, scope)
	if err != nil || current.Scope != scope || !current.Head.Valid() || current.ApprovalActionID == "" || current.Head.ActionID != current.ApprovalActionID {
		return nil
	}
	source := asset.SourceSelection{
		ContextKind: string(b.ContextKind), ItemID: b.OperationID, ProductKey: b.ProductID,
		TenantID: id.TenantID, ActorID: id.UserID, MemberID: id.MemberID,
		OwnProduct: prepared.OwnProduct, GeneratedArtwork: prepared.GeneratedArtwork, HistoricalSource: prepared.HistoricalSource,
		OriginalPublicationID: b.OriginalPublicationID, OriginalSnapshotVersion: b.OriginalVersion,
		EffectiveCatalogVersion: b.EffectiveVersion, ApplyReceiptID: b.ApplyReceiptID,
	}
	images, err := imageapp.ReadProductImageSelection(ctx, a.approvals, source, current.ApprovalActionID, prepared.Catalog)
	if err != nil || !reflect.DeepEqual(images, current.Assets) {
		return nil
	}
	out := make([]gin.H, len(images))
	for _, image := range images {
		p := image.Presentation
		if p == nil || p.Group != "carousel" || p.VariantID != "" || p.Color != "" || p.Order < 1 || p.Order > len(out) || out[p.Order-1] != nil {
			return nil
		}
		out[p.Order-1] = gin.H{"url": image.URL, "generated": image.GenerationEvidence != nil}
	}
	return out
}
