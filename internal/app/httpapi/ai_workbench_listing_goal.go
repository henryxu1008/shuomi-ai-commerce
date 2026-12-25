package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// This endpoint deliberately exposes no autonomous action: read is a projection,
// POST freezes just the identities on the exact verified original USER turn.
func (a *aiWorkbenchApplication) listingGoal(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	chat, message := c.Param("conversation_id"), c.Param("message_id")
	if !acquisitionHTTPUUID(chat) || !acquisitionHTTPUUID(message) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	write := c.Request.Method == http.MethodPost
	cp, lp := authz.PermissionWorkbenchChatRead, authz.PermissionWorkbenchListingRead
	if write {
		cp, lp = authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchListingManage
	}
	ctx, member, err := a.goalAccess(ctx, scope, chat, cp, lp, !write)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	hints, err := a.store.PlainSuggestions(ctx, scope, chat, member, []string{message})
	origin, protected, sourceErr := a.protectedListingEligibility(ctx, scope, chat, message, member)
	if err != nil || sourceErr != nil || !protected && !hints[message].Listing {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	selected, found, err := a.store.ListingGoal(ctx, scope, chat, message, member)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if write {
		if protected {
			if _, e := a.researchListingChoiceAccess(ctx, scope, chat, member); e != nil {
				writeAIWorkbenchError(c, e)
				return
			}
		}
		var in struct {
			ItemID  string `json:"itemId"`
			StoreID string `json:"storeId"`
		}
		key, e := workbenchKey(c)
		if e != nil || workbenchJSONLimit(c, &in, 512) != nil || !acquisitionHTTPUUID(in.ItemID) || !acquisitionHTTPUUID(in.StoreID) {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		want := workstore.ListingGoal{MessageID: message, ItemID: in.ItemID, StoreID: in.StoreID, RequestKey: key}
		if found && selected != want {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		}
		selected = want
	} else if !found {
		workbenchReply(c, http.StatusOK, gin.H{"selected": false})
		return
	}
	if !origin.acceptsItemID(selected.ItemID) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	owner := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}
	facts, err := a.currentMessageListingItem(ctx, scope, owner, selected.ItemID, selected.StoreID)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	if !origin.acceptsItem(facts.item.Item) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	approved, imageErr := a.goalMainApproved(ctx, owner, facts)
	imageState := "missing"
	if approved {
		imageState = "approved"
	} else if imageErr != nil {
		imageState = "unverified"
	}
	var ids = []string{}
	if current, e := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead); e == nil && found {
		ids, err = a.store.ListingGoalChildren(current, scope, chat, message, member)
		if err != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
	}
	// Recheck the principal after reads crossing owners, before writing or
	// disclosing the selection. A revoked or replaced member gets no IDs.
	fresh, m, err := a.goalAccess(ctx, scope, chat, cp, lp, !write)
	if err != nil || m != member {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if len(ids) > 0 {
		if _, e := a.scopeIdentity(fresh, scope, authz.PermissionWorkbenchTaskRead); e != nil {
			ids = []string{}
		}
	}
	if write {
		if protected {
			err = a.store.SelectResearchListingGoal(fresh, scope, chat, member, selected, origin.assistant, func() error {
				f, e := a.researchListingChoiceAccess(fresh, scope, chat, member)
				if e != nil {
					return aiworkbench.ErrNotFound
				}
				current, candidate, e := a.protectedListingEligibility(f, scope, chat, message, member)
				if e != nil || !candidate || !origin.sameProof(current) {
					return aiworkbench.ErrNotFound
				}
				now, e := a.currentMessageListingItem(f, scope, owner, selected.ItemID, selected.StoreID)
				if e != nil {
					return messageListingError(e)
				}
				if !current.acceptsItem(now.item.Item) || now.version != facts.version || now.store.Version != facts.store.Version || now.item.Item.Source != facts.item.Item.Source || now.item.Item.Revision != facts.item.Item.Revision {
					return aiworkbench.ErrProposalStale
				}
				return nil
			})
		} else {
			err = a.store.SelectListingGoal(fresh, scope, chat, member, selected)
		}
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
	}
	workbenchReply(c, http.StatusOK, gin.H{"selected": true, "itemId": selected.ItemID, "storeId": selected.StoreID, "itemVersion": facts.version, "childMessageIds": ids, "mainImageApproved": approved, "mainImageState": imageState})
}
func (a *aiWorkbenchApplication) goalAccess(ctx context.Context, scope aiworkbench.Scope, chat, chatPermission, listingPermission string, allowArchived bool) (context.Context, string, error) {
	if a.messageListings == nil || !a.messageListings.goals {
		return ctx, "", aiworkbench.ErrNotFound
	}
	original, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	ctx, c, member, err := a.checkGeneralConversation(ctx, scope, chat, chatPermission, allowArchived)
	if !ok || err != nil || member != original.EffectiveMemberID || c.BusinessScope.TrialQuoteOnly {
		return ctx, "", aiworkbench.ErrNotFound
	}
	ctx, err = a.scopeIdentity(ctx, scope, listingPermission)
	return ctx, member, err
}
func (a *aiWorkbenchApplication) prepareGoalGap(ctx context.Context, scope aiworkbench.Scope, chat, message, item string) error {
	ctx, member, err := a.goalAccess(ctx, scope, chat, authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchListingManage, false)
	if err != nil {
		return err
	}
	g, ok, err := a.store.ListingGoal(ctx, scope, chat, message, member)
	if err != nil {
		return err
	}
	if !ok || g.ItemID != item {
		return aiworkbench.ErrNotFound
	}
	origin, _, err := a.protectedListingEligibility(ctx, scope, chat, message, member)
	if err != nil {
		return err
	}
	if !origin.acceptsItemID(item) {
		return aiworkbench.ErrNotFound
	}
	facts, err := a.currentMessageListingItem(ctx, scope, collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}, item, g.StoreID)
	if err != nil {
		return messageListingError(err)
	}
	if !origin.acceptsItem(facts.item.Item) {
		return aiworkbench.ErrNotFound
	}
	_, err = a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchListingManage)
	return err
}

func (a *aiWorkbenchApplication) goalMainApproved(ctx context.Context, owner collection.Scope, facts messageListingItemFacts) (bool, error) {
	hasMain, _, err := a.goalMainImageInventory(ctx, owner, facts)
	return hasMain, err
}

// Read both facts from the same product/version inventory. A full gallery
// without a main cannot adopt another photo without dropping an approved one.
func (a *aiWorkbenchApplication) goalMainImageInventory(ctx context.Context, owner collection.Scope, facts messageListingItemFacts) (hasMain, full bool, err error) {
	if a.messageListings.supply.Assets == nil {
		return false, false, aiworkbench.ErrUnavailable
	}
	scope := asset.InventoryScope{TenantID: owner.OrganizationID, ProductKey: facts.item.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: facts.version}
	inv, err := a.messageListings.supply.Assets.GetApprovedInventory(ctx, scope)
	if errors.Is(err, asset.ErrApprovedAssetsNotReady) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if inv.Scope != scope {
		return false, false, aiworkbench.ErrUnavailable
	}
	for _, im := range inv.Assets {
		if im.Role == asset.RoleMain && im.ID != "" {
			hasMain = true
			break
		}
	}
	return hasMain, len(inv.Assets) >= asset.MaxApprovedImages, nil
}
func (a *aiWorkbenchApplication) goalReadyToBind(ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, chat string, current messageListingItemFacts) (*workstore.ListingGoalBindingGuard, error) {
	if a.agent == nil {
		return nil, aiworkbench.ErrUnavailable
	}
	i, err := a.agent.freshIdentity(ctx)
	if err != nil || i.EffectiveMemberID != owner.MemberID || i.UserID != scope.ActorID || i.TenantID != scope.OrganizationID {
		return nil, aiworkbench.ErrNotFound
	}
	source, err := a.agent.ownSource(ctx, i, current.item.Item.ID, nil)
	if err != nil {
		return nil, err
	}
	b := source.Binding
	f := ownSubjectContentFacts(source.Effective.Snapshot)
	if b.CatalogVersion != strconv.FormatUint(current.version, 10) || b.ProductKey != current.item.Item.Source.ProductKey || !f.TitlePresent {
		return nil, aiworkbench.ErrProposalStale
	}
	state, observed, err := a.currentProductGapWork(ctx, scope, chat, owner.MemberID, b)
	if err != nil {
		return nil, err
	}
	if state != gapClear {
		return nil, aiworkbench.ErrProposalStale
	}
	yes, err := a.goalMainApproved(ctx, owner, current)
	if err != nil {
		return nil, err
	}
	if !yes {
		return nil, aiworkbench.ErrProposalStale
	}
	_, err = a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchListingSubmit)
	if err != nil {
		return nil, err
	}
	return &workstore.ListingGoalBindingGuard{Subject: aiworkbench.Subject{Kind: b.ContextKind, ID: b.ContextID, CatalogVersion: b.CatalogVersion, PublicationID: b.PublicationID}, Sources: observed}, nil
}
