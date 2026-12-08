package httpapi

import (
	"context"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

type workbenchTextFailureFeedback struct {
	Reason       string `json:"reason"`
	PointsStatus string `json:"pointsStatus"`
	Micropoints  string `json:"micropoints,omitempty"`
}

type workbenchEstimatedUsage struct {
	Tokens             int    `json:"tokens"`
	ChargedMicropoints string `json:"chargedMicropoints"`
}

func (a *aiWorkbenchApplication) estimatedUsage(ctx context.Context, identity authidentity.AuthenticatedIdentity, invocationID string,
	operation aicapability.Operation, runID, inputHash string) *workbenchEstimatedUsage {
	if a.agent == nil || a.agent.points == nil || a.agent.config.Ledger == nil {
		return nil
	}
	fact, err := a.agent.config.Ledger.ReadModelInvocation(ctx, identity.TenantID, invocationID)
	if err != nil || !usageInvocationOwnedBy(fact, identity) || fact.InvocationID != invocationID ||
		fact.Operation != operation || fact.AgentRunID != runID || inputHash != "" && fact.InputHash != inputHash ||
		fact.TextEstimate == (aicapability.TextEstimate{}) || !fact.UsageKnown {
		return nil
	}
	receipt, err := a.agent.points.ReadTextFailurePointReceipt(ctx, fact)
	if err != nil {
		return nil
	}
	return &workbenchEstimatedUsage{Tokens: fact.TotalTokens, ChargedMicropoints: strconv.FormatInt(receipt.Micropoints, 10)}
}

type workbenchMessageFailure struct {
	MessageID string                        `json:"messageId"`
	Feedback  *workbenchTextFailureFeedback `json:"feedback"`
}

func (a *aiWorkbenchApplication) latestPlanningFailure(ctx context.Context, scope aiworkbench.Scope, messages []aiworkbench.Message) *workbenchMessageFailure {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.EffectiveMemberID == "" || a.agent == nil {
		return nil
	}
	for index := len(messages) - 1; index >= 0; index-- {
		message := messages[index]
		if message.Author != aiworkbench.AuthorUser {
			continue
		}
		command, err := a.store.PlanningFailureForMessage(ctx, scope, message, identity.EffectiveMemberID)
		if err != nil {
			return nil
		}
		if feedback := a.planningFailureFeedback(ctx, scope, command); feedback != nil {
			return &workbenchMessageFailure{MessageID: message.ID, Feedback: feedback}
		}
		return nil
	}
	return nil
}

func (a *aiWorkbenchApplication) planningFailureFeedback(ctx context.Context, scope aiworkbench.Scope, command aiworkbench.PlanningCommand) *workbenchTextFailureFeedback {
	switch command.State {
	case aiworkbench.PlanningFailedBeforeDispatch, aiworkbench.PlanningInvalidOutput, aiworkbench.PlanningUnknown:
	default:
		return nil
	}
	snapshot, snapshotErr := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	model := snapshot.Profile
	if a.agent == nil || a.agent.config.Ledger == nil || command.Scope != scope || command.WorkScope.TaskSelection == nil ||
		command.PlannerInvocationID == "" || command.InputHash == "" || command.SourceSequence == 0 ||
		snapshotErr != nil || !(model.ProductTextFailureFeedback() || model.IsRetiredProjectSellingPointsPlan()) {
		return nil
	}
	identity, err := a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatRead)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID != command.MemberID {
		return nil
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	if command.FrozenScope == nil || a.productHistoryUnavailable(ctx, scope, command.ConversationID, command.SourceSequence) {
		return nil
	}
	if _, err := a.authorizedFrozenScope(ctx, scope, command.ScopeRef(), false); err != nil {
		return nil
	}
	pending := command.State == aiworkbench.PlanningUnknown
	fact, err := a.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, command.PlannerInvocationID)
	if err != nil {
		if pending {
			return a.pendingTextFailureFeedback(ctx, aicapability.InvocationRecord{})
		}
		return nil
	}
	if !usageInvocationOwnedBy(fact, identity) || fact.InvocationID != command.PlannerInvocationID ||
		fact.InputHash != command.InputHash || fact.Operation != aicapability.OperationAIWorkbenchChatPlan ||
		fact.AgentRunID != "" || fact.BusinessTaskID != "" {
		return nil
	}
	if pending {
		return a.pendingTextFailureFeedback(ctx, fact)
	}
	if command.State == aiworkbench.PlanningFailedBeforeDispatch && !fact.NotSent() ||
		command.State == aiworkbench.PlanningInvalidOutput && fact.Outcome != aicapability.InvocationUsageObservedFailed {
		return nil
	}
	return a.textFailureFeedback(ctx, fact)
}

func (a *aiWorkbenchApplication) sellingPointsFailureFeedback(ctx context.Context, scope aiworkbench.Scope, state agent.State, member string) *workbenchTextFailureFeedback {
	if a.agent == nil || a.agent.config.Ledger == nil || !(agentconfig.IsBailianProjectSellingPointsPrompt(state.Request.PromptVersion) || agentconfig.SharedProjectSellingPoints(state.Request)) ||
		state.Scope != (agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}) {
		return nil
	}
	identity, err := a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchTaskRead)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID != member ||
		a.agent.workbenchAuthorizeBinding(ctx, identity, state.Request.Binding) != nil {
		return nil
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	invocationID := ""
	for _, observation := range state.History {
		if observation.InvocationID == "" || observation.Tool.ID != "" {
			continue
		}
		if invocationID != "" {
			return nil
		}
		invocationID = observation.InvocationID
	}
	if state.StopReason == agent.StopContentInputLimit && invocationID == "" && state.PendingInvocationID == "" {
		return &workbenchTextFailureFeedback{Reason: "input_too_large", PointsStatus: "not_charged"}
	}
	if invocationID == "" || state.PendingInvocationID != "" && state.PendingInvocationID != invocationID {
		return nil
	}
	pending := state.StopReason == agent.StopUsageUnknown || state.StopReason == agent.StopModelUnknown || state.StopReason == agent.StopExecutionOutcomeUnknown
	fact, err := a.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, invocationID)
	if err != nil {
		if pending {
			return a.pendingTextFailureFeedback(ctx, aicapability.InvocationRecord{})
		}
		return nil
	}
	if !usageInvocationOwnedBy(fact, identity) || fact.InvocationID != invocationID ||
		fact.AgentRunID != state.RunID || fact.Operation != aicapability.OperationProductContentDecision {
		return nil
	}
	if pending {
		return a.pendingTextFailureFeedback(ctx, fact)
	}
	return a.textFailureFeedback(ctx, fact)
}

func (a *aiWorkbenchApplication) pendingTextFailureFeedback(ctx context.Context, fact aicapability.InvocationRecord) *workbenchTextFailureFeedback {
	feedback := &workbenchTextFailureFeedback{Reason: "outcome_pending", PointsStatus: "pending"}
	if fact.InvocationID != "" {
		a.readTextFailurePoints(ctx, fact, feedback)
	}
	return feedback
}

func (a *aiWorkbenchApplication) textFailureFeedback(ctx context.Context, fact aicapability.InvocationRecord) *workbenchTextFailureFeedback {
	feedback := workbenchTextFailureFeedback{PointsStatus: "pending"}
	switch {
	case fact.NotSent():
		feedback.Reason = "not_sent"
		switch fact.ErrorCategory {
		case aicapability.ErrorMemberPointLimit:
			feedback.Reason = "member_points"
		case aicapability.ErrorOrganizationPointBalance:
			feedback.Reason = "organization_points"
		}
	case fact.Outcome == aicapability.InvocationUsageObservedFailed && fact.ErrorCategory == aicapability.ErrorStructuredOutputInvalid && fact.UsageKnown:
		feedback.Reason = "output_unavailable"
		switch fact.ErrorCode {
		case aicapability.TextOutputLimitCode:
			feedback.Reason = "output_limit"
		case aicapability.TextOutputEmptyCode:
			feedback.Reason = "output_empty"
		case aicapability.TextOutputFormatInvalidCode:
			feedback.Reason = "output_format"
		}
	default:
		return nil
	}
	a.readTextFailurePoints(ctx, fact, &feedback)
	return &feedback
}

func (a *aiWorkbenchApplication) readTextFailurePoints(ctx context.Context, fact aicapability.InvocationRecord, feedback *workbenchTextFailureFeedback) {
	if fact.BillingMode == aicapability.ModelUsageOnly {
		if fact.UsageKnown {
			feedback.PointsStatus = "provider_usage"
		}
	} else if a.agent.points != nil {
		if receipt, err := a.agent.points.ReadTextFailurePointReceipt(ctx, fact); err == nil {
			switch receipt.State {
			case string(orgresource.ReservationReleased):
				feedback.PointsStatus = "not_charged"
			case string(orgresource.ReservationCommitted):
				feedback.PointsStatus = "charged"
				feedback.Micropoints = strconv.FormatInt(receipt.Micropoints, 10)
			}
		}
	}
}
