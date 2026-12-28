package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
)

const switchOrganizationRequestBodyMaxBytes = 4096

// Handler exposes only the verified, resolved workbench identity projection.
type Handler struct {
	workbenchAuthorizer            *authz.ListingKitAuthorizer
	profileReader                  authidentity.SelfProfileReader
	storeObservationsReadiness     func() bool
	observationHistoryOnly         bool
	browserKernelCatalogOnly       bool
	operationsCockpitAvailable     bool
	imageAnalysisAvailable         bool
	imageDeliveryTasksAvailable    bool
	aiWorkbenchAvailable           bool
	marketResearchAvailable        bool
	projectCenterAvailable         bool
	projectExecutionAvailable      bool
	storageCapacityAvailable       bool
	aiWorkbenchAdmission           func(string) bool
	generalComposeAvailable        func(string) bool
	commerceRouteState             func(context.Context, string) string
	aiWorkbenchPlanningReadiness   func(context.Context, string) string
	aiWorkbenchStoreRouteReadiness func(context.Context, string) string
	aiWorkbenchStoreChoiceSelected func(string) bool
	aiWorkbenchChatIntentReadiness func(context.Context, string) string
	aiWorkbenchChatTurnsReady      func(context.Context, string) bool
	aiWorkbenchTitleReadiness      func(context.Context, string) string
	aiWorkbenchExecutionKind       string
	aiWorkbenchExecutionReadiness  func(context.Context, string) string
}

func (h *Handler) SetStorageCapacityAvailable(v bool) {
	if h != nil {
		h.storageCapacityAvailable = v
	}
}

func (h *Handler) SetMarketResearchAvailable(v bool) {
	if h != nil {
		h.marketResearchAvailable = v
	}
}
func (h *Handler) SetProjectCenterAvailable(v bool) {
	if h != nil {
		h.projectCenterAvailable = v
	}
}
func (h *Handler) SetProjectExecutionAvailable(v bool) {
	if h != nil {
		h.projectExecutionAvailable = v
	}
}

// The runtime installs this callback before serving. Its worker readiness is
// atomic; module admission and display permissions alone cannot make it true.
func (h *Handler) SetOperationsCockpitAvailable(available bool) {
	if h != nil {
		h.operationsCockpitAvailable = available
	}
}

func (h *Handler) SetBrowserKernelCatalogOnly(catalogOnly bool) {
	if h != nil {
		h.browserKernelCatalogOnly = catalogOnly
	}
}

func (h *Handler) SetStoreObservationsHistoryReadOnly(history bool) {
	if h != nil {
		h.observationHistoryOnly = history
	}
}

func (h *Handler) SetStoreObservationsReadiness(ready func() bool) {
	if h != nil {
		h.storeObservationsReadiness = ready
	}
}

func (h *Handler) SetImageAnalysisAvailable(available bool) {
	if h != nil {
		h.imageAnalysisAvailable = available
	}
}

func (h *Handler) SetImageDeliveryTasksAvailable(available bool) {
	if h != nil {
		h.imageDeliveryTasksAvailable = available
	}
}

// SetAIWorkbenchAvailable is called during composition, before HTTP serving.
func (h *Handler) SetAIWorkbenchAvailable(available bool) {
	if h != nil {
		h.aiWorkbenchAvailable = available
	}
}

// SetAIWorkbenchAdmission projects the mounted module's organization allowlist
// for the selected organization. It does not grant any Chat or Task permission.
func (h *Handler) SetAIWorkbenchAdmission(admitted func(string) bool) {
	if h != nil {
		h.aiWorkbenchAdmission = admitted
	}
}

// SetAIWorkbenchPlanningReadiness is wired to the planner's exact organization
// policy and credential resolver before HTTP serving. It returns no secrets.
func (h *Handler) SetAIWorkbenchPlanningReadiness(read func(context.Context, string) string) {
	if h != nil {
		h.aiWorkbenchPlanningReadiness = read
	}
}

func (h *Handler) SetAIWorkbenchStoreRouteReadiness(read func(context.Context, string) string) {
	if h != nil {
		h.aiWorkbenchStoreRouteReadiness = read
	}
}

func (h *Handler) SetAIWorkbenchStoreChoiceSelected(selected func(string) bool) {
	h.aiWorkbenchStoreChoiceSelected = selected
}

func (h *Handler) SetAIWorkbenchChatIntentReadiness(read func(context.Context, string) string) {
	if h != nil {
		h.aiWorkbenchChatIntentReadiness = read
	}
}

// SetAIWorkbenchGeneralComposeAvailable projects the general conversation
// entry independently of any installed product execution kind or model.
func (h *Handler) SetAIWorkbenchGeneralComposeAvailable(available func(string) bool) {
	if h != nil {
		h.generalComposeAvailable = available
	}
}

// Commerce route state is only a read-only composition hint. The original send
// admission owns the current selection and authorization.
func (h *Handler) SetAIWorkbenchCommerceRouteState(read func(context.Context, string) string) {
	if h != nil {
		h.commerceRouteState = read
	}
}

func (h *Handler) SetAIWorkbenchChatTurnsReady(read func(context.Context, string) bool) {
	if h != nil {
		h.aiWorkbenchChatTurnsReady = read
	}
}

// SetAIWorkbenchTitleReadiness projects the current organization's title
// execution route for existing proposals. It never authorizes confirmation.
func (h *Handler) SetAIWorkbenchTitleReadiness(read func(context.Context, string) string) {
	if h != nil {
		h.aiWorkbenchTitleReadiness = read
	}
}

func (h *Handler) SetSelfProfileReader(reader authidentity.SelfProfileReader) {
	h.profileReader = reader
}

func NewHandler() *Handler { return &Handler{} }

func NewHandlerWithWorkbenchAuthorizer(authorizer *authz.ListingKitAuthorizer) *Handler {
	return &Handler{workbenchAuthorizer: authorizer}
}

func (h *Handler) SetWorkbenchAuthorizer(authorizer *authz.ListingKitAuthorizer) {
	if h != nil {
		h.workbenchAuthorizer = authorizer
	}
}

// ResolveSwitchOrganizationTarget decodes a switch candidate and restores the
// request body for the downstream handler.
func ResolveSwitchOrganizationTarget(request *http.Request) (string, error) {
	if request == nil || request.Body == nil {
		return "", errors.New("request body is required")
	}
	body, err := io.ReadAll(io.LimitReader(request.Body, switchOrganizationRequestBodyMaxBytes+1))
	if err != nil {
		return "", errors.New("read request body")
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	if len(body) > switchOrganizationRequestBodyMaxBytes {
		return "", errors.New("request body is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return "", errors.New("request body is invalid")
	}
	fieldCount := 0
	organizationID := ""
	for decoder.More() {
		fieldToken, tokenErr := decoder.Token()
		field, ok := fieldToken.(string)
		if tokenErr != nil || !ok || field != "organizationId" || fieldCount != 0 {
			return "", errors.New("request body contains an unexpected field")
		}
		fieldCount++
		if err := decoder.Decode(&organizationID); err != nil {
			return "", errors.New("organizationId must be a string")
		}
	}
	closing, err := decoder.Token()
	if err != nil || closing != json.Delim('}') || fieldCount != 1 {
		return "", errors.New("request body is invalid")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", errors.New("request body has trailing JSON")
	}
	organizationID = strings.TrimSpace(organizationID)
	if organizationID == "" {
		return "", errors.New("organizationId is required")
	}
	if headerTarget := strings.TrimSpace(request.Header.Get("X-Requested-Organization-ID")); headerTarget != "" && headerTarget != organizationID {
		return "", errors.New("organization target mismatch")
	}
	return organizationID, nil
}

func (h *Handler) GetContext(c *gin.Context) {
	h.writeContext(c)
}

func (h *Handler) SwitchEffectiveOrganization(c *gin.Context) {
	if _, err := ResolveSwitchOrganizationTarget(c.Request); err != nil {
		writeProtocolError(c, http.StatusBadRequest, "INVALID_REQUEST", "Request is invalid")
		return
	}
	h.writeContext(c)
}

func (h *Handler) writeContext(c *gin.Context) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context())
	if !ok {
		writeProtocolError(c, http.StatusUnauthorized, "AUTHENTICATION_REQUIRED", "Authentication is required")
		return
	}

	organizations := make([]organizationResponse, 0, len(identity.OrganizationGrants))
	for _, grant := range identity.OrganizationGrants {
		permissions, err := authz.PermissionsInOrganization(c.Request.Context(), h.workbenchAuthorizer, identity.UserID, grant.OrganizationID, grant.Roles)
		if err != nil {
			writeProtocolError(c, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "Organization permissions are unavailable")
			return
		}
		canManageSourceAccount := slices.Contains(permissions, authz.PermissionWorkbenchSourceAccountManage)
		canUseChat := slices.Contains(permissions, authz.PermissionWorkbenchChatUse)
		roles := append([]string(nil), grant.Roles...)
		if roles == nil {
			roles = []string{}
		}
		organizations = append(organizations, organizationResponse{
			ID:           grant.OrganizationID,
			Name:         grant.OrganizationName,
			Roles:        roles,
			Permissions:  permissions,
			Capabilities: organizationCapabilitiesResponse{SourceAccountManage: canManageSourceAccount, ChatUse: canUseChat, StoreServiceEnterpriseFunding: h.workbenchAuthorizer.IsTenantAdmin(identity.UserID, grant.Roles)},
		})
	}

	var effectiveOrganizationID *string
	if effective := strings.TrimSpace(identity.EffectiveOrganizationID); effective != "" {
		effectiveOrganizationID = &effective
	}
	executionKind, executionReadiness := "", ""
	planningReadiness := ""
	storeRouteReadiness := ""
	chatIntentReadiness := ""
	chatTurnsReady := false
	generalComposeAvailable := false
	commerceRouteState := ""
	titleReadiness := ""
	available := false
	if h.aiWorkbenchAvailable {
		for _, organization := range organizations {
			if effectiveOrganizationID != nil && organization.ID == *effectiveOrganizationID {
				available = h.aiWorkbenchAdmission != nil && h.aiWorkbenchAdmission(organization.ID)
				if !available {
					break
				}
				executionKind = h.aiWorkbenchExecutionKind
				generalComposeAvailable = organization.Capabilities.ChatUse && h.generalComposeAvailable != nil && h.generalComposeAvailable(organization.ID)
				if generalComposeAvailable && h.commerceRouteState != nil {
					value := h.commerceRouteState(c.Request.Context(), organization.ID)
					if value == "SELECTED" || value == "UNSELECTED" || value == "UNAVAILABLE" {
						commerceRouteState = value
					}
				}
				chatTurnsReady = h.aiWorkbenchChatTurnsReady != nil && h.aiWorkbenchChatTurnsReady(c.Request.Context(), organization.ID)
				executionReadiness = "UNAVAILABLE"
				if h.aiWorkbenchExecutionReadiness != nil {
					v := h.aiWorkbenchExecutionReadiness(c.Request.Context(), organization.ID)
					if v == "AVAILABLE" || v == "NEEDS_CONFIGURATION" {
						executionReadiness = v
					}
				}
				planningReadiness = "UNAVAILABLE"
				storeRouteReadiness = "UNAVAILABLE"
				chatIntentReadiness = "UNAVAILABLE"
				titleReadiness = "UNAVAILABLE"
				if h.aiWorkbenchPlanningReadiness != nil {
					candidate := h.aiWorkbenchPlanningReadiness(c.Request.Context(), organization.ID)
					if candidate == "AVAILABLE" || candidate == "NEEDS_CONFIGURATION" {
						planningReadiness = candidate
					}
				}
				if h.aiWorkbenchStoreRouteReadiness != nil {
					candidate := h.aiWorkbenchStoreRouteReadiness(c.Request.Context(), organization.ID)
					if candidate == "AVAILABLE" || candidate == "NEEDS_CONFIGURATION" {
						storeRouteReadiness = candidate
					}
				}
				if h.aiWorkbenchTitleReadiness != nil {
					// Readiness is projection only; each send still authorizes live.
					candidate := h.aiWorkbenchTitleReadiness(c.Request.Context(), organization.ID)
					if candidate == "AVAILABLE" || candidate == "NEEDS_CONFIGURATION" {
						titleReadiness = candidate
					}
				}
				if h.aiWorkbenchChatIntentReadiness != nil {
					candidate := h.aiWorkbenchChatIntentReadiness(c.Request.Context(), organization.ID)
					if candidate == "AVAILABLE" || candidate == "NEEDS_CONFIGURATION" {
						chatIntentReadiness = candidate
					}
				}
				break
			}
		}
	}
	observationsAvailable := false
	if h.storeObservationsReadiness != nil && h.storeObservationsReadiness() {
		for _, organization := range organizations {
			if effectiveOrganizationID != nil && organization.ID == *effectiveOrganizationID && slices.Contains(organization.Permissions, authz.PermissionWorkbenchStoreRead) && (slices.Contains(organization.Permissions, authz.PermissionWorkbenchStoreProductsRead) || slices.Contains(organization.Permissions, authz.PermissionWorkbenchStoreOrdersRead)) {
				observationsAvailable = true
				break
			}
		}
	}
	kernelCatalogOnly := false
	if h.browserKernelCatalogOnly {
		for _, organization := range organizations {
			if slices.Contains(organization.Permissions, authz.PermissionListingKitPlatformAdm) {
				kernelCatalogOnly = true
				break
			}
		}
	}
	imageAnalysisAvailable, imageTasksAvailable := false, false
	if (h.imageAnalysisAvailable || h.imageDeliveryTasksAvailable) && effectiveOrganizationID != nil {
		for _, organization := range organizations {
			if organization.ID == *effectiveOrganizationID {
				imageAnalysisAvailable = h.imageAnalysisAvailable && slices.Contains(organization.Permissions, authz.PermissionWorkbenchAgentUse)
				imageTasksAvailable = h.imageDeliveryTasksAvailable &&
					slices.Contains(organization.Permissions, authz.PermissionWorkbenchTaskRead) &&
					slices.Contains(organization.Permissions, authz.PermissionImageAgentRead)
				break
			}
		}
	}
	c.JSON(http.StatusOK, contextResponse{
		OperationsCockpitAvailable:     h.operationsCockpitAvailable && effectiveOrganizationID != nil,
		StoreObservationsAvailable:     observationsAvailable,
		ObservationHistoryReadOnly:     observationsAvailable && h.observationHistoryOnly,
		BrowserKernelCatalogOnly:       kernelCatalogOnly,
		User:                           userResponse{ID: identity.UserID},
		HomeOrganizationID:             identity.HomeOrganizationID,
		EffectiveOrganizationID:        effectiveOrganizationID,
		EffectiveMemberID:              identity.EffectiveMemberID,
		SelectionRequired:              effectiveOrganizationID == nil && len(organizations) > 1,
		Organizations:                  organizations,
		AIWorkbenchAvailable:           available,
		AIWorkbenchGeneralCompose:      generalComposeAvailable,
		AIWorkbenchCommerceRouteState:  commerceRouteState,
		ImageAnalysisAvailable:         imageAnalysisAvailable,
		ImageDeliveryTasksAvailable:    imageTasksAvailable,
		ProjectCenterAvailable:         h.projectCenterAvailable,
		ProjectExecutionAvailable:      h.projectExecutionAvailable && available,
		MarketResearchAvailable:        h.marketResearchAvailable,
		StorageCapacityAvailable:       h.storageCapacityAvailable && effectiveOrganizationID != nil,
		AIWorkbenchPlanningReadiness:   planningReadiness,
		AIWorkbenchStoreRouteReadiness: storeRouteReadiness,
		AIWorkbenchStoreChoiceSelected: available && effectiveOrganizationID != nil && h.aiWorkbenchStoreChoiceSelected != nil && h.aiWorkbenchStoreChoiceSelected(*effectiveOrganizationID),
		AIWorkbenchChatIntentReadiness: chatIntentReadiness,
		AIWorkbenchChatTurnsReady:      chatTurnsReady,
		AIWorkbenchTitleReadiness:      titleReadiness,
		AIWorkbenchExecutionKind:       executionKind, AIWorkbenchExecutionReadiness: executionReadiness,
	})
}

func containsRole(roles []string, want string) bool {
	for _, role := range roles {
		if role == want {
			return true
		}
	}
	return false
}

type contextResponse struct {
	EffectiveMemberID              string                 `json:"effectiveMemberId,omitempty"`
	AIWorkbenchExecutionKind       string                 `json:"aiWorkbenchExecutionKind,omitempty"`
	AIWorkbenchExecutionReadiness  string                 `json:"aiWorkbenchExecutionReadiness,omitempty"`
	OperationsCockpitAvailable     bool                   `json:"operationsCockpitAvailable,omitempty"`
	ObservationHistoryReadOnly     bool                   `json:"storeObservationsHistoryReadOnly,omitempty"`
	BrowserKernelCatalogOnly       bool                   `json:"browserKernelCatalogOnly,omitempty"`
	StoreObservationsAvailable     bool                   `json:"storeObservationsAvailable,omitempty"`
	User                           userResponse           `json:"user"`
	HomeOrganizationID             string                 `json:"homeOrganizationId"`
	EffectiveOrganizationID        *string                `json:"effectiveOrganizationId"`
	SelectionRequired              bool                   `json:"selectionRequired"`
	Organizations                  []organizationResponse `json:"organizations"`
	ProjectCenterAvailable         bool                   `json:"projectCenterAvailable,omitempty"`
	ProjectExecutionAvailable      bool                   `json:"projectExecutionAvailable,omitempty"`
	MarketResearchAvailable        bool                   `json:"marketResearchAvailable,omitempty"`
	StorageCapacityAvailable       bool                   `json:"storageCapacityAvailable,omitempty"`
	ImageAnalysisAvailable         bool                   `json:"imageAnalysisAvailable,omitempty"`
	ImageDeliveryTasksAvailable    bool                   `json:"imageDeliveryTasksAvailable,omitempty"`
	AIWorkbenchAvailable           bool                   `json:"aiWorkbenchAvailable,omitempty"`
	AIWorkbenchGeneralCompose      bool                   `json:"aiWorkbenchGeneralComposeAvailable,omitempty"`
	AIWorkbenchCommerceRouteState  string                 `json:"aiWorkbenchCommerceRouteState,omitempty"`
	AIWorkbenchPlanningReadiness   string                 `json:"aiWorkbenchPlanningReadiness,omitempty"`
	AIWorkbenchStoreRouteReadiness string                 `json:"aiWorkbenchStoreRouteReadiness,omitempty"`
	AIWorkbenchStoreChoiceSelected bool                   `json:"aiWorkbenchStoreChoiceSelected,omitempty"`
	AIWorkbenchChatIntentReadiness string                 `json:"aiWorkbenchChatIntentReadiness,omitempty"`
	AIWorkbenchChatTurnsReady      bool                   `json:"aiWorkbenchChatTurnsReady,omitempty"`
	AIWorkbenchTitleReadiness      string                 `json:"aiWorkbenchTitleReadiness,omitempty"`
}

type userResponse struct {
	ID string `json:"id"`
}

type organizationResponse struct {
	ID           string                           `json:"id"`
	Name         string                           `json:"name"`
	Roles        []string                         `json:"roles"`
	Permissions  []string                         `json:"permissions"`
	Capabilities organizationCapabilitiesResponse `json:"capabilities"`
}

type organizationCapabilitiesResponse struct {
	SourceAccountManage           bool `json:"workbench.source_account.manage"`
	ChatUse                       bool `json:"workbench.chat.use"`
	StoreServiceEnterpriseFunding bool `json:"storeServiceEnterpriseFunding"`
}

func writeProtocolError(c *gin.Context, status int, code string, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"code":        code,
		"message":     message,
		"requestId":   strings.TrimSpace(c.GetHeader("X-Request-ID")),
		"fieldErrors": []any{},
	})
}

func (h *Handler) SetAIWorkbenchExecution(kind string, read func(context.Context, string) string) {
	if h != nil {
		h.aiWorkbenchExecutionKind = kind
		h.aiWorkbenchExecutionReadiness = read
	}
}
