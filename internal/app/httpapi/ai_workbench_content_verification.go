package httpapi

import (
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
)

type contentVerificationQuote struct {
	EstimatedMicropoints int64 `json:"estimatedMicropoints"`
	MaximumMicropoints   int64 `json:"maximumMicropoints"`
	MaximumOutputTokens  int64 `json:"maximumOutputTokens"`
}

// previewContentVerification projects a quote in the original conversation.
// The ProjectCenter retry and model admission are separate operations.
func (a *aiWorkbenchApplication) previewContentVerification(ctx context.Context, c aiworkbench.Conversation) *contentVerificationQuote {
	if a.agent == nil || a.projectExecution == nil || a.agent.config.PlatformChannels == nil ||
		a.agent.config.PlatformChannels.ContentVerification == nil || c.Archived {
		return nil
	}
	platform := a.agent.config.PlatformChannels
	grant := platform.ContentVerification.Source
	if c.ID != grant.ConversationID || c.Scope.OrganizationID != grant.OrganizationID || c.Scope.ActorID != grant.ActorID {
		return nil
	}
	identity, err := a.agent.freshChatIdentity(ctx)
	if err != nil || identity.TenantID != grant.OrganizationID || identity.UserID != grant.ActorID ||
		identity.EffectiveMemberID != grant.MemberID || a.agent.checkWorkbenchDefaultContentMode(ctx, c.Scope, grant.MemberID) != nil {
		return nil
	}
	projectStep, ok, err := a.store.ProjectStepForConversation(ctx, c.Scope, c.ID)
	if err != nil || !ok || projectStep.ProjectID != grant.ProjectID || projectStep.RoundID != grant.RoundID ||
		projectStep.StepID != grant.StepID || projectStep.Version != grant.StepVersion || projectStep.MemberID != grant.MemberID {
		return nil
	}
	owner := pc.Scope{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID}
	if a.projectExecution.CheckProjectStepPlanning(ctx, owner, pc.StepAdmission{
		ProjectID: projectStep.ProjectID, RoundID: projectStep.RoundID, MemberID: projectStep.MemberID,
		Version: projectStep.Version, StepIntent: pc.StepIntent{StepID: projectStep.StepID},
	}) != nil {
		return nil
	}
	project, err := a.projectExecution.Get(ctx, owner, projectStep.ProjectID)
	if err != nil || project.Revision != grant.ProjectRevision || project.Execution == nil ||
		project.Execution.RoundID != projectStep.RoundID || project.Execution.CurrentStepID != projectStep.StepID ||
		!slices.ContainsFunc(project.Execution.Steps, func(step pc.ExecutionStepView) bool {
			return step.ID == projectStep.StepID && step.CanRetry && step.TaskHref == "/workbench/ai/tasks/"+grant.TaskID
		}) {
		return nil
	}
	original, err := a.readOriginalContentVerification(ctx, c.Scope, identity, grant)
	if err != nil {
		return nil
	}
	request := original.request
	selection := request.ContentSelection
	current, capacity, err := a.agent.directContentRoute(ctx, c.Scope.OrganizationID, agentconfig.ContentPurpose(selection))
	if err != nil || current != original.model.Profile || capacity != original.model.FrozenExecutionBudget.Capacity {
		return nil
	}
	actor := agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: identity.EffectiveMemberID}
	_, _, evidence, err := a.agent.estimateContentDecision(ctx, actor, request.Binding, selection, original.proposal.GoalSummary, original.work, original.model, request.Limits)
	if err != nil {
		return nil
	}
	model, err := platform.PreviewBailianContentVerification(ctx, grant, original.model)
	if err != nil {
		return nil
	}
	limits, err := directContentGenerationLimits(request.Limits, a.agent.config.Limits)
	if err != nil || limits.Currency != model.Profile.Currency {
		return nil
	}
	budget, err := a.agent.previewDynamicContentBudget(ctx, actor, model.Capacity, limits, selection)
	if err != nil {
		return nil
	}
	quote, err := texteino.QuoteEstimatedInitialContent(actor, request.Binding, model.Profile, selection, original.proposal.GoalSummary, original.work, evidence, budget)
	if err != nil || a.agent.previewContentVerificationRisk(ctx, quote.Estimate) != nil {
		return nil
	}
	return &contentVerificationQuote{EstimatedMicropoints: quote.Estimate.EstimatedMicropoints,
		MaximumMicropoints: quote.Estimate.CustomerMicropoints, MaximumOutputTokens: quote.Estimate.OutputLimit}
}

type contentVerificationOriginal struct {
	request  agent.Request
	proposal aiworkbench.ExecutionProposal
	model    aicapability.TextProfileSnapshot
	work     aiworkbench.ProductTaskContext
}

func (a *aiWorkbenchApplication) readOriginalContentVerification(ctx context.Context, owner aiworkbench.Scope, identity authidentity.AuthenticatedIdentity, source qualified.BailianContentVerificationSource) (contentVerificationOriginal, error) {
	task, err := a.store.GetTask(ctx, owner, source.TaskID)
	if err != nil || task.ConversationID != source.ConversationID || task.SourceMessageID != source.MessageID || task.Kind != aiworkbench.ContentTaskKind ||
		task.WorkbenchContextRef.CommandKey != source.CommandKey || task.ScheduledOccurrenceID != "" {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	proposal, err := a.store.GetProposal(ctx, owner, task.ProposalID)
	if err != nil || task.ProposalDigest != proposal.Digest || proposal.WorkbenchContextRef != task.WorkbenchContextRef {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	history, command, err := a.store.HistoryForCommand(ctx, owner, source.CommandKey)
	if err != nil || !command.MatchesDirectContentProposal(proposal) || command.ProposalID != proposal.ID || command.MemberID != source.MemberID ||
		command.ScopeRef() != task.WorkbenchContextRef || command.SourceSequence != 1 || len(history) != 1 {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	work, err := command.ProductTaskContext(history)
	if err != nil {
		return contentVerificationOriginal{}, err
	}
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil || !proposal.MatchesRequest(request) ||
		request.Key != task.ExecutionRequestKey || !request.ManualReviewOnly || !request.ScheduledSource.Absent() ||
		request.Binding.ContextKind != "own_product" || request.Binding.ProductKey != source.ProductKey ||
		request.Binding.CatalogVersion != source.ProductVersion || a.agent.workbenchAuthorizeBinding(ctx, identity, request.Binding) != nil {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	selection := request.ContentSelection
	direct, valid := command.WorkScope.DirectSelection()
	if !valid || selection != direct || !selection.ReadyForDirectGeneration() {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	work.DirectContentSelection = &selection
	original, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	if err != nil || original.EstimateApproval != source.FrozenDigest {
		return contentVerificationOriginal{}, aiworkbench.ErrProposalStale
	}
	return contentVerificationOriginal{request: request, proposal: proposal, model: original, work: work}, nil
}

func (a *productAgentApplication) previewContentVerificationRisk(ctx context.Context, estimate aicapability.TextEstimate) error {
	repo, err := resourceadapter.NewGormRepository(a.config.PointAccountingDB, resourceadapter.TransactionConfig{})
	if err != nil {
		return err
	}
	return repo.PreviewEstimatedTextRisk(ctx, estimate)
}
