package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

func (a *projectSources) CheckProjectExecution(ctx context.Context, scope pc.Scope, project pc.Project) (string, error) {
	ctx, id, err := a.fresh(ctx, scope)
	if err != nil {
		return "", err
	}
	if !a.chat.admittedOrganization(scope.OrganizationID) || !a.chat.agent.workbenchKind(aiworkbench.ContentTaskKind) ||
		!authz.AllowedOrganization(ctx, a.policy, id.UserID, id.TenantID, id.Roles, authz.PermissionWorkbenchChatUse) ||
		!authz.AllowedOrganization(ctx, a.policy, id.UserID, id.TenantID, id.Roles, authz.PermissionWorkbenchTaskRead) {
		return "", pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	if _, _, err := a.chat.scopes.reader.Preview(ctx, owner, aiworkbench.ScopeSelection{Kind: "project", ProjectID: project.ID}); err != nil {
		return "", pc.ErrUnavailable
	}
	return id.EffectiveMemberID, nil
}

func (a *projectSources) OpenProjectStep(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) (string, error) {
	member, err := a.CheckProjectExecution(ctx, scope, project)
	if err != nil {
		return "", err
	}
	if round.MemberID != member {
		return "", pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	selection := aiworkbench.ScopeSelection{Kind: "project", ProjectID: project.ID}
	view, _, err := a.chat.scopes.reader.Preview(ctx, owner, selection)
	if err != nil {
		return "", pc.ErrUnavailable
	}
	key := uuid.NewSHA1(uuid.MustParse(step.ID), []byte("project-step-conversation:"+strconv.FormatUint(step.Version, 10))).String()
	conversation, _, err := a.chat.store.CreateProjectStep(ctx, owner, key,
		aiworkbench.CreateInput{MemberID: member, Selection: &selection},
		view.Scope, aiworkbench.ProjectStep{ProjectID: project.ID, RoundID: round.ID, StepID: step.ID, MemberID: member, Version: step.Version})
	if err != nil {
		return "", pc.ErrUnavailable
	}
	if conversation.BusinessScope == nil || *conversation.BusinessScope != view.Scope {
		return "", pc.ErrExecutionOrder
	}
	return "/workbench/ai/chat/" + conversation.ID, nil
}

func projectStepApproval(project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) aiworkbench.ProjectStepConfirmation {
	intent := step.Intent
	return aiworkbench.ProjectStepConfirmation{
		Step:           aiworkbench.ProjectStep{ProjectID: project.ID, RoundID: round.ID, StepID: step.ID, MemberID: round.MemberID, Version: step.Version},
		ConversationID: intent.ConversationID, ProposalID: intent.ProposalID, ProposalDigest: intent.ProposalDigest, Key: intent.Key,
	}
}

func (a *projectSources) ReadProjectStepTask(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) (pc.StepTask, error) {
	ctx, id, err := a.fresh(ctx, scope)
	if err != nil || id.EffectiveMemberID != round.MemberID || !a.chat.admittedOrganization(scope.OrganizationID) ||
		!authz.AllowedOrganization(ctx, a.policy, id.UserID, id.TenantID, id.Roles, authz.PermissionWorkbenchTaskRead) {
		return pc.StepTask{}, pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	intent := step.Intent
	task, found, err := a.chat.store.LookupProposalTask(ctx, owner, intent.ConversationID, intent.ProposalID)
	if err != nil {
		return pc.StepTask{}, pc.ErrUnavailable
	}
	if !found {
		return pc.StepTask{}, nil
	}
	if task.ExecutionRequestKey != intent.Key || task.ProposalDigest != intent.ProposalDigest {
		return pc.StepTask{}, pc.ErrUnavailable
	}
	view, err := a.chat.taskView(ctx, owner, task, false)
	if err != nil || view.ScopeUnavailable || view.HistoryUnavailable {
		return pc.StepTask{}, pc.ErrUnavailable
	}
	result := pc.StepTask{ID: task.ID, State: string(view.State), Reason: view.Reason, Href: "/workbench/ai/tasks/" + task.ID, Unavailable: !view.ProjectionAvailable}
	if view.ReviewState == "applied" && view.ReviewID != "" && view.ProductDetailsAvailable && view.ProjectionAvailable {
		result.Applied, result.ResultHref = true, result.Href
	}
	if round.State == pc.RoundActive && !round.NeedsConfirmation && !project.Archived &&
		task.Kind == aiworkbench.ContentTaskKind && result.State == string(aiworkbench.TaskError) &&
		result.Reason == string(agent.StopInvalidOutput) && !result.Unavailable {
		projection, err := a.chat.taskProjectionReader().Read(ctx, owner, task)
		if err == nil && projection.Run != nil && projection.Review.State == "" && projection.Review.ID == "" {
			result.CanRetry = a.settledProjectOutputFailure(ctx, scope, round.MemberID, projection.Run.State)
		}
	}
	return result, nil
}

func (a *projectSources) settledProjectOutputFailure(ctx context.Context, scope pc.Scope, member string, state agent.State) bool {
	if state.Phase != agent.Stopped || state.StopReason != agent.StopInvalidOutput || state.PendingInvocationID != "" ||
		state.DomainProposal != nil || len(state.Candidate.Changes) != 0 ||
		state.Validation != nil && state.Validation.Valid {
		return false
	}
	failed := false
	for _, observation := range state.History {
		if observation.InvocationID == "" || observation.NotDispatched || observation.Tool.ID != "" {
			continue
		}
		fact, settled := a.settledProjectInvocation(ctx, scope, member, state.RunID, observation.InvocationID)
		if !settled || fact.Operation != aicapability.OperationProductContentDecision || observation.ObservedUsage == nil ||
			!observation.ObservedUsage.Known || !fact.UsageKnown {
			return false
		}
		failed = failed || fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.ErrorCategory == aicapability.ErrorStructuredOutputInvalid
	}
	return failed
}

func (a *projectSources) projectStepStop(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep, stop bool) (*agent.State, error) {
	ctx, id, err := a.fresh(ctx, scope)
	if err != nil || id.EffectiveMemberID != round.MemberID || !a.chat.admittedOrganization(scope.OrganizationID) ||
		!authz.AllowedOrganization(ctx, a.policy, id.UserID, id.TenantID, id.Roles, pc.PermissionManage) {
		return nil, pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	readSeal := a.chat.store.ReadProjectStepSeal
	readStop := a.chat.agent.store.ReadProjectExecutionStop
	if stop {
		readSeal, readStop = a.chat.store.SealProjectStep, a.chat.agent.store.StopProjectExecution
	}
	seal, err := readSeal(ctx, owner, projectStepApproval(project, round, step))
	if err != nil {
		return nil, pc.ErrUnavailable
	}
	if seal.Sealed && seal.Task == nil {
		return nil, nil
	}
	if seal.Task == nil {
		return nil, pc.ErrUnavailable
	}
	var request agent.Request
	if json.Unmarshal(seal.Task.ExecutionRequest, &request) != nil || request.Key != seal.Task.ExecutionRequestKey ||
		a.chat.agent.workbenchAuthorizeBinding(ctx, id, request.Binding) != nil {
		return nil, pc.ErrUnavailable
	}
	proof, err := readStop(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request)
	if err != nil || proof.StoppedAt.IsZero() {
		return nil, pc.ErrUnavailable
	}
	return proof.Run, nil
}

func (a *projectSources) StopProjectStep(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) error {
	_, err := a.projectStepStop(ctx, scope, project, round, step, true)
	return err
}

func (a *projectSources) SealReplacedProjectProposal(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep, next pc.StepIntent) error {
	if step.Intent.ConversationID != next.ConversationID || step.Intent.ProposalID == next.ProposalID {
		return pc.ErrExecutionOrder
	}
	ctx, member, err := a.fresh(ctx, scope)
	if err != nil || member.EffectiveMemberID != round.MemberID {
		return pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	prior, err := a.chat.store.GetProposal(ctx, owner, step.Intent.ProposalID)
	if err != nil {
		return pc.ErrUnavailable
	}
	replacement, err := a.chat.store.GetProposal(ctx, owner, next.ProposalID)
	if err != nil {
		return pc.ErrUnavailable
	}
	if prior.ConversationID != next.ConversationID || replacement.ConversationID != next.ConversationID ||
		replacement.Digest != next.ProposalDigest || replacement.SourceSequence <= prior.SourceSequence {
		return pc.ErrExecutionOrder
	}
	sealed, err := a.chat.store.SealProjectStep(ctx, owner, projectStepApproval(project, round, step))
	if err != nil {
		return pc.ErrUnavailable
	}
	if !sealed.Sealed || sealed.Task != nil {
		return pc.ErrExecutionOrder
	}
	return nil
}

func (a *projectSources) SealStaleProjectProposal(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) (bool, error) {
	ctx, member, err := a.fresh(ctx, scope)
	if err != nil || member.EffectiveMemberID != round.MemberID {
		return false, pc.ErrForbidden
	}
	owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
	intent := step.Intent
	task, found, err := a.chat.store.LookupProposalTask(ctx, owner, intent.ConversationID, intent.ProposalID)
	if err != nil || found && (task.ExecutionRequestKey != intent.Key || task.ProposalDigest != intent.ProposalDigest) {
		return false, pc.ErrUnavailable
	}
	if found {
		return false, nil
	}
	proposal, err := a.chat.store.GetProposal(ctx, owner, intent.ProposalID)
	if err != nil || proposal.ConversationID != intent.ConversationID || proposal.Digest != intent.ProposalDigest {
		return false, pc.ErrUnavailable
	}
	if _, err := a.chat.authorizedFrozenScope(ctx, owner, proposal.WorkbenchContextRef, true); err == nil {
		return false, nil
	} else if !errors.Is(err, aiworkbench.ErrProposalStale) {
		return false, pc.ErrUnavailable
	}
	seal, err := a.chat.store.SealProjectStep(ctx, owner, projectStepApproval(project, round, step))
	if err != nil || !seal.Sealed && seal.Task == nil {
		return false, pc.ErrUnavailable
	}
	return seal.Sealed && seal.Task == nil, nil
}

func (a *projectSources) ProjectStepSettled(ctx context.Context, scope pc.Scope, project pc.Project, round pc.ExecutionRound, step pc.ExecutionStep) (bool, error) {
	var state *agent.State
	if round.State == pc.RoundStopped {
		var err error
		state, err = a.projectStepStop(ctx, scope, project, round, step, false)
		if err != nil || state == nil {
			return state == nil && err == nil, err
		}
	} else {
		ctx, _, err := a.fresh(ctx, scope)
		if err != nil {
			return false, err
		}
		owner := aiworkbench.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
		intent := step.Intent
		task, found, err := a.chat.store.LookupProposalTask(ctx, owner, intent.ConversationID, intent.ProposalID)
		if err != nil || !found || task.ExecutionRequestKey != intent.Key || task.ProposalDigest != intent.ProposalDigest {
			return false, pc.ErrUnavailable
		}
		projection, err := a.chat.taskProjectionReader().Read(ctx, owner, task)
		if err != nil || projection.Run == nil || projection.Review.State != "applied" {
			return false, pc.ErrUnavailable
		}
		state = &projection.Run.State
	}
	if state.Phase == agent.Running || state.StopReason == agent.StopExecutionOutcomeUnknown {
		return false, nil
	}
	if state.Phase == agent.HumanReviewRequired {
		// This Run can still have an approval or Apply in flight. Only a terminal
		// original Review releases it, with an exact receipt for applied content.
		view, found, err := a.chat.agent.reviews.FindAgentReview(ctx, state.RunID)
		if err != nil || !found || review.ValidateView(view) != nil {
			return false, nil
		}
		if view.State != "rejected" && (view.State != "applied" || view.Receipt == nil) {
			return false, nil
		}
	}
	verifiedModelCalls := 0
	verifiedPending := state.PendingInvocationID == ""
	for _, observation := range state.History {
		if observation.InvocationID == "" {
			continue
		}
		if observation.Tool.ID != "" {
			// The registered content agent's tools read existing product evidence.
			continue
		}
		if !observation.NotDispatched {
			if _, settled := a.settledProjectInvocation(ctx, scope, round.MemberID, state.RunID, observation.InvocationID); !settled {
				return false, nil
			}
		}
		verifiedModelCalls++
		verifiedPending = verifiedPending || observation.InvocationID == state.PendingInvocationID
	}
	if state.StopReason == agent.StopModelUnknown || state.StopReason == agent.StopUsageUnknown {
		return verifiedPending && verifiedModelCalls > 0, nil
	}
	return verifiedPending, nil
}

func (a *projectSources) settledProjectInvocation(ctx context.Context, scope pc.Scope, member, runID, invocationID string) (aicapability.InvocationRecord, bool) {
	if a.chat.agent.config.Ledger == nil {
		return aicapability.InvocationRecord{}, false
	}
	fact, err := a.chat.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, invocationID)
	if err != nil || fact.TenantID != scope.OrganizationID || fact.UserID != scope.ActorID || fact.MemberID != member ||
		fact.AgentRunID != runID || fact.InvocationID != invocationID || fact.FinishedAt.IsZero() {
		return aicapability.InvocationRecord{}, false
	}
	if fact.BillingMode == aicapability.ModelUsageOnly {
		return fact, fact.UsageKnown && (fact.Outcome == aicapability.InvocationSucceeded || fact.Outcome == aicapability.InvocationUsageObservedFailed)
	}
	return fact, a.chat.agent.points != nil && a.chat.agent.points.ConfirmModelInvocationSettlement(ctx, scope.OrganizationID, invocationID, runID) == nil
}

func (a *aiWorkbenchApplication) authorizeProjectProposal(ctx context.Context, owner aiworkbench.Scope, proposal aiworkbench.ExecutionProposal, key string) (context.Context, error) {
	if proposal.WorkbenchContextRef.Absent() {
		return ctx, nil
	}
	step, managed, err := a.store.ProjectStepForConversation(ctx, owner, proposal.ConversationID)
	if err != nil || !managed {
		return ctx, err
	}
	if a.projectExecution == nil || proposal.Kind != aiworkbench.ContentTaskKind {
		return ctx, aiworkbench.ErrProjectStepApprovalRequired
	}
	if _, found, err := a.store.LookupTask(ctx, owner, proposal.ConversationID, proposal.ID, key); err != nil || found {
		return ctx, err
	}
	if _, err := a.authorizedFrozenScope(ctx, owner, proposal.WorkbenchContextRef, true); err != nil {
		return ctx, aiworkbench.ErrProposalStale
	}
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || id.EffectiveMemberID != step.MemberID {
		return ctx, review.ErrForbidden
	}
	approval := aiworkbench.ProjectStepConfirmation{Step: step, ConversationID: proposal.ConversationID,
		ProposalID: proposal.ID, ProposalDigest: proposal.Digest, Key: key}
	err = a.projectExecution.AcceptProjectStep(ctx, pc.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, pc.StepAdmission{
		ProjectID: step.ProjectID, RoundID: step.RoundID, MemberID: step.MemberID, Version: step.Version,
		StepIntent: pc.StepIntent{StepID: step.StepID, ConversationID: proposal.ConversationID, ProposalID: proposal.ID, ProposalDigest: proposal.Digest, Key: key},
	})
	switch {
	case errors.Is(err, pc.ErrForbidden), errors.Is(err, pc.ErrNotFound):
		return ctx, review.ErrForbidden
	case errors.Is(err, pc.ErrRevision), errors.Is(err, pc.ErrExecutionOrder), errors.Is(err, pc.ErrArchived):
		return ctx, aiworkbench.ErrProjectStepApprovalRequired
	case err != nil:
		return ctx, err
	}
	return aiworkbench.WithProjectStepConfirmation(ctx, approval), nil
}

func (a *aiWorkbenchApplication) checkProjectStepPlanning(ctx context.Context, frozen *aiworkbench.FrozenScope) (bool, error) {
	if a == nil || a.store == nil || a.projectExecution == nil || frozen == nil || frozen.Scope.Kind != "project" {
		return false, nil
	}
	step, managed, err := a.store.ProjectStepForConversation(ctx, frozen.Owner, frozen.ConversationID)
	if err != nil || !managed {
		return false, err
	}
	if step.ProjectID != frozen.Scope.ProjectID || step.MemberID != frozen.MemberID {
		return false, aiworkbench.ErrProjectStepApprovalRequired
	}
	err = a.projectExecution.CheckProjectStepPlanning(ctx, pc.Scope{
		OrganizationID: frozen.Owner.OrganizationID, ActorID: frozen.Owner.ActorID,
	}, pc.StepAdmission{ProjectID: step.ProjectID, RoundID: step.RoundID, MemberID: step.MemberID,
		Version: step.Version, StepIntent: pc.StepIntent{StepID: step.StepID}})
	if errors.Is(err, pc.ErrExecutionOrder) || errors.Is(err, pc.ErrArchived) {
		return false, aiworkbench.ErrProjectStepApprovalRequired
	}
	return err == nil, err
}
