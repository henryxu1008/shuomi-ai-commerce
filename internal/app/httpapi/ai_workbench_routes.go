package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	sigjson "sigs.k8s.io/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	routeconfiguration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	rc "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter"
)

const workbenchChatBase = "/api/v1/workbench/chat/conversations"
const workbenchSubjectBase = "/api/v1/workbench/chat/subjects"
const workbenchTaskBase = "/api/v1/workbench/tasks"

const (
	workbenchTaskDetail             = workbenchTaskBase + "/:task_id"
	workbenchTaskReview             = workbenchTaskBase + "/:task_id/review"
	workbenchTaskReviewReceipt      = workbenchTaskBase + "/:task_id/review-receipt"
	workbenchTaskRestoreCopy        = workbenchTaskBase + "/:task_id/restore-copy"
	workbenchTaskRestoreCopyReceipt = workbenchTaskBase + "/:task_id/restore-copy-receipt"
)

type imageTasksOnlyKey struct{}

type aiWorkbenchModule struct {
	routes      []httproute.Descriptor
	application *aiWorkbenchApplication
}

func (aiWorkbenchModule) Name() string                { return "ai-workbench" }
func (aiWorkbenchModule) Enabled(*config.Config) bool { return true }
func (m aiWorkbenchModule) Register(reg *modulecontract.Registry) error {
	reg.AddRoutes(m.routes...)
	return nil
}

func (m aiWorkbenchModule) AdmittedOrganization(organizationID string) bool {
	if m.application == nil {
		return false
	}
	return m.application.admittedOrganization(organizationID)
}

func (a *aiWorkbenchApplication) admittedOrganization(organizationID string) bool {
	if a == nil || organizationID == "" {
		return false
	}
	allowed := a.allowedOrganizationIDs
	if a.agent != nil && len(allowed) == 0 {
		allowed = a.agent.config.AllowedOrganizationIDs
	}
	for _, admitted := range allowed {
		if admitted == organizationID {
			return true
		}
	}
	return false
}

func (m aiWorkbenchModule) PlanningReadiness(ctx context.Context, organizationID string) string {
	if m.application == nil || m.application.plan == nil || m.application.plan.routes == nil ||
		m.application.agent == nil || m.application.agent.titleRoutes == nil {
		return "UNAVAILABLE"
	}
	// An available title planner and an unrelated description executor
	// cannot be combined into an available task.
	planning := func(source string) governed.RouteReadiness {
		return m.application.plan.routes.Readiness(routeconfiguration.WithWorkbenchPlanningSource(ctx, source),
			aicapability.TextInputIdentity{OrganizationID: organizationID, Operation: aicapability.OperationAIWorkbenchChatPlan})
	}
	if m.ExecutionKind() != aiworkbench.ContentTaskKind {
		if title := m.TitleReadiness(ctx, organizationID); title != string(governed.RouteAvailable) {
			return title
		}
		return string(planning(string(aicapability.OperationProductAgentDecision)))
	}
	return string(m.application.agent.contentReadinessWithPlanner(ctx, organizationID, planning))
}

func (m aiWorkbenchModule) StoreRouteReadiness(ctx context.Context, organizationID string) string {
	if m.application == nil || m.application.storeRoute == nil {
		return string(governed.RouteUnavailable)
	}
	router, ok := m.application.storeRoute.Gateway.(*workbenchStoreRouter)
	if !ok {
		return string(governed.RouteUnavailable)
	}
	if router.choiceSelected(organizationID) {
		if _, _, err := router.resolveStoreRouteChoice(ctx, organizationID); err == nil {
			return string(governed.RouteAvailable)
		}
		return string(governed.RouteUnavailable)
	}
	if router.routes == nil || !router.allowed[organizationID] {
		return string(governed.RouteUnavailable)
	}
	return string(router.routes.Readiness(ctx, aicapability.TextInputIdentity{OrganizationID: organizationID, Operation: aicapability.OperationAIWorkbenchStoreRoute}))
}

func (m aiWorkbenchModule) StoreChoiceSelected(organizationID string) bool {
	return m.application != nil && m.application.admittedOrganization(organizationID) && m.application.storeChoiceSelected(organizationID)
}

func (m aiWorkbenchModule) ChatIntentReadiness(ctx context.Context, organizationID string) string {
	a := m.application
	if a == nil || !a.chatTurnsEnabled || a.store == nil || !a.store.CanChatTurns(ctx) || a.storeRoute == nil {
		return string(governed.RouteUnavailable)
	}
	router, ok := a.storeRoute.Gateway.(*workbenchStoreRouter)
	if !ok || router.routes == nil {
		return string(governed.RouteUnavailable)
	}
	return string(router.routes.Readiness(ctx, aicapability.TextInputIdentity{OrganizationID: organizationID, Operation: aicapability.OperationAIWorkbenchChatIntent}))
}

func (m aiWorkbenchModule) ChatTurnsReady(ctx context.Context, organizationID string) bool {
	a := m.application
	return a != nil && a.chatTurnsEnabled && a.admittedOrganization(organizationID) && a.store != nil && a.store.CanChatTurns(ctx)
}

// TitleReadiness is the current execution route projection for an existing
// proposal. It is independent of whether a new Chat plan may be started.
func (m aiWorkbenchModule) TitleReadiness(ctx context.Context, organizationID string) string {
	if m.application == nil || m.application.agent == nil || m.application.agent.definition.ID != "product.title.agent" || m.application.agent.titleRoutes == nil {
		return string(governed.RouteUnavailable)
	}
	return string(m.application.agent.titleRoutes.Readiness(ctx, aicapability.TextInputIdentity{
		OrganizationID: organizationID, Operation: aicapability.OperationProductAgentDecision,
	}))
}

func WithAIWorkbench(deps AIWorkbenchDependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.aiWorkbench = &deps; o.aiWorkbenches++ }
}

func buildAIWorkbenchModule(ctx context.Context, cfg AIWorkbenchDependencies, agentRuntime *productAgentApplication) (modulecontract.Module, error) {
	app, err := buildAIWorkbenchApplication(ctx, cfg, agentRuntime)
	if err != nil {
		return nil, err
	}
	if cfg.listingReferences {
		if err := workstore.VerifyListingReference(ctx, cfg.DB); err != nil {
			return nil, err
		}
		app.listingReferences = true
	}
	return aiWorkbenchModule{routes: aiWorkbenchRoutes(app), application: app}, nil
}

func workbenchJSON(c *gin.Context, target any) error {
	return workbenchJSONLimit(c, target, 16<<10)
}

func workbenchJSONLimit(c *gin.Context, target any, limit int64) error {
	media, params, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || media != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) ||
		c.GetHeader("Content-Encoding") != "" || c.Request.Body == nil {
		return aiworkbench.ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, limit+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > limit || !utf8.Valid(raw) {
		return aiworkbench.ErrInvalid
	}
	violations, err := sigjson.UnmarshalStrict(raw, target, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if message, ok := target.(*workbenchMessageBody); ok {
		var keys map[string]json.RawMessage
		if json.Unmarshal(raw, &keys) != nil {
			return aiworkbench.ErrInvalid
		}
		if _, present := keys["listingGoalMessageId"]; present && (!acquisitionHTTPUUID(message.ListingGoalMessageID) || !message.input().ValidSelection()) {
			return aiworkbench.ErrInvalid
		}
		if _, present := keys["completeMissing"]; present && (!message.CompleteMissing || !message.input().ValidSelection()) {
			return aiworkbench.ErrInvalid
		}
		if _, present := keys["requestedSellingPointPosition"]; present && message.RequestedSellingPointPosition == nil {
			return aiworkbench.ErrInvalid
		}
		if _, present := keys["revisionTaskId"]; present && !acquisitionHTTPUUID(message.RevisionTaskID) {
			return aiworkbench.ErrInvalid
		}
		_, approval := keys["commerceGoalApproval"]
		_, routeRevision := keys["commerceGoalRouteRevision"]
		_, plain := keys["plainReply"]
		if approval && routeRevision {
			return aiworkbench.ErrInvalid
		}
		expected := 2
		if approval {
			if !plain || !aiworkbench.ValidCommerceDigest(message.CommerceGoalApproval) {
				return aiworkbench.ErrInvalid
			}
			expected++
		}
		if routeRevision {
			if !plain || !aiworkbench.ValidCommerceDigest(message.CommerceGoalRouteRevision) {
				return aiworkbench.ErrInvalid
			}
			expected++
		}
		if plain && (len(keys) != expected || keys["content"] == nil || message.PlainReply != aiworkbench.PlainReplyVersion || !message.input().ValidSelection()) {
			return aiworkbench.ErrInvalid
		}
	}
	if err != nil || len(violations) != 0 {
		return aiworkbench.ErrInvalid
	}
	return nil
}

func workbenchEmptyBody(c *gin.Context) error {
	if c.Request.Body == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1))
	if err != nil || len(raw) != 0 {
		return aiworkbench.ErrInvalid
	}
	return nil
}

func workbenchKey(c *gin.Context) (string, error) {
	values := c.Request.Header.Values("Idempotency-Key")
	if len(values) != 1 || !acquisitionHTTPUUID(values[0]) {
		return "", aiworkbench.ErrInvalid
	}
	return values[0], nil
}

func workbenchSize(c *gin.Context) (int, error) {
	value := c.Query("limit")
	if value == "" {
		return 20, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > 50 || strconv.Itoa(n) != value {
		return 0, aiworkbench.ErrInvalid
	}
	return n, nil
}

func (a *aiWorkbenchApplication) bind(c *gin.Context, permission string) (context.Context, aiworkbench.Scope, error) {
	ctx, err := (productReviewCapabilityBinder{now: time.Now}).Bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	i, err := a.freshWorkbenchIdentity(ctx, permission)
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, i)
	return ctx, aiworkbench.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, nil
}

func writeAIWorkbenchError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"
	var notAccepted *aiworkbench.MessageNotAcceptedError
	var points *aiworkbench.ContentPointsInsufficientError
	var sellingPointGap *contentagent.SellingPointEvidenceGap
	messageRejected := errors.As(err, &notAccepted)
	var recentProductHistory *aiworkbench.RecentProductHistoryAvailable
	switch {
	case errors.Is(err, aiworkbench.ErrProjectStepSealed), errors.Is(err, agent.ErrProjectExecutionStopped):
		status, code = http.StatusConflict, "PROJECT_EXECUTION_STOPPED"
	case errors.Is(err, aiworkbench.ErrProjectStepApprovalRequired):
		status, code = http.StatusConflict, "PROJECT_STEP_NOT_AVAILABLE"
	case errors.Is(err, aiworkbench.ErrScheduleCommandRejected):
		status, code = http.StatusConflict, "SCHEDULE_COMMAND_REJECTED"
	case errors.Is(err, rc.ErrInvalid), errors.Is(err, aiworkbench.ErrInvalid), errors.Is(err, aiworkbench.ErrInvalidSchedule), errors.Is(err, agent.ErrInvalid), errors.Is(err, agentconfig.ErrInvalid):
		status, code = http.StatusBadRequest, "INVALID_REQUEST"
	case errors.Is(err, rc.ErrNotFound), errors.Is(err, aiworkbench.ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, aiworkbench.ErrIdempotencyConflict), errors.Is(err, agentconfig.ErrConflict):
		status, code = http.StatusConflict, "IDEMPOTENCY_CONFLICT"
	case messageRejected && errors.Is(notAccepted.Cause, knowledge.ErrContextTooLarge):
		status, code = http.StatusConflict, knowledge.ErrContextTooLarge.Error()
	// Release the original message for editing only after the store ruled out
	// a receipt. Do not reveal whether an inaccessible knowledge base exists.
	case messageRejected && (errors.Is(notAccepted.Cause, agentconfig.ErrNotEnabled) ||
		errors.Is(notAccepted.Cause, knowledge.ErrInactive) || errors.Is(notAccepted.Cause, knowledge.ErrNotReadable) ||
		errors.Is(notAccepted.Cause, knowledge.ErrNotFound) || errors.Is(notAccepted.Cause, knowledge.ErrForbidden)):
		status, code = http.StatusConflict, "PROPOSAL_STALE"
	case errors.Is(err, aiworkbench.ErrProposalStale), errors.Is(err, agentconfig.ErrChanged), errors.Is(err, agentconfig.ErrRevision), errors.Is(err, knowledge.ErrSelectionChanged):
		status, code = http.StatusConflict, "PROPOSAL_STALE"
	case messageRejected && errors.Is(err, errPlainReplyUnavailable):
		status, code = http.StatusConflict, "PLAIN_REPLY_UNAVAILABLE"
	case errors.Is(err, aiworkbench.ErrTextSkillInputLimit):
		status, code = http.StatusRequestEntityTooLarge, "TEXT_SKILL_INPUT_LIMIT"
	case errors.Is(err, canonicalinspect.ErrProjectionTooLarge):
		status, code = http.StatusRequestEntityTooLarge, "CONTENT_EVIDENCE_TOO_LARGE"
	case errors.Is(err, agent.ErrContentInputLimit):
		status, code = http.StatusRequestEntityTooLarge, "CONTENT_INPUT_TOO_LARGE"
	case errors.As(err, &sellingPointGap):
		status, code = http.StatusUnprocessableEntity, "CONFIRMED_SELLING_POINT_EVIDENCE_MISSING"
	case errors.Is(err, agent.ErrContentQuoteLimit), errors.Is(err, aicapability.ErrTextBudgetInsufficient):
		status, code = http.StatusConflict, "CONTENT_QUOTE_LIMIT"
	case pointsUnavailable(err), errors.As(err, &points) && points != nil && points.RequiredMicropoints > 0:
		status, code = http.StatusConflict, "CONTENT_POINTS_INSUFFICIENT"
	case messageRejected && errors.As(err, &recentProductHistory):
		status, code = http.StatusRequestEntityTooLarge, "PRODUCT_RECENT_HISTORY_AVAILABLE"
	case messageRejected && errors.Is(err, aiworkbench.ErrProjectRecentHistoryAvailable):
		status, code = http.StatusRequestEntityTooLarge, "PROJECT_RECENT_HISTORY_AVAILABLE"
	case messageRejected && (errors.Is(err, aicapability.ErrTextInputLimit) || errors.Is(err, aiworkbench.ErrProjectRecentHistoryUnavailable)):
		status, code = http.StatusRequestEntityTooLarge, "INPUT_TOO_LARGE"
	case errors.Is(err, aiworkbench.ErrTextSkillUnavailable):
		status, code = http.StatusConflict, "TEXT_SKILL_UNAVAILABLE"
	case errors.Is(err, aiworkbench.ErrRevisionMismatch), errors.Is(err, agent.ErrConflict):
		status, code = http.StatusConflict, "REVISION_MISMATCH"
	case errors.Is(err, agent.ErrManualReviewRequired):
		status, code = http.StatusConflict, "MANUAL_REVIEW_REQUIRED"
	case errors.Is(err, aiworkbench.ErrConversationArchived):
		status, code = http.StatusConflict, "CONVERSATION_ARCHIVED"
	case errors.Is(err, aiworkbench.ErrTaskOutcomeUnknown):
		status, code = http.StatusServiceUnavailable, "TASK_OUTCOME_UNKNOWN"
	case err == context.Canceled || err == context.DeadlineExceeded:
		switch c.FullPath() {
		case workbenchTaskDetail, workbenchTaskReview, workbenchTaskReviewReceipt, workbenchTaskRestoreCopy, workbenchTaskRestoreCopyReceipt:
			status, code = http.StatusGatewayTimeout, "DEADLINE_EXCEEDED"
		}
	case errors.Is(err, rc.ErrForbidden), errors.Is(err, review.ErrForbidden), errors.Is(err, agentconfig.ErrForbidden):
		status, code = http.StatusForbidden, "FORBIDDEN"
	}
	c.Header("Cache-Control", "private, no-store")
	body := gin.H{"code": code}
	if sellingPointGap != nil {
		body["sellingPointEvidenceGap"] = sellingPointGap
	}
	if recentProductHistory != nil {
		body["recentProductHistory"] = recentProductHistory.Range
	}
	if code == "SCHEDULE_COMMAND_REJECTED" {
		body["commandAccepted"] = false
	}
	if code == "CONTENT_POINTS_INSUFFICIENT" && points != nil {
		body["requiredMicropoints"] = strconv.FormatInt(points.RequiredMicropoints, 10)
	}
	if messageRejected {
		body["messageAccepted"] = false
	}
	var createRejected *aiworkbench.ConversationNotAcceptedError
	if (code == "NOT_FOUND" || code == "PROPOSAL_STALE") && errors.As(err, &createRejected) {
		body["conversationAccepted"] = false
	}
	c.JSON(status, body)
}

const workbenchResponseMaxBytes = 256 << 10

func workbenchReply(c *gin.Context, status int, value any) {
	workbenchReplyOrError(c, status, value, aiworkbench.ErrUnavailable)
}

func workbenchReplyOrError(c *gin.Context, status int, value any, replyErr error) {
	wire, err := json.Marshal(value)
	if err != nil || len(wire) > workbenchResponseMaxBytes {
		writeAIWorkbenchError(c, replyErr)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Data(status, "application/json; charset=utf-8", wire)
}

type workbenchMessageBody struct {
	CommerceGoalApproval          string                           `json:"commerceGoalApproval,omitempty"`
	CommerceGoalRouteRevision     string                           `json:"commerceGoalRouteRevision,omitempty"`
	ListingGoalMessageID          string                           `json:"listingGoalMessageId,omitempty"`
	CompleteMissing               bool                             `json:"completeMissing,omitempty"`
	PlainReply                    string                           `json:"plainReply,omitempty"`
	PrepareProductContent         bool                             `json:"prepareProductContent,omitempty"`
	RevisionTaskID                string                           `json:"revisionTaskId,omitempty"`
	RequestedSellingPointPosition *int                             `json:"requestedSellingPointPosition,omitempty"`
	RequestedSellingPointsCount   *int                             `json:"requestedSellingPointsCount,omitempty"`
	BudgetVersion                 string                           `json:"budgetVersion,omitempty"`
	RecentProductHistory          *aiworkbench.ProductHistoryRange `json:"recentProductHistory,omitempty"`
	UseRecentProjectHistory       bool                             `json:"useRecentProjectHistory,omitempty"`
	ShortDescriptionPilot         bool                             `json:"shortDescriptionPilot,omitempty"`
	TextSkill                     *aiworkbench.TextSkillSelection  `json:"textSkill,omitempty"`
	TaskSelection                 *aiworkbench.TaskSelection       `json:"taskSelection,omitempty"`
	StoreChoice                   *aiworkbench.StoreChoiceInput    `json:"storeChoice,omitempty"`
	Content                       string                           `json:"content"`
	OperationID                   string                           `json:"operationId"`
	TargetPlatform                string                           `json:"targetPlatform"`
	TemplateID                    string                           `json:"templateId,omitempty"`
	TemplateRevision              string                           `json:"templateRevision,omitempty"`
	KnowledgeBaseID               string                           `json:"knowledgeBaseId,omitempty"`
}

func (b workbenchMessageBody) input() aiworkbench.MessageInput {
	return aiworkbench.MessageInput{CommerceGoalApproval: b.CommerceGoalApproval, CommerceGoalRouteRevision: b.CommerceGoalRouteRevision, ListingGoalMessageID: b.ListingGoalMessageID, CompleteMissing: b.CompleteMissing, PlainReply: b.PlainReply, PrepareProductContent: b.PrepareProductContent, RequestedSellingPointsCount: b.RequestedSellingPointsCount, RevisionTaskID: b.RevisionTaskID, RequestedSellingPointPosition: b.RequestedSellingPointPosition, BudgetVersion: b.BudgetVersion, RecentProductHistory: b.RecentProductHistory, UseRecentProjectHistory: b.UseRecentProjectHistory, ShortDescriptionPilot: b.ShortDescriptionPilot, TextSkill: b.TextSkill, TaskSelection: b.TaskSelection, StoreChoice: b.StoreChoice, Content: b.Content, OperationID: b.OperationID,
		TargetPlatform: b.TargetPlatform, TemplateID: b.TemplateID,
		TemplateRevision: b.TemplateRevision, KnowledgeBaseID: b.KnowledgeBaseID}
}

type workbenchProposalCard struct {
	EstimatedMicropoints  string                     `json:"estimatedMicropoints,omitempty"`
	MaximumMicropoints    string                     `json:"maximumMicropoints,omitempty"`
	ShortDescriptionPilot bool                       `json:"shortDescriptionPilot,omitempty"`
	SelectedStoreID       string                     `json:"selectedStoreId,omitempty"`
	SelectedStoreName     *string                    `json:"selectedStoreName,omitempty"`
	BusinessScope         *aiworkbench.ScopeView     `json:"businessScope,omitempty"`
	Kind                  string                     `json:"kind"`
	TaskSelection         *aiworkbench.TaskSelection `json:"taskSelection,omitempty"`
	ExecutionProfileReady bool                       `json:"executionProfileReady"`
	MaximumSteps          int                        `json:"maximumSteps,omitempty"`
	MaximumModelCalls     int                        `json:"maximumModelCalls,omitempty"`
	MaximumRuntimeSeconds int64                      `json:"maximumRuntimeSeconds,omitempty"`
	ExecutionMode         agent.ExecutionMode        `json:"executionMode,omitempty"`
	ModeRevision          string                     `json:"modeRevision,omitempty"`
	ModeUnavailableReason string                     `json:"modeUnavailableReason,omitempty"`
	ID                    string                     `json:"id"`
	ConfirmedTaskID       string                     `json:"confirmedTaskId,omitempty"`
	Digest                string                     `json:"digest"`
	SourceSequence        uint64                     `json:"sourceSequence"`
	GoalSummary           string                     `json:"goalSummary"`
	SellingPointPosition  int                        `json:"sellingPointPosition,omitempty"`
	SellingPointsCount    int                        `json:"sellingPointsCount,omitempty"`
	UserRequirements      []string                   `json:"userRequirements,omitempty"`
	OperationID           string                     `json:"operationId,omitempty"`
	ProductKey            string                     `json:"productKey,omitempty"`
	TargetPlatform        string                     `json:"targetPlatform,omitempty"`
	TemplateID            string                     `json:"templateId,omitempty"`
	TemplateRevision      string                     `json:"templateRevision,omitempty"`
	KnowledgeBaseID       string                     `json:"knowledgeBaseId,omitempty"`
	ProviderID            string                     `json:"providerId,omitempty"`
	ModelID               string                     `json:"modelId,omitempty"`
	MaximumTokens         int64                      `json:"maximumTokens,omitempty"`
	UsageOnly             bool                       `json:"usageOnly,omitempty"`
	MaximumCostMicros     int64                      `json:"maximumCostMicros,omitempty"`
	Currency              string                     `json:"currency,omitempty"`
	HumanReviewRequired   bool                       `json:"humanReviewRequired"`
	DetailsAvailable      bool                       `json:"detailsAvailable"`
	TitleProfileReady     bool                       `json:"titleProfileReady"`
	ExecutionAuthorized   bool                       `json:"executionAuthorized"`

	ContentVerificationState string `json:"contentVerificationState,omitempty"`
}

func (a *aiWorkbenchApplication) proposalCard(ctx context.Context, p aiworkbench.ExecutionProposal) workbenchProposalCard {
	card := workbenchProposalCard{ID: p.ID, Digest: p.Digest, SourceSequence: p.SourceSequence,
		Kind: p.Kind, GoalSummary: p.GoalSummary, HumanReviewRequired: true}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || a.agent == nil || !a.agent.workbenchKind(p.Kind) {
		return card
	}
	binding, err := a.agent.workbenchProposalBinding(ctx, i, p)
	if err != nil || binding.ProductKey != p.ProductKey || binding.CatalogVersion != p.CatalogVersion || binding.PublicationID != p.PublicationID {
		return card
	}
	card.DetailsAvailable = true
	card.TaskSelection = p.Selection()
	_, executionErr := a.agent.freshIdentity(ctx)
	card.ExecutionAuthorized = executionErr == nil
	card.ModeUnavailableReason = "EXECUTION_MODE_NOT_FROZEN"
	if _, err := agentconfig.ParseModeRevision(p.ObservedModeRevision); err == nil {
		card.ModeRevision = p.ObservedModeRevision
		mode, err := a.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}, a.agent.modeSubject())
		if err == nil && mode.Revision == p.ObservedModeRevision {
			card.ExecutionMode = mode.Mode
			card.ModeUnavailableReason = ""
		} else {
			card.ModeUnavailableReason = "EXECUTION_MODE_CHANGED"
		}
	}
	if card.ModeUnavailableReason != "" {
		card.ExecutionAuthorized = false
	}
	card.OperationID, card.ProductKey, card.TargetPlatform = p.OperationID, p.ProductKey, p.TargetPlatform
	card.TemplateID, card.TemplateRevision, card.KnowledgeBaseID = p.TemplateID, p.TemplateRevision, p.KnowledgeBaseID
	model, modelErr := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	profile := model.Profile
	card.UsageOnly = modelErr == nil && profile.BillingMode == aicapability.ModelUsageOnly
	if p.UsesNativeContentExecution() {
		return a.nativeContentProposalCard(ctx, p, i, profile, card)
	}
	if retired, err := a.retiredLegacyContent(ctx, p.Scope, p.WorkbenchContextRef, p.ContextKind, p.ContentSelection); retired || err != nil {
		card.ExecutionAuthorized = false
		card.ModeUnavailableReason = "PLANNING_FORMAT_RETIRED"
		return card
	}
	expectedLimits := a.agent.config.Limits
	if modelErr == nil {
		card.SellingPointsCount = p.ContentSelection.SellingPointsCount
		card.SellingPointPosition = p.ContentSelection.SellingPointPosition
		if card.SellingPointsCount == 0 && agentconfig.BailianProjectSellingPointsPolicyForPrompt(profile.PromptVersion) == profile.AdapterPolicyVersion {
			card.SellingPointsCount = aicapability.BailianShortSellingPointsCount(profile.AdapterPolicyVersion)
		}
		if aicapability.IsProjectSellingPointsContentPrompt(profile.PromptVersion) {
			if profile.PromptVersion == aicapability.ProjectSellingPointsContentPromptVersion && p.WorkbenchContextRef.Contract == agent.WorkbenchProductTaskContextContract {
				identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
				input, err := a.agent.authorizedContentWorkbenchInput(ctx, identity, p.WorkbenchContextRef)
				if requirements, ok := input.(aiworkbench.ProductTaskContext); err == nil && ok {
					card.UserRequirements = requirements.UserRequirements
				}
			}
		}
		if card.SellingPointsCount != 0 && card.ExecutionMode != agent.ModeDefault {
			card.ExecutionAuthorized = false
		}
		card.ShortDescriptionPilot = profile.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion
		var pilotErr error
		if card.ShortDescriptionPilot {
			expectedLimits = descriptionPilotLimits(expectedLimits)
			ctx, pilotErr = a.descriptionPilotProposalContext(ctx, i, p)
			if card.ExecutionMode != agent.ModeDefault {
				card.ExecutionAuthorized = false
			}
		}
		if !profile.IsConfirmedChatVerification() && model.Capacity.UsesEstimate() && model.MaximumMicropoints > 0 {
			card.EstimatedMicropoints = strconv.FormatInt(model.EstimatedMicropoints, 10)
			card.MaximumMicropoints = strconv.FormatInt(model.MaximumMicropoints, 10)
		}
		if !card.UsageOnly {
			card.MaximumCostMicros, _ = profile.MaximumCost()
		}
		card.ProviderID, card.ModelID, card.Currency = profile.ProviderID, profile.ModelID, profile.Currency
		card.MaximumTokens = profile.MaximumPromptTokens + profile.MaximumCompletionTokens
		if profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy {
			binding := agent.Binding{ContextKind: p.ContextKind, ContextID: p.OperationID, ProductKey: p.ProductKey,
				CatalogVersion: p.CatalogVersion, PublicationID: p.PublicationID, TargetPlatform: p.TargetPlatform}
			actor := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
			version, err := a.agent.checkConfirmedSellingPointEvidence(ctx, actor, binding, p.ContentSelection, model.Version, false)
			if err != nil || version == "" {
				card.ExecutionAuthorized = false
			} else {
				ctx = withConfirmedChatSellingPoints(ctx, actor, binding, version)
			}
		}
		if profile.IsConfirmedChatVerification() {
			card.ContentVerificationState = "unavailable"
			card.ExecutionAuthorized = false
		} else if governed.IsBailianContentVerificationPolicy(profile.AdapterPolicyVersion) {
			card.ContentVerificationState = "unavailable"
			quoteOnly, scopeErr := a.independentQuoteConversation(ctx, p.Scope, p.ConversationID)
			if scopeErr == nil && quoteOnly {
				card.ContentVerificationState = "quote_only"
				card.ExecutionAuthorized = false
			} else {
				card.ExecutionProfileReady = card.ExecutionAuthorized && a.contentVerificationProposalReady(ctx, p, model)
			}
		} else if pilotErr == nil && a.agent.selectTitleProfile != nil && i.TenantID == p.Scope.OrganizationID && i.UserID == p.Scope.ActorID {
			current, currentErr := a.agent.currentWorkbenchExecutionProfile(ctx, p.Scope.OrganizationID, profile.PromptVersion, p.WorkbenchContextRef, agentconfig.ContentPurpose(p.ContentSelection))
			card.ExecutionProfileReady = currentErr == nil && current.Validate() == nil && current == profile
			if card.ExecutionProfileReady && model.Capacity != (aicapability.TextCapacityEvidence{}) {
				capacity, err := a.agent.dynamicContentCapacity(ctx, p.Scope.OrganizationID, profile, agentconfig.ContentPurpose(p.ContentSelection))
				card.ExecutionProfileReady = err == nil && capacity == model.Capacity
			}
			if aicapability.IsProjectSellingPointsContentPrompt(profile.PromptVersion) && len(card.UserRequirements) == 0 {
				card.ExecutionProfileReady = false
			}
			card.TitleProfileReady = p.Kind == aiworkbench.TitleTaskKind && card.ExecutionProfileReady
		}
	}
	if p.Kind == aiworkbench.ContentTaskKind {
		var budgetVersion string
		if !card.ShortDescriptionPilot && !p.WorkbenchContextRef.Absent() && card.ExecutionAuthorized {
			var limitsErr error
			var planning aicapability.TextProfileSnapshot
			expectedLimits, planning, limitsErr = a.proposalGenerationLimits(ctx, p)
			budgetVersion = planning.Version
			if limitsErr != nil {
				card.ExecutionAuthorized = false
				card.ModeUnavailableReason = "EXECUTION_LIMITS_CHANGED"
			}
		}
		displayLimits := p.ExecutionLimits
		if card.ExecutionAuthorized && (budgetVersion == aicapability.WorkbenchTaskBudgetVersion || aicapability.IsWorkbenchDirectContentBudget(budgetVersion)) {
			displayLimits = expectedLimits
		}
		card.MaximumTokens = displayLimits.Tokens
		if !card.UsageOnly {
			card.MaximumCostMicros = displayLimits.CostMicros
			card.Currency = displayLimits.Currency
		}
		card.MaximumSteps = displayLimits.Steps
		card.MaximumModelCalls = displayLimits.ModelCalls
		card.MaximumRuntimeSeconds = int64(displayLimits.Runtime / time.Second)
		if card.ExecutionAuthorized && !p.MatchesExecutionLimits(expectedLimits, budgetVersion) {
			card.ExecutionAuthorized = false
			card.ModeUnavailableReason = "EXECUTION_LIMITS_CHANGED"
		}
	}
	if card.ContentVerificationState != "" && card.ExecutionProfileReady && card.ExecutionAuthorized {
		card.ContentVerificationState = "ready"
	}
	return card
}

func aiWorkbenchRoutes(a *aiWorkbenchApplication) []httproute.Descriptor {
	return aiWorkbenchRouteDescriptors(a, a != nil && a.shopTitleReceipts)
}

// Keep descriptor construction usable for startup contract checks without an application.
func aiWorkbenchRouteDescriptors(a *aiWorkbenchApplication, shopTitleReceipts bool) []httproute.Descriptor {
	type routeSpec struct {
		method, path, permission, action string
		timeout                          time.Duration
	}
	specs := []routeSpec{
		{"GET", workbenchChatBase + "/project-plans", authz.PermissionWorkbenchChatUse, "project-plan-readiness", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/project-plans", authz.PermissionWorkbenchChatRead, "project-plan-list", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/project-plans/:request_id", authz.PermissionWorkbenchChatRead, "project-plan-read", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/project-plans", authz.PermissionWorkbenchChatUse, "project-plan-generate", 2 * time.Minute},
		{"GET", workbenchChatBase + "/image-questions", authz.PermissionWorkbenchChatUse, "image-question-readiness", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/image-questions", authz.PermissionWorkbenchChatUse, "image-question-submit", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/image-questions/receipt", authz.PermissionWorkbenchChatUse, "image-question-receipt", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/messages/:message_id/images/:index", authz.PermissionWorkbenchChatRead, "image-question-attachment", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/public-search", authz.PermissionWorkbenchChatRead, "public-search", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/public-search/:key", authz.PermissionWorkbenchChatRead, "public-search", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/public-search", authz.PermissionWorkbenchChatUse, "public-search", 25 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/turns", authz.PermissionWorkbenchChatUse, "chat-turn-submit", 2 * time.Minute},
		{"GET", workbenchChatBase + "/:conversation_id/turns/:turn_key", authz.PermissionWorkbenchChatRead, "chat-turn-read", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/turns/:turn_key/recover", authz.PermissionWorkbenchChatUse, "chat-turn-recover", 2 * time.Minute},
		{"GET", workbenchChatBase + "/skill-authoring", authz.PermissionWorkbenchChatUse, "skill-authoring-catalog", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/skill-authoring", authz.PermissionWorkbenchChatRead, "skill-authoring-list", 15 * time.Second},

		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/:authoring_key/start", authz.PermissionWorkbenchChatUse, "skill-authoring-start", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/:authoring_key/recover-generation", authz.PermissionWorkbenchChatUse, "skill-authoring-recover-generation", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/validate", authz.PermissionWorkbenchChatUse, "skill-authoring-validate", 15 * time.Second},

		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/:authoring_key/save", authz.PermissionWorkbenchChatUse, "skill-authoring-save", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/:authoring_key/save-package", authz.PermissionWorkbenchChatUse, "skill-authoring-save-package", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/skill-authoring/:authoring_key/recover-save", authz.PermissionWorkbenchChatUse, "skill-authoring-save-recover", 15 * time.Second},
		{"GET", workbenchSubjectBase + "/:context_kind/:context_id", authz.PermissionWorkbenchChatUse, "subject-read", 15 * time.Second},
		{"GET", workbenchChatBase + "/scopes", authz.PermissionWorkbenchChatRead, "scope-options", 15 * time.Second},
		{"GET", workbenchChatBase, authz.PermissionWorkbenchChatRead, "list-conversations", 15 * time.Second},
		{"POST", workbenchChatBase, authz.PermissionWorkbenchChatUse, "create", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id", authz.PermissionWorkbenchChatRead, "get-conversation", 15 * time.Second},
		{"PATCH", workbenchChatBase + "/:conversation_id", authz.PermissionWorkbenchChatUse, "metadata", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/listing", authz.PermissionWorkbenchChatRead, "listing-reference", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/own-product-intakes", authz.PermissionWorkbenchChatUse, "own-intake-open", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id", authz.PermissionWorkbenchChatRead, "own-intake-read", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id", authz.PermissionWorkbenchChatUse, "own-intake-save", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id/proposal", authz.PermissionWorkbenchChatUse, "own-intake-proposal", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id/shopify-preview", authz.PermissionWorkbenchChatUse, "own-intake-shopify-preview", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id/continue", authz.PermissionWorkbenchChatUse, "own-intake-continue", 2 * time.Minute},
		{"GET", chatProductGalleryRoute + "", authz.PermissionWorkbenchChatRead, "chat-gallery-overview", 30 * time.Second},
		{"GET", chatProductGalleryRoute + "/actions/:action_id", authz.PermissionWorkbenchChatRead, "chat-gallery-status", 30 * time.Second},
		{"POST", chatProductGalleryRoute + "/preview", authz.PermissionWorkbenchChatUse, "chat-gallery-preview", 30 * time.Second},
		{"POST", chatProductGalleryRoute + "/confirm", authz.PermissionWorkbenchChatUse, "chat-gallery-confirm", 30 * time.Second},
		{"POST", chatProductGalleryRoute + "/storyboard-confirm", authz.PermissionWorkbenchChatUse, "chat-gallery-storyboard-confirm", 30 * time.Second},
		{"POST", chatProductGalleryRoute + "/actions/:action_id/recover", authz.PermissionWorkbenchChatUse, "chat-gallery-recover", 30 * time.Second},
		{"POST", chatProductGalleryRoute + "/actions/:action_id/retire-outline", authz.PermissionWorkbenchChatUse, "chat-gallery-retire-outline", 30 * time.Second},
		{"GET", chatProductGalleryRoute + "/actions/:action_id/image/:slot", authz.PermissionWorkbenchChatRead, "chat-gallery-image", 30 * time.Second},
		{"GET", chatProductGalleryRoute + "/actions/:action_id/origin/:slot", authz.PermissionWorkbenchChatRead, "chat-gallery-origin", 10 * time.Second},
		{"GET", chatProductGalleryRoute + "/actions/:action_id/zip", authz.PermissionWorkbenchChatRead, "chat-gallery-zip", 30 * time.Second},
		{"PATCH", workbenchChatBase + "/:conversation_id/listing", authz.PermissionWorkbenchChatUse, "listing-reference", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/recheck", authz.PermissionWorkbenchChatUse, "listing-recheck", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/originals", authz.PermissionWorkbenchChatRead, "listing-goal-image-originals", 30 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/adopt-original", authz.PermissionWorkbenchChatUse, "listing-goal-image-adopt-original", 30 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/status", authz.PermissionWorkbenchChatRead, "listing-goal-image-status", 30 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/prepare", authz.PermissionWorkbenchChatUse, "listing-goal-image-prepare", 30 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/confirm", authz.PermissionWorkbenchChatUse, "listing-goal-image-confirm", 30 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/image/approve", authz.PermissionWorkbenchChatUse, "listing-goal-image-approve", 30 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/selection", authz.PermissionWorkbenchChatRead, "listing-goal-read", time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/listing/goals/:message_id/selection", authz.PermissionWorkbenchChatUse, "listing-goal-select", 15 * time.Second},
		{"GET", workbenchChatBase + "/:conversation_id/listing/messages/:message_id", authz.PermissionWorkbenchChatRead, "message-listing", time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/listing/messages/:message_id", authz.PermissionWorkbenchChatUse, "message-listing-bind", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/listing/messages/:message_id/:listing_action", authz.PermissionWorkbenchChatUse, "message-listing-action", 2 * time.Minute},
		{"GET", workbenchChatBase + "/:conversation_id/plain-replies/:message_key", authz.PermissionWorkbenchChatRead, "plain-reply-read", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/messages", authz.PermissionWorkbenchChatUse, "message", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/messages/receipt", authz.PermissionWorkbenchChatUse, "message-receipt", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/intent", authz.PermissionWorkbenchChatUse, "store-route", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/store-overview", authz.PermissionWorkbenchChatUse, "store-overview", 15 * time.Second},
		{"POST", workbenchChatBase + "/:conversation_id/proposals/:proposal_id/confirm", authz.PermissionWorkbenchChatUse, "confirm", 2 * time.Minute},
		{"POST", workbenchChatBase + "/:conversation_id/proposals/:proposal_id/confirm/receipt", authz.PermissionWorkbenchChatUse, "confirm-receipt", 15 * time.Second},
		{"POST", workbenchTaskBase + "/cockpit-metrics", authz.PermissionWorkbenchTaskRead, "task-cockpit-metrics", 12 * time.Second},
		{"GET", workbenchTaskBase + "/scopes", authz.PermissionWorkbenchTaskRead, "task-scope-options", 15 * time.Second},
		{"GET", workbenchTaskBase, authz.PermissionWorkbenchTaskRead, "list-tasks", 15 * time.Second},
		{"GET", workbenchTaskDetail, authz.PermissionWorkbenchTaskRead, "get-task", 15 * time.Second},
		{"POST", workbenchTaskBase + "/:task_id/start", authz.PermissionWorkbenchAgentUse, "task-start", 2 * time.Minute},
		{"POST", workbenchTaskBase + "/:task_id/resume", authz.PermissionWorkbenchAgentUse, "task-resume", 2 * time.Minute},
		{"POST", workbenchTaskRestoreCopy, authz.PermissionWorkbenchAgentUse, "task-restore-copy", 30 * time.Second},
		{"POST", workbenchTaskRestoreCopyReceipt, authz.PermissionWorkbenchAgentUse, "task-restore-copy-receipt", 30 * time.Second},
		{"POST", workbenchTaskReview, authz.PermissionWorkbenchAgentUse, "task-review", 2 * time.Minute},
		{"POST", workbenchTaskReviewReceipt, authz.PermissionWorkbenchAgentUse, "task-review-receipt", 30 * time.Second},
	}
	if shopTitleReceipts {
		path := workbenchChatBase + "/:conversation_id/title-receipts"
		specs = append(specs,
			routeSpec{"GET", path, authz.PermissionWorkbenchTaskRead, "shop-title-receipts", 8 * time.Second},
			routeSpec{"GET", path + "/:task_id", authz.PermissionWorkbenchTaskRead, "shop-title-receipt", 8 * time.Second},
		)
	}
	routes := make([]httproute.Descriptor, 0, len(specs))
	for _, spec := range specs {
		spec := spec
		routes = append(routes, httproute.Descriptor{Method: spec.method, Path: spec.path,
			Module: "ai-workbench", Permission: spec.permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity,
			OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: spec.timeout,
			Handler: func(c *gin.Context) {
				if a == nil {
					writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
					return
				}
				bind := a.bind
				if (spec.action == "list-tasks" || spec.action == "get-task") && a.imageRuntime != nil {
					if identity, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context()); ok && !a.ordinaryTaskAdmission(identity.TenantID) {
						bind = a.bindImageTaskRead
					}
				}
				ctx, scope, err := bind(c, spec.permission)
				if err != nil {
					if (spec.action == "shop-title-receipts" || spec.action == "shop-title-receipt") && errors.Is(err, review.ErrForbidden) {
						err = aiworkbench.ErrNotFound
					}
					writeAIWorkbenchError(c, err)
					return
				}
				switch spec.action {
				case "create", "message", "store-route", "chat-turn-submit", "confirm", "confirm-receipt":
					if expected := c.Request.Header.Values("X-Expected-Member-ID"); len(expected) != 0 {
						identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
						if !ok || len(expected) != 1 || expected[0] == "" || expected[0] != identity.EffectiveMemberID {
							writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
							return
						}
					}
				}
				if conversation := c.Param("conversation_id"); c.Request.Method == http.MethodPost && acquisitionHTTPUUID(conversation) && spec.action != "message" && spec.action != "confirm" {
					quoteOnly, err := a.independentQuoteConversation(ctx, scope, conversation)
					if err != nil {
						writeAIWorkbenchError(c, err)
						return
					}
					if quoteOnly {
						writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
						return
					}
				}
				if conversation := c.Param("conversation_id"); c.Request.Method == http.MethodPost && acquisitionHTTPUUID(conversation) &&
					spec.action != "message" && spec.action != "confirm" {
					trial, err := a.isContentVerificationSuccessor(ctx, scope, conversation)
					if err != nil || trial {
						writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
						return
					}
				}
				if a.conversationOnly && (spec.action == "message" && !a.dynamicCommerceChat(scope.OrganizationID) || spec.action == "confirm" || spec.action == "confirm-receipt" || strings.HasPrefix(spec.action, "task-")) {
					writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
					return
				}
				if c.Request.Method == http.MethodGet && workbenchEmptyBody(c) != nil {
					writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
					return
				}
				switch spec.action {
				case "project-plan-readiness", "project-plan-list", "project-plan-read", "project-plan-generate":
					if err := a.serveProjectPlans(c, ctx, scope, spec.action); err != nil {
						writeAIWorkbenchError(c, err)
					}
				case "image-question-readiness":
					a.chatImageReadiness(c, ctx, scope)
				case "image-question-submit":
					a.postChatImages(c, ctx, scope)
				case "image-question-receipt":
					a.readChatImageReceipt(c, ctx, scope)
				case "image-question-attachment":
					a.readChatImage(c, ctx, scope)
				case "public-search":
					a.publicSearch(c, ctx, scope)
				case "chat-turn-submit", "chat-turn-read", "chat-turn-recover":
					a.chatTurn(c, ctx, scope, spec.action)
				case "skill-authoring-catalog", "skill-authoring-list", "skill-authoring-start", "skill-authoring-recover-generation", "skill-authoring-validate", "skill-authoring-save", "skill-authoring-save-package", "skill-authoring-save-recover":
					a.skillAuthoring(c, ctx, scope, spec.action)
				case "subject-read":
					a.readTaskSubject(c, ctx, scope)
				case "scope-options", "task-scope-options":
					a.scopeOptions(c, ctx, scope, spec.action == "task-scope-options")
				case "list-conversations":
					a.listConversations(c, ctx, scope)
				case "create":
					a.createConversation(c, ctx, scope)
				case "get-conversation":
					a.getConversation(c, ctx, scope)
				case "listing-reference":
					a.listingReference(c, ctx, scope)
				case "listing-recheck":
					a.openStoppedShopifyRecheck(c, ctx, scope)
				case "chat-gallery-overview", "chat-gallery-status", "chat-gallery-preview", "chat-gallery-confirm", "chat-gallery-storyboard-confirm", "chat-gallery-recover", "chat-gallery-retire-outline", "chat-gallery-image", "chat-gallery-origin", "chat-gallery-zip":
					a.productGallery(c, ctx, scope, spec.action)
				case "own-intake-open", "own-intake-read", "own-intake-proposal", "own-intake-shopify-preview", "own-intake-save", "own-intake-continue":
					a.ownProductIntake(c, ctx, scope, spec.action)
				case "listing-goal-image-originals", "listing-goal-image-adopt-original", "listing-goal-image-status", "listing-goal-image-prepare", "listing-goal-image-confirm", "listing-goal-image-approve":
					a.listingGoalImage(c, ctx, scope, strings.TrimPrefix(spec.action, "listing-goal-image-"))
				case "listing-goal-read", "listing-goal-select":
					a.listingGoal(c, ctx, scope)
				case "message-listing", "message-listing-bind", "message-listing-action":
					a.messageListing(c, ctx, scope, spec.action)
				case "metadata":
					a.changeConversation(c, ctx, scope)
				case "plain-reply-read":
					a.readPlainReply(c, ctx, scope)
				case "message":
					a.postMessage(c, ctx, scope)
				case "message-receipt":
					a.readMessageReceipt(c, ctx, scope)
				case "store-route":
					a.postStoreRoute(c, ctx, scope)
				case "store-overview":
					a.postExplicitStoreOverview(c, ctx, scope)
				case "confirm", "confirm-receipt":
					a.confirmProposal(c, ctx, scope, spec.action == "confirm-receipt")
				case "shop-title-receipts", "shop-title-receipt":
					a.readShopTitleReceipts(c, ctx, scope)
				case "list-tasks":
					a.listTasks(c, ctx, scope)
				case "task-cockpit-metrics":
					a.taskCockpitMetrics(c, ctx, scope)
				case "get-task":
					a.getTask(c, ctx, scope)
				case "task-restore-copy", "task-restore-copy-receipt":
					a.restoreCopy(c, ctx, scope, spec.action == "task-restore-copy-receipt")
				case "task-start", "task-resume", "task-review", "task-review-receipt":
					a.taskAction(c, ctx, scope, spec.action)
				}
			}})
	}
	return append(routes, aiWorkbenchScheduleRoutes(a)...)
}

// GeneralComposeAvailable describes the installed general Chat entry, not a
// model's current eligibility or authority to dispatch. Those are resolved on
// the conversation read and again by the original send path.
func (m aiWorkbenchModule) GeneralComposeAvailable(org string) bool {
	return m.application != nil && (m.application.plainReplyEnabled(org) || m.application.dynamicCommerceChat(org))
}

// State only inspects the authorized current purpose; no provider qualification,
// key reads or preparation. A selection-read failure cannot imply unselected.
func (m aiWorkbenchModule) CommerceRouteState(ctx context.Context, org string) string {
	a := m.application
	if a == nil || !a.retainedFullCommerce || !a.admittedOrganization(org) {
		return ""
	}
	selected, err := a.retainedCommerceSelection(ctx, org)
	if err != nil {
		return "UNAVAILABLE"
	}
	if selected {
		return "SELECTED"
	}
	return "UNSELECTED"
}

func (m aiWorkbenchModule) ExecutionKind() string {
	if m.application == nil || m.application.agent == nil {
		return ""
	}
	if m.application.agent.workbenchKind(aiworkbench.ContentTaskKind) {
		return aiworkbench.ContentTaskKind
	}
	if m.application.agent.workbenchKind(aiworkbench.TitleTaskKind) {
		return aiworkbench.TitleTaskKind
	}
	return ""
}
func (m aiWorkbenchModule) ExecutionReadiness(ctx context.Context, org string) string {
	if m.ExecutionKind() == aiworkbench.ContentTaskKind && m.application.agent.titleRoutes != nil {
		return string(m.application.agent.contentReadiness(ctx, org))
	}
	return m.TitleReadiness(ctx, org)
}
