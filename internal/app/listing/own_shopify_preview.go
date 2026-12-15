package listingapp

import (
	"context"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type OwnShopifyPreview struct {
	Draft     *preparation.ShopifyUploadConfirmation
	Inventory *OwnStockPreview
}

type OwnStockPreview struct {
	State     string                    `json:"state"`
	Locations []InventoryLocationChoice `json:"locations,omitempty"`
}

// PreviewOwnShopify projects verified uploads without adopting assets or creating a target.
// Only the saved target and its current upload plan can authorize a submission.
func (a *Application) PreviewOwnShopify(ctx context.Context, owner collection.Scope, storeID string, storeVersion uint64, message string, input collection.OwnProduct, locationHash string) (*OwnShopifyPreview, error) {
	if a == nil || a.Authorization == nil || a.TargetMerchants == nil || a.Uploader == nil {
		return nil, preparation.ErrUnavailable
	}
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionManage)
	if err != nil {
		return nil, err
	}
	if scope != owner {
		return nil, preparation.ErrForbidden
	}
	reader, ok := a.Uploader.dependencies.ShopifyStores.(shopifyDraftDomainReader)
	if !ok {
		return nil, preparation.ErrUnavailable
	}
	binding, err := a.TargetMerchants.ReadTargetMerchant(ctx, owner, storeID)
	if err != nil {
		return nil, err
	}
	if !validTargetMerchant(owner, storeID, binding) || !binding.ValidShopifyApplication() || uint64(binding.StoreVersion) != storeVersion {
		return nil, preparation.ErrForbidden
	}
	domain, err := reader.ShopifyDraftPlanDomain(ctx, owner, binding)
	if err != nil || domain == "" {
		return nil, preparation.ErrUnavailable
	}
	envelope, err := collection.OwnEnvelope(message, input)
	if err != nil {
		return nil, err
	}
	snapshot, err := sourcing.ToSnapshot(envelope)
	if err != nil {
		return nil, err
	}
	prices := make([]string, len(input.Variants))
	variants := make([]string, len(input.Variants))
	images := append([]string(nil), input.Images...)
	currency := binding.Shopify.Currency
	for i, v := range input.Variants {
		if len(v.Images) > 1 || v.SKU == "" || v.Currency != currency {
			return nil, preparation.ErrInvalid
		}
		prices[i] = strconv.FormatFloat(v.Price, 'f', -1, 64)
		if len(v.Images) == 1 {
			variants[i] = v.Images[0]
			images = append(images, v.Images[0])
		}
	}
	draft, err := shopify.PreviewOwnDraft(snapshot, currency, prices, images, variants)
	if err != nil {
		return nil, preparation.ErrInvalid
	}
	stock, info := previewOwnStock(snapshot, input.Variants, locationHash, func() ([]InventoryLocationChoice, error) {
		reader, ok := a.TargetMerchants.(inventoryOptionsReader)
		if !ok {
			return nil, preparation.ErrUnavailable
		}
		return reader.ShopifyLocationOptions(ctx, owner, binding)
	})
	draft.InitialInventory = stock
	return &OwnShopifyPreview{Draft: shopifyConfirmation(domain, &draft), Inventory: info}, nil
}

// Before adoption the snapshot does not carry the declaration bit. Read the
// submitted quantities directly so explicit zero survives and omissions stay nil.
func previewOwnStock(snapshot catalog.ProductSnapshot, variants []collection.OwnVariant, selected string, read func() ([]InventoryLocationChoice, error)) (*shopify.InitialInventory, *OwnStockPreview) {
	var quantities []shopify.InventoryQuantity
	for _, v := range variants {
		if v.Stock == nil {
			continue
		}
		if *v.Stock < 0 || *v.Stock > 2147483647 {
			return nil, &OwnStockPreview{State: "invalid"}
		}
		quantities = append(quantities, shopify.InventoryQuantity{SourceID: v.SourceID, Quantity: v.Stock})
	}
	if len(quantities) == 0 {
		return nil, nil
	}
	if len(quantities) != len(variants) {
		return nil, &OwnStockPreview{State: "incomplete"}
	}
	choices, err := read()
	if err != nil {
		return nil, &OwnStockPreview{State: "unavailable"}
	}
	if len(choices) == 0 {
		return nil, &OwnStockPreview{State: "empty"}
	}
	info := &OwnStockPreview{Locations: choices, State: "choose"}
	if selected != "" {
		info.State = "changed"
	}
	for _, choice := range choices {
		if selected != "" && choice.Hash != selected || selected == "" && len(choices) > 1 && !choice.Primary {
			continue
		}
		input := shopify.InitialInventoryInput{Version: 1, LocationID: choice.ID, LocationHash: choice.Hash, Rows: quantities}
		stock, err := shopify.FreezeInitialInventory(input, choice.InventoryLocation, snapshot)
		if err != nil {
			return nil, &OwnStockPreview{State: "invalid"}
		}
		info.State = "ready"
		return stock, info
	}
	return nil, info
}
