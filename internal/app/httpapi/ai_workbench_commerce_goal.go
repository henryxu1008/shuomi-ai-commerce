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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/commercetoolauth"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"go.opentelemetry.io/otel"
)

const (
	commerceGoalPolicy = "commerce-goal-v1"
	commerceGoalPrompt = "commerce-chat-v1"
)

type CommerceGoalProfile = aiworkbench.CommerceGoalProfile

// Resolve is a read-only admission for this purpose and the entire bounded run,
// not the existing one-call plain transcript allocation. Bind must return the
// governed model for that exact grant. No network model is installed by default.
type CommerceGoalModels struct {
	// Only NewGovernedCommerceGoalModels constructs the transferable, metered route.
	governed   bool
	disclosure CommerceGoalDisclosure
	readUsage  CommerceGoalUsageReader
	Resolve    func(context.Context, agent.ExecutionIdentity, string) (CommerceGoalProfile, bool, error)
	Bind       func(context.Context, CommerceGoalProfile, []aicapability.PlainReplyTurn) (agent.GovernedModel, error)
}
type commerceGoalApplication struct {
	models     CommerceGoalModels
	gateway    *goalread.Gateway
	store      *runstore.Store
	definition commercetool.AgentDefinition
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
	Text string `json:"text"`
}

func (a *aiWorkbenchApplication) attachCommerceGoals(models *CommerceGoalModels, projects researchProjects, researchOwner *research.Service, inspector analysis.Inspector, store *runstore.Store) error {
	if a == nil || a.agent == nil || a.store == nil || a.conversationOnly || models == nil || models.Resolve == nil || models.Bind == nil || projects.service == nil || projects.auth == nil || researchOwner == nil || store == nil || a.commerceGoals != nil {
		return agent.ErrUnavailable
	}
	const id, version = "commerce.chat", "v1.0.0"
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
	permissions, err := commercetoolauth.NewCasbinAuthorizer(a.agent.authorizer)
	if err != nil {
		return err
	}
	scopedReader, err := commerceGoalResearchReader(researchOwner, projects)
	if err != nil {
		return err
	}
	gateway, err := goalread.New(projects.service, scopedReader, inspector, id, version, commercetool.InvocationDependencies{PrincipalResolver: fresh, Authorizer: permissions, Recorder: store, Tracer: otel.Tracer("commerce-chat"), Now: time.Now, AuditTimeout: 2 * time.Second})
	if err != nil {
		return err
	}
	definition := commercetool.AgentDefinition{ID: id, Version: version}
	for _, d := range goalread.Definitions() {
		definition.AllowedTools = append(definition.AllowedTools, d.Ref)
	}
	a.commerceGoals = &commerceGoalApplication{*models, gateway, store, definition}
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

func (a *aiWorkbenchApplication) admitCommerceGoal(ctx context.Context, scope aiworkbench.Scope, c aiworkbench.Conversation, member string, f aiworkbench.FrozenScope, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, bool, error) {
	text := input.Content
	approval := input.CommerceGoalApproval
	if a.commerceGoals == nil || a.commerceGoals.models.governed && approval == "" {
		if approval != "" {
			return nil, true, aiworkbench.ErrProposalStale
		}
		return nil, false, nil
	}
	identity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}
	profile, selected, err := a.commerceGoals.models.Resolve(ctx, identity, c.ID)
	if err != nil || !selected {
		if approval != "" {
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
	if approval != profile.OfferRevision(identity, c.ID) {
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
	if a == nil || a.agent == nil {
		return false
	}
	id, err := a.agent.freshIdentity(ctx)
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
	app       *aiWorkbenchApplication
	authority goalAuthority
}

func (p goalToolAccess) toolCtx(ctx context.Context, b agent.Binding) (context.Context, error) {
	if _, err := p.authority.Authorize(ctx, b); err != nil {
		return nil, err
	}
	id, e := p.app.agent.freshIdentity(ctx)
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
func (p goalToolAccess) Invoke(ctx context.Context, t commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	fresh, e := p.toolCtx(ctx, b)
	if e != nil {
		return commercetool.Result{}, e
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
	if a.commerceGoals == nil || a.commerceGoals.models.governed != profile.Qualified() || c.WorkScope.CommerceGoalApproval != profile.OfferRevision(agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: c.MemberID}, c.ConversationID) || !a.plainReplyEnabled(c.Scope.OrganizationID) || !c.PlainReplyCommand() || c.State != aiworkbench.PlanningReadyToDispatch || c.WorkScope.PlainReply != aiworkbench.PlainReplyVersion || len(h) == 0 || c.FrozenScope == nil || c.InputHash != profile.InputDigest(*c.FrozenScope, c.PlannerInvocationID, h) || c.WorkScope.HistoryStartSequence != h[0].Sequence {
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
	if profile.Qualified() {
		prior = nil // ordinary task consent does not include earlier conversations
	}
	model, e := models.Bind(ctx, profile, prior)
	if e != nil {
		return refusal, governed.ErrNotDispatched
	}
	gateway := goalToolAccess{a, auth}
	runtime, e := einoruntime.New(einoruntime.Config{Definition: a.commerceGoals.definition, Tools: goalread.Definitions(), Gateway: gateway, Model: model, GoalModelRefs: goalread.ModelRefs, GoalModelOutput: goalread.ModelOutput, GoalAuthorizeObservations: gateway.revalidate, DomainProposalKind: goalresult.Kind, DomainValidator: goalresult.Validator{LocalRefs: goalread.LocalRefs}, Authorizer: auth, Store: a.commerceGoals.store})
	if e != nil {
		return refusal, governed.ErrNotDispatched
	}
	request := agent.Request{Key: last.ID, Binding: b, GoalSummary: prompt, Limits: profile.Limits, RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: commerceGoalPolicy, PromptVersion: commerceGoalPrompt}
	run, attempted, e := runtime.StartWithClaimAttempt(ctx, request)
	if e != nil && !attempted {
		return refusal, governed.ErrNotDispatched
	}
	if e != nil || run.State.Scope != (agent.Scope{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID}) || run.State.Request != request {
		return refusal, governed.ErrOutcomeUnknown
	}
	// A confirmed terminal stop with no dispatch record and no observed work
	// is different from an uncertain claim, a lost ACK, or any observed call.
	if run.State.Phase == agent.Stopped && run.State.PendingInvocationID == "" && len(run.State.History) == 0 && run.State.Usage == (agent.Usage{}) {
		switch run.State.StopReason {
		case agent.StopUnauthorized, agent.StopSteps, agent.StopModelCalls, agent.StopTokens, agent.StopCost:
			return refusal, governed.ErrNotDispatched
		}
	}
	// A resolved budget rejection is not an unknown supplier outcome. This
	// message contains no source facts; the original ledger projects charges.
	if profile.Qualified() && commerceTaskLimited(run.State) {
		text := "本次任务已达到执行上限，已停止，不会继续调用模型。"
		if run.State.StopReason == agent.StopCost {
			text = "本次任务可用额度不足，已停止，没有发送这一轮模型请求。"
		}
		return aiworkbench.PlanTerminal{AssistantText: text, Mode: aiworkbench.PlanClarify}, nil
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
	if hasGoalReads(run.State.History) {
		return aiworkbench.PlanTerminal{AssistantText: aiworkbench.CommerceGoalContent, CommerceGoalRef: true, Mode: aiworkbench.PlanClarify}, nil
	}
	if asks {
		return aiworkbench.PlanTerminal{AssistantText: question, Mode: aiworkbench.PlanClarify}, nil
	}
	if strings.ContainsRune(result.Text, 0) || result.ListingSuggested && result.RevisionHint != "" || result.RevisionHint != "" && !slices.Contains(aiworkbench.PlainRevisionHints(), result.RevisionHint) {
		return refusal, governed.ErrOutcomeUnknown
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
	c, originalText, ok := a.store.CommerceGoalOrigin(ctx, scope, chat, m.ID, member)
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
	expected := agent.Request{Key: c.UserMessageID, Binding: b, GoalSummary: originalText, Limits: profile.Limits, RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: commerceGoalPolicy, PromptVersion: commerceGoalPrompt}
	if e != nil || !found || run.State.Scope != owner || run.State.Request != expected || !hasGoalReads(run.State.History) {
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
	m.CommerceGoal = &commerceGoalView{Text: text}
}
