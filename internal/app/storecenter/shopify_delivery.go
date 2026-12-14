package storecenterapp

import (
	"context"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// Both purposes require the exact channel window, service term and an explicit
// delivery pairing on this generation, independently of Shopify's live scopes.
func (a ShopifyChannelAccess) deliveryMaterial(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, repair bool) (storecenter.ShopifyBinding, error) {
	value, current, e := a.material(ctx, subject, expected)
	if e != nil || window.DeliveryVersion != 1 || current != window {
		return storecenter.ShopifyBinding{}, ErrProductAccessChanged
	}
	subject.Purpose = storecenter.ProductPurposeShopifyDelivery
	if repair {
		subject.Purpose = storecenter.ProductPurposeShopifyRepair
	}
	binding, exact, e := a.Access.shopifyMaterial(ctx, subject, expected.StoreID, true)
	if e != nil || binding != value || exact != expected {
		return storecenter.ShopifyBinding{}, ErrProductAccessChanged
	}
	return value, nil
}
func (a ShopifyChannelAccess) Delivery(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product string, draft shopify.Draft, to shopify.DeliveryDestination) ([]shopify.DeliveryMarket, shopify.DeliveryCheck, error) {
	var empty shopify.DeliveryCheck
	value, err := a.deliveryMaterial(ctx, subject, expected, window, false)
	if err != nil || draft.InitialInventory == nil || len(draft.InventoryIDs) == 0 {
		return nil, empty, ErrProductAccessChanged
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return nil, empty, ErrProductAccessChanged
	}
	identity := shopifyWireIdentity(value.ShopifyInstallation)
	var options []shopify.DeliveryMarket
	var f shopify.DeliveryFacts
	if to == (shopify.DeliveryDestination{}) {
		options, err = app.Admin.DeliveryMarkets(ctx, identity, token.Value)
	} else {
		f, err = app.Admin.DeliveryFacts(ctx, identity, token.Value, product, shopifyDraftWire(draft), to)
		options = f.Markets
	}
	if err != nil {
		return nil, empty, err
	}
	if _, e := a.deliveryMaterial(ctx, subject, expected, window, false); e != nil {
		return nil, empty, e
	}
	if to == (shopify.DeliveryDestination{}) {
		return options, empty, nil
	}
	return options, shopify.CheckDelivery(draft, f, to), nil
}

func (a ShopifyChannelAccess) verifyDelivery(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product string, draft shopify.Draft, proof shopify.DeliveryProof) error {
	var check shopify.DeliveryCheck
	if window.DeliveryVersion == 1 {
		if !proof.Valid() {
			return ErrProductAccessChanged
		}
		_, verified, err := a.Delivery(ctx, subject, expected, window, product, draft, proof.Destination())
		if err != nil {
			return wire.ErrDeliveryIncomplete
		}
		check = verified
	}
	if !proof.Allows(window.DeliveryVersion, check) {
		return ErrProductAccessChanged
	}
	return nil
}
