package listingapp

import (
	"context"
	"errors"

	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type shopifyChannelDraft struct {
	receipt submission.OfficialReceipt
	target  record.TargetRecord
}

// readOriginalShopifyDraft verifies the locally confirmed draft. A store-wide
// publication view may show a receipt but does not grant permission to use it.
func (s *UploadService) readOriginalShopifyDraft(ctx context.Context, scope collection.Scope, sourceID, storeID, receiptID string) (shopifyChannelDraft, error) {
	if s == nil || ctx == nil || scope.Validate() != nil ||
		!collection.ValidID(sourceID) || !collection.ValidID(storeID) || !collection.ValidID(receiptID) {
		return shopifyChannelDraft{}, record.ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, submission.ExecutionTimeout)
	defer cancel()
	if err := s.authorize(ctx, scope); err != nil {
		return shopifyChannelDraft{}, err
	}
	if s.dependencies.ShopifyStores == nil {
		return shopifyChannelDraft{}, record.ErrUnavailable
	}

	receipt, err := s.dependencies.Receipts.ReadOfficial(ctx, scope, receiptID)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return shopifyChannelDraft{}, record.ErrForbidden
	}
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if submission.ValidateOfficialReceipt(receipt) != nil || receipt.ID != receiptID || receipt.Owner != scope ||
		receipt.Shopify == nil || receipt.Shopify.Status != "DRAFT" || receipt.Binding.StoreID != storeID {
		return shopifyChannelDraft{}, record.ErrConflict
	}
	intent, err := s.dependencies.Intents.ReadOfficialIntent(ctx, scope, receipt.IntentKey)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if submission.ValidateOfficialIntent(intent) != nil || intent.Owner != scope || intent.Key != receipt.IntentKey ||
		intent.RecordID != receipt.RecordID || intent.Target != receipt.Target || intent.Binding != receipt.Binding ||
		intent.PayloadFingerprint != receipt.PayloadFingerprint || intent.Source.ID != sourceID {
		return shopifyChannelDraft{}, record.ErrConflict
	}

	saved, err := s.dependencies.Records.ReadTargetRecord(ctx, scope, intent.RecordID)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if saved.ID != intent.RecordID || saved.Source != intent.Source || saved.Merchant != intent.Binding ||
		record.IsLocalTrial(saved) || collection.Digest(saved) != intent.RecordHash {
		return shopifyChannelDraft{}, record.ErrConflict
	}
	if _, _, err = s.shopifyDraftFacts(ctx, scope, saved); err != nil {
		return shopifyChannelDraft{}, err
	}
	current, err := s.dependencies.ShopifyStores.Binding(ctx, scope, storeID, storecenter.ProductPurposePublish)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if current != receipt.Binding {
		return shopifyChannelDraft{}, record.ErrConflict
	}

	return shopifyChannelDraft{receipt: receipt, target: saved}, nil
}
