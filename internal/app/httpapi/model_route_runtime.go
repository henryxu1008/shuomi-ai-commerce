package httpapi

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
)

func newProductTextRouteResolver(cfg ProductAgentDependencies, policies map[governed.RouteKey]governed.RoutePolicy) (*governed.OrganizationRouteResolver, error) {
	current := cfg.CurrentTextPolicies
	if current == nil {
		current = unavailableSharedTextReader{}
	}
	reader := workbenchPilotTextReader{product: &cfg, current: current, platform: cfg.PlatformChannels, imageTrial: cfg.ImagePlanningTrial, imageTrialPolicy: cfg.ImagePlanningTrialPolicy}
	resolver, err := governed.NewManagedOrganizationRouteResolver(cfg.ChannelCredentials, protectedLegacyTextReader{reader: reader, platform: cfg.PlatformChannels})
	if err != nil {
		return nil, err
	}
	// Use the existing product-agent projection role. The separate execution
	// reader is deliberately not granted access to this metadata view.
	metadata, err := channelstore.New(cfg.RunDB, nil)
	if err == nil {
		resolver = resolver.WithPlainReplyMetadata(metadata)
	}
	return resolver, nil
}

type descriptionPilotScopeKey struct{}

type projectPlanPilotScopeKey struct{}

type projectPlanPilotRequest struct {
	Scope             qualified.BailianProjectPlanPilotScope
	RequirementDigest string
}

type imagePlanningTrialContextKey struct{}

type imagePlanningTrialRequest struct {
	scope  *imageagent.ProductImageTrialScope
	taskID string
}

type workbenchPilotTextReader struct {
	product          *ProductAgentDependencies
	imageTrial       *imageagent.ProductImageTrialScope
	imageTrialPolicy governed.RoutePolicy
	current          governed.RoutePolicyReader
	platform         *qualified.PlatformChannels
}

func (r workbenchPilotTextReader) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if cfg := r.product; cfg != nil && (cfg.ContentOnly || cfg.ContentTitleOnly || cfg.ProductVisionOrganization != "") &&
		(key.Operation == aicapability.OperationProductImageAnalysis || key.Operation == aicapability.OperationOwnProductIntake) {
		if !cfg.managedProductVision(key.OrganizationID) || r.current == nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		policy, err := r.current.ReadPolicy(ctx, key)
		if err != nil {
			return governed.RoutePolicy{}, err
		}
		if !cfg.validProductVisionPolicy(key, policy) {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return policy, nil
	}
	if cfg := r.product; cfg != nil && key.Operation == aicapability.OperationProductAgentDecision && (cfg.ContentOnly || cfg.ContentTitleOnly) {
		if !cfg.OwnedTitleOptimization || !slices.Contains(cfg.AllowedOrganizationIDs, key.OrganizationID) || r.current == nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		policy, err := r.current.ReadPolicy(ctx, key)
		// Preserve the shared reader's unconfigured result for the scoped
		// title consumer. Resolution still stops before any credential read.
		if errors.Is(err, d.ErrNeedsConfiguration) || err == nil && policy.Profile == (aicapability.ModelProfile{}) {
			return governed.RoutePolicy{}, nil
		}
		if err != nil {
			return governed.RoutePolicy{}, err
		}
		if !validOwnedTitleRoute(cfg, key, policy) {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return policy, nil
	}
	if cfg := r.product; cfg != nil && (key.Operation == aicapability.OperationProductSelectionDecision || key.Operation == aicapability.OperationProductResearchDecision) {
		if cfg.ContentOnly || cfg.ContentTitleOnly {
			if !cfg.OwnedResearchSelection || r.current == nil || !slices.Contains(cfg.AllowedOrganizationIDs, key.OrganizationID) {
				return governed.RoutePolicy{}, d.ErrNeedsConfiguration
			}
		}
		policy, err := r.current.ReadPolicy(ctx, key)
		if err != nil {
			return governed.RoutePolicy{}, err
		}
		if policy.Profile.PlatformTextPolicy() || policy.Profile.PlatformMiniUSD() {
			if !validSharedDecisionRoute(cfg, key, policy) {
				return governed.RoutePolicy{}, d.ErrNeedsConfiguration
			}
			return policy, nil
		}
		owned := policy.Profile.BillingMode == aicapability.ModelUsageOnly
		if owned != cfg.OwnedResearchSelection || owned && (policy.CredentialOwner != "" || policy.Profile.AdapterPolicyVersion != governed.OwnedDecisionPolicy || !governed.ValidRouteShape(policy.ShapeProfile(), key.Operation)) {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return policy, nil
	}
	if trial, ok := ctx.Value(imagePlanningTrialContextKey{}).(imagePlanningTrialRequest); ok {
		if r.imageTrial == nil || trial.scope != r.imageTrial || !r.imageTrial.Valid() || time.Now().Unix() >= r.imageTrial.ExpiresUnix ||
			key.OrganizationID != r.imageTrial.OrganizationID || key.Operation != aicapability.OperationProductImagePlanning {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		policy := r.imageTrialPolicy
		profile := policy.ShapeProfile()
		if !profile.ProductImageTrialProfile() {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		cost, err := profile.MaximumCost()
		if err != nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		points, err := profile.OfficialTariff.ReserveTextMicropoints(profile.MaximumPromptTokens, profile.MaximumCompletionTokens)
		if err != nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		policy.CredentialOwner = credential.PlatformOwner
		policy.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: cost, MaximumMicropoints: points}
		if trial.taskID != "" {
			policy.TextCapacity = aicapability.ProductImageTrialCapacity(profile, key.OrganizationID, trial.taskID, r.imageTrial.ExpiresUnix)
		}
		return policy, nil
	}
	if trial, ok := ctx.Value(contentVerificationRouteKey{}).(contentVerificationRoute); ok {
		if key.OrganizationID != trial.source.OrganizationID || key.Operation != aicapability.OperationProductContentDecision ||
			r.platform == nil || r.platform.ContentVerification == nil || r.platform.ContentVerification.Confirmation == nil ||
			*r.platform.ContentVerification.Confirmation != trial.confirmation {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		model, err := r.platform.PreviewBailianContentVerification(ctx, trial.source, trial.original)
		if err != nil {
			return governed.RoutePolicy{}, err
		}
		return governed.RoutePolicy{Profile: model.Profile, TextCapacity: model.Capacity, CredentialOwner: credential.PlatformOwner,
			AdmittedCredentialVersion: model.Profile.CredentialVersion, AdmittedEndpointIdentityDigest: model.Profile.EndpointIdentityDigest}, nil
	}
	if plan, ok := ctx.Value(projectPlanPilotScopeKey{}).(projectPlanPilotRequest); ok {
		if key.OrganizationID != plan.Scope.OrganizationID || key.Operation != aicapability.OperationAIWorkbenchProjectPlan {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		return r.platform.QualifyProjectPlanPilot(ctx, plan.Scope, plan.RequirementDigest)
	}
	if confirmed, ok := ctx.Value(confirmedChatSellingPointsKey{}).(confirmedChatSellingPointsRoute); ok {
		if key.OrganizationID != confirmed.identity.OrganizationID || key.Operation != aicapability.OperationProductContentDecision ||
			aicapability.WorkbenchDirectEvidenceDigest(confirmed.version) == "" || r.platform == nil {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		base, err := r.current.ReadPolicy(ctx, key)
		if err != nil {
			return governed.RoutePolicy{}, err
		}
		if grant, ok := confirmedChatVerificationFrom(ctx); ok {
			if confirmed.identity != grant.Identity || aicapability.WorkbenchDirectEvidenceDigest(confirmed.version) != grant.EvidenceDigest {
				return governed.RoutePolicy{}, d.ErrNeedsConfiguration
			}
			return r.platform.QualifyConfirmedChatVerification(ctx, grant, base)
		}
		return r.platform.QualifyConfirmedChatSellingPoints(ctx, key.OrganizationID, base)
	}
	scope, pilot := ctx.Value(descriptionPilotScopeKey{}).(qualified.BailianDescriptionPilotScope)
	if !pilot {
		policy, err := r.current.ReadPolicy(ctx, key)
		if err == nil && (governed.IsBailianPilotPolicy(policy.Profile.AdapterPolicyVersion) ||
			policy.Profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy) {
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

type protectedLegacyTextReader struct {
	reader   governed.RoutePolicyReader
	platform *qualified.PlatformChannels
}

func (r protectedLegacyTextReader) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	policy, err := r.reader.ReadPolicy(ctx, key)
	if err == nil {
		err = r.platform.CheckLegacyTextConnection(policy.CredentialOwner, policy.Profile.ConnectionID)
	}
	return policy, err
}

// Both decisions require the original deployment scope and room for the
// inspection and proposal. A current model may only tighten those bounds.
func validSharedDecisionRoute(cfg *ProductAgentDependencies, key governed.RouteKey, policy governed.RoutePolicy) bool {
	p := policy.Profile
	if !cfg.OwnedResearchSelection || !slices.Contains(cfg.AllowedOrganizationIDs, key.OrganizationID) || cfg.Limits.ModelCalls < 2 ||
		p != policy.ShapeProfile() || policy.AdmittedCredentialVersion == "" || !governed.SupportsSharedDecision(p, key.Operation) ||
		p.PlatformTextPolicy() && policy.PlatformTextOrganization != key.OrganizationID ||
		p.MaximumPromptTokens > cfg.Limits.Tokens/2-p.MaximumCompletionTokens || p.DeadlineBound > cfg.Limits.Runtime {
		return false
	}
	anchor := cfg.ResearchTextPolicies[key.OrganizationID].Profile
	if key.Operation == aicapability.OperationProductSelectionDecision {
		anchor = cfg.SelectionTextPolicies[key.OrganizationID].Profile
	}
	if anchor.AdapterPolicyVersion != governed.OwnedDecisionPolicy || anchor.PromptVersion != p.PromptVersion || anchor.OutputSchemaVersion != p.OutputSchemaVersion ||
		p.MaximumPromptTokens > anchor.MaximumPromptTokens || p.MaximumCompletionTokens > anchor.MaximumCompletionTokens ||
		p.MaximumInputBytes > anchor.MaximumInputBytes || p.MaximumOutputBytes > anchor.MaximumOutputBytes || p.DeadlineBound > anchor.DeadlineBound {
		return false
	}
	limits := policy.TextPurposeSpendLimits
	if p.BillingMode == aicapability.ModelUsageOnly {
		return policy.CredentialOwner == "" && limits == (aicapability.TextPurposeSpendLimits{})
	}
	cost, err := p.MaximumCost()
	points, pe := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
	return err == nil && pe == nil && policy.CredentialOwner == credential.PlatformOwner && p.Currency == cfg.Limits.Currency &&
		limits.MaximumCostMicros <= cfg.Limits.CostMicros/2 && limits.MaximumMicropoints > 0 && limits.Covers(cost, points) &&
		(!p.PlatformOpenAIText() || p.PlatformTextLimits == limits)
}

// The optional title consumer reads the same published choice at preparation
// and dispatch. It never uses a pilot or a content operation to send a request.
func validOwnedTitleRoute(cfg *ProductAgentDependencies, key governed.RouteKey, policy governed.RoutePolicy) bool {
	p := policy.ShapeProfile()
	if p.PromptVersion != aicapability.ProductTitleProfilePrompt || p.OutputSchemaVersion != aicapability.ProductTitleProfileOutput ||
		p.AdapterPolicyVersion == governed.TitlePilotOpenAIAdapterPolicy || !governed.ValidRouteProfile(p, key.Operation) ||
		p.MaximumPromptTokens+p.MaximumCompletionTokens > cfg.Limits.Tokens {
		return false
	}
	if p.IsSharedProductTitle() {
		if policy.Profile != p || policy.AdmittedCredentialVersion == "" {
			return false
		}
		if p.BillingMode == aicapability.ModelUsageOnly {
			return policy.CredentialOwner == ""
		}
		if policy.CredentialOwner != credential.PlatformOwner || p.Currency != cfg.Limits.Currency {
			return false
		}
		if p.PlatformTextLimits != (aicapability.TextPurposeSpendLimits{}) {
			return policy.TextPurposeSpendLimits == p.PlatformTextLimits && p.PlatformTextLimits.MaximumCostMicros > 0 && p.PlatformTextLimits.MaximumCostMicros <= cfg.Limits.CostMicros
		}
	} else if _, ok := cfg.TextPolicies[key.OrganizationID]; !ok || p.BillingMode == aicapability.ModelUsageOnly {
		return false
	}
	cost, err := p.MaximumCost()
	return err == nil && p.Currency == cfg.Limits.Currency && cost <= cfg.Limits.CostMicros
}
