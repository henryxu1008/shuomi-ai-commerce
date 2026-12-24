package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// A current, comparable cited sample permits an explicit own-product choice.
// It never translates a research sample or model prose into a collection ID.
func (a *aiWorkbenchApplication) commerceGoalListingView(ctx context.Context, scope aiworkbench.Scope, chat, member, user string, run agent.Record, text string) *commerceGoalView {
	v := &commerceGoalView{Text: text}
	result, ok := goalresult.FromRecord(run)
	if !ok || !goalread.HasComparableSampleCitation(run.State.History, result.Sources) {
		return v
	}
	v.currentListingEvidence = true
	fresh, err := a.researchListingChoiceAccess(ctx, scope, chat, member)
	if err != nil {
		return v
	}
	bound, err := a.store.MessageListingsPage(fresh, scope, chat, member, []string{user})
	if err == nil {
		if _, ok := bound[user]; !ok {
			v.DraftSourceMessageID = user
		}
	}
	return v
}

// Both ends of the same UI action and the actual new selection use these
// same current capabilities. Reading an old receipt is a separate operation.
func (a *aiWorkbenchApplication) researchListingChoiceAccess(ctx context.Context, scope aiworkbench.Scope, chat, member string) (context.Context, error) {
	fresh, current, e := a.goalAccess(ctx, scope, chat, authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchListingManage, false)
	if e != nil || current != member {
		return nil, aiworkbench.ErrNotFound
	}
	return researchChoiceReadPermissions(fresh, func(c context.Context, p string) (context.Context, error) { return a.scopeIdentity(c, scope, p) })
}
func researchChoiceReadPermissions(ctx context.Context, check func(context.Context, string) (context.Context, error)) (context.Context, error) {
	for _, p := range []string{authz.PermissionWorkbenchCollectionRead, authz.PermissionWorkbenchStoreRead} {
		var e error
		ctx, e = check(ctx, p)
		if e != nil {
			return nil, e
		}
	}
	return ctx, nil
}

// A fresh read of the same signed answer is required for a new decision.
// Distinguish non-research sources from protected but currently ineligible
// research sources; otherwise an old answer can downgrade to manual binding.
func (a *aiWorkbenchApplication) researchListingEligibility(ctx context.Context, scope aiworkbench.Scope, chat, user, member string) (string, bool, error) {
	assistant, candidate, err := a.store.ResearchListingOrigin(ctx, scope, chat, user, member)
	if err != nil || !candidate {
		return "", candidate, err
	}
	if assistant == "" {
		return "", true, aiworkbench.ErrNotFound
	}
	projected := projectedWorkbenchMessage{Message: aiworkbench.Message{ID: assistant}}
	a.projectCommerceGoal(ctx, scope, chat, member, &projected)
	if projected.CommerceGoal == nil || !projected.CommerceGoal.currentListingEvidence {
		return "", true, aiworkbench.ErrNotFound
	}
	return assistant, true, nil
}
func (a *aiWorkbenchApplication) requireCurrentResearchListing(ctx context.Context, scope aiworkbench.Scope, chat, user, member string) error {
	_, _, err := a.researchListingEligibility(ctx, scope, chat, user, member)
	return err
}
