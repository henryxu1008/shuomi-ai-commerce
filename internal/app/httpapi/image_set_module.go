package httpapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	skillcap "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"golang.org/x/sync/errgroup"
	sigjson "sigs.k8s.io/json"
)

const acquisitionImageSetBase = productAcquisitionBase + "/:operation_id/images"
const listingImageSetBase = "/api/v1/workbench/supply-preparations/sources/:source_id/images"
const ownProductImageSetBase = "/api/v1/workbench/collections/items/:item_id/images"

type fullImageModule struct {
	ownProduct  bool
	application *fullImageApplication
	bind        func(context.Context, string) (context.Context, error)
}

func (fullImageModule) Name() string                { return "product-image-set" }
func (fullImageModule) Enabled(*config.Config) bool { return true }
func (m fullImageModule) Register(reg *modulecontract.Registry) error {
	if m.application == nil || m.bind == nil {
		return imageagent.ErrCommandBlocked
	}
	reg.AddRoutes(m.routes()...)
	return nil
}

type fullImagePrepareBody struct {
	Gallery     *imageagent.GalleryStage            `json:"gallery,omitempty"`
	PerSlot     *imageagent.ImageSetSlotReferences  `json:"perSlot,omitempty"`
	ColorImages *imageagent.ColorImageSelection     `json:"colorImages,omitempty"`
	ColorRework *imageagent.ColorImageReworkRequest `json:"colorRework,omitempty"`
	Route       *imageagent.ImageRouteSelection     `json:"route,omitempty"`
	Text        *imageagent.ImageTextSelection      `json:"text,omitempty"`
	Skill       *struct {
		ID      string `json:"skillId"`
		Version uint64 `json:"version"`
		Digest  string `json:"digest"`
	} `json:"skill,omitempty"`
	ExpectedModeRevision    string                                       `json:"expectedModeRevision"`
	Template                *agentconfig.TemplateRef                     `json:"template,omitempty"`
	Target                  imageagent.ImageTargetSelection              `json:"target"`
	SharedOriginalIDs       []string                                     `json:"sharedOriginalIds,omitempty"`
	CarouselOriginalIDs     []string                                     `json:"carouselOriginalIds,omitempty"`
	DetailOriginalIDs       []string                                     `json:"detailOriginalIds,omitempty"`
	SelectedTaskIDs         []string                                     `json:"selectedTaskIds,omitempty"`
	OfficialPlacements      map[string]imageagent.OfficialImagePlacement `json:"officialPlacements,omitempty"`
	EffectiveCatalogVersion string                                       `json:"effectiveCatalogVersion,omitempty"`
	ApplyReceiptID          string                                       `json:"applyReceiptId,omitempty"`
}

// Browser versions use the same canonical decimal representation as Supply.
// Domain and persisted plan values keep their original integer representation.
type fullImageSourceResponse struct {
	imageagent.ImageSourceBinding
	OriginalVersion  string
	EffectiveVersion string
}

func fullImageSource(source imageagent.ImageSourceBinding) fullImageSourceResponse {
	return fullImageSourceResponse{ImageSourceBinding: source, OriginalVersion: strconv.FormatUint(source.OriginalVersion, 10), EffectiveVersion: strconv.FormatUint(source.EffectiveVersion, 10)}
}

func fullImageMemberTemplate(template agentconfig.SetTemplate) agentconfig.SetTemplate {
	// The workbench expects arrays even when a frozen template has an empty group.
	if template.Carousel == nil {
		template.Carousel = []agentconfig.ContentTask{}
	}
	if template.Detail == nil {
		template.Detail = []agentconfig.ContentTask{}
	}
	return template
}

// Catalog order is canonical for its digest, not the product's gallery order.
func imageSetOrderedOriginals(source imageagent.ImageSetPreparation) []imageagent.AuthorizedAsset {
	ordered := source.Catalog.Assets
	if len(source.OriginalPositions) != 0 {
		ordered = slices.Clone(ordered)
		sort.SliceStable(ordered, func(i, j int) bool {
			return source.OriginalPositions[ordered[i].ID] < source.OriginalPositions[ordered[j].ID]
		})
	}
	return ordered
}

func imageSetOriginalDisplay(source imageagent.ImageSourceBinding, original imageagent.AuthorizedAsset) string {
	if original.ManagedProductOriginalDigest() == "" {
		return original.DisplayURL
	}
	query := url.Values{"publicationId": {source.OriginalPublicationID}, "effectiveCatalogVersion": {strconv.FormatUint(source.EffectiveVersion, 10)}}
	if source.ApplyReceiptID != "" {
		query.Set("applyReceiptId", source.ApplyReceiptID)
	}
	base := "/api/workbench/supply-preparations/sources/"
	if source.ContextKind == imageagent.ImageSourceOwnProduct {
		query.Set("originalCatalogVersion", strconv.FormatUint(source.OriginalVersion, 10))
		base = "/api/workbench/collections/items/"
	}
	return base + url.PathEscape(source.OperationID) + "/images/originals/" + url.PathEscape(original.ID) + "?" + query.Encode()
}

type fullImagePlanResponse struct {
	*imageagent.ImageSetPlan
	Source fullImageSourceResponse
}

func fullImageCatalogVersion(raw string) (uint64, error) {
	if raw == "" {
		return 0, nil
	}
	version, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || version == 0 || strconv.FormatUint(version, 10) != raw {
		return 0, imageagent.ErrValidation
	}
	return version, nil
}

type fullImageSelectionBody struct {
	ActionID        string                   `json:"actionId"`
	PlanRevision    int64                    `json:"planRevision"`
	ResultDigest    string                   `json:"resultDigest"`
	ExpectedHead    asset.ImageInventoryHead `json:"expectedHead"`
	Choices         []asset.ImageSetChoice   `json:"choices"`
	SelectionDigest string                   `json:"selectionDigest,omitempty"`
}

type imageSetRouteOwner struct {
	base, param string
	kind        imageagent.ImageSourceContextKind
}

func (m fullImageModule) routeOwners() []imageSetRouteOwner {
	owners := []imageSetRouteOwner{
		{acquisitionImageSetBase, "operation_id", imageagent.ImageSourceAcquisition},
		{listingImageSetBase, "source_id", imageagent.ImageSourceListing},
	}
	if m.ownProduct {
		owners = append(owners, imageSetRouteOwner{ownProductImageSetBase, "item_id", imageagent.ImageSourceOwnProduct})
	}
	return owners
}

func (m fullImageModule) routes() []httproute.Descriptor {
	routes := []httproute.Descriptor{}
	for _, owner := range m.routeOwners() {
		for _, action := range []struct{ method, suffix, name string }{
			{http.MethodGet, "/sources", "sources"}, {http.MethodPost, "/prepare", "prepare"},
			{http.MethodGet, "/originals/:asset_id", "originals"},
			{http.MethodGet, "/model-options", "model-options"},
			{http.MethodGet, "/member-settings", "member-settings"},
			{http.MethodGet, "/member-templates", "member-templates"},
			{http.MethodGet, "/member-default-template", "member-default-template"},
			{http.MethodPost, "/requirements", "requirements"},
			{http.MethodGet, "/runs", "recent"},
			{http.MethodGet, "/by-key/:request_id", "verify-prepare"},
			{http.MethodGet, "/runs/:run_id", "read"}, {http.MethodGet, "/runs/:run_id/inventory", "inventory"},
			{http.MethodGet, "/runs/:run_id/approvals/:approval_id", "approval"},
			{http.MethodPost, "/runs/:run_id/confirm", "confirm"}, {http.MethodPost, "/runs/:run_id/regenerate", "regenerate"},
			{http.MethodPost, "/runs/:run_id/restart", "restart"},
			{http.MethodPost, "/runs/:run_id/preview", "preview"}, {http.MethodPost, "/runs/:run_id/approve", "approve"},
			{http.MethodPost, "/runs/:run_id/cancel", "cancel"}, {http.MethodPost, "/runs/:run_id/recover", "recover"}, {http.MethodPost, "/runs/:run_id/resume", "resume"},
		} {
			owner, action := owner, action
			if action.name == "originals" && owner.kind.SupportsProductDelivery() {
				p := protectedOriginalModule{bind: m.bind}
				if app := m.application; app != nil {
					p.sources, p.restricted = app.readSources, app.restrictedOrganization
					if app.contexts != nil {
						p.managed = app.contexts.Managed
					}
				}
				routes = append(routes, p.route(owner))
				continue
			}
			if (action.name == "originals" || strings.HasPrefix(action.name, "member-")) && !owner.kind.SupportsProductDelivery() {
				continue
			}
			permission := authz.PermissionImageAgentWrite
			if action.method == http.MethodGet || action.name == "requirements" {
				permission = authz.PermissionImageAgentRead
			}
			routes = append(routes, httproute.Descriptor{Method: action.method, Path: owner.base + action.suffix, Module: m.Name(), Permission: permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: 30 * time.Second, Handler: func(c *gin.Context) { m.handle(c, owner.kind, c.Param(owner.param), action.name) }})
		}
	}
	routes = append(routes, m.deliveryRoutes()...)
	return append(routes, m.artworkRoutes()...)
}

func validateFullImageRun(identity authidentity.AuthenticatedIdentity, kind imageagent.ImageSourceContextKind, contextID, runID string, p imageagent.RunProjection) error {
	if p.Plan.Set == nil || p.Run.ID != runID || p.Run.ScopeProtocol != imageagent.OrganizationScopeProtocol || p.Run.TenantID != identity.TenantID || identity.EffectiveOrganizationID != identity.TenantID || p.Run.UserID != identity.UserID || p.Run.MemberID != identity.EffectiveMemberID || p.Run.BusinessTaskID != contextID || p.Plan.Set.Source.ContextKind != kind || p.Plan.Set.Source.OperationID != contextID {
		return imageagent.ErrRunNotFound
	}
	return nil
}

func (m fullImageModule) handle(c *gin.Context, kind imageagent.ImageSourceContextKind, contextID, action string) {
	a := m.application
	identity, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context())
	if !ok || identity.TenantID == "" || identity.TenantID != identity.EffectiveOrganizationID || identity.EffectiveMemberID == "" || identity.UserID == "" {
		writeFullImageError(c, imageagent.ErrIdentityRequired, false)
		return
	}
	if a != nil && a.restrictedOrganization != "" && a.restrictedOrganization != identity.TenantID {
		writeFullImageError(c, imageagent.ErrIdentityRequired, false)
		return
	}
	if a == nil || a.runs() == nil || m.bind == nil {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	if a.executionDisabled && (action == "model-options" || c.Request.Method != http.MethodGet && action != "requirements") {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	if strings.HasPrefix(action, "delivery-") && acquisitionHTTPUUID(contextID) {
		m.handleDelivery(c, kind, contextID, action)
		return
	}
	if !acquisitionHTTPUUID(contextID) || action != "sources" && action != "recent" && !strings.HasPrefix(action, "member-") && c.Request.URL.RawQuery != "" {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	ctx, err := m.bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		writeFullImageError(c, err, false)
		return
	}
	exec := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: identity.TenantID, UserID: identity.UserID, MemberID: identity.EffectiveMemberID, BusinessTaskID: contextID}
	if strings.HasPrefix(action, "member-") {
		a.memberSettings(c, ctx, exec, kind, action)
		return
	}
	if action == "model-options" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		source, e := a.readSources.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{
			ContextKind: kind, ContextID: contextID, Target: imageagent.ImageTargetSelection{Platform: "product"},
			ListManagedOriginals: true, DescribeOriginalSource: true,
		})
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		reader, ok := a.quotes.(imageagent.ImageGenerationOptionsReader)
		if !ok {
			writeFullImageError(c, imageagent.ErrBudgetQuoteUnavailable, false)
			return
		}
		rows, e := reader.ReadImageGenerationOptions(ctx, exec)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		rows = slices.DeleteFunc(slices.Clone(rows), func(o imageagent.ImageGenerationOption) bool {
			return o.Ability == "generation" || o.Ability != "" && (kind != imageagent.ImageSourceListing || !source.OwnProduct)
		})
		if kind != imageagent.ImageSourceListing || !source.OwnProduct {
			filtered := make([]imageagent.ImageGenerationOption, 0, len(rows))
			for _, row := range rows {
				if row.UnitVersion != agentconfig.ProviderImageUsageUnit && (row.Route == nil || !d.IsPlatformProductImageBinding(row.Route.BindingID)) {
					filtered = append(filtered, row)
				}
			}
			rows = filtered
		}
		if len(rows) == 0 {
			writeFullImageError(c, imageagent.ErrBudgetQuoteUnavailable, false)
			return
		}
		c.JSON(http.StatusOK, gin.H{"contextKind": kind, "contextId": contextID, "options": rows})
		return
	}
	if action == "requirements" {
		var body fullImagePrepareBody
		if err = readFullImageJSON(c.Request, &body); err != nil {
			writeFullImageError(c, err, false)
			return
		}
		version, e := fullImageCatalogVersion(body.EffectiveCatalogVersion)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		input := imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: contextID, Target: body.Target, EffectiveCatalogVersion: version, ApplyReceiptID: body.ApplyReceiptID}
		source, e := a.readSources.ReadImageSetSource(ctx, exec, input)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		if body.Target.Platform == "product" {
			c.JSON(http.StatusOK, gin.H{"groups": []gin.H{}, "platform": "product", "site": "", "categoryId": 0, "version": "", "nativeWidth": 1024, "nativeHeight": 1024})
			return
		}
		target, requirements, e := a.rules.ReadImageSetRequirements(ctx, exec, body.Target, source.Source)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		groups := make([]gin.H, 0, len(requirements.Groups))
		for _, group := range requirements.Groups {
			types := make([]gin.H, 0, len(group.Types))
			for _, t := range group.Types {
				types = append(types, gin.H{"type": t.Type, "minimum": t.Minimum, "maximum": t.Maximum, "nativeCompatible": goods.OfficialImageSizeAllowed(group.Group, t.Type, 1024, 1024)})
			}
			groups = append(groups, gin.H{"group": group.Group, "skc": group.SKC, "sku": group.SKU, "types": types})
		}
		c.JSON(http.StatusOK, gin.H{"groups": groups, "platform": target.Platform, "site": target.Site, "categoryId": target.CategoryID, "version": requirements.Version, "nativeWidth": 1024, "nativeHeight": 1024})
		return
	}
	if action == "verify-prepare" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		p, e := a.runs().GetPreparedImageSet(ctx, kind, contextID, c.Param("request_id"))
		if e == nil {
			e = validateFullImageRun(identity, kind, contextID, p.Run.ID, p)
		}
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		source := p.Plan.Set.Source
		_, e = a.readSources.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: contextID, Target: imageagent.ImageTargetSelection{Platform: p.Plan.Set.Target.Platform}, EffectiveCatalogVersion: source.EffectiveVersion, ApplyReceiptID: source.ApplyReceiptID})
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		response, e := a.response(ctx, p, false)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		c.JSON(http.StatusOK, response)
		return
	}
	if action == "recent" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		query := c.Request.URL.Query()
		for key, values := range query {
			if key != "cursor" || len(values) != 1 {
				writeFullImageError(c, imageagent.ErrValidation, false)
				return
			}
		}
		items, next, unavailable, e := a.readRecent(ctx, contextID, query.Get("cursor"), 20)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		visible := make([]fullImageRecentRun, 0, len(items))
		for _, item := range items {
			if item.ContextKind == kind {
				visible = append(visible, item)
			}
		}
		c.JSON(http.StatusOK, gin.H{"items": visible, "nextCursor": next, "unavailableCount": unavailable})
		return
	}
	if action == "sources" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		source, e := readAuthorizedOriginals(c, ctx, exec, kind, a.readSources, false)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		ordered := imageSetOrderedOriginals(source)
		originals := make([]gin.H, 0, len(ordered))
		for _, original := range ordered {
			row := gin.H{"id": original.ID, "displayUrl": imageSetOriginalDisplay(source.Source, original), "width": original.Width, "height": original.Height}
			if position := source.OriginalPositions[original.ID]; position > 0 {
				row["originalPosition"] = position
			}
			if original.ManagedProductOriginalDigest() != "" {
				row["managed"] = true
			}
			originals = append(originals, row)
		}
		evidence := source.Evidence
		if evidence == nil {
			evidence = map[string]string{}
		}
		response := gin.H{"contextKind": kind, "contextId": contextID, "source": fullImageSource(source.Source), "originals": originals, "evidence": evidence, "manualReplacementAvailable": a.manualAvailable}
		if kind == imageagent.ImageSourceOwnProduct && source.OwnProduct && !source.HistoricalSource && a.approvals != nil && a.inventories != nil {
			if gallery := a.selectedProductGallery(ctx, exec, source); len(gallery) > 0 {
				response["selectedGallery"] = gallery
			}
		}
		if !a.executionDisabled && kind == imageagent.ImageSourceListing && source.OwnProduct {
			response["perSlotReferencesAvailable"] = true
		}
		if kind.SupportsProductDelivery() && source.OwnProduct && a.delivery != nil && !source.GeneratedArtwork {
			options := a.deliveryOptions(ctx, exec, source.Source)
			if source.HistoricalSource {
				options["writeEnabled"] = false
				delete(options, "taskStartSupported")
				delete(options, "autonomousSupported")
				delete(options, "singleFillSupported")
				delete(options, "autonomousMaxImages")
			}
			response["delivery"] = options
		}
		if (a.trial != nil || a.platformDefaultEnabled) && len(source.ColorOptions) > 0 {
			response["colorOptions"] = source.ColorOptions
		}
		c.JSON(http.StatusOK, response)
		return
	}
	if action == "prepare" || action == "regenerate" {
		var body fullImagePrepareBody
		if err = readFullImageJSON(c.Request, &body); err != nil {
			writeFullImageError(c, err, false)
			return
		}
		platformDefault := a.platformDefaultEnabled && body.Route != nil && d.IsPlatformProductImageBinding(body.Route.BindingID)
		if (body.ColorImages != nil || body.PerSlot != nil && body.PerSlot.ColorOption != "") && (a.trial == nil && !platformDefault || action != "prepare") {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
		if body.ColorRework != nil && (a.trial == nil && !platformDefault || action != "regenerate") {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
		keys := c.Request.Header.Values("Idempotency-Key")
		if len(keys) != 1 || !acquisitionHTTPUUID(keys[0]) {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
		version, e := fullImageCatalogVersion(body.EffectiveCatalogVersion)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		input := imageagent.PrepareImageSetInput{Route: body.Route, Text: body.Text, ContextKind: kind, RequestID: keys[0], ContextID: contextID, Template: body.Template, Target: body.Target, SharedOriginalIDs: body.SharedOriginalIDs, CarouselOriginalIDs: body.CarouselOriginalIDs, DetailOriginalIDs: body.DetailOriginalIDs, SelectedTaskIDs: body.SelectedTaskIDs, OfficialPlacements: body.OfficialPlacements, EffectiveCatalogVersion: version, ApplyReceiptID: body.ApplyReceiptID}
		if action == "regenerate" {
			p, e := a.runs().Get(ctx, c.Param("run_id"))
			if e == nil {
				e = validateFullImageRun(identity, kind, contextID, c.Param("run_id"), p)
			}
			if e != nil {
				writeFullImageError(c, e, false)
				return
			}
			input.RegenerateFromRunID = p.Run.ID
		}
		input.ExpectedModeRevision = body.ExpectedModeRevision
		input.ColorImages = body.ColorImages
		input.PerSlot = body.PerSlot
		input.Gallery = body.Gallery
		input.ColorRework = body.ColorRework
		prior, readErr := a.runs().GetPreparedImageSet(ctx, kind, contextID, keys[0])
		releaseCapacity := func() {}
		if errors.Is(readErr, imageagent.ErrRunNotFound) {
			if input.Gallery != nil {
				if (action == "regenerate") != (input.Gallery.Redo != nil) || kind != imageagent.ImageSourceListing || a.verifyChatGallery == nil || input.Target.Platform != "product" {
					writeFullImageError(c, imageagent.ErrCommandBlocked, false)
					return
				}
				src, e := a.readSources.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: contextID, Target: input.Target, EffectiveCatalogVersion: version, DescribeOriginalSource: true})
				if e != nil || !src.OwnProduct || src.Source.EffectiveVersion != version || a.verifyChatGallery(ctx, exec, input.Gallery, src.Source) == nil {
					writeFullImageError(c, imageagent.ErrRevisionConflict, false)
					return
				}
			}
			releaseCapacity, err = a.capacity.Acquire(ctx, 1)
			if err != nil {
				writeFullImageError(c, err, false)
				return
			}
		} else if readErr != nil {
			writeFullImageError(c, readErr, false)
			return
		}
		defer releaseCapacity()
		if body.Skill != nil {
			// A frozen preparation is a readback, not a new Skill selection.
			// Its stored publisher/policy determines the original input hash;
			// PrepareImageSet still checks every submitted input and live source.
			if readErr == nil {
				if prior.Plan.Set == nil || prior.Plan.Set.Method == nil {
					writeFullImageError(c, imageagent.ErrRevisionConflict, false)
					return
				}
				ref := prior.Plan.Set.Method.Skill
				if ref.ID != body.Skill.ID || ref.Version != body.Skill.Version || ref.Digest != body.Skill.Digest {
					writeFullImageError(c, imageagent.ErrRevisionConflict, false)
					return
				}
				input.Method = &ref
			} else if errors.Is(readErr, imageagent.ErrRunNotFound) {
				if a.skills == nil {
					writeFullImageError(c, imageagent.ErrCommandBlocked, false)
					return
				}
				// Derive the publisher from storage, never browser owner fields.
				ref, selectionErr := a.skills.ResolveSelectionForTarget(ctx, skillcap.Principal{UserID: identity.UserID, OrganizationID: identity.TenantID, MemberID: identity.EffectiveMemberID, UseOrganization: true}, body.Skill.ID, body.Skill.Version, body.Skill.Digest, skillcap.ImageTarget)
				if selectionErr != nil {
					writeFullImageError(c, selectionErr, false)
					return
				}
				input.Method = &ref
			} else {
				writeFullImageError(c, readErr, false)
				return
			}
		}
		prepared, e := a.service.PrepareImageSet(ctx, input)
		releaseCapacity()
		if e != nil {
			writeFullImageError(c, e, true)
			return
		}
		response, e := a.response(ctx, prepared.Projection, false)
		if e != nil {
			// Preparation has committed. A later read error cannot invalidate
			// that mutation or release its original recovery key.
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "OUTCOME_UNKNOWN"})
			return
		}
		c.JSON(http.StatusCreated, response)
		return
	}
	runID := c.Param("run_id")
	if !acquisitionHTTPUUID(runID) {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	p, err := a.runs().Get(ctx, runID)
	if err == nil {
		err = validateFullImageRun(identity, kind, contextID, runID, p)
	}
	if err != nil {
		writeFullImageError(c, err, false)
		return
	}
	source := p.Plan.Set.Source
	// This is an owner read, never an input download or a provider call.
	readSource := func(p imageagent.RunProjection) (imageagent.ImageSetPreparation, error) {
		source := p.Plan.Set.Source
		live, err := a.readSources.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: contextID, Target: imageagent.ImageTargetSelection{Platform: p.Plan.Set.Target.Platform}, EffectiveCatalogVersion: source.EffectiveVersion, ApplyReceiptID: source.ApplyReceiptID, PerSlot: imageagent.FrozenImageSetSlotReferences(p.Plan)})
		if err != nil {
			return imageagent.ImageSetPreparation{}, err
		}
		liveBinding, bound := live.Source, source
		liveBinding.OwnProduct = bound.OwnProduct && live.OwnProduct
		liveBinding.CatalogHash, bound.CatalogHash = "", ""
		if liveBinding != bound {
			return imageagent.ImageSetPreparation{}, imageagent.ErrRevisionConflict
		}
		return live, nil
	}
	liveSource, err := readSource(p)
	if err != nil {
		writeFullImageError(c, err, false)
		return
	}
	switch action {
	case "approval":
		if !emptyAcquisitionImageBody(c) {
			return
		}
		actionID := c.Param("approval_id")
		if !acquisitionHTTPUUID(actionID) {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
		commit, e := a.approvals.ReadApprovalCommit(ctx, identity.TenantID, actionID)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		if commit.ImageSet == nil || commit.ActionID != actionID || commit.TenantID != identity.TenantID || commit.ProductKey != source.ProductID || commit.TargetPlatform != p.Plan.Set.Target.Platform || commit.SourceSnapshotVersion != source.EffectiveVersion {
			writeFullImageError(c, asset.ErrApprovalConflict, false)
			return
		}
		selected := commit.ImageSet.Source
		if selected.ContextKind != string(kind) || selected.ItemID != contextID || selected.OriginalPublicationID != source.OriginalPublicationID || selected.OriginalSnapshotVersion != source.OriginalVersion || selected.EffectiveCatalogVersion != source.EffectiveVersion || selected.ApplyReceiptID != source.ApplyReceiptID {
			writeFullImageError(c, asset.ErrApprovalConflict, false)
			return
		}
		c.JSON(http.StatusOK, gin.H{"actionId": actionID, "selectionDigest": commit.ImageSet.Digest, "assets": commit.Assets})
		return
	case "read":
		if !emptyAcquisitionImageBody(c) {
			return
		}
		memberScope := collection.Scope{OrganizationID: exec.TenantID, ActorID: exec.UserID, MemberID: exec.MemberID}
		includeMemberTemplate := kind == imageagent.ImageSourceListing && liveSource.OwnProduct &&
			p.Plan.Set.Source.OwnProduct && p.Plan.Set.Target.Platform == "product" &&
			a.memberSettingsAccess != nil && a.memberSettingsAccess(ctx, memberScope) == nil
		response, e := a.response(ctx, p, includeMemberTemplate)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		c.JSON(http.StatusOK, response)
		return
	case "inventory":
		if !emptyAcquisitionImageBody(c) {
			return
		}
		inventory, e := a.inventories.ReadImageSetInventory(ctx, asset.InventoryScope{TenantID: identity.TenantID, ProductKey: source.ProductID, TargetPlatform: p.Plan.Set.Target.Platform, SourceSnapshotVersion: source.EffectiveVersion})
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		var generic *asset.ImageSetInventory
		if p.Plan.Set.Target.Platform != "product" {
			value, e := a.inventories.ReadImageSetInventory(ctx, asset.InventoryScope{TenantID: identity.TenantID, ProductKey: source.ProductID, TargetPlatform: "product", SourceSnapshotVersion: source.EffectiveVersion})
			if e != nil {
				writeFullImageError(c, e, false)
				return
			}
			generic = &value
		}
		c.JSON(http.StatusOK, gin.H{"target": inventory, "generic": generic})
		return
	case "confirm":
		var body struct {
			ActionID     string `json:"actionId"`
			PlanRevision int64  `json:"planRevision"`
			PlanDigest   string `json:"planDigest"`
			QuoteDigest  string `json:"quoteDigest"`
		}
		if err = readFullImageJSON(c.Request, &body); err == nil {
			var verified imageagent.RunProjection
			verified, err = a.service.ConfirmImagePlan(ctx, imageagent.ConfirmImagePlanInput{CheckGallery: func(ctx context.Context, identity imageagent.ExecutionIdentity, g *imageagent.GalleryStage, b imageagent.ImageSourceBinding) bool {
				return a.verifyChatGallery != nil && a.verifyChatGallery(ctx, identity, g, b) != nil
			}, RunID: runID, ActionID: body.ActionID, ExpectedRevision: body.PlanRevision, PlanDigest: body.PlanDigest, QuoteDigest: body.QuoteDigest})
			if errors.Is(err, imageagent.ErrColorImageReworkConfirmed) {
				result := gin.H{"code": "COLOR_IMAGE_REWORK_CONFIRMED"}
				if verified.Run.ID != "" && verified.Run.ID != runID {
					result["runId"] = verified.Run.ID
				}
				c.JSON(http.StatusConflict, result)
				return
			}
		}
	case "preview", "approve":
		var body fullImageSelectionBody
		if err = readFullImageJSON(c.Request, &body); err != nil {
			break
		}
		command, e := a.verifiedImageSelection(ctx, exec, p, liveSource, body, action == "approve")
		if e != nil {
			err = e
			break
		}
		if action == "preview" {
			preview, e := a.selections.Preview(ctx, command)
			if e != nil {
				err = e
				break
			}
			c.JSON(http.StatusOK, preview)
			return
		}
		if p.Run.Status == imageagent.RunStatusCompleted {
			err = a.verifyCompletedImageSetApproval(ctx, p, command)
			break
		}
		preview, errPreview := a.selections.Preview(ctx, command)
		if errPreview != nil {
			err = errPreview
		} else if preview.Digest != body.SelectionDigest {
			err = imageagent.ErrRevisionConflict
			break
		} else {
			err = a.service.ApproveImageSet(ctx, runID, body.PlanRevision, body.ResultDigest, body.ActionID, command)
		}
		if approvalMayHaveCompleted(err) || errors.Is(err, asset.ErrApprovalConflict) {
			// Another caller may have completed the run while we previewed
			// or sent the update. Never issue a second workflow command.
			current, readErr := a.runs().Get(ctx, runID)
			if readErr == nil {
				readErr = validateFullImageRun(identity, kind, contextID, runID, current)
			}
			if readErr != nil {
				err = readErr
				break
			}
			if current.Run.Status != imageagent.RunStatusCompleted || !reflect.DeepEqual(current.Plan.Set, p.Plan.Set) {
				break
			}
			if liveSource, err = readSource(current); err != nil {
				break
			}
			fresh, e := a.verifiedImageSelection(ctx, exec, current, liveSource, body, true)
			if e != nil {
				err = e
				break
			}
			if asset.ImageSetRequestDigest(fresh) != asset.ImageSetRequestDigest(command) {
				err = imageagent.ErrRevisionConflict
				break
			}
			err = a.verifyCompletedImageSetApproval(ctx, current, fresh)
		}
	case "restart":
		var body struct {
			PlanRevision int64  `json:"planRevision"`
			PlanDigest   string `json:"planDigest"`
			QuoteDigest  string `json:"quoteDigest"`
		}
		if err = readFullImageJSON(c.Request, &body); err != nil {
			break
		}
		digest, e := imageagent.ImageSetPlanDigest(p.Plan)
		if e != nil || body.PlanRevision != p.Plan.Revision || body.PlanDigest != digest || body.QuoteDigest != p.Plan.Set.QuoteDigest {
			err = imageagent.ErrRevisionConflict
			break
		}
		err = a.service.RestartFailed(ctx, runID)
	case "cancel":
		var body struct {
			ActionID     string `json:"actionId"`
			PlanRevision int64  `json:"planRevision"`
		}
		if err = readFullImageJSON(c.Request, &body); err == nil {
			err = a.service.Cancel(ctx, runID, body.PlanRevision, body.ActionID)
		}
	case "recover":
		var body struct {
			ActionID     string `json:"actionId"`
			PlanRevision int64  `json:"planRevision"`
			SlotID       string `json:"slotId"`
			Attempt      int    `json:"attempt"`
		}
		if err = readFullImageJSON(c.Request, &body); err == nil {
			err = a.service.RecoverEffect(ctx, runID, body.SlotID, body.Attempt, body.PlanRevision, body.ActionID)
		}
	case "resume":
		var body struct {
			ActionID string `json:"actionId"`
		}
		if err = readFullImageJSON(c.Request, &body); err == nil {
			_, err = a.service.Resume(ctx, runID, body.ActionID)
		}
	default:
		err = imageagent.ErrValidation
	}
	if err != nil {
		writeFullImageError(c, err, action != "preview")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"runId": runID, "status": "accepted"})
}

func (a *fullImageApplication) readRecent(ctx context.Context, contextID, cursor string, size int) ([]fullImageRecentRun, string, int, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || a == nil || a.recent == nil {
		return nil, "", 0, imageagent.ErrIdentityRequired
	}
	if size < 1 || size > 40 {
		return nil, "", 0, imageagent.ErrValidation
	}
	exec := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: id.TenantID, UserID: id.UserID, MemberID: id.EffectiveMemberID, BusinessTaskID: contextID}
	items, next, unavailable, err := a.recent.ListImageSets(ctx, exec, contextID, cursor, size)
	if err != nil {
		return nil, "", 0, err
	}
	if unavailable < 0 || len(items)+unavailable > size {
		return nil, "", 0, imageagent.ErrValidation
	}
	inputs := make([]imageagent.PrepareImageSetInput, len(items))
	projections := make([]imageagent.RunProjection, len(items))
	for index, item := range items {
		p, e := a.runs().Get(ctx, item.RunID)
		if e != nil {
			return nil, "", 0, e
		}
		if e = validateFullImageRun(id, item.ContextKind, item.ContextID, item.RunID, p); e != nil {
			return nil, "", 0, e
		}
		source := p.Plan.Set.Source
		inputs[index] = imageagent.PrepareImageSetInput{ContextKind: item.ContextKind, ContextID: item.ContextID, EffectiveCatalogVersion: source.EffectiveVersion, ApplyReceiptID: source.ApplyReceiptID, Target: imageagent.ImageTargetSelection{Platform: p.Plan.Set.Target.Platform}}
		items[index].Status = p.Run.Status
		projections[index] = p
	}
	// Each bounded page item still gets its own live source/permission check.
	// Validate every stored scope first, and preserve pagination order below.
	group, liveContext := errgroup.WithContext(ctx)
	group.SetLimit(40)
	visible := make([]bool, len(items))
	for index := range items {
		group.Go(func() error {
			if err := liveContext.Err(); err != nil {
				return err
			}
			itemIdentity := exec
			itemIdentity.BusinessTaskID = items[index].ContextID
			_, err := a.readSources.ReadImageSetSource(liveContext, itemIdentity, inputs[index])
			if liveContext.Err() != nil {
				return liveContext.Err()
			}
			visible[index] = err == nil
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, "", 0, err
	}
	if err := ctx.Err(); err != nil {
		return nil, "", 0, err
	}
	result := make([]fullImageRecentRun, 0, len(items))
	for index, item := range items {
		if visible[index] {
			release, err := a.releaseSummary(ctx, projections[index])
			if err != nil {
				return nil, "", 0, err
			}
			var paid *fullImageOutputRecoverySummary
			if release == nil {
				paid, err = a.outputRecoverySummary(ctx, projections[index])
				if err != nil {
					return nil, "", 0, err
				}
			}
			result = append(result, fullImageRecentRun{ImageSetRunSummary: item, ReleaseSummary: release, OutputRecoverySummary: paid})
		}
	}
	return result, next, unavailable, nil
}

func (a *fullImageApplication) verifiedImageSelection(ctx context.Context, exec imageagent.ExecutionIdentity, p imageagent.RunProjection, live imageagent.ImageSetPreparation, body fullImageSelectionBody, approve bool) (asset.ImageSetCommand, error) {
	refs := imageagent.FrozenImageSetSlotReferences(p.Plan)
	if groups := p.Plan.Set.ColorImages; refs != nil && !refs.MatchesColors(live.ColorOptions) || refs == nil && groups != nil && !groups.Matches(live.ColorOptions) {
		return asset.ImageSetCommand{}, imageagent.ErrRevisionConflict
	}
	command, err := fullImageSelection(p, body)
	g := p.Plan.Set.Gallery
	if err != nil || g == nil {
		return command, err
	}
	// Binding a saved original replaces a source choice with its media proof.
	// Keep the request intact for a fresh check if the workflow closes.
	command.Choices = slices.Clone(command.Choices)
	replay := approve && p.Run.Status == imageagent.RunStatusCompleted
	if a.verifyChatGallery == nil || (!replay && p.Run.Status != imageagent.RunStatusAwaitingFinalApproval) || p.PendingCommand != nil ||
		!a.verifyChatGallery(ctx, exec, g, p.Plan.Set.Source).bindSelection(exec.TenantID, g, &command) || !imageagent.GalleryStageHasCompleteResults(p) {
		return asset.ImageSetCommand{}, imageagent.ErrRevisionConflict
	}
	if g.Preview != nil {
		first, e := a.runs().Get(ctx, g.Preview.RunID)
		if e != nil || !imageagent.CompleteGalleryStage(first) || !imageagent.GalleryFirstMatches(p, first) {
			return asset.ImageSetCommand{}, imageagent.ErrRevisionConflict
		}
	}
	return command, nil
}

// A selection preview alone can be computed without a committed approval.
// Only a closed run and the exact immutable Asset receipt authorize replay.
func (a *fullImageApplication) verifyCompletedImageSetApproval(ctx context.Context, p imageagent.RunProjection, command asset.ImageSetCommand) error {
	if !completedApprovalProjection(p) || a.approvals == nil {
		return imageagent.ErrCommandBlocked
	}
	if err := imageagent.ValidateImageSetSelectionIntent(p.Run.ID, p.Plan, p.ResultDigest, command.ActionID, &command); err != nil {
		return err
	}
	commit, err := a.approvals.ReadApprovalCommit(ctx, p.Run.TenantID, command.ActionID)
	if err != nil {
		return err
	}
	if asset.ValidateApprovalCommit(commit) != nil || commit.TenantID != p.Run.TenantID || commit.ProductKey != p.Plan.Set.Source.ProductID || commit.ActionID != command.ActionID ||
		commit.TargetPlatform != p.Plan.Set.Target.Platform || commit.SourceSnapshotVersion != p.Plan.Set.Source.EffectiveVersion ||
		commit.ImageSet == nil || commit.ImageSet.Source != command.Source || !reflect.DeepEqual(commit.ImageSet.Target, command.Target) ||
		commit.ImageSet.ExpectedHead != command.ExpectedHead || commit.ImageSet.Digest != command.SelectionDigest ||
		commit.ImageSet.RequestDigest != asset.ImageSetRequestDigest(command) {
		return asset.ErrApprovalConflict
	}
	// The selection owner rechecks live source authorization before returning
	// that receipt. The current inventory head is not proof of this approval.
	preview, err := a.selections.Preview(ctx, command)
	if err != nil {
		return err
	}
	if preview.Digest != command.SelectionDigest {
		return asset.ErrApprovalConflict
	}
	return nil
}

func fullImageSelection(p imageagent.RunProjection, body fullImageSelectionBody) (asset.ImageSetCommand, error) {
	if p.Plan.Set == nil || p.Plan.Revision != body.PlanRevision || p.ResultDigest == "" || p.ResultDigest != body.ResultDigest || !acquisitionHTTPUUID(body.ActionID) || len(body.Choices) < 1 || len(body.Choices) > 40 {
		return asset.ImageSetCommand{}, imageagent.ErrCommandBlocked
	}
	source, target := p.Plan.Set.Source, p.Plan.Set.Target
	command := asset.ImageSetCommand{ApprovingResult: asset.ImageSetResultBinding{RunID: p.Run.ID, PlanRevision: p.Plan.Revision, ResultDigest: p.ResultDigest}, ActionID: body.ActionID, Source: asset.SourceSelectionRequest{ContextKind: string(source.ContextKind), ItemID: source.OperationID, OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalVersion, EffectiveCatalogVersion: source.EffectiveVersion, ApplyReceiptID: source.ApplyReceiptID, TargetPlatform: target.Platform}, ExpectedHead: body.ExpectedHead, Choices: body.Choices, SelectionDigest: body.SelectionDigest}
	if rework := p.Plan.Set.ColorImageRework(); rework != nil {
		command.ReplacedColorAssetID = rework.ReplacedAssetID
	}
	if !imageagent.ValidColorImageChoices(p.Run.ID, p.Plan, command) {
		return asset.ImageSetCommand{}, imageagent.ErrCommandBlocked
	}
	if target.Platform != "product" {
		command.Target = &asset.ImageSetTarget{RecordID: target.RecordID, StoreID: target.StoreID, Site: target.Site, ApplicationID: target.ApplicationID, ApplicationMode: target.ApplicationMode, CategoryID: target.CategoryID, ProductTypeID: target.ProductTypeID, AttributesDigest: target.AttributesDigest, VariantsDigest: target.VariantsDigest}
	}
	return command, nil
}

func (a *fullImageApplication) response(ctx context.Context, p imageagent.RunProjection, includeMemberTemplate bool) (gin.H, error) {
	prepared, err := imageagent.PreparedImageSetFromProjection(p)
	if err != nil {
		return nil, err
	}
	if a.configuration == nil {
		return nil, imageagent.ErrCommandBlocked
	}
	snapshot, err := a.configuration.LoadImageConfiguration(ctx, agent.Scope{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID}, p.Plan.Set.Configuration)
	if err != nil {
		return nil, err
	}
	template, err := imageSetTemplateReference(p, snapshot)
	if err != nil {
		return nil, err
	}
	slots := make([]gin.H, 0, len(p.Plan.Slots))
	settled := int64(0)
	var providerImageCount int64
	for _, definition := range p.Plan.Slots {
		slot := imageagent.SlotProjection{Slot: definition}
		for _, current := range p.Slots {
			if current.Slot.ID == definition.ID {
				slot = current
				break
			}
		}
		candidates := make([]gin.H, 0, len(slot.Candidates))
		for index, candidate := range slot.Candidates {
			url, e := acquisitionImagePublishedURL(p, slot.Slot, slot.Attempt, candidate, index, a.publicURLs, a.trial)
			if e != nil {
				return nil, e
			}
			candidates = append(candidates, gin.H{"assetId": candidate.AssetID, "url": url, "width": candidate.Width, "height": candidate.Height})
		}
		if slot.Closure != nil {
			settled += slot.Closure.Points
		}
		var providerAccepted bool
		var usage gin.H
		if definition.Recipe != nil && definition.Recipe.Quote.UsesOwnedFlare() {
			var err error
			usage, err = a.ownedFlareObservation(ctx, p, definition, slot)
			if err != nil {
				return nil, err
			}
			if usage["imageReturned"] == true {
				providerImageCount++
			}
		} else if definition.Recipe != nil && definition.Recipe.Quote.UsesProviderUsage() {
			count, accepted, err := a.providerUsageSlotObservation(ctx, p, definition, slot)
			if err != nil {
				return nil, err
			}
			providerImageCount += count
			providerAccepted = accepted
		}
		referencePriceVersion := ""
		if definition.Recipe != nil {
			referencePriceVersion = definition.Recipe.Quote.Billing.OfficialTariff.ReferencePriceVersion()
		}
		var recipe any = definition.Recipe
		if definition.Recipe != nil && definition.Recipe.Quote.UsesProviderUsage() {
			declared := *definition.Recipe
			recipe = struct {
				imageagent.ImageSlotRecipe
				Quote gin.H
			}{declared, gin.H{"Provider": declared.Quote.Provider, "Model": declared.Quote.Model, "Quality": declared.Quote.Quality,
				"Resolution": declared.Quote.Resolution, "Points": "0", "BillingMode": "usage_only", "ConfigurationVersion": declared.Quote.ConfigurationVersion}}
		}
		slotResponse := gin.H{"referencePriceVersion": referencePriceVersion, "slotId": definition.ID, "status": slot.Slot.Status, "attempt": slot.Attempt, "errorCode": slot.ErrorCode, "recipe": recipe, "candidates": candidates, "closure": slot.Closure}
		if usage != nil {
			slotResponse["openAIUsage"] = usage
		}
		if providerAccepted {
			slotResponse["providerAccepted"] = true
		}
		slots = append(slots, slotResponse)
	}
	closed := false
	if p.Run.ImageAdmission != nil && p.PendingCommand == nil && imageagent.ImageSetClosedRunStatus(p.Run.Status) {
		_, e := imageagent.ImageSetClosedEffectsDigest(p.Plan, p.Slots, p.RecoverableEffects)
		closed = e == nil
	}
	originals := make([]gin.H, 0, len(p.AssetCatalog.Assets))
	for _, original := range p.AssetCatalog.Assets {
		originals = append(originals, gin.H{"ID": original.ID, "DisplayURL": imageSetOriginalDisplay(p.Plan.Set.Source, original), "Width": original.Width, "Height": original.Height})
	}
	response := gin.H{"runId": p.Run.ID, "status": p.Run.Status, "planRevision": p.Plan.Revision, "planDigest": prepared.PlanDigest, "quoteDigest": prepared.QuoteDigest, "images": prepared.Images, "unitVersion": "ai-micropoint-v1", "points": strconv.FormatInt(prepared.Points, 10), "settledPoints": strconv.FormatInt(settled, 10), "plan": fullImagePlanResponse{ImageSetPlan: p.Plan.Set, Source: fullImageSource(p.Plan.Set.Source)}, "slots": slots, "resultDigest": p.ResultDigest, "originals": originals, "recoverableEffects": p.RecoverableEffects, "pendingCommand": p.PendingCommand, "approvalAvailable": p.Run.Status == imageagent.RunStatusAwaitingFinalApproval && p.ResultDigest != "" && closed, "regenerationAvailable": closed && p.Plan.Set.ColorImages == nil && snapshot.Derived == nil, "block": p.Run.Block}
	platformDefault := a.platformDefaultEnabled && p.Plan.Set.Route != nil && d.IsPlatformProductImageBinding(p.Plan.Set.Route.BindingID)
	response["colorReworkAvailable"] = snapshot.Derived == nil && (a.trial != nil || platformDefault) && closed && imageagent.ColorImageReworkParent(p)
	if imageagent.ImageSetUsesProviderUsage(p.Plan) {
		response["unitVersion"] = agentconfig.ProviderImageUsageUnit
		if providerImageCount > 0 {
			response["providerImageCount"] = providerImageCount
		}
	}
	candidateDigest, candidateErr := imageagent.ImageSetCandidateResultDigest(p)
	response["candidateSelectionAvailable"] = candidateErr == nil
	if candidateErr == nil {
		response["resultDigest"] = candidateDigest
		if g := p.Plan.Set.Gallery; g != nil && g.Redo == nil {
			keys := map[string]imageagent.GalleryAlternative{}
			for _, slot := range p.Slots {
				keys[slot.Slot.ID] = g.Alternative(slot.Slot.ID)
			}
			response["galleryAlternatives"] = keys
		}
	}
	response["confirmationActionId"], response["generationAdmitted"] = "", p.Run.ImageAdmission != nil
	if snapshot.Derived == nil {
		response["template"] = template
	}
	if includeMemberTemplate && snapshot.TargetPlatform == "product" && snapshot.Derived == nil {
		response["memberTemplate"] = fullImageMemberTemplate(snapshot.Parameters)
	}
	response["executionModeAvailable"], response["generationAllowed"], response["modeUnavailableReason"] = false, false, "EXECUTION_MODE_NOT_FROZEN"
	modeIdentity := agent.ExecutionIdentity{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID, MemberID: p.Run.MemberID}
	if p.Plan.Set.ModeSnapshotRef.Valid() && snapshot.ModeSnapshotRef == p.Plan.Set.ModeSnapshotRef {
		mode, modeErr := a.configuration.LoadModeSnapshot(ctx, modeIdentity, p.Plan.Set.ModeSnapshotRef)
		if modeErr == nil {
			response["executionModeAvailable"], response["executionMode"], response["modeRevision"], response["modeSnapshotRef"], response["modeUnavailableReason"] = true, mode.Mode, mode.Revision, mode.Ref(), ""
			_, currentErr := a.configuration.CheckImageExecutionMode(ctx, modeIdentity, p.Plan.Set.Configuration, p.Plan.Set.ModeSnapshotRef)
			response["generationAllowed"] = currentErr == nil && mode.Mode != agent.ModeReadOnly
			if currentErr != nil {
				response["modeUnavailableReason"] = "EXECUTION_MODE_CHANGED"
			}
			if mode.Mode == agent.ModeFullAccess && !p.Plan.Set.Source.OwnProduct && p.ResultDigest != "" && a.approvals != nil {
				if commit, err := a.approvals.ReadApprovalCommit(ctx, p.Run.TenantID, imagePolicyActionID(p, mode.Ref())); err == nil && commit.ImageSet != nil && commit.ImageSet.PolicyAdoption != nil {
					proof := imagePolicyProvenance(mode, p)
					if asset.ValidateApprovalCommit(commit) != nil || !reflect.DeepEqual(commit.ImageSet.PolicyAdoption, &proof) {
						return nil, imageagent.ErrRevisionConflict
					}
					response["policyAdoption"] = commit.ImageSet.PolicyAdoption
				}
			}
		} else {
			response["modeUnavailableReason"] = "EXECUTION_MODE_UNAVAILABLE"
		}
	}
	if a.executionDisabled {
		response["generationAllowed"], response["modeUnavailableReason"] = false, "EXECUTION_DISABLED"
	}
	if response["generationAllowed"] != true {
		response["approvalAvailable"], response["regenerationAvailable"], response["candidateSelectionAvailable"] = false, false, false
		response["colorReworkAvailable"] = false
	}
	if p.Run.ImageAdmission != nil {
		response["confirmationActionId"] = p.Run.ImageAdmission.Command.ConfirmActionID
	}
	if imageagent.ImageSetUsesProviderUsage(p.Plan) {
		return response, nil
	}
	release, err := a.releaseSummary(ctx, p)
	if err != nil {
		return nil, err
	}
	if release != nil {
		response["releaseSummary"] = release
		return response, nil
	}
	paid, err := a.outputRecoverySummary(ctx, p)
	if err != nil {
		return nil, err
	}
	if paid != nil {
		if settled < 0 || paid.SettledPoints > p.Plan.Set.MaxPoints-settled {
			return nil, imageagent.ErrRevisionConflict
		}
		response["outputRecoverySummary"] = paid
		response["settledPoints"] = strconv.FormatInt(settled+paid.SettledPoints, 10)
	}
	return response, nil
}

func (a *fullImageApplication) providerUsageSlotObservation(ctx context.Context, p imageagent.RunProjection, definition imageagent.Slot, slot imageagent.SlotProjection) (int64, bool, error) {
	if slot.Closure != nil {
		if slot.Closure.Kind == "provider_usage" {
			return 1, false, nil
		}
		return 0, false, nil
	}
	showAccepted := p.Run.Status == imageagent.RunStatusExecuting && definition.Recipe != nil &&
		definition.Recipe.Quote.Provider == "grsai" &&
		(slot.Slot.Status == imageagent.SlotStatusPending || slot.Slot.Status == imageagent.SlotStatusExecuting)
	attempt := slot.Attempt
	// The first pending attempt is not written to the projection before the child runs.
	if showAccepted && attempt == 0 {
		attempt = 1
	}
	if attempt < 1 || a.generationFacts == nil {
		return 0, false, nil
	}
	fact, err := a.readSlotUsage(ctx, p, definition, attempt)
	if err != nil {
		return 0, false, err
	}
	accepted := showAccepted && fact.ProviderTask.ID != "" &&
		(fact.State == imageagent.GenerationDispatchStarted || fact.State == imageagent.GenerationUnknown)
	return fact.Success.ProviderImageCount, accepted, nil
}

func imageSetTemplateReference(p imageagent.RunProjection, snapshot agentconfig.ImageConfigurationSnapshot) (agentconfig.TemplateRef, error) {
	if p.Plan.Set == nil || snapshot.Ref() != p.Plan.Set.Configuration || snapshot.Scope.OrganizationID != p.Run.TenantID || snapshot.Scope.ActorID != p.Run.UserID || snapshot.MemberID != p.Run.MemberID || snapshot.RunID != p.Run.ID || snapshot.ContextID != p.Run.BusinessTaskID {
		return agentconfig.TemplateRef{}, imageagent.ErrCommandBlocked
	}
	if snapshot.Derived != nil {
		if p.Plan.Set.Autonomous == nil || !snapshot.Derived.Valid() ||
			snapshot.Derived.PlanDigest != p.Plan.Set.Autonomous.PlanOutputDigest ||
			snapshot.ParametersDigest != p.Plan.Set.ParametersDigest {
			return agentconfig.TemplateRef{}, imageagent.ErrCommandBlocked
		}
	} else if !agentconfig.UUID(snapshot.Template.TemplateID) {
		return agentconfig.TemplateRef{}, imageagent.ErrCommandBlocked
	}
	return snapshot.Template, nil
}

func readFullImageJSON(request *http.Request, target any) error {
	media, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") || request.Body == nil || request.Header.Get("Content-Encoding") != "" {
		return imageagent.ErrValidation
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, (128<<10)+1))
	if err != nil || len(raw) == 0 || len(raw) > 128<<10 || !utf8.Valid(raw) {
		return imageagent.ErrValidation
	}
	strict, err := sigjson.UnmarshalStrict(raw, target, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if err != nil || len(strict) > 0 {
		return imageagent.ErrValidation
	}
	return nil
}

func writeFullImageError(c *gin.Context, err error, mutation bool) {
	switch {
	case errors.Is(err, imageagent.ErrImageConfigurationBusy):
		c.Header("Retry-After", "1")
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "IMAGE_UNAVAILABLE"})
	case errors.Is(err, skillcap.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN"})
	case errors.Is(err, skillcap.ErrInvalid), errors.Is(err, skillcap.ErrUnsupported):
		c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_IMAGE_REQUEST"})
	case errors.Is(err, skillcap.ErrNotEnabled), errors.Is(err, skillcap.ErrNotFound), errors.Is(err, skillcap.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_METHOD_UNAVAILABLE"})
	case errors.Is(err, skillcap.ErrUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "IMAGE_UNAVAILABLE"})
	case errors.Is(err, review.ErrForbidden), errors.Is(err, collection.ErrForbidden), errors.Is(err, record.ErrForbidden), errors.Is(err, asset.ErrSourceApprovalForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN"})
	case errors.Is(err, review.ErrNotFound), errors.Is(err, review.ErrConflict), errors.Is(err, agent.ErrManualReviewRequired):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_TEXT_REVIEW_CHANGED"})
	case errors.Is(err, collection.ErrInvalid), errors.Is(err, record.ErrInvalid), errors.Is(err, record.ErrTooLarge):
		c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_IMAGE_REQUEST"})
	case errors.Is(err, collection.ErrNotFound), errors.Is(err, record.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"code": "IMAGE_NOT_FOUND"})
	case errors.Is(err, collection.ErrConflict), errors.Is(err, record.ErrConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_CONFLICT"})
	case errors.Is(err, record.ErrNotReady):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_BLOCKED"})
	case errors.Is(err, imageagent.ErrBudgetQuoteUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "IMAGE_UNAVAILABLE"})
	case errors.Is(err, imageagent.ErrImageRouteChanged), errors.Is(err, imageagent.ErrReferenceImageBindingStopped):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_ROUTE_CHANGED"})
	case errors.Is(err, asset.ErrInvalidApproval), errors.Is(err, asset.ErrInvalidInventoryScope):
		c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_IMAGE_SELECTION"})
	case errors.Is(err, asset.ErrApprovalConflict):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_SELECTION_CHANGED"})
	case errors.Is(err, asset.ErrApprovedAssetsNotReady):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_ASSETS_NOT_READY"})
	case errors.Is(err, agentconfig.ErrNotEnabled):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_AGENT_DISABLED"})
	case errors.Is(err, agentconfig.ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"code": "INVALID_IMAGE_REQUEST"})
	case errors.Is(err, agentconfig.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"code": "FORBIDDEN"})
	case errors.Is(err, agentconfig.ErrChanged), errors.Is(err, agentconfig.ErrConflict), errors.Is(err, agentconfig.ErrArchived):
		c.JSON(http.StatusConflict, gin.H{"code": "IMAGE_CONFIGURATION_CHANGED"})
	default:
		if mutation {
			writeAcquisitionImageMutationError(c, err)
		} else {
			writeAcquisitionImageError(c, err)
		}
	}
}

func (a *fullImageApplication) readSlotUsage(ctx context.Context, p imageagent.RunProjection, definition imageagent.Slot, attempt int) (imageagent.GenerationFact, error) {
	id := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.ScopeForRun(p.Run), PlanRevision: p.Plan.Revision, SlotID: definition.ID, Attempt: attempt}
	fact, err := a.generationFacts.ReadGenerationFact(ctx, id)
	if errors.Is(err, imageagent.ErrRunNotFound) {
		return imageagent.GenerationFact{}, nil
	}
	if err != nil {
		return imageagent.GenerationFact{}, err
	}
	if fact.Validate() != nil || fact.Intent.Identity != id || fact.Intent.MemberID != p.Run.MemberID ||
		fact.Intent.CatalogHash != p.AssetCatalog.Manifest.Hash || !definition.Recipe.Quote.MatchesGenerationIntent(fact.Intent) ||
		fact.Intent.SourceDigest != imageagent.ImageSourceBundleDigest(definition.Recipe.References) {
		return imageagent.GenerationFact{}, imageagent.ErrRevisionConflict
	}
	return fact, nil
}

func (a *fullImageApplication) ownedFlareObservation(ctx context.Context, p imageagent.RunProjection, definition imageagent.Slot, slot imageagent.SlotProjection) (gin.H, error) {
	attempt := slot.Attempt
	if attempt == 0 && p.Run.Status == imageagent.RunStatusExecuting {
		attempt = 1
	}
	if attempt < 1 || a.generationFacts == nil {
		return nil, nil
	}
	fact, err := a.readSlotUsage(ctx, p, definition, attempt)
	if err != nil {
		return nil, err
	}
	if slot.Closure != nil && slot.Closure.Kind == "provider_usage" && (slot.Closure.ProviderUsageProofDigest != fact.TerminalProofDigest() || !fact.HasSuccessProof()) {
		return nil, imageagent.ErrRevisionConflict
	}
	switch fact.State {
	case imageagent.GenerationDispatchStarted, imageagent.GenerationUnknown:
		return gin.H{"known": false}, nil
	case imageagent.GenerationSucceeded:
		s := fact.Success
		out := gin.H{"known": true, "imageReturned": s.ProviderImageCount == 1, "input": s.InputTokens, "output": s.OutputTokens, "total": s.TotalTokens}
		if s.RequestID != "" {
			out["requestId"] = s.RequestID
		}
		return out, nil
	}
	return nil, nil
}
