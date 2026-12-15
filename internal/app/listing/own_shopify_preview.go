package listingapp

import (
	"context"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// PreviewOwnShopify projects verified uploads without adopting assets or creating a target.
// Only the saved target and its current upload plan can authorize a submission.
func (a *Application) PreviewOwnShopify(ctx context.Context, owner collection.Scope, storeID string, storeVersion uint64, message string, input collection.OwnProduct) (*preparation.ShopifyUploadConfirmation, error) {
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
	return shopifyConfirmation(domain, &draft), nil
}
