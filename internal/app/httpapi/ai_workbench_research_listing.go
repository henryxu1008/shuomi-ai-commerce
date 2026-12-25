package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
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
	a.offerProtectedListing(ctx, scope, chat, member, user, v)
	return v
}

// Keep selection and receipt on the exact original USER message.
func (a *aiWorkbenchApplication) offerProtectedListing(ctx context.Context, scope aiworkbench.Scope, chat, member, user string, v *commerceGoalView) {
	fresh, err := a.researchListingChoiceAccess(ctx, scope, chat, member)
	if err != nil {
		return
	}
	bound, err := a.store.MessageListingsPage(fresh, scope, chat, member, []string{user})
	if _, ok := bound[user]; err == nil && !ok {
		v.DraftSourceMessageID = user
	}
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

// Research permits an explicit own-item choice; a saved native preparation
// permits only the original, proven Collection item.
type savedOwnListingItem struct {
	ItemID string `json:"itemId"`
	Title  string `json:"title"`
}

type protectedListingOrigin struct {
	assistant string
	own       savedOwnListingItem
	source    collection.Source
}

func (o protectedListingOrigin) acceptsItemID(id string) bool {
	return o.own.ItemID == "" || o.own.ItemID == id
}
func (o protectedListingOrigin) acceptsItem(item collection.Item) bool {
	return o.acceptsItemID(item.ID) && (o.own.ItemID == "" || o.source == item.Source)
}
func (o protectedListingOrigin) sameProof(other protectedListingOrigin) bool {
	return o.assistant == other.assistant && o.own.ItemID == other.own.ItemID && o.source == other.source
}

// A fresh read of the exact signed answer and its owner receipt is required
// for a new decision. A protected but unavailable origin is never manual.
func (a *aiWorkbenchApplication) protectedListingEligibility(ctx context.Context, scope aiworkbench.Scope, chat, user, member string) (protectedListingOrigin, bool, error) {
	out := protectedListingOrigin{}
	assistant, candidate, err := a.store.ResearchListingOrigin(ctx, scope, chat, user, member)
	if err != nil || !candidate {
		return out, candidate, err
	}
	if assistant == "" {
		return out, true, aiworkbench.ErrNotFound
	}
	projected := projectedWorkbenchMessage{Message: aiworkbench.Message{ID: assistant}}
	a.projectCommerceGoal(ctx, scope, chat, member, &projected)
	v := projected.CommerceGoal
	if v == nil {
		return out, true, aiworkbench.ErrNotFound
	}
	out.assistant = assistant
	if v.currentListingEvidence {
		if v.OwnPreparation != nil {
			return protectedListingOrigin{}, true, aiworkbench.ErrNotFound
		}
		return out, true, nil
	}
	// The owner view came through the frozen native run and
	// ReadCurrentOwnCreateProof, not a submitted item ID or model prose.
	if own := v.OwnPreparation; own != nil && own.State == "saved" && own.ItemID != "" &&
		own.source.Kind == "own" && own.source.ProductKey != "" && own.source.PublicationID != "" && own.source.Version > 0 {
		out.own = savedOwnListingItem{ItemID: own.ItemID, Title: own.Title}
		out.source = own.source
		return out, true, nil
	}
	return protectedListingOrigin{}, true, aiworkbench.ErrNotFound
}
