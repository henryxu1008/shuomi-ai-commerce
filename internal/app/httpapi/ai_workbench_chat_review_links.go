package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
)

type chatContentReviewLink struct {
	AssistantMessageID string `json:"assistantMessageId"`
	ProposalID         string `json:"proposalId"`
	TaskID             string `json:"taskId"`
	ReviewID           string `json:"reviewId"`
}

func (a *aiWorkbenchApplication) chatContentReviewLinks(ctx context.Context, scope aiworkbench.Scope, conversation string, messages []projectedWorkbenchMessage) map[string]chatContentReviewLink {
	var assistantIDs []string
	for _, message := range messages {
		if message.Author == aiworkbench.AuthorAssistant && (message.Kind == "" || message.Kind == "TEXT") {
			assistantIDs = append(assistantIDs, message.ID)
		}
	}
	if a.agent == nil || len(assistantIDs) == 0 {
		return nil
	}
	taskCtx, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
	if err != nil {
		return nil
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(taskCtx)
	if !ok {
		return nil
	}
	proposals, err := a.store.ProposalsForAssistantMessages(taskCtx, scope, conversation, assistantIDs)
	if err != nil {
		return nil
	}
	proposalIDs := make([]string, 0, len(proposals))
	for _, proposal := range proposals {
		proposalIDs = append(proposalIDs, proposal.ID)
	}
	tasks, err := a.store.TasksForChatProposals(taskCtx, scope, conversation, proposalIDs)
	if err != nil {
		return nil
	}
	reader := a.taskProjectionReader()
	links := make(map[string]chatContentReviewLink)
	for _, p := range proposals {
		task, ok := tasks[p.ID]
		if !ok || p.Kind != task.Kind || !a.agent.workbenchKind(p.Kind) || taskChatOrigin(task, p) == nil ||
			task.WorkbenchContextRef != p.WorkbenchContextRef || !chatReviewableProposal(p) ||
			a.proposalHistoryUnavailable(taskCtx, scope, p, identity) {
			continue
		}
		if !task.WorkbenchContextRef.Absent() {
			frozen, err := a.authorizedFrozenScope(taskCtx, scope, task.WorkbenchContextRef, false)
			if err != nil {
				continue
			}
			if p.ContentSelection.Description && (!einoplanner.IsGeneralScopeWithoutStore(&frozen) || frozen.Scope.TrialQuoteOnly) {
				continue
			}
			if _, err := a.scopes.reader.View(taskCtx, scope, frozen.Scope); err != nil {
				continue
			}
		}
		projection, err := reader.Read(taskCtx, scope, task)
		if err != nil || !acquisitionHTTPUUID(projection.Review.ID) {
			continue
		}
		if p.ContentSelection.Description {
			if projection.Run == nil || !p.MatchesRequest(projection.Run.State.Request) {
				continue
			}
			req := projection.Run.State.Request
			if !p.UsesNativeDescriptionExecution() && (req.BudgetVersion != aicapability.WorkbenchTaskBudgetVersion || !req.ScheduledSource.Absent()) {
				continue
			}
		}
		links[p.AssistantMessageID] = chatContentReviewLink{
			AssistantMessageID: p.AssistantMessageID, ProposalID: p.ID, TaskID: task.ID, ReviewID: projection.Review.ID,
		}
	}
	return links
}

func chatReviewableProposal(p aiworkbench.ExecutionProposal) bool {
	if p.Kind != aiworkbench.TitleTaskKind && p.Kind != aiworkbench.ContentTaskKind {
		return false
	}
	if p.Kind == aiworkbench.ContentTaskKind {
		selection := p.ContentSelection
		if selection.Description {
			if !selection.DescriptionOnly() || p.ContextKind != "own_product" || p.WorkbenchContextRef.Absent() {
				return false
			}
		} else if !(selection.Title || selection.SellingPoints) || selection.SEOKeywords {
			return false
		}
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	return err == nil && !snapshot.Profile.IsConfirmedChatVerification() &&
		!governed.IsBailianContentVerificationPolicy(snapshot.Profile.AdapterPolicyVersion)
}
