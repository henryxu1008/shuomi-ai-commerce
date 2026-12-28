package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	einoplanner "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// A configured enterprise leaves the old title entry even while qualification is unavailable.
func (a *productAgentApplication) formalTitleSelected(org string) bool {
	return a.managedAcquisitionTitle(org) || a.platformTextTitleSelected(org) || a.bailianAcquisitionTitleSelected(org)
}

func (a *productAgentApplication) bailianAcquisitionTitleSelected(org string) bool {
	return a.config.BailianAcquisitionTitle != nil && a.config.BailianAcquisitionTitle.OrganizationID == org
}

func (a *productAgentApplication) hasFormalTitleAssembly() bool {
	return slices.ContainsFunc(a.config.AllowedOrganizationIDs, a.managedChatProductOrganization) ||
		a.config.BailianAcquisitionTitle != nil ||
		a.config.PlatformChannels != nil && a.config.PlatformChannels.IsolatedPlatformTextTitle != nil
}

func (a *productAgentApplication) platformTextTitleSelected(org string) bool {
	return a.config.PlatformChannels != nil && a.config.PlatformChannels.IsolatedPlatformTextTitle != nil &&
		slices.Contains(a.config.AllowedOrganizationIDs, org)
}

func (a *productAgentApplication) platformTextDescriptionSelected(org string) bool {
	return a.config.platformTextDescription && a.platformTextTitleSelected(org)
}

func platformTextDescriptionProfile(profile aicapability.ModelProfile) bool {
	return profile.PromptVersion == agentconfig.NativeDescriptionPromptVersion && agentconfig.NativeTextWorkbenchProfile(profile)
}

func (a *productAgentApplication) platformTextSellingPointsSelected(org string) bool {
	return a.config.platformTextSellingPoints && a.platformTextTitleSelected(org)
}

func platformTextSellingPointsProfile(profile aicapability.ModelProfile) bool {
	return profile.PromptVersion == agentconfig.NativeSellingPointsPromptVersion && agentconfig.NativeTextWorkbenchProfile(profile)
}

// A method describes an existing single-field assembly. Selecting one does
// not establish a current credential, permission, balance or send policy.
type nativeContentMethod struct {
	subjectKind, prompt string
	formal              bool
	readFormal          func(context.Context, string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error)
	isolated            *isolatedNativeContentConfig
	request             func(aiworkbench.MessageInput) bool
	goal, reply         string
}

func (a *productAgentApplication) nativeContentMethod(org string, selection reviewproposal.ContentSelection) nativeContentMethod {
	switch agentconfig.ContentPurpose(selection) {
	case aicapability.ContentTitle:
		return nativeContentMethod{
			subjectKind: "acquisition", formal: a.formalTitleSelected(org), readFormal: a.currentFormalTitle,
			isolated: a.config.nativeTitle, request: aiworkbench.MessageInput.NativeTitleRequest,
			goal: "按已选商品资料生成待审核的美式英文标题（en-US）。依次阅读用户要求，保留仍有效的限制，以后续更正或撤销为准。若仍有冲突，请说明需要澄清之处。", reply: "已准备好英文标题方案。确认后生成标题，结果会先交给你审核。",
		}
	case aicapability.ContentSellingPoints:
		return nativeContentMethod{
			subjectKind: "own_product", prompt: agentconfig.NativeSellingPointsPromptVersion,
			formal: a.platformTextSellingPointsSelected(org), readFormal: a.currentPlatformTextSellingPoints, isolated: a.config.nativeSellingPoints,
			request: func(input aiworkbench.MessageInput) bool {
				return input.RequestedSellingPointsCount != nil && input.ValidSelection()
			},
			goal: "按已选商品资料生成待审核的卖点。", reply: "已准备好卖点方案。确认后生成卖点，结果会先交给你审核。",
		}
	case aicapability.ContentDescription:
		return nativeContentMethod{
			subjectKind: "own_product", prompt: agentconfig.NativeDescriptionPromptVersion,
			formal: a.platformTextDescriptionSelected(org), readFormal: a.currentPlatformTextDescription, isolated: a.config.nativeDescription,
			request: aiworkbench.MessageInput.NativeDescriptionRequest,
			goal:    "按已选商品资料生成待审核的商品描述。", reply: "已准备好商品描述方案。确认后生成描述，结果会先交给你审核。",
		}
	default:
		return nativeContentMethod{}
	}
}

// A missing count is still a selling-points request. Both new Chat messages
// and old planner commands must select the method before checking readiness.
func (a *productAgentApplication) chatContentMethod(org string, scope *aiworkbench.FrozenScope, work aiworkbench.WorkScope) nativeContentMethod {
	if !einoplanner.IsGeneralScopeWithoutStore(scope) || scope.Scope.TrialQuoteOnly || work.TaskSelection == nil {
		return nativeContentMethod{}
	}
	selection, _ := work.DirectSelection() // restricts acquisition to en-US title
	method := a.nativeContentMethod(org, selection)
	if method.subjectKind != work.TaskSelection.Subject.Kind {
		return nativeContentMethod{}
	}
	return method
}

func (m nativeContentMethod) admit(input aiworkbench.MessageInput, frozen *aiworkbench.FrozenScope) (bool, error) {
	if !m.formal && m.isolated == nil {
		return false, nil
	}
	match := m.request(input)
	if m.formal && !match {
		return false, aiworkbench.ErrInvalid
	}
	if m.prompt == agentconfig.NativeDescriptionPromptVersion && input.RecentProductHistory != nil && input.OwnDescriptionSelection(&frozen.Scope) {
		return false, aiworkbench.ErrProposalStale
	}
	return match, nil
}

func (a *productAgentApplication) currentPlatformTextSellingPoints(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile, policy, err := a.config.PlatformChannels.ReadPlatformTextSellingPoints(ctx, org)
	if err != nil || !platformTextSellingPointsProfile(profile) {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	return profile, policy, nil
}

func (a *productAgentApplication) currentPlatformTextDescription(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile, policy, err := a.config.PlatformChannels.ReadPlatformTextDescription(ctx, org)
	if err != nil || !platformTextDescriptionProfile(profile) {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	return profile, policy, nil
}
func (a *productAgentApplication) qualifiesFormalTitle(ctx context.Context, org string, base aicapability.ModelProfile) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	profile := nativeTitleExecutionProfile(base)
	binding := a.config.BailianAcquisitionTitle
	if !a.bailianAcquisitionTitleSelected(org) {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	policy, err := a.config.PlatformChannels.QualifyBailianAcquisitionTitle(ctx, *binding, org, profile)
	if err != nil {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	profile.RoutingPolicyVersion = binding.Revision
	return profile, policy, nil
}

func (a *productAgentApplication) currentFormalTitle(ctx context.Context, org string) (aicapability.ModelProfile, aicapability.SharedPlatformSendPolicy, error) {
	if a.managedAcquisitionTitle(org) {
		p, err := a.currentManagedAcquisitionTitle(ctx, org)
		return p, aicapability.SharedPlatformSendPolicy{}, err
	}
	if a.platformTextTitleSelected(org) {
		profile, policy, err := a.config.PlatformChannels.ReadPlatformTextTitle(ctx, org)
		if err != nil {
			return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
		}
		return profile, policy, nil
	}
	if a.titleRoutes == nil {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	route, err := a.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationProductContentDecision, ModelPurpose: aicapability.ContentTitle})
	if err != nil || route.CredentialOwner != credential.PlatformOwner ||
		!governed.ValidAdapterEndpoint(governed.AdapterBailianResponses, route.Endpoint) ||
		route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) {
		return aicapability.ModelProfile{}, aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
	}
	return a.qualifiesFormalTitle(ctx, org, route.Profile)
}

func (a *productAgentApplication) isolatedNativeAvailable(config *isolatedNativeContentConfig) bool {
	return config != nil && config.sendPolicy != nil && a.isolatedNativeContentSendReady()
}

func (a *productAgentApplication) isolatedNativeContentSendReady() bool {
	ledger, ok := a.config.Ledger.(interface{ DirectSettlementPrepared() bool })
	_, shared := a.config.Ledger.(aicapability.SharedPlatformDispatchClaimer)
	return a.config.TextTransport != nil && shared && ok && ledger.DirectSettlementPrepared()
}

func (m nativeContentMethod) available(a *productAgentApplication) bool {
	return a.nativeWorkbenchTitle != nil && (m.formal || a.isolatedNativeAvailable(m.isolated))
}

func nativeTitleExecutionProfile(base aicapability.ModelProfile) aicapability.ModelProfile {
	profile := agentconfig.ScopedContentProfile(base)
	if profile.AdapterKind == string(governed.AdapterBailianResponses) &&
		profile.AdapterPolicyVersion == governed.BailianResponsesPolicy {
		profile.AdapterPolicyVersion = agentconfig.BailianNativeTitlePolicy
	}
	return profile
}

func nativeTextExecutionProfile(base aicapability.ModelProfile, prompt string) aicapability.ModelProfile {
	profile := agentconfig.ScopedContentProfile(base)
	if profile.AdapterPolicyVersion != governed.BailianResponsesPolicy ||
		profile.PromptVersion != agentconfig.BailianScopedContentPromptVersion ||
		profile.OutputSchemaVersion != agentconfig.ContentActionVersion {
		return aicapability.ModelProfile{}
	}
	switch prompt {
	case agentconfig.NativeSellingPointsPromptVersion:
		profile.OutputSchemaVersion = agentconfig.NativeSellingPointsOutputSchemaVersion
	case agentconfig.NativeDescriptionPromptVersion:
		profile.OutputSchemaVersion = agentconfig.NativeDescriptionOutputSchemaVersion
	default:
		return aicapability.ModelProfile{}
	}
	profile.PromptVersion = prompt
	return profile
}

func (method nativeContentMethod) profile(ctx context.Context, a *productAgentApplication, org string, selection reviewproposal.ContentSelection) (aicapability.ModelProfile, error) {
	if method.readFormal == nil {
		return aicapability.ModelProfile{}, aiworkbench.ErrUnavailable
	}
	if method.formal {
		profile, _, err := method.readFormal(ctx, org)
		return profile, err
	}
	base, err := a.selectedProfile(ctx, org, agentconfig.ContentPurpose(selection))
	if err != nil {
		return aicapability.ModelProfile{}, err
	}
	var profile aicapability.ModelProfile
	if method.prompt == "" {
		profile = nativeTitleExecutionProfile(base)
	} else {
		profile = nativeTextExecutionProfile(base, method.prompt)
	}
	if agentconfig.NativeTextWorkbenchProfile(profile) || agentconfig.NativeTitleProfile(profile) {
		return profile, nil
	}
	return aicapability.ModelProfile{}, aiworkbench.ErrUnavailable
}

func nativeTitleNeedsSourceDiagnostics(in agent.ModelInput) bool {
	if len(in.History) == 0 || in.History[0].Tool != canonicalinspect.Definition().Ref ||
		in.History[0].AuditStatus != commercetool.AuditStatusRecorded {
		return false
	}
	var facts canonicalinspect.Output
	if json.Unmarshal(in.History[0].Output, &facts) != nil {
		return false
	}
	return slices.ContainsFunc(facts.Diagnostics.Warnings, func(w catalog.Warning) bool { return w.Field == "title" })
}

func (a *productAgentApplication) checkNativeContentProposal(ctx context.Context, p aiworkbench.ExecutionProposal,
	identity authidentity.AuthenticatedIdentity, frozen aiworkbench.FrozenScope, profile aicapability.ModelProfile,
) error {
	method := a.nativeContentMethod(p.Scope.OrganizationID, p.ContentSelection)
	if !method.available(a) || !einoplanner.IsGeneralScopeWithoutStore(&frozen) || frozen.Scope.TrialQuoteOnly ||
		frozen.MemberID != identity.EffectiveMemberID ||
		p.Scope != (aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) {
		return aiworkbench.ErrUnavailable
	}
	if p.ExecutionLimits.Steps > a.config.Limits.Steps || p.ExecutionLimits.Runtime > a.config.Limits.Runtime {
		return agentconfig.ErrChanged
	}
	if method.formal {
		current, policy, err := method.readFormal(ctx, p.Scope.OrganizationID)
		if err != nil || current != profile {
			return aiworkbench.ErrUnavailable
		}
		if current.IsSharedProductTitle() {
			if current.BillingMode == aicapability.ModelUsageOnly {
				return nil
			}
			return a.checkNativeTitleBalance(ctx, agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID})
		}
		payer, ok := a.config.Ledger.(interface {
			CheckSharedPlatformDispatch(context.Context, aicapability.SharedPlatformSendPolicy) error
		})
		if !ok || payer.CheckSharedPlatformDispatch(ctx, policy) != nil {
			return aiworkbench.ErrUnavailable
		}
		member := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
		return a.checkNativeTitleBalance(ctx, member)
	}
	current, err := method.profile(ctx, a, p.Scope.OrganizationID, p.ContentSelection)
	if err != nil || current != profile {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

func (a *aiWorkbenchApplication) nativeContentProposalCard(ctx context.Context, p aiworkbench.ExecutionProposal,
	identity authidentity.AuthenticatedIdentity, profile aicapability.ModelProfile, card workbenchProposalCard,
) workbenchProposalCard {
	card.MaximumSteps = p.ExecutionLimits.Steps
	card.SellingPointsCount = p.ContentSelection.SellingPointsCount
	card.SellingPointPosition = p.ContentSelection.SellingPointPosition
	card.MaximumRuntimeSeconds = int64(p.ExecutionLimits.Runtime / time.Second)
	card.ProviderID, card.ModelID = profile.ProviderID, profile.ModelID
	if !card.ExecutionAuthorized || card.ExecutionMode != agent.ModeDefault {
		card.ExecutionAuthorized = false
		return card
	}
	configuration, err := a.agent.configuration.ReadAgent(ctx, agent.Scope{OrganizationID: p.Scope.OrganizationID, ActorID: p.Scope.ActorID}, p.AgentID)
	if err != nil || configuration.Activation != "ENABLED" ||
		configuration.Revision != p.ObservedAgentRevision || configuration.ActivationEpoch != p.ObservedActivationEpoch {
		card.ExecutionAuthorized = false
		return card
	}
	frozen, err := a.authorizedFrozenScope(ctx, p.Scope, p.WorkbenchContextRef, true)
	if err == nil {
		err = a.agent.checkNativeContentProposal(ctx, p, identity, frozen, profile)
	}
	card.ExecutionProfileReady, card.ExecutionAuthorized = err == nil, err == nil
	if errors.Is(err, agentconfig.ErrChanged) {
		card.ModeUnavailableReason = "EXECUTION_LIMITS_CHANGED"
	} else if err != nil && p.ContextKind == "acquisition" && a.agent.formalTitleSelected(p.Scope.OrganizationID) {
		card.ModeUnavailableReason = "TITLE_GENERATION_UNAVAILABLE"
	}
	return card
}

func (a *productAgentApplication) checkNativeTitleBalance(ctx context.Context, identity agent.ExecutionIdentity) error {
	points, err := a.availableAgentModelPoints(ctx, identity)
	if err != nil {
		return err
	}
	if points <= 0 {
		return orgresource.ErrInsufficientBalance
	}
	return nil
}

func (x workbenchExecution) prepareNativeContent(ctx context.Context, p aiworkbench.ExecutionProposal, key string,
	identity authidentity.AuthenticatedIdentity, binding agent.Binding, frozen aiworkbench.FrozenScope, profile aicapability.ModelProfile,
) (aiworkbench.PreparedTask, error) {
	a := x.agent
	if err := a.checkNativeContentProposal(ctx, p, identity, frozen, profile); err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	scope := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	prompt := agentconfig.ScopedContentPromptVersion
	if agentconfig.IsNativeTextWorkbenchPrompt(profile.PromptVersion) {
		prompt = profile.PromptVersion
	}
	request := agent.Request{
		Key: key, Binding: binding, WorkbenchContextRef: p.WorkbenchContextRef, GoalSummary: p.GoalSummary,
		ContentSelection: p.ContentSelection, Limits: p.ExecutionLimits, ManualReviewOnly: true, RuntimeVersion: agent.RuntimeADKNativeContentV1,
		PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: prompt,
	}
	if !agentconfig.NativeContentWorkbenchConfiguration(request, profile) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrInvalid
	}
	member := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID}
	if !a.nativeContentMethod(p.Scope.OrganizationID, p.ContentSelection).formal {
		if err := a.checkNativeTitleBalance(ctx, member); err != nil {
			return aiworkbench.PreparedTask{}, err
		}
	}
	snapshot, err := a.configuration.Prepare(ctx, agentconfig.StartCommand{
		Scope: scope, MemberID: member.MemberID, ExpectedModeRevision: p.ObservedModeRevision,
		ExpectedActivation: proposalActivation(p),
		AgentID:            p.AgentID, AgentVersion: p.AgentVersion, Request: request, ExecutionModelProfile: profile,
	})
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	request = snapshot.Request
	request.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: snapshot.ID, Digest: snapshot.Digest}
	if _, err := x.workbench.authorizedFrozenScope(ctx, p.Scope, p.WorkbenchContextRef, true); err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	return aiworkbench.PreparedTask{ProposalDigest: p.Digest, ConfigurationSnapshotRef: request.ConfigurationSnapshotRef, ExecutionRequest: raw}, nil
}

func (p *workbenchPlanner) acceptNativeContent(ctx context.Context, frozen *aiworkbench.FrozenScope, binding agent.Binding,
	selection reviewproposal.ContentSelection, config agentconfig.OrganizationAgent, mode agentconfig.ExecutionModeRecord,
) (aiworkbench.PlanPreparer, error) {
	a := p.agent
	method := a.nativeContentMethod(frozen.Owner.OrganizationID, selection)
	if !method.available(a) || !einoplanner.IsGeneralScopeWithoutStore(frozen) {
		return nil, aiworkbench.ErrUnavailable
	}
	profile, err := method.profile(ctx, a, frozen.Owner.OrganizationID, selection)
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	raw, err := (aicapability.TextProfileSnapshot{Profile: profile}).Encode()
	if err != nil {
		return nil, err
	}
	proposal := &aiworkbench.ExecutionProposal{
		Scope: frozen.Owner, ConversationID: frozen.ConversationID, Kind: aiworkbench.ContentTaskKind, GoalSummary: method.goal,
		OperationID: binding.ContextID, ProductKey: binding.ProductKey, ContextKind: binding.ContextKind,
		CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform,
		ContentSelection: selection, ExecutionLimits: agent.Limits{Steps: a.config.Limits.Steps, Runtime: a.config.Limits.Runtime},
		ExecutionModelProfile: raw, AgentID: a.definition.ID, AgentVersion: a.definition.Version,
		ObservedAgentRevision: config.Revision, ObservedActivationEpoch: config.ActivationEpoch, ObservedModeRevision: mode.Revision,
	}
	terminal := &aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, GoalSummary: method.goal,
		AssistantText: method.reply, Proposal: proposal}
	return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{DirectContent: terminal, NativeSellingPoints: selection.SellingPointsOnly(), ProductTaskContext: true, FrozenScope: frozen, MemberID: frozen.MemberID}, nil
	}, nil
}

func (a *productAgentApplication) nativeTitleWorkbenchInput(ctx context.Context, in agent.ModelInput) (any, error) {
	member, snap, err := a.nativeTitleSnapshot(ctx, in)
	if err != nil {
		return nil, err
	}
	return a.readContentWorkbenchContext(ctx, member, in.WorkbenchContextRef, snap.Request.Key, in.Binding, false)
}

func (a *productAgentApplication) nativeTitleSnapshot(ctx context.Context, in agent.ModelInput) (agent.ExecutionIdentity, agentconfig.Snapshot, error) {
	identity, err := a.freshIdentity(ctx)
	if err != nil {
		return agent.ExecutionIdentity{}, agentconfig.Snapshot{}, err
	}
	scope := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	snap, err := a.configuration.LoadSnapshot(ctx, scope, in.ConfigurationSnapshotRef)
	if err != nil || snap.MemberID != identity.EffectiveMemberID || snap.AgentID != in.AgentID || snap.AgentVersion != in.AgentVersion ||
		!agentconfig.NativeContentWorkbenchConfiguration(snap.Request, snap.ExecutionModelProfile) || snap.Request.Binding != in.Binding ||
		snap.Request.ModeSnapshotRef != in.ModeSnapshotRef || snap.Request.WorkbenchContextRef != in.WorkbenchContextRef ||
		snap.Request.GoalSummary != in.GoalSummary || snap.Request.ContentSelection != in.ContentSelection ||
		snap.Request.PolicyVersion != in.PolicyVersion || snap.Request.PromptVersion != in.PromptVersion {
		return agent.ExecutionIdentity{}, agentconfig.Snapshot{}, agent.ErrUnavailable
	}
	return agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID}, snap, nil
}

func (a *productAgentApplication) generateNativeContent(ctx context.Context, executor *governed.Executor, in agent.ModelInput,
	messages []*schema.Message, source *schema.ToolInfo, validateTerminal func(string) bool,
) (*schema.Message, error) {
	if a.workbenchScopes == nil {
		return nil, agent.ErrModelNotDispatched
	}
	member, snap, err := a.nativeTitleSnapshot(ctx, in)
	if err != nil {
		return nil, errors.Join(agent.ErrModelNotDispatched, err)
	}
	if !a.nativeContentMethod(member.OrganizationID, in.ContentSelection).available(a) ||
		a.confirmedChatVerificationReserved(in.WorkbenchContextRef.ConversationID, snap.Request.Key) {
		return nil, agent.ErrModelNotDispatched
	}
	owner := aiworkbench.Scope{OrganizationID: member.OrganizationID, ActorID: member.ActorID}
	task, err := a.workbenchScopes.store.TaskForExecution(ctx, owner, snap.Request.Key)
	if err != nil || task.ConfigurationSnapshotRef != in.ConfigurationSnapshotRef || task.WorkbenchContextRef != in.WorkbenchContextRef {
		return nil, agent.ErrModelNotDispatched
	}

	beforeSend := func(sendCtx context.Context) error {
		fresh, err := a.freshIdentity(sendCtx)
		if err != nil || fresh.TenantID != member.OrganizationID || fresh.UserID != member.ActorID || fresh.EffectiveMemberID != member.MemberID {
			return review.ErrForbidden
		}
		sendCtx = authidentity.WithAuthenticatedIdentity(sendCtx, fresh)
		binding, err := a.workbenchCurrentBinding(sendCtx, fresh, in.Binding)
		if err != nil || binding != in.Binding {
			return aiworkbench.ErrRevisionMismatch
		}
		if _, err = a.readContentWorkbenchContext(sendCtx, member, in.WorkbenchContextRef, snap.Request.Key, binding, true); err != nil {
			return err
		}
		mode, err := a.configuration.CheckRegisteredTextExecutionMode(sendCtx, member, in.ConfigurationSnapshotRef, in.ModeSnapshotRef)
		if err != nil {
			return err
		}
		if mode.Mode != agent.ModeDefault {
			return agentconfig.ErrForbidden
		}
		return nil
	}
	if snap.ExecutionModelProfile.IsSharedProductTitle() {
		return a.generateManagedAcquisitionTitle(ctx, executor, in, member, snap, task, messages, validateTerminal, beforeSend)
	}
	admitSpend := func(sendCtx context.Context) error { return a.checkNativeTitleBalance(sendCtx, member) }
	admission := governed.NativeProductContentAdmission{AdmitSpend: admitSpend, BeforeSend: beforeSend, ValidateTerminal: validateTerminal}
	if method := a.nativeContentMethod(member.OrganizationID, snap.Request.ContentSelection); method.formal {
		source = nil
		admission.Policy = func(liveCtx context.Context, metadata aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
			roles, ok := a.config.Ledger.(interface{ SharedPlatformDispatchPrepared(context.Context) bool })
			if metadata.Operation != aicapability.OperationProductContentDecision || !ok || !roles.SharedPlatformDispatchPrepared(liveCtx) {
				return aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
			}
			current, policy, err := method.readFormal(liveCtx, metadata.OrganizationID)
			if err != nil || current != snap.ExecutionModelProfile {
				return aicapability.SharedPlatformSendPolicy{}, aiworkbench.ErrUnavailable
			}
			return policy, nil
		}
	} else if snap.Request.PromptVersion == agentconfig.NativeSellingPointsPromptVersion && a.config.nativeSellingPoints != nil {
		admission.Policy = a.config.nativeSellingPoints.sendPolicy
	} else if snap.Request.PromptVersion == agentconfig.NativeDescriptionPromptVersion && a.config.nativeDescription != nil {
		admission.Policy = a.config.nativeDescription.sendPolicy
	} else if a.config.nativeTitle != nil {
		admission.Policy = a.config.nativeTitle.sendPolicy
	}
	if agentconfig.BailianNativeTitleProfile(snap.ExecutionModelProfile) &&
		(len(messages) != 2 || !nativeTitleNeedsSourceDiagnostics(in)) {
		source = nil
	}
	if agentconfig.IsNativeTextWorkbenchPrompt(snap.Request.PromptVersion) && source != nil {
		return nil, agent.ErrModelNotDispatched
	}
	input := aicapability.TextInputIdentity{
		OrganizationID: member.OrganizationID, ActorID: member.ActorID, MemberID: member.MemberID, AgentRunID: in.AgentRunID,
		BusinessTaskID: task.ID, InvocationID: in.InvocationID, Operation: aicapability.OperationProductContentDecision, ModelPurpose: agentconfig.ContentPurpose(snap.Request.ContentSelection), Profile: snap.ExecutionModelProfile,
	}
	if a.platformTextTitleSelected(member.OrganizationID) && agentconfig.BailianNativeTitleProfile(input.Profile) ||
		a.platformTextDescriptionSelected(member.OrganizationID) && platformTextDescriptionProfile(input.Profile) ||
		a.platformTextSellingPointsSelected(member.OrganizationID) && platformTextSellingPointsProfile(input.Profile) {
		request := snap.Request
		request.ConfigurationSnapshotRef = in.ConfigurationSnapshotRef
		ctx = context.WithValue(ctx, platformTextTitleRoundKey{}, platformTextTitleRound{
			input: input, request: request, beforeSend: beforeSend,
		})
	}
	reply, err := executor.GenerateNativeProductContent(ctx, input, messages, source, admission)
	if errors.Is(err, governed.ErrObservedInvalidSettled) {
		return reply, errors.Join(agent.ErrModelInvalidOutput, err)
	}
	if errors.Is(err, governed.ErrNotDispatched) && !errors.Is(err, governed.ErrOutcomeUnknown) {
		if errors.Is(err, aicapability.ErrTextInputLimit) {
			return nil, errors.Join(agent.ErrModelNotDispatched, agent.ErrContentInputLimit, err)
		}
		return nil, errors.Join(agent.ErrModelNotDispatched, err)
	}
	return reply, err
}

type workbenchContentUsageReceipt struct {
	singleRound         bool
	InvocationID        string `json:"invocationId"`
	UsageKnown          bool   `json:"usageKnown"`
	SettlementConfirmed bool   `json:"settlementConfirmed"`
	Tokens              int    `json:"tokens,omitempty"`
	NotSent             bool   `json:"notSent"`
}

// The caller supplies the current identity checked by the original task read
// or action permission. The receipt also requires the frozen product and member.
func (a *productAgentApplication) readWorkbenchContentUsage(ctx context.Context, identity authidentity.AuthenticatedIdentity,
	task aiworkbench.BusinessTask, run agent.Record,
) ([]workbenchContentUsageReceipt, error) {
	request := run.State.Request
	scope := agent.Scope{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID}
	if request.Key != task.ExecutionRequestKey ||
		run.State.Scope != scope || !agent.ValidID(run.State.RunID) || request.ConfigurationSnapshotRef != task.ConfigurationSnapshotRef ||
		request.WorkbenchContextRef != task.WorkbenchContextRef || request.Binding.ContextID != task.OperationID ||
		request.Binding.ProductKey != task.ProductKey || request.Binding.TargetPlatform != task.TargetPlatform {
		return nil, aiworkbench.ErrUnavailable
	}
	if identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || !agent.ValidID(identity.EffectiveMemberID) {
		return nil, aiworkbench.ErrNotFound
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	if a.workbenchAuthorizeBinding(ctx, identity, request.Binding) != nil {
		return nil, aiworkbench.ErrNotFound
	}
	snapshot, err := a.configuration.LoadSnapshot(ctx, scope, request.ConfigurationSnapshotRef)
	if err != nil || snapshot.MemberID != identity.EffectiveMemberID {
		return nil, aiworkbench.ErrNotFound
	}
	frozen := snapshot.Request
	frozen.ConfigurationSnapshotRef = request.ConfigurationSnapshotRef
	if frozen != request {
		return nil, aiworkbench.ErrUnavailable
	}
	if agentconfig.NativeTitleWorkbenchRequest(request) && snapshot.ExecutionModelProfile.IsSharedProductTitle() {
		return a.readManagedTitleReceipt(ctx, identity, run.State.RunID, snapshot.ExecutionModelProfile)
	}
	if !request.RuntimeVersion.UsesNativeContentADK() {
		return a.readUncertainDecisionUsage(ctx, identity, task, run.State)
	}
	owner, ok := a.config.Ledger.(interface {
		ReadProductContentRunInvocations(context.Context, string, string, string, string, string) ([]aicapability.InvocationRecord, error)
	})
	if !ok || a.points == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	facts, err := owner.ReadProductContentRunInvocations(ctx, scope.OrganizationID, scope.ActorID, snapshot.MemberID, task.ID, run.State.RunID)
	if err != nil {
		return nil, err
	}
	receipts := make([]workbenchContentUsageReceipt, 0, len(facts))
	for _, fact := range facts {
		entry := workbenchContentUsageReceipt{InvocationID: fact.InvocationID, UsageKnown: fact.UsageKnown && !fact.NotSent(), NotSent: fact.NotSent()}
		if entry.UsageKnown {
			entry.SettlementConfirmed = a.points.ConfirmDirectModelSettlement(ctx, scope.OrganizationID, fact.InvocationID) == nil
			if entry.SettlementConfirmed {
				entry.Tokens = fact.TotalTokens
			}
		}
		receipts = append(receipts, entry)
	}
	return receipts, nil
}

type productDecisionRunReader interface {
	ReadProductDecisionRunInvocations(context.Context, string, string, string, string, aicapability.Operation) ([]aicapability.InvocationRecord, error)
}

// A missing final checkpoint may leave no invocation ID in Run history.
// Only settled original calls contribute tokens. These receipts never grant
// permission to resume, retry or settle.
func (a *productAgentApplication) readUncertainDecisionUsage(ctx context.Context, identity authidentity.AuthenticatedIdentity, task aiworkbench.BusinessTask, state agent.State) ([]workbenchContentUsageReceipt, error) {
	owner, ok := a.config.Ledger.(productDecisionRunReader)
	if !ok || a.points == nil || !uncertainDecisionUsage(state) {
		return nil, aiworkbench.ErrUnavailable
	}
	var op aicapability.Operation
	switch task.Kind {
	case aiworkbench.ContentTaskKind:
		op = aicapability.OperationProductContentDecision
	case aiworkbench.TitleTaskKind:
		op = aicapability.OperationProductAgentDecision
	default:
		return nil, aiworkbench.ErrUnavailable
	}
	facts, err := owner.ReadProductDecisionRunInvocations(ctx, identity.TenantID, identity.UserID, identity.EffectiveMemberID, state.RunID, op)
	if err != nil {
		return nil, err
	}
	receipts := make([]workbenchContentUsageReceipt, 0, len(facts))
	for _, fact := range facts {
		if !usageInvocationOwnedBy(fact, identity) || fact.AgentRunID != state.RunID || fact.BusinessTaskID != "" || fact.Operation != op || fact.BillingMode != aicapability.ModelPlatformPoints {
			return nil, aiworkbench.ErrUnavailable
		}
		entry := workbenchContentUsageReceipt{InvocationID: fact.InvocationID, UsageKnown: fact.UsageKnown && !fact.NotSent(), NotSent: fact.NotSent()}
		if entry.UsageKnown {
			hold, err := a.points.InspectModelInvocationReservation(ctx, identity.TenantID, fact.InvocationID)
			if err == nil && hold.State == "committed" && hold.SettledAt != nil && hold.MemberID == identity.EffectiveMemberID {
				entry.SettlementConfirmed = true
				entry.Tokens = fact.TotalTokens
			}
		}
		receipts = append(receipts, entry)
	}
	return receipts, nil
}

// A saved interruption may continue only when every original sent round has
// its matching terminal receipt. An empty or partial owner read proves nothing.
func canResumeWorkbenchContent(run agent.State, receipts []workbenchContentUsageReceipt) bool {
	if run.Phase != agent.Interrupted || run.PendingInvocationID != "" || len(receipts) == 0 ||
		nativeTextNeedsEvidence(run) {
		return false
	}
	original := make(map[string]bool, len(run.History))
	var sent int
	for _, observation := range run.History {
		if observation.InvocationID != "" {
			original[observation.InvocationID] = observation.NotDispatched
			if !observation.NotDispatched {
				sent++
			}
		}
	}
	for _, receipt := range receipts {
		notSent, found := original[receipt.InvocationID]
		if receipt.singleRound || !found || notSent != receipt.NotSent || (!receipt.NotSent && !receipt.SettlementConfirmed) {
			return false
		}
		delete(original, receipt.InvocationID)
		if !receipt.NotSent {
			sent--
		}
	}
	return sent == 0
}

// Single-round text requests are bound to the original saved facts.
// After supplying the missing facts, the seller starts from the new version.
func nativeTextNeedsEvidence(run agent.State) bool {
	return agentconfig.IsNativeTextWorkbenchPrompt(run.Request.PromptVersion) &&
		run.Phase == agent.Interrupted && run.PendingInvocationID == "" && len(run.Unresolved) != 0
}
