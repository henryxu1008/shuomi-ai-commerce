package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func newProductTextRouteResolver(cfg ProductAgentDependencies, policies map[governed.RouteKey]governed.RoutePolicy) (*governed.OrganizationRouteResolver, error) {
	current := cfg.CurrentTextPolicies
	if current == nil {
		current = unavailableSharedTextReader{}
	}
	return governed.NewManagedOrganizationRouteResolver(cfg.ChannelCredentials, workbenchPilotTextReader{current: current, platform: cfg.PlatformChannels})
}

type descriptionPilotScopeKey struct{}

type projectPlanPilotScopeKey struct{}

type projectPlanPilotRequest struct {
	Scope             qualified.BailianProjectPlanPilotScope
	RequirementDigest string
}

type workbenchPilotTextReader struct {
	current  governed.RoutePolicyReader
	platform *qualified.PlatformChannels
}

func (r workbenchPilotTextReader) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if plan, ok := ctx.Value(projectPlanPilotScopeKey{}).(projectPlanPilotRequest); ok {
		if key.OrganizationID != plan.Scope.OrganizationID || key.Operation != aicapability.OperationAIWorkbenchProjectPlan {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return r.platform.QualifyProjectPlanPilot(ctx, plan.Scope, plan.RequirementDigest)
	}
	scope, pilot := ctx.Value(descriptionPilotScopeKey{}).(qualified.BailianDescriptionPilotScope)
	if !pilot {
		policy, err := r.current.ReadPolicy(ctx, key)
		if err == nil && policy.Profile.AdapterPolicyVersion == governed.BailianDescriptionPilotPolicy {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return policy, err
	}
	if key.OrganizationID != scope.OrganizationID {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	policies, err := r.platform.QualifyDescriptionPilot(ctx, scope)
	if err != nil {
		return governed.RoutePolicy{}, err
	}
	switch key.Operation {
	case aicapability.OperationAIWorkbenchChatPlan:
		return policies.Planning, nil
	case aicapability.OperationProductContentDecision:
		return policies.Content, nil
	default:
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
}

type unavailableSharedTextReader struct{}

func (unavailableSharedTextReader) ReadPolicy(context.Context, governed.RouteKey) (governed.RoutePolicy, error) {
	return governed.RoutePolicy{}, d.ErrNeedsConfiguration
}
