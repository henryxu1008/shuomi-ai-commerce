package httpapi

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

func strictProductPlanningScope(frozen *aiworkbench.FrozenScope, work aiworkbench.WorkScope, projectStep bool) bool {
	return einoplanner.UsesGeneralProductFacts(frozen, work) || projectTitleBudgetScope(frozen, work, projectStep)
}

// Only the planning send gate stops an old, unsent request after its scope is
// adopted. A successful plan and its original proposal remain readable.
func (p *workbenchPlanner) checkStrictProductPlanningDispatch(ctx context.Context, command aiworkbench.PlanningCommand, model aicapability.TextProfileSnapshot) error {
	if model.Profile.AdapterKind != string(governed.AdapterBailianResponses) || model.Budget.Capacity.UsesEstimate() {
		return nil
	}
	eligible := strictProductPlanningScope(command.FrozenScope, command.WorkScope, true)
	if eligible && command.FrozenScope.Scope.Kind == "project" {
		_, managed, err := p.workbench.store.ProjectStepForConversation(ctx, command.Scope, command.ConversationID)
		if err != nil {
			return err
		}
		eligible = managed
	}
	if !eligible {
		if model.Budget.StrictProductPlanning {
			return governed.ErrNotDispatched
		}
		return nil
	}
	if model.Budget.StrictProductPlanning {
		return nil // The executor rechecks the exact current qualification.
	}
	route, err := p.routes.Resolve(productPlanningContext(ctx, command.WorkScope), aicapability.TextInputIdentity{
		OrganizationID: command.Scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan, ProductPlanning: true,
	})
	if err != nil {
		return governed.ErrNotDispatched
	}
	if _, wider := route.StrictProductPlanningProfile(); wider {
		return governed.ErrNotDispatched
	}
	return nil
}

func (a *productAgentApplication) dynamicContentCapacity(ctx context.Context, org string, profile aicapability.ModelProfile, purpose string) (aicapability.TextCapacityEvidence, error) {
	if a.titleRoutes == nil {
		return aicapability.TextCapacityEvidence{}, aicapability.ErrTextCapacityUnknown
	}
	route, err := a.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{
		OrganizationID: org, Operation: aicapability.OperationProductContentDecision, ModelPurpose: purpose, Profile: profile,
	})
	if err != nil {
		return aicapability.TextCapacityEvidence{}, err
	}
	if profile.ProjectSellingPointsOperation() == "" {
		route.Profile = agentconfig.ScopedContentProfileForPrompt(route.Profile, profile.PromptVersion)
	}
	if route.Profile != profile || !route.TextCapacity.CurrentAt(time.Now()) || !route.TextCapacity.MatchesProfile(profile) {
		return aicapability.TextCapacityEvidence{}, aicapability.ErrTextCapacityUnknown
	}
	return route.TextCapacity, nil
}

func (a *productAgentApplication) previewDynamicContentBudget(ctx context.Context, identity agent.ExecutionIdentity, capacity aicapability.TextCapacityEvidence, limits agent.Limits, selection reviewproposal.ContentSelection) (aicapability.TextBudgetRequest, error) {
	if capacity == (aicapability.TextCapacityEvidence{}) {
		return aicapability.TextBudgetRequest{}, nil
	}
	points, err := a.availableAgentModelPoints(ctx, identity)
	if err != nil {
		return aicapability.TextBudgetRequest{}, err
	}
	if points <= 0 {
		return aicapability.TextBudgetRequest{}, orgresource.ErrInsufficientBalance
	}
	return texteino.ContentTextBudget(capacity, limits, agent.Usage{}, points, selection)
}

func (p *workbenchPlanner) dynamicPlanningBudget(ctx context.Context, identity agent.ExecutionIdentity, route governed.QualifiedRoute, executionProfile aicapability.ModelProfile, purpose string) (aicapability.TextBudgetRequest, error) {
	if !route.TextCapacity.CurrentAt(time.Now()) || !route.TextCapacity.MatchesProfile(route.Profile) {
		return aicapability.TextBudgetRequest{}, aicapability.ErrTextCapacityUnknown
	}
	if _, err := p.agent.dynamicContentCapacity(ctx, identity.OrganizationID, executionProfile, purpose); err != nil {
		return aicapability.TextBudgetRequest{}, err
	}
	cost, err := route.Profile.MaximumCost()
	if err != nil {
		return aicapability.TextBudgetRequest{}, err
	}
	points, err := p.agent.availableAgentModelPoints(ctx, identity)
	if err != nil {
		return aicapability.TextBudgetRequest{}, err
	}
	// The same planning shape applies to the two supported product tasks.
	if points <= 0 {
		return aicapability.TextBudgetRequest{}, orgresource.ErrInsufficientBalance
	}
	limits := p.agent.config.Limits
	if !limits.Valid() || limits.Currency != route.Profile.Currency {
		return aicapability.TextBudgetRequest{}, aiworkbench.ErrUnavailable
	}
	tokens := limits.Tokens
	if !route.TextCapacity.UsesEstimate() {
		tokens = min(tokens, route.Profile.MaximumPromptTokens+route.Profile.MaximumCompletionTokens)
		cost = min(cost, limits.CostMicros)
	} else {
		cost = limits.CostMicros
	}
	return aicapability.TextBudgetRequest{
		AllocationVersion: aicapability.QualifiedTextAllocationV1, Capacity: route.TextCapacity,
		TokensRemaining: tokens, CostMicrosRemaining: cost, PointsRemaining: points,
		ModelCallsRemaining: limits.ModelCalls,
	}, nil
}
