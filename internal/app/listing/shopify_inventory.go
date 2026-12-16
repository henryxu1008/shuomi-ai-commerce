package listingapp

import (
	"context"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type InventoryLocationChoice struct {
	shopify.InventoryLocation
	Hash    string `json:"hash"`
	Primary bool   `json:"-"`
}
type InitialStock struct {
	SourceID string `json:"sourceId"`
	SKU      string `json:"sku"`
	Declared *int   `json:"declared,omitempty"`
}

func (s OfficialShopifyExecutionStore) ShopifyLocation(ctx context.Context, scope collection.Scope, merchant storecenter.ProductMerchantBinding, id, purpose string) (shopify.InventoryLocation, error) {
	if id == "" {
		return shopify.InventoryLocation{}, record.ErrInvalid
	}
	options, _, err := s.Access.ShopifyLocations(ctx, shopifyProductSubject(scope, purpose), merchant, id)
	if err != nil || len(options) != 1 || options[0].ID != id {
		return shopify.InventoryLocation{}, record.ErrNotReady
	}
	return options[0], nil
}

func (s OfficialTargetMerchantStore) ShopifyLocationOptions(ctx context.Context, scope collection.Scope, merchant storecenter.ProductMerchantBinding) ([]InventoryLocationChoice, error) {
	options, primary, err := s.Access.ShopifyLocations(ctx, shopifyProductSubject(scope, storecenter.ProductPurposeListingTarget), merchant, "")
	if err != nil {
		return nil, record.ErrNotReady
	}
	result := make([]InventoryLocationChoice, 0, len(options))
	for _, v := range options {
		result = append(result, InventoryLocationChoice{InventoryLocation: v, Hash: v.Hash(), Primary: v.ID == primary})
	}
	return result, nil
}

func initialStockRows(snapshot catalog.ProductSnapshot) ([]InitialStock, error) {
	if len(snapshot.Variants) == 0 || len(snapshot.Variants) > 30 || shopify.InspectDraftProduct(snapshot).Problem != nil {
		return nil, record.ErrInvalid
	}
	ids, skus := map[string]bool{}, map[string]bool{}
	var rows []InitialStock
	for _, v := range snapshot.Variants {
		if v.SourceID == "" || v.SKU == "" || ids[v.SourceID] || skus[v.SKU] {
			return nil, record.ErrInvalid
		}
		ids[v.SourceID], skus[v.SKU] = true, true
		stock := InitialStock{SourceID: v.SourceID, SKU: v.SKU}
		if v.OwnStockDeclared && v.Stock != nil && *v.Stock >= 0 && *v.Stock <= 2147483647 {
			stock.Declared = v.Stock
		}
		rows = append(rows, stock)
	}
	return rows, nil
}

type inventoryOptionsReader interface {
	ShopifyLocationOptions(context.Context, collection.Scope, storecenter.ProductMerchantBinding) ([]InventoryLocationChoice, error)
}

func (s OfficialTargetMerchantStore) ShopifyLocation(ctx context.Context, scope collection.Scope, merchant storecenter.ProductMerchantBinding, id, purpose string) (shopify.InventoryLocation, error) {
	return (OfficialShopifyExecutionStore{Access: s.Access}).ShopifyLocation(ctx, scope, merchant, id, purpose)
}

func (s OfficialShopifyExecutionStore) VerifyInitialDraftWrite(ctx context.Context, scope collection.Scope, b storecenter.ProductMerchantBinding, location shopify.InventoryLocation) (ShopifyDraftWriter, error) {
	return s.Access.VerifyInitialDraftWrite(ctx, shopifyProductSubject(scope, storecenter.ProductPurposeShopifyDraftWrite), b, location)
}

func verifyShopifyWriter(ctx context.Context, stores ShopifyExecutionStore, scope collection.Scope, b storecenter.ProductMerchantBinding, draft shopify.Draft) (ShopifyDraftWriter, error) {
	if draft.InitialInventory == nil {
		return stores.VerifyDraftWrite(ctx, scope, b)
	}
	guarded, ok := stores.(interface {
		VerifyInitialDraftWrite(context.Context, collection.Scope, storecenter.ProductMerchantBinding, shopify.InventoryLocation) (ShopifyDraftWriter, error)
	})
	if !ok {
		return nil, record.ErrForbidden
	}
	return guarded.VerifyInitialDraftWrite(ctx, scope, b, draft.InitialInventory.Location)
}
