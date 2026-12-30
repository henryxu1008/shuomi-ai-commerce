package httpapi

import (
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"strconv"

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

func (a *aiWorkbenchApplication) chatContentReviewLinks(ctx context.Context, scope aiworkbench.Scope, conversation string, messages []projectedWorkbenchMessage) map[string][]chatContentResult {
	var assistantIDs []string
	for _, message := range messages {
		if message.Author == aiworkbench.AuthorAssistant && (message.Kind == "" || message.Kind == "TEXT") {
			assistantIDs = append(assistantIDs, message.ID)
		}
	}
	return a.chatReviewLinksForAssistantIDs(ctx, scope, conversation, assistantIDs)
}

func (a *aiWorkbenchApplication) chatReviewLinksForAssistantIDs(ctx context.Context, scope aiworkbench.Scope, conversation string, assistantIDs []string) map[string][]chatContentResult {
	links, _ := a.readChatReviewLinks(ctx, scope, conversation, assistantIDs)
	return links
}

// Chat shows the authorized subset. Restoring specific versions must also
// distinguish an interrupted authorization read from a changed version.
func (a *aiWorkbenchApplication) readChatReviewLinks(ctx context.Context, scope aiworkbench.Scope, conversation string, assistantIDs []string) (map[string][]chatContentResult, error) {
	if a.agent == nil || len(assistantIDs) == 0 {
		return nil, nil
	}
	taskCtx, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
	if err != nil {
		return nil, reviewHistoryError(err, nil)
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(taskCtx)
	if !ok {
		return nil, nil
	}
	sources, err := a.store.ChatReviewSources(taskCtx, scope, identity.EffectiveMemberID, conversation, assistantIDs)
	if err != nil {
		return nil, reviewHistoryError(err, nil)
	}
	links := make(map[string][]chatContentResult)
	var unavailable error
	failed := func(err error) bool {
		if e := reviewHistoryError(err, nil); e != nil {
			unavailable = e
		}
		return err != nil
	}
	for _, source := range sources {
		p, task := source.Proposal, source.Task
		if p.Kind != task.Kind || !a.agent.workbenchKind(p.Kind) || taskChatOrigin(task, p) == nil ||
			task.WorkbenchContextRef != p.WorkbenchContextRef || !chatReviewableProposal(p) ||
			failed(a.authorizeProposalHistory(taskCtx, scope, p, identity)) {
			continue
		}
		ordinary := false
		if !task.WorkbenchContextRef.Absent() {
			frozen, err := a.authorizedFrozenScope(taskCtx, scope, task.WorkbenchContextRef, false)
			if failed(err) {
				continue
			}
			ordinary = einoplanner.IsGeneralScopeWithoutStore(&frozen) && !frozen.Scope.TrialQuoteOnly
			if p.ContentSelection.Description && !ordinary {
				continue
			}
			if _, err := a.scopes.reader.View(taskCtx, scope, frozen.Scope); failed(err) {
				continue
			}
		}
		var authorized *review.View
		reader := a.taskReaderWithReview(func(r review.View) { authorized = &r })
		projection, err := reader.Read(taskCtx, scope, task)
		if failed(err) {
			continue
		}
		var req agent.Request
		if projection.Run != nil {
			req = projection.Run.State.Request
		} else if json.Unmarshal(task.ExecutionRequest, &req) != nil {
			continue
		}
		if p.ContentSelection.Description {
			if !p.ContentSelection.DescriptionOnly() && !source.DirectDescription || !p.MatchesRequest(req) {
				continue
			}
			expectedBudget := aicapability.WorkbenchTaskBudgetVersion
			if source.DirectDescription {
				expectedBudget = aicapability.WorkbenchDirectContentBudgetVersion
			}
			if !req.ScheduledSource.Absent() || !p.UsesNativeDescriptionExecution() && req.BudgetVersion != expectedBudget {
				continue
			}
		}
		link := chatContentResult{chatContentReviewLink: chatContentReviewLink{
			AssistantMessageID: p.AssistantMessageID, ProposalID: p.ID, TaskID: task.ID, ReviewID: projection.Review.ID,
		}}
		own := ordinary && p.Kind == aiworkbench.ContentTaskKind && p.ContextKind == "own_product" && !p.ContentSelection.SEOKeywords
		if acquisitionHTTPUUID(projection.Review.ID) {
			if own && !failed(a.agent.workbenchAuthorizeBinding(taskCtx, identity, req.Binding)) {
				link.Summary = chatReviewedSummary(p, projection, authorized)
				link.Ordinary = !source.SplitPlan && (!p.ContentSelection.DescriptionOnly() || source.SelectedDescription)
				// Only an authorized, intact single-task receipt connects
				// these publications. The pair is never a write grant.
				if !source.SplitPlan && link.Summary != nil && link.Summary.ReviewState == "applied" {
					before := req.Binding
					receipt := authorized.Receipt
					if receipt.PublicationID != before.PublicationID {
						link.Summary.VersionChange = &chatVersionChange{
							Before: aiworkbench.Subject{Kind: "own_product", ID: before.ContextID, CatalogVersion: before.CatalogVersion, PublicationID: before.PublicationID},
							After:  aiworkbench.Subject{Kind: "own_product", ID: before.ContextID, CatalogVersion: strconv.FormatUint(receipt.ProductVersion, 10), PublicationID: receipt.PublicationID},
						}
					}
				}
			}
		} else {
			// Metadata-only access is not proof of an unreviewed task.
			if !own || projection.Review.ID != "" || projection.Review.State != "" {
				continue
			}
			view, err := a.taskViewWithProjection(taskCtx, scope, task, true, &projection, false)
			if err != nil || !view.ProjectionAvailable || view.ReviewID != "" || view.ReviewState != "" ||
				projection.Run != nil && view.AgentRunID != projection.Run.State.RunID {
				continue
			}
			if route, _ := a.contentReturnRoute(taskCtx, task, p, req, view, identity.EffectiveMemberID); route == "" {
				continue
			}
			link.ProgressOnly = !projection.CanReview || !view.CanReview || projection.Run == nil
			link.Summary = &chatContentSummary{Parameters: p.ContentSelection.WithoutExecutionConstraints(), SellingPointPosition: p.ContentSelection.SellingPointPosition, State: view.State, Reason: chatProgressReason(projection.TaskProjection, view)}
		}
		links[p.AssistantMessageID] = append(links[p.AssistantMessageID], link)
	}
	return links, unavailable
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
