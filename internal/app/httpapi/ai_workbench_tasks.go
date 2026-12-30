package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

// The original task owns the fields and language. Only the new product
// version and execution-only constraints belong in the return projection.
type appliedContentChoice struct {
	Subject            aiworkbench.Subject `json:"subject"`
	Route              string              `json:"route"`
	SellingPointsCount int                 `json:"sellingPointsCount,omitempty"`
}

type workbenchTaskOrigin struct {
	MessageID      string                `json:"messageId"`
	Before         uint64                `json:"before"`
	ResumeOwnTitle bool                  `json:"resumeOwnTitle,omitempty"`
	AppliedContent *appliedContentChoice `json:"appliedContent,omitempty"`
}

// The proposal owns the original sequence. The task independently owns the
// message ID; both must agree before emitting a history cursor.
func taskChatOrigin(task aiworkbench.BusinessTask, proposal aiworkbench.ExecutionProposal) *workbenchTaskOrigin {
	if task.ScheduledOccurrenceID != "" || !acquisitionHTTPUUID(task.ConversationID) ||
		!acquisitionHTTPUUID(task.ProposalID) || !acquisitionHTTPUUID(task.SourceMessageID) ||
		task.ProposalDigest == "" || proposal.Digest != task.ProposalDigest || proposal.Scope != task.Scope ||
		proposal.ID != task.ProposalID || proposal.ConversationID != task.ConversationID ||
		proposal.SourceUserMessageID != task.SourceMessageID || proposal.SourceSequence == 0 ||
		proposal.SourceSequence >= (1<<53)-1 {
		return nil
	}
	return &workbenchTaskOrigin{MessageID: task.SourceMessageID, Before: proposal.SourceSequence + 1}
}

// Opening a message is weaker than restoring its product selection. A
// return requires a verified command and its original, unscheduled task.
func (a *aiWorkbenchApplication) contentReturnRoute(ctx context.Context, task aiworkbench.BusinessTask, p aiworkbench.ExecutionProposal, request agent.Request, view workbenchTaskView, member string) (string, error) {
	if view.ChatOrigin == nil || view.TaskSelection == nil || !view.ProductDetailsAvailable ||
		p.Kind != aiworkbench.ContentTaskKind || p.ContextKind != "own_product" ||
		!p.MatchesRequest(request) || !request.ScheduledSource.Absent() ||
		!task.WorkbenchContextRef.Valid() || task.WorkbenchContextRef != p.WorkbenchContextRef || request.WorkbenchContextRef != p.WorkbenchContextRef {
		return "", nil
	}
	authorized, err := a.scopeIdentity(ctx, task.Scope, authz.PermissionWorkbenchChatUse)
	if err != nil {
		return "", reviewHistoryError(err, nil)
	}
	selection := p.Selection()
	if selection == nil || *selection != *view.TaskSelection {
		return "", nil
	}
	if method := a.agent.nativeContentMethod(task.Scope.OrganizationID, p.ContentSelection); method.subjectKind == "own_product" &&
		(p.UsesNativeDescriptionExecution() || p.UsesNativeSellingPointsExecution()) != (method.isolated != nil || method.formal) {
		return "", nil
	}
	_, cmd, err := a.store.HistoryForCommand(authorized, task.Scope, task.WorkbenchContextRef.CommandKey)
	if err != nil || cmd.State != aiworkbench.PlanningComplete ||
		cmd.ScopeRef() != task.WorkbenchContextRef || cmd.MemberID != member || cmd.ConversationID != task.ConversationID ||
		cmd.UserMessageID != task.SourceMessageID || cmd.SourceSequence != p.SourceSequence ||
		cmd.ProposalID != task.ProposalID || cmd.AssistantMessageID != p.AssistantMessageID ||
		cmd.WorkScope.TaskSelection == nil || *cmd.WorkScope.TaskSelection != *selection {
		return "", nil
	}
	if cmd.PlannedOwnField() {
		return "planned", nil
	}
	if !cmd.MatchesDirectContentProposal(p) || aicapability.WorkbenchDirectEvidenceDigest(request.BudgetVersion) != "" {
		return "", nil
	}
	if p.ContentSelection.DescriptionOnly() || p.ContentSelection.TitleOnly() && cmd.WorkScope.RevisionTaskID != "" {
		// Direct descriptions and scoped title revisions have one-message receipts.
		f := cmd.FrozenScope
		if f.Scope.Kind != "general" || f.Scope.TrialQuoteOnly || f.StoreChoice != nil && f.StoreChoice.Kind != "none" ||
			!f.StoreChoice.Matches(cmd.WorkScope.StoreChoice) || cmd.WorkScope.PlainReply != "" {
			return "", nil
		}
		seq, err := a.store.AssistantSequence(authorized, task.Scope, p.ConversationID, p.AssistantMessageID)
		if err != nil || seq != p.SourceSequence+1 {
			return "", nil
		}
	} else if !cmd.HasDirectCopyHistory() {
		return "", nil
	}
	if field, err := a.store.ClaimedListingCopyProposal(authorized, task.Scope, p.WorkbenchContextRef, p.ID, p.Digest, request.Key); err != nil || field != nil {
		return "", nil
	}
	if p.UsesNativeDescriptionExecution() || p.UsesNativeSellingPointsExecution() {
		return "native", nil
	}
	return "direct", nil
}

// The task keeps its original selection. Only a separate, authorized receipt
// matching the current product head can suggest a new selection in Chat.
func (a *aiWorkbenchApplication) appliedContent(ctx context.Context, identity authidentity.AuthenticatedIdentity, view workbenchTaskView, request agent.Request, revision uint64, route string) (*appliedContentChoice, error) {
	r, err := a.agent.reviews.Get(ctx, view.ReviewID)
	if err != nil || r.ID != view.ReviewID || r.Revision != revision || r.State != "applied" || r.Owner != identity.UserID ||
		r.Execution == nil || r.Receipt == nil || r.Content == nil || r.Content.Selection != request.ContentSelection {
		return nil, reviewHistoryError(err, nil)
	}
	exec, receipt, base := r.Execution, r.Receipt, request.Binding
	if exec.Scope.OrganizationID != identity.TenantID || exec.Scope.ActorID != identity.UserID ||
		exec.RunID != view.AgentRunID || exec.RequestKey != request.Key || exec.Binding != base ||
		exec.WorkbenchContextRef != request.WorkbenchContextRef || exec.ContentSelection != request.ContentSelection ||
		r.Input.ProductKey != base.ProductKey || strconv.FormatUint(r.Input.BaseVersion, 10) != base.CatalogVersion ||
		receipt.ProposalID != r.ID || receipt.Actor != identity.UserID || receipt.Revision != r.Revision ||
		receipt.ProductVersion <= r.Input.BaseVersion {
		return nil, nil
	}
	// ResolveOwnSource validates the published lineage and collection access.
	current, err := a.agent.workbenchCurrentBinding(ctx, identity, base)
	if err != nil || current.ContextKind != base.ContextKind || current.ContextID != base.ContextID ||
		current.ProductKey != base.ProductKey || current.CatalogVersion != strconv.FormatUint(receipt.ProductVersion, 10) ||
		current.PublicationID != receipt.PublicationID {
		return nil, reviewHistoryError(err, nil)
	}
	count := 0
	if request.ContentSelection.SellingPoints {
		for _, v := range r.Content.After {
			if v.Field == "selling_points" {
				var points []string
				if json.Unmarshal([]byte(v.Value), &points) != nil {
					return nil, nil
				}
				count = len(points)
			}
		}
		if count == 0 {
			return nil, nil
		}
	}
	return &appliedContentChoice{
		Subject:            aiworkbench.Subject{Kind: current.ContextKind, ID: current.ContextID, CatalogVersion: current.CatalogVersion, PublicationID: current.PublicationID},
		Route:              route,
		SellingPointsCount: count,
	}, nil
}

type workbenchTaskView struct {
	UsageReceipts              []workbenchContentUsageReceipt `json:"usageReceipts,omitempty"`
	ChatOrigin                 *workbenchTaskOrigin           `json:"chatOrigin,omitempty"`
	ImageSourceKind            string                         `json:"imageSourceKind,omitempty"`
	ImageSource                *deliverySourceBody            `json:"imageSource,omitempty"`
	EstimatedUsage             *workbenchEstimatedUsage       `json:"estimatedUsage,omitempty"`
	HistoryUnavailable         bool                           `json:"historyUnavailable,omitempty"`
	SelectedStoreName          *string                        `json:"selectedStoreName,omitempty"`
	BusinessScope              *aiworkbench.ScopeView         `json:"businessScope,omitempty"`
	ScopeUnavailable           bool                           `json:"scopeUnavailable,omitempty"`
	Kind                       string                         `json:"kind"`
	TaskSelection              *aiworkbench.TaskSelection     `json:"taskSelection,omitempty"`
	ExecutionMode              agent.ExecutionMode            `json:"executionMode,omitempty"`
	ModeRevision               string                         `json:"modeRevision,omitempty"`
	ModeSnapshotRef            *agent.ModeSnapshotRef         `json:"modeSnapshotRef,omitempty"`
	PolicyAdoption             *review.PolicyProvenance       `json:"policyAdoption,omitempty"`
	ID                         string                         `json:"id"`
	ConversationID             string                         `json:"conversationId"`
	ProposalID                 string                         `json:"proposalId"`
	ScheduleID                 string                         `json:"scheduleId,omitempty"`
	ProjectExecutionState      string                         `json:"projectExecutionState,omitempty"`
	ProjectHref                string                         `json:"projectHref,omitempty"`
	ScheduledOccurrenceID      string                         `json:"scheduledOccurrenceId,omitempty"`
	Title                      string                         `json:"title"`
	GoalSummary                string                         `json:"goalSummary"`
	CreatedAt                  time.Time                      `json:"createdAt"`
	ProjectionAvailable        bool                           `json:"projectionAvailable"`
	State                      aiworkbench.TaskState          `json:"state,omitempty"`
	Reason                     string                         `json:"reason,omitempty"`
	MissingDescriptionEvidence []string                       `json:"missingDescriptionEvidence,omitempty"`
	CanStart                   bool                           `json:"canStart"`
	CanReconcile               bool                           `json:"canReconcile"`
	CanResume                  bool                           `json:"canResume"`
	CanReview                  bool                           `json:"canReview"`
	ProductDetailsAvailable    bool                           `json:"productDetailsAvailable"`
	OperationID                string                         `json:"operationId,omitempty"`
	ProductKey                 string                         `json:"productKey,omitempty"`
	TargetPlatform             string                         `json:"targetPlatform,omitempty"`
	AgentRunID                 string                         `json:"agentRunId,omitempty"`
	AgentPhase                 agent.Phase                    `json:"agentPhase,omitempty"`
	AgentRevision              string                         `json:"agentRevision,omitempty"`
	ProviderID                 string                         `json:"providerId,omitempty"`
	ModelID                    string                         `json:"modelId,omitempty"`
	Tokens                     int64                          `json:"tokens,omitempty"`
	EstimatedCostMicros        int64                          `json:"estimatedCostMicros,omitempty"`
	Currency                   string                         `json:"currency,omitempty"`
	UsageStatus                string                         `json:"usageStatus,omitempty"`
	ReviewID                   string                         `json:"reviewId,omitempty"`
	ReviewState                string                         `json:"reviewState,omitempty"`
	Knowledge                  *productKnowledgeDTO           `json:"knowledge,omitempty"`

	FailureFeedback        *workbenchTextFailureFeedback `json:"failureFeedback,omitempty"`
	MissingContentEvidence []string                      `json:"missingContentEvidence,omitempty"`
}

// A Task may execute only with the title route frozen at T1. Route resolution
// also checks current credential enablement, version, and endpoint identity.
func (a *productAgentApplication) frozenTitleProfileReady(ctx context.Context, scope agent.Scope, request agent.Request) bool {
	if a == nil || a.configuration == nil || a.selectTitleProfile == nil || request.ConfigurationSnapshotRef.Absent() {
		return false
	}
	snapshot, err := a.configuration.LoadSnapshot(ctx, scope, request.ConfigurationSnapshotRef)
	if err != nil || snapshot.Scope != scope || snapshot.ExecutionModelProfile.Validate() != nil {
		return false
	}
	ctx, err = a.descriptionPilotTaskContext(ctx, scope, request)
	if err != nil {
		return false
	}
	if snapshot.ExecutionModelProfile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy {
		ctx, err = a.confirmedChatTaskContext(ctx, request)
		if err != nil {
			return false
		}
	}
	if method := a.nativeContentMethod(scope.OrganizationID, request.ContentSelection); request.RuntimeVersion.UsesNativeContentADK() && method.formal {
		current, _, err := method.readFormal(ctx, scope.OrganizationID)
		return err == nil && current == snapshot.ExecutionModelProfile
	}
	current, err := a.currentWorkbenchExecutionProfile(ctx, scope.OrganizationID, request.PromptVersion, request.WorkbenchContextRef, agentconfig.ContentPurpose(request.ContentSelection))
	if request.RuntimeVersion.UsesNativeContentADK() {
		if agentconfig.IsNativeTextWorkbenchPrompt(request.PromptVersion) {
			current = nativeTextExecutionProfile(current, request.PromptVersion)
		} else {
			current = nativeTitleExecutionProfile(current)
		}
	}
	if err != nil || current.Validate() != nil || current != snapshot.ExecutionModelProfile {
		return false
	}
	if snapshot.DynamicTextCapacity == (aicapability.TextCapacityEvidence{}) {
		return true
	}
	capacity, err := a.dynamicContentCapacity(ctx, scope.OrganizationID, current, agentconfig.ContentPurpose(request.ContentSelection))
	return err == nil && capacity == snapshot.DynamicTextCapacity &&
		snapshot.TextAllocationVersion == aicapability.QualifiedTextAllocationV1
}

func (a *aiWorkbenchApplication) taskView(ctx context.Context, scope aiworkbench.Scope, task aiworkbench.BusinessTask, includeDetails bool) (workbenchTaskView, error) {
	return a.taskViewWithProjection(ctx, scope, task, includeDetails, nil, false)
}

// Chat has already read this exact task through the authorized projection
// reader. Keep the run, review identity and action checks on that same read.
func (a *aiWorkbenchApplication) taskViewWithProjection(ctx context.Context, scope aiworkbench.Scope, task aiworkbench.BusinessTask, includeDetails bool, snapshot *aiworkbench.AuthorizedTaskProjection, requireReview bool) (workbenchTaskView, error) {
	// Normal projections may omit inaccessible details. A Review command
	// needs an authoritative read before reporting a missing or stale receipt.
	accessErr := func(err error) error {
		if !requireReview || task.Kind != aiworkbench.ContentTaskKind {
			return nil
		}
		return reviewHistoryError(err, nil)
	}
	view := workbenchTaskView{Kind: task.Kind, ID: task.ID, ConversationID: task.ConversationID, ProposalID: task.ProposalID,
		Title: task.Title, GoalSummary: task.GoalSummary, CreatedAt: task.CreatedAt}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || task.Scope != scope {
		return workbenchTaskView{}, aiworkbench.ErrNotFound
	}
	if task.Kind == aiworkbench.ImageTaskKind {
		return a.imageDeliveryTaskView(ctx, scope, task)
	}
	if !task.WorkbenchContextRef.Absent() {
		f, err := a.authorizedFrozenScope(ctx, scope, task.WorkbenchContextRef, false)
		if err != nil {
			return workbenchTaskView{ID: task.ID, ScopeUnavailable: true}, accessErr(err)
		}
		scopeView, err := a.scopes.reader.View(ctx, scope, f.Scope)
		if err != nil {
			return workbenchTaskView{ID: task.ID, ScopeUnavailable: true}, accessErr(err)
		}
		view.BusinessScope = &scopeView
		if f.StoreChoice != nil {
			name := ""
			if f.StoreChoice.Store != nil {
				name = f.StoreChoice.Store.Name
			}
			view.SelectedStoreName = &name
		}
	}
	if err := a.authorizeTaskHistory(ctx, scope, task, identity); err != nil {
		return workbenchTaskView{ID: task.ID, Kind: task.Kind, CreatedAt: task.CreatedAt, Title: "相关商品当前不可访问", HistoryUnavailable: true}, accessErr(err)
	}
	var originProposal aiworkbench.ExecutionProposal
	if includeDetails && task.ScheduledOccurrenceID == "" && acquisitionHTTPUUID(task.SourceMessageID) &&
		acquisitionHTTPUUID(task.ConversationID) && acquisitionHTTPUUID(task.ProposalID) {
		if proposal, err := a.store.GetProposal(ctx, scope, task.ProposalID); err == nil {
			view.ChatOrigin = taskChatOrigin(task, proposal)
			originProposal = proposal
		}
	}
	if a.agent == nil || !a.agent.workbenchKind(task.Kind) {
		return view, nil
	}
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil || request.Key != task.ExecutionRequestKey {
		return workbenchTaskView{}, aiworkbench.ErrUnavailable
	}
	if !request.ScheduledSource.Absent() {
		view.ScheduleID = request.ScheduledSource.PlanID
		view.ScheduledOccurrenceID = task.ScheduledOccurrenceID
	}
	productErr := a.agent.workbenchAuthorizeBinding(ctx, identity, request.Binding)
	if err := accessErr(productErr); err != nil {
		return workbenchTaskView{}, err
	}
	if productErr == nil {
		view.ProductDetailsAvailable = true
		if task.Kind == aiworkbench.ContentTaskKind {
			view.TaskSelection = &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: request.Binding.ContextKind, ID: request.Binding.ContextID, CatalogVersion: request.Binding.CatalogVersion, PublicationID: request.Binding.PublicationID}, Capability: task.Kind, Parameters: request.ContentSelection.WithoutExecutionConstraints()}
		}
		view.OperationID, view.ProductKey, view.TargetPlatform = task.OperationID, task.ProductKey, task.TargetPlatform
	}
	if snapshot == nil {
		current, err := a.taskProjectionReader().Read(ctx, scope, task)
		if err != nil {
			return view, accessErr(err)
		}
		snapshot = &current
	}
	projection := snapshot
	found := projection.Run != nil
	var run agent.Record
	if found {
		run = *projection.Run
		view.AgentRunID, view.AgentPhase, view.AgentRevision = run.State.RunID, run.State.Phase, strconv.FormatUint(run.State.Revision, 10)
	}
	if projection.Review.ID != "" {
		view.ReviewID, view.ReviewState = projection.Review.ID, projection.Review.State
		view.PolicyAdoption = publicReviewPolicy(projection.Review.PolicyAdoption)
	}
	view.ProjectionAvailable, view.State, view.Reason = true, projection.State, projection.Reason
	frozen, freezeErr := a.agent.configuration.LoadSnapshot(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request.ConfigurationSnapshotRef)
	modeIdentity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: frozen.MemberID}
	if freezeErr == nil && request.ModeSnapshotRef.Valid() {
		mode, modeErr := a.agent.configuration.LoadModeSnapshot(ctx, modeIdentity, request.ModeSnapshotRef)
		if modeErr == nil {
			ref := mode.Ref()
			view.ExecutionMode, view.ModeRevision, view.ModeSnapshotRef = mode.Mode, mode.Revision, &ref
		}
	}
	executionIdentity, executionErr := a.agent.freshIdentity(ctx)
	if err := accessErr(executionErr); err != nil {
		return workbenchTaskView{}, err
	}
	if executionErr == nil && (task.Kind != aiworkbench.ContentTaskKind || task.AgentVersion == agentconfig.ContentAgentVersion) {
		runnable := request.RuntimeVersion != "" && !frozen.ExecutionModelProfile.IsConfirmedChatVerification()
		titleReady := true
		if runnable && (projection.CanStart || projection.CanResume) {
			titleReady = a.agent.frozenTitleProfileReady(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request)
			if !titleReady {
				view.Reason = "TITLE_PROFILE_UNAVAILABLE"
				if task.Kind == aiworkbench.ContentTaskKind {
					view.Reason = "EXECUTION_PROFILE_UNAVAILABLE"
				}
			}
		}
		view.CanStart = runnable && projection.CanStart && view.ProductDetailsAvailable && titleReady
		view.CanReconcile = projection.CanReconcile
		view.CanResume = runnable && projection.CanResume && view.ProductDetailsAvailable && titleReady &&
			!agentconfig.IsShortDescriptionPilotPrompt(request.PromptVersion)
		if !request.RuntimeVersion.UsesNativeContentADK() &&
			runnable && view.ProductDetailsAvailable && (projection.CanStart || projection.CanResume) {
			budgetErr := a.checkTaskBudgetStart(ctx, scope, request, projection.CanStart && !found)
			if errors.Is(budgetErr, errRetiredSellingPointsPlan) {
				view.CanStart, view.CanResume = false, false
				view.Reason = "PLANNING_FORMAT_RETIRED"
			} else if (view.CanStart || view.CanResume) && budgetErr != nil {
				view.CanStart, view.CanResume = false, false
				if errors.Is(budgetErr, aiworkbench.ErrProposalStale) && aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion) {
					view.Reason = "PLANNING_FORMAT_RETIRED"
				} else if errors.Is(budgetErr, aiworkbench.ErrProposalStale) {
					view.Reason = "BUDGET_CONFIRMATION_RETIRED"
				} else if errors.Is(budgetErr, aiworkbench.ErrRevisionMismatch) || errors.Is(budgetErr, aicapability.ErrTextBudgetInsufficient) {
					view.Reason = "EXECUTION_LIMITS_CHANGED"
				}
			}
		}
		if !request.RuntimeVersion.UsesNativeContentADK() && task.ScheduledOccurrenceID == "" && (view.CanStart || view.CanResume) {
			retired, err := a.retiredLegacyContent(ctx, scope, request.WorkbenchContextRef, request.Binding.ContextKind, request.ContentSelection)
			if retired || err != nil {
				view.CanStart, view.CanResume = false, false
				view.Reason = "EXECUTION_PROFILE_UNAVAILABLE"
			}
		}
		view.CanReview = projection.CanReview && view.ProductDetailsAvailable && found && agentRunReviewable(run.State)
		if view.CanReview && task.Kind == aiworkbench.ContentTaskKind && request.Binding.ContextKind == "own_product" {
			// A historical version is readable, but submission must still target
			// the same current binding required by performTaskAction.
			current, err := a.agent.workbenchCurrentBinding(ctx, executionIdentity, request.Binding)
			if e := accessErr(err); e != nil {
				return workbenchTaskView{}, e
			}
			view.CanReview = err == nil && current == request.Binding
		}
		_, modeErr := a.agent.configuration.CheckRegisteredTextExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}, request.ConfigurationSnapshotRef, request.ModeSnapshotRef)
		if freezeErr != nil || modeErr != nil {
			view.CanStart = false
			view.CanResume = false
			view.CanReview = false
			if view.CanReconcile == false && projection.State != aiworkbench.TaskCompleted {
				view.Reason = "EXECUTION_MODE_CHANGED"
			}
		}
	}
	if found && view.ChatOrigin != nil && freezeErr == nil && identity.EffectiveMemberID == frozen.MemberID && executionErr == nil {
		pending := view.State == aiworkbench.TaskWaitingConfirmation && (view.CanReview || view.ReviewState == "pending" && view.ReviewID != "")
		applied := view.State == aiworkbench.TaskCompleted && view.ReviewState == "applied" && view.ReviewID != ""
		if applied || pending && request.ContentSelection.TitleOnly() {
			route, routeErr := a.contentReturnRoute(ctx, task, originProposal, request, view, frozen.MemberID)
			if e := accessErr(routeErr); e != nil {
				return workbenchTaskView{}, e
			}
			if applied && route != "" {
				choice, err := a.appliedContent(ctx, executionIdentity, view, request, projection.Review.Revision, route)
				if e := accessErr(err); e != nil {
					return workbenchTaskView{}, e
				}
				view.ChatOrigin.AppliedContent = choice
			} else if pending && route == "planned" {
				view.ChatOrigin.ResumeOwnTitle = true
			}
		}
	}
	if view.BusinessScope != nil && view.BusinessScope.Scope.Kind == "project" {
		step, managed, bindingErr := a.store.ProjectStepForConversation(ctx, scope, task.ConversationID)
		if bindingErr != nil {
			view.CanStart, view.CanResume = false, false
		}
		if managed {
			if a.projectExecution != nil {
				state, err := a.projectExecution.ProjectRoundState(ctx, pc.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, step.ProjectID, step.RoundID)
				if err == nil {
					view.ProjectHref = "/workbench/ai/projects/" + step.ProjectID + "?roundId=" + step.RoundID
					view.ProjectExecutionState = state
				}
			}
			stopped, err := a.agent.store.ProjectExecutionStopped(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request)
			if err != nil || stopped {
				view.CanStart, view.CanResume = false, false
			}
			if stopped && (!found || run.State.Phase == agent.Interrupted) {
				view.Reason = "PROJECT_EXECUTION_STOPPED"
			}
			if stopped && view.ProjectHref != "" && view.ProjectExecutionState != pc.RoundStopping {
				view.ProjectExecutionState = pc.RoundStopped
			}
		}
	}
	// Knowledge is an independently protected owner projection. Loss of a
	// Product binding must neither hide readable citations nor authorize them.
	if found && includeDetails {
		if provenance, err := agentContextProvenance(run.State); err == nil {
			view.Knowledge = a.agent.projectKnowledge(ctx, provenance)
		}
	}
	if found && view.ProductDetailsAvailable {
		if includeDetails && run.State.Request.EstimatedTextApproval != "" && freezeErr == nil {
			identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			if ok && identity.EffectiveMemberID == frozen.MemberID {
				for _, observation := range run.State.History {
					if observation.InvocationID != "" {
						view.EstimatedUsage = a.estimatedUsage(ctx, identity, observation.InvocationID, aicapability.OperationProductContentDecision, run.State.RunID, "")
						break
					}
				}
			}
		}
		if includeDetails && freezeErr == nil && view.State == aiworkbench.TaskError && view.ProjectHref != "" {
			view.FailureFeedback = a.sellingPointsFailureFeedback(ctx, scope, run.State, frozen.MemberID)
		}
		if includeDetails && run.State.StopReason == agent.StopDescriptionEvidenceMissing {
			view.MissingDescriptionEvidence = run.State.Unresolved
		}
		if nativeTextNeedsEvidence(run.State) {
			view.CanResume = false
			view.Reason = "CONTENT_EVIDENCE_MISSING"
			if includeDetails {
				view.MissingContentEvidence = run.State.Unresolved
			}
		}
		if freezeErr == nil {
			view.ProviderID, view.ModelID = frozen.ExecutionModelProfile.ProviderID, frozen.ExecutionModelProfile.ModelID
			if frozen.ExecutionModelProfile.AdapterPolicyVersion == governed.BailianBuyerCopyVerificationPolicy &&
				frozen.MemberID == identity.EffectiveMemberID && run.State.Phase == agent.Interrupted &&
				run.State.Usage.ModelCalls == 1 && run.State.PendingInvocationID == "" && len(run.State.Unresolved) != 0 {
				view.CanStart, view.CanResume, view.CanReview = false, false, false
				if view.Reason != "PROJECT_EXECUTION_STOPPED" {
					view.Reason = "CONTENT_EVIDENCE_MISSING"
				}
				if includeDetails {
					view.MissingContentEvidence = run.State.Unresolved
				}
			}
		}
		view.Currency = run.State.Request.Limits.Currency
		native := request.RuntimeVersion.UsesNativeContentADK()
		uncertain := uncertainDecisionUsage(run.State)
		// Avoid a ledger scan on each poll of an active execution.
		recoverUsage := uncertain && projection.State == aiworkbench.TaskError && includeDetails
		if native && (includeDetails || view.CanResume) || recoverUsage {
			receiptIdentity, accessErr := executionIdentity, executionErr
			if includeDetails {
				receiptIdentity, accessErr = a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchTaskRead)
			}
			var receipts []workbenchContentUsageReceipt
			if accessErr == nil {
				receipts, accessErr = a.agent.readWorkbenchContentUsage(ctx, receiptIdentity, task, run)
			}
			if includeDetails {
				view.UsageReceipts = receipts
			}
			if native && view.CanResume && (accessErr != nil || !canResumeWorkbenchContent(run.State, receipts)) {
				view.CanResume = false
				view.Reason = "EXECUTION_OUTCOME_UNKNOWN"
			}
		}
		if uncertain {
			view.UsageStatus = "unknown"
		} else if run.State.PendingInvocationID != "" || run.State.StopReason == agent.StopUsageUnknown ||
			run.State.StopReason == agent.StopModelUnknown || run.State.Phase == agent.Running ||
			request.RuntimeVersion.UsesNativeContentADK() && run.State.StopReason == agent.StopExecutionOutcomeUnknown {
			view.UsageStatus = "unknown_reserved"
			if request.RuntimeVersion.UsesNativeContentADK() {
				view.UsageStatus = "unknown"
			}
		} else {
			view.UsageStatus = "observed"
			view.Tokens, view.EstimatedCostMicros = run.State.Usage.Tokens, run.State.Usage.CostMicros
		}
	}
	if task.ScheduledOccurrenceID == "" && (view.CanStart || view.CanResume) {
		if trial, err := a.independentQuoteConversation(ctx, scope, task.ConversationID); trial || err != nil {
			view.CanStart, view.CanResume = false, false
		}
	}
	return view, nil
}

// The expiry finalizer changes only the phase and reason. It cannot
// establish zero usage or an outstanding reservation. A script that ran
// after the model has its own receipt and does not erase known model usage.
func uncertainDecisionUsage(s agent.State) bool {
	return !s.Request.RuntimeVersion.UsesNativeContentADK() &&
		(s.Phase == agent.Running || s.StopReason == agent.StopExecutionOutcomeUnknown && s.ScriptReceipt == nil)
}

func (a *aiWorkbenchApplication) listTasks(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	query := c.Request.URL.Query()
	for name, values := range query {
		if len(values) != 1 || name != "limit" && name != "after" && name != "scopeKind" && name != "projectId" && name != "storeId" {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
	}
	onlyImages, _ := ctx.Value(imageTasksOnlyKey{}).(bool)
	if query.Has("scopeKind") {
		if !onlyImages {
			a.listScopedTasks(c, ctx, scope)
			return
		}
		if query.Get("scopeKind") != "all" && query.Get("scopeKind") != "unrecorded" {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		query.Del("scopeKind")
	}
	if len(query) > 2 || query.Has("projectId") || query.Has("storeId") || c.Query("after") != "" && !acquisitionHTTPUUID(c.Query("after")) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	limit, err := workbenchSize(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	list := a.store.ListTasks
	if onlyImages {
		list = a.store.ListImageTasks
	}
	tasks, next, err := list(ctx, scope, c.Query("after"), limit)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	views := make([]workbenchTaskView, 0, len(tasks))
	for _, task := range tasks {
		view, err := a.taskView(ctx, scope, task, false)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		if view.ScopeUnavailable {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		views = append(views, view)
	}
	workbenchReply(c, http.StatusOK, gin.H{"tasks": views, "next": next})
}

func (a *aiWorkbenchApplication) getTask(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("task_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	read := a.store.ReadTask
	if onlyImages, _ := ctx.Value(imageTasksOnlyKey{}).(bool); onlyImages {
		read = a.store.ReadImageTask
	}
	task, err := read(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	// List projections may omit details. A content detail read must not
	// turn a failed permission lookup into a missing task or hidden history.
	view, err := a.taskViewWithProjection(ctx, scope, task, true, nil, task.Kind == aiworkbench.ContentTaskKind)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if view.ScopeUnavailable {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"task": view})
}

func (a *aiWorkbenchApplication) taskAction(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	id := c.Param("task_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	task, err := a.store.GetTask(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if task.Kind == aiworkbench.ImageTaskKind {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if err := a.authorizeTaskHistory(ctx, scope, task, i); err != nil {
		if action != "task-review" && action != "task-review-receipt" {
			err = aiworkbench.ErrNotFound
		}
		writeAIWorkbenchError(c, err)
		return
	}
	if _, err := a.agent.freshIdentity(ctx); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	input := aiworkbench.TaskActionInput{TaskID: id, Key: key}
	switch action {
	case "task-start":
		input.Action = aiworkbench.TaskActionStart
	case "task-review", "task-review-receipt":
		input.Action = aiworkbench.TaskActionReview
	case "task-resume":
		input.Action = aiworkbench.TaskActionResume
	default:
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if input.Action != aiworkbench.TaskActionReview && task.ScheduledOccurrenceID == "" {
		if trial, err := a.independentQuoteConversation(ctx, scope, task.ConversationID); trial || err != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
			return
		}
	}
	if input.Action == aiworkbench.TaskActionResume {
		var body struct {
			Revision string `json:"revision"`
			Feedback string `json:"feedback"`
		}
		if workbenchJSON(c, &body) != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		input.Revision, err = strconv.ParseUint(body.Revision, 10, 64)
		if err != nil || input.Revision == 0 || strconv.FormatUint(input.Revision, 10) != body.Revision {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		input.Feedback = body.Feedback
	} else if workbenchEmptyBody(c) != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	var reconcileOnly, canReconcile bool
	if input.Action == aiworkbench.TaskActionStart || input.Action == aiworkbench.TaskActionResume {
		var request agent.Request
		if json.Unmarshal(task.ExecutionRequest, &request) != nil ||
			(input.Action == aiworkbench.TaskActionResume && request.RuntimeVersion == "") {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		reconcileOnly = request.RuntimeVersion == ""
		if !reconcileOnly && aicapability.WorkbenchDirectEvidenceDigest(request.BudgetVersion) != "" {
			frozen, err := a.agent.configuration.LoadSnapshot(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request.ConfigurationSnapshotRef)
			if err != nil {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			reconcileOnly = frozen.ExecutionModelProfile.IsConfirmedChatVerification()
			if reconcileOnly && input.Action == aiworkbench.TaskActionResume {
				writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
				return
			}
		}
		if reconcileOnly {
			if !task.WorkbenchContextRef.Absent() {
				if _, err := a.authorizedFrozenScope(ctx, scope, task.WorkbenchContextRef, false); err != nil {
					writeAIWorkbenchError(c, err)
					return
				}
			}
			projection, err := a.taskProjectionReader().Read(ctx, scope, task)
			if err != nil {
				writeAIWorkbenchError(c, err)
				return
			}
			canReconcile = projection.CanReconcile
		}
	}
	var receipt aiworkbench.TaskActionReceipt
	var replay bool
	if action == "task-review-receipt" {
		receipt, replay, err = a.store.ReadReviewReceipt(ctx, scope, input)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		// A scoped key miss alone cannot authorize a retry. The project,
		// store, product binding or run may have changed since the page opened.
		view, viewErr := a.taskViewWithProjection(ctx, scope, task, false, nil, true)
		if viewErr != nil {
			writeAIWorkbenchError(c, viewErr)
			return
		}
		if view.ScopeUnavailable || view.HistoryUnavailable {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		if !replay {
			if !view.CanReview || view.ReviewID != "" {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			workbenchReplyOrError(c, http.StatusOK, gin.H{"taskId": id, "missing": true}, aiworkbench.ErrUnavailable)
			return
		}
		if receipt.State == aiworkbench.TaskActionComplete {
			replyCompletedTaskAction(c, view, nil, true)
			return
		}
	} else if reconcileOnly {
		receipt, replay, err = a.store.BeginRetiredTaskReconciliation(ctx, scope, input, canReconcile)
	} else {
		receipt, replay, err = a.store.BeginTaskAction(ctx, scope, input)
	}
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if replay {
		switch receipt.State {
		case aiworkbench.TaskActionComplete:
			view, viewErr := a.taskViewWithProjection(ctx, scope, task, false, nil, input.Action == aiworkbench.TaskActionReview)
			replyCompletedTaskAction(c, view, viewErr, true)
		case aiworkbench.TaskActionFailed:
			if receipt.ErrorCode == "REVISION_MISMATCH" {
				writeAIWorkbenchError(c, aiworkbench.ErrRevisionMismatch)
			} else {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			}
		default:
			writeAIWorkbenchError(c, aiworkbench.ErrTaskOutcomeUnknown)
		}
		return
	}
	crossedOwner, actionErr := a.performTaskAction(ctx, scope, task, input, reconcileOnly)
	state := aiworkbench.TaskActionComplete
	var code []string
	if actionErr != nil {
		state = aiworkbench.TaskActionUnknown
		if !crossedOwner {
			state = aiworkbench.TaskActionFailed
			failureCode := "DEPENDENCY_UNAVAILABLE"
			if errors.Is(actionErr, aiworkbench.ErrRevisionMismatch) || errors.Is(actionErr, agent.ErrConflict) || errors.Is(actionErr, errRetiredSellingPointsPlan) {
				failureCode = "REVISION_MISMATCH"
				actionErr = aiworkbench.ErrRevisionMismatch
			} else if input.Action != aiworkbench.TaskActionReview || (actionErr != context.Canceled && actionErr != context.DeadlineExceeded) {
				actionErr = aiworkbench.ErrUnavailable
			}
			// Before the Review owner is reached a known deadline can be
			// reported directly. The receipt retains the existing failure class.
			code = []string{failureCode}
		}
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	finishErr := a.store.FinishTaskAction(finishCtx, scope, key, state, code...)
	cancel()
	if finishErr != nil || state == aiworkbench.TaskActionUnknown {
		writeAIWorkbenchError(c, aiworkbench.ErrTaskOutcomeUnknown)
		return
	}
	if actionErr != nil {
		writeAIWorkbenchError(c, actionErr)
		return
	}
	view, err := a.taskViewWithProjection(ctx, scope, task, false, nil, input.Action == aiworkbench.TaskActionReview)
	replyCompletedTaskAction(c, view, err, false)
}

func replyCompletedTaskAction(c *gin.Context, view workbenchTaskView, err error, replay bool) {
	if err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrTaskOutcomeUnknown)
		return
	}
	if view.ScopeUnavailable {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	// The receipt is already complete. A failed response must not invite a new key.
	workbenchReplyOrError(c, http.StatusOK, gin.H{"task": view, "replay": replay}, aiworkbench.ErrTaskOutcomeUnknown)
}

// crossedOwner means the Agent or Review mutation may have started. An error
// after that point cannot authorize automatic same-key redispatch.
func (a *aiWorkbenchApplication) performTaskAction(ctx context.Context, scope aiworkbench.Scope,
	task aiworkbench.BusinessTask, input aiworkbench.TaskActionInput, reconcileOnly bool) (crossedOwner bool, err error) {
	if a.agent == nil || !a.agent.workbenchKind(task.Kind) {
		return false, aiworkbench.ErrUnavailable
	}
	if !task.WorkbenchContextRef.Absent() {
		if _, err := a.authorizedFrozenScope(ctx, scope, task.WorkbenchContextRef, false); err != nil {
			return false, err
		}
	}
	if input.Action == aiworkbench.TaskActionStart {
		return (workbenchExecution{agent: a.agent, workbench: a}).startTaskAction(ctx, task, reconcileOnly)
	}
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil || request.Key != task.ExecutionRequestKey {
		return false, aiworkbench.ErrUnavailable
	}
	identity, identityErr := a.agent.freshIdentity(ctx)
	if identityErr != nil {
		return false, identityErr
	}
	binding, err := a.agent.workbenchCurrentBinding(ctx, identity, request.Binding)
	if e := reviewHistoryError(err, nil); input.Action == aiworkbench.TaskActionReview && e != nil {
		return false, e
	}
	if err != nil || binding != request.Binding {
		return false, aiworkbench.ErrRevisionMismatch
	}
	run, found, err := a.agent.store.Lookup(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, binding, request.Key)
	if err != nil || !found {
		return false, aiworkbench.ErrUnavailable
	}
	if run.State.Request != request {
		return false, aiworkbench.ErrRevisionMismatch
	}
	ctx, err = knowledgeRequestContext(ctx)
	if err != nil {
		return false, err
	}
	if input.Action == aiworkbench.TaskActionResume {
		if request.RuntimeVersion.UsesNativeContentADK() {
			receipts, err := a.agent.readWorkbenchContentUsage(ctx, identity, task, run)
			if err != nil || !canResumeWorkbenchContent(run.State, receipts) {
				return false, aiworkbench.ErrUnavailable
			}
		}
		if !request.RuntimeVersion.UsesNativeContentADK() {
			if task.ScheduledOccurrenceID == "" {
				retired, err := a.retiredLegacyContent(ctx, scope, request.WorkbenchContextRef, request.Binding.ContextKind, request.ContentSelection)
				if err != nil {
					return false, err
				}
				if retired {
					return false, aiworkbench.ErrProposalStale
				}
			}
			if err := a.checkTaskBudgetStart(ctx, scope, request, false); err != nil {
				return false, err
			}
		}
		if agentconfig.IsShortDescriptionPilotPrompt(request.PromptVersion) {
			return false, aiworkbench.ErrUnavailable
		}
		if input.Revision != run.State.Revision {
			return false, aiworkbench.ErrRevisionMismatch
		}
		ctx, err = a.agent.confirmedChatTaskContext(ctx, request)
		if err != nil {
			return false, err
		}
		if !a.agent.frozenTitleProfileReady(ctx, run.State.Scope, request) {
			return false, aiworkbench.ErrUnavailable
		}
		runtime := a.agent.workbenchContentRuntime(request)
		if runtime == nil {
			return false, aiworkbench.ErrUnavailable
		}
		resumed, claimAttempted, err := runtime.ResumeWithClaimAttempt(ctx, request, input.Revision, input.Feedback)
		if errors.Is(err, agent.ErrProjectExecutionStopped) {
			return false, err
		}
		if err == nil {
			_, err = a.agent.finishTitleCandidate(ctx, resumed)
		}
		return claimAttempted, err
	}
	if !agentRunReviewable(run.State) {
		return false, aiworkbench.ErrRevisionMismatch
	}
	reviewInput := agentReviewInput(binding, run.State.Request.PolicyVersion, run.State.Candidate)
	reviewInput.Execution = agentExecutionProvenance(run.State)
	reviewInput.ContentSelection = run.State.Request.ContentSelection
	reviewInput.ContextProvenance, err = agentContextProvenance(run.State)
	if err != nil {
		return false, err
	}
	_, transactionAttempted, err := a.agent.reviews.CreateFromCandidateWithTransactionAttempt(ctx, "agent:"+run.State.RunID, reviewInput)
	return transactionAttempted, err
}
