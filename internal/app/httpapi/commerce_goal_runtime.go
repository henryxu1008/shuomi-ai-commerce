package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"gorm.io/gorm"
)

// DynamicCommerceGoalDependencies use the existing Run owner; they do not
// enable the Product Agent, ordinary Chat planner or provider qualification.
type DynamicCommerceGoalDependencies struct {
	RunDB               *gorm.DB
	Ledger              ProductAgentInvocationLedger
	ChannelCredentials  credential.SecretReader
	CurrentTextPolicies governed.RoutePolicyReader
	transport           http.RoundTripper // only synthetic HTTP fixtures
}

type commerceGoalRuntime struct {
	routes   *routeconfig.SharedModelService
	executor *governed.Executor
	usage    CommerceGoalUsageReader
}

// Shared deployment ceiling, independent of the tenant, provider or model.
// Each task additionally uses the live qualified capacity and explicit offer.
func (a *aiWorkbenchApplication) commerceGoalLimits() agent.Limits {
	if a.commerceGoalRuntime != nil {
		return agent.Limits{Steps: 12, ModelCalls: 4, Tokens: 250000, CostMicros: 1000000, Currency: "USD", Runtime: 2 * time.Minute}
	}
	return a.agent.config.Limits
}

func (a *aiWorkbenchApplication) canAttachCommerceGoal(dynamic bool) bool {
	if a == nil {
		return false
	}
	if a.commerceGoalRuntime != nil {
		return dynamic && a.conversationOnly && a.agent == nil && a.plan == nil && a.service != nil
	}
	// Preserve the already admitted original full-workbench path.
	return a.agent != nil && !a.conversationOnly && (!dynamic || a.plan != nil)
}

func (a *aiWorkbenchApplication) freshGoalIdentity(ctx context.Context) (authidentity.AuthenticatedIdentity, error) {
	if a != nil && a.commerceGoalRuntime != nil {
		return freshLiveAgentIdentity(ctx, a.resolver, a.authorizer, a.admittedOrganization)
	}
	if a == nil || a.agent == nil {
		return authidentity.AuthenticatedIdentity{}, agent.ErrUnavailable
	}
	return a.agent.freshIdentity(ctx)
}

type commerceGoalResourceAuthorizer struct{ app *aiWorkbenchApplication }

func (a commerceGoalResourceAuthorizer) authorize(ctx context.Context, org, actor, member string) error {
	i, err := a.app.freshGoalIdentity(ctx)
	if err != nil || i.TenantID != org || i.UserID != actor || i.EffectiveMemberID != member {
		return review.ErrForbidden
	}
	return nil
}

func (a commerceGoalResourceAuthorizer) AuthorizeModelInvocation(ctx context.Context, fact aicapability.InvocationRecord) error {
	if !fact.ValidCommerceGoalBinding() || fact.BillingMode != aicapability.ModelUsageOnly {
		return review.ErrForbidden // no platform payer owner in this composition
	}
	return a.authorize(ctx, fact.TenantID, fact.UserID, fact.MemberID)
}

func (a *aiWorkbenchApplication) configureDynamicCommerceGoal(ctx context.Context, cfg DynamicCommerceGoalDependencies, commercial *gorm.DB) error {
	if cfg.RunDB == nil || cfg.Ledger == nil || commercial == nil || cfg.RunDB == commercial || cfg.ChannelCredentials == nil || a.agent != nil || a.plan != nil || a.service != nil {
		return aiworkbench.ErrUnavailable
	}
	reader, ok := cfg.CurrentTextPolicies.(qualified.SharedTextReader)
	if !ok {
		return aiworkbench.ErrUnavailable
	}
	routes, ok := reader.Service.(*routeconfig.SharedModelService)
	if !ok || routes == nil {
		return aiworkbench.ErrUnavailable
	}
	metadata, err := channelstore.New(cfg.RunDB, nil)
	if err != nil {
		return err
	}
	resolver, err := governed.NewManagedOrganizationRouteResolver(cfg.ChannelCredentials, reader)
	if err != nil {
		return err
	}
	resolver = resolver.WithPlainReplyMetadata(metadata)
	auth := commerceGoalResourceAuthorizer{app: a}
	points, err := resourceadapter.NewGormModelInvocationRepository(commercial, resourceadapter.TransactionConfig{}, cfg.Ledger, auth)
	if err != nil {
		return err
	}
	// Native goals record enterprise-owned usage in the original invocation
	// ledger only. They have no platform settlement or recovery authority.
	executor := &governed.Executor{Ledger: cfg.Ledger, Resolve: resolver.Resolve, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata, Admission: governed.NewBoundedAdmission(),
		AuthorizeInvocation: auth.AuthorizeModelInvocation, BaseTransport: cfg.transport,
		Authorize: func(ctx context.Context, in aicapability.TextInputIdentity) error {
			if in.Operation != aicapability.OperationCommerceGoalDecision || !in.Profile.CountedCommerceAction() || in.Profile.BillingMode != aicapability.ModelUsageOnly {
				return review.ErrForbidden
			}
			return auth.authorize(ctx, in.OrganizationID, in.ActorID, in.MemberID)
		}}
	a.commerceGoalRuntime = &commerceGoalRuntime{routes: routes, executor: executor, usage: points}
	// The same Chat command owner admits, stores, executes and reads receipts.
	// No legacy plan or proposal execution port is installed.
	a.service = &aiworkbench.Service{Store: a.store, Plan: commerceGoalPlanningPort{app: a}}
	return nil
}

func commerceMessage(input aiworkbench.MessageInput) bool {
	return input.PlainReply == aiworkbench.PlainReplyVersion && input.ValidSelection() &&
		(aiworkbench.ValidCommerceDigest(input.CommerceGoalApproval) || aiworkbench.ValidCommerceDigest(input.CommerceGoalRouteRevision))
}

// The retained full runtime must be the exact original planner and execution
// owner. A test-injected dynamic model or an unrelated consumer cannot opt in.
func (a *aiWorkbenchApplication) fullCommerceRouteOwner() *routeconfig.SharedModelService {
	if a == nil || !a.retainedFullCommerce || a.conversationOnly || a.agent == nil || a.plan == nil || a.plan.text == nil || a.plan.routes == nil ||
		a.service == nil || a.store == nil || a.service.Store != a.store || a.service.Plan != a.plan ||
		a.plan.workbench != a || a.plan.agent != a.agent || a.agent.points == nil || a.agent.config.ChannelCredentials == nil ||
		a.plan.text.Ledger != a.agent.config.Ledger || a.plan.text.Admission != a.agent.textAdmission || a.plan.text.ResolveCommerceMetadata == nil {
		return nil
	}
	execution, ok := a.service.Execute.(workbenchExecution)
	if !ok || execution.workbench != a || execution.agent != a.agent {
		return nil
	}
	return a.commerceRouteOwner()
}

func (a *aiWorkbenchApplication) configuredCommerceRouteOwner(org string) *routeconfig.SharedModelService {
	if !a.configuredCommerceChat(org) {
		return nil
	}
	if a.retainedFullCommerce {
		return a.fullCommerceRouteOwner()
	}
	return a.commerceGoalRuntime.routes
}

func (a *aiWorkbenchApplication) configuredCommerceChat(org string) bool {
	if a != nil && a.retainedFullCommerce {
		return a.dynamicCommerceChat(org) && a.fullCommerceRouteOwner() != nil
	}
	if a == nil || a.commerceGoalRuntime == nil || !a.dynamicCommerceChat(org) || a.service == nil || a.service.Execute != nil {
		return false
	}
	owner, ok := a.service.Plan.(commerceGoalPlanningPort)
	return ok && owner.app == a
}

// A missing/unreadable current purpose is not evidence of a legacy route.
// Call only after the existing Chat/tenant authorization.
func (a *aiWorkbenchApplication) retainedCommerceSelection(ctx context.Context, org string) (bool, error) {
	if a == nil || !a.retainedFullCommerce || !a.admittedOrganization(org) {
		return false, nil
	}
	routes := a.fullCommerceRouteOwner()
	if routes == nil {
		return false, aiworkbench.ErrUnavailable
	}
	return routes.CommerceDecisionSelection(ctx, org)
}

func (a *aiWorkbenchApplication) retainedCommerceBlocksLegacy(ctx context.Context, org string) bool {
	selected, err := a.retainedCommerceSelection(ctx, org)
	return selected || err != nil
}

// The current-message direct route is only admitted on the actual native
// enterprise-owned configuration. Fixed platform/legacy permissions are not
// inferred from the presence of a quote.
func configuredCommerceProfile(p CommerceGoalProfile) bool {
	return p.Qualified() && p.TextOnly && p.Model.CountedCommerceAction() && p.Model.BillingMode == aicapability.ModelUsageOnly
}

func dynamicCommerceCommand(c aiworkbench.PlanningCommand) bool {
	p, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
	return ok && configuredCommerceProfile(p) && c.PlainReplyCommand() &&
		(aiworkbench.ValidCommerceDigest(c.WorkScope.CommerceGoalApproval) || aiworkbench.ValidCommerceDigest(c.WorkScope.CommerceGoalRouteRevision))
}

// Only the explicit commerce profile may enter this planning port. Other
// legacy message kinds, confirmations, and Agent routes stay unavailable.
type commerceGoalPlanningPort struct{ app *aiWorkbenchApplication }

func (p commerceGoalPlanningPort) AuthorizeReceipt(ctx context.Context, scope aiworkbench.Scope) error {
	i, err := p.app.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
	if err != nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return review.ErrForbidden
	}
	return nil
}

func (p commerceGoalPlanningPort) Admission(ctx context.Context, scope aiworkbench.Scope, id string, in aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	a := p.app
	if !commerceMessage(in) || !a.dynamicCommerceChat(scope.OrganizationID) {
		return nil, aiworkbench.ErrUnavailable
	}
	fresh, conversation, member, err := a.checkPlainReplyConversation(ctx, scope, id)
	if err != nil || conversation.BusinessScope == nil {
		return nil, aiworkbench.ErrNotFound
	}
	fresh, err = a.scopeIdentity(fresh, scope, authz.PermissionWorkbenchChatRead)
	if err != nil {
		return nil, err
	}
	f, err := a.scopes.reader.Freeze(fresh, scope, id, member, *conversation.BusinessScope)
	if err != nil {
		return nil, err
	}
	prepare, selected, err := a.admitCommerceGoal(fresh, scope, conversation, member, f, in)
	if !selected && err == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	return prepare, err
}

func (p commerceGoalPlanningPort) Decide(ctx context.Context, command aiworkbench.PlanningCommand, history []aiworkbench.Message) (aiworkbench.PlanTerminal, error) {
	if !dynamicCommerceCommand(command) {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	profile, _ := aiworkbench.DecodeCommerceGoalProfile(command.ModelProfile)
	return p.app.replyCommerceGoal(ctx, command, history, profile)
}

func (commerceGoalPlanningPort) FailureState(_ context.Context, c aiworkbench.PlanningCommand, err error) aiworkbench.PlanningState {
	if !dynamicCommerceCommand(c) {
		return aiworkbench.PlanningUnknown
	}
	return commerceGoalPlanningFailure(err)
}

func commerceGoalPlanningFailure(callErr error) aiworkbench.PlanningState {
	if errors.Is(callErr, agent.ErrModelInvalidOutput) && !errors.Is(callErr, governed.ErrOutcomeUnknown) {
		return aiworkbench.PlanningInvalidOutput
	}
	if errors.Is(callErr, governed.ErrNotDispatched) && !errors.Is(callErr, governed.ErrOutcomeUnknown) {
		return aiworkbench.PlanningFailedBeforeDispatch
	}
	return aiworkbench.PlanningUnknown
}
