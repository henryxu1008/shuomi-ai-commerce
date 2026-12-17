package submission

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ShopifyDraftReference is a locator, never proof of access, approval or publication.
// Always re-open the immutable receipt, intent and target with the current member.
type ShopifyDraftReference struct {
	SourceID, StoreID, RecordID, ReceiptID string
}

type ShopifyDraftIndex interface {
	ListShopifyDrafts(ctx context.Context, scope collection.Scope, itemID, after, receiptID string, limit int) ([]ShopifyDraftReference, error)
}
