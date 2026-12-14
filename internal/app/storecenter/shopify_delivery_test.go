package storecenterapp

import (
	"testing"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
)

func TestShopifyDeliveryReadsRatesOnlyForEnabledMarket(t *testing.T) {
	const market = "gid://shopify/Market/12"
	target := shopify.DeliveryDestination{MarketID: market, Country: "US"}
	for _, tc := range []struct {
		shipping string
		want     string
	}{
		{shipping: "enabled", want: market},
		{shipping: "disabled"},
		{shipping: "inherit"},
	} {
		t.Run(tc.shipping, func(t *testing.T) {
			markets := []wire.DeliveryMarket{{ID: market, Countries: []string{"US"}, Shipping: tc.shipping}}
			require.Equal(t, tc.want, shopifyDeliveryRuleMarket(markets, target))
		})
	}
}

func TestShopifyDeliveryObservationsPreserveOriginalProof(t *testing.T) {
	const market, location, series = "gid://shopify/Market/12", "L", "C"
	quantity := 33
	identity := shopify.InventoryIdentity{VariantID: "V", ItemID: "I"}
	target := shopify.DeliveryDestination{MarketID: market, Country: "US"}
	draft := shopify.Draft{
		Currency: "USD", InventoryIDs: []shopify.InventoryIdentity{identity},
		Variants: []shopify.DraftVariant{{SKU: "S"}},
		InitialInventory: &shopify.InitialInventory{Location: shopify.InventoryLocation{ID: location, Name: "Toronto"},
			Rows: []shopify.InventoryRow{{SKU: "S", Quantity: quantity}}},
	}
	observed := wire.DeliveryFacts{
		Version: "2026-10", ProductID: "P", LocationID: location, RuleMarketID: market, LocationReady: true, MarketDriven: true,
		Markets:  []wire.DeliveryMarket{{ID: market, Name: "USA", Shipping: "enabled", Countries: []string{"US"}}},
		Profiles: []wire.DeliveryProfile{{ID: "Profile", Version: 2}}, MerchantProfiles: []wire.DeliveryProfile{{ID: "Profile", Version: 2}},
		Stock: []wire.DeliveryStock{{Identity: wire.InventoryIdentity(identity), SKU: "S", Available: &quantity, Matches: true, Physical: true}},
		Groups: []wire.DeliveryGroup{{ID: "G", OptionID: "O", Option: "Standard", Origins: []string{location}, Collections: []string{series},
			Rates: []wire.DeliveryRate{{Currency: "USD", Price: "8", Min: "0"}}}},
		Collections: map[string]wire.DeliveryCollection{series: {
			ID: series, Title: "Toronto", SourceID: "source", Revision: "2026-12-14T15:37:55Z", Member: true,
		}},
	}
	expected := shopify.DeliveryFacts{
		Version: "2026-10", ProductID: "P", LocationID: location, RuleMarketID: market, LocationReady: true, MarketDriven: true,
		Markets:  []shopify.DeliveryMarket{{ID: market, Name: "USA", Shipping: "enabled", Countries: []string{"US"}}},
		Profiles: []shopify.DeliveryProfile{{ID: "Profile", Version: 2}}, MerchantProfiles: []shopify.DeliveryProfile{{ID: "Profile", Version: 2}},
		Stock: []shopify.DeliveryStock{{Identity: identity, SKU: "S", Available: &quantity, Matches: true, Physical: true}},
		Groups: []shopify.DeliveryGroup{{ID: "G", OptionID: "O", Option: "Standard", Origins: []string{location}, Collections: []string{series},
			Rates: []shopify.DeliveryRate{{Currency: "USD", Price: "8", Min: "0"}}}},
		Collections: map[string]shopify.DeliveryCollection{series: {
			ID: series, Title: "Toronto", SourceID: "source", Revision: "2026-12-14T15:37:55Z", Member: true,
		}},
	}
	old := shopify.CheckDelivery(draft, expected, target)
	require.Equal(t, shopify.DeliveryMatched, old.Status)
	converted := shopify.CheckDelivery(draft, shopifyDeliveryFacts(observed, shopifyDeliveryMarkets(observed.Markets)), target)
	require.Equal(t, old.Proof(), converted.Proof())
	require.Equal(t, old.PublicationProof, converted.PublicationProof)
}
