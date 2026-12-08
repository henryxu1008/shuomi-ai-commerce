package storecenterapp

import (
	"context"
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
	window := a.channelPairingWindow(ctx, pairing, domain, time.Now())
	if window == nil || pairing.StateDigest != channelPairingDigest(pairing, state, *window) {
		return nil, storecenter.ErrVersionConflict
	}
	return window, nil
}
