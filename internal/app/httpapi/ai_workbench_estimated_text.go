package httpapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

var errRetiredSellingPointsPlan = fmt.Errorf("retired project selling points plan: %w", aiworkbench.ErrProposalStale)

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
	planned, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if err != nil {
		return command, planned, aiworkbench.ErrUnavailable
	}
	if planned.Budget.Capacity.UsesEstimate() && planned.Version != aicapability.AuthorizedTextBudgetVersion {
		return command, planned, aiworkbench.ErrProposalStale
	}
	return command, planned, nil
}

func (a *aiWorkbenchApplication) proposalGenerationLimits(ctx context.Context, p aiworkbench.ExecutionProposal) (agent.Limits, error) {
	if p.WorkbenchContextRef.Absent() {
		return a.agent.config.Limits, nil
	}
	command, planned, err := a.readPlanningBudget(ctx, p.Scope, p.WorkbenchContextRef)
	if err != nil {
		return agent.Limits{}, err
	}
	if planned.Profile.IsRetiredProjectSellingPointsPlan() {
		return agent.Limits{}, errRetiredSellingPointsPlan
	}
	return a.agent.generationLimitsAfterPlanning(ctx, command, planned)
}

func (a *productAgentApplication) generationLimitsAfterPlanning(ctx context.Context, command aiworkbench.PlanningCommand, planned aicapability.TextProfileSnapshot) (agent.Limits, error) {
	limits := a.config.Limits
	if !planned.Budget.Capacity.UsesEstimate() {
		return limits, nil
	}
	if planned.Version != aicapability.AuthorizedTextBudgetVersion || a.config.Ledger == nil || a.points == nil {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	fact, err := a.config.Ledger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.PlannerInvocationID)
	if err != nil || fact.InvocationID != command.PlannerInvocationID || fact.TenantID != command.Scope.OrganizationID ||
		fact.UserID != command.Scope.ActorID || fact.MemberID != command.MemberID || fact.InputHash != command.InputHash ||
		fact.Operation != aicapability.OperationAIWorkbenchChatPlan || fact.BillingMode != aicapability.ModelPlatformPoints ||
		fact.TextEstimate.Capacity != planned.Budget.Capacity || fact.Outcome != aicapability.InvocationSucceeded ||
		!fact.UsageKnown || !fact.EstimatedCostKnown || fact.TotalTokens <= 0 || fact.EstimatedCostMicros < 0 ||
		fact.Currency != limits.Currency || fact.Currency != planned.Profile.Currency {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	// A terminal provider fact can precede Resource settlement. Retain any open
	// hold and stop generation until the original owner confirms settlement.
	reservation, err := a.points.InspectModelInvocationReservation(ctx, command.Scope.OrganizationID, command.PlannerInvocationID)
	if err != nil || reservation.OrganizationID != fact.TenantID || reservation.InvocationID != fact.InvocationID ||
		reservation.MemberID != fact.MemberID || reservation.State != "committed" || reservation.SettledAt == nil || reservation.SettledAt.IsZero() {
		return agent.Limits{}, aiworkbench.ErrUnavailable
	}
	return remainingEstimatedGenerationLimits(limits, planned.Budget, fact)
}

func remainingEstimatedGenerationLimits(limits agent.Limits, budget aicapability.TextBudgetRequest, fact aicapability.InvocationRecord) (agent.Limits, error) {
	tokens := min(limits.Tokens, budget.TokensRemaining)
	cost := min(limits.CostMicros, budget.CostMicrosRemaining)
	calls := min(limits.ModelCalls, budget.ModelCallsRemaining)
	if !limits.Valid() || calls <= 1 || fact.TotalTokens <= 0 || fact.EstimatedCostMicros < 0 ||
		int64(fact.TotalTokens) >= tokens || fact.EstimatedCostMicros >= cost {
		return agent.Limits{}, aicapability.ErrTextBudgetInsufficient
	}
	limits.Tokens = tokens - int64(fact.TotalTokens)
	limits.CostMicros = cost - fact.EstimatedCostMicros
	limits.ModelCalls = 1
	return limits, nil
}

func (a *aiWorkbenchApplication) checkTaskBudgetStart(ctx context.Context, owner aiworkbench.Scope, request agent.Request, firstRun bool) error {
	if request.EstimatedTextApproval != "" && request.BudgetVersion != aicapability.AuthorizedTextBudgetVersion {
		return aiworkbench.ErrProposalStale
	}
	if request.WorkbenchContextRef.Absent() {
		return nil
	}
	command, planned, err := a.readPlanningBudget(ctx, owner, request.WorkbenchContextRef)
	if err != nil {
		return err
	}
	// Both start and resume can send to the model. Readback and Review retain
	// their original owners and do not use this dispatch check.
	if planned.Profile.IsRetiredProjectSellingPointsPlan() {
		return errRetiredSellingPointsPlan
	}
	if !firstRun || !planned.Budget.Capacity.UsesEstimate() {
		return nil
	}
	// T1 may have committed before a restart or configuration change. T2
	// can use the original request only while its limits fit today's remainder.
	remaining, err := a.agent.generationLimitsAfterPlanning(ctx, command, planned)
	if err != nil {
		return err
	}
	if request.Limits.Tokens > remaining.Tokens || request.Limits.CostMicros > remaining.CostMicros ||
		request.Limits.ModelCalls > remaining.ModelCalls || request.Limits.Currency != remaining.Currency {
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
	if version != aicapability.AuthorizedTextBudgetVersion {
		return "", aiworkbench.ErrProposalStale
	}
	if len(quote.ApprovalDigest) != 64 {
		return "", aiworkbench.ErrUnavailable
	}
	return quote.ApprovalDigest, nil
}

func (a *productAgentApplication) estimateContentDecision(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding,
	selection reviewproposal.ContentSelection, goal string, workContext any, model aicapability.TextProfileSnapshot, limits agent.Limits) (aicapability.TextQuote, json.RawMessage, error) {
	evidence, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return aicapability.TextQuote{}, nil, err
	}
	if limits.Currency != model.Profile.Currency {
		return aicapability.TextQuote{}, nil, aiworkbench.ErrUnavailable
	}
	budget, err := a.previewDynamicContentBudget(ctx, identity, model.Capacity, limits, selection)
	if err != nil {
		return aicapability.TextQuote{}, nil, err
	}
	quote, err := texteino.QuoteEstimatedInitialContent(identity, binding, model.Profile, selection, goal, workContext, evidence, budget)
	return quote, evidence, err
}
