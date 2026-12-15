package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func (a *aiWorkbenchApplication) openStoppedShopifyRecheck(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	conversationID := c.Param("conversation_id")
	var in struct {
		PlanID   string `json:"planId"`
		Revision int64  `json:"revision"`
	}
	if !acquisitionHTTPUUID(conversationID) || c.Request.URL.RawQuery != "" || workbenchJSONLimit(c, &in, 512) != nil ||
		!acquisitionHTTPUUID(in.PlanID) || in.Revision < 1 {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if a.messageListings == nil || a.messageListings.contentImages == nil || a.messageListings.contentImages.confirmContentImage == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	ctx, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchListingManage)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	conversation, err := a.store.Get(ctx, scope, conversationID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, allowed := a.authorizedConversation(ctx, scope, conversation); !allowed || !messageListingConversation(conversation) || conversation.Archived {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	i, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	member := i.EffectiveMemberID
	owner := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}
	legacy, err := a.store.ReadListingReference(ctx, scope, conversationID, member)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	ref := legacy.Reference
	if ref.PlanID != in.PlanID || ref.Release != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	id := workstore.StoppedPlanListingMessageID(scope, member, in.PlanID, in.Revision)
	bindings, err := a.store.MessageListingsPage(ctx, scope, conversationID, member, []string{id})
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if saved, ok := bindings[id]; ok {
		if saved.Selection.StoppedPlanID != ref.PlanID || saved.Selection.StoppedPlanRevision != in.Revision ||
			saved.Selection.SourceID != ref.SourceID || saved.Selection.StoreID != ref.StoreID || saved.Selection.ItemID != ref.ItemID {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		}
		workbenchReply(c, http.StatusOK, gin.H{"messageId": id})
		return
	}
	supply := a.messageListings.supply
	facts, err := a.currentMessageListingItem(ctx, scope, owner, ref.ItemID, ref.StoreID)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	source, err := supply.Source(ctx, ref.SourceID)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	if source.ContentChanged || source.Adopted == nil || source.Adopted.Version != facts.version || source.Source.CollectionItemID != facts.item.Item.ID ||
		source.Source.Source != facts.item.Item.Source || source.Source.PreparationID != ref.PreparationID {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	hash, err := supply.CheckStoppedShopifyPlan(ctx, preparation.StoppedShopifyPlanInput{
		PlanID: ref.PlanID, Revision: in.Revision, PreparationID: ref.PreparationID, SourceID: ref.SourceID, StoreID: ref.StoreID, SourceVersion: source.Source.Source.Version})
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	selection := aiworkbench.MessageListingSelection{
		ItemID: ref.ItemID, ItemVersion: facts.version, StoreID: ref.StoreID, StoreVersion: facts.store.Version, SourceID: ref.SourceID,
		StoppedPlanID: ref.PlanID, StoppedPlanRevision: in.Revision, StoppedPlanHash: hash, RecheckedApplyID: source.Adopted.ApplyReceiptID}
	binding, err := a.store.OpenStoppedPlanListing(ctx, scope, conversationID, member, legacy, selection)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"messageId": binding.MessageID})
}

func (a *aiWorkbenchApplication) recheckedMainInventory(ctx context.Context, owner collection.Scope, selection aiworkbench.MessageListingSelection, productKey string) (asset.ApprovedAssetInventory, error) {
	var out asset.ApprovedAssetInventory
	if a.messageListings.contentImages == nil || a.messageListings.contentImages.inventories == nil || a.messageListings.contentImages.approvals == nil || a.messageListings.supply.Assets == nil {
		return out, asset.ErrRepositoryUnavailable
	}
	scope := asset.InventoryScope{TenantID: owner.OrganizationID, ProductKey: productKey, TargetPlatform: "product",
		SourceSnapshotVersion: selection.ItemVersion}
	inventory, err := a.messageListings.contentImages.inventories.ReadImageSetInventory(ctx, scope)
	if err != nil {
		return out, err
	}
	if inventory.ApprovalActionID == "" {
		return out, asset.ErrApprovedAssetsNotReady
	}
	approved, err := a.messageListings.contentImages.approvals.ReadApprovalCommit(ctx, scope.TenantID, inventory.ApprovalActionID)
	if err != nil {
		return out, err
	}
	if approved.TenantID != scope.TenantID || approved.ProductKey != productKey || approved.TargetPlatform != scope.TargetPlatform ||
		approved.SourceSnapshotVersion != scope.SourceSnapshotVersion || approved.ImageSet == nil || approved.ImageSet.ContentImageReuse == nil ||
		approved.ImageSet.Source.ItemID != selection.SourceID || approved.ImageSet.Source.ApplyReceiptID != selection.RecheckedApplyID ||
		len(inventory.Assets) != 1 || len(approved.Assets) != 1 || approved.Assets[0].ID != inventory.Assets[0].ID {
		return out, asset.ErrApprovalConflict
	}
	current, err := a.messageListings.supply.Assets.GetApprovedInventory(ctx, scope)
	if err != nil {
		return out, err
	}
	if current.Scope != scope || len(current.Assets) != 1 || current.Assets[0].ID != inventory.Assets[0].ID {
		return out, asset.ErrApprovalConflict
	}
	return current, nil
}

func (a *aiWorkbenchApplication) confirmRecheckedMainImage(c *gin.Context, ctx context.Context, owner collection.Scope, binding aiworkbench.MessageListingBinding) error {
	selection := binding.Selection
	if selection.StoppedPlanID == "" || a.messageListings.contentImages == nil || a.messageListings.contentImages.confirmContentImage == nil {
		return aiworkbench.ErrNotFound
	}
	var in struct {
		Digest string `json:"digest"`
	}
	if workbenchJSONLimit(c, &in, 512) != nil {
		return aiworkbench.ErrInvalid
	}
	supply := a.messageListings.supply
	target, err := supply.ContentImageTarget(ctx, selection.SourceID, selection.ItemVersion, selection.RecheckedApplyID)
	if err != nil {
		return err
	}
	_, err = a.messageListings.contentImages.confirmContentImage(ctx, owner, collection.StableID("chat-confirm-rechecked-main-image", binding.MessageID), in.Digest, target, supply.CurrentContentImageReuse)
	return err
}

func (a *aiWorkbenchApplication) readRecheckedMain(ctx context.Context, owner collection.Scope, selection aiworkbench.MessageListingSelection, view *messageListingView) {
	view.Rechecked = true
	if view.Stale || view.Draft != nil || view.PlanID != "" || view.TargetStage != nil || a.messageListings.contentImages == nil || a.messageListings.contentImages.previewContentImage == nil {
		return
	}
	inventory, err := a.recheckedMainInventory(ctx, owner, selection, view.SelectedProduct.ProductKey)
	if err == nil {
		view.RecheckedMainID = inventory.Assets[0].ID
		return
	}
	if !errors.Is(err, asset.ErrApprovedAssetsNotReady) {
		return
	}
	supply := a.messageListings.supply
	target, err := supply.ContentImageTarget(ctx, selection.SourceID, selection.ItemVersion, selection.RecheckedApplyID)
	if err != nil {
		return
	}
	candidate, err := a.messageListings.contentImages.previewContentImage(ctx, owner, target, supply.CurrentContentImageReuse)
	if err == nil {
		view.RecheckedMain = &candidate
	}
}

func (a *aiWorkbenchApplication) verifyRecheckedTarget(ctx context.Context, owner collection.Scope, selection aiworkbench.MessageListingSelection, view messageListingView, input record.TargetInput, saved *record.TargetRecord) error {
	if selection.StoppedPlanID == "" {
		return nil
	}
	if input.ApplyReceiptID != selection.RecheckedApplyID || input.EffectiveVersion != selection.ItemVersion || input.Shopify == nil {
		return aiworkbench.ErrProposalStale
	}
	inventory, err := a.recheckedMainInventory(ctx, owner, selection, view.SelectedProduct.ProductKey)
	if err != nil {
		return err
	}
	if len(input.Shopify.ImageIDs) != 1 || input.Shopify.ImageIDs[0] != inventory.Assets[0].ID {
		return aiworkbench.ErrProposalStale
	}
	if saved != nil && (view.TargetID == "" || view.TargetID != saved.ID || saved.InventoryHash != collection.Digest(inventory)) {
		return aiworkbench.ErrProposalStale
	}
	return nil
}
