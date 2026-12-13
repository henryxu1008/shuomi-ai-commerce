package listingapp

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// ReadSelectedShopifyDraft verifies a user's explicit choice of an existing
// draft through the original receipt, source, and saved target.
func (a *Application) ReadSelectedShopifyDraft(ctx context.Context, sourceID, storeID, receiptID string, version uint64) (PublicationView, error) {
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return PublicationView{}, err
	}
	original, err := a.ShopifyChannel.Upload.loadOriginalShopifyDraft(ctx, scope, sourceID, storeID, receiptID, storecenter.ProductPurposeShopifyDraftRead)
	if err != nil {
		return PublicationView{}, err
	}
	if version != 0 && original.target.EffectiveVersion != version {
		return PublicationView{}, record.ErrConflict
	}
	receipt := original.receipt
	view := PublicationView{
		SourceID: sourceID, StoreID: storeID, RecordID: receipt.RecordID, ReceiptID: receipt.ID,
		Shopify: receipt.Shopify, ObservedAt: &receipt.ObservedAt,
	}
	if receipt.ShopifyInventory != nil && a.ShopifyStatus != nil {
		view.inventoryReceipt = &receipt
		view.shopifyScope = scope
		current, e := a.ShopifyChannel.Upload.dependencies.ShopifyStores.Binding(ctx, scope, storeID, storecenter.ProductPurposeShopifyDraftRead)
		if e != nil || current.Shopify.ShopKey != receipt.Binding.Shopify.ShopKey || current.ApplicationID != receipt.Binding.ApplicationID {
			return PublicationView{}, record.ErrForbidden
		}
		view.binding = current
		return a.ShopifyStatus.read(ctx, view)
	}
	return view, nil
}

// ReadShopifyDraftOperation resolves only the original upload command belonging
// to the accepted plan step. A shared receipt for the same shop and product
// cannot establish that this command created a draft.
func (a *Application) ReadShopifyDraftOperation(ctx context.Context, operationID, sourceID, storeID, recordID string, version uint64) (PublicationView, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return PublicationView{}, err
	}
	upload := a.ShopifyChannel.Upload
	key := preparation.ItemCommandID(operationID, sourceID, preparation.OperationUpload)
	intent, err := upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, key)
	if err != nil {
		return PublicationView{}, err
	}
	saved, err := upload.dependencies.Records.ReadTargetRecord(ctx, scope, recordID)
	if err != nil {
		return PublicationView{}, err
	}
	if submission.ValidateOfficialIntent(intent) != nil || intent.Owner != scope || intent.Key != key ||
		intent.Target.Platform != "shopify" || intent.Source.ID != sourceID || intent.Binding.StoreID != storeID ||
		intent.RecordID != saved.ID || intent.Source != saved.Source || intent.RecordHash != collection.Digest(saved) ||
		saved.EffectiveVersion != version {
		return PublicationView{}, record.ErrConflict
	}
	if _, err := upload.source(ctx, scope, saved); err != nil {
		return PublicationView{}, err
	}
	binding, err := upload.dependencies.ShopifyStores.Binding(ctx, scope, storeID, storecenter.ProductPurposeShopifyDraftRead)
	if err != nil {
		return PublicationView{}, err
	}
	if binding.OrganizationID != scope.OrganizationID || binding.Shopify.ShopKey != intent.Binding.Shopify.ShopKey ||
		binding.ApplicationID != intent.Binding.ApplicationID {
		return PublicationView{}, record.ErrConflict
	}
	attempt, err := upload.dependencies.Kernel.ReadIntent(ctx, submission.ExecutionScope{OrganizationID: scope.OrganizationID}, key)
	if err != nil {
		return PublicationView{}, err
	}
	if attempt.IntentKey != key || attempt.Target != intent.Target {
		return PublicationView{}, record.ErrConflict
	}
	if attempt.Status == submission.ExecutionSucceeded {
		return a.ReadSelectedShopifyDraft(ctx, sourceID, storeID, attempt.AttemptID, version)
	}
	if a.ShopifyStatus == nil {
		return PublicationView{}, record.ErrUnavailable
	}
	return a.ShopifyStatus.readAttempt(ctx, PublicationView{
		SourceID: sourceID, StoreID: storeID, binding: binding, shopifyScope: scope, shopifyTarget: intent.Target,
	}, attempt)
}
