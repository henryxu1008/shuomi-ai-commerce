package httpapi

import (
	"context"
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
	if cfg := r.product; cfg != nil && (key.Operation == aicapability.OperationProductSelectionDecision || key.Operation == aicapability.OperationProductResearchDecision) {
		if cfg.ContentOnly || cfg.ContentTitleOnly {
			if !cfg.OwnedResearchSelection || len(cfg.AllowedOrganizationIDs) != 1 || key.OrganizationID != cfg.AllowedOrganizationIDs[0] {
				return governed.RoutePolicy{}, d.ErrNeedsConfiguration
			}
		}
		policy, err := r.current.ReadPolicy(ctx, key)
		if err != nil {
			return governed.RoutePolicy{}, err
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
