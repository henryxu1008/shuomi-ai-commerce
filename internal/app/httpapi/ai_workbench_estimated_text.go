package httpapi

import (
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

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

// Check the frozen parent too: planning and generation can use different pricing contracts.
func (a *aiWorkbenchApplication) checkPlanningBudgetStart(ctx context.Context, owner aiworkbench.Scope, ref agent.WorkbenchContextRef) error {
	if ref.Absent() {
		return nil
	}
	command, err := a.store.GetCommand(ctx, owner, ref.CommandKey)
	if err != nil || command.ScopeRef() != ref {
		return aiworkbench.ErrUnavailable
	}
	planned, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if err != nil {
		return aiworkbench.ErrUnavailable
	}
	if planned.Budget.Capacity.UsesEstimate() && planned.Version != aicapability.AuthorizedTextBudgetVersion {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

func (a *aiWorkbenchApplication) checkTaskBudgetStart(ctx context.Context, owner aiworkbench.Scope, request agent.Request) error {
	if request.EstimatedTextApproval != "" && request.BudgetVersion != aicapability.AuthorizedTextBudgetVersion {
		return aiworkbench.ErrProposalStale
	}
	return a.checkPlanningBudgetStart(ctx, owner, request.WorkbenchContextRef)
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
	selection reviewproposal.ContentSelection, goal string, workContext any, model aicapability.TextProfileSnapshot) (aicapability.TextQuote, json.RawMessage, error) {
	evidence, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return aicapability.TextQuote{}, nil, err
	}
	limits := a.config.Limits
	limits.ModelCalls = 1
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
