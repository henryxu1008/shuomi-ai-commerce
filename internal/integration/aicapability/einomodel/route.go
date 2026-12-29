package einomodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
)

type RouteKey struct {
	ChatPlainReply bool
	ModelPurpose   string
	OrganizationID string
	Operation      aicapability.Operation
}

type RouteReadiness string

const (
	RouteAvailable          RouteReadiness = "AVAILABLE"
	RouteNeedsConfiguration RouteReadiness = "NEEDS_CONFIGURATION"
	RouteUnavailable        RouteReadiness = "UNAVAILABLE"
)

// RoutePolicy is trusted deployment configuration for one organization and
// one capability. The admitted version is bound after restricted provisioning.
type RoutePolicy struct {
	PlatformTextOrganization         string                              `json:"-"`
	CredentialOwner                  string                              `json:"-"`
	ApprovedResponseWireDigest       string                              `json:"-"`
	ChatTextSkillReady               bool                                `json:"-"`
	ProductPlanningReady             bool                                `json:"-"`
	TextPurposeSpendLimits           aicapability.TextPurposeSpendLimits `json:"-"`
	StrictProductPlanningBounds      aicapability.PlanningTokenBounds    `json:"-"`
	ProjectSellingPointsPublished    bool                                `json:"-"`
	ProjectSellingPointsProofVersion string                              `json:"-"`
	ProjectSellingPointsReady        bool                                `json:"-"`
	Profile                          aicapability.ModelProfile
	TextCapacity                     aicapability.TextCapacityEvidence `json:"-"`
	AdmittedCredentialVersion        string
	AdmittedEndpointIdentityDigest   string
}

// ShapeProfile validates a deployment profile before its first credential
// write. An empty admitted version keeps execution unavailable until the
// operator binds the returned row version in deployment configuration.
func (p RoutePolicy) ShapeProfile() aicapability.ModelProfile {
	profile := p.Profile
	profile.CredentialVersion = p.AdmittedCredentialVersion
	if profile.CredentialVersion == "" {
		profile.CredentialVersion = "unadmitted"
	}
	profile.EndpointIdentityDigest = p.AdmittedEndpointIdentityDigest
	return profile
}

type OrganizationRouteResolver struct {
	chatStoreOrganization string
	credentials           credential.SecretReader
	plainReplyMetadata    credential.MetadataReader
	policies              map[RouteKey]RoutePolicy
	current               RoutePolicyReader
}

type RoutePolicyReader interface {
	ReadPolicy(context.Context, RouteKey) (RoutePolicy, error)
}

// Managed mode has a single durable policy source. An unavailable reader must
// never borrow a deployment policy, member credential, or process default.
func NewManagedOrganizationRouteResolver(credentials credential.SecretReader, current RoutePolicyReader) (*OrganizationRouteResolver, error) {
	if current == nil {
		return nil, ErrInvalid
	}
	return &OrganizationRouteResolver{credentials: credentials, current: current}, nil
}

// WithPlainReplyMetadata binds the nonsecret projection for plain replies and owned text.
// Never fall back to the secret reader for Chat discovery, quoting or preview.
func (r *OrganizationRouteResolver) WithPlainReplyMetadata(reader credential.MetadataReader) *OrganizationRouteResolver {
	if r == nil {
		return nil
	}
	copy := *r
	copy.plainReplyMetadata = reader
	return &copy
}

// WithChatStoreIntent binds the standalone classifier to the same managed
// Chat selection on every read. It does not change ordinary message dispatch.
func (r *OrganizationRouteResolver) WithChatStoreIntent(org string) *OrganizationRouteResolver {
	copy := *r
	copy.chatStoreOrganization = org
	return &copy
}

func (r *OrganizationRouteResolver) followsChatStoreIntent(org string) bool {
	return r != nil && org != "" && org == r.chatStoreOrganization
}

// PlainReplyProfile returns the same ordinary Chat profile as dispatch, but
// cannot fetch an API key. The caller must first authorize the current owner.
func (r *OrganizationRouteResolver) PlainReplyProfile(ctx context.Context, input aicapability.TextInputIdentity) (aicapability.ModelProfile, error) {
	if !input.PlainReplyPurpose() || input.ModelPurpose != "" {
		return aicapability.ModelProfile{}, ErrNotDispatched
	}
	route, _, err := r.resolve(ctx, input, true)
	return route.Profile, err
}

// StoreIntentAdmission freezes only the current Chat profile and spending
// limits. The executor resolves the credential again under the original gates.
func (r *OrganizationRouteResolver) StoreIntentAdmission(ctx context.Context, org string) (QualifiedRoute, error) {
	in := aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchStoreRoute}
	route, _, err := r.resolve(ctx, in, r.followsChatStoreIntent(org))
	return route, err
}

// ProductTitleProfile lets the Chat proposal bind the exact title model
// without taking a provider secret. The executor resolves it again at send.
func (r *OrganizationRouteResolver) ProductTitleProfile(ctx context.Context, org string) (aicapability.ModelProfile, error) {
	route, _, err := r.resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationProductAgentDecision}, true)
	return route.Profile, err
}

// ProductContentProfile checks the actual field's policy with metadata only.
// A configuration key or a missing selection cannot choose a model.
func (r *OrganizationRouteResolver) ProductContentProfile(ctx context.Context, org, purpose string) (aicapability.ModelProfile, error) {
	if aicapability.PurposeOperation(purpose) != aicapability.OperationProductContentDecision {
		return aicapability.ModelProfile{}, ErrNotDispatched
	}
	route, _, err := r.resolve(ctx, aicapability.TextInputIdentity{
		OrganizationID: org, Operation: aicapability.OperationProductContentDecision, ModelPurpose: purpose,
	}, true)
	return route.Profile, err
}

func EndpointIdentityDigest(endpoint string) string { return endpointDigest(endpoint) }

func NewOrganizationRouteResolver(credentials credential.SecretReader, policies map[RouteKey]RoutePolicy) (*OrganizationRouteResolver, error) {
	// A separately configured registered consumer may leave this registry
	// empty. Resolve still rejects every unconfigured exact operation.
	if credentials == nil || len(policies) > 128 {
		return nil, ErrInvalid
	}
	frozen := make(map[RouteKey]RoutePolicy, len(policies))
	for key, policy := range policies {
		if policy.CredentialOwner != "" || policy.ChatTextSkillReady || policy.ProductPlanningReady || policy.Profile.UsesProductPlanning() ||
			policy.ProjectSellingPointsPublished || policy.ProjectSellingPointsReady || policy.ProjectSellingPointsProofVersion != "" || policy.Profile.HasProjectSellingPointsVersion() || policy.Profile.BillingMode != "" || key.OrganizationID == "" || len(key.OrganizationID) > 128 ||
			policy.TextCapacity != (aicapability.TextCapacityEvidence{}) || policy.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) ||
			!aicapability.SupportsObservedUsageFailure(key.Operation) ||
			policy.AdmittedEndpointIdentityDigest == "" {
			return nil, ErrInvalid
		}
		if !ValidRouteProfile(policy.ShapeProfile(), key.Operation) {
			return nil, ErrInvalid
		}
		frozen[key] = policy
	}
	return &OrganizationRouteResolver{credentials: credentials, policies: frozen}, nil
}

func (r *OrganizationRouteResolver) Resolve(ctx context.Context, input aicapability.TextInputIdentity) (QualifiedRoute, error) {
	route, _, err := r.resolve(ctx, input, false)
	return route, err
}

// Readiness reads the same scoped policy and credential as Resolve. It is a
// current configuration hint, never execution authorization or provider health.
// ResolveCommerceMetadata verifies the current tenant's selected route without
// opening its credential. Only the unique durable execution claimant may
// subsequently call Resolve for this counted commerce operation.
func (r *OrganizationRouteResolver) ResolveCommerceMetadata(ctx context.Context, input aicapability.TextInputIdentity) (QualifiedRoute, error) {
	if input.Operation != aicapability.OperationCommerceGoalDecision {
		return QualifiedRoute{}, ErrNotDispatched
	}
	route, status, err := r.resolve(ctx, input, true)
	if err != nil || status != RouteAvailable || !route.countedCommerceOwner() || route.APIKey != "" {
		return QualifiedRoute{}, ErrNotDispatched
	}
	return route, nil
}

func (r *OrganizationRouteResolver) Readiness(ctx context.Context, input aicapability.TextInputIdentity) RouteReadiness {
	metadataOnly := r != nil && input.Operation == aicapability.OperationAIWorkbenchStoreRoute && r.followsChatStoreIntent(input.OrganizationID)
	route, status, err := r.resolve(ctx, input, metadataOnly)
	if err == nil && input.Operation == aicapability.OperationAIWorkbenchChatIntent && route.Profile.RequiresWorkbenchSkillBudget() &&
		!route.WorkbenchSkillEstimateReady(input.Operation, time.Now()) {
		return RouteNeedsConfiguration
	}
	return status
}

func (r *OrganizationRouteResolver) resolve(ctx context.Context, input aicapability.TextInputIdentity, metadataOnly bool) (QualifiedRoute, RouteReadiness, error) {
	if r == nil || r.credentials == nil || metadataOnly && r.plainReplyMetadata == nil || ctx == nil || ctx.Err() != nil {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if input.ModelPurpose != "" && aicapability.PurposeOperation(input.ModelPurpose) != input.Operation {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	follow := input.Operation == aicapability.OperationAIWorkbenchStoreRoute && r.followsChatStoreIntent(input.OrganizationID)
	if follow && (r.current == nil || input.ModelPurpose != "" || input.ChatPlainReply) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	policy, ok := r.policies[RouteKey{OrganizationID: input.OrganizationID, Operation: input.Operation}]
	if r.current != nil {
		var err error
		key := RouteKey{ChatPlainReply: input.ChatPlainReply, ModelPurpose: input.ModelPurpose, OrganizationID: input.OrganizationID, Operation: input.Operation}
		if follow {
			key.Operation, key.ChatPlainReply = aicapability.OperationAIWorkbenchChatPlan, true
		}
		policy, err = r.current.ReadPolicy(ctx, key)
		if err != nil {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
		if follow {
			if !allowsChatStoreIntent(policy) {
				return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
			}
			policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = aicapability.StoreIntentPrompt, aicapability.StoreIntentSchema
			policy.Profile.MaximumInputBytes = min(policy.Profile.MaximumInputBytes, 128<<10)
			policy.Profile.MaximumOutputBytes = min(policy.Profile.MaximumOutputBytes, 16<<10)
		}
		ok = true
	}
	if input.Operation == aicapability.OperationAIWorkbenchStoreRoute && !follow &&
		(policy.Profile.PlatformTextPolicy() || platformMiniUSD(policy.Profile)) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if !ok {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if !credential.ValidID(policy.Profile.ConnectionID) || !strings.HasPrefix(policy.AdmittedCredentialVersion, "channel-credential-v1:") {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	sharedVision := aicapability.SharedVisionPolicy(policy.Profile.AdapterPolicyVersion)
	if sharedVision && (r.current == nil || !ValidRouteProfile(policy.Profile, input.Operation) ||
		policy.PlatformTextOrganization != input.OrganizationID || !credential.ValidID(input.OrganizationID) || input.OrganizationID == credential.PlatformOwner ||
		policy.AdmittedCredentialVersion != policy.Profile.CredentialVersion || policy.AdmittedEndpointIdentityDigest != policy.Profile.EndpointIdentityDigest ||
		policy.Profile.BillingMode == aicapability.ModelUsageOnly && (policy.CredentialOwner != "" || policy.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{})) ||
		policy.Profile.BillingMode == aicapability.ModelPlatformPoints && (policy.CredentialOwner != credential.PlatformOwner || policy.TextPurposeSpendLimits.MaximumCostMicros <= 0 || policy.TextPurposeSpendLimits.MaximumMicropoints < 0 ||
			policy.Profile.AdapterPolicyVersion == aicapability.SharedProductVisionPolicy && policy.TextPurposeSpendLimits.MaximumMicropoints == 0)) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	platformBailian := policy.Profile.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || sharedVision && policy.Profile.ProviderID == "bailian"
	platformOpenAI := policy.Profile.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy
	platformPreset := policy.Profile.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy || sharedVision && policy.Profile.ProviderID != "openai" && !platformBailian
	ownedText := policy.Profile.OwnedEnterpriseText()
	sharedDecision := SupportsSharedDecision(policy.Profile, input.Operation)
	if sharedDecision {
		_, validFormat := matchDecision(input.Operation, input.DecisionFormat)
		if r.current == nil || input.ChatPlainReply || input.ChatTextSkill || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts || input.ProductPlanning ||
			input.ModelPurpose != "" || input.Image != nil || len(input.Images) != 0 || input.DirectImagePlanning ||
			(input.Profile != (aicapability.ModelProfile{}) || input.DecisionFormat != "") && (!validFormat || input.Profile != policy.Profile) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	}
	if policy.ChatTextSkillReady && (r.current == nil || input.Operation != aicapability.OperationAIWorkbenchChatPlan || !input.ChatTextSkill) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if policy.Profile.PlatformTextPolicy() && (r.current == nil ||
		ownedText && (policy.CredentialOwner != "" || policy.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{})) ||
		!ownedText && policy.CredentialOwner != credential.PlatformOwner ||
		(platformOpenAI || platformPreset || policy.Profile.BoundedCommerceAction()) && policy.TextPurposeSpendLimits != policy.Profile.PlatformTextLimits ||
		!credential.ValidID(input.OrganizationID) || input.OrganizationID == credential.PlatformOwner || policy.PlatformTextOrganization != input.OrganizationID ||
		policy.AdmittedCredentialVersion != policy.Profile.CredentialVersion || policy.AdmittedEndpointIdentityDigest != policy.Profile.EndpointIdentityDigest ||
		!ValidRouteProfile(policy.Profile, input.Operation) || policy.Profile.OutputSchemaVersion == aicapability.PlainReplyOutput ||
		policy.Profile.PromptVersion == agentconfig.ScopedContentPromptVersion ||
		input.ChatTextSkill && !policy.ChatTextSkillReady || input.ChatProjectStep || input.ProductPlanning || input.ChatGeneralProduct || input.ChatGeneralProductFacts ||
		input.Profile.HasProjectSellingPointsVersion() || input.DecisionFormat != "" && !sharedDecision || input.Image != nil || len(input.Images) != 0 || input.DirectImagePlanning) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	policy.Profile = policy.ShapeProfile()
	if input.Operation == aicapability.OperationCommerceGoalDecision && !metadataOnly {
		// Compare the original approved profile, including price and proof,
		// before fetching any secret for a new/currently rotated route.
		if input.Profile != policy.Profile || input.CommerceTaskBudget == nil || !input.Profile.CommerceDecisionShape() {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	}
	if input.Operation == aicapability.OperationProductAgentDecision && policy.Profile.UsesSharedMiniPolicy() &&
		(r.current == nil || !policy.Profile.IsSharedProductTitle() ||
			policy.Profile.BillingMode == aicapability.ModelUsageOnly && policy.CredentialOwner != "") {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if platformMiniUSD(policy.Profile) && (policy.CredentialOwner != credential.PlatformOwner || r.current == nil || !ValidRouteProfile(policy.Profile, input.Operation)) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if policy.Profile.RegisteredPlainChatProfile() {
		if !input.PlainReplyPurpose() || input.ModelPurpose != "" || r.current == nil || policy.CredentialOwner != "" {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	} else if input.ChatPlainReply {
		owned := policy.CredentialOwner == "" && (policy.Profile.OwnedPlainMini() || ownedText)
		paid := policy.CredentialOwner == credential.PlatformOwner && (policy.Profile.PlatformMiniUSD() || policy.Profile.PlatformTextPolicy())
		if !input.PlainReplyPurpose() || input.ModelPurpose != "" || r.current == nil || (!owned && !paid) ||
			!ValidRouteProfile(policy.Profile, input.Operation) || policy.Profile.OutputSchemaVersion != "ai-workbench-plan-decision-v1" {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
		policy.Profile.PromptVersion = policy.Profile.SharedPlainReplyPrompt()
		policy.Profile.OutputSchemaVersion = aicapability.PlainReplyOutput
	}
	if input.Profile.HasProjectSellingPointsVersion() {
		if r.current == nil || policy.CredentialOwner != credential.PlatformOwner || !policy.ProjectSellingPointsPublished || !policy.ProjectSellingPointsReady ||
			input.Profile.ProjectSellingPointsOperation() != input.Operation || input.ProductPlanning ||
			input.ChatTextSkill || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = input.Profile.PromptVersion, input.Profile.OutputSchemaVersion
		if input.Operation == aicapability.OperationProductContentDecision && policy.Profile.AdapterPolicyVersion == BailianResponsesPolicy {
			policy.Profile.AdapterPolicyVersion = BailianShortBusinessPolicy
		}
		if policy.Profile.AdapterKind == string(AdapterBailianResponses) {
			proof := policy.ProjectSellingPointsProofVersion
			if len(proof) != 64 {
				return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
			}
			digest := sha256.Sum256([]byte(policy.Profile.RoutingPolicyVersion + "\x00" + proof))
			policy.Profile.RoutingPolicyVersion = hex.EncodeToString(digest[:])
		}
		if !SupportsProductPlanning(policy.Profile) {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
	} else if policy.Profile.HasProjectSellingPointsVersion() {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if input.ProductPlanning {
		if r.current == nil || policy.CredentialOwner != credential.PlatformOwner || !policy.ProductPlanningReady ||
			input.Operation != aicapability.OperationAIWorkbenchChatPlan || !SupportsProductPlanning(policy.Profile) ||
			input.ChatTextSkill || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts ||
			input.Profile.AdapterPolicyVersion != "" && !input.Profile.UsesProductPlanning() {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
		policy.Profile.PromptVersion = aicapability.ProductPlanningPromptVersion
		policy.Profile.OutputSchemaVersion = aicapability.ProductPlanningSchemaVersion
	} else if input.Profile.UsesProductPlanning() || policy.Profile.UsesProductPlanning() {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	// Saved personal text skills share the planning budget but keep their
	// original protocol. The same typed input selects it at quote and send.
	frozen, hasFrozenPlanning := aicapability.LookupBailianPlanningPolicy(input.Profile.AdapterPolicyVersion)
	if input.ChatGeneralProductFacts && !input.ChatGeneralProduct ||
		input.Profile.AdapterPolicyVersion != "" && input.ChatGeneralProductFacts != frozen.FullProductFacts {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if input.ChatGeneralProduct && (input.ChatProjectStep || input.ChatTextSkill ||
		input.Operation != aicapability.OperationAIWorkbenchChatPlan ||
		!SupportsBailianGeneralProductPlanning(policy.Profile)) {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if input.Operation == aicapability.OperationAIWorkbenchChatPlan && policy.Profile.AdapterPolicyVersion == BailianShortBusinessPolicy {
		var planningScope aicapability.BailianPlanningScope
		switch {
		case input.ChatTextSkill:
			policy.Profile.AdapterPolicyVersion = BailianResponsesPolicy
		case input.ChatProjectStep:
			planningScope = aicapability.BailianPlanningProjectStep
			policy.Profile.AdapterPolicyVersion = aicapability.BailianBriefProjectStepPolicy
		case input.ChatGeneralProduct:
			planningScope = aicapability.BailianPlanningGeneralProduct
			policy.Profile.AdapterPolicyVersion = aicapability.BailianBriefGeneralProductPolicy
			if input.ChatGeneralProductFacts {
				policy.Profile.AdapterPolicyVersion = aicapability.BailianGeneralProductFactsPolicy
			}
		}
		// A recovered command keeps its exact frozen protocol at dispatch.
		if hasFrozenPlanning && frozen.Scope == planningScope {
			policy.Profile.AdapterPolicyVersion = input.Profile.AdapterPolicyVersion
		}
	}
	if input.Operation == aicapability.OperationAIWorkbenchSkillAuthoring && policy.Profile.AdapterPolicyVersion == BailianShortBusinessPolicy {
		candidate := policy.Profile
		candidate.AdapterPolicyVersion = aicapability.BailianSkillAuthoringJSONPolicy
		if ValidRouteShape(candidate, input.Operation) {
			policy.Profile = candidate
		}
	}
	// Model identity comes only from the qualified definition. One exact current
	// connection observation supplies revision and secret; no model lives there.
	owner := input.OrganizationID
	if policy.CredentialOwner != "" {
		if r.current == nil || policy.CredentialOwner != credential.PlatformOwner {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
		owner = policy.CredentialOwner
	}
	if ownedText || sharedVision && policy.Profile.BillingMode == aicapability.ModelUsageOnly {
		return r.ownedTextRoute(ctx, input.OrganizationID, policy.Profile, metadataOnly)
	}
	var m credential.Metadata
	var apiKey string
	var err error
	if metadataOnly {
		m, err = r.plainReplyMetadata.Metadata(ctx, owner, policy.Profile.ConnectionID)
	} else {
		var row credential.Secret
		if platformPreset {
			reader, ok := r.credentials.(interface {
				ResolvePlatformPresetText(context.Context, string, string) (credential.Secret, error)
			})
			if !ok {
				return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
			}
			row, err = reader.ResolvePlatformPresetText(ctx, policy.Profile.ConnectionID, policy.Profile.CredentialVersion)
		} else if platformBailian {
			reader, ok := r.credentials.(interface {
				ResolvePlatformBailianText(context.Context, string, string) (credential.Secret, error)
			})
			if !ok {
				return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
			}
			row, err = reader.ResolvePlatformBailianText(ctx, policy.Profile.ConnectionID, policy.Profile.CredentialVersion)
		} else {
			row, err = r.credentials.Resolve(ctx, owner, policy.Profile.ConnectionID, policy.Profile.CredentialVersion)
		}
		m, apiKey = row.Metadata, row.APIKey
	}
	if err != nil {
		if err == credential.ErrChanged || err == credential.ErrNotFound {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if (platformMiniUSD(policy.Profile) || sharedVision && policy.Profile.ProviderID == "openai") && (m.Provider != "openai" || m.Channel != credential.OfficialOpenAIChannel || m.BaseURL != credential.OfficialOpenAIBaseURL || m.Region != "global") {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if !m.Enabled || !m.KeyPresent || m.OrganizationID != owner || m.ConnectionID != policy.Profile.ConnectionID || !metadataOnly && strings.TrimSpace(apiKey) == "" || m.Reference != policy.AdmittedCredentialVersion ||
		policy.Profile.AdapterKind != aicapability.GRSaiProductVisionAdapter && endpointDigest(m.BaseURL) != policy.AdmittedEndpointIdentityDigest {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if (input.Operation == aicapability.OperationProductAgentDecision || follow) &&
		policy.Profile.UsesSharedMiniPolicy() && policy.Profile.BillingMode == aicapability.ModelUsageOnly {
		template := credential.OfficialMiniTemplate
		if policy.Profile.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
			template = credential.CompatibleMiniTemplate
		}
		binding := credential.Registration{OrganizationID: owner, ConnectionID: policy.Profile.ConnectionID, Template: template}
		if owner == credential.PlatformOwner || !binding.Matches(m) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	}
	endpoint := m.BaseURL
	if platformPreset {
		desc, ok := providerpreset.PlatformTextProfile(m.Channel)
		if !ok || m != m.WithIdentity() || m.Provider != desc.BillingService || m.Region != desc.Region || m.BaseURL != desc.BaseURL() ||
			m.Channel != policy.Profile.OfficialTariff.Channel || !ValidRouteProfile(policy.Profile, input.Operation) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	}
	switch AdapterKind(policy.Profile.AdapterKind) {
	case AdapterGRSaiGenerateContent:
		if r.current == nil || owner != credential.PlatformOwner || m.BaseURL != credential.GRSaiResponsesBaseURL ||
			m.Provider != "grsai" || m.Channel != credential.GRSaiResponsesChannel || !ValidRouteProfile(policy.Profile, input.Operation) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
		endpoint = aicapability.GRSaiProductVisionEndpoint
	case AdapterOpenAIResponses:
		if r.current == nil || owner != credential.PlatformOwner || m.BaseURL != credential.OfficialOpenAIBaseURL ||
			platformOpenAI && (m.Region != "global" || m != m.WithIdentity()) ||
			m.Provider != "openai" || m.Channel != credential.OfficialOpenAIChannel ||
			!ValidRouteProfile(policy.Profile, input.Operation) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	case AdapterBailianResponses:
		if r.current == nil || owner != credential.PlatformOwner || !ValidAdapterEndpoint(AdapterBailianResponses, m.BaseURL) ||
			m.Provider != credential.BailianResponsesProvider || m.Channel != credential.BailianResponsesChannel ||
			m.Region != credential.BailianResponsesRegion || !ValidRouteProfile(policy.Profile, input.Operation) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	case AdapterGRSaiResponses:
		if r.current == nil || owner != credential.PlatformOwner || m.BaseURL != credential.GRSaiResponsesBaseURL ||
			m.Provider != "grsai" || m.Channel != credential.GRSaiResponsesChannel ||
			!ValidRouteProfile(policy.Profile, input.Operation) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	case AdapterOpenAICompatible:
		if platformBailian {
			if m.Provider != credential.BailianResponsesProvider || m.Channel != providerpreset.PlatformBailianTextSetup ||
				m.Region != credential.BailianResponsesRegion || m.BaseURL == "" || credential.BailianResponsesBaseURL(m.BaseURL) != m.BaseURL ||
				m != m.WithIdentity() || !ValidRouteProfile(policy.Profile, input.Operation) {
				return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
			}
		} else if policy.Profile.RegisteredPlainChatProfile() {
			if m.Provider != "openai" || m.Region != "global" || !registeredPlainEndpoint(policy.Profile.ProviderID, m.BaseURL) ||
				policy.Profile.ProviderID == "openai" && m.Channel != credential.OfficialOpenAIChannel ||
				policy.Profile.ProviderID == "openai-compatible" && m.Channel != credential.CompatibleOpenAIChannel {
				return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
			}
		} else if (input.ChatPlainReply && !platformPreset && !policy.Profile.PlatformMiniUSD() || policy.Profile.IntakeProposalProfile()) && (r.current == nil || policy.CredentialOwner != "" ||
			m.Provider != "openai" || m.Channel != credential.OfficialOpenAIChannel ||
			m.BaseURL != credential.OfficialOpenAIBaseURL || m.Region != "global" ||
			!ValidRouteProfile(policy.Profile, input.Operation)) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
		if policy.Profile.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy &&
			(r.current == nil || owner != credential.PlatformOwner || credential.BailianResponsesBaseURL(m.BaseURL) != m.BaseURL ||
				m.Provider != credential.BailianResponsesProvider || m.Channel != credential.BailianResponsesChannel ||
				m.Region != credential.BailianResponsesRegion || !ValidRouteProfile(policy.Profile, input.Operation)) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	case AdapterQwenCompatible:
	case AdapterClaudeNative:
	case AdapterGoogleGenerateContent:
		if !ValidAdapterEndpoint(AdapterGoogleGenerateContent, m.BaseURL) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	case AdapterGoogleInteractions:
		if !googleinteractions.ValidEndpoint(m.BaseURL) {
			return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
		}
	default:
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	route := QualifiedRoute{CredentialOwner: policy.CredentialOwner, Profile: policy.Profile, Endpoint: endpoint, APIKey: apiKey,
		ProductPlanningReady: policy.ProductPlanningReady, ProjectSellingPointsPublished: policy.ProjectSellingPointsPublished,
		ProjectSellingPointsReady: policy.ProjectSellingPointsReady, TextCapacity: policy.TextCapacity,
		TextPurposeSpendLimits: policy.TextPurposeSpendLimits, ApprovedResponseWireDigest: policy.ApprovedResponseWireDigest}
	if input.ProductPlanning {
		route.strictProductPlanningBounds = policy.StrictProductPlanningBounds
	}
	if input.Budget.StrictProductPlanning {
		profile, ok := route.StrictProductPlanningProfile()
		if !ok || !input.ProductPlanning || input.Operation != aicapability.OperationAIWorkbenchChatPlan ||
			route.TextCapacity != input.Budget.Capacity || !input.Budget.ValidStrictProductPlanning(profile) {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
		route.Profile = profile
	}
	if metadataOnly {
		// Check the same profile and effective endpoint without ever building a
		// usable provider credential or invoking a signing/sending path.
		if _, err := route.Profile.Digest(); err != nil || endpointDigest(route.Endpoint) != route.Profile.EndpointIdentityDigest {
			return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
		}
	} else if !sameRoute(route, route) {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	if route.Profile.SupportsWorkbenchProjectPlanEstimate(input.Operation) && !route.WorkbenchProjectPlanEstimateReady(time.Now()) {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	return route, RouteAvailable, nil
}

// ValidRouteProfile is static protocol qualification, never user permission.
// Each Bailian pilot policy is restricted to its own business operations.
// Google is qualified only for the current title operation and fixed versions.
// SupportsBailianGeneralProductPlanning preserves configured routes outside the fixed schema's bounds.
func SupportsBailianGeneralProductPlanning(profile aicapability.ModelProfile) bool {
	if profile.AdapterPolicyVersion != BailianShortBusinessPolicy {
		return false
	}
	profile.AdapterPolicyVersion = aicapability.BailianBriefGeneralProductPolicy
	return ValidRouteShape(profile, aicapability.OperationAIWorkbenchChatPlan)
}

// SupportsProductPlanning selects implemented Responses protocols. A route
// still needs exact registered model, tariff, credential and deployed evidence.
func SupportsProductPlanning(p aicapability.ModelProfile) bool {
	switch AdapterKind(p.AdapterKind) {
	case AdapterOpenAIResponses:
		return p.AdapterPolicyVersion == OpenAIResponsesPolicy
	case AdapterGRSaiResponses:
		return p.AdapterPolicyVersion == GRSaiResponsesPolicy
	case AdapterBailianResponses:
		return p.AdapterPolicyVersion == BailianShortBusinessPolicy
	}
	return false
}

func ValidRouteShape(p aicapability.ModelProfile, operation aicapability.Operation) bool {
	if operation == aicapability.OperationCommerceGoalDecision || p.CommerceDecisionEvidence != "" {
		return operation == aicapability.OperationCommerceGoalDecision && p.CommerceDecisionShape() && p.ValidateShape() == nil && credential.IsRegisteredConnection(p.ConnectionID) &&
			(p.AdapterPolicyVersion != aicapability.PlatformPresetTextPolicy || validPresetAdapter(AdapterKind(p.AdapterKind), p.ProviderID, p.ModelID))
	}
	if aicapability.SharedVisionPolicy(p.AdapterPolicyVersion) {
		return aicapability.VisionPurpose(p.PromptVersion, p.OutputSchemaVersion) == operation && (p.SharedChatVision() || p.SharedProductVision()) && validFixedAdapterPolicy(AdapterKind(p.AdapterKind), p.ProviderID, p.ModelID, p.AdapterPolicyVersion)
	}
	if p.UsesSharedMiniPolicy() && (operation == aicapability.OperationProductAgentDecision || p.HasProductTitleVersion()) {
		return operation == aicapability.OperationProductAgentDecision && p.SharedProductTitleShape()
	}
	if p.ClaimsSharedDecision(operation) {
		return SupportsSharedDecision(p, operation)
	}
	if p.PlatformTextPolicy() {
		if p.ValidateShape() != nil || !credential.IsRegisteredConnection(p.ConnectionID) || p.MaximumCompletionTokens > 4096 ||
			!p.OwnedEnterpriseText() && !p.PlatformOpenAIShape() && !p.PlatformBailianShape() && !p.PlatformPresetShape() ||
			p.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy && !validPresetAdapter(AdapterKind(p.AdapterKind), p.ProviderID, p.ModelID) {
			return false
		}
		switch operation {
		case aicapability.OperationAIWorkbenchChatPlan:
			return p.PromptVersion == "ai-workbench-chat-plan-v4" && p.OutputSchemaVersion == "ai-workbench-plan-decision-v1" ||
				p.PromptVersion == aicapability.PlainTextReplyPrompt && p.OutputSchemaVersion == aicapability.PlainReplyOutput
		case aicapability.OperationProductContentDecision:
			return p.PromptVersion == agentconfig.ContentPromptVersion && p.OutputSchemaVersion == agentconfig.ContentActionVersion
		case aicapability.OperationAIWorkbenchStoreRoute:
			return p.StoreIntentContract()
		case aicapability.OperationProductAgentDecision:
			return p.SharedProductTitleShape()
		default:
			return false
		}
	}
	if aicapability.RegisteredPlainReplyPolicy(p.AdapterPolicyVersion) || p.PromptVersion == aicapability.RegisteredPlainChatPrompt || p.OutputSchemaVersion == aicapability.RegisteredPlainChatOutput {
		return operation == aicapability.OperationAIWorkbenchChatPlan && p.RegisteredPlainChatProfile()
	}
	if aicapability.HasIntakeVersion(p.PromptVersion, p.OutputSchemaVersion) {
		return operation == aicapability.OperationOwnProductIntake && p.IntakeProposalProfile() && p.EndpointIdentityDigest == EndpointIdentityDigest(TitlePilotOpenAIEndpoint) && credential.IsRegisteredConnection(p.ConnectionID)
	}
	if agentconfig.SellingPointFactsAction(p.OutputSchemaVersion) &&
		(operation != aicapability.OperationProductContentDecision || !agentconfig.ContentSellingPointFactsProfile(p)) {
		return false
	}
	if p.HasProjectSellingPointsVersion() && (p.ProjectSellingPointsOperation() != operation || !SupportsProductPlanning(p)) {
		return false
	}
	if p.PromptVersion == aicapability.ProductPlanningPromptVersion || p.OutputSchemaVersion == aicapability.ProductPlanningSchemaVersion {
		if !p.UsesProductPlanning() || operation != aicapability.OperationAIWorkbenchChatPlan || !SupportsProductPlanning(p) {
			return false
		}
	}
	// This adapter policy is only available through the platform verification owner.
	if p.AdapterPolicyVersion == BailianShortTaskVerificationPolicy {
		return false
	}
	if p.ValidateShape() != nil || !validFixedAdapterPolicy(AdapterKind(p.AdapterKind), p.ProviderID, p.ModelID, p.AdapterPolicyVersion) {
		return false
	}
	if (AdapterKind(p.AdapterKind) == AdapterGoogleGenerateContent || AdapterKind(p.AdapterKind) == AdapterQwenCompatible ||
		p.AdapterPolicyVersion == aicapability.EinoClaudeTextPolicy) && !ReferenceMappingReady(p) {
		return false
	}
	if OfficialOpenAIResponsesPolicy(p.AdapterPolicyVersion) {
		if p.AdapterPolicyVersion == OpenAIRegisteredResponsesPolicy && p.BillingMode != aicapability.ModelPlatformPoints {
			return false
		}
		return p.EndpointIdentityDigest == EndpointIdentityDigest(credential.OfficialOpenAIBaseURL) &&
			credential.IsRegisteredConnection(p.ConnectionID) && ReferenceMappingReady(p) &&
			p.ImagePromptTokenEstimate == 0 && aicapability.SupportsObservedUsageFailure(operation) && !aicapability.VisionTextOperation(operation) &&
			p.MaximumPromptTokens <= 272000 && p.MaximumCompletionTokens >= 16 && p.MaximumCompletionTokens <= 4096
	}
	if AdapterKind(p.AdapterKind) == AdapterBailianResponses {
		if !credential.IsRegisteredConnection(p.ConnectionID) || p.EndpointIdentityDigest == "" || !ReferenceMappingReady(p) ||
			p.ImagePromptTokenEstimate != 0 || !aicapability.SupportsObservedUsageFailure(operation) || aicapability.VisionTextOperation(operation) ||
			p.MaximumCompletionTokens < 16 {
			return false
		}
		if _, structured := aicapability.LookupBailianPlanningPolicy(p.AdapterPolicyVersion); structured {
			return operation == aicapability.OperationAIWorkbenchChatPlan &&
				p.MaximumPromptTokens <= aicapability.BailianPlanningInputCap && p.MaximumCompletionTokens <= aicapability.BailianPlanningOutputCap
		}
		switch p.AdapterPolicyVersion {
		case aicapability.BailianSkillAuthoringJSONPolicy:
			return operation == aicapability.OperationAIWorkbenchSkillAuthoring && p.BillingMode == aicapability.ModelPlatformPoints &&
				p.MaximumPromptTokens <= aicapability.BailianSkillAuthoringInputCap && p.MaximumCompletionTokens <= aicapability.BailianSkillAuthoringOutputCap
		case BailianShortBusinessPolicy:
			return (BailianShortBusinessPurpose(operation) || operation == aicapability.OperationProductContentDecision &&
				p.ProjectSellingPointsOperation() == operation) && p.MaximumPromptTokens <= 272000 && p.MaximumCompletionTokens <= 4096
		case BailianProjectPlanPilotPolicy:
			return operation == aicapability.OperationAIWorkbenchProjectPlan &&
				p.MaximumPromptTokens <= BailianProjectPlanInputCap && p.MaximumCompletionTokens <= BailianProjectPlanOutputCap
		case aicapability.BailianOptionalProjectPlanPolicy, aicapability.BailianEstimatedProjectPlanPolicy:
			return operation == aicapability.OperationAIWorkbenchProjectPlan && p.BillingMode == aicapability.ModelPlatformPoints &&
				p.MaximumPromptTokens <= BailianProjectPlanInputCap && p.MaximumCompletionTokens <= BailianProjectPlanOutputCap
		case aicapability.BailianProjectSellingPointsPolicy, aicapability.BailianProjectSellingPointsNonThinkingPolicy,
			aicapability.BailianProjectOneShortSellingPointPolicy, aicapability.BailianProjectTwoShortSellingPointsPolicy,
			aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy:
			return operation == aicapability.OperationProductContentDecision && p.BillingMode != aicapability.ModelUsageOnly &&
				p.MaximumPromptTokens <= 8000 && p.MaximumCompletionTokens <= 500 &&
				(p.AdapterPolicyVersion == aicapability.BailianProjectSellingPointsPolicy || p.BillingMode == aicapability.ModelPlatformPoints)
		case BailianDescriptionPilotPolicy:
			return p.MaximumCompletionTokens <= BailianDescriptionOutputCap &&
				(operation == aicapability.OperationAIWorkbenchChatPlan && p.MaximumPromptTokens <= BailianDescriptionPlanningInputCap ||
					operation == aicapability.OperationProductContentDecision && p.MaximumPromptTokens <= BailianDescriptionContentInputCap)
		case aicapability.BailianConfirmedChatSellingPointsPolicy:
			return operation == aicapability.OperationProductContentDecision && p.BillingMode == aicapability.ModelPlatformPoints &&
				agentconfig.ContentSellingPointFactsProfile(p) &&
				p.MaximumPromptTokens <= 8192 && p.MaximumCompletionTokens <= ResponsesTextMaximumOutputTokens
		case BailianContentVerificationPolicy, BailianBuyerCopyVerificationPolicy:
			return operation == aicapability.OperationProductContentDecision && p.BillingMode == aicapability.ModelPlatformPoints &&
				p.PromptVersion == agentconfig.BailianScopedContentPromptVersion &&
				(p.OutputSchemaVersion == agentconfig.ContentActionVersion || agentconfig.ContentSellingPointFactsProfile(p)) &&
				p.MaximumPromptTokens <= 8192 && p.MaximumCompletionTokens <= ResponsesTextMaximumOutputTokens
		}
		return p.MaximumPromptTokens <= 272000 && p.MaximumCompletionTokens <= 4096
	}
	if p.AdapterPolicyVersion == GRSaiResponsesPolicy {
		return p.EndpointIdentityDigest == EndpointIdentityDigest(credential.GRSaiResponsesBaseURL) &&
			credential.IsRegisteredConnection(p.ConnectionID) && ReferenceMappingReady(p) &&
			p.ImagePromptTokenEstimate == 0 && !aicapability.VisionTextOperation(operation) && p.MaximumCompletionTokens <= 4096
	}
	if p.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy {
		return operation == aicapability.OperationProductAgentDecision && p.ImagePromptTokenEstimate == 0 &&
			p.MaximumPromptTokens == TitlePilotPromptTokens && p.MaximumCompletionTokens == TitlePilotCompletionTokens &&
			p.EndpointIdentityDigest == EndpointIdentityDigest(TitlePilotOpenAIEndpoint)
	}
	if p.AdapterPolicyVersion == OwnedDecisionPolicy || p.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy || p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
		identity := p.EndpointIdentityDigest == EndpointIdentityDigest(TitlePilotOpenAIEndpoint) && p.UsageMappingVersion == "openai-text-v1"
		if operation == aicapability.OperationProductResearchDecision || operation == aicapability.OperationProductSelectionDecision {
			return p.AdapterPolicyVersion == OwnedDecisionPolicy && identity && p.BillingMode == aicapability.ModelUsageOnly &&
				p.ImagePromptTokenEstimate == 0 && p.MaximumCompletionTokens <= 4096 &&
				(operation == aicapability.OperationProductResearchDecision && p.PromptVersion == agentconfig.ResearchPromptVersion && p.OutputSchemaVersion == agentconfig.ResearchActionVersion ||
					operation == aicapability.OperationProductSelectionDecision && p.PromptVersion == agentconfig.SelectionPromptVersion && p.OutputSchemaVersion == agentconfig.SelectionActionVersion)
		}
		if p.AdapterPolicyVersion == OwnedDecisionPolicy {
			return false
		}
		if p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
			identity = (p.ConnectionID == "" || credential.IsRegisteredConnection(p.ConnectionID)) && p.UsageMappingVersion == aicapability.ReferenceTextTotalsV1
		}
		return (operation == aicapability.OperationAIWorkbenchChatPlan || operation == aicapability.OperationAIWorkbenchStoreRoute || operation == aicapability.OperationAIWorkbenchChatIntent ||
			operation == aicapability.OperationAIWorkbenchSkillAuthoring || operation == aicapability.OperationAIWorkbenchProjectPlan || operation == aicapability.OperationProductContentDecision) &&
			identity && p.ImagePromptTokenEstimate == 0 && p.MaximumCompletionTokens <= 4096
	}
	if p.AdapterKind == aicapability.GRSaiProductVisionAdapter || p.AdapterPolicyVersion == aicapability.GRSaiProductVisionPolicy {
		return operation == aicapability.OperationProductImagePlanning && (p.ProductImageTrialProfile() || p.GRSaiPublicProductImageProfile())
	}
	if p.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
		return operation == aicapability.OperationProductImagePlanning && credential.IsRegisteredConnection(p.ConnectionID) && p.BailianProductVisionShape()
	}
	if operation == aicapability.OperationProductImagePlanning {
		return p.ProductImagePlanningProfileShape()
	}
	if operation == aicapability.OperationAIWorkbenchChatImages {
		return aicapability.ChatImageProfileShape(p) && p.EndpointIdentityDigest == EndpointIdentityDigest(TitlePilotOpenAIEndpoint)
	}
	if p.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy {
		return false
	}
	if aicapability.VisionTextOperation(operation) {
		return aicapability.SingleImageProfileShape(p)
	}
	if aicapability.SingleImagePurpose(p.AdapterPolicyVersion) || p.ImagePromptTokenEstimate != 0 {
		return false
	}
	if AdapterKind(p.AdapterKind) != AdapterGoogleInteractions {
		return true
	}
	return operation == aicapability.OperationProductAgentDecision && p.ProviderID == "google" && p.ModelID == googleinteractions.Model &&
		p.AdapterPolicyVersion == googleinteractions.AdapterPolicyVersion && p.UsageMappingVersion == googleinteractions.UsageMappingVersion &&
		p.MaximumInputBytes <= 128<<10 && p.MaximumOutputBytes <= 256<<10
}

var _ interface {
	Resolve(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error)
} = (*OrganizationRouteResolver)(nil)

// The plain-only registration is authoritative but has no structured output
// qualification. Never fall through to the planning/default account in that case.
func allowsChatStoreIntent(policy RoutePolicy) bool {
	p := policy.Profile
	if p != policy.ShapeProfile() || p.OutputSchemaVersion != "ai-workbench-plan-decision-v1" ||
		!ValidRouteProfile(p, aicapability.OperationAIWorkbenchChatPlan) {
		return false
	}
	if p.BillingMode == aicapability.ModelUsageOnly {
		return policy.CredentialOwner == "" && policy.TextPurposeSpendLimits == (aicapability.TextPurposeSpendLimits{}) &&
			(p.OwnedPlainMini() || p.OwnedEnterpriseText())
	}
	return policy.CredentialOwner == credential.PlatformOwner && (p.PlatformMiniUSD() || p.PlatformEnterpriseText()) &&
		policy.TextPurposeSpendLimits.MaximumCostMicros > 0 && policy.TextPurposeSpendLimits.MaximumMicropoints >= 0
}

func platformMiniUSD(p aicapability.ModelProfile) bool {
	return p.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy && p.Currency == "USD"
}

func ValidRouteProfile(p aicapability.ModelProfile, operation aicapability.Operation) bool {
	if aicapability.SharedVisionPolicy(p.AdapterPolicyVersion) {
		return ValidRouteShape(p, operation)
	}
	if p.ClaimsSharedDecision(operation) {
		return SupportsSharedDecision(p, operation)
	}
	if operation == aicapability.OperationProductAgentDecision && p.UsesSharedMiniPolicy() {
		return p.IsSharedProductTitle()
	}
	if p.PlatformTextPolicy() {
		// Product content projects this variant only after Workbench context
		// authorization. The stored shape and resolver still require the base.
		if operation == aicapability.OperationProductContentDecision && p.PromptVersion == agentconfig.ScopedContentPromptVersion {
			p.PromptVersion = agentconfig.ContentPromptVersion
		}
		return p.UnifiedEnterpriseText() && ValidRouteShape(p, operation)
	}
	if p.BillingMode == aicapability.ModelUsageOnly {
		return credential.IsRegisteredConnection(p.ConnectionID) &&
			(p.IntakeProposalProfile() || p.RegisteredPlainChatProfile() || p.AdapterPolicyVersion == OwnedDecisionPolicy || p.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy || p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy ||
				p.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy && p.UsageMappingVersion == "openai-text-v1") &&
			p.Validate() == nil && ValidRouteShape(p, operation)
	}
	if OfficialOpenAIResponsesPolicy(p.AdapterPolicyVersion) {
		t := p.OfficialTariff
		in, out, err := t.ReferenceCNYTextRates()
		if p.BillingMode != aicapability.ModelPlatformPoints || t.Channel != credential.OfficialOpenAIChannel ||
			t.Model != p.ModelID || t.WireModel != "" || err != nil ||
			p.Currency != "CNY" || p.CostPricingVersion != t.PriceVersion || p.InputMicrosPerMillion != in || p.OutputMicrosPerMillion != out {
			return false
		}
	}
	if AdapterKind(p.AdapterKind) == AdapterBailianResponses {
		t := p.OfficialTariff
		if p.BillingMode != aicapability.ModelPlatformPoints || !t.IsReferenceEstimate() ||
			t.Channel != credential.BailianResponsesChannel || t.Model != credential.BailianResponsesModel ||
			t.WireModel != "" || t.Currency != "CNY" || p.Currency != "CNY" || p.CostPricingVersion != t.PriceVersion ||
			p.InputMicrosPerMillion != t.Rates.InputText || p.OutputMicrosPerMillion != t.Rates.OutputText {
			return false
		}
	}
	if p.AdapterPolicyVersion == GRSaiResponsesPolicy && (p.BillingMode != aicapability.ModelPlatformPoints ||
		p.OfficialTariff.Channel != credential.GRSaiResponsesChannel || !p.OfficialTariff.IsReferenceEstimate()) {
		return false
	}
	if platformMiniUSD(p) {
		if (operation != aicapability.OperationAIWorkbenchChatPlan && operation != aicapability.OperationProductContentDecision &&
			!(operation == aicapability.OperationAIWorkbenchStoreRoute && p.StoreIntentContract())) || !p.PlatformMiniUSD() {
			return false
		}
	} else if p.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy && (p.OfficialTariff.Channel != "openai-direct" || !p.CNYRatesCoverUSDTariff()) {
		return false
	}
	if p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy && (!credential.IsRegisteredConnection(p.ConnectionID) ||
		p.OfficialTariff.Channel != credential.CompatibleOpenAIChannel || !p.OfficialTariff.IsReferenceEstimate()) {
		return false
	}
	if p.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy && !p.BailianProductVisionProfile() {
		return false
	}
	return p.Validate() == nil && ValidRouteShape(p, operation) &&
		((p.AdapterKind != string(AdapterGoogleGenerateContent) && p.AdapterKind != string(AdapterQwenCompatible) &&
			p.AdapterPolicyVersion != aicapability.EinoClaudeTextPolicy && p.AdapterPolicyVersion != aicapability.EinoOpenAIImagePolicy) ||
			p.OfficialTariff.IsReferenceEstimate())
}

// OwnedDecisionTemplates checks the two bounded deployment anchors. Current
// selection and connection ownership still come from the managed reader.
func OwnedDecisionTemplates(orgs []string, research, selection map[string]RoutePolicy, tokens int64) bool {
	if len(orgs) != len(research) || len(orgs) != len(selection) || agentconfig.OrganizationSet(orgs) == nil {
		return false
	}
	valid := func(p RoutePolicy, op aicapability.Operation) bool {
		profile := p.ShapeProfile()
		return p.CredentialOwner == "" && profile.AdapterPolicyVersion == OwnedDecisionPolicy &&
			ValidRouteShape(profile, op) && profile.MaximumCompletionTokens <= tokens/2 && profile.MaximumPromptTokens <= tokens/2-profile.MaximumCompletionTokens
	}
	for _, org := range orgs {
		if !valid(research[org], aicapability.OperationProductResearchDecision) || !valid(selection[org], aicapability.OperationProductSelectionDecision) {
			return false
		}
	}
	return true
}
