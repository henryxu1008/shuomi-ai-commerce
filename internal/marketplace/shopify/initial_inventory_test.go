package shopify

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestInventoryUsesSourceIdentityNotPositionOrTotal(t *testing.T) {
	snapshot := catalog.ProductSnapshot{Title: "Slippers"}
	for _, size := range []string{"36", "38", "40"} {
		snapshot.Variants = append(snapshot.Variants, catalog.Variant{SourceID: "row-" + size, SKU: "sku-" + size, Attributes: []catalog.Attribute{{Name: "Size", Value: size}}})
	}
	a, b := 34, 33
	loc := InventoryLocation{ID: "gid://shopify/Location/123", Name: "Test"}
	request := InitialInventoryInput{Version: 1, LocationID: loc.ID, LocationHash: loc.Hash(), Rows: []InventoryQuantity{{"row-38", &b}, {"row-40", &b}, {"row-36", &a}}}
	input := Input{InitialInventory: &request, Currency: "USD", Prices: []string{"9.90", "9.90", "9.90"}}
	_, err := BuildDraft(input, snapshot, asset.ApprovedAssetInventory{}, "USD")
	require.ErrorIs(t, err, ErrDraft)
	draft, err := BuildInitialDraft(input, snapshot, asset.ApprovedAssetInventory{}, "USD", loc)
	require.NoError(t, err)
	require.True(t, draft.MatchesInitialInventory(input.InitialInventory))
	draft.InitialInventory.Rows[0].Quantity++
	require.False(t, draft.MatchesInitialInventory(input.InitialInventory))
	result, err := FreezeInitialInventory(request, loc, snapshot)
	require.NoError(t, err)
	require.Equal(t, "row-36", result.Rows[0].SourceID)
	require.Equal(t, 34, result.Rows[0].Quantity)
	require.Equal(t, "sku-36", result.Rows[0].SKU)
	request.Rows[0].Quantity, request.Rows[2].Quantity = request.Rows[2].Quantity, request.Rows[0].Quantity
	swapped, err := FreezeInitialInventory(request, loc, snapshot)
	require.NoError(t, err)
	require.NotEqual(t, result.Hash(), swapped.Hash())
	request.Rows[0].Quantity = nil
	_, err = FreezeInitialInventory(request, loc, snapshot)
	require.ErrorIs(t, err, ErrDraft)
	zero := 0
	request.Rows[0].Quantity = &zero
	_, err = FreezeInitialInventory(request, loc, snapshot)
	require.NoError(t, err)
	loc.Name = "Changed"
	_, err = FreezeInitialInventory(request, loc, snapshot)
	require.ErrorIs(t, err, ErrDraft)
	request.LocationHash = loc.Hash()
	request.Rows[1].SourceID = "row-38"
	_, err = FreezeInitialInventory(request, loc, snapshot)
	require.ErrorIs(t, err, ErrDraft)
	request.Rows[1].SourceID = "row-40"
	snapshot.Variants[0].SKU = strings.Repeat(" ", 3)
	_, err = FreezeInitialInventory(request, loc, snapshot)
	require.ErrorIs(t, err, ErrDraft)
}
