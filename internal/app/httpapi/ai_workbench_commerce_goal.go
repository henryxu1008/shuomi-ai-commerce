package httpapi

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/commercegoal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/commercetoolauth"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"go.opentelemetry.io/otel"
)

type CommerceGoalProfile = aiworkbench.CommerceGoalProfile

// Resolve is a read-only admission for this purpose and the entire bounded run,
// not the existing one-call plain transcript allocation. Bind must return the
// governed model for that exact grant. No network model is installed by default.
type CommerceGoalModels struct {
	// Only NewGovernedCommerceGoalModels constructs the transferable, metered route.
	governed   bool
	dynamic    bool
	disclosure CommerceGoalDisclosure
	readUsage  CommerceGoalUsageReader
	Resolve    func(context.Context, agent.ExecutionIdentity, string) (CommerceGoalProfile, bool, error)
	Bind       func(context.Context, CommerceGoalProfile, []aicapability.PlainReplyTurn) (agent.GovernedModel, error)
}
type commerceGoalApplication struct {
	models  CommerceGoalModels
	gateway *goalread.Gateway
	store   *runstore.Store
}

// A server-approved source restriction narrows discovery only. It cannot
// replace access to a project or change the conversation's business scope.
func goalProject(f *aiworkbench.FrozenScope, p CommerceGoalProfile) (string, bool) {
	if f == nil || !f.Scope.Valid() {
		return "", false
	}
	if f.Scope.ProjectID != "" {
		if p.ProjectID != "" && p.ProjectID != f.Scope.ProjectID {
			return "", false
		}
		return f.Scope.ProjectID, true
	}
	return p.ProjectID, true
}

type commerceGoalView struct {
	Text                   string         `json:"text"`
	Markdown               bool           `json:"markdown,omitempty"`
	OwnPreparation         *ownIntakeView `json:"ownPreparation,omitempty"`
	DraftSourceMessageID   string         `json:"draftSourceMessageId,omitempty"`
	currentListingEvidence bool
}

func (a *aiWorkbenchApplication) attachCommerceGoals(models *CommerceGoalModels, projects researchProjects, researchOwner *research.Service, inspector analysis.Inspector, store *runstore.Store) error {
	if a == nil || a.store == nil || models == nil || !a.canAttachCommerceGoal(models.dynamic) || models.Resolve == nil || models.Bind == nil || projects.service == nil || projects.auth == nil || researchOwner == nil || store == nil || a.commerceGoals != nil {
		return agent.ErrUnavailable
	}
	// Tool permissions remain independently checked by the Commerce Tool registry;
	// a fresh chat principal alone is never a grant to a research project or datum.
	fresh, err := commercetoolauth.NewFreshWorkbenchPrincipalResolver(commercetoolauth.FreshOrganizationResolverFunc(func(ctx context.Context, req commercetoolauth.OrganizationRequest) (authidentity.AuthenticatedIdentity, error) {
		identity, e := a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatRead)
		if e != nil || identity.EffectiveMemberID != req.Identity.EffectiveMemberID {
			return authidentity.AuthenticatedIdentity{}, agent.ErrConflict
		}
		return identity, nil
	}), time.Now)
	if err != nil {
		return err
	}
	authorizer := a.authorizer
	if a.commerceGoalRuntime == nil && a.agent != nil {
		authorizer = a.agent.authorizer
	}
	permissions, err := commercetoolauth.NewCasbinAuthorizer(authorizer)
	if err != nil {
		return err
	}
	scopedReader, err := commerceGoalResearchReader(researchOwner, projects)
	if err != nil {
		return err
	}
	savedQueries, _ := researchOwner.Sources.(goalread.SavedQueryReader)
	gateway, err := goalread.New(projects.service, scopedReader, inspector, commercegoal.Definition(), commercetool.InvocationDependencies{PrincipalResolver: fresh, Authorizer: permissions, Recorder: store, Tracer: otel.Tracer("commerce-chat"), Now: time.Now, AuditTimeout: 2 * time.Second}, savedQueries)
	if err != nil {
		return err
	}
	a.commerceGoals = &commerceGoalApplication{models: *models, gateway: gateway, store: store}
	if models.governed && models.dynamic {
		routes := a.fullCommerceRouteOwner()
		if a.commerceGoalRuntime != nil {
			routes = a.commerceGoalRuntime.routes
		}
		if routes != nil {
			if catalog, ok := routes.Catalog.(*qualified.SharedCatalog); ok && catalog != nil && catalog.Platform != nil {
				catalog.Platform.ConfirmChatReply = a.confirmChatReply
			}
		}
	}
	return nil
}

// Only the existing message run owner can distinguish the final text from
// a tool decision on this shared route. Never return any message contents.
func (a *aiWorkbenchApplication) confirmChatReply(ctx context.Context, f aicapability.InvocationRecord) (bool, error) {
	if !a.configuredCommerceChat(f.TenantID) || !f.ValidCommerceGoalBinding() || f.BillingMode != aicapability.ModelUsageOnly || f.PromptKey != aicapability.CommerceDecisionSchemaV2 || f.Outcome != aicapability.InvocationSucceeded || !f.UsageKnown {
		return false, nil
	}
	scope := agent.Scope{OrganizationID: f.TenantID, ActorID: f.UserID}
	var found bool
	var run agent.Record
	err := a.commerceGoals.store.VisitMessageGoalRuns(ctx, scope, f.MemberID, []string{f.AgentRunID}, func(r agent.Record) {
		found, run = true, r
	})
	// This bounded reader skips missing, mismatched or unreadable records.
	// An unknown result must not be treated as permission for a paid retry.
	if err != nil || !found {
		return false, aiworkbench.ErrUnavailable
	}
	if !commercegoal.FinalChatReply(run, f) {
		return false, nil
	}
	err = a.verifyDeliveredReply(ctx, run, f)
	return err == nil, err
}

// A finished agent can still fail before Chat commits the assistant message.
// Read the original pair after closing the run cursor. Do not expose either text.
func (a *aiWorkbenchApplication) verifyDeliveredReply(ctx context.Context, run agent.Record, f aicapability.InvocationRecord) error {
	b := run.State.Request.Binding
	scope := aiworkbench.Scope{OrganizationID: f.TenantID, ActorID: f.UserID}
	c, user, delivered, err := a.store.VerifiedPlainReply(ctx, scope, b.MessageGoal.ConversationID, b.ContextID, f.MemberID)
	if err != nil || c.Scope != scope || c.MemberID != f.MemberID || c.State != aiworkbench.PlanningComplete || c.WorkScope.PlainReply != aiworkbench.PlainReplyVersion {
		return aiworkbench.ErrUnavailable
	}
	p, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
	id := agent.ExecutionIdentity{OrganizationID: f.TenantID, ActorID: f.UserID, MemberID: f.MemberID}
	if !ok || !configuredCommerceProfile(p) || !p.MatchesMessageRoute(c.WorkScope, id, c.ConversationID) ||
		p.Revision != f.ConfigurationVersion || p.Model.ClientName != f.RoutingKey || p.Model.ModelID != f.ModelID ||
		p.Model.CredentialVersion != f.CredentialReference || p.Model.OutputSchemaVersion != f.PromptKey || p.Model.PromptVersion != f.PromptVersion {
		return aiworkbench.ErrUnavailable
	}
	project, ok := goalProject(c.FrozenScope, p)
	history := []aiworkbench.Message{{ID: c.UserMessageID, Author: aiworkbench.AuthorUser, Content: user}}
	if c.WorkScope.HistoryStartSequence != c.SourceSequence {
		prefix, original, err := a.store.HistoryForCommand(ctx, scope, c.IdempotencyKey)
		if err != nil || len(prefix) < 3 || original.TerminalDigest != c.TerminalDigest ||
			original.UserMessageID != c.UserMessageID || original.MemberID != f.MemberID ||
			original.InputHash != c.InputHash || prefix[len(prefix)-1].Content != user ||
			!p.AllowsOrdinaryHistory(c.WorkScope, id, c.ConversationID) {
			return aiworkbench.ErrUnavailable
		}
		history = prefix
	}
	if !ok || project != b.MessageGoal.ProjectID || run.State.Request != commercegoal.Request(c.UserMessageID, b, user, p.Limits, p.Model) ||
		c.InputHash != p.InputDigest(*c.FrozenScope, c.PlannerInvocationID, history) {
		return aiworkbench.ErrUnavailable
	}
	result, ok := goalresult.FromRecord(run)
	if !ok {
		return aiworkbench.ErrUnavailable
	}
	terminal, err := commercePlainTerminal(p, run, result)
	if delivered.DirectReplyBinding != "" && goalresult.SettledInlineReply(run) {
		terminal.DirectReplyBinding = c.DirectReplyBinding()
	}
	if err != nil || terminal != delivered {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

// Only change error classification in the goal view. All authority, stores,
// assessment settings, and other endpoints remain with their original owners.
func commerceGoalResearchReader(owner *research.Service, projects researchProjects) (*research.Service, error) {
	if owner == nil || projects.service == nil || projects.auth == nil {
		return nil, research.ErrUnavailable
	}
	original, ok := owner.Projects.(researchProjects)
	if !ok || original != projects {
		return nil, research.ErrUnavailable // never substitute a different/fewer access checks
	}
	scoped := *owner
	projects.classifyDetailErrors = true
	scoped.Projects = projects
	return &scoped, nil
}

// Dynamic business-task selection is distinct from the old single-tenant
// plain reply pilot. Both continue through the same original Chat command.
func (a *aiWorkbenchApplication) dynamicCommerceChat(org string) bool {
	return a != nil && a.commerceGoals != nil && a.commerceGoals.models.dynamic &&
		a.admittedOrganization(org) && a.canAttachCommerceGoal(true)
}

func (a *aiWorkbenchApplication) admitCommerceGoal(ctx context.Context, scope aiworkbench.Scope, c aiworkbench.Conversation, member string, f aiworkbench.FrozenScope, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, bool, error) {
	text := input.Content
	approval := input.CommerceGoalApproval
	configured := input.CommerceGoalRouteRevision
	if a.retainedFullCommerce && configured == "" && a.retainedCommerceBlocksLegacy(ctx, scope.OrganizationID) {
		return nil, true, aiworkbench.ErrProposalStale
	}
	if configured != "" && !a.configuredCommerceChat(scope.OrganizationID) {
		return nil, true, aiworkbench.ErrProposalStale
	}
	if a.commerceGoals == nil || a.commerceGoals.models.governed && approval == "" && configured == "" {
		if approval != "" || configured != "" {
			return nil, true, aiworkbench.ErrProposalStale
		}
		return nil, false, nil
	}
	identity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}
	profile, selected, err := a.commerceGoals.models.Resolve(ctx, identity, c.ID)
	if err != nil || !selected {
		if approval != "" || configured != "" {
			return nil, true, aiworkbench.ErrProposalStale
		}
		return nil, selected, err
	}
	if !a.goalExecutionAllowed(ctx, scope, member) {
		return nil, true, errPlainReplyUnavailable
	}
	if !agent.ValidMessageGoalText(text) {
		return nil, true, aiworkbench.ErrInvalid
	}
	if !profile.Valid() || profile.Qualified() != a.commerceGoals.models.governed {
		return nil, true, agent.ErrUnavailable
	}
	if configured != "" && !configuredCommerceProfile(profile) || !profile.MatchesMessageRoute(input.WorkScope(), identity, c.ID) {
		return nil, true, aiworkbench.ErrProposalStale
	}
	if _, ok := goalProject(&f, profile); !ok {
		return nil, true, aiworkbench.ErrInvalid
	}
	raw, err := profile.Encode()
	if err != nil {
		return nil, true, err
	}
	deadline := time.Now().Add(profile.Limits.Runtime)
	return func(h []aiworkbench.Message, inv string) (aiworkbench.PreparedPlan, error) {
		_, current, e := plainPrompt(h)
		if e != nil || current != text || h[len(h)-1].ConversationID != c.ID {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		return aiworkbench.PreparedPlan{HistoryStartSequence: h[0].Sequence, FrozenScope: &f, MemberID: member, InputHash: profile.InputDigest(f, inv, h), ModelProfile: raw, Deadline: deadline}, nil
	}, true, nil
}

// Starting a governed run is a LocalAgentWrite even when its model decides to
// answer without tools. Never require that permission of unselected plain Chat.
func (a *aiWorkbenchApplication) goalExecutionAllowed(ctx context.Context, scope aiworkbench.Scope, member string) bool {
	if a == nil {
		return false
	}
	id, err := a.freshGoalIdentity(ctx)
	return err == nil && id.UserID == scope.ActorID && id.EffectiveOrganizationID == scope.OrganizationID && id.EffectiveMemberID == member
}

type goalAuthority struct {
	app     *aiWorkbenchApplication
	binding agent.Binding
	command aiworkbench.PlanningCommand
	profile CommerceGoalProfile
}

func (g goalAuthority) Authorize(ctx context.Context, b agent.Binding) (agent.Scope, error) {
	c := g.command
	a := g.app
	if b != g.binding || c.FrozenScope == nil || ctx.Err() != nil || !time.Now().Before(c.Deadline) {
		return agent.Scope{}, agent.ErrUnavailable
	}
	fresh, conv, member, err := a.checkPlainReplyConversation(ctx, c.Scope, c.ConversationID)
	if err != nil || member != c.MemberID || conv.BusinessScope == nil || *conv.BusinessScope != c.FrozenScope.Scope || a.scopes.reader.Check(fresh, *c.FrozenScope, member, true) != nil {
		return agent.Scope{}, agent.ErrUnavailable
	}
	fresh, err = a.scopeIdentity(fresh, c.Scope, authz.PermissionWorkbenchChatRead)
	if err != nil {
		return agent.Scope{}, err
	}
	profile, ok, err := a.commerceGoals.models.Resolve(fresh, agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: member}, c.ConversationID)
	if err != nil || !ok || profile != g.profile || !a.goalExecutionAllowed(fresh, c.Scope, member) {
		return agent.Scope{}, agent.ErrUnavailable
	}
	return agent.Scope{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID}, nil
}

// Tool access additionally binds a freshly resolved principal for the specific
// evidence owner. Running a governed turn alone never grants project read.
type goalToolAccess struct {
	app            *aiWorkbenchApplication
	authority      goalAuthority
	localDiscovery bool
}

func (p goalToolAccess) toolCtx(ctx context.Context, b agent.Binding) (context.Context, error) {
	if _, err := p.authority.Authorize(ctx, b); err != nil {
		return nil, err
	}
	id, e := p.app.freshGoalIdentity(ctx)
	if e != nil || id.EffectiveMemberID != b.MessageGoal.MemberID {
		return nil, agent.ErrUnavailable
	}
	return goalPrincipal(ctx, id)
}
func goalPrincipal(ctx context.Context, id authidentity.AuthenticatedIdentity) (context.Context, error) {
	cap, ok := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	if !ok {
		return nil, agent.ErrUnavailable
	}
	return commercetoolauth.WithOrganizationRequest(authidentity.WithAuthenticatedIdentity(ctx, id), commercetoolauth.OrganizationRequest{Identity: id, BearerToken: cap.bearerToken, RequestedOrganizationID: id.TenantID}), nil
}
func (p goalToolAccess) BoundDefinitions() []commercetool.Definition {
	return p.app.commerceGoals.gateway.BoundDefinitions()
}
func (p goalToolAccess) Invoke(ctx context.Context, t commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	fresh, e := p.toolCtx(ctx, b)
	if e != nil {
		return commercetool.Result{}, e
	}
	if p.localDiscovery {
		return p.app.commerceGoals.gateway.InvokeLocalDiscovery(fresh, t, m, b)
	}
	return p.app.commerceGoals.gateway.Invoke(fresh, t, m, b)
}
func (p goalToolAccess) InvokeObserved(ctx context.Context, t commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding, o agent.Observation, in agent.ObservationInput) (commercetool.Result, error) {
	fresh, e := p.toolCtx(ctx, b)
	if e != nil {
		return commercetool.Result{}, e
	}
	return p.app.commerceGoals.gateway.InvokeObserved(fresh, t, m, b, o, in)
}
func hasGoalReads(h []agent.Observation) bool {
	for _, o := range h {
		if o.Tool != (commercetool.ToolRef{}) {
			return true
		}
	}
	return false
}
func (p goalToolAccess) revalidate(ctx context.Context, b agent.Binding, h []agent.Observation) error {
	if !p.app.commerceGoals.models.governed && !hasGoalReads(h) {
		_, err := p.authority.Authorize(ctx, b)
		return err
	}
	fresh, e := p.toolCtx(ctx, b)
	if e != nil {
		return e
	}
	if hasGoalReads(h) {
		if err := p.app.commerceGoals.gateway.Revalidate(fresh, b, h); err != nil {
			return err
		}
	}
	if models := p.app.commerceGoals.models; models.governed {
		if models.disclosure == nil {
			return agent.ErrUnavailable
		}
		id := agent.ExecutionIdentity{OrganizationID: p.authority.command.Scope.OrganizationID, ActorID: p.authority.command.Scope.ActorID, MemberID: p.authority.command.MemberID}
		return models.disclosure.AuthorizeCommerceGoalDisclosure(fresh, id, p.authority.profile, b, h)
	}
	return nil
}

func (a *aiWorkbenchApplication) replyCommerceGoal(ctx context.Context, c aiworkbench.PlanningCommand, h []aiworkbench.Message, profile CommerceGoalProfile) (aiworkbench.PlanTerminal, error) {
	refusal := aiworkbench.PlanTerminal{}
	if a.commerceGoals == nil || a.commerceGoals.models.governed != profile.Qualified() || !profile.MatchesMessageRoute(c.WorkScope, agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: c.MemberID}, c.ConversationID) || c.WorkScope.CommerceGoalRouteRevision != "" && (!a.configuredCommerceChat(c.Scope.OrganizationID) || !configuredCommerceProfile(profile)) || !(a.plainReplyEnabled(c.Scope.OrganizationID) || a.dynamicCommerceChat(c.Scope.OrganizationID)) || !c.PlainReplyCommand() || c.State != aiworkbench.PlanningReadyToDispatch || c.WorkScope.PlainReply != aiworkbench.PlainReplyVersion || len(h) == 0 || c.FrozenScope == nil || c.InputHash != profile.InputDigest(*c.FrozenScope, c.PlannerInvocationID, h) || c.WorkScope.HistoryStartSequence != h[0].Sequence {
		return refusal, governed.ErrNotDispatched
	}
	last := h[len(h)-1]
	prior, prompt, e := plainPrompt(h)
	if e != nil || last.ID != c.UserMessageID || last.Sequence != c.SourceSequence || last.ConversationID != c.ConversationID || !agent.ValidMessageGoalText(prompt) {
		return refusal, governed.ErrNotDispatched
	}
	project, ok := goalProject(c.FrozenScope, profile)
	if !ok {
		return refusal, governed.ErrNotDispatched
	}
	b, e := agent.NewMessageGoalBinding(c.ConversationID, last.ID, c.MemberID, project)
	if e != nil {
		return refusal, governed.ErrNotDispatched
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	auth := goalAuthority{a, b, c, profile}
	if _, e = auth.Authorize(ctx, b); e != nil {
		return refusal, governed.ErrNotDispatched
	}
	models := a.commerceGoals.models
	if profile.Qualified() && len(prior) > 0 && (!models.dynamic || c.DirectReplyBinding() == "") {
		return refusal, governed.ErrNotDispatched
	}
	localDiscovery := a.configuredCommerceChat(c.Scope.OrganizationID) && configuredCommerceProfile(profile) && c.WorkScope.CommerceGoalRouteRevision != ""
	gateway := goalToolAccess{app: a, authority: auth, localDiscovery: localDiscovery}
	request := commercegoal.Request(last.ID, b, prompt, profile.Limits, profile.Model)
	run, attempted, e := commercegoal.Start(ctx, request, commercegoal.Dependencies{
		BindModel: func(ctx context.Context) (agent.GovernedModel, error) { return models.Bind(ctx, profile, prior) },
		Gateway:   gateway, Revalidate: gateway.revalidate, Authorizer: auth, Store: a.commerceGoals.store,
		AuthorizePreparation: func(ctx context.Context) bool {
			return a.nativeOwnIntake != nil && !c.FrozenScope.Scope.TrialQuoteOnly && c.FrozenScope.Scope.Kind == "general" && a.canConfirmNativeOwn(ctx, c.Scope, c.MemberID)
		},
		LocalSamples: localDiscovery,
	})
	if e != nil && !attempted {
		return refusal, governed.ErrNotDispatched
	}
	if e != nil || run.State.Scope != (agent.Scope{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID}) || run.State.Request != request {
		return refusal, governed.ErrOutcomeUnknown
	}
	// This message contains no source facts or guessed charges: the original
	// Invocation/Resource owners project prior settled calls, if any. Handle
	// a qualified first-round quote refusal before generic no-dispatch below.
	if profile.TextOnly && run.State.StopReason == agent.StopMessageGoalLocalOnly {
		// Commit only a reference to the local result, never its content into
		// ordinary message history. Before committing, recheck the precise
		// local-only disposition and the original audited discovery.
		if _, ok := localGoalDiscovery(profile, run); !ok {
			return refusal, governed.ErrOutcomeUnknown
		}
		if gateway.revalidate(ctx, b, run.State.History) == agent.ErrMessageGoalLocalOnly {
			return aiworkbench.PlanTerminal{AssistantText: aiworkbench.CommerceGoalContent, CommerceGoalRef: true, Mode: aiworkbench.PlanClarify}, nil
		}
		return aiworkbench.PlanTerminal{AssistantText: "本轮未继续发送资料，当前无法核对本地调研结果。", Mode: aiworkbench.PlanClarify}, nil
	}
	if profile.TextOnly && run.State.Phase == agent.Stopped && run.State.StopReason == agent.StopUnauthorized && run.State.PendingInvocationID == "" && hasGoalReads(run.State.History) {
		// Other authorization stops do not prove a successful local read.
		// Keep the reply generic rather than promoting a previous observation.
		return aiworkbench.PlanTerminal{AssistantText: "本次未继续分析，当前无法核对本地资料。可在市场调研中查看你有权访问的资料。", Mode: aiworkbench.PlanClarify}, nil
	}
	if profile.Qualified() && commerceTaskLimited(run.State) {
		if profile.Model.UsesRemoteCommerceCount() {
			u, e := models.readUsage.ReadCommerceGoalUsage(ctx, c.Scope.OrganizationID, c.Scope.ActorID, c.MemberID, run.State.RunID)
			if e != nil || u.CountWithoutGenerationRounds > 0 {
				msg := "任务额度不足，未能完成本轮生成。输入计数状态以原用量记录为准，不会重复发送。"
				if e == nil {
					msg = "已发送输入计数请求，任务额度不足，未进行本轮模型生成。此前的生成仍按实际用量记录。"
				}
				return aiworkbench.PlanTerminal{AssistantText: msg, Mode: aiworkbench.PlanClarify}, nil
			}
		}
		return aiworkbench.PlanTerminal{AssistantText: commerceLimitMessage(run.State), Mode: aiworkbench.PlanClarify}, nil
	}
	// A confirmed terminal stop with no dispatch record and no observed work
	// is different from an uncertain claim, a lost ACK, or any observed call.
	if run.State.Phase == agent.Stopped && run.State.PendingInvocationID == "" && len(run.State.History) == 0 && run.State.Usage == (agent.Usage{}) {
		switch run.State.StopReason {
		case agent.StopUnauthorized, agent.StopSteps, agent.StopModelCalls, agent.StopTokens, agent.StopCost:
			return refusal, governed.ErrNotDispatched
		}
	}
	if profile.Qualified() && run.State.Phase == agent.Stopped && run.State.StopReason == agent.StopTaskUsageExceeded && run.State.PendingInvocationID == "" {
		return aiworkbench.PlanTerminal{AssistantText: "模型报告的实际用量超出本轮上限，任务已停止，没有执行本轮建议。", Mode: aiworkbench.PlanClarify}, nil
	}
	if profile.Qualified() && run.State.Phase == agent.Stopped && run.State.StopReason == agent.StopInvalidOutput && run.State.PendingInvocationID == "" && len(run.State.History) > 0 {
		last := run.State.History[len(run.State.History)-1]
		if last.InvocationID != "" && !last.NotDispatched && last.ObservedUsage != nil && last.ObservedUsage.Known {
			return refusal, agent.ErrModelInvalidOutput
		}
	}
	question, asks := commerceGoalQuestion(profile, run.State)
	result, valid := goalresult.FromRecord(run)
	if !valid && !asks {
		return refusal, governed.ErrOutcomeUnknown
	}
	if e := gateway.revalidate(ctx, b, run.State.History); e != nil {
		return refusal, governed.ErrOutcomeUnknown
	}
	if result.Preparation != nil {
		if _, ok := commercegoal.OwnPreparation(profile, run); !ok || a.nativeOwnIntake == nil || !a.canConfirmNativeOwn(ctx, c.Scope, c.MemberID) {
			return refusal, governed.ErrOutcomeUnknown
		}
		return aiworkbench.PlanTerminal{AssistantText: aiworkbench.CommerceGoalContent, CommerceGoalRef: true, Mode: aiworkbench.PlanClarify}, nil
	}
	if hasGoalReads(run.State.History) {
		return aiworkbench.PlanTerminal{AssistantText: aiworkbench.CommerceGoalContent, CommerceGoalRef: true, Mode: aiworkbench.PlanClarify}, nil
	}
	if asks {
		return aiworkbench.PlanTerminal{AssistantText: question, Mode: aiworkbench.PlanClarify}, nil
	}
	terminal, err := commercePlainTerminal(profile, run, result)
	if err == nil && models.dynamic && !terminal.CommerceGoalRef && goalresult.SettledInlineReply(run) {
		terminal.DirectReplyBinding = c.DirectReplyBinding()
	}
	return terminal, err
}

func commercePlainTerminal(profile CommerceGoalProfile, run agent.Record, result goalresult.Result) (aiworkbench.PlanTerminal, error) {
	var refusal aiworkbench.PlanTerminal
	if strings.ContainsRune(result.Text, 0) || result.ListingSuggested && result.RevisionHint != "" || result.RevisionHint != "" && !slices.Contains(aiworkbench.PlainRevisionHints(), result.RevisionHint) {
		return refusal, governed.ErrOutcomeUnknown
	}
	if len(result.Text) > goalresult.InlineReplyBytes {
		if _, ok := goalresult.LongPlainText(run); !ok || !profile.Model.LongCommerceReplies() {
			return refusal, governed.ErrOutcomeUnknown
		}
		return aiworkbench.PlanTerminal{AssistantText: aiworkbench.CommerceLongReplyContent, CommerceGoalRef: true, Mode: aiworkbench.PlanClarify}, nil
	}
	return aiworkbench.PlanTerminal{AssistantText: result.Text, Mode: aiworkbench.PlanClarify, ListingSuggested: result.ListingSuggested, RevisionHint: result.RevisionHint}, nil
}

// A valid, metered interruption asks the user a question. Reading it never
// resumes the run. Once a tool was read, its wording is source-dependent too.
func commerceGoalQuestion(p CommerceGoalProfile, s agent.State) (string, bool) {
	if !p.Qualified() || s.Phase != agent.Interrupted || s.PendingInvocationID != "" || s.StopReason != "" || len(s.Unresolved) != 1 || len(s.Unresolved[0]) > 512 || !agent.ValidMessageGoalText(s.Unresolved[0]) || len(s.History) == 0 {
		return "", false
	}
	o := s.History[len(s.History)-1]
	if o.Step < 1 || o.InvocationID != agent.StepCallID(s.RunID, o.Step) || o.CallID != o.InvocationID || o.NotDispatched || o.ObservedUsage == nil || !o.ObservedUsage.Known {
		return "", false
	}
	return s.Unresolved[0], true
}

func (a *aiWorkbenchApplication) projectCommerceGoal(ctx context.Context, scope aiworkbench.Scope, chat, member string, m *projectedWorkbenchMessage) {
	longReply := m.Content == aiworkbench.CommerceLongReplyContent
	var c aiworkbench.PlanningCommand
	var originalText string
	var ok bool
	if longReply {
		c, originalText, ok = a.store.CommerceLongReplyOrigin(ctx, scope, chat, m.ID, member)
	} else {
		c, originalText, ok = a.store.CommerceGoalOrigin(ctx, scope, chat, m.ID, member)
	}
	if !ok {
		return
	}
	m.Kind = aiworkbench.CommerceGoalMessageKind
	m.OrdinaryReply = false
	if a.commerceGoals == nil {
		return
	}
	fresh, conv, current, e := a.checkGeneralConversation(ctx, scope, chat, authz.PermissionWorkbenchChatRead, true)
	if e != nil || current != member || c.FrozenScope == nil || conv.BusinessScope == nil || c.FrozenScope.Scope != *conv.BusinessScope || a.scopes.reader.Check(fresh, *c.FrozenScope, member, false) != nil {
		return
	}
	id, ok := authidentity.AuthenticatedIdentityFromContext(fresh)
	if !ok {
		return
	}
	fresh, e = goalPrincipal(fresh, id)
	if e != nil {
		return
	}
	profile, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
	if !ok {
		return
	}
	project, ok := goalProject(c.FrozenScope, profile)
	if !ok {
		return
	}
	b, e := agent.NewMessageGoalBinding(chat, c.UserMessageID, member, project)
	if e != nil {
		return
	}
	owner := agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	run, found, e := a.commerceGoals.store.Lookup(fresh, owner, b, c.UserMessageID)
	expected := commercegoal.Request(c.UserMessageID, b, originalText, profile.Limits, profile.Model)
	if e != nil || !found || run.State.Scope != owner || run.State.Request != expected {
		return
	}
	if longReply {
		if text, ok := goalresult.LongPlainText(run); ok && profile.Model.LongCommerceReplies() {
			m.CommerceGoal = &commerceGoalView{Text: text, Markdown: true}
			m.OrdinaryReply = true
		}
		return
	}
	if draft, ok := commercegoal.OwnPreparation(profile, run); ok {
		if a.nativeOwnIntake == nil || conv.Archived || c.FrozenScope.Scope.TrialQuoteOnly {
			return
		}
		view, err := a.nativeOwnView(fresh, c, run.State.RunID, draft)
		if err == nil {
			m.CommerceGoal = &commerceGoalView{Text: "\u81ea\u6709\u5546\u54c1\u8d44\u6599", OwnPreparation: &view}
			if view.State == "saved" {
				a.offerProtectedListing(fresh, scope, chat, member, c.UserMessageID, m.CommerceGoal)
			}
		}
		return
	}
	if !hasGoalReads(run.State.History) {
		return
	}
	if run.State.StopReason == agent.StopMessageGoalLocalOnly {
		// The original committed conversation/run is the sole history owner.
		// No new tool call, model, ledger operation or listing continuation.
		if a.commerceGoals.gateway.AuthorizeReadback(fresh, b, run.State.History) == nil {
			if text, ok := localGoalDiscovery(profile, run); ok {
				m.CommerceGoal = &commerceGoalView{Text: text}
			}
		}
		return
	}
	question, asks := commerceGoalQuestion(profile, run.State)
	if _, valid := goalresult.FromRecord(run); !valid && !asks {
		return
	}
	if e = a.commerceGoals.gateway.AuthorizeReadback(fresh, b, run.State.History); e != nil {
		if errors.Is(e, goalread.ErrHistorical) {
			m.CommerceGoal = &commerceGoalView{Text: "这条回复引用的经营评估已成为历史记录，不能据此作当前判断。"}
		}
		return
	}
	if asks {
		m.CommerceGoal = &commerceGoalView{Text: question}
		return
	}
	text, e := goalresult.DisplayText(run, goalread.DescribeSource)
	if e != nil {
		return
	}
	m.CommerceGoal = a.commerceGoalListingView(fresh, scope, chat, member, c.UserMessageID, run, text)
}
