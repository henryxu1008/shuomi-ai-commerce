package submission

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"

	"github.com/stretchr/testify/require"
)

func TestShopifyChannelPhaseIdentityKeepsActivationAndPublicationSeparate(t *testing.T) {
	const org = "org-a"
	const shop = "7c0d5322-e7ef-4e76-90f5-cab27558bfbc"
	const product = "gid://shopify/Product/55"
	const publication = "gid://shopify/Publication/10"
	root, err := ShopifyChannelConfirmationKey(org, shop, product, publication)
	require.NoError(t, err)
	require.Equal(t, root, mustChannelKey(t, org, shop, product, publication))
	require.NotEqual(t, root, mustChannelKey(t, "org-b", shop, product, publication))

	activate, err := ShopifyChannelExecutionTarget(org, shop, product, publication, ShopifyActivateKind)
	require.NoError(t, err)
	publish, err := ShopifyChannelExecutionTarget(org, shop, product, publication, ShopifyChannelKind)
	require.NoError(t, err)
	require.NotEqual(t, activate.SubjectID, publish.SubjectID)
	require.Equal(t, activate.StoreID, publish.StoreID)
	require.NotEqual(t, ShopifyChannelPhaseKey(root, ShopifyActivateKind), ShopifyChannelPhaseKey(root, ShopifyChannelKind))

	const another = "gid://shopify/Publication/11"
	repair, err := ShopifyChannelExecutionTarget(org, shop, product, publication, ShopifyRepairKind)
	require.NoError(t, err)
	resumed, err := ShopifyChannelExecutionTarget(org, shop, product, another, ShopifyRepairKind)
	require.NoError(t, err)
	require.Equal(t, repair, resumed)
	require.NotEqual(t, repair, publish)
	require.NotEqual(t, repair, activate)
	require.Equal(t, ShopifyRepairAction, ShopifyChannelActionForKind(ShopifyRepairKind))
	require.Empty(t, ShopifyChannelPhaseKey(root, ShopifyRepairKind))
	second, err := ShopifyChannelExecutionTarget(org, shop, product, another, ShopifyActivateKind)
	require.NoError(t, err)
	require.Equal(t, activate, second, "activation applies to the product as a whole")
	second, err = ShopifyChannelExecutionTarget(org, shop, product, another, ShopifyChannelKind)
	require.NoError(t, err)
	require.NotEqual(t, publish, second)
	_, err = ShopifyChannelConfirmationKey(org, shop, publication, product)
	require.Error(t, err)
}

func mustChannelKey(t *testing.T, org, shop, product, publication string) string {
	t.Helper()
	key, err := ShopifyChannelConfirmationKey(org, shop, product, publication)
	require.NoError(t, err)
	return key
}

func TestShopifyRecoveryDeliveryKeepsTheOriginalDestination(t *testing.T) {
	old := shopify.DeliveryProof{Version: 1, MarketID: "gid://shopify/Market/10", Country: "US", Digest: strings.Repeat("a", 64)}
	fresh := shopify.DeliveryProof{Version: shopify.DeliveryPublicationProofVersion, MarketID: old.MarketID, Country: old.Country, Digest: strings.Repeat("b", 64)}
	require.True(t, validRecoveryDelivery(old, old), "preserve a previously frozen v1 successor")
	require.True(t, validRecoveryDelivery(old, fresh), "a new confirmation may use the stable proof at the same destination")
	require.False(t, validRecoveryDelivery(fresh, old), "a new confirmation cannot downgrade to the old algorithm")
	require.False(t, validRecoveryDelivery(old, shopify.DeliveryProof{}), "an original delivery requirement cannot be removed")
	require.False(t, validRecoveryDelivery(shopify.DeliveryProof{}, fresh), "an unbound historical destination cannot be inferred")
	wrongCountry := fresh
	wrongCountry.Country = "CA"
	require.False(t, validRecoveryDelivery(old, wrongCountry))
	wrongMarket := fresh
	wrongMarket.MarketID = "gid://shopify/Market/11"
	require.False(t, validRecoveryDelivery(old, wrongMarket))
}
