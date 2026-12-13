package listingapp

import (
	"context"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"time"
)

type ShopifyInventoryCheck struct {
	Location  shopify.InventoryLocation `json:"location"`
	Rows      []InventoryCheckRow       `json:"rows"`
	CheckedAt time.Time                 `json:"checkedAt"`
	Verified  bool                      `json:"verified"`
	Anchored  bool                      `json:"anchored"`
}
type InventoryCheckRow struct {
	SKU       string                    `json:"sku"`
	Options   []shopify.InventoryOption `json:"options,omitempty"`
	Expected  int                       `json:"expected"`
	Available *int                      `json:"available,omitempty"`
	Tracked   *bool                     `json:"tracked,omitempty"`
	Matches   bool                      `json:"matches"`
}

func (s *ShopifyStatusService) checkInitialStock(ctx context.Context, v PublicationView, saved record.TargetRecord) *ShopifyInventoryCheck {
	r := v.inventoryReceipt
	if r == nil || r.Owner != v.shopifyScope || saved.ID != r.RecordID || saved.Source.ID != v.SourceID || v.Shopify == nil || r.Shopify == nil || r.Shopify.ID != v.Shopify.ID || r.Binding != saved.Merchant || v.binding.Shopify.ShopKey != r.Binding.Shopify.ShopKey || v.binding.ApplicationID != r.Binding.ApplicationID {
		return nil
	}
	intent, err := s.Intents.ReadOfficialIntent(ctx, r.Owner, r.IntentKey)
	if err != nil || intent.Owner != r.Owner || intent.Key != r.IntentKey || intent.RecordHash != collection.Digest(saved) || intent.RecordID != saved.ID || intent.PayloadFingerprint != r.PayloadFingerprint || !r.MatchesInventory(intent) {
		return nil
	}
	d, raw, err := submission.ShopifyDraftPayload(saved)
	if err != nil || d.InitialInventory == nil || d.InitialInventory.Hash() != intent.InitialInventoryHash || !submission.ShopifyPayloadMatchesIntent(intent, raw) {
		return nil
	}
	d.InventoryIDs = r.InventoryIdentities(d)
	check := &ShopifyInventoryCheck{Location: d.InitialInventory.Location, CheckedAt: time.Now().UTC(), Anchored: len(d.InventoryIDs) > 0}
	for _, row := range d.InitialInventory.Rows {
		check.Rows = append(check.Rows, InventoryCheckRow{SKU: row.SKU, Options: row.Options, Expected: row.Quantity})
	}
	if !check.Anchored {
		return check
	}
	rows, err := s.Store.CheckShopifyInventory(ctx, shopifyProductSubject(r.Owner, storecenter.ProductPurposeShopifyDraftRead), v.binding, v.Shopify.ID, d)
	if err != nil || len(rows) != len(d.Variants) {
		return check
	}
	check.CheckedAt = time.Now().UTC()
	check.Verified = true
	for i, variant := range d.Variants {
		for j, row := range check.Rows {
			if row.SKU == variant.SKU {
				check.Rows[j].Available = rows[i].Available
				check.Rows[j].Tracked = rows[i].Tracked
				check.Rows[j].Matches = rows[i].Matches
				check.Verified = check.Verified && rows[i].Matches
				break
			}
		}
	}
	return check
}
