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
		// A market or inventory prerequisite may stop the check before
		// collections are read. Preserve that actual blocker for the user.
		if check.Digest == "" && check.Status != shopify.DeliveryMatched {
			return v, nil
		}
		repair, err := s.originalDeliveryRepair(ctx, o)
		if err != nil {
			v.Reason = "rules_incomplete"
			v.Check = nil
		} else if repair.CompletionEvidence != (shopify.DeliverySourceEvidence{}) {
			current := check.ObservedCollections[repair.CollectionID]
			if current.SourceID != repair.SourceID || current.SourceEvidence.BindingDigest != repair.CompletionEvidence.BindingDigest {
				v.Reason = "delivery_source_changed"
				v.Check = nil
			}
		}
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
		repair, err := s.originalDeliveryRepair(ctx, o)
		if err == nil && repair.CompletionEvidence == (shopify.DeliverySourceEvidence{}) {
			return nil
		}
		return record.ErrNotReady
	}
	if !p.Valid() {
		return record.ErrNotReady
	}
	current, err := s.releaseDelivery(ctx, o, window, p.Destination())
	if err != nil {
		return err
	}
	if !p.Allows(window.DeliveryVersion, current) {
		return record.ErrNotReady
	}
	return nil
}

func (s *ShopifyChannelPublicationService) releaseDelivery(ctx context.Context, o shopifyChannelDraft, window storeapp.ShopifyChannelWindow, to shopify.DeliveryDestination) (shopify.DeliveryCheck, error) {
	if window.DeliveryVersion != 1 {
		return shopify.DeliveryCheck{}, record.ErrNotReady
	}
	repo, ok := s.Resolutions.(interface {
		DeliveryAllowsRelease(context.Context, string, string, string) bool
	})
	if !ok || !repo.DeliveryAllowsRelease(ctx, o.receipt.Owner.OrganizationID, o.target.Merchant.Shopify.ShopKey, o.receipt.Shopify.ID) {
		return shopify.DeliveryCheck{}, record.ErrConflict
	}
	v, err := s.readDelivery(ctx, o, window, to)
	if err != nil || v.Reason != "" || v.Check == nil || !v.Check.PublicationProof.Allows(window.DeliveryVersion, *v.Check) {
		return shopify.DeliveryCheck{}, record.ErrNotReady
	}
	return *v.Check, nil
}

// A fresh preview must still use the source frozen by an existing restricted
// repair. Reopening a window cannot replace that identity with ordinary membership.
func (s *ShopifyChannelPublicationService) originalDeliveryRepair(ctx context.Context, o shopifyChannelDraft) (submission.ShopifyRepairPayload, error) {
	var empty submission.ShopifyRepairPayload
	if s.Upload == nil || s.Upload.dependencies.Intents == nil || o.receipt.Shopify == nil {
		return empty, record.ErrNotReady
	}
	owner, product := o.receipt.Owner, o.receipt.Shopify.ID
	target, err := submission.ShopifyRepairTarget(owner.OrganizationID, o.target.Merchant.Shopify.ShopKey, product)
	if err != nil {
		return empty, err
	}
	intent, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, owner, target.SubjectID)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return empty, nil
	}
	if err != nil || intent.Kind != submission.ShopifyRepairKind || intent.Target != target || intent.ShopifyChannel == nil ||
		intent.ShopifyChannel.ProductID != product || !intent.ShopifyChannel.Repair.Valid() {
		return empty, record.ErrConflict
	}
	return intent.ShopifyChannel.Repair, nil
}
