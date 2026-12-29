package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/websearch"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/scheduledreport"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	routeconfiguration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

type AIWorkbenchDependencies struct {
	CommerceDecision                *aiworkbench.CommerceGoalDeployment
	DynamicCommerceGoal             *DynamicCommerceGoalDependencies
	RetainedFullDynamicCommerceGoal bool // server composition of the existing full planner only
	dynamicCommerceAccountingDB     *gorm.DB
	// No configured operator grants this shared-payer purpose by default.
	CommercePlatformRisk     CommerceGoalPlatformRisk
	CommerceGoals            *CommerceGoalModels
	PlainReplyOrganizationID string

	intakeProposal          *isolatedIntakeProposal
	OwnProductAnalysis      *aiworkbench.OwnProductAnalysis
	listingReferences       bool
	ChatImages              *ChatImageStorage
	Search                  *websearch.Service
	ChatTurnsEnabled        bool
	OwnProductIntakeEnabled bool
	StoreDailyReports       bool
	ScheduleStop            *func()
	ScheduleSourceDB        *gorm.DB
	Schedules               aiworkbench.ScheduleBackend
	DB                      *gorm.DB
	ContentTasks            bool
	ShopTitleReceipts       bool // Read only, off unless explicitly enabled alongside ContentTasks.
	ConversationOnly        bool
	AllowedOrganizationIDs  []string
	resolver                organizationIdentityResolver
	authorizer              *authz.ListingKitAuthorizer
	PlanningTextPolicies    map[string]governed.RoutePolicy
	StoreRouteTextPolicies  map[string]governed.RoutePolicy
	StoreRouteChoice        *routeconfiguration.StoreRouteChoiceBinding
	StoreRouteChoiceRuntime *StoreRouteChoiceRuntimeDependencies
	ChatIntentTextPolicies  map[string]governed.RoutePolicy

	// AuthorizeBailianStoreRouteChoice is the trusted composition hook for a
	// full Workbench. Standalone intent always reads its RouteConfig approval.
	AuthorizeBailianStoreRouteChoice func(context.Context, string, routeconfiguration.BailianSystemOneChoiceEvidence) error

	// Only the isolated in-package composition supplies this sender.
	storeRouteChoiceOfflineTransport http.RoundTripper
	storeRouteChoiceAccountingDB     *gorm.DB
}

type aiWorkbenchApplication struct {
	commerceGoals            *commerceGoalApplication
	chatGallery              *asset.GalleryDelivery
	chatGalleryCapacity      imageagent.ImageConfigurationCapacity
	galleryStoryboardEnabled bool
	storyboardSupply         *preparation.Service
	plainReplyOrganizationID string

	imageRuntime           *fullImageApplication
	proposals              *chatProposalService
	ownIntake              *collection.Service
	nativeOwnIntake        *collection.Service
	listingReferences      bool
	messageListings        *messageListingDependencies
	projectExecution       *projectcenter.Service
	chatImages             *ChatImageStorage
	projectPlanning        *workbenchProjectPlanning
	projectPlanStorage     bool
	search                 *websearch.Service
	chatTurnsEnabled       bool
	shopTitleReceipts      bool
	authoring              *workbenchSkillAuthoring
	dailyReports           *scheduledreport.Application
	dailyReportsEnabled    bool
	scheduleRecoveryMu     sync.Mutex
	scheduleRecoveryAfter  string
	scheduleStop           *func()
	schedules              aiworkbench.ScheduleBackend
	scopes                 workbenchScopeSources
	store                  *workstore.Store
	service                *aiworkbench.Service
	storeRoute             *aiworkbench.StoreRouteService
	agent                  *productAgentApplication
	plan                   *workbenchPlanner
	commerceGoalRuntime    *commerceGoalRuntime
	retainedFullCommerce   bool
	conversationOnly       bool
	allowedOrganizationIDs []string
	resolver               organizationIdentityResolver
	authorizer             *authz.ListingKitAuthorizer
}

type workbenchPlanner struct {
	workbench *aiWorkbenchApplication
	agent     *productAgentApplication
	routes    *governed.OrganizationRouteResolver
	model     einoplanner.Planner
	text      *governed.Executor
}

type workbenchPlannerScopeGate struct{}

func workbenchModelPurpose(work aiworkbench.WorkScope) string {
	if work.TaskSelection == nil {
		return ""
	}
	return agentconfig.ContentPurpose(work.TaskSelection.Parameters)
}

// Planning keeps its own operation, prompt, limits and proof. Only its model
// source follows the selected execution field. Rebuild this from the saved
// scope on each dispatch, without carrying request state across a restart.
func productPlanningContext(ctx context.Context, work aiworkbench.WorkScope) context.Context {
	source := workbenchModelPurpose(work)
	if work.TaskSelection == nil {
		source = string(aicapability.OperationProductAgentDecision)
	}
	return routeconfiguration.WithWorkbenchPlanningSource(ctx, source)
}

type titleGatedPlanningText struct {
	executor           *governed.Executor
	selectTitleProfile func(context.Context, string) (aicapability.ModelProfile, error)
}

func (t *titleGatedPlanningText) Generate(ctx context.Context, input aicapability.TextInputIdentity, quote aicapability.TextQuote,
	validate func(string) error) (governed.TextOutput, error) {
	if t == nil || t.executor == nil || t.selectTitleProfile == nil {
		return governed.TextOutput{}, governed.ErrNotDispatched
	}
	return t.executor.GenerateWithGate(ctx, input, quote, validate, func(gateCtx context.Context) (func(), error) {
		if gate, ok := gateCtx.Value(workbenchPlannerScopeGate{}).(func(context.Context) error); ok {
			if err := gate(gateCtx); err != nil {
				return nil, err
			}
		} else if _, err := t.selectTitleProfile(gateCtx, input.OrganizationID); err != nil {
			return nil, governed.ErrNotDispatched
		}
		return nil, nil
	})
}

type workbenchExecution struct {
	agent     *productAgentApplication
	workbench *aiWorkbenchApplication
}

func (p *workbenchPlanner) AuthorizeReceipt(ctx context.Context, scope aiworkbench.Scope) error {
	i, err := p.agent.freshChatIdentity(ctx)
	if err != nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return review.ErrForbidden
	}
	return nil
}

func (x workbenchExecution) AuthorizeReceipt(ctx context.Context, scope aiworkbench.Scope) error {
	i, err := x.agent.freshChatIdentity(ctx)
	if err != nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return review.ErrForbidden
	}
	return nil
}

func buildAIWorkbenchApplication(ctx context.Context, cfg AIWorkbenchDependencies, a *productAgentApplication) (*aiWorkbenchApplication, error) {
	if cfg.ContentTasks {
		if cfg.ConversationOnly || a == nil || a.content == nil || a.content.ownProducts == nil {
			return nil, aiworkbench.ErrUnavailable
		}
		a = a.content
		if (a.config.ContentConfigurationOnly || a.config.ContentImageConfigurationOnly) &&
			!agentconfig.SharedContentScope(a.config.AllowedOrganizationIDs, cfg.AllowedOrganizationIDs, a.config.ContentTextPolicies, cfg.PlanningTextPolicies) {
			return nil, aiworkbench.ErrUnavailable
		}
		if org := cfg.PlainReplyOrganizationID; org != "" && (!slices.Contains(cfg.AllowedOrganizationIDs, org) || cfg.PlanningTextPolicies[org].Profile.PromptVersion == "") {
			return nil, aiworkbench.ErrUnavailable
		}
	} else if a != nil && a.config.ContentOnly && !cfg.ConversationOnly {
		return nil, aiworkbench.ErrUnavailable
	}
	if cfg.DynamicCommerceGoal != nil && (!cfg.ConversationOnly || cfg.DynamicCommerceGoal.RunDB == cfg.DB || cfg.dynamicCommerceAccountingDB == cfg.DB || a != nil || cfg.ContentTasks || cfg.CommerceDecision != nil || cfg.CommerceGoals != nil || cfg.PlainReplyOrganizationID != "" || cfg.ChatTurnsEnabled || cfg.StoreRouteChoice != nil || cfg.StoreRouteChoiceRuntime != nil || cfg.ChatImages != nil || cfg.Search != nil || cfg.Schedules != nil || cfg.OwnProductAnalysis != nil || cfg.OwnProductIntakeEnabled) {
		return nil, aiworkbench.ErrUnavailable
	}
	if cfg.RetainedFullDynamicCommerceGoal && (cfg.DynamicCommerceGoal != nil || cfg.CommerceDecision != nil || cfg.CommerceGoals != nil ||
		cfg.ConversationOnly || !cfg.ContentTasks || a == nil || !a.config.Enabled || !a.config.ContentOnly || !a.config.ContentImageConfigurationOnly ||
		a.config.ContentTitleOnly || cfg.StoreRouteChoiceRuntime != nil ||
		a.config.ChannelCredentials == nil || a.points == nil) {
		return nil, aiworkbench.ErrUnavailable
	}
	choiceIntentOnly := cfg.StoreRouteChoiceRuntime != nil
	if cfg.ConversationOnly || choiceIntentOnly {
		if choiceIntentOnly && (cfg.ConversationOnly || a != nil || cfg.ContentTasks || cfg.StoreRouteChoice == nil || cfg.StoreRouteChoice.SystemOne == nil) {
			return nil, aiworkbench.ErrUnavailable
		}
		if cfg.ChatTurnsEnabled || cfg.DB == nil || a != nil && (!a.config.ContentTitleOnly && !a.config.ContentOnly || cfg.DB == a.config.RunDB) || cfg.resolver == nil || cfg.authorizer == nil || len(cfg.PlanningTextPolicies) != 0 || len(cfg.StoreRouteTextPolicies) != 0 || len(cfg.ChatIntentTextPolicies) != 0 || len(cfg.AllowedOrganizationIDs) == 0 || len(cfg.AllowedOrganizationIDs) > 64 {
			return nil, aiworkbench.ErrUnavailable
		}
		seen := map[string]bool{}
		for _, id := range cfg.AllowedOrganizationIDs {
			if !agent.ValidID(id) || seen[id] {
				return nil, aiworkbench.ErrUnavailable
			}
			seen[id] = true
		}
		if err := workstore.VerifySchema(ctx, cfg.DB); err != nil {
			return nil, err
		}
		store, err := workstore.New(cfg.DB)
		if err != nil {
			return nil, err
		}
		app := &aiWorkbenchApplication{search: cfg.Search, store: store, conversationOnly: true, allowedOrganizationIDs: append([]string(nil), cfg.AllowedOrganizationIDs...), resolver: cfg.resolver, authorizer: cfg.authorizer}
		// Keep the existing worker/receipt recovery connection when capture is
		// disabled. Readiness still gates all new captures independently.
		app.schedules, app.scheduleStop = cfg.Schedules, cfg.ScheduleStop
		app.dailyReportsEnabled = cfg.StoreDailyReports
		router := &workbenchStoreRouter{app: app, choiceIntentOnly: choiceIntentOnly}
		if choiceIntentOnly {
			if err := router.configureIntentOnlyChoice(cfg); err != nil {
				return nil, err
			}
		}
		app.storeRoute = &aiworkbench.StoreRouteService{Store: store, Gateway: router}
		if cfg.DynamicCommerceGoal != nil {
			if err := app.configureDynamicCommerceGoal(ctx, *cfg.DynamicCommerceGoal, cfg.dynamicCommerceAccountingDB); err != nil {
				return nil, err
			}
		}
		return app, nil
	}
	if cfg.DB == nil || a == nil || cfg.DB == a.config.RunDB || a.config.ContentTitleOnly || a.config.RunDB == nil || a.config.Ledger == nil || a.textAdmission == nil || len(cfg.PlanningTextPolicies) == 0 {
		return nil, aiworkbench.ErrUnavailable
	}
	if err := workstore.VerifySchema(ctx, cfg.DB); err != nil {
		return nil, err
	}
	store, err := workstore.New(cfg.DB)
	if err != nil {
		return nil, err
	}
	promptVersion := "ai-workbench-chat-plan-v1"
	allowed := agentconfig.OrganizationSet(a.config.AllowedOrganizationIDs)
	if cfg.ContentTasks {
		promptVersion = einoplanner.ScopedContentPromptVersion
		workbench := agentconfig.OrganizationSet(cfg.AllowedOrganizationIDs)
		if workbench == nil {
			return nil, aiworkbench.ErrUnavailable
		}
		for org := range workbench {
			if !allowed[org] {
				return nil, aiworkbench.ErrUnavailable
			}
		}
		allowed = workbench
	}
	routes := make(map[governed.RouteKey]governed.RoutePolicy, len(cfg.PlanningTextPolicies))
	for org, policy := range cfg.PlanningTextPolicies {
		if !allowed[org] || policy.ShapeProfile().ValidateShape() != nil || (policy.Profile.PromptVersion != promptVersion && !(cfg.ContentTasks && policy.Profile.PromptVersion == einoplanner.ProductContextPromptVersion)) ||
			policy.Profile.OutputSchemaVersion != "ai-workbench-plan-decision-v1" || policy.Profile.Currency != a.config.Limits.Currency {
			return nil, aiworkbench.ErrUnavailable
		}
		routes[governed.RouteKey{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatPlan}] = policy
	}
	if len(cfg.StoreRouteTextPolicies) > 64 {
		return nil, aiworkbench.ErrUnavailable
	}
	for org, policy := range cfg.StoreRouteTextPolicies {
		profile := policy.ShapeProfile()
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchStoreRoute) || profile.PromptVersion != einorouter.PromptVersion || profile.OutputSchemaVersion != einorouter.SchemaVersion || profile.Currency != a.config.Limits.Currency ||
			(!profile.OfficialMiniTextShape() && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > a.config.Limits.Tokens) ||
			profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 || profile.MaximumOutputBytes > 16<<10 {
			return nil, aiworkbench.ErrUnavailable
		}
		routes[governed.RouteKey{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchStoreRoute}] = policy
	}
	if len(cfg.ChatIntentTextPolicies) > 64 {
		return nil, aiworkbench.ErrUnavailable
	}
	for org, policy := range cfg.ChatIntentTextPolicies {
		profile := policy.ShapeProfile()
		if !slices.Contains(cfg.AllowedOrganizationIDs, org) || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchChatIntent) || profile.PromptVersion != einorouter.ChatPromptVersion || profile.OutputSchemaVersion != einorouter.ChatSchemaVersion || profile.Currency != a.config.Limits.Currency || (!profile.WorkbenchSkillEstimateShape() && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > a.config.Limits.Tokens) || profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 || profile.MaximumOutputBytes > 16<<10 {
			return nil, aiworkbench.ErrUnavailable
		}
		routes[governed.RouteKey{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatIntent}] = policy
	}
	resolver, err := newProductTextRouteResolver(a.config, routes)
	if err != nil {
		return nil, err
	}
	executor := &governed.Executor{Ledger: a.config.Ledger, AuthorizeInvocation: a.AuthorizeModelInvocation, Logger: a.config.TextLogger, Admission: a.textAdmission, Resolve: resolver.Resolve, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata, BaseTransport: a.config.TextTransport, PresetTransport: a.config.PlatformChannels.PresetTextTransport(), PresetVisionTransport: a.config.PlatformChannels.PresetVisionTransport(), OwnedPresetTransport: a.config.PlatformChannels.OwnedPresetTransport(),
		Authorize: func(ctx context.Context, in aicapability.TextInputIdentity) error {
			identity, err := a.freshChatIdentity(ctx)
			if err != nil || identity.TenantID != in.OrganizationID || identity.UserID != in.ActorID || identity.EffectiveMemberID != in.MemberID {
				return review.ErrForbidden
			}
			return nil
		}}
	planner := &workbenchPlanner{agent: a, routes: resolver, text: executor, model: einoplanner.Planner{Text: &titleGatedPlanningText{
		executor: executor, selectTitleProfile: a.selectTitleProfile,
	}}}
	app := &aiWorkbenchApplication{retainedFullCommerce: cfg.RetainedFullDynamicCommerceGoal, search: cfg.Search, plainReplyOrganizationID: cfg.PlainReplyOrganizationID, chatTurnsEnabled: cfg.ChatTurnsEnabled, agent: a, plan: planner, allowedOrganizationIDs: append([]string(nil), cfg.AllowedOrganizationIDs...)}
	app.store = store.WithProductGapGuard(app.prepareProductGapDispatch).WithListingGoalGuard(app.prepareGoalGap)
	app.chatImages = cfg.ChatImages
	app.dailyReportsEnabled = cfg.StoreDailyReports
	app.shopTitleReceipts = cfg.ContentTasks && cfg.ShopTitleReceipts
	app.resolver, app.authorizer = cfg.resolver, cfg.authorizer
	storeRouteAllowed := make(map[string]bool, len(cfg.StoreRouteTextPolicies))
	for org := range cfg.StoreRouteTextPolicies {
		storeRouteAllowed[org] = true
	}
	router := &workbenchStoreRouter{
		app: app, routes: resolver, executor: executor, allowed: storeRouteAllowed,
		invocationLedger: a.config.Ledger, points: a.points, pointAccountingDB: a.config.PointAccountingDB,
	}
	if err := router.configureStoreRoute(cfg); err != nil {
		return nil, err
	}
	app.storeRoute = &aiworkbench.StoreRouteService{Store: app.store, Gateway: router}
	planner.workbench = app
	if cfg.ContentTasks {
		a.workbenchScopes = app
	}
	app.service = &aiworkbench.Service{Store: app.store, Plan: planner, Execute: workbenchExecution{agent: a, workbench: app}}
	if app.retainedFullCommerce && app.fullCommerceRouteOwner() == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	if cfg.Schedules != nil {
		app.schedules, app.scheduleStop = cfg.Schedules, cfg.ScheduleStop
		if app.contentSchedulesEnabled() {
			if err := app.connectScheduledExecution(ctx, a.config.ReviewDB, cfg.ScheduleSourceDB); err != nil {
				return nil, err
			}
		} else if !cfg.StoreDailyReports {
			return nil, aiworkbench.ErrUnavailable
		}
	}
	return app, nil
}

func (p *workbenchPlanner) Admission(ctx context.Context, scope aiworkbench.Scope, id string, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	if (ctx.Value(contentVerificationMessageKey{}) != nil || ctx.Value(confirmedChatVerificationKey{}) != nil) &&
		(!input.WantsDirectContent() || input.CompleteMissing) {
		return nil, aiworkbench.ErrProposalStale
	}
	if input.BudgetVersion != "" && (input.BudgetVersion != aicapability.AuthorizedTextBudgetVersion || input.TaskSelection == nil || input.ShortDescriptionPilot || input.TextSkill != nil || len(input.ChatImages) != 0) {
		return nil, aiworkbench.ErrInvalid
	}
	c, err := p.workbench.store.Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	if c.BusinessScope != nil && c.BusinessScope.TrialQuoteOnly {
		return nil, aiworkbench.ErrProposalStale
	}
	if input.PlainReply != "" {
		return p.admitPlainReply(ctx, scope, c, input)
	}
	if input.TextSkill != nil {
		return p.admitTextSkill(ctx, scope, c, input)
	}
	if len(input.ChatImages) != 0 {
		return p.admitChatImages(ctx, scope, c, input)
	}
	if c.BusinessScope == nil && p.agent.workbenchKind(aiworkbench.ContentTaskKind) {
		return nil, aiworkbench.ErrProposalStale
	}
	return p.admission(ctx, scope, input, id, c.BusinessScope)
}

func (p *workbenchPlanner) admission(ctx context.Context, scope aiworkbench.Scope, input aiworkbench.MessageInput, conversation string, fixed *aiworkbench.BusinessScope) (aiworkbench.PlanPreparer, error) {
	identity, err := p.agent.freshChatIdentity(ctx)
	if err != nil || scope != (aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) {
		return nil, review.ErrForbidden
	}
	var frozen *aiworkbench.FrozenScope
	if fixed != nil {
		if err := p.workbench.store.ConversationMember(ctx, scope, conversation, identity.EffectiveMemberID); err != nil {
			return nil, err
		}
		if input.TaskSelection == nil {
			return nil, aiworkbench.ErrInvalid
		}
		f, readErr := p.workbench.scopes.reader.Freeze(ctx, scope, conversation, identity.EffectiveMemberID, *fixed)
		if readErr != nil {
			return nil, readErr
		}
		f.StoreChoice, readErr = p.workbench.scopes.reader.FreezeStoreChoice(ctx, scope, input.StoreChoice)
		if readErr != nil {
			return nil, readErr
		}
		if readErr = f.Validate(); readErr != nil {
			return nil, readErr
		}
		frozen = &f
	}
	projectStep, err := p.workbench.checkProjectStepPlanning(authidentity.WithAuthenticatedIdentity(ctx, identity), frozen)
	if err != nil {
		return nil, err
	}
	work := input.WorkScope()
	native, err := p.agent.chatContentMethod(scope.OrganizationID, frozen, work).admit(input, frozen)
	if err != nil {
		return nil, err
	}
	if !native && !input.WantsDirectContent() && input.BudgetVersion == "" && authorizedBudgetStartRequired(frozen, work, projectStep) {
		return nil, aiworkbench.ErrProposalStale
	}
	if fixed == nil && input.StoreChoice != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	binding, err := p.agent.workbenchSelectionBinding(ctx, identity, input.WorkScope())
	if err != nil {
		return nil, err
	}

	if input.WantsDirectContent() || native {
		return p.acceptDirectContent(ctx, identity, input, frozen, projectStep, binding, native)
	}
	ownDescription := !projectStep && einoplanner.IsGeneralScopeWithoutStore(frozen) && input.OwnDescriptionSelection(&frozen.Scope)
	if input.ShortDescriptionPilot {
		if !input.WorkScope().ValidShortDescriptionPilot() || frozen == nil || frozen.Scope.Kind != "general" {
			return nil, aiworkbench.ErrInvalid
		}
		key, _ := ctx.Value(descriptionPilotMessageKey{}).(string)
		ctx, err = p.agent.descriptionPilotContext(ctx, scope, identity.EffectiveMemberID, conversation, key)
		if err != nil {
			return nil, err
		}
		if err = p.agent.checkWorkbenchDefaultContentMode(ctx, scope, identity.EffectiveMemberID); err != nil {
			return nil, err
		}
	}
	if input.TemplateID != "" {
		version, parseErr := strconv.ParseUint(input.TemplateRevision, 10, 63)
		if parseErr != nil || version == 0 || strconv.FormatUint(version, 10) != input.TemplateRevision {
			return nil, aiworkbench.ErrInvalid
		}
		template, readErr := p.agent.configuration.ReadTemplate(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, p.agent.definition.ID, input.TemplateID, version)
		if readErr != nil || template.Lifecycle != "ACTIVE" || template.TargetPlatform != input.WorkScope().Target() {
			return nil, agentconfig.ErrChanged
		}
	} else if input.TemplateRevision != "" {
		return nil, aiworkbench.ErrInvalid
	}
	if input.KnowledgeBaseID != "" {
		if p.agent.context == nil {
			return nil, knowledge.ErrUnavailable
		}
		knowledgeCtx, bindErr := knowledgeRequestContext(authidentity.WithAuthenticatedIdentity(ctx, identity))
		if bindErr != nil {
			return nil, bindErr
		}
		if _, readErr := p.agent.context.ObserveSelection(knowledgeCtx,
			knowledge.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, input.KnowledgeBaseID, binding); readErr != nil {
			return nil, readErr
		}
	}
	unavailable := func() (aiworkbench.PlanPreparer, error) {
		if input.UseRecentProjectHistory || input.RecentProductHistory != nil {
			return nil, aiworkbench.ErrProposalStale
		}
		return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
			return aiworkbench.PreparedPlan{MemberID: identity.EffectiveMemberID, Unavailable: true, FrozenScope: frozen}, nil
		}, nil
	}
	// The paid planner must not run when its only approved consumer cannot
	// currently form a title proposal. Both checks use execution's route owners.
	if p.agent.selectTitleProfile == nil {
		return unavailable()
	}
	executionProfile, err := p.agent.selectedProfile(ctx, scope.OrganizationID, workbenchModelPurpose(input.WorkScope()))
	if err != nil {
		return unavailable()
	}
	if frozen != nil {
		executionProfile = scopedWorkbenchContentProfile(executionProfile, projectStep, input.WorkScope(), agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion)
	}
	routeInput := aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan}
	planCtx := productPlanningContext(ctx, work)
	route, routeErr := p.routes.Resolve(planCtx, routeInput)
	if routeErr != nil {
		return unavailable()
	}
	profile := route.Profile
	if !p.matchesPlanningSource(profile, executionProfile) {
		return unavailable()
	}
	legacySellingPoints := agentconfig.IsBailianProjectSellingPointsPrompt(executionProfile.PromptVersion)
	projectSellingPoints := projectStep && work.TaskSelection != nil && work.TaskSelection.Parameters.SellingPointsOnly()
	sharedSellingPoints := route.ProjectSellingPointsPublished && projectSellingPoints && !input.UseRecentProjectHistory &&
		einoplanner.SupportsProjectSellingPointsPlanning(frozen, work)
	var sharedEvidence json.RawMessage
	if sharedSellingPoints {
		sharedEvidence, err = p.agent.workbenchCanonicalText(ctx, agent.ExecutionIdentity{
			OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
		}, binding)
		if err != nil {
			return nil, err
		}
		source, records, err := contentagent.CanonicalSourceShape(sharedEvidence, binding)
		if err != nil {
			return nil, err
		}
		if source == "" {
			if !legacySellingPoints || records <= 1 {
				return unavailable()
			}
			// The existing multi-source flow has its own qualification. A new
			// single-source task never switches contracts after freezing.
			sharedSellingPoints = false
		}
	}
	if sharedSellingPoints {
		if !route.ProjectSellingPointsReady {
			return unavailable()
		}
		routeInput.Profile = aicapability.ModelProfile{PromptVersion: aicapability.ProjectSellingPointsBriefPlanPromptVersion,
			OutputSchemaVersion: aicapability.ProjectSellingPointsPlanSchemaVersion}
		route, routeErr = p.routes.Resolve(planCtx, routeInput)
		if routeErr != nil {
			return unavailable()
		}
		profile = route.Profile
		executionProfile, err = p.agent.projectSellingPointsProfile(ctx, scope.OrganizationID, aicapability.ProjectSellingPointsContentPromptVersion)
		if err != nil {
			return unavailable()
		}
		if err := p.checkSharedPlanningExecution(ctx, identity, profile, executionProfile); err != nil {
			return nil, err
		}
		if err := texteino.CheckProjectSellingPointsEvidenceLimit(executionProfile, sharedEvidence, route.TextCapacity.UsesEstimate()); err != nil {
			return nil, err
		}
	} else if route.ProjectSellingPointsPublished && projectSellingPoints && !legacySellingPoints {
		return unavailable()
	} else if route.ProductPlanningReady && einoplanner.SupportsProductPlanningScope(frozen, work) && (frozen.Scope.Kind != "project" || projectStep) {
		routeInput.ProductPlanning = true
		route, routeErr = p.routes.Resolve(planCtx, routeInput)
		if routeErr != nil || !route.Profile.UsesProductPlanning() {
			return unavailable()
		}
		profile = route.Profile
		if err := p.checkSharedPlanningExecution(ctx, identity, profile, executionProfile); err != nil {
			return nil, err
		}
	} else if route.ProductPlanningReady && projectStep && !agentconfig.IsBailianProjectSellingPointsPrompt(executionProfile.PromptVersion) {
		return unavailable()
	} else if profile.AdapterPolicyVersion == governed.BailianShortBusinessPolicy &&
		profile.PromptVersion == einoplanner.BailianProductContextPromptVersion {
		var structuredPolicy string
		if einoplanner.IsGeneralScopeWithoutStore(frozen) && governed.SupportsBailianGeneralProductPlanning(profile) {
			routeInput.ChatGeneralProduct = true
			structuredPolicy = aicapability.BailianBriefGeneralProductPolicy
			if einoplanner.UsesGeneralProductFacts(frozen, input.WorkScope()) {
				routeInput.ChatGeneralProductFacts = true
				structuredPolicy = aicapability.BailianGeneralProductFactsPolicy
			}
		} else if projectStep {
			routeInput.ChatProjectStep = true
			structuredPolicy = aicapability.BailianBriefProjectStepPolicy
			if executionProfile.PromptVersion == agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion {
				mode, modeErr := p.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{
					OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
				}, p.agent.modeSubject())
				if modeErr == nil && mode.Mode == agent.ModeDefault {
					structuredPolicy = aicapability.BailianSellingPointsProjectStepPolicy
					routeInput.Profile.AdapterPolicyVersion = structuredPolicy
				}
			}
		}
		if structuredPolicy != "" {
			route, routeErr = p.routes.Resolve(planCtx, routeInput)
			if routeErr != nil || route.Profile.AdapterPolicyVersion != structuredPolicy {
				return unavailable()
			}
			profile = route.Profile
		}
	}
	if agentconfig.IsBailianProjectSellingPointsPrompt(executionProfile.PromptVersion) {
		evidence, readErr := p.agent.workbenchCanonicalText(ctx, agent.ExecutionIdentity{
			OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
		}, binding)
		if readErr != nil {
			return nil, readErr
		}
		if limitErr := texteino.CheckProjectSellingPointsEvidenceLimit(executionProfile, evidence, false); limitErr != nil {
			return nil, limitErr
		}
	}
	planningPolicy, _ := aicapability.LookupBailianPlanningPolicy(profile.AdapterPolicyVersion)
	recentHistoryAllowed := projectStep && planningPolicy.Scope == aicapability.BailianPlanningProjectStep && planningPolicy.Brief &&
		executionProfile.PromptVersion == agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion
	if input.UseRecentProjectHistory && !recentHistoryAllowed {
		return nil, aiworkbench.ErrProposalStale
	}
	var dynamicBudget aicapability.TextBudgetRequest
	dynamicContent := einoplanner.IsGeneralScopeWithoutStore(frozen) && work.TaskSelection != nil &&
		(work.TaskSelection.Parameters.DescriptionOnly() || input.BudgetVersion == aicapability.AuthorizedTextBudgetVersion && work.TaskSelection.Parameters.TitleOnly()) &&
		work.TextSkill == nil && len(work.ChatImages) == 0 &&
		work.TemplateID == "" && work.KnowledgeBaseID == "" && !work.ShortDescriptionPilot
	dynamicProjectTitle := profile.UsesProductPlanning() && projectTitleBudgetScope(frozen, work, projectStep)
	if route.TextCapacity != (aicapability.TextCapacityEvidence{}) && (sharedSellingPoints || dynamicContent || dynamicProjectTitle) {
		if dynamicProjectTitle && route.TextCapacity.UsesEstimate() {
			if input.BudgetVersion != aicapability.AuthorizedTextBudgetVersion {
				return nil, aiworkbench.ErrProposalStale
			}
			if p.agent.bailianContentPreRead == nil {
				return unavailable()
			}
		}
		var strictProductPlanning bool
		if strictProductPlanningScope(frozen, work, projectStep) {
			if strictProfile, ok := route.StrictProductPlanningProfile(); ok {
				profile, route.Profile = strictProfile, strictProfile
				strictProductPlanning = true
			}
		}
		dynamicBudget, err = p.dynamicPlanningBudget(ctx, agent.ExecutionIdentity{OrganizationID: scope.OrganizationID,
			ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID}, route, executionProfile, workbenchModelPurpose(input.WorkScope()))
		dynamicBudget.StrictProductPlanning = strictProductPlanning
		if pointsUnavailable(err) {
			return nil, err
		}
		if err != nil {
			return unavailable()
		}
	}
	var taskBudget aicapability.TextTaskBudget
	if workbenchTextTaskBudgetScope(frozen, work, projectStep) && !dynamicBudget.Capacity.UsesEstimate() {
		taskBudget = textTaskBudget(p.agent.config.Limits, profile)
		if !taskBudget.ValidFor(profile) || (profile.BillingMode == aicapability.ModelUsageOnly) != (executionProfile.BillingMode == aicapability.ModelUsageOnly) {
			return unavailable()
		}
		if dynamicBudget != (aicapability.TextBudgetRequest{}) {
			dynamicBudget.TokensRemaining = min(dynamicBudget.TokensRemaining, taskBudget.Tokens)
			dynamicBudget.CostMicrosRemaining = min(dynamicBudget.CostMicrosRemaining, taskBudget.CostMicros)
		} else if miniTextBudgetScope(frozen, work, projectStep) &&
			profile.SupportsBoundedTextAllocation() && executionProfile.SupportsBoundedTextAllocation() {
			if !sameMiniTextAllocationRoute(profile, executionProfile) {
				return unavailable()
			}
			var points int64
			if profile.BillingMode != aicapability.ModelUsageOnly {
				points, err = p.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
					OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID,
				})
				if err != nil {
					return nil, err
				}
				if points <= 0 {
					return nil, orgresource.ErrInsufficientBalance
				}
			}
			dynamicBudget = aicapability.MiniTextBudget(profile, taskBudget.Tokens, taskBudget.CostMicros, taskBudget.ModelCalls, points)
		}
	}
	var productContext *einoplanner.ProductContext
	if einoplanner.UsesProductContext(profile.PromptVersion) {
		product, readErr := p.agent.workbenchProductSnapshot(ctx, identity, input.TaskSelection)
		if readErr != nil {
			return nil, readErr
		}
		productContext = projectWorkbenchProduct(product, routeInput.ChatGeneralProductFacts || sharedSellingPoints ||
			profile.UsesProductPlanning() && einoplanner.UsesGeneralProductFacts(frozen, work))
	}
	ownTitle := frozen != nil && input.PlannedOwnTitle(&frozen.Scope) && einoplanner.IsGeneralScopeWithoutStore(frozen)
	productTaskContext := ownTitle || ownDescription || sharedSellingPoints || profile.UsesProductPlanning() && einoplanner.UsesGeneralProductFacts(frozen, work)
	if input.RecentProductHistory != nil && !productTaskContext {
		return nil, aiworkbench.ErrProposalStale
	}
	executionIdentity := agent.ExecutionIdentity{
		OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
	}
	generationEvidence := sharedEvidence
	if productTaskContext && !sharedSellingPoints {
		if executionProfile.PromptVersion == agentconfig.BailianScopedContentPromptVersion || dynamicBudget.Capacity.UsesEstimate() {
			generationEvidence, err = p.agent.workbenchCanonicalText(ctx, executionIdentity, binding)
		} else {
			var inspection json.RawMessage
			inspection, err = p.agent.workbenchCanonicalInspection(ctx, executionIdentity, binding)
			if err == nil {
				generationEvidence, err = texteino.ProductTaskEvidenceForPrompt(inspection, work.TaskSelection.Parameters)
				if err != nil {
					err = agent.ErrContentInputLimit
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
	var generationBudget aicapability.TextBudgetRequest
	if productTaskContext && dynamicBudget.Capacity.UsesEstimate() {
		contentCapacity, err := p.agent.dynamicContentCapacity(ctx, identity.TenantID, executionProfile, workbenchModelPurpose(work))
		if err != nil {
			return nil, err
		}
		selection := work.TaskSelection.Parameters
		if sharedSellingPoints {
			selection.SellingPointsCount = 1
		}
		generationBudget, err = texteino.ContentTextBudget(contentCapacity, p.agent.config.Limits, agent.Usage{}, dynamicBudget.PointsRemaining, selection)
		if err != nil {
			return nil, err
		}
	}
	checkGeneration := func(history []aiworkbench.Message) error {
		if generationBudget == (aicapability.TextBudgetRequest{}) {
			return texteino.CheckProductTaskInputLowerBound(executionIdentity, executionProfile, frozen.ProductTaskInput(history), generationEvidence, dynamicBudget.Capacity.UsesEstimate())
		}
		selection := work.TaskSelection.Parameters
		if sharedSellingPoints {
			selection.SellingPointsCount = 1
		}
		check := func(history []aiworkbench.Message, selection reviewproposal.ContentSelection) error {
			_, err := texteino.QuoteKnownEstimatedInitialContent(executionIdentity, binding, executionProfile, selection, frozen.ProductTaskInput(history), generationEvidence, generationBudget)
			return err
		}
		bounds := func(history []aiworkbench.Message) error {
			err := check(history, selection)
			if !sharedSellingPoints || err == nil {
				return err
			}
			if !errors.Is(err, aicapability.ErrTextInputLimit) && !errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
				return err
			}
			two := selection
			two.SellingPointsCount = 2
			other := check(history, two)
			if errors.Is(other, aicapability.ErrTextInputLimit) && errors.Is(err, aicapability.ErrTextInputLimit) ||
				errors.Is(other, aicapability.ErrTextBudgetInsufficient) && errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
				return err
			}
			// The planning decision may yield a feasible selection or a distinct limitation.
			return nil
		}
		err := bounds(history)
		if errors.Is(err, aicapability.ErrTextInputLimit) && len(history) > 0 &&
			errors.Is(bounds(history[len(history)-1:]), aicapability.ErrTextInputLimit) {
			return agent.ErrContentInputLimit
		}
		return err
	}
	prepare := func(history []aiworkbench.Message, invocationID string) (aiworkbench.PreparedPlan, error) {
		if input.ShortDescriptionPilot && !firstDescriptionPilotMessage(history, conversation) {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		request := einoplanner.Request{Scope: scope, MemberID: identity.EffectiveMemberID,
			InvocationID: invocationID, OperationID: input.OperationID, TargetPlatform: input.TargetPlatform, TaskSelection: input.TaskSelection,
			TemplateID: input.TemplateID, TemplateRevision: input.TemplateRevision, KnowledgeBaseID: input.KnowledgeBaseID,
			History: history, Profile: profile, Budget: dynamicBudget, TaskBudget: taskBudget, FrozenScope: frozen, ProductContext: productContext,
			RequireFullHistory: productTaskContext}
		var start uint64
		if ownTitle || ownDescription {
			if len(history) == 0 {
				return aiworkbench.PreparedPlan{}, aiworkbench.ErrUnavailable
			}
			request = request.WithOwnFieldHistory(history)
			start = request.HistoryStartSequence
		}
		prepared, err := einoplanner.Prepare(request)
		if err == nil && productTaskContext {
			err = checkGeneration(history)
		}
		if ownDescription && input.RecentProductHistory != nil && !errors.Is(err, aicapability.ErrTextInputLimit) {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrProposalStale
		}
		if productTaskContext && !ownTitle && (input.RecentProductHistory != nil || errors.Is(err, aicapability.ErrTextInputLimit)) {
			recent, first, recentErr := einoplanner.PrepareRecentProductHistory(request, checkGeneration)
			if recentErr != nil {
				return aiworkbench.PreparedPlan{}, recentErr
			}
			window := aiworkbench.ProductHistoryRange{Start: first, End: history[len(history)-1].Sequence}
			if input.RecentProductHistory == nil {
				return aiworkbench.PreparedPlan{HistoryStartSequence: first, ProductTaskContext: true},
					&aiworkbench.RecentProductHistoryAvailable{Range: window}
			}
			if *input.RecentProductHistory != window {
				return aiworkbench.PreparedPlan{}, aiworkbench.ErrProposalStale
			}
			if ownDescription {
				request = request.WithOwnFieldHistory(history[first-history[0].Sequence:])
			}
			prepared, start, err = recent, first, nil
		}
		if recentHistoryAllowed && errors.Is(err, aicapability.ErrTextInputLimit) {
			recent, first, recentErr := einoplanner.PrepareRecentProjectStep(request)
			if recentErr == nil {
				if !input.UseRecentProjectHistory {
					return aiworkbench.PreparedPlan{HistoryStartSequence: first}, aiworkbench.ErrProjectRecentHistoryAvailable
				}
				prepared, start, err = recent, first, nil
			}
		}
		if err != nil {
			return aiworkbench.PreparedPlan{}, err
		}
		approval, err := authorizeTextBudget(input.BudgetVersion, prepared.Quote)
		if err != nil {
			return aiworkbench.PreparedPlan{}, err
		}
		snapshot := aicapability.TextProfileSnapshot{Profile: profile, Budget: dynamicBudget, TaskBudget: taskBudget,
			AllocationVersion: dynamicBudget.AllocationVersion, EstimateApproval: approval}
		if approval != "" {
			snapshot.Version = aicapability.AuthorizedTextBudgetVersion
		}
		raw, err := snapshot.Encode()
		if err != nil {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrUnavailable
		}
		return aiworkbench.PreparedPlan{HistoryStartSequence: start, ProductTaskContext: productTaskContext, MemberID: identity.EffectiveMemberID, InputHash: prepared.Quote.InputHash,
			ModelProfile: raw, Deadline: time.Now().Add(profile.DeadlineBound), FrozenScope: request.FrozenScope}, nil
	}
	if ownDescription {
		return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
			return aiworkbench.PreparedPlan{MemberID: identity.EffectiveMemberID, PrepareOwnDescription: prepare}, nil
		}, nil
	}
	return prepare, nil
}

func sameWorkbenchTextRoute(planning, execution aicapability.ModelProfile) bool {
	return planning.ModelID == execution.ModelID && planning.ProviderID == execution.ProviderID &&
		planning.ConnectionID == execution.ConnectionID && planning.CredentialVersion == execution.CredentialVersion &&
		planning.EndpointIdentityDigest == execution.EndpointIdentityDigest && planning.RoutingPolicyVersion == execution.RoutingPolicyVersion &&
		planning.BillingMode == execution.BillingMode && planning.OfficialTariff == execution.OfficialTariff
}

// Recheck the selected field before sending and after a paid decision.
// A change during the call cannot silently create a proposal for a new payer.
// Standalone deployments with separate static policies keep their own gates.
func (p *workbenchPlanner) matchesPlanningSource(planning, execution aicapability.ModelProfile) bool {
	switch p.agent.config.CurrentTextPolicies.(type) {
	case routeconfiguration.SharedTextReader, *routeconfiguration.SharedTextReader:
		return sameWorkbenchTextRoute(planning, execution)
	default:
		return true
	}
}

func sameMiniTextAllocationRoute(planning, execution aicapability.ModelProfile) bool {
	return planning.SupportsBoundedTextAllocation() && execution.SupportsBoundedTextAllocation() &&
		sameWorkbenchTextRoute(planning, execution) &&
		governed.ValidRouteProfile(execution, aicapability.OperationProductContentDecision)
}

func (p *workbenchPlanner) checkSharedPlanningExecution(ctx context.Context, i authidentity.AuthenticatedIdentity, planning, execution aicapability.ModelProfile) error {
	if !sameWorkbenchTextRoute(planning, execution) || !governed.ValidRouteProfile(execution, aicapability.OperationProductContentDecision) {
		return aiworkbench.ErrUnavailable
	}
	executionIdentity, err := p.agent.freshIdentity(ctx)
	if err != nil || executionIdentity.TenantID != i.TenantID || executionIdentity.UserID != i.UserID ||
		executionIdentity.EffectiveMemberID != i.EffectiveMemberID {
		return review.ErrForbidden
	}
	configuration, err := p.agent.configuration.ReadAgent(ctx, agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, p.agent.definition.ID)
	if err != nil {
		return err
	}
	if configuration.Activation != "ENABLED" {
		return agentconfig.ErrNotEnabled
	}
	mode, err := p.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{
		OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID,
	}, p.agent.modeSubject())
	if err != nil {
		return err
	}
	if mode.Mode != agent.ModeDefault {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func firstDescriptionPilotMessage(history []aiworkbench.Message, conversation string) bool {
	return len(history) == 1 && history[0].ConversationID == conversation &&
		history[0].Sequence == 1 && history[0].Author == aiworkbench.AuthorUser
}

func (p *workbenchPlanner) Decide(ctx context.Context, command aiworkbench.PlanningCommand, history []aiworkbench.Message) (aiworkbench.PlanTerminal, error) {
	if grant := p.agent.confirmedChatVerification(); grant != nil &&
		(command.ConversationID == grant.ConversationID || command.IdempotencyKey == grant.MessageKey) {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if profile, ok := aiworkbench.DecodeCommerceGoalProfile(command.ModelProfile); ok {
		if trial, err := p.workbench.isContentVerificationSuccessor(ctx, command.Scope, command.ConversationID); err != nil || trial {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		return p.workbench.replyCommerceGoal(ctx, command, history, profile)
	}
	modelSnapshot, snapshotErr := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if ctx == nil || snapshotErr != nil || modelSnapshot.Capacity != (aicapability.TextCapacityEvidence{}) || !time.Now().Before(command.Deadline) ||
		modelSnapshot.Budget != (aicapability.TextBudgetRequest{}) && modelSnapshot.AllocationVersion == "" ||
		modelSnapshot.Budget.Capacity.UsesEstimate() && modelSnapshot.Version != aicapability.AuthorizedTextBudgetVersion {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if trial, err := p.workbench.isContentVerificationSuccessor(ctx, command.Scope, command.ConversationID); err != nil || trial {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if command.WorkScope.PlainReply != "" {
		return p.replyPlain(ctx, command, history, modelSnapshot)
	}
	if p.agent.chatContentMethod(command.Scope.OrganizationID, command.FrozenScope, command.WorkScope).formal {
		_, err := p.agent.config.Ledger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.PlannerInvocationID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		// Keep the original fact authoritative and never re-enter the old executor.
		return aiworkbench.PlanTerminal{}, governed.ErrOutcomeUnknown
	}
	profile := modelSnapshot.Profile
	planning, _ := aicapability.LookupBailianPlanningPolicy(profile.AdapterPolicyVersion)
	if planning.FullProductFacts {
		if !einoplanner.UsesGeneralProductFacts(command.FrozenScope, command.WorkScope) || len(history) == 0 {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		last := history[len(history)-1]
		if last.Sequence != command.SourceSequence || last.ID != command.UserMessageID {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
	}
	if command.WorkScope.TextSkill != nil {
		return p.replyWithTextSkill(ctx, command, history, modelSnapshot)
	}
	if len(command.WorkScope.ChatImages) != 0 {
		return p.replyWithChatImages(ctx, command, history, modelSnapshot)
	}
	if command.FrozenScope != nil && p.workbench != nil {
		if err := p.workbench.checkPlanningTaskContract(ctx, command, modelSnapshot); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
	}
	if p.agent == nil || p.agent.selectTitleProfile == nil || p.workbench != nil && p.agent.workbenchKind(aiworkbench.ContentTaskKind) && command.FrozenScope == nil {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if profile.UsesProductPlanning() && modelSnapshot.Budget.Capacity.UsesEstimate() &&
		projectTitleBudgetScope(command.FrozenScope, command.WorkScope, true) && p.agent.bailianContentPreRead == nil {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if command.WorkScope.ShortDescriptionPilot {
		if !command.WorkScope.ValidShortDescriptionPilot() || !command.ScopeRef().Valid() || command.FrozenScope.Scope.Kind != "general" ||
			command.SourceSequence != 1 || !firstDescriptionPilotMessage(history, command.ConversationID) ||
			history[0].ID != command.UserMessageID || profile.PromptVersion != einoplanner.ShortDescriptionPromptVersion {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		bound, err := p.agent.descriptionPilotContext(ctx, command.Scope, command.MemberID, command.ConversationID, command.IdempotencyKey)
		if err != nil || p.agent.checkWorkbenchDefaultContentMode(ctx, command.Scope, command.MemberID) != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		ctx = bound
	}
	if _, err := p.agent.selectedProfile(ctx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope)); err != nil {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	frozen := command.FrozenScope
	var scopeGate func(context.Context) error
	if frozen != nil {
		if !command.ScopeRef().Valid() || p.workbench == nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		scopeGate = func(gateCtx context.Context) error {
			i, err := p.agent.freshChatIdentity(gateCtx)
			if err != nil || i.TenantID != command.Scope.OrganizationID || i.UserID != command.Scope.ActorID {
				return review.ErrForbidden
			}
			if err := p.workbench.scopes.reader.Check(authidentity.WithAuthenticatedIdentity(gateCtx, i), *frozen, i.EffectiveMemberID, true); err != nil {
				return err
			}
			if err := p.workbench.checkFixedProjectTitleBudget(gateCtx, command, modelSnapshot); err != nil {
				return err
			}
			return p.workbench.checkFixedMiniTextBudget(gateCtx, command, modelSnapshot)
		}
	}
	selected := command.WorkScope
	if p.workbench != nil && p.agent.workbenchKind(aiworkbench.ContentTaskKind) {
		if err := p.authorizeProductHistory(ctx, command.Scope, command.ConversationID, command.SourceSequence); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		priorGate := scopeGate
		scopeGate = func(gateCtx context.Context) error {
			if priorGate != nil {
				if err := priorGate(gateCtx); err != nil {
					return err
				}
			}
			if command.WorkScope.ShortDescriptionPilot {
				c, err := p.workbench.store.GetCommand(gateCtx, command.Scope, command.IdempotencyKey)
				if err != nil || !c.WorkScope.ValidShortDescriptionPilot() || c.ScopeRef() != command.ScopeRef() ||
					*c.WorkScope.TaskSelection != *command.WorkScope.TaskSelection ||
					c.InputHash != command.InputHash || c.PlannerInvocationID != command.PlannerInvocationID ||
					p.agent.checkWorkbenchDefaultContentMode(gateCtx, command.Scope, command.MemberID) != nil {
					return governed.ErrNotDispatched
				}
			}
			return p.authorizeProductHistory(gateCtx, command.Scope, command.ConversationID, command.SourceSequence)
		}
	}
	var productContext *einoplanner.ProductContext
	if einoplanner.UsesProductContext(profile.PromptVersion) {
		i, identityErr := p.agent.freshChatIdentity(ctx)
		if identityErr != nil || i.TenantID != command.Scope.OrganizationID || i.UserID != command.Scope.ActorID || i.EffectiveMemberID != command.MemberID {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		if _, err := p.agent.workbenchSelectionBinding(ctx, i, selected); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		product, readErr := p.agent.workbenchProductSnapshot(ctx, i, selected.TaskSelection)
		if readErr != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		productContext = projectWorkbenchProduct(product, planning.FullProductFacts ||
			selected.ProductTaskContext && profile.ProjectSellingPointsOperation() == aicapability.OperationAIWorkbenchChatPlan ||
			profile.UsesProductPlanning() && einoplanner.UsesGeneralProductFacts(frozen, selected))
		priorGate := scopeGate
		scopeGate = func(gateCtx context.Context) error {
			if priorGate != nil {
				if err := priorGate(gateCtx); err != nil {
					return err
				}
			}
			identity, err := p.agent.freshChatIdentity(gateCtx)
			if err != nil || identity.TenantID != command.Scope.OrganizationID || identity.UserID != command.Scope.ActorID || identity.EffectiveMemberID != command.MemberID {
				return review.ErrForbidden
			}
			if _, err = p.agent.workbenchSelectionBinding(gateCtx, identity, selected); err != nil {
				return err
			}
			_, err = p.agent.workbenchProductSnapshot(gateCtx, identity, selected.TaskSelection)
			return err
		}
	}
	if modelSnapshot.AllocationVersion == aicapability.MiniTextAllocationV1 {
		priorGate := scopeGate
		if priorGate == nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		scopeGate = func(gateCtx context.Context) error {
			if err := priorGate(gateCtx); err != nil {
				return err
			}
			execution, err := p.agent.selectedProfile(gateCtx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope))
			if err != nil || !sameMiniTextAllocationRoute(profile, execution) {
				return governed.ErrNotDispatched
			}
			return nil
		}
		if err := scopeGate(ctx); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
	}
	sharedSellingPoints := profile.ProjectSellingPointsOperation() == aicapability.OperationAIWorkbenchChatPlan
	if profile.UsesProductPlanning() || sharedSellingPoints {
		if sharedSellingPoints && !einoplanner.SupportsProjectSellingPointsPlanning(frozen, selected) ||
			!sharedSellingPoints && !einoplanner.SupportsProductPlanningScope(frozen, selected) {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		priorGate := scopeGate
		scopeGate = func(gateCtx context.Context) error {
			if priorGate != nil {
				if err := priorGate(gateCtx); err != nil {
					return err
				}
			}
			i, err := p.agent.freshChatIdentity(gateCtx)
			if err != nil || i.TenantID != command.Scope.OrganizationID || i.UserID != command.Scope.ActorID || i.EffectiveMemberID != command.MemberID {
				return governed.ErrNotDispatched
			}
			if sharedSellingPoints {
				execution, err := p.agent.projectSellingPointsProfile(gateCtx, command.Scope.OrganizationID, aicapability.ProjectSellingPointsContentPromptVersion)
				if err != nil {
					return err
				}
				if err := p.checkSharedPlanningExecution(gateCtx, i, profile, execution); err != nil {
					return err
				}
				binding, err := p.agent.workbenchSelectionBinding(gateCtx, i, selected)
				if err != nil {
					return err
				}
				return p.agent.checkSharedSellingPointSource(gateCtx, i, binding, execution, modelSnapshot.Budget.Capacity.UsesEstimate())
			}
			if err := p.checkStrictProductPlanningDispatch(gateCtx, command, modelSnapshot); err != nil {
				return err
			}
			execution, err := p.agent.selectedProfile(gateCtx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope))
			if err != nil {
				return err
			}
			return p.checkSharedPlanningExecution(gateCtx, i, profile, execution)
		}
		if err := scopeGate(ctx); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
	}
	prepared, err := einoplanner.Prepare(einoplanner.Request{Scope: command.Scope, MemberID: command.MemberID,
		InvocationID: command.PlannerInvocationID, OperationID: selected.OperationID, TargetPlatform: selected.TargetPlatform, TaskSelection: selected.TaskSelection,
		TemplateID: selected.TemplateID, TemplateRevision: selected.TemplateRevision, KnowledgeBaseID: selected.KnowledgeBaseID,
		History: history, Profile: profile, Budget: modelSnapshot.Budget, TaskBudget: modelSnapshot.TaskBudget, EstimateApproval: modelSnapshot.EstimateApproval, FrozenScope: frozen, ProductContext: productContext,
		RequireFullHistory: selected.ProductTaskContext, HistoryStartSequence: selected.HistoryStartSequence})
	if err != nil || prepared.Quote.InputHash != command.InputHash {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if modelSnapshot.Version == aicapability.WorkbenchTaskBudgetVersion || modelSnapshot.AllocationVersion == aicapability.QualifiedTextAllocationV1 {
		checkBudget := func() error {
			current := textTaskBudget(p.agent.config.Limits, profile)
			if !current.Covers(prepared.Quote) {
				return errors.Join(governed.ErrNotDispatched, aicapability.ErrTextBudgetInsufficient)
			}
			return nil
		}
		if err := checkBudget(); err != nil {
			return aiworkbench.PlanTerminal{}, err
		}
		priorGate := scopeGate
		scopeGate = func(gateCtx context.Context) error {
			if priorGate != nil {
				if err := priorGate(gateCtx); err != nil {
					return err
				}
			}
			return checkBudget()
		}
	}
	recentHistory := command.WorkScope.HistoryStartSequence != 0 && !command.WorkScope.ProductTaskContext
	if recentHistory && (frozen == nil || frozen.Scope.Kind != "project" ||
		planning.Scope != aicapability.BailianPlanningProjectStep || !planning.Brief) {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if frozen != nil && frozen.Scope.Kind == "project" {
		checkStep := func(gateCtx context.Context) error {
			managed, err := p.workbench.checkProjectStepPlanning(gateCtx, frozen)
			if err != nil || !managed && (planning.Scope == aicapability.BailianPlanningProjectStep || profile.UsesProductPlanning() || sharedSellingPoints) {
				return governed.ErrNotDispatched
			}
			if recentHistory || planning.SellingPointsCount {
				execution, err := p.agent.selectedProfile(gateCtx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope))
				if err != nil || scopedWorkbenchContentProfile(execution, managed, selected,
					agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion).PromptVersion != agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion {
					return governed.ErrNotDispatched
				}
			}
			if planning.SellingPointsCount {
				mode, err := p.agent.configuration.ReadExecutionMode(gateCtx, agent.ExecutionIdentity{
					OrganizationID: command.Scope.OrganizationID, ActorID: command.Scope.ActorID, MemberID: command.MemberID,
				}, p.agent.modeSubject())
				if err != nil || mode.Mode != agent.ModeDefault {
					return governed.ErrNotDispatched
				}
			}
			return nil
		}
		if err := checkStep(ctx); err != nil {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		priorGate := scopeGate
		scopeGate = func(gateCtx context.Context) error {
			if err := priorGate(gateCtx); err != nil {
				return err
			}
			return checkStep(gateCtx)
		}
	}
	callCtx, cancel := context.WithDeadline(ctx, command.Deadline)
	defer cancel()
	callCtx = context.WithValue(callCtx, workbenchPlannerScopeGate{}, func(gateCtx context.Context) error {
		execution, e := p.agent.selectedProfile(gateCtx, command.Scope.OrganizationID, workbenchModelPurpose(command.WorkScope))
		// Shared selling points attests its specialized projection in scopeGate.
		if e != nil || !sharedSellingPoints && !p.matchesPlanningSource(profile, execution) {
			return governed.ErrNotDispatched
		}
		if scopeGate != nil {
			return scopeGate(gateCtx)
		}
		return nil
	})
	decision, err := p.model.Decide(productPlanningContext(callCtx, command.WorkScope), prepared)
	if err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	if decision.Mode == aiworkbench.PlanReady && sharedSellingPoints {
		decision.GoalSummary = "生成商品卖点"
	}
	terminal := aiworkbench.PlanTerminal{AssistantText: decision.AssistantText, Mode: decision.Mode, GoalSummary: decision.GoalSummary}
	if decision.Mode == aiworkbench.PlanReady {
		proposal, buildErr := p.buildProposalForSellingPoints(ctx, command, decision.GoalSummary, decision.SellingPointsCount)
		if buildErr != nil {
			return aiworkbench.PlanTerminal{AssistantText: contentPreflightClarification(buildErr), Mode: aiworkbench.PlanClarify}, nil
		}
		terminal.Proposal = &proposal
	}
	return terminal, nil
}

func (p *workbenchPlanner) buildProposal(ctx context.Context, c aiworkbench.PlanningCommand, goal string) (aiworkbench.ExecutionProposal, error) {
	return p.buildProposalForSellingPoints(ctx, c, goal, 0)
}

func (p *workbenchPlanner) buildProposalForSellingPoints(ctx context.Context, c aiworkbench.PlanningCommand, goal string, sellingPointsCount int) (aiworkbench.ExecutionProposal, error) {
	i, err := p.agent.freshChatIdentity(ctx)
	if err != nil || i.TenantID != c.Scope.OrganizationID || i.UserID != c.Scope.ActorID {
		return aiworkbench.ExecutionProposal{}, review.ErrForbidden
	}
	var projectStep bool
	if c.FrozenScope != nil {
		if !c.ScopeRef().Valid() {
			return aiworkbench.ExecutionProposal{}, aiworkbench.ErrUnavailable
		}
		fresh := authidentity.WithAuthenticatedIdentity(ctx, i)
		if err := p.workbench.scopes.reader.Check(fresh, *c.FrozenScope, i.EffectiveMemberID, true); err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		projectStep, err = p.workbench.checkProjectStepPlanning(fresh, c.FrozenScope)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
	}
	binding, err := p.agent.workbenchSelectionBinding(ctx, i, c.WorkScope)
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	scope := agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}
	configuration, err := p.agent.configuration.ReadAgent(ctx, scope, p.agent.definition.ID)
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	if configuration.Activation != "ENABLED" {
		return aiworkbench.ExecutionProposal{}, agentconfig.ErrNotEnabled
	}
	baseProfile, err := p.agent.selectedProfile(ctx, i.TenantID, workbenchModelPurpose(c.WorkScope))
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	profile := baseProfile
	var selection reviewproposal.ContentSelection
	if c.WorkScope.TaskSelection != nil {
		selection = c.WorkScope.TaskSelection.Parameters
	}
	planned, planErr := aicapability.DecodeTextProfileSnapshot(c.ModelProfile)
	limits, err := p.agent.generationLimitsAfterPlanning(ctx, c, planned)
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	planningProfile := planned.Profile
	sharedSellingPoints := planErr == nil && planningProfile.ProjectSellingPointsOperation() == aicapability.OperationAIWorkbenchChatPlan
	if sharedSellingPoints {
		if !projectStep || i.EffectiveMemberID != c.MemberID || !einoplanner.SupportsProjectSellingPointsPlanning(c.FrozenScope, c.WorkScope) ||
			sellingPointsCount < 1 || sellingPointsCount > 2 {
			return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
		}
		selection.SellingPointsCount = sellingPointsCount
		profile, err = p.agent.projectSellingPointsProfile(ctx, i.TenantID, aicapability.ProjectSellingPointsContentPromptVersion)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		if err := p.checkSharedPlanningExecution(ctx, i, planningProfile, profile); err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
	} else if !c.ScopeRef().Absent() {
		sellingPrompt := agentconfig.BailianProjectSellingPointsPromptForCount(sellingPointsCount)
		profile = scopedWorkbenchContentProfile(profile, projectStep, c.WorkScope, sellingPrompt)
	}
	if planningProfile.UsesProductPlanning() && !sameWorkbenchTextRoute(planningProfile, profile) ||
		len(c.ModelProfile) != 0 && (planErr != nil || !p.matchesPlanningSource(planningProfile, profile)) {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
	}
	if !sharedSellingPoints && sellingPointsCount != 0 && aicapability.BailianShortSellingPointsCount(profile.AdapterPolicyVersion) != sellingPointsCount {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
	}
	if planned.AllocationVersion == aicapability.MiniTextAllocationV1 && !sameMiniTextAllocationRoute(planned.Profile, profile) {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
	}
	if planned.Version == aicapability.WorkbenchTaskBudgetVersion &&
		(planned.Profile.BillingMode == aicapability.ModelUsageOnly) != (profile.BillingMode == aicapability.ModelUsageOnly) {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
	}
	var contentCapacity aicapability.TextCapacityEvidence
	if planned.Budget.Capacity != (aicapability.TextCapacityEvidence{}) {
		contentCapacity, err = p.agent.dynamicContentCapacity(ctx, i.TenantID, profile, agentconfig.ContentPurpose(selection))
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
	}
	if !contentCapacity.UsesEstimate() && (sharedSellingPoints || agentconfig.IsBailianProjectSellingPointsPrompt(profile.PromptVersion)) {
		if !projectStep || i.EffectiveMemberID != c.MemberID {
			return aiworkbench.ExecutionProposal{}, review.ErrForbidden
		}
		if err := p.workbench.authorizeProductHistory(ctx, c.Scope, c.ConversationID, c.SourceSequence, i); err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		evidence, err := p.agent.workbenchCanonicalText(ctx, identity, binding)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		if profile.PromptVersion == agentconfig.BailianProjectTwoShortSellingPointsPromptVersion {
			source, err := contentagent.SingleCanonicalSellingPointSource(evidence, binding)
			if err != nil {
				return aiworkbench.ExecutionProposal{}, err
			}
			if source != "" {
				const prompt = agentconfig.BailianProjectTwoSingleSourceSellingPointsPromptVersion
				profile = scopedWorkbenchContentProfile(baseProfile, projectStep, c.WorkScope, prompt)
				if profile.PromptVersion != prompt {
					return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
				}
			}
		}
		workContext, err := p.workbench.contentWorkbenchModelInput(ctx, c)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		budget, err := p.agent.previewDynamicContentBudget(ctx, identity, contentCapacity, limits, selection)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		if err := texteino.CheckProjectSellingPointsQuote(identity, binding, profile, limits,
			selection, goal, workContext, evidence, budget); err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
	}
	model := aicapability.TextProfileSnapshot{Profile: profile, Capacity: contentCapacity}
	if contentCapacity != (aicapability.TextCapacityEvidence{}) {
		model.AllocationVersion = aicapability.QualifiedTextAllocationV1
	}
	if model.Capacity.UsesEstimate() {
		if planned.Version != aicapability.AuthorizedTextBudgetVersion || !planned.Budget.Capacity.UsesEstimate() || c.FrozenScope == nil || c.WorkScope.TemplateID != "" || c.WorkScope.KnowledgeBaseID != "" {
			return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
		}
		workContext, err := p.workbench.contentWorkbenchModelInput(ctx, c)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		quote, budget, _, err := p.agent.estimateContentDecision(ctx, identity, binding, selection, goal, workContext, model, limits)
		if err != nil {
			return aiworkbench.ExecutionProposal{}, err
		}
		model.Version = aicapability.AuthorizedTextBudgetVersion
		model.FrozenExecutionBudget = budget
		model.EstimateApproval = quote.ApprovalDigest
		model.EstimatedMicropoints = quote.Estimate.EstimatedMicropoints
		model.MaximumMicropoints = quote.Estimate.CustomerMicropoints
	}
	rawProfile, err := model.Encode()
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	mode, err := p.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}, p.agent.modeSubject())
	if err != nil {
		return aiworkbench.ExecutionProposal{}, err
	}
	if (sellingPointsCount != 0 || model.Capacity.UsesEstimate()) && mode.Mode != agent.ModeDefault {
		return aiworkbench.ExecutionProposal{}, aiworkbench.ErrProposalStale
	}
	proposal := aiworkbench.ExecutionProposal{WorkbenchContextRef: c.ScopeRef(), Kind: "product.title.optimize", Scope: c.Scope, GoalSummary: goal,
		OperationID: binding.ContextID, ProductKey: binding.ProductKey, CatalogVersion: binding.CatalogVersion,
		PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform,
		AgentID: p.agent.definition.ID, AgentVersion: p.agent.definition.Version,
		ObservedAgentRevision: configuration.Revision, ObservedActivationEpoch: configuration.ActivationEpoch,
		ObservedModeRevision: mode.Revision,
		TemplateID:           c.WorkScope.TemplateID, TemplateRevision: c.WorkScope.TemplateRevision,
		KnowledgeBaseID: c.WorkScope.KnowledgeBaseID, ExecutionModelProfile: rawProfile}
	if c.WorkScope.TaskSelection != nil {
		proposal.Kind = aiworkbench.ContentTaskKind
		proposal.ContextKind = binding.ContextKind
		proposal.ContentSelection = selection
		proposal.ExecutionLimits = limits
		if planned.Version == aicapability.WorkbenchTaskBudgetVersion {
			// Scheduling authorizes a separate per-occurrence budget. Keep its
			// baseline in the shared proposal; the manual Task freezes its own remainder.
			proposal.ExecutionLimits = p.agent.config.Limits
		}
		if c.WorkScope.ShortDescriptionPilot {
			if mode.Mode != agent.ModeDefault || profile.PromptVersion != agentconfig.ShortDescriptionPilotPromptVersion {
				return aiworkbench.ExecutionProposal{}, aiworkbench.ErrUnavailable
			}
			proposal.ExecutionLimits = descriptionPilotLimits(proposal.ExecutionLimits)
		}
	}
	if proposal.KnowledgeBaseID != "" {
		knowledgeCtx, e := knowledgeRequestContext(authidentity.WithAuthenticatedIdentity(ctx, i))
		if e != nil {
			return aiworkbench.ExecutionProposal{}, e
		}
		selection, e := p.agent.context.ObserveSelection(knowledgeCtx, knowledge.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, proposal.KnowledgeBaseID, binding)
		if e != nil {
			return aiworkbench.ExecutionProposal{}, e
		}
		proposal.KnowledgeRevisionSetDigest = selection.Digest
	}
	return proposal, nil
}

func (p *workbenchPlanner) FailureState(ctx context.Context, c aiworkbench.PlanningCommand, callErr error) aiworkbench.PlanningState {
	if _, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile); ok {
		return commerceGoalPlanningFailure(callErr)
	}
	operation := aicapability.OperationAIWorkbenchChatPlan
	if len(c.WorkScope.ChatImages) != 0 {
		operation = aicapability.OperationAIWorkbenchChatImages
	}
	checkStartedBeforeDeadline := time.Now().Before(c.Deadline)
	fact, err := p.agent.config.Ledger.ReadModelInvocation(ctx, c.Scope.OrganizationID, c.PlannerInvocationID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// A concurrent image reply may still claim the original request. Only a
		// read started after the dispatch deadline can establish absence.
		if operation == aicapability.OperationAIWorkbenchChatImages && checkStartedBeforeDeadline {
			return aiworkbench.PlanningReadyToDispatch
		}
		if errors.Is(callErr, governed.ErrNotDispatched) && !errors.Is(callErr, governed.ErrOutcomeUnknown) {
			return aiworkbench.PlanningFailedBeforeDispatch
		}
		if c.WorkScope.PlainReply != "" {
			return aiworkbench.PlanningUnknown
		}
		// An authoritative absent fact permits re-claiming this same frozen
		// invocation. The executor's atomic claim still elects one caller;
		// the original deadline and final authorization gate still apply.
		if time.Now().Before(c.Deadline) {
			return aiworkbench.PlanningReadyToDispatch
		}
		return aiworkbench.PlanningUnknown
	}
	if err == nil && fact.BillingMode == aicapability.ModelUsageOnly &&
		fact.InvocationID == c.PlannerInvocationID && fact.TenantID == c.Scope.OrganizationID &&
		fact.UserID == c.Scope.ActorID && fact.MemberID == c.MemberID && fact.InputHash == c.InputHash &&
		fact.Operation == operation {
		if fact.NotSent() {
			return aiworkbench.PlanningFailedBeforeDispatch
		}
		if fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.UsageKnown && fact.ErrorCategory == aicapability.ErrorStructuredOutputInvalid {
			return aiworkbench.PlanningInvalidOutput
		}
		// The original claim is the only authority that could send again.
		// Keep the existing ready window so stored planning output can be recovered.
	}
	if errors.Is(callErr, governed.ErrNoDispatchReleased) && err == nil &&
		fact.InvocationID == c.PlannerInvocationID && fact.TenantID == c.Scope.OrganizationID &&
		fact.UserID == c.Scope.ActorID && fact.MemberID == c.MemberID && fact.InputHash == c.InputHash &&
		fact.Operation == operation && fact.Outcome == aicapability.InvocationFailed &&
		fact.UsageKnown && fact.EstimatedCostKnown && fact.PromptTokens == 0 && fact.CompletionTokens == 0 && fact.TotalTokens == 0 &&
		(fact.ErrorCode == "reservation_failed_before_dispatch" || fact.ErrorCode == "rejected_before_dispatch") {
		return aiworkbench.PlanningFailedBeforeDispatch
	}
	if errors.Is(callErr, governed.ErrObservedInvalidSettled) && err == nil &&
		fact.InvocationID == c.PlannerInvocationID && fact.TenantID == c.Scope.OrganizationID &&
		fact.UserID == c.Scope.ActorID && fact.MemberID == c.MemberID && fact.InputHash == c.InputHash &&
		fact.Operation == operation &&
		fact.Outcome == aicapability.InvocationUsageObservedFailed &&
		fact.ErrorCategory == aicapability.ErrorStructuredOutputInvalid &&
		fact.UsageKnown && fact.EstimatedCostKnown && fact.TotalTokens > 0 {
		return aiworkbench.PlanningInvalidOutput
	}
	if c.WorkScope.PlainReply != "" {
		return aiworkbench.PlanningUnknown
	}
	if err == nil && fact.Operation == operation &&
		time.Now().Before(c.Deadline.Add(30*time.Second)) {
		return aiworkbench.PlanningReadyToDispatch
	}
	return aiworkbench.PlanningUnknown
}

func (x workbenchExecution) Prepare(ctx context.Context, p aiworkbench.ExecutionProposal, key string) (aiworkbench.PreparedTask, error) {
	if x.workbench != nil && !p.WorkbenchContextRef.Absent() {
		step, managed, err := x.workbench.store.ProjectStepForConversation(ctx, p.Scope, p.ConversationID)
		if err != nil {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
		}
		if managed {
			identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			if x.workbench.projectExecution == nil || !ok || identity.EffectiveMemberID != step.MemberID {
				return aiworkbench.PreparedTask{}, review.ErrForbidden
			}
			return x.prepareTask(ctx, p, key, true, true)
		}
		command, err := x.workbench.store.GetCommand(ctx, p.Scope, p.WorkbenchContextRef.CommandKey)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if command.FrozenScope.HasOwnFieldHistory() {
			if !command.PlannedOwnField() || command.ScopeRef() != p.WorkbenchContextRef || command.ProposalID != p.ID {
				return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
			}
			if _, err := x.workbench.contentWorkbenchModelInput(ctx, command); err != nil {
				return aiworkbench.PreparedTask{}, err
			}
		}
		if command.DirectContentAccepted() {
			field, err := x.workbench.store.ClaimedListingCopyProposal(ctx, p.Scope, p.WorkbenchContextRef, p.ID, p.Digest, key)
			if err != nil {
				return aiworkbench.PreparedTask{}, err
			}
			if field != nil {
				return x.prepareTask(ctx, *field, key, true, false)
			}
			if !command.MatchesDirectContentProposal(p) {
				return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
			}
			if command.WorkScope.DirectContentVersion == aiworkbench.DirectTitleVersion || command.HasDirectCopyHistory() {
				if _, err := x.workbench.contentWorkbenchModelInput(ctx, command); err != nil {
					return aiworkbench.PreparedTask{}, err
				}
			}
			return x.prepareTask(ctx, p, key, true, false)
		}
	}
	return x.prepareTask(ctx, p, key, false, false)
}

func (x workbenchExecution) AdmitConfirmation(ctx context.Context, owner aiworkbench.Scope, proposal aiworkbench.ExecutionProposal, key string) (context.Context, error) {
	if x.workbench == nil {
		return ctx, nil
	}
	return x.workbench.authorizeProjectProposal(ctx, owner, proposal, key)
}

func proposalActivation(p aiworkbench.ExecutionProposal) *agentconfig.ActivationPrecondition {
	return &agentconfig.ActivationPrecondition{Epoch: p.ObservedActivationEpoch, Revision: p.ObservedAgentRevision}
}

func (x workbenchExecution) prepareTask(ctx context.Context, p aiworkbench.ExecutionProposal, key string, manualOnly, managedProject bool) (aiworkbench.PreparedTask, error) {
	var frozen aiworkbench.FrozenScope
	if !p.WorkbenchContextRef.Absent() {
		if x.workbench == nil {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
		}
		scope, err := x.workbench.authorizedFrozenScope(ctx, p.Scope, p.WorkbenchContextRef, true)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		frozen = scope
	}
	if _, err := agentconfig.ParseModeRevision(p.ObservedModeRevision); err != nil {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
	}
	a := x.agent
	if a == nil || !a.workbenchKind(p.Kind) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
	}
	i, err := a.currentAgentIdentity(ctx)
	if err != nil || p.Scope != (aiworkbench.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}) {
		return aiworkbench.PreparedTask{}, review.ErrForbidden
	}
	if x.workbench != nil && x.workbench.proposalHistoryUnavailable(ctx, p.Scope, p, i) {
		return aiworkbench.PreparedTask{}, review.ErrForbidden
	}
	binding, err := a.workbenchProposalBinding(ctx, i, p)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	if binding.ProductKey != p.ProductKey || binding.CatalogVersion != p.CatalogVersion || binding.PublicationID != p.PublicationID ||
		p.AgentID != a.definition.ID || p.AgentVersion != a.definition.Version {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrRevisionMismatch
	}
	configuration, err := a.configuration.ReadAgent(ctx, agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, p.AgentID)
	if err != nil || configuration.Activation != "ENABLED" || configuration.Revision != p.ObservedAgentRevision || configuration.ActivationEpoch != p.ObservedActivationEpoch {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrRevisionMismatch
	}
	modelSnapshot, snapshotErr := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	if snapshotErr != nil || modelSnapshot.Budget != (aicapability.TextBudgetRequest{}) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
	}
	profile := modelSnapshot.Profile
	if profile.IsConfirmedChatVerification() && (managedProject || !manualOnly) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
	}
	ctx, err = a.authorizeConfirmedChatVerification(ctx, agent.ExecutionIdentity{
		OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID,
	}, p, key, modelSnapshot)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	if p.UsesNativeContentExecution() {
		if managedProject || scheduledExecutionContext(ctx) {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		return x.prepareNativeContent(ctx, p, key, i, binding, frozen, profile)
	}
	retired, err := x.workbench.retiredLegacyContent(ctx, p.Scope, p.WorkbenchContextRef, p.ContextKind, p.ContentSelection)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	if retired {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
	}
	verification := governed.IsBailianContentVerificationPolicy(profile.AdapterPolicyVersion)
	if managedProject && !verification && x.workbench != nil {
		if trial, err := x.workbench.isContentVerificationSuccessor(ctx, p.Scope, p.ConversationID); err != nil || trial {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
	}
	if verification {
		if x.workbench == nil || !managedProject {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		ctx, err = x.workbench.contentVerificationProposal(ctx, p, key, modelSnapshot)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	confirmedChat := profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy
	scopedSellingPoints := p.ContentSelection.SellingPointsOnly() && frozen.Scope.Kind == "general" &&
		!frozen.Scope.TrialQuoteOnly && aicapability.IsWorkbenchDirectContentBudget(modelSnapshot.Version)
	if scopedSellingPoints || confirmedChat {
		actor := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		version, err := a.checkConfirmedSellingPointEvidence(ctx, actor, binding, p.ContentSelection, modelSnapshot.Version, false)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if confirmedChat != (scopedSellingPoints && version != "") || confirmedChat && managedProject {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		if confirmedChat {
			ctx = withConfirmedChatSellingPoints(ctx, actor, binding, version)
		}
	}
	if modelSnapshot.Capacity != (aicapability.TextCapacityEvidence{}) {
		current, capacityErr := a.dynamicContentCapacity(ctx, i.TenantID, profile, agentconfig.ContentPurpose(p.ContentSelection))
		if scheduledExecutionContext(ctx) || capacityErr != nil || current != modelSnapshot.Capacity ||
			modelSnapshot.AllocationVersion != aicapability.QualifiedTextAllocationV1 {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
	}
	var template *agentconfig.TemplateRef
	if p.TemplateID != "" {
		template = &agentconfig.TemplateRef{TemplateID: p.TemplateID, Revision: p.TemplateRevision}
	}
	requestCtx := ctx
	limits := a.config.Limits
	budgetVersion := modelSnapshot.Version
	allocationVersion := modelSnapshot.AllocationVersion
	if x.workbench != nil && !p.WorkbenchContextRef.Absent() {
		var parent aicapability.TextProfileSnapshot
		limits, parent, err = x.workbench.proposalGenerationLimits(ctx, p)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if parent.Version == aicapability.WorkbenchTaskBudgetVersion || aicapability.IsWorkbenchDirectContentBudget(parent.Version) {
			budgetVersion = parent.Version
		}
		if parent.Profile.UsesProductPlanning() && !sameWorkbenchTextRoute(parent.Profile, profile) {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		if parent.AllocationVersion == aicapability.MiniTextAllocationV1 {
			if !sameMiniTextAllocationRoute(parent.Profile, profile) {
				return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
			}
			allocationVersion = parent.AllocationVersion
		}
	}
	estimate := modelSnapshot.Capacity.UsesEstimate()
	if estimate {
		if (modelSnapshot.Version != aicapability.AuthorizedTextBudgetVersion && aicapability.WorkbenchDirectEvidenceDigest(modelSnapshot.Version) == "") || x.workbench == nil || x.workbench.plan == nil || modelSnapshot.EstimateApproval == "" || modelSnapshot.MaximumMicropoints <= 0 ||
			p.TemplateID != "" || p.KnowledgeBaseID != "" || a.bailianContentPreRead == nil {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		if profile.ProjectSellingPointsOperation() == aicapability.OperationProductContentDecision && !managedProject {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
		}
		manualOnly = true
	}
	if profile.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion {
		if manualOnly || scheduledExecutionContext(ctx) {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
		}
		requestCtx, err = x.workbench.descriptionPilotProposalContext(ctx, i, p)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		manualOnly = true
		limits = descriptionPilotLimits(limits)
	}
	if p.KnowledgeBaseID != "" {
		requestCtx, err = knowledgeRequestContext(ctx)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	if p.Kind == aiworkbench.ContentTaskKind && !p.MatchesExecutionLimits(limits, budgetVersion) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
	}
	if aicapability.IsWorkbenchDirectContentBudget(budgetVersion) && !managedProject {
		identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		if _, err := a.checkConfirmedSellingPointEvidence(ctx, identity, binding, p.ContentSelection, budgetVersion, false); err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	var sellingPointEvidence json.RawMessage
	if aicapability.IsWorkbenchDirectContentBudget(budgetVersion) && !estimate {
		actor := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		sellingPointEvidence, err = a.workbenchCanonicalText(ctx, actor, binding)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	sharedSellingPoints := profile.ProjectSellingPointsOperation() == aicapability.OperationProductContentDecision
	if sharedSellingPoints || agentconfig.IsBailianProjectSellingPointsPrompt(profile.PromptVersion) {
		if x.workbench == nil || p.WorkbenchContextRef.Absent() || a.selectTitleProfile == nil {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		projectStep, err := x.workbench.checkProjectStepPlanning(ctx, &frozen)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if !projectStep {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProjectStepApprovalRequired
		}
		if sharedSellingPoints {
			current, err := a.projectSellingPointsProfile(ctx, i.TenantID, profile.PromptVersion)
			if err != nil || current != profile || !managedProject || !manualOnly || p.ContentSelection.SellingPointsCount == 0 ||
				profile.PromptVersion != aicapability.ProjectSellingPointsContentPromptVersion || p.WorkbenchContextRef.Contract != agent.WorkbenchProductTaskContextContract ||
				!einoplanner.SupportsProjectSellingPointsPlanning(&frozen, aiworkbench.WorkScope{TaskSelection: p.Selection(),
					TemplateID: p.TemplateID, TemplateRevision: p.TemplateRevision, KnowledgeBaseID: p.KnowledgeBaseID}) {
				return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
			}
		} else {
			current, err := a.selectedProfile(ctx, i.TenantID, agentconfig.ContentPurpose(p.ContentSelection))
			if err != nil || scopedWorkbenchContentProfile(current, projectStep, aiworkbench.WorkScope{
				TaskSelection: p.Selection(), TemplateID: p.TemplateID, KnowledgeBaseID: p.KnowledgeBaseID,
			}, profile.PromptVersion) != profile {
				return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
			}
		}
		identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		mode, err := a.configuration.ReadExecutionMode(ctx, identity, a.modeSubject())
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if mode.Revision != p.ObservedModeRevision ||
			(sharedSellingPoints || aicapability.BailianShortSellingPointsCount(profile.AdapterPolicyVersion) != 0) && mode.Mode != agent.ModeDefault {
			return aiworkbench.PreparedTask{}, aiworkbench.ErrProposalStale
		}
		workContext, err := a.authorizedContentWorkbenchInput(ctx, identity, p.WorkbenchContextRef)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		if !estimate {
			evidence, err := a.quoteWorkbenchSellingPoints(ctx, i, binding, profile, limits, p.ContentSelection, p.GoalSummary, workContext, modelSnapshot.Capacity)
			if err != nil {
				return aiworkbench.PreparedTask{}, err
			}
			if sharedSellingPoints || profile.AdapterPolicyVersion == aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy {
				sellingPointEvidence = evidence
			}
		}
	}
	var estimateApproval string
	if estimate {
		identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		workContext, err := a.authorizedContentWorkbenchInput(ctx, identity, p.WorkbenchContextRef)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		quote, _, evidence, err := a.estimateContentDecision(ctx, identity, binding, p.ContentSelection, p.GoalSummary, workContext, modelSnapshot, limits)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		estimateApproval, err = authorizeTextBudget(modelSnapshot.Version, quote)
		if err != nil {
			return aiworkbench.PreparedTask{}, err
		}
		sellingPointEvidence = evidence
	}
	if !p.WorkbenchContextRef.Absent() {
		// Preparation precedes the project owner's confirmation. Managed
		// project identity was resolved by Prepare; no prepared snapshot can
		// run until the original confirmation has created its Task.
		checkPoints := !manualOnly && einoplanner.IsGeneralScopeWithoutStore(&frozen) &&
			p.TemplateID == "" && p.KnowledgeBaseID == "" && p.ContextKind == "own_product" &&
			p.ContentSelection.TargetLanguage == "en-US" && p.ContentSelection.DescriptionOnly() &&
			profile.ModelID == "qwen4-max" && profile.AdapterKind == string(governed.AdapterBailianResponses) &&
			profile.PromptVersion == agentconfig.BailianScopedContentPromptVersion && profile.BillingMode == aicapability.ModelPlatformPoints
		requestCtx = context.WithValue(requestCtx, workbenchQuoteKey{}, workbenchQuote{
			ref: p.WorkbenchContextRef, key: key, binding: binding, checkInitialPoints: checkPoints,
			sellingPointEvidence:  sellingPointEvidence,
			dynamicTextCapacity:   modelSnapshot.Capacity,
			textAllocationVersion: allocationVersion,
			frozenTextBudget:      modelSnapshot.FrozenExecutionBudget,
			estimatedTextApproval: estimateApproval,
			budgetVersion:         budgetVersion,
			generationLimits:      limits,
		})
	}
	var manual []bool
	if manualOnly {
		manual = []bool{true}
	}
	approval := textExecutionApproval{Profile: profile, ModeRevision: p.ObservedModeRevision, Activation: proposalActivation(p)}
	request, err := a.prepareTextRequest(requestCtx, binding, key, p.KnowledgeBaseID,
		p.KnowledgeRevisionSetDigest, template, approval, p.GoalSummary, p.ContentSelection, p.WorkbenchContextRef, nil, manual...)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	if !p.WorkbenchContextRef.Absent() {
		if _, err := x.workbench.authorizedFrozenScope(ctx, p.Scope, p.WorkbenchContextRef, true); err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrUnavailable
	}
	return aiworkbench.PreparedTask{ProposalDigest: p.Digest, ConfigurationSnapshotRef: request.ConfigurationSnapshotRef,
		ContextSnapshotRef: request.ContextSnapshotRef, ExecutionRequest: raw}, nil
}

func (x workbenchExecution) Start(ctx context.Context, task aiworkbench.BusinessTask) error {
	_, err := x.startTask(ctx, task)
	return err
}

// startTask reports whether the Agent owner mutation may have begun. A known
// pre-owner failure must leave the HTTP action receipt retryable with a new key.
func (x workbenchExecution) startTask(ctx context.Context, task aiworkbench.BusinessTask) (bool, error) {
	return x.startTaskAction(ctx, task, false)
}

func (x workbenchExecution) startTaskAction(ctx context.Context, task aiworkbench.BusinessTask, reconcileOnly bool) (bool, error) {
	a := x.agent
	if a == nil || !a.workbenchKind(task.Kind) {
		return false, aiworkbench.ErrUnavailable
	}
	i, err := a.currentAgentIdentity(ctx)
	if err != nil || task.Scope != (aiworkbench.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}) {
		return false, review.ErrForbidden
	}
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil || request.Key != task.ExecutionRequestKey ||
		(request.RuntimeVersion == "" && !reconcileOnly) ||
		request.GoalSummary != task.GoalSummary ||
		request.ConfigurationSnapshotRef != task.ConfigurationSnapshotRef || request.ContextSnapshotRef != task.ContextSnapshotRef {
		return false, aiworkbench.ErrUnavailable
	}
	if task.ScheduledOccurrenceID != "" && !request.ManualReviewOnly {
		return false, review.ErrForbidden
	}
	scope := agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}
	current, found, err := a.store.Lookup(ctx, scope, request.Binding, request.Key)
	if err != nil {
		return false, err
	}
	if found {
		if current.State.Request != request {
			return false, agent.ErrConflict
		}
		now := time.Now()
		if current.State.Phase == agent.Running && now.After(current.State.Deadline.Add(30*time.Second)) {
			if request.RuntimeVersion.UsesNativeContentADK() {
				if _, err := a.readWorkbenchContentUsage(ctx, i, task, current); err != nil {
					return false, aiworkbench.ErrUnavailable
				}
			}
			_, err = a.store.FinalizeExpiredRunning(ctx, scope, request.Binding, request.Key, current.State.Revision, now)
			return true, err
		}
		if reconcileOnly {
			// Another action may have finished the original run after this
			// action claimed its receipt. Return the current result for readback.
			if current.State.Phase == agent.Running {
				return false, aiworkbench.ErrUnavailable
			}
			return false, nil
		}
		if agentRunReviewable(current.State) {
			_, err = a.finishTitleCandidate(ctx, current)
			return true, err
		}
		return false, nil
	}
	if reconcileOnly {
		return false, aiworkbench.ErrUnavailable
	}
	if task.ScheduledOccurrenceID == "" && !request.RuntimeVersion.UsesNativeContentADK() {
		retired, err := x.workbench.retiredLegacyContent(ctx, task.Scope, request.WorkbenchContextRef, request.Binding.ContextKind, request.ContentSelection)
		if err != nil {
			return false, err
		}
		if retired {
			return false, aiworkbench.ErrProposalStale
		}
	}
	binding, err := a.workbenchCurrentBinding(ctx, i, request.Binding)
	if err != nil || binding != request.Binding {
		return false, aiworkbench.ErrRevisionMismatch
	}
	if !request.WorkbenchContextRef.Absent() {
		if x.workbench == nil {
			return false, aiworkbench.ErrUnavailable
		}
		if _, err := x.workbench.authorizedFrozenScope(ctx, task.Scope, request.WorkbenchContextRef, false); err != nil {
			return false, err
		}

		if !request.RuntimeVersion.UsesNativeContentADK() {
			if err := x.workbench.checkTaskBudgetStart(ctx, task.Scope, request, true); err != nil {
				return false, err
			}
		}
	}
	ctx, err = a.descriptionPilotTaskContext(ctx, scope, request)
	if err != nil {
		return false, err
	}
	ctx, err = a.authorizeContentVerificationRequest(ctx, scope, request)
	if err != nil {
		return false, err
	}
	ctx, err = a.confirmedChatTaskContext(ctx, request)
	if err != nil {
		return false, err
	}
	if !a.frozenTitleProfileReady(ctx, scope, request) {
		return false, aiworkbench.ErrUnavailable
	}
	if !request.ContextSnapshotRef.Absent() {
		ctx, err = knowledgeRequestContext(ctx)
		if err != nil {
			return false, err
		}
	}
	runtime := a.workbenchContentRuntime(request)
	if runtime == nil {
		return false, aiworkbench.ErrUnavailable
	}
	run, claimAttempted, err := runtime.StartWithClaimAttempt(ctx, request)
	if errors.Is(err, agent.ErrProjectExecutionStopped) {
		return false, err
	}
	if err == nil {
		_, err = a.finishTitleCandidate(ctx, run)
	}
	return claimAttempted, err
}

var _ aiworkbench.PlanningPort = (*workbenchPlanner)(nil)
var _ aiworkbench.ExecutionPort = workbenchExecution{}
