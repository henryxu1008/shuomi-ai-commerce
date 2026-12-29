package httpapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

var errRetiredSellingPointsPlan = fmt.Errorf("retired project selling points plan: %w", aiworkbench.ErrProposalStale)

func workbenchTextTaskBudgetScope(frozen *aiworkbench.FrozenScope, work aiworkbench.WorkScope, projectStep bool) bool {
	if frozen == nil || work.TaskSelection == nil || work.TemplateID != "" || work.KnowledgeBaseID != "" ||
		work.ShortDescriptionPilot || work.TextSkill != nil || len(work.ChatImages) != 0 {
		return false
	}
	selection := work.TaskSelection.Parameters
	if einoplanner.IsGeneralScopeWithoutStore(frozen) {
		return selection.TitleOnly() || selection.DescriptionOnly()
	}
	return projectStep && (selection.TitleOnly() || einoplanner.SupportsProjectSellingPointsPlanning(frozen, work))
}

func projectTitleBudgetScope(frozen *aiworkbench.FrozenScope, work aiworkbench.WorkScope, projectStep bool) bool {
	return projectStep && workbenchTextTaskBudgetScope(frozen, work, projectStep) && frozen.Scope.Kind == "project" &&
		work.TaskSelection.Subject.Kind == "own_product" && work.TaskSelection.Parameters.TitleOnly()
}

func miniTextBudgetScope(frozen *aiworkbench.FrozenScope, work aiworkbench.WorkScope, projectStep bool) bool {
	return workbenchTextTaskBudgetScope(frozen, work, projectStep) && work.TaskSelection.Subject.Kind == "own_product" &&
		(work.TaskSelection.Parameters.TitleOnly() || work.TaskSelection.Parameters.DescriptionOnly())
}

func textTaskBudget(limits agent.Limits, profile aicapability.ModelProfile) aicapability.TextTaskBudget {
	budget := aicapability.TextTaskBudget{Tokens: limits.Tokens, CostMicros: limits.CostMicros, ModelCalls: limits.ModelCalls, Currency: limits.Currency}
	if profile.BillingMode == aicapability.ModelUsageOnly {
		budget.CostMicros, budget.Currency = 0, ""
	}
	return budget
}

// Legacy unsent work in the adopted scopes must not replay with an independent
// per-stage budget. Managed project provenance is a persisted binding, not a
// check of whether the project is still in its planning state.
func (a *aiWorkbenchApplication) checkPlanningTaskContract(ctx context.Context, command aiworkbench.PlanningCommand, planned aicapability.TextProfileSnapshot) error {
	if err := a.checkFixedProjectTitleBudget(ctx, command, planned); err != nil {
		return err
	}
	if planned.Budget != (aicapability.TextBudgetRequest{}) && planned.AllocationVersion == "" {
		return aiworkbench.ErrProposalStale
	}
	if err := a.checkFixedMiniTextBudget(ctx, command, planned); err != nil {
		return err
	}
	if planned.Version == aicapability.WorkbenchTaskBudgetVersion || planned.Budget.Capacity.UsesEstimate() ||
		!workbenchTextTaskBudgetScope(command.FrozenScope, command.WorkScope, true) {
		return nil
	}
	if command.FrozenScope.Scope.Kind == "project" {
		_, managed, err := a.store.ProjectStepForConversation(ctx, command.Scope, command.ConversationID)
		if err != nil {
			return err
		}
		if !managed {
			return nil
		}
	}
	return aiworkbench.ErrProposalStale
}

// Retire an unsent fixed request when its original shared route is now
// covered by dynamic capacity. A terminal receipt is read independently.
func (a *aiWorkbenchApplication) checkFixedProjectTitleBudget(ctx context.Context, command aiworkbench.PlanningCommand, planned aicapability.TextProfileSnapshot) error {
	if planned.Budget != (aicapability.TextBudgetRequest{}) || !planned.Profile.UsesProductPlanning() ||
		!projectTitleBudgetScope(command.FrozenScope, command.WorkScope, true) {
		return nil
	}
	_, managed, err := a.store.ProjectStepForConversation(ctx, command.Scope, command.ConversationID)
	if err != nil || !managed {
		return err
	}
	if a.plan == nil || a.plan.routes == nil {
		return aiworkbench.ErrUnavailable
	}
	route, err := a.plan.routes.Resolve(productPlanningContext(ctx, command.WorkScope), aicapability.TextInputIdentity{
		OrganizationID: command.Scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan, ProductPlanning: true,
	})
	if err != nil {
		return aiworkbench.ErrProposalStale
	}
	if route.Profile == planned.Profile && route.TextCapacity != (aicapability.TextCapacityEvidence{}) {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

func (a *aiWorkbenchApplication) checkFixedMiniTextBudget(ctx context.Context, command aiworkbench.PlanningCommand, planned aicapability.TextProfileSnapshot) error {
	if planned.AllocationVersion != "" || !planned.Profile.SupportsBoundedTextAllocation() ||
		!miniTextBudgetScope(command.FrozenScope, command.WorkScope, true) {
		return nil
	}
	if command.FrozenScope.Scope.Kind == "project" {
		_, managed, err := a.store.ProjectStepForConversation(ctx, command.Scope, command.ConversationID)
		if err != nil || !managed {
			return err
		}
	}
	if a.plan == nil || a.plan.routes == nil || a.agent == nil || a.agent.selectTitleProfile == nil {
		return aiworkbench.ErrUnavailable
	}
	route, err := a.plan.routes.Resolve(productPlanningContext(ctx, command.WorkScope), aicapability.TextInputIdentity{
		OrganizationID: command.Scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan,
	})
	if err != nil {
		return aiworkbench.ErrProposalStale
	}
	content, err := a.agent.selectedProfile(ctx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope))
	if err != nil {
		return aiworkbench.ErrProposalStale
	}
	if route.Profile == planned.Profile && sameMiniTextAllocationRoute(route.Profile, content) {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

// These scopes previously accepted an estimate-only first request. A new
// command must express the current action even when today's route is fixed-price.
func authorizedBudgetStartRequired(frozen *aiworkbench.FrozenScope, work aiworkbench.WorkScope, projectStep bool) bool {
	if projectStep && einoplanner.SupportsProjectSellingPointsPlanning(frozen, work) {
		return true
	}
	return einoplanner.IsGeneralScopeWithoutStore(frozen) && work.TaskSelection != nil &&
		work.TaskSelection.Parameters.DescriptionOnly() && work.TemplateID == "" && work.KnowledgeBaseID == "" &&
		!work.ShortDescriptionPilot && work.TextSkill == nil && len(work.ChatImages) == 0
}

// The parent reference can carry an estimated budget even when the generation
// model uses fixed pricing. Both stages must share that parent's allowance.
func (a *aiWorkbenchApplication) readPlanningBudget(ctx context.Context, owner aiworkbench.Scope, ref agent.WorkbenchContextRef) (aiworkbench.PlanningCommand, aicapability.TextProfileSnapshot, error) {
	command, err := a.store.GetCommand(ctx, owner, ref.CommandKey)
	if err != nil || command.ScopeRef() != ref {
		return command, aicapability.TextProfileSnapshot{}, aiworkbench.ErrUnavailable
	}
	if command.DirectContentAccepted() {
		proposal, err := a.store.GetProposal(ctx, owner, command.ProposalID)
		if err != nil || !command.MatchesDirectContentProposal(proposal) {
			return command, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
		}
		model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
		if err != nil {
			return command, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
		}
		version := aicapability.WorkbenchDirectContentBudgetVersion
		if aicapability.WorkbenchDirectEvidenceDigest(model.Version) != "" {
			version = model.Version
		}
		return command, aicapability.TextProfileSnapshot{Version: version, Profile: model.Profile}, nil
	}
	planned, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if err != nil {
		return command, planned, aiworkbench.ErrUnavailable
	}
	if planned.Budget.Capacity.UsesEstimate() && planned.Version != aicapability.AuthorizedTextBudgetVersion {
		return command, planned, aiworkbench.ErrProposalStale
	}
	return command, planned, nil
}

func (a *aiWorkbenchApplication) proposalGenerationLimits(ctx context.Context, p aiworkbench.ExecutionProposal) (agent.Limits, aicapability.TextProfileSnapshot, error) {
	if p.WorkbenchContextRef.Absent() {
		return a.agent.config.Limits, aicapability.TextProfileSnapshot{}, nil
	}
	command, planned, err := a.readPlanningBudget(ctx, p.Scope, p.WorkbenchContextRef)
	if err != nil {
		return agent.Limits{}, aicapability.TextProfileSnapshot{}, err
	}
	if aicapability.IsWorkbenchDirectContentBudget(planned.Version) {
		if !command.MatchesDirectContentProposal(p) || scheduledExecutionContext(ctx) {
			return agent.Limits{}, planned, aiworkbench.ErrProposalStale
		}
		limits, err := directContentGenerationLimits(p.ExecutionLimits, a.agent.config.Limits)
		return limits, planned, err
	}
	if planned.Profile.IsRetiredProjectSellingPointsPlan() {
		return agent.Limits{}, aicapability.TextProfileSnapshot{}, errRetiredSellingPointsPlan
	}
	if scheduledExecutionContext(ctx) {
		return p.ExecutionLimits, aicapability.TextProfileSnapshot{}, nil
	}
	if err = a.checkPlanningTaskContract(ctx, command, planned); err != nil {
		return agent.Limits{}, aicapability.TextProfileSnapshot{}, err
	}
	limits, err := a.agent.generationLimitsAfterPlanning(ctx, command, planned)
	return limits, planned, err
}

func directContentGenerationLimits(frozen, current agent.Limits) (agent.Limits, error) {
	if !current.Valid() || !frozen.Valid() || current.Currency != frozen.Currency {
		return agent.Limits{}, aiworkbench.ErrRevisionMismatch
	}
	return agent.Limits{Currency: frozen.Currency, ModelCalls: 1, Tokens: min(frozen.Tokens, current.Tokens),
		CostMicros: min(frozen.CostMicros, current.CostMicros), Steps: min(frozen.Steps, current.Steps),
		Runtime: min(frozen.Runtime, current.Runtime)}, nil
}

func (a *productAgentApplication) generationLimitsAfterPlanning(ctx context.Context, command aiworkbench.PlanningCommand, planned aicapability.TextProfileSnapshot) (agent.Limits, error) {
	limits := a.config.Limits
	estimated := planned.Budget.Capacity.UsesEstimate()
	shared := planned.Version == aicapability.WorkbenchTaskBudgetVersion
	if !estimated && !shared {
		return limits, nil
	}
	if a.config.Ledger == nil || estimated && planned.Version != aicapability.AuthorizedTextBudgetVersion {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	fact, err := a.config.Ledger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.PlannerInvocationID)
	usageOnly := planned.Profile.BillingMode == aicapability.ModelUsageOnly
	if err != nil || fact.InvocationID != command.PlannerInvocationID || fact.TenantID != command.Scope.OrganizationID ||
		fact.UserID != command.Scope.ActorID || fact.MemberID != command.MemberID || fact.InputHash != command.InputHash ||
		fact.Operation != aicapability.OperationAIWorkbenchChatPlan || (fact.BillingMode == aicapability.ModelUsageOnly) != usageOnly ||
		estimated && fact.TextEstimate.Capacity != planned.Budget.Capacity || fact.Outcome != aicapability.InvocationSucceeded ||
		!fact.UsageKnown || fact.TotalTokens < 0 || fact.Currency != planned.Profile.Currency {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	if usageOnly {
		if !shared || fact.EstimatedCostKnown || fact.EstimatedCostMicros != 0 {
			return agent.Limits{}, aiworkbench.ErrUnavailable
		}
		return remainingWorkbenchGenerationLimits(limits, planned.TaskBudget, fact)
	}
	if a.points == nil || fact.TotalTokens == 0 || !fact.EstimatedCostKnown || fact.EstimatedCostMicros < 0 || fact.Currency != limits.Currency {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	// A terminal provider fact can precede Resource settlement. Retain any open
	// hold and stop generation until the original owner confirms settlement.
	reservation, err := a.points.InspectModelInvocationReservation(ctx, command.Scope.OrganizationID, command.PlannerInvocationID)
	if err != nil || reservation.OrganizationID != fact.TenantID || reservation.InvocationID != fact.InvocationID ||
		reservation.MemberID != fact.MemberID || reservation.State != "committed" ||
		reservation.SettledAt == nil || reservation.SettledAt.IsZero() ||
		reservation.SettlementOperationID == nil || *reservation.SettlementOperationID == "" {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	if estimated {
		return remainingEstimatedGenerationLimits(limits, planned.Budget, fact)
	}
	return remainingWorkbenchGenerationLimits(limits, planned.TaskBudget, fact)
}

func remainingEstimatedGenerationLimits(limits agent.Limits, budget aicapability.TextBudgetRequest, fact aicapability.InvocationRecord) (agent.Limits, error) {
	result, err := remainingWorkbenchGenerationLimits(limits, aicapability.TextTaskBudget{
		Tokens: budget.TokensRemaining, CostMicros: budget.CostMicrosRemaining, ModelCalls: budget.ModelCallsRemaining, Currency: limits.Currency,
	}, fact)
	if err != nil {
		return agent.Limits{}, err
	}
	result.ModelCalls = 1
	return result, nil
}

func remainingWorkbenchGenerationLimits(limits agent.Limits, budget aicapability.TextTaskBudget, fact aicapability.InvocationRecord) (agent.Limits, error) {
	tokens := min(limits.Tokens, budget.Tokens)
	calls := min(limits.ModelCalls, budget.ModelCalls)
	if !limits.Valid() || calls <= 1 || fact.TotalTokens < 0 || int64(fact.TotalTokens) >= tokens {
		return agent.Limits{}, aicapability.ErrTextBudgetInsufficient
	}
	if fact.BillingMode != aicapability.ModelUsageOnly {
		cost := min(limits.CostMicros, budget.CostMicros)
		if budget.Currency != limits.Currency || fact.EstimatedCostMicros < 0 || fact.EstimatedCostMicros >= cost {
			return agent.Limits{}, aicapability.ErrTextBudgetInsufficient
		}
		limits.CostMicros = cost - fact.EstimatedCostMicros
	}
	limits.Tokens = tokens - int64(fact.TotalTokens)
	limits.ModelCalls = calls - 1
	return limits, nil
}

func (a *aiWorkbenchApplication) checkTaskBudgetStart(ctx context.Context, owner aiworkbench.Scope, request agent.Request, firstRun bool) error {
	direct := aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion)
	if request.EstimatedTextApproval != "" && request.BudgetVersion != aicapability.AuthorizedTextBudgetVersion && !direct {
		return aiworkbench.ErrProposalStale
	}
	if request.WorkbenchContextRef.Absent() {
		if request.BudgetVersion == aicapability.WorkbenchTaskBudgetVersion || direct {
			return aiworkbench.ErrProposalStale
		}
		return nil
	}
	command, planned, err := a.readPlanningBudget(ctx, owner, request.WorkbenchContextRef)
	if err != nil {
		return err
	}
	if direct || aicapability.IsWorkbenchDirectContentBudget(planned.Version) {
		if !direct || planned.Version != request.BudgetVersion || !agentconfig.DirectWorkbenchContent(request) {
			return aiworkbench.ErrProposalStale
		}
		proposal, err := a.store.GetProposal(ctx, owner, command.ProposalID)
		if err != nil || !command.MatchesDirectContentProposal(proposal) || !proposal.MatchesRequest(request) ||
			request.Binding.ContextID != proposal.OperationID || request.Binding.ProductKey != proposal.ProductKey ||
			request.Binding.PublicationID != proposal.PublicationID || request.Binding.CatalogVersion != proposal.CatalogVersion {
			return aiworkbench.ErrProposalStale
		}
		limits, err := directContentGenerationLimits(proposal.ExecutionLimits, a.agent.config.Limits)
		if err != nil {
			return err
		}
		proposal.ExecutionLimits = limits
		if !proposal.MatchesExecutionLimits(request.Limits, request.BudgetVersion) {
			return aiworkbench.ErrRevisionMismatch
		}
		if command.FrozenScope == nil {
			return aiworkbench.ErrProposalStale
		}
		businessScope := command.FrozenScope.Scope
		if businessScope.Kind == "general" && !businessScope.TrialQuoteOnly {
			identity := agent.ExecutionIdentity{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID, MemberID: command.MemberID}
			version, err := a.agent.checkConfirmedSellingPointEvidence(ctx, identity, request.Binding, request.ContentSelection, request.BudgetVersion, false)
			if err != nil {
				return err
			}
			if (version != "" && request.ContentSelection.SellingPointsOnly()) !=
				(planned.Profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy) {
				return aiworkbench.ErrProposalStale
			}
		} else if planned.Profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy {
			return aiworkbench.ErrProposalStale
		}
		return nil
	}
	// Both start and resume can send to the model. Readback and Review retain
	// their original owners and do not use this dispatch check.
	if planned.Profile.IsRetiredProjectSellingPointsPlan() {
		return errRetiredSellingPointsPlan
	}
	if !request.ScheduledSource.Absent() {
		if !request.ScheduledSource.Valid() || !request.ManualReviewOnly {
			return aiworkbench.ErrProposalStale
		}
		if scheduledExecutionContext(ctx) {
			return nil
		}
		return a.checkScheduledTaskBudgetOwner(ctx, owner, request)
	}
	if err = a.checkPlanningTaskContract(ctx, command, planned); err != nil {
		return err
	}
	shared := planned.Version == aicapability.WorkbenchTaskBudgetVersion
	if shared != (request.BudgetVersion == aicapability.WorkbenchTaskBudgetVersion) {
		return aiworkbench.ErrProposalStale
	}
	if !shared && (!firstRun || !planned.Budget.Capacity.UsesEstimate()) {
		return nil
	}
	// T1 may have committed before a restart or configuration change. T2
	// can use the original request only while its limits fit today's remainder.
	remaining, err := a.agent.generationLimitsAfterPlanning(ctx, command, planned)
	if err != nil {
		return err
	}
	if request.Limits.Tokens > remaining.Tokens || request.Limits.CostMicros > remaining.CostMicros ||
		request.Limits.ModelCalls > remaining.ModelCalls || request.Limits.Currency != remaining.Currency ||
		request.Limits.Steps > remaining.Steps || request.Limits.Runtime > remaining.Runtime {
		return aiworkbench.ErrRevisionMismatch
	}
	return nil
}

// authorizeTextBudget binds the server-calculated estimate to a current business start.
// The original dispatch guard still verifies permission, reservation and the quoted input.
func authorizeTextBudget(version string, quote aicapability.TextQuote) (string, error) {
	if quote.Estimate == (aicapability.TextEstimate{}) {
		return "", nil
	}
	if version != aicapability.AuthorizedTextBudgetVersion && aicapability.WorkbenchDirectEvidenceDigest(version) == "" {
		return "", aiworkbench.ErrProposalStale
	}
	if len(quote.ApprovalDigest) != 64 {
		return "", aiworkbench.ErrUnavailable
	}
	return quote.ApprovalDigest, nil
}

func (a *productAgentApplication) estimateContentDecision(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding,
	selection reviewproposal.ContentSelection, goal string, workContext any, model aicapability.TextProfileSnapshot, limits agent.Limits) (aicapability.TextQuote, aicapability.TextBudgetRequest, json.RawMessage, error) {
	evidence, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, err
	}
	if model.Profile.OutputSchemaVersion == agentconfig.ContentConfirmedSellingPointsActionVersion {
		work, ok := workContext.(aiworkbench.ProductTaskContext)
		if !ok || work.ConfirmedSellingPointEvidence == nil {
			return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, aiworkbench.ErrProposalStale
		}
		if _, err := work.ConfirmedSellingPointEvidence.Project(evidence, binding, work.ConfirmedTrialAttributes, selection.SellingPointsCount); err != nil {
			return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, err
		}
	}
	if limits.Currency != model.Profile.Currency {
		return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, aiworkbench.ErrUnavailable
	}
	budget := model.FrozenExecutionBudget
	if budget == (aicapability.TextBudgetRequest{}) {
		budget, err = a.previewDynamicContentBudget(ctx, identity, model.Capacity, limits, selection)
		if err != nil {
			return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, err
		}
	} else if !budget.FitsRemaining(limits.Tokens, limits.CostMicros, limits.ModelCalls) {
		return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, aicapability.ErrTextBudgetInsufficient
	}
	var quote aicapability.TextQuote
	if model.Profile.IsConfirmedChatVerification() {
		grant, ok := confirmedChatVerificationFrom(ctx)
		if !ok || identity != grant.Identity {
			return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, aiworkbench.ErrProposalStale
		}
		route, routeErr := a.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{
			OrganizationID: identity.OrganizationID, Operation: aicapability.OperationProductContentDecision, ModelPurpose: agentconfig.ContentPurpose(selection), Profile: model.Profile,
		})
		if routeErr != nil || route.TextCapacity != model.Capacity || route.ApprovedResponseWireDigest != grant.WireDigest {
			return aicapability.TextQuote{}, aicapability.TextBudgetRequest{}, nil, aiworkbench.ErrProposalStale
		}
		limit := route.TextPurposeSpendLimits
		budget.CostMicrosRemaining = min(budget.CostMicrosRemaining, limit.MaximumCostMicros)
		budget.PointsRemaining = min(budget.PointsRemaining, limit.MaximumMicropoints)
		var digest string
		quote, digest, err = texteino.QuoteEstimatedInitialContentWire(identity, binding, model.Profile, selection, goal, workContext, evidence, budget)
		if err == nil && (digest != grant.WireDigest || !limit.Covers(quote.MaximumCostMicros, quote.Estimate.CustomerMicropoints)) {
			err = aiworkbench.ErrProposalStale
		}
		if err == nil {
			err = a.previewContentVerificationRisk(ctx, quote.Estimate)
		}
	} else {
		quote, err = texteino.QuoteEstimatedInitialContent(identity, binding, model.Profile, selection, goal, workContext, evidence, budget)
	}
	if err == nil && model.EstimateApproval != "" &&
		(quote.ApprovalDigest != model.EstimateApproval ||
			quote.Estimate.EstimatedMicropoints != model.EstimatedMicropoints ||
			quote.Estimate.CustomerMicropoints != model.MaximumMicropoints) {
		err = aiworkbench.ErrProposalStale
	}
	return quote, budget, evidence, err
}
