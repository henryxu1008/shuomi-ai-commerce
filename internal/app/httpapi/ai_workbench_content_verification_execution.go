package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type contentVerificationMessageKey struct{}
type contentVerificationRouteKey struct{}

type contentVerificationRoute struct {
	source       qualified.BailianContentVerificationSource
	confirmation qualified.BailianContentVerificationConfirmation
	original     aicapability.TextProfileSnapshot
}

func (a *aiWorkbenchApplication) contentVerificationGrant() *qualified.BailianContentVerification {
	if a == nil || a.agent == nil || a.agent.config.PlatformChannels == nil {
		return nil
	}
	return a.agent.config.PlatformChannels.ContentVerification
}

func (a *aiWorkbenchApplication) isContentVerificationSuccessor(ctx context.Context, owner aiworkbench.Scope, conversation string) (bool, error) {
	grant := a.contentVerificationGrant()
	if grant == nil || grant.Confirmation == nil || owner.OrganizationID != grant.Source.OrganizationID || owner.ActorID != grant.Source.ActorID {
		return false, nil
	}
	step, found, err := a.store.ProjectStepForConversation(ctx, owner, conversation)
	if err != nil || !found {
		return false, err
	}
	source := grant.Source
	return step.ProjectID == source.ProjectID && step.RoundID == source.RoundID &&
		step.StepID == source.StepID && step.Version == source.StepVersion+1 && step.MemberID == source.MemberID, nil
}

// Only the original persisted successor may use the configured message key.
// Check the key before invoking the ordinary Chat planner or model path.
func (a *aiWorkbenchApplication) contentVerificationMessage(ctx context.Context, owner aiworkbench.Scope, conversation, key string, input aiworkbench.MessageInput) (context.Context, error) {
	quoteOnly, err := a.independentQuoteConversation(ctx, owner, conversation)
	if err != nil {
		return ctx, err
	}
	if quoteOnly {
		return ctx, aiworkbench.ErrProposalStale
	}
	grant := a.contentVerificationGrant()
	if grant == nil || grant.Confirmation == nil || owner.OrganizationID != grant.Source.OrganizationID || owner.ActorID != grant.Source.ActorID {
		return ctx, nil
	}
	successor, err := a.isContentVerificationSuccessor(ctx, owner, conversation)
	if err != nil {
		return ctx, err
	}
	if !successor && key != grant.Confirmation.MessageKey {
		return ctx, nil
	}
	if _, direct := input.WorkScope().DirectSelection(); !successor || key != grant.Confirmation.MessageKey || !direct || !input.WantsDirectContent() {
		return ctx, aiworkbench.ErrProposalStale
	}
	return context.WithValue(ctx, contentVerificationMessageKey{}, key), nil
}

func (a *aiWorkbenchApplication) contentVerificationSuccessor(ctx context.Context, owner aiworkbench.Scope, conversation, messageKey string) (contentVerificationRoute, contentVerificationOriginal, error) {
	grant := a.contentVerificationGrant()
	if grant == nil || grant.Confirmation == nil || grant.Validate() != nil || a.projectExecution == nil {
		return contentVerificationRoute{}, contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	source := grant.Source
	identity, err := a.agent.freshChatIdentity(ctx)
	if err != nil || identity.TenantID != source.OrganizationID || identity.UserID != source.ActorID ||
		identity.EffectiveMemberID != source.MemberID || owner.OrganizationID != source.OrganizationID ||
		owner.ActorID != source.ActorID || messageKey != grant.Confirmation.MessageKey ||
		a.agent.checkWorkbenchDefaultContentMode(ctx, owner, source.MemberID) != nil {
		return contentVerificationRoute{}, contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	step, ok, err := a.store.ProjectStepForConversation(ctx, owner, conversation)
	if err != nil || !ok || step.ProjectID != source.ProjectID || step.RoundID != source.RoundID ||
		step.StepID != source.StepID || step.Version != source.StepVersion+1 || step.MemberID != source.MemberID ||
		a.projectExecution.CheckProjectStepRetryReceipt(ctx, pc.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID},
			pc.StepAdmission{ProjectID: step.ProjectID, RoundID: step.RoundID, MemberID: step.MemberID, Version: step.Version,
				StepIntent: pc.StepIntent{StepID: step.StepID}}, grant.Confirmation.RetryKey, source.ProjectRevision) != nil {
		return contentVerificationRoute{}, contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	original, err := a.readOriginalContentVerification(ctx, owner, identity, source)
	if err != nil {
		return contentVerificationRoute{}, contentVerificationOriginal{}, err
	}
	// Compare the enterprise's ordinary route, including at the final gate
	// when ctx already carries the private trial route.
	ordinary := context.WithValue(ctx, contentVerificationRouteKey{}, false)
	profile, capacity, err := a.agent.directContentRoute(ordinary, owner.OrganizationID, agentconfig.ContentPurpose(original.request.ContentSelection))
	if err != nil || profile != original.model.Profile || capacity != original.model.FrozenExecutionBudget.Capacity {
		return contentVerificationRoute{}, contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	return contentVerificationRoute{source: source, confirmation: *grant.Confirmation, original: original.model}, original, nil
}

func (a *aiWorkbenchApplication) contentVerificationProposalRoute(ctx context.Context, p aiworkbench.ExecutionProposal, snapshot aicapability.TextProfileSnapshot) (contentVerificationRoute, error) {
	if a == nil || p.WorkbenchContextRef.Absent() || p.SourceSequence != 1 {
		return contentVerificationRoute{}, aiworkbench.ErrProposalStale
	}
	route, original, err := a.contentVerificationSuccessor(ctx, p.Scope, p.ConversationID, p.WorkbenchContextRef.CommandKey)
	if err != nil || p.ProductKey != original.request.Binding.ProductKey ||
		p.CatalogVersion != original.request.Binding.CatalogVersion || p.ContentSelection != original.request.ContentSelection ||
		snapshot.EstimateApproval != route.confirmation.ApprovalDigest || snapshot.MaximumMicropoints != route.confirmation.MaximumMicropoints {
		return contentVerificationRoute{}, aiworkbench.ErrProposalStale
	}
	return route, nil
}

func (a *aiWorkbenchApplication) contentVerificationProposalReady(ctx context.Context, proposal aiworkbench.ExecutionProposal, frozen aicapability.TextProfileSnapshot) bool {
	route, err := a.contentVerificationProposalRoute(ctx, proposal, frozen)
	if err != nil {
		return false
	}
	current, err := a.agent.config.PlatformChannels.PreviewBailianContentVerification(ctx, route.source, route.original)
	return err == nil && current.Profile == frozen.Profile && current.Capacity == frozen.Capacity
}

func (a *aiWorkbenchApplication) contentVerificationProposal(ctx context.Context, p aiworkbench.ExecutionProposal, key string, snapshot aicapability.TextProfileSnapshot) (context.Context, error) {
	route, err := a.contentVerificationProposalRoute(ctx, p, snapshot)
	if err != nil || key != route.confirmation.ConfirmationKey {
		return ctx, aiworkbench.ErrProposalStale
	}
	return context.WithValue(ctx, contentVerificationRouteKey{}, route), nil
}

func (a *productAgentApplication) authorizeContentVerificationRequest(ctx context.Context, scope agent.Scope, request agent.Request) (context.Context, error) {
	if request.WorkbenchContextRef.Absent() || request.EstimatedTextApproval == "" {
		return ctx, nil
	}
	snapshot, err := a.configuration.LoadSnapshot(ctx, scope, request.ConfigurationSnapshotRef)
	if err != nil || snapshot.Scope != scope {
		return ctx, aiworkbench.ErrProposalStale
	}
	if snapshot.ExecutionModelProfile.IsConfirmedChatVerification() {
		return a.confirmedChatVerificationTaskContext(ctx, scope, request, snapshot.ExecutionModelProfile)
	}
	if !governed.IsBailianContentVerificationPolicy(snapshot.ExecutionModelProfile.AdapterPolicyVersion) {
		return ctx, nil
	}
	return a.contentVerificationTaskContext(ctx, scope, request, snapshot.ExecutionModelProfile)
}

// A Task cannot reconstruct a trial route from caller-supplied parameters.
// Its original proposal and opaque configuration snapshot bind the route.
func (a *productAgentApplication) contentVerificationTaskContext(ctx context.Context, scope agent.Scope, request agent.Request, profile aicapability.ModelProfile) (context.Context, error) {
	proposal, snapshot, err := a.frozenContentVerificationProposal(ctx, scope, request, profile)
	if err != nil {
		return ctx, err
	}
	w := a.workbenchScopes
	independent, err := w.independentQuoteConversation(ctx, proposal.Scope, proposal.ConversationID)
	if err != nil {
		return ctx, err
	}
	if independent {
		return ctx, aiworkbench.ErrProposalStale
	}
	return w.contentVerificationProposal(ctx, proposal, request.Key, snapshot)
}

func (a *productAgentApplication) frozenContentVerificationProposal(ctx context.Context, scope agent.Scope, request agent.Request,
	profile aicapability.ModelProfile) (aiworkbench.ExecutionProposal, aicapability.TextProfileSnapshot, error) {
	w := a.workbenchScopes
	if w == nil || request.WorkbenchContextRef.Absent() || !request.ManualReviewOnly || !request.ScheduledSource.Absent() {
		return aiworkbench.ExecutionProposal{}, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	task, err := w.store.TaskForExecution(ctx, owner, request.Key)
	if err != nil || task.ExecutionRequestKey != request.Key || task.WorkbenchContextRef != request.WorkbenchContextRef ||
		task.ConfigurationSnapshotRef != request.ConfigurationSnapshotRef {
		return aiworkbench.ExecutionProposal{}, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
	}
	proposal, err := w.store.GetProposal(ctx, owner, task.ProposalID)
	if err != nil || !proposal.MatchesRequest(request) || proposal.Digest != task.ProposalDigest {
		return aiworkbench.ExecutionProposal{}, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	if err != nil || snapshot.Profile != profile || snapshot.EstimateApproval != request.EstimatedTextApproval {
		return aiworkbench.ExecutionProposal{}, aicapability.TextProfileSnapshot{}, aiworkbench.ErrProposalStale
	}
	return proposal, snapshot, nil
}
