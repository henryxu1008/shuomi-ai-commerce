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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	einoplanner "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// Native title execution is assembled only with the isolated transport
// injection and the original prepared Invocation owner.
func (a *productAgentApplication) isolatedNativeTitleAvailable() bool {
	ledger, ok := a.config.Ledger.(interface{ DirectSettlementPrepared() bool })
	_, shared := a.config.Ledger.(aicapability.SharedPlatformDispatchClaimer)
	return a.config.nativeTitle != nil && a.config.nativeTitle.sendPolicy != nil &&
		a.config.TextTransport != nil && shared && ok && ledger.DirectSettlementPrepared()
}

func nativeTitleExecutionProfile(base aicapability.ModelProfile) aicapability.ModelProfile {
	profile := agentconfig.ScopedContentProfile(base)
	if profile.AdapterKind == string(governed.AdapterBailianResponses) &&
		profile.AdapterPolicyVersion == governed.BailianResponsesPolicy {
		profile.AdapterPolicyVersion = agentconfig.BailianNativeTitlePolicy
	}
	return profile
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

func (a *productAgentApplication) checkNativeTitleProposal(ctx context.Context, p aiworkbench.ExecutionProposal,
	identity authidentity.AuthenticatedIdentity, frozen aiworkbench.FrozenScope, profile aicapability.ModelProfile,
) error {
	if a.nativeWorkbenchTitle == nil || !a.isolatedNativeTitleAvailable() || !einoplanner.IsGeneralScopeWithoutStore(&frozen) || frozen.Scope.TrialQuoteOnly ||
		frozen.MemberID != identity.EffectiveMemberID ||
		p.Scope != (aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) {
		return aiworkbench.ErrUnavailable
	}
	if p.ExecutionLimits.Steps > a.config.Limits.Steps || p.ExecutionLimits.Runtime > a.config.Limits.Runtime {
		return agentconfig.ErrChanged
	}
	base, err := a.selectTitleProfile(ctx, p.Scope.OrganizationID)
	current := nativeTitleExecutionProfile(base)
	if err != nil || current != profile || !agentconfig.NativeTitleProfile(current) {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

func (a *aiWorkbenchApplication) nativeTitleProposalCard(ctx context.Context, p aiworkbench.ExecutionProposal,
	identity authidentity.AuthenticatedIdentity, profile aicapability.ModelProfile, card workbenchProposalCard,
) workbenchProposalCard {
	card.MaximumSteps = p.ExecutionLimits.Steps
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
		err = a.agent.checkNativeTitleProposal(ctx, p, identity, frozen, profile)
	}
	card.ExecutionProfileReady, card.ExecutionAuthorized = err == nil, err == nil
	if errors.Is(err, agentconfig.ErrChanged) {
		card.ModeUnavailableReason = "EXECUTION_LIMITS_CHANGED"
	}
	return card
}

func (x workbenchExecution) prepareNativeTitle(ctx context.Context, p aiworkbench.ExecutionProposal, key string,
	identity authidentity.AuthenticatedIdentity, binding agent.Binding, frozen aiworkbench.FrozenScope, profile aicapability.ModelProfile,
) (aiworkbench.PreparedTask, error) {
	a := x.agent
	if err := a.checkNativeTitleProposal(ctx, p, identity, frozen, profile); err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	scope := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	request := agent.Request{
		Key: key, Binding: binding, WorkbenchContextRef: p.WorkbenchContextRef, GoalSummary: p.GoalSummary,
		ContentSelection: p.ContentSelection, Limits: p.ExecutionLimits, ManualReviewOnly: true, RuntimeVersion: agent.RuntimeADKNativeContentV1,
		PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ScopedContentPromptVersion,
	}
	if !agentconfig.NativeTitleWorkbenchRequest(request) {
		return aiworkbench.PreparedTask{}, aiworkbench.ErrInvalid
	}
	member := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID}
	points, err := a.availableAgentModelPoints(ctx, member)
	if err != nil {
		return aiworkbench.PreparedTask{}, err
	}
	if points <= 0 {
		return aiworkbench.PreparedTask{}, orgresource.ErrInsufficientBalance
	}
	snapshot, err := a.configuration.Prepare(ctx, agentconfig.StartCommand{
		Scope: scope, MemberID: member.MemberID, ExpectedModeRevision: p.ObservedModeRevision,
		AgentID: p.AgentID, AgentVersion: p.AgentVersion, Request: request, ExecutionModelProfile: profile,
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

func (p *workbenchPlanner) acceptNativeTitle(ctx context.Context, frozen *aiworkbench.FrozenScope, binding agent.Binding,
	selection reviewproposal.ContentSelection, config agentconfig.OrganizationAgent, mode agentconfig.ExecutionModeRecord,
) (aiworkbench.PlanPreparer, error) {
	a := p.agent
	if a.nativeWorkbenchTitle == nil || !a.isolatedNativeTitleAvailable() || !einoplanner.IsGeneralScopeWithoutStore(frozen) {
		return nil, aiworkbench.ErrUnavailable
	}
	base, err := a.selectTitleProfile(ctx, frozen.Owner.OrganizationID)
	profile := nativeTitleExecutionProfile(base)
	if err != nil || !agentconfig.NativeTitleProfile(profile) {
		return nil, aiworkbench.ErrUnavailable
	}
	raw, err := (aicapability.TextProfileSnapshot{Profile: profile}).Encode()
	if err != nil {
		return nil, err
	}
	const goal = "按已选商品资料生成待审核的英文标题。"
	proposal := &aiworkbench.ExecutionProposal{
		Scope: frozen.Owner, ConversationID: frozen.ConversationID, Kind: aiworkbench.ContentTaskKind, GoalSummary: goal,
		OperationID: binding.ContextID, ProductKey: binding.ProductKey, ContextKind: binding.ContextKind,
		CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform,
		ContentSelection: selection, ExecutionLimits: agent.Limits{Steps: a.config.Limits.Steps, Runtime: a.config.Limits.Runtime},
		ExecutionModelProfile: raw, AgentID: a.definition.ID, AgentVersion: a.definition.Version,
		ObservedAgentRevision: config.Revision, ObservedActivationEpoch: config.ActivationEpoch, ObservedModeRevision: mode.Revision,
	}
	terminal := &aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, GoalSummary: goal,
		AssistantText: "已准备好英文标题方案。确认后生成标题，结果会先交给你审核。", Proposal: proposal}
	return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{DirectContent: terminal, ProductTaskContext: true, FrozenScope: frozen, MemberID: frozen.MemberID}, nil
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
		!agentconfig.NativeTitleWorkbenchRequest(snap.Request) || snap.Request.Binding != in.Binding ||
		snap.Request.ModeSnapshotRef != in.ModeSnapshotRef || snap.Request.WorkbenchContextRef != in.WorkbenchContextRef ||
		snap.Request.GoalSummary != in.GoalSummary || snap.Request.ContentSelection != in.ContentSelection ||
		snap.Request.PolicyVersion != in.PolicyVersion || snap.Request.PromptVersion != in.PromptVersion {
		return agent.ExecutionIdentity{}, agentconfig.Snapshot{}, agent.ErrUnavailable
	}
	return agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID}, snap, nil
}

func (a *productAgentApplication) generateNativeTitle(ctx context.Context, executor *governed.Executor, in agent.ModelInput,
	messages []*schema.Message, source *schema.ToolInfo,
) (*schema.Message, error) {
	if a.workbenchScopes == nil || !a.isolatedNativeTitleAvailable() {
		return nil, agent.ErrModelNotDispatched
	}
	member, snap, err := a.nativeTitleSnapshot(ctx, in)
	if err != nil {
		return nil, errors.Join(agent.ErrModelNotDispatched, err)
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
		_, err = a.readContentWorkbenchContext(sendCtx, member, in.WorkbenchContextRef, snap.Request.Key, binding, true)
		return err
	}
	admitSpend := func(sendCtx context.Context) error {
		points, err := a.availableAgentModelPoints(sendCtx, member)
		if err != nil {
			return err
		}
		if points <= 0 {
			return orgresource.ErrInsufficientBalance
		}
		return nil
	}
	if agentconfig.BailianNativeTitleProfile(snap.ExecutionModelProfile) &&
		(len(messages) != 2 || !nativeTitleNeedsSourceDiagnostics(in)) {
		source = nil
	}
	reply, err := executor.GenerateNativeProductContent(ctx, aicapability.TextInputIdentity{
		OrganizationID: member.OrganizationID, ActorID: member.ActorID, MemberID: member.MemberID, AgentRunID: in.AgentRunID,
		BusinessTaskID: task.ID, InvocationID: in.InvocationID, Operation: aicapability.OperationProductContentDecision, Profile: snap.ExecutionModelProfile,
	}, messages, source, governed.NativeProductContentAdmission{
		Policy: a.config.nativeTitle.sendPolicy, AdmitSpend: admitSpend, BeforeSend: beforeSend,
		ValidateTitleTerminal: einoruntime.ValidNativeTitleTerminal,
	})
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
	if !request.RuntimeVersion.UsesNativeContentADK() || request.Key != task.ExecutionRequestKey ||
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

// A saved interruption may continue only when every original sent round has
// its matching terminal receipt. An empty or partial owner read proves nothing.
func canResumeWorkbenchContent(run agent.State, receipts []workbenchContentUsageReceipt) bool {
	if run.Phase != agent.Interrupted || run.PendingInvocationID != "" || len(receipts) == 0 {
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
		if !found || notSent != receipt.NotSent || (!receipt.NotSent && !receipt.SettlementConfirmed) {
			return false
		}
		delete(original, receipt.InvocationID)
		if !receipt.NotSent {
			sent--
		}
	}
	return sent == 0
}
