package httpapi

import (
	"context"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
)

// workbenchStoreRouter is the trusted bridge between Chat and the existing
// governed invocation and resource owners. It never receives model-selected
// identities or resource parameters.
type workbenchStoreRouter struct {
	managedStoreOrganization string
	app                      *aiWorkbenchApplication
	routes                   *governed.OrganizationRouteResolver
	executor                 *governed.Executor
	allowed                  map[string]bool
	choice                   storeRouteChoiceResolver
	choiceExecutor           *governed.Executor
	choiceOrganizations      map[string]bool
	choiceIntentOnly         bool
	invocationLedger         ProductAgentInvocationLedger
	points                   *resourceadapter.GormModelInvocationRepository
	pointAccountingDB        *gorm.DB
}

func (p *workbenchStoreRouter) managedStoreIntent(org string) bool {
	return org != "" && p.managedStoreOrganization == org
}

// The existing standalone /intent command shares the Chat policy reader.
// A concurrent dedicated sender blocks new intent only. The ordinary Chat
// planner, old receipts and other organizations retain their own paths.
func (p *workbenchStoreRouter) configureStoreRoute(cfg AIWorkbenchDependencies) error {
	a := p.app.agent
	org := cfg.PlainReplyOrganizationID
	if err := p.configureChoice(cfg, a.config.PlatformChannels, a.textAdmission); err != nil {
		return err
	}
	if !cfg.ContentTasks || cfg.ConversationOnly || !agentconfig.SameOrganizations(a.config.AllowedOrganizationIDs, cfg.AllowedOrganizationIDs) ||
		!p.app.plainReplyEnabled(org) || !a.managedChatProductOrganization(org) {
		return nil
	}
	p.managedStoreOrganization = org
	if _, dedicated := cfg.StoreRouteTextPolicies[org]; dedicated || p.choiceSelected(org) {
		delete(p.allowed, org)
		delete(p.choiceOrganizations, org)
		return nil
	}
	p.allowed[org] = true
	p.routes = p.routes.WithChatStoreIntent(org)
	p.executor.Resolve = p.routes.Resolve
	return nil
}

type gatedStoreRouteText struct {
	router    *workbenchStoreRouter
	command   aiworkbench.StoreRouteCommand
	authorize func(context.Context, aiworkbench.Scope, string, string) error
}

func (g gatedStoreRouteText) Generate(ctx context.Context, input aicapability.TextInputIdentity, quote aicapability.TextQuote, validate func(string) error) (governed.TextOutput, error) {
	if g.router == nil || g.router.executor == nil {
		return governed.TextOutput{}, governed.ErrNotDispatched
	}
	gate := func(gateCtx context.Context) error {
		authorize := g.authorize
		if authorize == nil {
			authorize = g.router.authorizeSend
		}
		if err := authorize(gateCtx, g.command.Scope, g.command.ConversationID, g.command.MemberID); err != nil {
			return err
		}
		if len(g.command.TurnInput) == 0 && g.router.app.retainedCommerceBlocksLegacy(gateCtx, g.command.Scope.OrganizationID) {
			return governed.ErrNotDispatched
		}
		if input.Operation == aicapability.OperationAIWorkbenchStoreRoute &&
			(!g.router.allowed[g.command.Scope.OrganizationID] || !textTaskBudget(g.router.app.agent.config.Limits, input.Profile).Covers(quote)) {
			return governed.ErrNotDispatched
		}
		return g.router.app.store.VerifyStoreRouteDispatch(gateCtx, g.command)
	}
	return g.router.executor.GenerateWithGates(ctx, input, quote, validate, gate, func(gateCtx context.Context) (func(), error) { return nil, gate(gateCtx) })
}

func (p *workbenchStoreRouter) Authorize(ctx context.Context, scope aiworkbench.Scope, conversation, member string) error {
	if p == nil || p.app == nil || p.app.store == nil {
		return aiworkbench.ErrUnavailable
	}
	identity, err := p.app.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID != member {
		return aiworkbench.ErrNotFound
	}
	if err = p.app.store.ConversationMember(ctx, scope, conversation, member); err != nil {
		return err
	}
	current, err := p.app.store.Get(ctx, scope, conversation)
	if err != nil || current.BusinessScope == nil || current.BusinessScope.Kind != "general" {
		return aiworkbench.ErrNotFound
	}
	return nil
}

func (p *workbenchStoreRouter) authorizeSend(ctx context.Context, scope aiworkbench.Scope, conversation, member string) error {
	if !p.managedStoreIntent(scope.OrganizationID) {
		return p.Authorize(ctx, scope, conversation, member)
	}
	if !p.allowed[scope.OrganizationID] || !p.app.plainReplyEnabled(scope.OrganizationID) {
		return aiworkbench.ErrUnavailable
	}
	fresh, row, actual, err := p.app.checkPlainReplyConversation(ctx, scope, conversation)
	if err != nil || actual != member || row.BusinessScope.TrialQuoteOnly {
		return aiworkbench.ErrNotFound
	}
	if _, err = p.app.scopeIdentity(fresh, scope, authz.PermissionWorkbenchChatRead); err != nil {
		return err
	}
	if trial, err := p.app.isContentVerificationSuccessor(fresh, scope, conversation); err != nil || trial {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func (p *workbenchStoreRouter) Admit(ctx context.Context, scope aiworkbench.Scope, conversation, member, content string) (aiworkbench.StoreRouteRequest, error) {
	if err := p.authorizeSend(ctx, scope, conversation, member); err != nil {
		return aiworkbench.StoreRouteRequest{}, err
	}
	if p.app.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
		return aiworkbench.StoreRouteRequest{}, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrProposalStale}
	}
	if p.choiceSelected(scope.OrganizationID) {
		return p.admitStoreRouteChoice(ctx, scope, member, content)
	}
	if p.routes == nil || !p.allowed[scope.OrganizationID] {
		return aiworkbench.StoreRouteRequest{}, aiworkbench.ErrUnavailable
	}
	route, err := p.routes.StoreIntentAdmission(ctx, scope.OrganizationID)
	if err != nil {
		return aiworkbench.StoreRouteRequest{}, aiworkbench.ErrUnavailable
	}
	snapshot, err := p.storeBudget(ctx, scope, member, route)
	if err != nil {
		return aiworkbench.StoreRouteRequest{}, err
	}
	profile := snapshot.Profile
	task := textTaskBudget(p.app.agent.config.Limits, profile)
	// Reject before T0. The owner-assigned invocation then freezes the same budget.
	preflight, err := einorouter.Prepare(scope, member, "preflight", content, snapshot)
	if err != nil || !task.Covers(preflight.Quote) {
		return aiworkbench.StoreRouteRequest{}, aiworkbench.ErrUnavailable
	}
	return aiworkbench.StoreRouteRequest{Content: content, MemberID: member, Prepare: func(invocation string) (aiworkbench.StoreRoutePrepared, error) {
		prepared, err := einorouter.Prepare(scope, member, invocation, content, snapshot)
		if err != nil {
			return aiworkbench.StoreRoutePrepared{}, err
		}
		wire, err := snapshot.Encode()
		if err != nil {
			return aiworkbench.StoreRoutePrepared{}, aiworkbench.ErrUnavailable
		}
		return aiworkbench.StoreRoutePrepared{InputHash: prepared.Quote.InputHash, ModelProfile: wire, ModelTimeout: profile.DeadlineBound}, nil
	}}, nil
}

func (p *workbenchStoreRouter) storeBudget(ctx context.Context, scope aiworkbench.Scope, member string, route governed.QualifiedRoute) (aicapability.TextProfileSnapshot, error) {
	profile := route.Profile
	task := textTaskBudget(p.app.agent.config.Limits, profile)
	snapshot := aicapability.TextProfileSnapshot{Profile: profile}
	if p.managedStoreIntent(scope.OrganizationID) {
		if !profile.StoreIntentContract() || !profile.SupportsBoundedTextAllocation() {
			return aicapability.TextProfileSnapshot{}, aiworkbench.ErrUnavailable
		}
		task.ModelCalls = min(task.ModelCalls, 1)
	}
	if profile.SupportsBoundedTextAllocation() {
		var points int64
		if profile.BillingMode != aicapability.ModelUsageOnly {
			var err error
			points, err = p.app.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
				OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
			})
			if err != nil {
				return aicapability.TextProfileSnapshot{}, aiworkbench.ErrUnavailable
			}
			task.CostMicros = min(task.CostMicros, route.TextPurposeSpendLimits.MaximumCostMicros)
			if limit := route.TextPurposeSpendLimits.MaximumMicropoints; limit > 0 {
				points = min(points, limit)
			}
		}
		snapshot.AllocationVersion = aicapability.MiniTextAllocationV1
		snapshot.TaskBudget = task
		snapshot.Budget = aicapability.MiniTextBudget(profile, task.Tokens, task.CostMicros, task.ModelCalls, points)
	}
	return snapshot, nil
}

func (p *workbenchStoreRouter) Decide(ctx context.Context, command aiworkbench.StoreRouteCommand) (aiworkbench.StoreRoute, error) {
	if err := p.Authorize(ctx, command.Scope, command.ConversationID, command.MemberID); err != nil {
		return aiworkbench.StoreRoute{}, err
	}
	if len(command.TurnInput) == 0 && p.app.retainedCommerceBlocksLegacy(ctx, command.Scope.OrganizationID) {
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	if profile, ok := storeRouteChoiceProfile(command); ok {
		return p.decideStoreRouteChoice(ctx, command, profile)
	}
	if p.choiceSelected(command.Scope.OrganizationID) {
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	if err != nil {
		return aiworkbench.StoreRoute{}, aiworkbench.ErrUnavailable
	}
	if snapshot.Profile.SupportsBoundedTextAllocation() {
		// An old pending command keeps its original identity for recovery.
		if snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 || snapshot.TaskBudget == (aicapability.TextTaskBudget{}) {
			return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
		}
	} else if snapshot != (aicapability.TextProfileSnapshot{Profile: snapshot.Profile}) {
		return aiworkbench.StoreRoute{}, governed.ErrNotDispatched
	}
	prepared, err := einorouter.Prepare(command.Scope, command.MemberID, command.InvocationID, command.Content, snapshot)
	if err != nil || prepared.Quote.InputHash != command.InputHash {
		return aiworkbench.StoreRoute{}, aiworkbench.ErrUnavailable
	}
	return (einorouter.Router{Text: gatedStoreRouteText{router: p, command: command}}).Decide(ctx, prepared)
}

func (p *workbenchStoreRouter) VerifySettled(ctx context.Context, command aiworkbench.StoreRouteCommand) error {
	if p == nil || p.invocationLedger == nil || p.points == nil {
		return aiworkbench.ErrUnavailable
	}
	if _, ok := storeRouteChoiceProfile(command); ok {
		fact, err := p.invocationLedger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.InvocationID)
		if err != nil || fact.Outcome != aicapability.InvocationSucceeded || fact.OutputHash == "" {
			return aiworkbench.ErrUnavailable
		}
		return p.confirmStoreRouteChoice(ctx, command, fact.OutputHash)
	}
	return verifyStoreRouteSettlement(ctx, command, p.invocationLedger.ReadModelInvocation, p.points.InspectModelInvocationReservation)
}

func (p *workbenchStoreRouter) InvocationExists(ctx context.Context, invocation string) (bool, error) {
	if p == nil || p.invocationLedger == nil {
		return false, aiworkbench.ErrUnavailable
	}
	reader, ok := p.invocationLedger.(interface {
		HasInvocationID(context.Context, string) (bool, error)
	})
	if !ok {
		return false, aiworkbench.ErrUnavailable
	}
	return reader.HasInvocationID(ctx, invocation)
}

func (p *workbenchStoreRouter) VerifyDecision(ctx context.Context, command aiworkbench.StoreRouteCommand, decision aiworkbench.StoreRoute) error {
	if p == nil || p.invocationLedger == nil || p.points == nil {
		return aiworkbench.ErrUnavailable
	}
	if _, ok := storeRouteChoiceProfile(command); ok {
		return p.verifyStoreRouteChoice(ctx, command, decision)
	}
	return verifyStoreRouteDecision(ctx, command, decision, p.invocationLedger.ReadModelInvocation, p.points.InspectModelInvocationReservation)
}

func (p *workbenchStoreRouter) FailureState(ctx context.Context, command aiworkbench.StoreRouteCommand) (aiworkbench.PlanningState, error) {
	if p == nil || p.invocationLedger == nil {
		return "", aiworkbench.ErrUnavailable
	}
	fact, err := p.invocationLedger.ReadModelInvocation(ctx, command.Scope.OrganizationID, command.InvocationID)
	if err != nil || fact.TenantID != command.Scope.OrganizationID || fact.UserID != command.Scope.ActorID || fact.MemberID != command.MemberID || fact.InvocationID != command.InvocationID || fact.InputHash != command.InputHash || fact.Operation != routingInvocationOperation(command) {
		return "", aiworkbench.ErrUnavailable
	}
	if _, ok := storeRouteChoiceProfile(command); ok {
		if !fact.IsDirectStoreRouteDecision() {
			return "", aiworkbench.ErrUnavailable
		}
		if fact.NotSent() && fact.UsageKnown && fact.ProviderRequestID == "" && fact.TotalTokens == 0 {
			return aiworkbench.PlanningFailedBeforeDispatch, nil
		}
		if fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.UsageKnown &&
			p.confirmStoreRouteChoice(ctx, command, "") == nil {
			return aiworkbench.PlanningInvalidOutput, nil
		}
		return "", aiworkbench.ErrUnavailable
	}
	if fact.BillingMode == aicapability.ModelUsageOnly {
		if fact.NotSent() {
			return aiworkbench.PlanningFailedBeforeDispatch, nil
		}
		if fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.UsageKnown && fact.ErrorCategory == aicapability.ErrorStructuredOutputInvalid {
			return aiworkbench.PlanningInvalidOutput, nil
		}
		return "", aiworkbench.ErrUnavailable
	}
	if !fact.EstimatedCostKnown {
		return "", aiworkbench.ErrUnavailable
	}
	if fact.IsChatIntentOpenAIParameterRejection() {
		if p.points == nil || p.points.ConfirmChatIntentParameterRejection(ctx, command.Scope.OrganizationID, command.InvocationID) != nil {
			return "", aiworkbench.ErrUnavailable
		}
		return aiworkbench.PlanningInvalidOutput, nil
	}
	if !fact.UsageKnown {
		return "", aiworkbench.ErrUnavailable
	}
	// A no-dispatch invocation is written before the resource owner finishes
	// releasing its reservation. The fact alone cannot establish release.
	if fact.Outcome == aicapability.InvocationFailed && fact.PromptTokens == 0 && fact.CompletionTokens == 0 && fact.TotalTokens == 0 && (fact.ErrorCode == "reservation_failed_before_dispatch" || fact.ErrorCode == "rejected_before_dispatch") {
		if p.points == nil || p.points.ConfirmModelInvocationNoDispatchRelease(ctx, command.Scope.OrganizationID, command.InvocationID) != nil {
			return "", aiworkbench.ErrUnavailable
		}
		return aiworkbench.PlanningFailedBeforeDispatch, nil
	}
	if fact.Outcome != aicapability.InvocationUsageObservedFailed || fact.ErrorCategory != aicapability.ErrorStructuredOutputInvalid || p.points == nil {
		return "", aiworkbench.ErrUnavailable
	}
	reservation, err := p.points.InspectModelInvocationReservation(ctx, command.Scope.OrganizationID, command.InvocationID)
	if err != nil || reservation.OrganizationID != command.Scope.OrganizationID || reservation.InvocationID != command.InvocationID || reservation.MemberID != command.MemberID || reservation.State != "committed" || reservation.SettledAt == nil || reservation.SettledAt.IsZero() {
		return "", aiworkbench.ErrUnavailable
	}
	return aiworkbench.PlanningInvalidOutput, nil
}
