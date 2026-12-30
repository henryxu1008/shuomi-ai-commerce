package httpapi

import (
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// Keep ownership, absence and corrupted history indistinguishable. Only
// exact authorization lookup failures and interruption can cross this boundary.
func reviewHistoryError(err, hidden error) error {
	switch err {
	case sourcing.ErrAccessCheckFailed, collection.ErrAccessCheckFailed, review.ErrAccessCheckFailed:
		return review.ErrAccessCheckFailed
	case sourcing.ErrReadAccessUnavailable, collection.ErrReadAccessUnavailable, review.ErrAccessUnavailable:
		return review.ErrAccessUnavailable
	case context.Canceled, context.DeadlineExceeded:
		return err
	default:
		return hidden
	}
}

func (a *productAgentApplication) authorizeWorkbenchReview(ctx context.Context, execution review.ExecutionProvenance) error {
	if execution.WorkbenchContextRef.Absent() {
		return nil
	}
	if a == nil || a.store == nil {
		return review.ErrUnavailable
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || i.TenantID != execution.Scope.OrganizationID || i.UserID != execution.Scope.ActorID {
		return review.ErrNotFound
	}
	run, found, err := a.store.Lookup(ctx, execution.Scope, execution.Binding, execution.RequestKey)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || !found || run.State.RunID != execution.RunID ||
		run.State.Request.ConfigurationSnapshotRef != execution.Configuration ||
		run.State.Request.WorkbenchContextRef != execution.WorkbenchContextRef {
		return review.ErrNotFound
	}
	_, err = a.workbenchContentContext(ctx, agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID},
		execution.WorkbenchContextRef, execution.RequestKey, execution.Binding, workbenchReviewContext)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return reviewHistoryError(err, review.ErrNotFound)
	}
	return nil
}

type workbenchQuoteKey struct{}
type workbenchQuote struct {
	generationLimits      agent.Limits
	budgetVersion         string
	estimatedTextApproval string
	ref                   agent.WorkbenchContextRef
	key                   string
	binding               agent.Binding
	checkInitialPoints    bool
	sellingPointEvidence  json.RawMessage
	dynamicTextCapacity   aicapability.TextCapacityEvidence
	textAllocationVersion string
	frozenTextBudget      aicapability.TextBudgetRequest
}

type workbenchContentPurpose uint8

const (
	workbenchReadContext workbenchContentPurpose = iota
	workbenchSendContext
	workbenchReviewContext
)

func (a *productAgentApplication) readContentWorkbenchContext(ctx context.Context, identity agent.ExecutionIdentity, ref agent.WorkbenchContextRef, key string, binding agent.Binding, send bool) (any, error) {
	purpose := workbenchReadContext
	if send {
		purpose = workbenchSendContext
	}
	return a.workbenchContentContext(ctx, identity, ref, key, binding, purpose)
}

func (a *productAgentApplication) workbenchContentContext(ctx context.Context, identity agent.ExecutionIdentity, ref agent.WorkbenchContextRef, key string, binding agent.Binding, purpose workbenchContentPurpose) (any, error) {
	if a == nil || a.workbenchScopes == nil {
		return nil, agent.ErrUnavailable
	}
	w := a.workbenchScopes
	owner := aiworkbench.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}
	// T1 quote has not created a Task. Its exact, server-only authorization
	// is never accepted for a send or for subsequent runtime work.
	preview, ok := ctx.Value(workbenchQuoteKey{}).(workbenchQuote)
	if !ok || purpose != workbenchReadContext || preview.ref != ref || preview.key != key || preview.binding != binding {
		task, err := w.store.TaskForExecution(ctx, owner, key)
		if err != nil || task.ScheduledOccurrenceID == "" && task.ConversationID != ref.ConversationID || task.WorkbenchContextRef != ref {
			return nil, agent.ErrUnavailable
		}
		var request agent.Request
		if json.Unmarshal(task.ExecutionRequest, &request) != nil || request.Binding != binding {
			return nil, agent.ErrUnavailable
		}
		if purpose == workbenchSendContext && (ctx.Value(contentVerificationRouteKey{}) != nil || ctx.Value(confirmedChatVerificationKey{}) != nil) {
			ctx, err = a.authorizeContentVerificationRequest(ctx, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, request)
			if err != nil {
				return nil, err
			}
		}
		if purpose != workbenchReadContext && task.ScheduledOccurrenceID == "" {
			step, managed, err := w.store.ProjectStepForConversation(ctx, owner, task.ConversationID)
			if err != nil || managed && (w.projectExecution == nil || step.MemberID != identity.MemberID ||
				w.projectExecution.CheckProjectStepVersion(ctx, pc.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID},
					pc.StepAdmission{ProjectID: step.ProjectID, RoundID: step.RoundID, MemberID: step.MemberID,
						Version: step.Version, StepIntent: pc.StepIntent{StepID: step.StepID}}) != nil) ||
				!managed && (agentconfig.IsBailianProjectSellingPointsPrompt(request.PromptVersion) || agentconfig.SharedProjectSellingPoints(request)) {
				return nil, agent.ErrUnavailable
			}
		}
		// The review reader also asks for the live product proof. Only the
		// model dispatch carries a trial route and requires live trial admission.
		if purpose == workbenchSendContext && ctx.Value(descriptionPilotScopeKey{}) != nil && request.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion {
			if _, err := a.descriptionPilotTaskContext(ctx, agent.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}, request); err != nil {
				return nil, err
			}
		}
		var field *aiworkbench.ExecutionProposal
		if request.RuntimeVersion.UsesNativeContentADK() && task.ScheduledOccurrenceID == "" {
			field, err = w.store.ClaimedListingCopyProposal(ctx, owner, ref, task.ProposalID, task.ProposalDigest, key)
			if err != nil || field != nil && !field.MatchesRequest(request) {
				return nil, agent.ErrUnavailable
			}
		}
		input, err := a.contentWorkbenchInput(ctx, identity, ref, field)
		if work, ok := input.(aiworkbench.ProductTaskContext); ok && work.DirectContentSelection != nil {
			command, readErr := w.store.GetCommand(ctx, owner, ref.CommandKey)
			proposalID := command.ProposalID
			if field != nil {
				proposalID = field.ID
			}
			if readErr != nil || task.ProposalID != proposalID || task.SourceMessageID != command.UserMessageID ||
				request.ContentSelection != *work.DirectContentSelection || !request.ManualReviewOnly ||
				!request.ScheduledSource.Absent() {
				return nil, agent.ErrUnavailable
			}
			if purpose == workbenchSendContext {
				if !request.RuntimeVersion.UsesNativeContentADK() {
					if err := w.checkTaskBudgetStart(ctx, owner, request, false); err != nil {
						return nil, err
					}
				}
				current, err := a.freshIdentity(ctx)
				if err != nil || current.TenantID != identity.OrganizationID || current.UserID != identity.ActorID ||
					current.EffectiveMemberID != identity.MemberID {
					return nil, review.ErrForbidden
				}
				activeBinding, err := a.workbenchCurrentBinding(ctx, current, binding)
				if err != nil || activeBinding != binding {
					return nil, aiworkbench.ErrRevisionMismatch
				}
			}
		}
		return input, err
	}
	return a.authorizedContentWorkbenchInput(ctx, identity, ref)
}

func (a *productAgentApplication) authorizedContentWorkbenchInput(ctx context.Context, identity agent.ExecutionIdentity, ref agent.WorkbenchContextRef) (any, error) {
	return a.contentWorkbenchInput(ctx, identity, ref, nil)
}

func (a *productAgentApplication) contentWorkbenchInput(ctx context.Context, identity agent.ExecutionIdentity, ref agent.WorkbenchContextRef, field *aiworkbench.ExecutionProposal) (any, error) {
	if a == nil || a.workbenchScopes == nil {
		return nil, agent.ErrUnavailable
	}
	w := a.workbenchScopes
	owner := aiworkbench.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}
	f, err := w.authorizedFrozenScope(ctx, owner, ref, false)
	if err != nil || f.MemberID != identity.MemberID {
		return nil, reviewHistoryError(err, agent.ErrUnavailable)
	}
	command, err := w.store.GetCommand(ctx, owner, ref.CommandKey)
	if err != nil || command.ScopeRef() != ref || command.AssistantMessageID == "" {
		return nil, agent.ErrUnavailable
	}
	seq, err := w.store.AssistantSequence(ctx, owner, ref.ConversationID, command.AssistantMessageID)
	if err != nil {
		return nil, agent.ErrUnavailable
	}
	var current authidentity.AuthenticatedIdentity
	if scheduledExecutionContext(ctx) {
		current, err = a.currentAgentIdentity(ctx)
	} else {
		var ok bool
		current, ok = authidentity.AuthenticatedIdentityFromContext(ctx)
		if !ok {
			return nil, agent.ErrUnavailable
		}
	}
	if err != nil || current.TenantID != owner.OrganizationID || current.UserID != owner.ActorID || current.EffectiveMemberID != identity.MemberID {
		return nil, reviewHistoryError(err, agent.ErrUnavailable)
	}
	if err = w.authorizeProductHistory(ctx, owner, ref.ConversationID, seq, current); err != nil {
		return nil, reviewHistoryError(err, agent.ErrUnavailable)
	}
	input, err := w.contentWorkbenchModelInput(ctx, command)
	if err != nil {
		return nil, err
	}
	var proposal aiworkbench.ExecutionProposal
	if field != nil {
		if !command.DirectContentAccepted() || field.Scope != owner || field.WorkbenchContextRef != ref ||
			field.SourceUserMessageID != command.UserMessageID || field.AssistantMessageID != command.AssistantMessageID ||
			field.SourceSequence != command.SourceSequence {
			return nil, agent.ErrUnavailable
		}
		proposal = *field
	} else {
		if !command.DirectContentAccepted() {
			return input, nil
		}
		proposal, err = w.store.GetProposal(ctx, owner, command.ProposalID)
		if err != nil || !command.MatchesDirectContentProposal(proposal) {
			return nil, agent.ErrUnavailable
		}
	}
	work, ok := input.(aiworkbench.ProductTaskContext)
	if !ok {
		return nil, agent.ErrUnavailable
	}
	selection := proposal.ContentSelection
	work.DirectContentSelection = &selection
	if confirmed, ok := ctx.Value(confirmedChatSellingPointsKey{}).(confirmedChatSellingPointsRoute); ok {
		binding := agent.Binding{ContextKind: proposal.ContextKind, ContextID: proposal.OperationID, ProductKey: proposal.ProductKey,
			CatalogVersion: proposal.CatalogVersion, PublicationID: proposal.PublicationID, TargetPlatform: proposal.TargetPlatform}
		model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
		if err != nil || confirmed.identity != identity || confirmed.binding != binding || confirmed.version != model.Version ||
			model.Profile.AdapterPolicyVersion != aicapability.BailianConfirmedChatSellingPointsPolicy || !selection.SellingPointsOnly() {
			return nil, aiworkbench.ErrProposalStale
		}
		version, err := a.checkConfirmedSellingPointEvidence(ctx, identity, binding, selection, model.Version, false)
		if err != nil || version != confirmed.version {
			return nil, aiworkbench.ErrProposalStale
		}
		work.ConfirmedSellingPointEvidence = &a.config.ConfirmedSellingPointScope.Evidence
		work.ConfirmedTrialAttributes = a.config.ConfirmedSellingPointScope.Attributes
	}
	return work, nil
}

func (a *aiWorkbenchApplication) contentWorkbenchModelInput(ctx context.Context, command aiworkbench.PlanningCommand) (any, error) {
	if command.FrozenScope == nil {
		return nil, agent.ErrUnavailable
	}
	if !command.WorkScope.ProductTaskContext {
		return command.FrozenScope.EffectiveModelInput(), nil
	}
	history, stored, err := a.store.HistoryForCommand(ctx, command.Scope, command.IdempotencyKey)
	if err != nil || stored.ScopeRef() != command.ScopeRef() || stored.InputHash != command.InputHash ||
		stored.SourceSequence != command.SourceSequence || stored.UserMessageID != command.UserMessageID {
		return nil, agent.ErrUnavailable
	}
	return stored.ProductTaskContext(history)
}
