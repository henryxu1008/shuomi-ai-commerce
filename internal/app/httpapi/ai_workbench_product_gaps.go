package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

const gapClear = "clear"
const gapOutstanding = "outstanding"
const gapUnverified = "unverified"

func (a *aiWorkbenchApplication) currentProductGapWork(ctx context.Context, scope aiworkbench.Scope, conversation, member string, b agent.Binding) (string, []workstore.ProductGapSource, error) {
	ctx, chat, current, err := a.checkGeneralConversation(ctx, scope, conversation, authz.PermissionWorkbenchChatRead, false)
	if err != nil {
		return "", nil, err
	}
	if current != member || chat.BusinessScope.TrialQuoteOnly {
		return "", nil, aiworkbench.ErrNotFound
	}
	ctx, err = a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
	if err != nil {
		return gapUnverified, nil, nil
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || i.EffectiveMemberID != member {
		return gapUnverified, nil, nil
	}
	subject := aiworkbench.Subject{Kind: b.ContextKind, ID: b.ContextID, CatalogVersion: b.CatalogVersion, PublicationID: b.PublicationID}
	planning, err := a.store.HasOutstandingProductGapPlan(ctx, scope, conversation, subject)
	if err != nil {
		return gapUnverified, nil, nil
	}
	if planning {
		return gapOutstanding, nil, nil
	}
	sources, err := a.store.ProductGapSources(ctx, scope, conversation, subject)
	if err != nil {
		return gapUnverified, nil, nil
	}
	for _, source := range sources {
		p := source.Proposal
		f, err := a.authorizedFrozenScope(ctx, scope, p.WorkbenchContextRef, false)
		if err != nil || f.MemberID != member || p.ProductKey != b.ProductKey {
			return gapUnverified, nil, nil
		}
		if source.Task == nil {
			return gapOutstanding, nil, nil
		}
		t := *source.Task
		if taskChatOrigin(t, p) == nil || t.WorkbenchContextRef != p.WorkbenchContextRef || t.Kind != p.Kind {
			return gapUnverified, nil, nil
		}
		var reviewed *review.View
		v, err := a.taskReaderWithReview(func(r review.View) { reviewed = &r }).Read(ctx, scope, t)
		if err != nil {
			return gapUnverified, nil, nil
		}
		if v.Run == nil {
			// A confirmed task can still be started.
			return gapOutstanding, nil, nil
		}
		if !p.MatchesRequest(v.Run.State.Request) {
			return gapUnverified, nil, nil
		}
		if v.Review.ID != "" || reviewed != nil {
			summary := chatReviewedSummary(p, v, reviewed)
			if summary == nil {
				return gapUnverified, nil, nil
			}
			if summary.ReviewState == "applied" || summary.ReviewState == "rejected" {
				continue
			}
			return gapOutstanding, nil, nil
		}
		if v.Reason == "EXECUTION_OUTCOME_UNKNOWN" {
			return gapUnverified, nil, nil
		}
		if v.Run.State.Phase == agent.Stopped && v.State == aiworkbench.TaskError && v.Reason != "" {
			continue
		}
		return gapOutstanding, nil, nil
	}
	return gapClear, sources, nil
}

// Prepare outside the Workbench transaction. Only clear, terminal sources may
// be carried into T0; a change to their Workbench identities cancels the request.
func (a *aiWorkbenchApplication) prepareProductGapDispatch(ctx context.Context, scope aiworkbench.Scope, conversation string, selection aiworkbench.TaskSelection) ([]workstore.ProductGapSource, error) {
	if a.store == nil || a.agent == nil || selection.Subject.Kind != "own_product" || !selection.Valid() {
		return nil, aiworkbench.ErrInvalid
	}
	i, err := a.agent.freshIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if i.UserID != scope.ActorID || i.EffectiveOrganizationID != scope.OrganizationID {
		return nil, aiworkbench.ErrNotFound
	}
	source, err := a.agent.ownSource(ctx, i, selection.Subject.ID, nil)
	if err != nil {
		return nil, err
	}
	b := source.Binding
	if b.CatalogVersion != selection.Subject.CatalogVersion || b.PublicationID != selection.Subject.PublicationID {
		return nil, aiworkbench.ErrProposalStale
	}
	facts, fields := ownSubjectContentFacts(source.Effective.Snapshot), selection.Parameters
	if fields.Title && facts.TitlePresent || fields.Description && facts.DescriptionPresent || fields.SellingPoints && facts.SellingPointCount > 0 {
		return nil, aiworkbench.ErrProposalStale
	}
	state, sources, err := a.currentProductGapWork(ctx, scope, conversation, i.EffectiveMemberID, b)
	if err != nil {
		return nil, err
	}
	if state != gapClear {
		return nil, aiworkbench.ErrProposalStale
	}
	return sources, nil
}
