package listingapp

import (
	"context"
	"errors"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"time"
)

type shopifyDeliveryReader interface {
	Delivery(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow, string, shopify.Draft, shopify.DeliveryDestination) ([]shopify.DeliveryMarket, shopify.DeliveryCheck, error)
}
type ShopifyDeliveryView struct {
	Proposal  *DeliveryProposal        `json:"proposal,omitempty"`
	SourceID  string                   `json:"sourceId"`
	StoreID   string                   `json:"storeId"`
	ReceiptID string                   `json:"receiptId"`
	Enabled   bool                     `json:"enabled"`
	Reason    string                   `json:"reason,omitempty"`
	Location  string                   `json:"location,omitempty"`
	Markets   []shopify.DeliveryMarket `json:"markets,omitempty"`
	CheckedAt time.Time                `json:"checkedAt,omitzero"`
	Check     *shopify.DeliveryCheck   `json:"check,omitempty"`
}

func (s *ShopifyChannelPublicationService) readDelivery(ctx context.Context, o shopifyChannelDraft, window storeapp.ShopifyChannelWindow, to shopify.DeliveryDestination) (ShopifyDeliveryView, error) {
	v := ShopifyDeliveryView{SourceID: o.target.Source.ID, StoreID: o.target.Merchant.StoreID, ReceiptID: o.receipt.ID}
	if window.DeliveryVersion == 0 {
		return v, nil
	}
	v.Enabled = true
	draft, _, err := submission.ShopifyDraftPayload(o.target)
	if err != nil {
		return v, err
	}
	if draft.InitialInventory == nil || len(draft.InventoryIDs) == 0 {
		v.Reason = "stock_unverified"
		return v, nil
	}
	v.Location = draft.InitialInventory.Location.Name
	reader, ok := s.Store.(shopifyDeliveryReader)
	if !ok || window.DeliveryVersion != 1 {
		return v, record.ErrNotReady
	}
	subject := shopifyProductSubject(o.receipt.Owner, storecenter.ProductPurposeShopifyChannel)
	markets, check, err := reader.Delivery(ctx, subject, o.target.Merchant, window, o.receipt.Shopify.ID, draft, to)
	if err != nil {
		switch {
		case errors.Is(err, wire.ErrDeliveryModel):
			v.Reason = "market_model"
		case errors.Is(err, wire.ErrDeliveryProfiles):
			v.Reason = "other_shipping"
		case errors.Is(err, wire.ErrInstallationUnavailable), errors.Is(err, storeapp.ErrProductAccessChanged):
			v.Reason = "delivery_access"
		default:
			v.Reason = "rules_incomplete"
		}
		return v, nil
	}
	v.CheckedAt = s.now().UTC()
	if !v.CheckedAt.Before(window.ClosesAt) {
		return v, record.ErrNotReady
	}
	for _, m := range markets {
		if !m.Unsupported && len(m.Countries) > 0 {
			v.Markets = append(v.Markets, m)
		}
	}
	if len(v.Markets) == 0 {
		v.Reason = "market_unclear"
	}
	if to != (shopify.DeliveryDestination{}) {
		v.Check = &check
	}
	return v, nil
}

// The supply-side route has no message authority. It can diagnose a missing
// collection, but cannot prepare or confirm membership.
func (s *ShopifyChannelPublicationService) DeliveryPreview(ctx context.Context, scope collection.Scope, in ShopifyChannelInput, to shopify.DeliveryDestination) (ShopifyDeliveryView, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	o, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return ShopifyDeliveryView{}, err
	}
	window, err := s.Store.Channel(ctx, shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel), o.target.Merchant)
	if err != nil {
		return ShopifyDeliveryView{}, err
	}
	v, err := s.readDelivery(ctx, o, window, to)
	if v.Check != nil && v.Check.Repair != nil {
		v.Check.Repair = nil
		v.Check.Reason = "collection_read_only"
	}
	return v, err
}
func (s *ShopifyChannelPublicationService) checkDelivery(ctx context.Context, o shopifyChannelDraft, window storeapp.ShopifyChannelWindow, p shopify.DeliveryProof) error {
	if window.DeliveryVersion == 0 && p == (shopify.DeliveryProof{}) {
		return nil
	}
	if !p.Valid() || window.DeliveryVersion != 1 {
		return record.ErrNotReady
	}
	repo, ok := s.Resolutions.(interface {
		DeliveryAllowsRelease(context.Context, string, string, string) bool
	})
	if !ok || !repo.DeliveryAllowsRelease(ctx, o.receipt.Owner.OrganizationID, o.target.Merchant.Shopify.ShopKey, o.receipt.Shopify.ID) {
		return record.ErrConflict
	}
	v, err := s.readDelivery(ctx, o, window, p.Destination())
	if err != nil || v.Reason != "" || v.Check == nil || !p.Allows(window.DeliveryVersion, *v.Check) {
		return record.ErrNotReady
	}
	return nil
}
