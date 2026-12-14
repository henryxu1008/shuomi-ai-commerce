package listingapp

import (
	"encoding/json"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	shop "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestShopifyDeliveryBindsRelease(t *testing.T) {
	var in ShopifyChannelInput
	raw, _ := json.Marshal(in)
	require.NotContains(t, string(raw), "delivery")
	o := shopifyChannelDraft{}
	w := storeapp.ShopifyChannelWindow{}
	at := time.Now().UTC()
	before := collection.Digest([]any{o.receipt, collection.Digest(o.target), w, at})
	require.Equal(t, before, shopifyChannelPreviewHash(o, w, at, in.Delivery))
	w.DeliveryVersion = 1
	require.False(t, in.Delivery.Allows(w.DeliveryVersion, shop.DeliveryCheck{Status: shop.DeliveryMatched}))
	in.Delivery = shop.DeliveryProof{Version: 1, MarketID: "gid://shopify/Market/1", Country: "US", Digest: strings.Repeat("a", 64)}
	h := shopifyChannelPreviewHash(o, w, at, in.Delivery)
	check := shop.DeliveryCheck{Digest: in.Delivery.Digest, Status: shop.DeliveryMatched, Destination: in.Delivery.Destination()}
	require.True(t, in.Delivery.Allows(1, check))
	require.False(t, in.Delivery.Allows(0, check))
	check.Status = shop.DeliveryUnknown
	require.False(t, in.Delivery.Allows(1, check))
	in.Delivery.Country = "CA"
	require.NotEqual(t, h, shopifyChannelPreviewHash(o, w, at, in.Delivery))
	check.Status = shop.DeliveryMatched
	require.False(t, in.Delivery.Allows(1, check))
}
