package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type PlatformModelChannels struct {
	Service                           *qualified.PlatformChannels
	MaintainerOrganization, ProjectID string
}

func (p *PlatformModelChannels) allows(id authidentity.AuthenticatedIdentity) bool {
	if p == nil || p.MaintainerOrganization == "" || p.ProjectID == "" ||
		id.EffectiveOrganizationID != p.MaintainerOrganization || id.HomeOrganizationID != p.MaintainerOrganization ||
		!slices.Contains(id.Roles, "platform_admin") {
		return false
	}
	return slices.ContainsFunc(id.OrganizationGrants, func(g authidentity.OrganizationGrant) bool {
		return g.OrganizationID == p.MaintainerOrganization && g.ProjectID == p.ProjectID &&
			g.AuthorizationID != "" && g.AuthorizationID == id.EffectiveMemberID && slices.Contains(g.Roles, "platform_admin")
	})
}

func (m modelRoutePricingModule) selectionRoutes() []httproute.Descriptor {
	specs := []struct {
		method, path, action string
		platform             bool
	}{
		{"GET", "/enterprise/model-purposes", "model-purpose-list", false},
		{"GET", "/enterprise/model-purposes/options/:purpose", "model-purpose-options", false},
		{"POST", "/enterprise/model-purposes/select", "model-purpose-select", false},
		{"GET", "/enterprise/model-purposes/receipts/:key", "model-purpose-receipt", false},
		{"GET", "/enterprise/image-purpose-choices", "image-purpose-list", false},
		{"POST", "/enterprise/image-purpose-choices/select", "image-purpose-select", false},
		{"GET", "/enterprise/image-purpose-choices/receipts/:key", "image-purpose-receipt", false},
		{"GET", "/enterprise/registered-chat", "registered-chat-list", false},
		{"POST", "/enterprise/registered-chat/select", "registered-chat-select", false},
		{"GET", "/enterprise/registered-chat/receipts/:key", "registered-chat-receipt", false},
		{"GET", "/enterprise/text-choice", "list", false},
		{"POST", "/enterprise/text-choice/select", "select", false},
		{"GET", "/enterprise/text-choice/receipts/:key", "receipt", false},
		{"GET", "/platform-channels", "list", true},
		{"GET", "/platform-channels/:id/model-settings-draft", "settings-draft-read", true},
		{"POST", "/platform-channels/:id/model-settings-draft/save", "settings-draft-save", true},
		{"GET", "/platform-channels/:id/model-settings-draft/receipts/:key", "settings-draft-receipt", true},
		{"GET", "/platform-acquisition-title", "acquisition-title-approval", true},
		{"POST", "/platform-acquisition-title/publish", "acquisition-title-approval-publish", true},
		{"GET", "/platform-acquisition-title/receipts/:key", "acquisition-title-approval-receipt", true},
		{"GET", "/platform-store-route-choice", "store-route-choice-approval", true},
		{"POST", "/platform-store-route-choice/publish", "store-route-choice-approval-publish", true},
		{"GET", "/platform-store-route-choice/receipts/:key", "store-route-choice-approval-receipt", true},
		{"POST", "/platform-channels/create", "create", true},
		{"GET", "/platform-channels/create/receipts/:key", "create-receipt", true},
		{"POST", "/platform-channels/:id/publish", "publication", true},
		{"GET", "/platform-channels/:id/receipts/:key", "publication-receipt", true},
		{"GET", "/platform-channels/:id/model-draft-receipts/:key", "model-draft-receipt", true},
		{"GET", "/platform-channels/:id/bailian-chat-draft-receipts/:key", "bailian-chat-draft-receipt", true},
		{"GET", "/platform-channels/:id/registered-text-receipts/:key", "registered-text-receipt", true},
		{"POST", "/platform-channels/:id/name", "account-name", true},
		{"GET", "/platform-channels/:id/name/receipts/:key", "account-name-receipt", true},
		{"POST", "/platform-channels/:id/credentials", "credentials", true},
		{"GET", "/platform-channels/:id/credentials/receipts/:key", "credential-receipt", true},
		{"POST", "/platform-channels/:id/text-directory", "text-directory", true},
		{"GET", "/platform-channels/:id/abilities", "abilities", true},
		{"POST", "/platform-channels/:id/abilities/publish", "abilities-publish", true},
		{"GET", "/platform-channels/:id/text-test", "text-test-read", true},
		{"POST", "/platform-channels/:id/recover-text-price", "recover-text-price", true},
		{"POST", "/platform-channels/:id/text-test", "text-test-start", true},
		{"GET", "/platform-channels/:id/openai-fixed-mini-diagnostic", "openai-fixed-mini-diagnostic-read", true},
		{"POST", "/platform-channels/:id/openai-fixed-mini-diagnostic", "openai-fixed-mini-diagnostic-start", true},
		{"GET", "/platform-channels/:id/openai-responses-precheck", "openai-responses-precheck", true},
		{"GET", "/platform-channels/:id/openai-text-probe", "openai-text-probe-read", true},
		{"GET", "/platform-channels/:id/openai-text-probe/receipts/:key", "openai-responses-original-receipt", true},
		{"GET", "/platform-channels/:id/openai-plain-chat-verification", "openai-plain-chat-verification-read", true},
		{"POST", "/platform-channels/:id/openai-plain-chat-verification", "openai-plain-chat-verification-start", true},
		{"GET", "/platform-channels/:id/bailian-plain-chat-verification", "bailian-plain-chat-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-plain-chat-verification", "bailian-plain-chat-verification-start", true},
		{"POST", "/platform-channels/:id/openai-text-probe", "openai-text-probe-start", true},
		{"GET", "/platform-channels/:id/bailian-verification", "bailian-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-verification", "bailian-verification-start", true},
		{"GET", "/platform-channels/:id/bailian-short-task-verification", "bailian-short-task-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-short-task-verification", "bailian-short-task-verification-start", true},
		{"GET", "/platform-channels/:id/bailian-product-planning-verification", "bailian-product-planning-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-product-planning-verification", "bailian-product-planning-verification-start", true},
		{"GET", "/platform-channels/:id/bailian-selling-points-plan-verification", "bailian-selling-points-plan-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-selling-points-plan-verification", "bailian-selling-points-plan-verification-start", true},
		{"GET", "/platform-channels/:id/bailian-selling-points-content-verification", "bailian-selling-points-content-verification-read", true},
		{"POST", "/platform-channels/:id/bailian-selling-points-content-verification", "bailian-selling-points-content-verification-start", true},
		{"GET", "/platform-product-image-default", "product-image-default", true},
		{"GET", "/platform-product-image-planning-default", "product-image-planning-default", true},
		{"POST", "/platform-product-image-planning-default/publish", "product-image-planning-publication", true},
		{"GET", "/platform-product-image-planning-default/receipts/:key", "product-image-planning-receipt", true},
		{"GET", "/platform-product-image-grsai", "product-image-grsai", true},
		{"POST", "/platform-product-image-grsai/publish", "product-image-grsai-publication", true},
		{"GET", "/platform-product-image-grsai/receipts/:key", "product-image-grsai-receipt", true},
		{"GET", "/platform-product-image-grsai-auto-fill", "product-image-grsai-auto-fill", true},
		{"POST", "/platform-product-image-grsai-auto-fill/publish", "product-image-grsai-auto-fill-publication", true},
		{"GET", "/platform-product-image-grsai-auto-fill/receipts/:key", "product-image-grsai-auto-fill-receipt", true},
		{"POST", "/platform-product-image-default/publish", "product-image-publication", true},
		{"GET", "/platform-product-image-default/receipts/:key", "product-image-receipt", true},
	}
	routes := make([]httproute.Descriptor, 0, len(specs))
	for _, s := range specs {
		permission := authz.PermissionWorkbenchAgentConfigure
		if s.platform {
			permission = authz.PermissionListingKitPlatformAdm
		}
		routes = append(routes, httproute.Descriptor{
			Method: s.method, Path: modelRouteBase + s.path, Module: m.Name(),
			AuthPolicy: httproute.AuthPolicyCurrentIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite,
			Permission: permission, RequestTimeout: channelRequestTimeout(s.action), RejectUnreadRequestBody: s.method == http.MethodGet,
			Handler: func(c *gin.Context) { m.serveSelection(c, s.action, s.platform) },
		})
	}
	return routes
}

func (m modelRoutePricingModule) serveSelection(c *gin.Context, action string, platform bool) {
	if action == "openai-fixed-mini-diagnostic-start" {
		// One bounded request includes a 6s input count and an 8s generation,
		// plus the two local commits. Leave room inside the 25s BFF timeout.
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
	}
	ctx := c.Request.Context()
	c.Header("Cache-Control", "no-store")
	actor, org, err := sharedModelIdentity(ctx, m.authorizer, platform, c.Request.Method == http.MethodPost || action == "publication-receipt" || action == "model-draft-receipt" || action == "bailian-chat-draft-receipt" || action == "registered-text-receipt" || action == "account-name-receipt")
	id, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	if err != nil || org == credential.PlatformOwner || platform && !m.services.PlatformChannels.allows(id) {
		modelRouteFailure(c, errModelRouteForbidden)
		return
	}
	sellingPointsRead := c.Request.Method == http.MethodGet &&
		(action == "bailian-selling-points-plan-verification-read" || action == "bailian-selling-points-content-verification-read")
	probeRead := (action == "abilities" || action == "text-test-read" || action == "openai-responses-precheck" || action == "openai-text-probe-read" || action == "openai-fixed-mini-diagnostic-read" || action == "openai-plain-chat-verification-read" || action == "bailian-plain-chat-verification-read") && c.Request.Method == http.MethodGet
	maxQuery := 512
	if probeRead && action == "abilities" {
		maxQuery = 1024
	} // Recovery includes both revisions and an encoded model ID.
	if c.Request.URL.ForceQuery || c.Request.URL.RawQuery != "" && (!(sellingPointsRead || probeRead || action == "settings-draft-read") || len(c.Request.URL.RawQuery) > maxQuery) {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if c.Request.Method == http.MethodGet {
		key = c.Param("key")
	}
	isRead := action == "text-directory" || action == "settings-draft-read" || action == "registered-chat-list" || action == "model-purpose-list" || action == "model-purpose-options" || action == "list" || action == "acquisition-title-approval" || action == "store-route-choice-approval" || action == "image-purpose-list" || action == "product-image-default" || action == "product-image-grsai" || action == "product-image-grsai-auto-fill" || action == "product-image-planning-default" ||
		action == "bailian-verification-read" || action == "bailian-short-task-verification-read" || action == "bailian-product-planning-verification-read" ||
		sellingPointsRead || probeRead
	if !isRead && !d.ValidFact(key, 128) {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	out := gin.H{"organizationId": org}
	if !isRead {
		out["actorId"], out["requestKey"] = actor, key
	}
	if platform {
		m.servePlatformChannel(c, id, action, key, out)
		return
	}
	shared := m.services.Shared
	if shared == nil {
		modelRouteFailure(c, d.ErrUnavailable)
		return
	}
	if strings.HasPrefix(action, "registered-chat-") {
		m.serveRegisteredChat(c, id, action, actor, org, key, out)
		return
	}
	if strings.HasPrefix(action, "model-purpose-") || strings.HasPrefix(action, "image-purpose-") {
		m.servePurposeChoice(c, action, actor, org, id.EffectiveMemberID, key, out)
		return
	}
	if action == "list" {
		view, err := shared.TextChoices(ctx, org)
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		out["view"] = view
		c.JSON(200, out)
		return
	}
	var r d.Revision
	if action == "select" {
		var input struct {
			d.TextChoiceInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if modelRouteDecode(c, &input) != nil {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if input.ExpectedMemberID != id.EffectiveMemberID {
			modelRouteFailure(c, d.ErrConflict)
			return
		}
		r, err = shared.ChooseText(ctx, org, actor, key, input.TextChoiceInput)
	} else {
		r, err = shared.Repository.Receipt(ctx, d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}, key)
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	if r.ActorID != actor || r.Key != key || r.Payload.SharedModels == nil || r.Payload.SharedModels.SchemaVersion != 2 || r.Payload.ImagePurposeCommand != "" || r.Payload.ModelPurposeCommand != "" {
		modelRouteFailure(c, d.ErrNotFound)
		return
	}
	out["revision"], out["reference"] = r.ID, r.Payload.SharedModels.Text
	c.JSON(200, out)
}

func (m modelRoutePricingModule) servePurposeChoice(c *gin.Context, action, actor, org, member, key string, out gin.H) {
	ctx := c.Request.Context()
	shared := m.services.Shared
	if action == "model-purpose-list" || action == "model-purpose-options" {
		view, err := shared.ModelPurposes(ctx, org, c.Param("purpose"))
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		out["view"] = view
		c.JSON(http.StatusOK, out)
		return
	}
	if action == "image-purpose-list" {
		view, err := shared.ImagePurposeChoices(ctx, org)
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		out["view"] = view
		c.JSON(http.StatusOK, out)
		return
	}

	var revision d.Revision
	var err error
	authorize := func(ctx context.Context) error { return m.reauthorizePurposeChange(ctx, org, actor, member) }
	if action == "model-purpose-select" {
		var input struct {
			d.ModelPurposeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 || modelRouteDecode(c, &input) != nil {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if input.ExpectedMemberID != member {
			modelRouteFailure(c, d.ErrConflict)
			return
		}
		revision, err = shared.ChooseModelPurpose(ctx, org, actor, key, input.ModelPurposeInput, authorize)
	} else if action == "image-purpose-select" {
		var input struct {
			d.ImagePurposeChoiceInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if len(c.Request.Header.Values("Idempotency-Key")) != 1 || modelRouteDecode(c, &input) != nil {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if input.ExpectedMemberID != member {
			modelRouteFailure(c, d.ErrConflict)
			return
		}
		revision, err = shared.ChooseImagePurpose(ctx, org, actor, key, input.ImagePurposeChoiceInput, authorize)
	} else {
		revision, err = shared.Repository.Receipt(ctx, d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}, key)
	}
	if err != nil {
		modelRouteFailure(c, err)
		return
	}
	payload := revision.Payload
	if revision.ActorID != actor || revision.Key != key || payload.SharedModels == nil {
		modelRouteFailure(c, d.ErrNotFound)
		return
	}
	purpose := payload.ModelPurposeCommand
	var ref *d.ModelBindingReference
	if strings.HasPrefix(action, "model-purpose-") {
		if !d.ValidModelChoicePurpose(purpose) || payload.ImagePurposeCommand != "" {
			modelRouteFailure(c, d.ErrNotFound)
			return
		}
		if selected, ok := payload.SharedModels.ModelPurposes[purpose]; ok {
			ref = &selected.Reference
		}
	} else {
		if !payload.ImagePurposeCommand.Valid() || purpose != "" {
			modelRouteFailure(c, d.ErrNotFound)
			return
		}
		purpose = string(payload.ImagePurposeCommand)
		if selected, ok := payload.SharedModels.ImagePurposes[payload.ImagePurposeCommand]; ok {
			ref = &selected.Reference
		}
	}
	out["revision"], out["purpose"], out["reference"] = revision.ID, purpose, ref
	c.JSON(http.StatusOK, out)
}

func (m modelRoutePricingModule) servePlatformChannel(c *gin.Context, id authidentity.AuthenticatedIdentity, action, key string, out gin.H) {
	service := m.services.PlatformChannels.Service
	if service == nil {
		modelRouteFailure(c, d.ErrUnavailable)
		return
	}
	ctx := c.Request.Context()
	actor := id.UserID
	connection := c.Param("id")
	respond := func(value any, err error) {
		if err != nil {
			credentialHTTPFailure(c, err)
			return
		}
		out["result"] = value
		c.JSON(200, out)
	}
	switch action {
	case "text-directory":
		m.serveTextDirectory(c, id)
	case "acquisition-title-approval", "acquisition-title-approval-publish", "acquisition-title-approval-receipt":
		m.serveBailianAcquisitionTitleApproval(c, id, action, key, out)
	case "settings-draft-read", "settings-draft-save", "settings-draft-receipt":
		m.servePlatformSettingsDraft(c, id, action, key, out)
	case "account-name", "account-name-receipt":
		m.servePlatformAccountName(c, id, service.Management, action, key, out)
	case "store-route-choice-approval", "store-route-choice-approval-publish", "store-route-choice-approval-receipt":
		m.serveBailianStoreRouteChoiceApproval(c, id, action, key, out)
	case "openai-responses-precheck":
		m.serveOpenAIResponsesPrecheck(c, id, out)
	case "abilities", "abilities-publish", "recover-text-price", "text-test-read", "text-test-start", "openai-responses-original-receipt", "openai-text-probe-read", "openai-text-probe-start", "openai-fixed-mini-diagnostic-read", "openai-fixed-mini-diagnostic-start", "openai-plain-chat-verification-read", "openai-plain-chat-verification-start", "bailian-plain-chat-verification-read", "bailian-plain-chat-verification-start":
		m.serveOpenAITextProbe(c, id, action, out)
	case "bailian-verification-read", "bailian-verification-start", "bailian-short-task-verification-read", "bailian-short-task-verification-start",
		"bailian-product-planning-verification-read", "bailian-product-planning-verification-start",
		"bailian-selling-points-plan-verification-read", "bailian-selling-points-plan-verification-start",
		"bailian-selling-points-content-verification-read", "bailian-selling-points-content-verification-start":
		m.serveBailianVerification(c, id, action, out)
	case "product-image-default", "product-image-publication", "product-image-receipt",
		"product-image-planning-default", "product-image-planning-publication", "product-image-planning-receipt",
		"product-image-grsai-auto-fill", "product-image-grsai-auto-fill-publication", "product-image-grsai-auto-fill-receipt",
		"product-image-grsai", "product-image-grsai-publication", "product-image-grsai-receipt":
		grsai := action == "product-image-grsai" || action == "product-image-grsai-publication" || action == "product-image-grsai-receipt"
		scope := d.PlatformProductImageDefaultScope()
		current, publish, receipt := service.CurrentProductImageDefault, service.PublishProductImageDefault, service.ProductImageDefaultReceipt
		if grsai {
			scope = d.PlatformGRSaiProductImageScope()
			current, publish, receipt = service.CurrentPlatformGRSaiProductImage, service.PublishPlatformGRSaiProductImage, service.PlatformGRSaiProductImageReceipt
		}
		if strings.HasPrefix(action, "product-image-grsai-auto-fill") {
			scope = d.PlatformGRSaiAutoFillScope()
			current, publish, receipt = service.CurrentPlatformGRSaiAutoFill, service.PublishPlatformGRSaiAutoFill, service.PlatformGRSaiAutoFillReceipt
		}
		if strings.HasPrefix(action, "product-image-planning-") {
			scope = d.PlatformProductImagePlanningDefaultScope()
			current, publish, receipt = service.CurrentProductImagePlanningDefault, service.PublishProductImagePlanningDefault, service.ProductImagePlanningDefaultReceipt
		}
		var r d.Revision
		var err error
		switch action {
		case "product-image-default", "product-image-grsai", "product-image-grsai-auto-fill", "product-image-planning-default":
			r, err = current(ctx)
			if errors.Is(err, d.ErrNotFound) {
				out["revision"], out["result"] = d.NoRevision, d.PlatformProductImageDefault{}
				c.JSON(http.StatusOK, out)
				return
			}
		case "product-image-publication", "product-image-grsai-publication", "product-image-grsai-auto-fill-publication", "product-image-planning-publication":
			var input struct {
				ExpectedRevision string `json:"expectedRevision"`
				ExpectedMemberID string `json:"expectedMemberId"`
				Default          *struct {
					Enabled         *bool  `json:"enabled"`
					ConnectionID    string `json:"connectionId"`
					PriceID         string `json:"priceId"`
					DeadlineSeconds int64  `json:"deadlineSeconds"`
				} `json:"default"`
			}
			if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
				return
			}
			if input.Default == nil || input.Default.Enabled == nil {
				modelRouteFailure(c, d.ErrInvalid)
				return
			}
			r, err = publish(ctx, actor, key, qualified.PlatformProductImagePublishInput{
				ExpectedRevision: input.ExpectedRevision,
				Default: d.PlatformProductImageDefault{
					Enabled: *input.Default.Enabled, ConnectionID: input.Default.ConnectionID,
					PriceID: input.Default.PriceID, DeadlineSeconds: input.Default.DeadlineSeconds,
				},
			})
		case "product-image-receipt", "product-image-grsai-receipt", "product-image-grsai-auto-fill-receipt", "product-image-planning-receipt":
			r, err = receipt(ctx, actor, key)
		}
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		out["revision"], out["result"] = r.ID, r.Payload.PublishedProductImage(scope)
		c.JSON(http.StatusOK, out)
	case "list":
		scoped := m.channelDirectoryHints(service, id, platformUnified)
		rows, err := scoped.List(ctx)
		if err != nil {
			credentialHTTPFailure(c, err)
			return
		}
		connections := make([]credential.ManagedConnection, len(rows))
		for index := range rows {
			rows[index].Publication = platformChannelResponse(rows[index].Publication)
			if extra := rows[index].RegisteredText; extra != nil && len(extra.Models) > 0 {
				copy := platformChannelResponse(&d.PlatformChannel{ConnectionID: rows[index].Connection.ConnectionID, TextModels: extra.Models})
				extra.Models = copy.TextModels
			}
			connections[index] = rows[index].Connection
		}
		canWrite := authz.AllowedOrganization(ctx, m.authorizer, actor, id.EffectiveOrganizationID, id.Roles, authz.PermissionListingKitAdminWrite)
		out["canWrite"] = canWrite
		if canWrite && m.organizationResolver != nil {
			op := qualified.PlatformOpenAITextProbeOperator{Organization: id.EffectiveOrganizationID, Project: m.services.PlatformChannels.ProjectID, Actor: actor, Member: id.EffectiveMemberID}
			scoped.ProjectPendingTextPrices(ctx, op, rows)
			scoped.ProjectPendingAbilityPrices(ctx, op, rows)
		}
		if service.TextTests != nil {
			out["textTestAvailable"] = true
		}
		if !canWrite {
			for i := range rows {
				if view := rows[i].ModelDraft; view != nil && view.AvailableModel != "" {
					rows[i].ModelDraft = nil
				}
				if view := rows[i].BailianChatDrafts; view != nil {
					view.CanRegister = false
				}
			}
		}
		if inspector, ok := m.services.ModelQuery.(platformBailianDirectoryInspector); ok && m.organizationResolver != nil && m.providerAllowed(ctx, id, true) {
			for i := range rows {
				if view := rows[i].BailianChatDrafts; view != nil && view.CanRegister {
					view.DirectoryAvailable = inspector.PlatformBailianDirectoryTarget(id.EffectiveOrganizationID, rows[i].Connection)
				}
			}
		}
		projectPresetRegistrationTemplates(out, service.Management, credential.PlatformOwner, canWrite)
		if canWrite && m.organizationResolver != nil && service.Management.CanRenamePlatformAccount() {
			out["platformAccountNameAvailable"] = true
		}
		if canWrite && service.Management != nil {
			var setup []string
			for _, template := range providerpreset.PlatformTextSetupTemplates() {
				if service.Management.CanRegisterPreset(credential.PlatformOwner, template) {
					setup = append(setup, template)
				}
			}
			if len(setup) > 0 {
				out["platformTextSetupTemplates"] = setup
			}
		}
		out["providerOperations"] = m.providerOperations(ctx, id, true, connections)
		out["channels"], out["organizations"] = rows, service.CatalogOrganizations()
		if org := service.BailianEnterpriseOrganization(); org != "" {
			out["bailianEnterpriseOrganizations"] = []string{org}
		}
		if service.PlatformGRSaiImageRegistration {
			out["platformGRSaiImageRegistration"] = true
		}
		if service.GRSaiResponsesRegistration {
			out["grsaiResponsesRegistration"] = true
			out["grsaiOrganizations"] = service.CatalogResponsesOrganizations()
		}
		if service.OpenAIResponsesRegistration {
			out["openAIResponsesRegistration"] = true
		}
		if service.OpenAIResponsesRegistration || slices.ContainsFunc(rows, func(row qualified.PlatformChannelView) bool { return row.RegisteredText != nil }) {
			out["openAIResponsesOrganizations"] = service.CatalogResponsesOrganizations()
		}
		if service.BailianResponsesRegistration {
			out["bailianResponsesRegistration"] = true
			out["bailianResponsesOrganizations"] = service.CatalogResponsesOrganizations()
		}
		if service.CanVerifyBailian() {
			out["bailianVerificationAvailable"], out["bailianShortTaskVerificationAvailable"] = true, true
		}
		c.JSON(200, out)
	case "create":
		var input struct {
			credential.RegistrationInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}
		if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
			return
		}
		if input.Template == credential.PlatformGRSaiImageTemplate && !service.PlatformGRSaiImageRegistration ||
			input.Template == credential.GRSaiResponsesTemplate && !service.GRSaiResponsesRegistration ||
			input.Template == credential.OpenAIResponsesTemplate && !service.OpenAIResponsesRegistration ||
			input.Template == credential.BailianResponsesTemplate && !service.BailianResponsesRegistration {
			modelRouteFailure(c, d.ErrNeedsConfiguration)
			return
		}
		value, err := service.Management.CreateRegistration(ctx, credential.PlatformOwner, actor, key, input.RegistrationInput)
		respond(value, err)
	case "create-receipt":
		value, err := service.Management.RegistrationReceipt(ctx, credential.PlatformOwner, actor, key)
		respond(value, err)
	case "publication", "publication-receipt", "model-draft-receipt", "bailian-chat-draft-receipt", "registered-text-receipt":
		expectDraft := action == "model-draft-receipt"
		expectBailianDraft := action == "bailian-chat-draft-receipt"
		var r d.Revision
		var err error
		if action == "publication" {
			var input struct {
				qualified.PlatformPublishInput
				ExpectedMemberID string `json:"expectedMemberId"`
			}
			if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
				return
			}
			if input.Channel.ConnectionID != connection {
				modelRouteFailure(c, d.ErrInvalid)
				return
			}
			expectDraft = input.CapabilityProfile == qualified.OfficialOpenAIModelDraftProfile
			expectBailianDraft = input.CapabilityProfile == qualified.BailianPlainChatDraftProfile
			if (expectDraft || expectBailianDraft) && input.ModelAction != "register" {
				modelRouteFailure(c, d.ErrInvalid)
				return
			}
			if input.ModelAction != "" || input.RegisteredText || input.ExpectedConnectionRevision != 0 {
				authorize := m.liveMember(c, id, func(ctx context.Context, fresh authidentity.AuthenticatedIdentity) bool {
					return m.providerAllowed(ctx, fresh, true)
				})
				if input.ModelAction != "" {
					scoped := *service
					scoped.DirectorySelection = func(template, connection string, revision int64, model string) bool {
						if (template == providerpreset.PresetTextPolicy || template == credential.OpenAIResponsesTemplate || template == providerpreset.PlatformBailianTextSetup) && m.choices.contains(id, platformUnified, connection, revision, model) {
							return true
						}
						switch template {
						case credential.OpenAIResponsesTemplate:
							return m.choices.contains(id, platformOpenAI, connection, revision, model)
						case providerpreset.PlatformBailianTextSetup:
							return m.choices.contains(id, platformBailian, connection, revision, model)
						default:
							return false
						}
					}
					r, err = scoped.PublishModel(ctx, actor, key, input.PlatformPublishInput, authorize)
				} else if input.RegisteredText {
					r, err = service.PublishRegisteredText(ctx, actor, key, input.PlatformPublishInput, authorize)
				} else {
					r, err = service.PublishBailianEnterprise(ctx, actor, key, input.PlatformPublishInput, authorize)
				}
				if err == nil && !authorize(ctx) {
					err = d.ErrOutcomeUnknown
				}
				if errors.Is(err, qualified.ErrModelQueryForbidden) {
					modelRouteFailure(c, errModelRouteForbidden)
					return
				}
			} else {
				r, err = service.Publish(ctx, actor, key, input.PlatformPublishInput)
			}
		} else if expectDraft || expectBailianDraft || action == "registered-text-receipt" {
			allowed := m.liveMember(c, id, func(ctx context.Context, fresh authidentity.AuthenticatedIdentity) bool {
				return m.providerAllowed(ctx, fresh, true)
			})
			if !allowed(ctx) {
				modelRouteFailure(c, errModelRouteForbidden)
				return
			}
			if expectDraft {
				r, err = service.ModelDraftReceipt(ctx, connection, actor, key)
			} else if expectBailianDraft {
				r, err = service.BailianChatDraftReceipt(ctx, connection, actor, key)
			} else {
				r, err = service.RegisteredTextReceipt(ctx, connection, actor, key)
			}
			if !allowed(ctx) {
				modelRouteFailure(c, errModelRouteForbidden)
				return
			}
		} else {
			r, err = service.Receipt(ctx, connection, actor, key)
		}
		if err != nil {
			modelRouteFailure(c, err)
			return
		}
		if expectBailianDraft {
			v := r.Payload.PlatformBailianChatDrafts
			if v == nil || !v.Valid(connection, r.ID) {
				modelRouteFailure(c, d.ErrUnavailable)
				return
			}
			out["revision"], out["result"] = r.ID, struct {
				ConnectionID string `json:"connectionId"`
				d.PlatformBailianChatDraft
			}{connection, v.Models[len(v.Models)-1]}
		} else if expectDraft {
			if r.Payload.PlatformModelDraft == nil || !r.Payload.PlatformModelDraft.Valid(connection, r.ID) {
				modelRouteFailure(c, d.ErrUnavailable)
				return
			}
			out["revision"], out["result"] = r.ID, r.Payload.PlatformModelDraft
		} else {
			out["revision"], out["result"] = r.ID, platformChannelResponse(r.Payload.PlatformChannel)
			if r.Scope == d.PlatformRegisteredTextScope(connection) {
				out["registeredText"] = true
				out["credentialRevision"] = strconv.FormatInt(r.Payload.PlatformRegisteredTextCredentialRevision, 10)
			}
		}
		c.JSON(200, out)
	case "credentials", "credential-receipt":
		var result credential.ManagementResult
		var err error
		if action == "credentials" {
			var input credential.ManagementInput
			if !platformDecode(c, &input, func() string { return input.ExpectedMemberID }, id) {
				return
			}
			result, err = service.Management.Publish(ctx, credential.PlatformOwner, actor, connection, key, input)
		} else {
			result, err = service.Management.Receipt(ctx, credential.PlatformOwner, actor, connection, key)
		}
		respond(result, err)
	}
}

// The qualification marker is persisted by the publication owner. Keep it
// out of the management response without changing the stored publication.
func platformChannelResponse(channel *d.PlatformChannel) *d.PlatformChannel {
	if channel == nil || len(channel.TextModels) == 0 {
		return channel
	}
	view := *channel
	view.TextModels = slices.Clone(channel.TextModels)
	for index := range view.TextModels {
		view.TextModels[index].ProductPlanningContract = ""
		view.TextModels[index].ProjectSellingPointsContract = ""
	}
	return &view
}

func (m modelRoutePricingModule) serveBailianVerification(c *gin.Context, id authidentity.AuthenticatedIdentity, action string, out gin.H) {
	ctx := c.Request.Context()
	service := m.services.PlatformChannels.Service
	connection := c.Param("id")
	var result qualified.BailianVerificationView
	var err error
	shortTask := action == "bailian-short-task-verification-read" || action == "bailian-short-task-verification-start"
	productPlanning := action == "bailian-product-planning-verification-read" || action == "bailian-product-planning-verification-start"
	var sellerMode string
	switch action {
	case "bailian-selling-points-plan-verification-read", "bailian-selling-points-plan-verification-start":
		sellerMode = d.BailianSellingPointsPlanVerificationMode
	case "bailian-selling-points-content-verification-read", "bailian-selling-points-content-verification-start":
		sellerMode = d.BailianSellingPointsContentVerificationMode
	}
	versions := c.Request.Header.Values("X-Project-Selling-Points-Verification-Version")
	generationV2 := len(versions) != 0
	if generationV2 && (sellerMode != d.BailianSellingPointsContentVerificationMode || len(versions) != 1 || versions[0] != "2") {
		modelRouteFailure(c, d.ErrInvalid)
		return
	}
	if c.Request.Method == http.MethodGet {
		if sellerMode != "" {
			query, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
			values := query["verificationReference"]
			if queryErr != nil || c.Request.URL.RawQuery != "" && (len(query) != 1 || len(values) != 1 || values[0] == "") {
				modelRouteFailure(c, d.ErrInvalid)
				return
			}
			result, err = service.BailianSellingPointsVerification(ctx, connection, sellerMode, query.Get("verificationReference"), generationV2)
		} else if productPlanning {
			result, err = service.BailianProductPlanningVerification(ctx, connection)
		} else {
			result, err = service.BailianVerification(ctx, connection, shortTask)
		}
	} else {
		var input struct {
			ExpectedMemberID      string                              `json:"expectedMemberId"`
			CredentialRevision    string                              `json:"credentialRevision"`
			VerificationReference string                              `json:"verificationReference,omitempty"`
			Intent                qualified.BailianVerificationIntent `json:"intent"`
		}
		if modelRouteDecode(c, &input) != nil || !credential.ValidID(input.ExpectedMemberID) ||
			(sellerMode != "") != (input.VerificationReference != "") {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		revision, parseErr := strconv.ParseInt(input.CredentialRevision, 10, 64)
		if parseErr != nil || revision <= 0 || revision >= 1<<62 || strconv.FormatInt(revision, 10) != input.CredentialRevision {
			modelRouteFailure(c, d.ErrInvalid)
			return
		}
		if input.ExpectedMemberID != id.EffectiveMemberID {
			modelRouteFailure(c, d.ErrConflict)
			return
		}
		token := requestBearerToken(c.GetHeader("Authorization"))
		if m.organizationResolver == nil || token == "" {
			modelRouteFailure(c, errModelRouteForbidden)
			return
		}
		authorize := func(active context.Context) bool {
			return m.platformChannelWriteAllowed(active, id, token)
		}
		ctx = qualified.WithBailianVerificationMember(ctx, id.EffectiveOrganizationID, id.EffectiveMemberID)
		if sellerMode != "" {
			result, err = service.VerifyBailianSellingPoints(ctx, connection, id.UserID, sellerMode, input.VerificationReference, revision, generationV2, input.Intent, authorize)
		} else if productPlanning {
			result, err = service.VerifyBailianProductPlanning(ctx, connection, id.UserID, revision, input.Intent, authorize)
		} else {
			result, err = service.VerifyBailian(ctx, connection, id.UserID, revision, shortTask, input.Intent, authorize)
		}
	}
	if err != nil {
		if errors.Is(err, qualified.ErrModelQueryForbidden) {
			err = errModelRouteForbidden
		} else if errors.Is(err, credential.ErrNotFound) {
			err = d.ErrNotFound
		}
		modelRouteFailure(c, err)
		return
	}
	out["result"] = result
	c.JSON(http.StatusOK, out)
}

func platformDecode(c *gin.Context, target any, member func() string, id authidentity.AuthenticatedIdentity) bool {
	if modelRouteDecode(c, target) != nil {
		modelRouteFailure(c, d.ErrInvalid)
		return false
	}
	if member() != id.EffectiveMemberID {
		modelRouteFailure(c, d.ErrConflict)
		return false
	}
	return true
}
