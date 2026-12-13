package submission

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestShopifyInventoryEvidenceCannotSubstituteLaterIdentities(t *testing.T) {
	inv := &shopify.InitialInventory{Version: 1, Rows: []shopify.InventoryRow{{SourceID: "A", SKU: "a"}, {SourceID: "B", SKU: "b"}}}
	draft := shopify.Draft{InitialInventory: inv, Variants: []shopify.DraftVariant{{SKU: "b"}, {SKU: "a"}}}
	ids := []shopify.InventoryIdentity{{VariantID: "gid://shopify/ProductVariant/1", ItemID: "gid://shopify/InventoryItem/2"}, {VariantID: "gid://shopify/ProductVariant/3", ItemID: "gid://shopify/InventoryItem/4"}}
	proof := inventoryEvidence(draft, ids, false)
	require.True(t, proof.Anchored)
	require.Equal(t, "A", proof.Rows[0].SourceID)
	require.Equal(t, ids[1], proof.Rows[0].Identity)
	require.Equal(t, ids, proof.identities(draft))
	proof.Rows[0].Identity = ids[0]
	require.Nil(t, proof.identities(draft))
	require.False(t, inventoryEvidence(draft, ids, true).Anchored)
	require.Empty(t, inventoryEvidence(draft, ids[:1], false).Rows)
}
