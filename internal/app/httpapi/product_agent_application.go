package httpapi

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	qualification "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/commercetoolauth"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/knowledgeauth"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	agentstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillsandbox"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/readiness/tools/readinessinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset/tools/assetinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"go.opentelemetry.io/otel"
	"gorm.io/gorm"
)

// ProductAgentDependencies are supplied by the current application owner. Pools
// and the manager are caller-owned. Construction never installs schema, creates
// entitlements, calls the model or edits a Product.
type ProductAgentDependencies struct {
	ConfirmedSellingPointScope *contentagent.ConfirmedSellingPointScope

	ImagePlanningTrial            *imageagent.ProductImageTrialScope
	ImagePlanningTrialPolicy      governed.RoutePolicy
	ScriptSandbox                 *skillsandbox.Config
	ScriptTrialIdentity           *agent.ExecutionIdentity
	ChannelCredentials            channelcredential.SecretReader
	CurrentTextPolicies           governed.RoutePolicyReader
	PlatformChannels              *qualified.PlatformChannels
	Knowledge                     *knowledge.Service
	RunDB, AssetDB, ReviewDB      *gorm.DB
	PointAccountingDB             *gorm.DB
	Ledger                        ProductAgentInvocationLedger
	TextPolicies                  map[string]governed.RoutePolicy
	ContentTextPolicies           map[string]governed.RoutePolicy
	MaterialsTextPolicies         map[string]governed.RoutePolicy
	DiagnosisTextPolicies         map[string]governed.RoutePolicy
	ResearchTextPolicies          map[string]governed.RoutePolicy
	SelectionTextPolicies         map[string]governed.RoutePolicy
	ImageAnalysisPolicies         map[string]governed.RoutePolicy
	ProductVisionOrganization     string
	Enabled                       bool
	ContentOnly                   bool
	ContentConfigurationOnly      bool
	OwnedTitleOptimization        bool
	OwnedResearchSelection        bool
	ContentImageConfigurationOnly bool
	ContentTitleOnly              bool
	AllowedOrganizationIDs        []string
	Limits                        agent.Limits
	// Code-owned transport injection for isolated protocol fixtures; never
	// populated by the deployment manifest or browser input.
	TextTransport      http.RoundTripper   `json:"-"`
	TextLogger         *logrus.Entry       `json:"-"`
	TitlePilotOperator *TitlePilotOperator `json:"-"`
	titlePilotApproval titlePilotApproval
	// An isolated title assembly selects this route independently of payer readiness.
	BailianAcquisitionTitle   *qualification.BailianAcquisitionTitleBinding
	platformTextDescription   bool
	platformTextSellingPoints bool
	nativeTitle               *isolatedNativeContentConfig
	nativeSellingPoints       *isolatedNativeContentConfig
	nativeDescription         *isolatedNativeContentConfig
}

type isolatedNativeContentConfig struct {
	sendPolicy func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)
}

type ProductAgentInvocationLedger interface {
	governed.InvocationLedger
	governed.InvocationTerminalReserver
	InvocationTerminalDB(context.Context, string, string, *gorm.DB) *gorm.DB
	orgresourceadapter.ModelInvocationFactReader
	SetUsageSettler(aicapability.InvocationUsageSettler)
}

type scriptControlExecutor interface {
	agent.ScriptExecutor
	CheckControl(context.Context) error
}

type productAgentApplication struct {
	script                  scriptControlExecutor
	scriptDescriptor        agent.ScriptDescriptor
	scriptDependencies      commercetool.InvocationDependencies
	workbenchScopes         *aiWorkbenchApplication
	ownProducts             ownProductReader
	ownIntake               *ownIntakeApplication
	ownProductAnalysis      *ownedProposalRoute
	skills                  *skillstore.Store
	materials               *listingMaterialsApplication
	content                 *productAgentApplication
	configuration           *configstore.Store
	snapshots               catalog.CompleteSnapshotReader
	reviewLookup            review.AppliedPublicationLookup
	model                   *texteino.AgentTextModel
	selectTitleProfile      func(context.Context, string) (aicapability.ModelProfile, error)
	titleRoutes             *governed.OrganizationRouteResolver
	definition              commercetool.AgentDefinition
	context                 *knowledge.ContextService
	runtime                 *einoruntime.Runtime
	titlePilotFixed         *einoruntime.Runtime
	descriptionPilotFixed   *einoruntime.Runtime
	directOwnTitle          *einoruntime.Runtime
	bailianContentPreRead   *einoruntime.Runtime
	nativeWorkbenchTitle    *einoruntime.Runtime
	titlePilotPublisher     *sourcing.InternalProducer
	store                   *agentstore.Store
	reviews                 *review.Service
	policyAdoption          *review.PolicyAdoptionService
	executionPolicyAdoption *review.PolicyAdoptionService
	receipts                sourcing.PublishedAcquisitionReader
	resolver                organizationIdentityResolver
	originExecution         func(context.Context, agent.ExecutionIdentity) error
	originRoles             func(context.Context, agent.ExecutionIdentity) ([]string, error)
	organizationStatus      workbenchcontext.OrganizationBusinessStatusChecker
	authorizer              *authz.ListingKitAuthorizer
	config                  ProductAgentDependencies
	canonical               *canonicalinspect.Invoker
	sources                 *sourceevidenceinspect.Invoker
	assets                  *assetinspect.Invoker
	imageAdvice             *assetinspect.Invoker
	readiness               *readinessinspect.Invoker
	points                  *orgresourceadapter.GormModelInvocationRepository
	textAdmission           *governed.BoundedAdmission
	listingExecution        *listingProductAgent
	executionSource         *sourcing.ExecutionPublicationGateway
	scheduledSource         *sourcing.ExecutionPublicationGateway
	scheduledReceipts       sourcing.PublishedAcquisitionReader
	scheduledReviews        *review.ExecutionCandidateService
	executionReviews        *review.ExecutionCandidateService
	executionReviewLookup   review.AppliedPublicationLookup
}

func buildProductAgentApplication(ctx context.Context, productDB *gorm.DB, receipts sourcing.PublishedAcquisitionReader, resolver organizationIdentityResolver, auth *authz.ListingKitAuthorizer, cfg ProductAgentDependencies) (*productAgentApplication, error) {
	if !cfg.Enabled || !cfg.Limits.Valid() || cfg.Limits.Runtime > 2*time.Minute || cfg.Limits.Steps > 16 || cfg.Limits.ModelCalls > 8 || productDB == nil || !cfg.ContentTitleOnly && !cfg.ContentOnly && cfg.AssetDB == nil || receipts == nil || resolver == nil || auth == nil {
		return nil, agent.ErrUnavailable
	}
	if cfg.OwnedTitleOptimization && (!cfg.ContentOnly || !cfg.ContentImageConfigurationOnly || cfg.CurrentTextPolicies == nil || cfg.TitlePilotOperator != nil || cfg.AssetDB == nil) {
		return nil, agent.ErrUnavailable
	}
	if org := cfg.ProductVisionOrganization; org != "" && (!cfg.managedProductVision(org) || cfg.ChannelCredentials == nil) {
		return nil, agent.ErrUnavailable
	}
	if cfg.OwnedResearchSelection && (!cfg.ContentOnly || !cfg.ContentImageConfigurationOnly || cfg.CurrentTextPolicies == nil || !governed.OwnedDecisionTemplates(cfg.AllowedOrganizationIDs, cfg.ResearchTextPolicies, cfg.SelectionTextPolicies, cfg.Limits.Tokens)) {
		return nil, agent.ErrUnavailable
	}
	if cfg.ContentTitleOnly && cfg.ContentOnly {
		return nil, agent.ErrUnavailable
	}
	if (cfg.ContentTitleOnly || cfg.ContentOnly) && (!cfg.OwnedTitleOptimization && (cfg.AssetDB != nil || len(cfg.TextPolicies) != 0) || len(cfg.ContentTextPolicies) == 0 || len(cfg.MaterialsTextPolicies) != 0 || !cfg.OwnedResearchSelection && (len(cfg.ResearchTextPolicies) != 0 || len(cfg.SelectionTextPolicies) != 0) || len(cfg.DiagnosisTextPolicies) != 0 || len(cfg.ImageAnalysisPolicies) != 0) {
		return nil, agent.ErrUnavailable
	}
	allowedOrganizations := agentconfig.OrganizationSet(cfg.AllowedOrganizationIDs)
	if allowedOrganizations == nil {
		return nil, agent.ErrUnavailable
	}
	for organizationID, policy := range cfg.TextPolicies {
		profile := policy.ShapeProfile()
		costMicros, err := profile.MaximumCost()
		if !allowedOrganizations[organizationID] || !governed.ValidRouteShape(profile, aicapability.OperationProductAgentDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.Limits.Tokens || costMicros > cfg.Limits.CostMicros {
			return nil, agent.ErrUnavailable
		}
	}
	for organizationID, policy := range cfg.ContentTextPolicies {
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !allowedOrganizations[organizationID] || profile.PromptVersion != agentconfig.ContentPromptVersion || profile.OutputSchemaVersion != agentconfig.ContentActionVersion || !governed.ValidRouteShape(profile, aicapability.OperationProductContentDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.Limits.Tokens || cost > cfg.Limits.CostMicros {
			return nil, agent.ErrUnavailable
		}
	}
	for org, policy := range cfg.MaterialsTextPolicies {
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !allowedOrganizations[org] || profile.PromptVersion != agentconfig.MaterialsPromptVersion || profile.OutputSchemaVersion != agentconfig.MaterialsActionVersion || !governed.ValidRouteShape(profile, aicapability.OperationListingMaterialsDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.Limits.Tokens || cost > cfg.Limits.CostMicros {
			return nil, agent.ErrUnavailable
		}
	}
	for org, policy := range cfg.ResearchTextPolicies {
		if cfg.Limits.Steps < 4 || cfg.Limits.ModelCalls < 2 {
			return nil, agent.ErrUnavailable
		}
		if cfg.OwnedResearchSelection {
			continue
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !allowedOrganizations[org] || profile.PromptVersion != agentconfig.ResearchPromptVersion || profile.OutputSchemaVersion != agentconfig.ResearchActionVersion || !governed.ValidRouteShape(profile, aicapability.OperationProductResearchDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumCompletionTokens > cfg.Limits.Tokens/2 || profile.MaximumPromptTokens > cfg.Limits.Tokens/2-profile.MaximumCompletionTokens || cost > cfg.Limits.CostMicros/2 {
			return nil, agent.ErrUnavailable
		}
	}

	for org, policy := range cfg.SelectionTextPolicies {
		if cfg.Limits.Steps < 4 || cfg.Limits.ModelCalls < 2 {
			return nil, agent.ErrUnavailable
		}
		if cfg.OwnedResearchSelection {
			continue
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !allowedOrganizations[org] || profile.PromptVersion != agentconfig.SelectionPromptVersion || profile.OutputSchemaVersion != agentconfig.SelectionActionVersion || !governed.ValidRouteShape(profile, aicapability.OperationProductSelectionDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumCompletionTokens > cfg.Limits.Tokens/2 || profile.MaximumPromptTokens > cfg.Limits.Tokens/2-profile.MaximumCompletionTokens || cost > cfg.Limits.CostMicros/2 {
			return nil, agent.ErrUnavailable
		}
	}

	for org, policy := range cfg.DiagnosisTextPolicies {
		if cfg.Limits.Steps < 4 || cfg.Limits.ModelCalls < 2 {
			return nil, agent.ErrUnavailable
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !allowedOrganizations[org] || profile.PromptVersion != agentconfig.DiagnosisPromptVersion || profile.OutputSchemaVersion != agentconfig.DiagnosisActionVersion || !governed.ValidRouteShape(profile, aicapability.OperationShopDiagnosisDecision) || profile.Currency != cfg.Limits.Currency || err != nil || profile.MaximumCompletionTokens > cfg.Limits.Tokens/2 || profile.MaximumPromptTokens > cfg.Limits.Tokens/2-profile.MaximumCompletionTokens || cost > cfg.Limits.CostMicros/2 {
			return nil, agent.ErrUnavailable
		}
	}
	if cfg.PointAccountingDB == nil || cfg.Ledger == nil {
		return nil, agent.ErrUnavailable
	}
	for org, policy := range cfg.ImageAnalysisPolicies {
		if !allowedOrganizations[org] || !agentconfig.ImageAnalysisProfileAdmissible(policy.ShapeProfile(), cfg.Limits) {
			return nil, agent.ErrUnavailable
		}
	}
	if err := aistore.VerifyModelPointInvocationStartupSchema(ctx, cfg.RunDB); err != nil {
		return nil, err
	}
	for _, table := range []string{"product_agent_runs", "product_agent_tool_calls"} {
		if cfg.RunDB == nil || !cfg.RunDB.Migrator().HasTable(table) {
			return nil, agent.ErrUnavailable
		}
	}
	if !productReviewSchemaReady(productDB) {
		return nil, agent.ErrUnavailable
	}
	a := &productAgentApplication{receipts: receipts, resolver: resolver, authorizer: auth, config: cfg}
	if (cfg.platformTextDescription || cfg.platformTextSellingPoints) &&
		(cfg.PlatformChannels == nil || cfg.PlatformChannels.IsolatedPlatformTextTitle == nil) {
		return nil, agent.ErrUnavailable
	}
	if cfg.PlatformChannels != nil && cfg.PlatformChannels.IsolatedPlatformTextTitle != nil {
		title := *cfg.PlatformChannels.IsolatedPlatformTextTitle
		if !channelcredential.IsRegisteredConnection(title.ConnectionID) || cfg.BailianAcquisitionTitle != nil || cfg.nativeTitle != nil {
			return nil, agent.ErrUnavailable
		}
		title.Authorize = func(ctx context.Context, input aicapability.TextInputIdentity) error {
			return a.content.authorizePlatformTextTitle(ctx, input)
		}
		title.AuthorizeDescription = nil
		if cfg.platformTextDescription {
			title.AuthorizeDescription = func(ctx context.Context, input aicapability.TextInputIdentity) error {
				return a.content.authorizePlatformTextDescription(ctx, input)
			}
		}
		title.AuthorizeSellingPoints = nil
		if cfg.platformTextSellingPoints {
			title.AuthorizeSellingPoints = func(ctx context.Context, input aicapability.TextInputIdentity) error {
				return a.content.authorizePlatformTextSellingPoints(ctx, input)
			}
		}
		platform := *cfg.PlatformChannels
		platform.IsolatedPlatformTextTitle = &title
		cfg.PlatformChannels, a.config.PlatformChannels = &platform, &platform
	}
	if cfg.TitlePilotOperator != nil {
		op := *cfg.TitlePilotOperator
		a.config.TitlePilotOperator = &op
		if !op.valid() || cfg.titlePilotApproval != (titlePilotApproval{}) || cfg.CurrentTextPolicies == nil ||
			len(cfg.AllowedOrganizationIDs) != 1 || cfg.AllowedOrganizationIDs[0] != op.OrganizationID {
			return nil, agent.ErrInvalid
		}
		cfg.titlePilotApproval = op.approval()
		a.config.titlePilotApproval = cfg.titlePilotApproval
	}
	a.config.AllowedOrganizationIDs = append([]string(nil), cfg.AllowedOrganizationIDs...)
	a.config.ImageAnalysisPolicies = make(map[string]governed.RoutePolicy, len(cfg.ImageAnalysisPolicies))
	for org, policy := range cfg.ImageAnalysisPolicies {
		a.config.ImageAnalysisPolicies[org] = policy
	}
	a.config.TextPolicies = make(map[string]governed.RoutePolicy, len(cfg.TextPolicies))
	for organizationID, policy := range cfg.TextPolicies {
		a.config.TextPolicies[organizationID] = policy
	}
	a.config.ContentTextPolicies = make(map[string]governed.RoutePolicy, len(cfg.ContentTextPolicies))
	for organizationID, policy := range cfg.ContentTextPolicies {
		a.config.ContentTextPolicies[organizationID] = policy
	}
	a.config.MaterialsTextPolicies = make(map[string]governed.RoutePolicy, len(cfg.MaterialsTextPolicies))
	for org, policy := range cfg.MaterialsTextPolicies {
		a.config.MaterialsTextPolicies[org] = policy
	}
	a.config.ResearchTextPolicies = make(map[string]governed.RoutePolicy, len(cfg.ResearchTextPolicies))
	for org, policy := range cfg.ResearchTextPolicies {
		a.config.ResearchTextPolicies[org] = policy
	}

	a.config.SelectionTextPolicies = make(map[string]governed.RoutePolicy, len(cfg.SelectionTextPolicies))
	for org, policy := range cfg.SelectionTextPolicies {
		a.config.SelectionTextPolicies[org] = policy
	}

	a.config.DiagnosisTextPolicies = make(map[string]governed.RoutePolicy, len(cfg.DiagnosisTextPolicies))
	for org, policy := range cfg.DiagnosisTextPolicies {
		a.config.DiagnosisTextPolicies[org] = policy
	}
	var err error
	var contexts []texteino.KnowledgeContext
	if cfg.Knowledge != nil {
		knowledgeAuth, authErr := knowledgeauth.NewAuthorizer(resolver, auth)
		if authErr != nil {
			return nil, authErr
		}
		a.context, err = cfg.Knowledge.Context(knowledgeAuth)
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, a.context)
	}
	a.points, err = orgresourceadapter.NewGormModelInvocationRepository(cfg.PointAccountingDB, orgresourceadapter.TransactionConfig{}, cfg.Ledger, a)
	if err != nil {
		return nil, err
	}
	cfg.Ledger.SetUsageSettler(a.points)
	a.store, err = agentstore.New(cfg.RunDB)
	if err != nil {
		return nil, err
	}
	if err := configstore.VerifySchema(ctx, cfg.RunDB); err != nil {
		return nil, err
	}
	a.configuration, err = configstore.New(cfg.RunDB)
	if err != nil {
		return nil, err
	}
	reader, err := catalogstore.NewBoundedSnapshotReader(productDB, 1<<20)
	if err != nil {
		return nil, err
	}
	sources, err := productsourcing.NewInternalProducer(productDB, &productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now}, auth)
	if err != nil {
		return nil, err
	}
	if cfg.titlePilotApproval != (titlePilotApproval{}) {
		approval := cfg.titlePilotApproval
		if (cfg.TextTransport == nil && cfg.TitlePilotOperator == nil) || cfg.ContentOnly || cfg.ContentTitleOnly ||
			!approval.valid() ||
			!allowedOrganizations[approval.identity.OrganizationID] {
			return nil, agent.ErrInvalid
		}
		a.titlePilotPublisher = sources
	}
	repo, err := reviewstore.NewRepository(productDB, func(tx *gorm.DB) (review.SourcePublicationReader, error) {
		return productsourcing.NewTransactionReader(tx)
	})
	if err != nil {
		return nil, err
	}
	a.reviews, err = review.NewCandidateService(reader, sources, repo, auth)
	if err != nil {
		return nil, err
	}
	a.reviews.WithExecutionPolicy(a.resolveTitlePolicy)
	a.snapshots, a.reviewLookup = reader, repo
	fresh, err := commercetoolauth.NewFreshWorkbenchPrincipalResolver(commercetoolauth.FreshOrganizationResolverFunc(func(ctx context.Context, _ commercetoolauth.OrganizationRequest) (authidentity.AuthenticatedIdentity, error) {
		return a.freshIdentity(ctx)
	}), time.Now)
	if err != nil {
		return nil, err
	}
	permissions, err := commercetoolauth.NewCasbinAuthorizer(auth)
	if err != nil {
		return nil, err
	}
	principal := productAgentPrincipal{application: a, request: fresh}
	deps := commercetool.InvocationDependencies{PrincipalResolver: principal, Authorizer: permissions, Recorder: a.store, Tracer: otel.Tracer("product-agent"), Now: time.Now, AuditTimeout: 2 * time.Second}
	a.textAdmission = governed.NewBoundedAdmission()
	if cfg.contentRoutesOnly() {
		a.content, err = buildContentProductApplication(ctx, a, reader, sources, repo, deps, contexts)
		if err != nil {
			return nil, err
		}
		if a.content == nil {
			return nil, agent.ErrUnavailable
		}
		a.reviews.WithExecutionGate(a.acquireSkillReview)
		return a, nil
	}
	if err := buildTitleProductRuntime(ctx, a, reader, sources, repo, deps, contexts); err != nil {
		return nil, err
	}
	a.content, err = buildContentProductApplication(ctx, a, reader, sources, repo, deps, contexts)
	if err != nil {
		return nil, err
	}
	a.reviews.WithExecutionGate(a.acquireSkillReview)
	if a.executionReviews != nil {
		a.executionReviews.WithExecutionGate(a.acquireSkillReview)
	}
	if a.policyAdoption != nil {
		if a.content != nil {
			a.policyAdoption.WithWorkbenchAccess(a.content.authorizeWorkbenchReview)
		}
		a.policyAdoption.WithExecutionGate(a.acquireSkillReview)
	}
	if a.executionPolicyAdoption != nil {
		a.executionPolicyAdoption.WithExecutionGate(a.acquireSkillReview)
	}
	return a, nil
}

func (a *productAgentApplication) AuthorizeModelInvocation(ctx context.Context, fact aicapability.InvocationRecord) error {
	if scheduledExecutionContext(ctx) {
		i, _, err := a.scheduledPrincipal(ctx)
		if err != nil {
			return err
		}
		if i.OrganizationID != fact.TenantID || i.ActorID != fact.UserID || i.MemberID != fact.MemberID {
			return review.ErrForbidden
		}
		return nil
	}
	if listingAgentContext(ctx) {
		return a.authorizeListingModel(ctx, fact.TenantID, fact.UserID, fact.MemberID)
	}
	var i authidentity.AuthenticatedIdentity
	var err error
	if fact.Operation == aicapability.OperationAIWorkbenchChatPlan || fact.Operation == aicapability.OperationAIWorkbenchStoreRoute || fact.Operation == aicapability.OperationAIWorkbenchChatIntent || fact.Operation == aicapability.OperationAIWorkbenchSkillAuthoring || fact.Operation == aicapability.OperationAIWorkbenchProjectPlan || fact.Operation == aicapability.OperationAIWorkbenchChatImages {
		i, err = a.freshChatIdentity(ctx)
	} else if fact.Operation == aicapability.OperationProductImagePlanning {
		if hold, ok := ctx.Value(imagePlanningHoldKey{}).(imagePlanningHold); ok || fact.ReserveBeforeSend {
			if !ok || hold.owner == nil || hold.owner != a.points || hold.check == nil || !hold.invocation.matches(fact) ||
				!fact.ReserveBeforeSend || fact.SettlementVersion != aicapability.InvocationDirectSettlementV1 ||
				fact.Outcome != aicapability.InvocationDispatched || hold.inputHash == "" || hold.inputHash != fact.InputHash {
				return review.ErrForbidden
			}
			return hold.check(ctx)
		}
		if admission, ok := ctx.Value(platformImageInvocationKey{}).(platformImageInvocation); ok {
			if !admission.matches(fact) {
				return review.ErrForbidden
			}
			i, err = freshLiveWorkbenchIdentity(ctx, a.resolver, a.authorizer, authz.PermissionImageAgentWrite)
		} else {
			i, err = a.freshWorkbenchIdentity(ctx, authz.PermissionImageAgentWrite)
		}
	} else {
		i, err = a.freshIdentity(ctx)
	}
	if err != nil {
		return err
	}
	if i.TenantID != fact.TenantID || i.UserID != fact.UserID || i.EffectiveMemberID != fact.MemberID {
		return review.ErrForbidden
	}
	return nil
}

func (a *productAgentApplication) freshChatIdentity(ctx context.Context) (authidentity.AuthenticatedIdentity, error) {
	return a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
}

func (a *productAgentApplication) freshWorkbenchIdentity(ctx context.Context, permission string) (authidentity.AuthenticatedIdentity, error) {
	return freshWorkbenchIdentity(ctx, a.resolver, a.authorizer, a.config.AllowedOrganizationIDs, permission)
}

func (a *aiWorkbenchApplication) freshWorkbenchIdentity(ctx context.Context, permission string) (authidentity.AuthenticatedIdentity, error) {
	if a.agent != nil {
		i, err := a.agent.freshWorkbenchIdentity(ctx, permission)
		if err == nil && !a.admittedOrganization(i.TenantID) {
			return authidentity.AuthenticatedIdentity{}, agent.ErrUnavailable
		}
		return i, err
	}
	return freshWorkbenchIdentity(ctx, a.resolver, a.authorizer, a.allowedOrganizationIDs, permission)
}
func freshWorkbenchIdentity(ctx context.Context, resolver organizationIdentityResolver, authorizer *authz.ListingKitAuthorizer, allowedOrganizations []string, permission string) (authidentity.AuthenticatedIdentity, error) {
	identity, err := freshLiveWorkbenchIdentity(ctx, resolver, authorizer, permission)
	if err != nil {
		return authidentity.AuthenticatedIdentity{}, err
	}
	for _, organization := range allowedOrganizations {
		if organization == identity.TenantID {
			return identity, nil
		}
	}
	return authidentity.AuthenticatedIdentity{}, agent.ErrUnavailable
}

func freshLiveWorkbenchIdentity(ctx context.Context, resolver organizationIdentityResolver, authorizer *authz.ListingKitAuthorizer, permission string) (authidentity.AuthenticatedIdentity, error) {
	original, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	capability, bound := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	if !ok || !bound || capability.actorID != original.UserID || capability.effectiveOrganizationID != original.EffectiveOrganizationID ||
		original.TenantID != original.EffectiveOrganizationID || !capability.tokenExpiresAt.After(time.Now()) {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	if resolver == nil {
		return authidentity.AuthenticatedIdentity{}, review.ErrUnavailable
	}
	identity, err := resolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite,
		workbenchcontext.ResolveInput{Identity: authidentity.AuthenticatedIdentity{UserID: capability.actorID,
			HomeOrganizationID: capability.homeOrganizationID, TokenExpiresAt: capability.tokenExpiresAt},
			BearerToken: capability.bearerToken, RequestedOrganizationID: capability.effectiveOrganizationID})
	if err != nil {
		return authidentity.AuthenticatedIdentity{}, reviewAccessError(ctx, err)
	}
	if identity.UserID != original.UserID || identity.TenantID != original.TenantID ||
		identity.EffectiveOrganizationID != original.TenantID || !agent.ValidID(identity.EffectiveMemberID) ||
		original.EffectiveMemberID != "" && original.EffectiveMemberID != identity.EffectiveMemberID {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	permissionAllowed, err := authz.AuthorizeOrganization(ctx, authorizer, identity.UserID, identity.EffectiveOrganizationID, identity.Roles, permission)
	if err != nil {
		return authidentity.AuthenticatedIdentity{}, reviewAccessError(ctx, err)
	}
	if !permissionAllowed {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	return identity, nil
}

func (a *productAgentApplication) freshIdentity(ctx context.Context) (authidentity.AuthenticatedIdentity, error) {
	return freshLiveAgentIdentity(ctx, a.resolver, a.authorizer, func(org string) bool {
		if !a.config.Enabled {
			return false
		}
		for _, allowed := range a.config.AllowedOrganizationIDs {
			if allowed == org {
				return true
			}
		}
		return false
	})
}

// Both the original Agent and the explicit commerce consumer require exactly
// the live member and both existing Agent permissions. Admission is supplied
// by their respective serving owner, not a second organization list.
func freshLiveAgentIdentity(ctx context.Context, resolver organizationIdentityResolver, authorizer *authz.ListingKitAuthorizer, admitted func(string) bool) (authidentity.AuthenticatedIdentity, error) {
	original, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	capability, bound := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	if !ok || !bound || capability.actorID != original.UserID || capability.effectiveOrganizationID != original.EffectiveOrganizationID || original.TenantID != original.EffectiveOrganizationID || !capability.tokenExpiresAt.After(time.Now()) {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	if resolver == nil || authorizer == nil || admitted == nil || !admitted(original.EffectiveOrganizationID) {
		return authidentity.AuthenticatedIdentity{}, agent.ErrUnavailable
	}
	identity, err := resolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{Identity: authidentity.AuthenticatedIdentity{UserID: capability.actorID, HomeOrganizationID: capability.homeOrganizationID, TokenExpiresAt: capability.tokenExpiresAt}, BearerToken: capability.bearerToken, RequestedOrganizationID: capability.effectiveOrganizationID})
	if err != nil {
		return authidentity.AuthenticatedIdentity{}, reviewAccessError(ctx, err)
	}
	if identity.UserID != original.UserID || identity.TenantID != original.TenantID ||
		identity.EffectiveOrganizationID != original.TenantID || !agent.ValidID(identity.EffectiveMemberID) ||
		original.EffectiveMemberID != "" && original.EffectiveMemberID != identity.EffectiveMemberID {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	allowed, err := authz.AuthorizeOrganization(ctx, authorizer, "", identity.EffectiveOrganizationID, identity.Roles, authz.PermissionLocalAgentWrite)
	if err == nil && allowed {
		allowed, err = authz.AuthorizeOrganization(ctx, authorizer, identity.UserID, identity.EffectiveOrganizationID, identity.Roles, authz.PermissionWorkbenchAgentUse)
	}
	if err != nil {
		return authidentity.AuthenticatedIdentity{}, reviewAccessError(ctx, err)
	}
	if !allowed {
		return authidentity.AuthenticatedIdentity{}, review.ErrForbidden
	}
	return identity, nil
}

func validAgentTargetPlatform(platform string) bool {
	// These keys select existing exact Asset inventories, not marketplace
	// publishing capability or a promise that marketplace rules were evaluated.
	return platform == "shein" || platform == "temu" || platform == "amazon"
}

func (a *productAgentApplication) validTargetPlatform(platform string) bool {
	return validAgentTargetPlatform(platform) || a.definition.ID == agentconfig.ContentAgentID && platform == "product"
}

func (a *productAgentApplication) binding(ctx context.Context, operationID, targetPlatform string) (agent.Binding, error) {
	if !a.validTargetPlatform(targetPlatform) {
		return agent.Binding{}, agent.ErrInvalid
	}
	i, err := a.freshIdentity(ctx)
	if err != nil {
		return agent.Binding{}, err
	}
	return a.bindingForIdentity(ctx, i, operationID, targetPlatform)
}

func (a *productAgentApplication) bindingForIdentity(ctx context.Context, i authidentity.AuthenticatedIdentity, operationID, targetPlatform string) (agent.Binding, error) {
	if !a.validTargetPlatform(targetPlatform) {
		return agent.Binding{}, agent.ErrInvalid
	}
	p, err := a.acquisitionSnapshot(ctx, i, operationID)
	if err != nil {
		return agent.Binding{}, err
	}
	return acquisitionBinding(operationID, targetPlatform, p), nil
}

func (a *productAgentApplication) acquisitionSnapshot(ctx context.Context, i authidentity.AuthenticatedIdentity, operationID string) (catalog.PublishedSnapshot, error) {
	reader := a.receipts
	readCtx := ctx
	if scheduledExecutionContext(ctx) {
		reader = a.scheduledReceipts
		if reader == nil {
			return catalog.PublishedSnapshot{}, agent.ErrUnavailable
		}
	} else {
		readCtx = authidentity.WithAuthenticatedIdentity(ctx, i)
	}
	p, err := reader.ReadPublished(readCtx, operationID)
	if err != nil {
		return catalog.PublishedSnapshot{}, err
	}
	op := p.Result.Operation
	if op.ID != operationID || op.State != sourcing.AcquisitionPublished || op.Scope.OrganizationID != i.TenantID || op.Scope.ActorID != i.UserID || p.Result.Publication == nil {
		return catalog.PublishedSnapshot{}, agent.ErrConflict
	}
	r := p.Result.Publication.Receipt
	if r.OrganizationID != i.TenantID || r.ActorID != i.UserID || r.ProductKey != p.Snapshot.Identity.ProductKey || p.Snapshot.Identity.TenantID != i.TenantID || r.CatalogVersion != p.Snapshot.Version || r.CatalogPublicationID != p.Snapshot.PublicationID || !reflect.DeepEqual(p.Result.Publication.Snapshot, p.Snapshot.Snapshot) {
		return catalog.PublishedSnapshot{}, agent.ErrConflict
	}
	return p.Snapshot, nil
}

func (a *productAgentApplication) Authorize(ctx context.Context, binding agent.Binding) (agent.Scope, error) {
	if binding.ContextKind == titlePilotContext {
		publication, err := a.titlePilotPublicationForBinding(ctx, binding)
		return agent.Scope{OrganizationID: publication.Receipt.OrganizationID, ActorID: publication.Receipt.ActorID}, err
	}
	if binding.ContextKind == "collection" {
		return a.authorizeListingBinding(ctx, binding)
	}
	if binding.ContextKind != "acquisition" && binding.ContextKind != contentagent.OwnProductContext {
		return agent.Scope{}, agent.ErrInvalid
	}
	i, err := a.currentAgentIdentity(ctx)
	if err != nil {
		return agent.Scope{}, err
	}
	if binding.ContextKind == contentagent.OwnProductContext {
		err = a.authorizeOwnBinding(ctx, i, binding)
	} else {
		err = a.authorizeAcquisitionBinding(ctx, i, binding)
	}
	if err != nil {
		return agent.Scope{}, err
	}
	return agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, nil
}

func (a *productAgentApplication) Invoke(ctx context.Context, ref commercetool.ToolRef, meta commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	if _, err := a.Authorize(ctx, b); err != nil {
		return commercetool.Result{}, err
	}
	if !listingAgentContext(ctx) && !scheduledExecutionContext(ctx) {
		i, err := a.freshIdentity(ctx)
		if err != nil {
			return commercetool.Result{}, err
		}
		ctx = authidentity.WithAuthenticatedIdentity(ctx, i)
		capability := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
		ctx = commercetoolauth.WithOrganizationRequest(ctx, commercetoolauth.OrganizationRequest{Identity: i, BearerToken: capability.bearerToken, RequestedOrganizationID: i.TenantID})
	}
	ctx = context.WithValue(ctx, productAgentSourceBindingKey{}, b)
	switch ref {
	case canonicalinspect.Definition().Ref:
		return a.canonical.Invoke(ctx, meta, canonicalinspect.Input{ProductKey: b.ProductKey, CatalogVersion: b.CatalogVersion})
	case sourceevidenceinspect.Definition().Ref:
		return a.sources.Invoke(ctx, meta, sourceevidenceinspect.Input{ProductKey: b.ProductKey, CatalogVersion: b.CatalogVersion})
	case assetinspect.Definition().Ref:
		return a.assets.Invoke(ctx, meta, assetinspect.Input{ProductKey: b.ProductKey, CatalogVersion: b.CatalogVersion, TargetPlatform: b.TargetPlatform})
	case assetinspect.ImageAdviceDefinition().Ref:
		if a.imageAdvice == nil {
			return commercetool.Result{}, agent.ErrUnavailable
		}
		result, err := a.imageAdvice.Invoke(ctx, meta, assetinspect.Input{ProductKey: b.ProductKey, CatalogVersion: b.CatalogVersion, TargetPlatform: b.TargetPlatform})
		if err != nil {
			return result, err
		}
		advice, err := asset.DecodeImageAdvice(result.Output)
		if err != nil || advice.Binding.PublicationID != b.PublicationID || advice.Binding.ProductKey != b.ProductKey || advice.Binding.CatalogVersion != b.CatalogVersion || advice.Binding.TargetPlatform != b.TargetPlatform {
			return commercetool.Result{}, agent.ErrConflict
		}
		return result, nil
	case readinessinspect.Definition().Ref:
		return a.readiness.Invoke(ctx, meta, readinessinspect.Input{ProductKey: b.ProductKey, CatalogVersion: b.CatalogVersion, TargetPlatform: b.TargetPlatform})
	default:
		return commercetool.Result{}, agent.ErrInvalid
	}
}

func agentReviewInput(b agent.Binding, policy string, candidate reviewproposal.Candidate) review.CandidateInput {
	version, _ := strconv.ParseUint(b.CatalogVersion, 10, 64)
	return review.CandidateInput{Base: review.CreateInput{ProductKey: b.ProductKey, BaseVersion: version}, PublicationID: b.PublicationID, PolicyVersion: policy, Candidate: candidate}
}

func (a *productAgentApplication) Validate(ctx context.Context, request agent.Request, candidate reviewproposal.Candidate, history []agent.Observation) (agent.Validation, error) {
	// This consumer remains the current title definition. Content is admitted
	// by its own fixed policy/consumer, never through this title validator.
	if !request.ContentSelection.Absent() {
		return agent.Validation{}, agent.ErrInvalid
	}
	b, policy := request.Binding, request.PolicyVersion
	if _, err := a.Authorize(ctx, b); err != nil {
		return agent.Validation{}, err
	}
	if listingAgentContext(ctx) {
		return a.validateListingCandidate(ctx, b, policy, candidate, history)
	}
	i, err := a.freshIdentity(ctx)
	if err != nil {
		return agent.Validation{}, err
	}
	if !agentCandidateEvidenceObserved(b, candidate, history) {
		return agent.Validation{PolicyVersion: policy, Unresolved: []string{"candidate_evidence_not_observed: read canonical source evidence before proposing"}}, nil
	}
	proposal, err := a.reviews.ValidateCandidate(authidentity.WithAuthenticatedIdentity(ctx, i), agentReviewInput(b, policy, candidate))
	if err != nil {
		if errors.Is(err, reviewproposal.ErrEvidenceInsufficient) || errors.Is(err, reviewproposal.ErrOutputValidation) || errors.Is(err, reviewproposal.ErrPolicyRejected) || errors.Is(err, review.ErrInvalid) {
			return agent.Validation{PolicyVersion: policy, Unresolved: []string{"title_or_evidence_invalid"}}, nil
		}
		return agent.Validation{}, err
	}
	return agent.Validation{Valid: proposal.Validation.Valid, PolicyVersion: policy}, nil
}
