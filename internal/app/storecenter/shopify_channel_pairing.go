package storecenterapp

import (
	"context"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (a *ShopifyConnections) channelPairingWindow(ctx context.Context, pairing storecenter.ShopifyPairing, domain string, now time.Time) *ShopifyChannelWindow {
	if a.app.ChannelWindow == nil {
		return nil
	}
	window, err := a.app.ChannelWindow(ctx)
	subject := storecenter.ProductExecutionSubject{
		OrganizationID: pairing.OrganizationID, ActorID: pairing.ActorID, MemberID: pairing.MemberID,
		Purpose: storecenter.ProductPurposeShopifyChannel,
	}
	if err != nil || !window.active(now) || window.Subject != subject || window.StoreID != pairing.StoreID ||
		window.ApplicationID != pairing.AppID || window.Domain == "" || window.ShopID == "" ||
		(domain != "" && domain != window.Domain) {
		return nil
	}
	return &window
}

// The existing pairing state digest freezes the authorized purpose and
// private window. The random OAuth state remains in the original cookie.
func channelPairingDigest(pairing storecenter.ShopifyPairing, state string, window ShopifyChannelWindow) string {
	digest := collection.Digest([]any{"shopify-channel-pairing-v1", pairing.Key(), state, window})
	return storecenter.ShopifyChannelPairingPrefix + digest[:64-len(storecenter.ShopifyChannelPairingPrefix)]
}

func (a *ShopifyConnections) checkChannelPairing(ctx context.Context, pairing storecenter.ShopifyPairing, state, domain string) (*ShopifyChannelWindow, error) {
	if !validShopifyNonce(state) {
		return nil, storecenter.ErrNotFound
	}
	if pairing.StateDigest == shopifyDigestOf(state) {
		return nil, nil
	}
	if pairing.DeliveryConsent() {
		window := a.channelPairingWindow(ctx, pairing, domain, time.Now())
		if window == nil || window.DeliveryVersion != 1 || pairing.StateDigest != deliveryPairingDigest(pairing, state, *window) {
			return nil, storecenter.ErrVersionConflict
		}
		return window, nil
	}
	if pairing.InventoryConsent() {
		var window *ShopifyChannelWindow
		if pairing.ChannelConsent() {
			window = a.channelPairingWindow(ctx, pairing, domain, time.Now())
			if window == nil {
				return nil, storecenter.ErrVersionConflict
			}
		}
		if pairing.StateDigest != inventoryPairingDigest(pairing, state, window) {
			return nil, storecenter.ErrVersionConflict
		}
		return window, nil
	}
	window := a.channelPairingWindow(ctx, pairing, domain, time.Now())
	if window == nil || pairing.StateDigest != channelPairingDigest(pairing, state, *window) {
		return nil, storecenter.ErrVersionConflict
	}
	return window, nil
}

func inventoryPairingDigest(row storecenter.ShopifyPairing, state string, window *ShopifyChannelWindow) string {
	prefix := storecenter.ShopifyInventoryPairingPrefix
	if window != nil {
		prefix = storecenter.ShopifyCombinedPairingPrefix
	}
	digest := collection.Digest([]any{prefix, row.Key(), row.ActorID, row.MemberID, row.AppID, state, wire.InventoryScopes(window != nil), window})
	return prefix + digest[:60]
}

func deliveryPairingDigest(row storecenter.ShopifyPairing, state string, window ShopifyChannelWindow) string {
	const prefix = storecenter.ShopifyDeliveryPairingPrefix
	digest := collection.Digest([]any{prefix, row.Key(), row.ActorID, row.MemberID, row.AppID, state, wire.DeliveryPairingScopes(), window})
	return prefix + digest[:60]
}
