package httpapi

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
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
	task, err := a.store.GetTask(ctx, c.Scope, grant.TaskID)
	if err != nil || task.ConversationID != c.ID || task.SourceMessageID != grant.MessageID || task.Kind != aiworkbench.ContentTaskKind ||
		task.WorkbenchContextRef.CommandKey != grant.CommandKey || task.ScheduledOccurrenceID != "" {
		return nil
	}
	proposal, err := a.store.GetProposal(ctx, c.Scope, task.ProposalID)
	if err != nil || task.ProposalDigest != proposal.Digest || proposal.WorkbenchContextRef != task.WorkbenchContextRef {
		return nil
	}
	history, command, err := a.store.HistoryForCommand(ctx, c.Scope, grant.CommandKey)
	if err != nil || !command.DirectContentAccepted() || command.ProposalID != proposal.ID || command.MemberID != projectStep.MemberID ||
		command.ScopeRef() != task.WorkbenchContextRef || command.SourceSequence != 1 || len(history) != 1 {
		return nil
	}
	work, err := command.ProductTaskContext(history)
	if err != nil {
		return nil
	}
	var request agent.Request
	if json.Unmarshal(task.ExecutionRequest, &request) != nil || !proposal.MatchesRequest(request) ||
		request.Key != task.ExecutionRequestKey || !request.ManualReviewOnly || !request.ScheduledSource.Absent() ||
		request.Binding.ContextKind != "own_product" || request.Binding.ProductKey != grant.ProductKey ||
		request.Binding.CatalogVersion != grant.ProductVersion || a.agent.workbenchAuthorizeBinding(ctx, identity, request.Binding) != nil {
		return nil
	}
	selection := request.ContentSelection
	direct, valid := command.WorkScope.DirectSelection()
	if !valid || selection != direct || !selection.ReadyForDirectGeneration() {
		return nil
	}
	work.DirectContentSelection = &selection
	original, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	if err != nil || original.EstimateApproval != grant.FrozenDigest {
		return nil
	}
	current, capacity, err := a.agent.directContentRoute(ctx, c.Scope.OrganizationID)
	if err != nil || current != original.Profile || capacity != original.FrozenExecutionBudget.Capacity {
		return nil
	}
	actor := agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: identity.EffectiveMemberID}
	_, _, evidence, err := a.agent.estimateContentDecision(ctx, actor, request.Binding, selection, proposal.GoalSummary, work, original, request.Limits)
	if err != nil {
		return nil
	}
	source := qualified.BailianContentVerificationSource{
		OrganizationID: actor.OrganizationID, ActorID: actor.ActorID, MemberID: actor.MemberID,
		ProjectID: projectStep.ProjectID, ProjectRevision: project.Revision, RoundID: projectStep.RoundID, StepID: projectStep.StepID,
		StepVersion: projectStep.Version, ConversationID: c.ID, MessageID: task.SourceMessageID, CommandKey: command.IdempotencyKey,
		TaskID: task.ID, ProductKey: request.Binding.ProductKey, ProductVersion: request.Binding.CatalogVersion, FrozenDigest: original.EstimateApproval,
	}
	model, err := platform.PreviewBailianContentVerification(ctx, source, original)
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
	quote, err := texteino.QuoteEstimatedInitialContent(actor, request.Binding, model.Profile, selection, proposal.GoalSummary, work, evidence, budget)
	if err != nil {
		return nil
	}
	repo, err := resourceadapter.NewGormRepository(a.agent.config.PointAccountingDB, resourceadapter.TransactionConfig{})
	if err != nil || repo.PreviewEstimatedTextRisk(ctx, quote.Estimate) != nil {
		return nil
	}
	return &contentVerificationQuote{EstimatedMicropoints: quote.Estimate.EstimatedMicropoints,
		MaximumMicropoints: quote.Estimate.CustomerMicropoints, MaximumOutputTokens: quote.Estimate.OutputLimit}
}
