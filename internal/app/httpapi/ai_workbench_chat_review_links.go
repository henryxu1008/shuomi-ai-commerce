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
	ReviewID           string `json:"reviewId,omitempty"`
}

func (a *aiWorkbenchApplication) chatContentReviewLinks(ctx context.Context, scope aiworkbench.Scope, conversation string, messages []projectedWorkbenchMessage) map[string][]chatContentReviewLink {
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
	sources, err := a.store.ChatReviewSources(taskCtx, scope, identity.EffectiveMemberID, conversation, assistantIDs)
	if err != nil {
		return nil
	}
	reader := a.taskProjectionReader()
	links := make(map[string][]chatContentReviewLink)
	for _, source := range sources {
		p, task := source.Proposal, source.Task
		if p.Kind != task.Kind || !a.agent.workbenchKind(p.Kind) || taskChatOrigin(task, p) == nil ||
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
		if err != nil {
			continue
		}
		if p.ContentSelection.Description {
			if projection.Run == nil || !p.ContentSelection.DescriptionOnly() && !source.DirectDescription || !p.MatchesRequest(projection.Run.State.Request) {
				continue
			}
			req := projection.Run.State.Request
			expectedBudget := aicapability.WorkbenchTaskBudgetVersion
			if source.DirectDescription {
				expectedBudget = aicapability.WorkbenchDirectContentBudgetVersion
			}
			if !req.ScheduledSource.Absent() || !p.UsesNativeDescriptionExecution() && req.BudgetVersion != expectedBudget {
				continue
			}
		}
		if !acquisitionHTTPUUID(projection.Review.ID) {
			// An unreadable review may have metadata but no ID. Only an
			// unreviewed, actionable task on an ordinary own route can submit.
			if projection.Review.ID != "" || projection.Review.State != "" || !projection.CanReview || projection.Run == nil ||
				p.Kind != aiworkbench.ContentTaskKind || p.ContextKind != "own_product" || p.ContentSelection.SEOKeywords {
				continue
			}
			view, err := a.taskView(taskCtx, scope, task, true)
			if err != nil || !view.CanReview || view.ReviewID != "" || view.ReviewState != "" ||
				view.AgentRunID != projection.Run.State.RunID ||
				a.contentReturnRoute(taskCtx, task, p, projection.Run.State.Request, view, identity.EffectiveMemberID) == "" {
				continue
			}
		}
		links[p.AssistantMessageID] = append(links[p.AssistantMessageID], chatContentReviewLink{
			AssistantMessageID: p.AssistantMessageID, ProposalID: p.ID, TaskID: task.ID, ReviewID: projection.Review.ID,
		})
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
			if selection.SEOKeywords || p.ContextKind != "own_product" || p.WorkbenchContextRef.Absent() {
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
