package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
)

func (p *workbenchPlanner) acceptDirectContent(ctx context.Context, identity authidentity.AuthenticatedIdentity, input aiworkbench.MessageInput, scope *aiworkbench.FrozenScope, projectStep bool, binding agent.Binding) (aiworkbench.PlanPreparer, error) {
	selection, valid := input.WorkScope().DirectSelection()
	if !valid || scope == nil || scope.Scope.Kind != "general" && !projectStep || !input.ValidSelection() ||
		input.BudgetVersion != "" && input.BudgetVersion != aicapability.AuthorizedTextBudgetVersion {
		return nil, aiworkbench.ErrInvalid
	}
	a := p.agent
	if a.selectTitleProfile == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	owner := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	configuration, err := a.configuration.ReadAgent(ctx, owner, a.definition.ID)
	if err != nil {
		return nil, err
	}
	if configuration.Activation != "ENABLED" {
		return nil, agentconfig.ErrNotEnabled
	}
	actor := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	mode, err := a.configuration.ReadExecutionMode(ctx, actor, a.modeSubject())
	if err != nil {
		return nil, err
	}
	if mode.Mode != agent.ModeDefault {
		return nil, aiworkbench.ErrProposalStale
	}
	base, err := a.selectTitleProfile(ctx, actor.OrganizationID)
	if err != nil {
		return nil, err
	}
	profile := agentconfig.ScopedContentProfile(base)
	capacity, err := a.dynamicContentCapacity(ctx, actor.OrganizationID, profile)
	if err != nil {
		return nil, err
	}
	limits := a.config.Limits
	if !limits.Valid() || limits.Currency != profile.Currency {
		return nil, aiworkbench.ErrUnavailable
	}
	const goal = "按已选字段和语言为商品生成待审核的内容。"
	workContext := scope.ProductTaskInput([]aiworkbench.Message{{Author: aiworkbench.AuthorUser, Content: input.Content}})
	model := aicapability.TextProfileSnapshot{Profile: profile, Capacity: capacity, AllocationVersion: aicapability.QualifiedTextAllocationV1}
	if capacity.UsesEstimate() {
		quote, budget, _, err := a.estimateContentDecision(ctx, actor, binding, selection, goal, workContext, model, limits)
		if err != nil {
			return nil, err
		}
		model.Version = aicapability.AuthorizedTextBudgetVersion
		model.FrozenExecutionBudget, model.EstimateApproval = budget, quote.ApprovalDigest
		model.EstimatedMicropoints, model.MaximumMicropoints = quote.Estimate.EstimatedMicropoints, quote.Estimate.CustomerMicropoints
	} else {
		evidence, err := a.workbenchCanonicalText(ctx, actor, binding)
		if err != nil {
			return nil, err
		}
		if _, err := a.previewDynamicContentBudget(ctx, actor, capacity, limits, selection); err != nil {
			return nil, err
		}
		if err := texteino.CheckProductTaskInputLowerBound(actor, profile, workContext, evidence, false); err != nil {
			return nil, err
		}
	}
	raw, err := model.Encode()
	if err != nil {
		return nil, err
	}
	terminal := aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, GoalSummary: goal, AssistantText: "已准备好商品内容方案。确认后开始生成，生成结果会先交给你审核。",
		Proposal: &aiworkbench.ExecutionProposal{
			Scope: scope.Owner, Kind: aiworkbench.ContentTaskKind, GoalSummary: goal,
			OperationID: binding.ContextID, ProductKey: binding.ProductKey, ContextKind: binding.ContextKind,
			CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform,
			ContentSelection: selection, ExecutionLimits: limits, ExecutionModelProfile: raw,
			AgentID: a.definition.ID, AgentVersion: a.definition.Version,
			ObservedAgentRevision: configuration.Revision, ObservedActivationEpoch: configuration.ActivationEpoch,
			ObservedModeRevision: mode.Revision,
		}}
	return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{DirectContent: &terminal, ProductTaskContext: true, FrozenScope: scope, MemberID: actor.MemberID}, nil
	}, nil
}
