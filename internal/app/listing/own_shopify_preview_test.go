package listingapp

import (
	"errors"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestPreviewOwnStock(t *testing.T) {
	east := shopify.InventoryLocation{ID: "gid://shopify/Location/1", Name: "East"}
	west := shopify.InventoryLocation{ID: "gid://shopify/Location/2", Name: "West"}
	first := InventoryLocationChoice{InventoryLocation: east, Hash: east.Hash()}
	second := InventoryLocationChoice{InventoryLocation: west, Hash: west.Hash()}
	snapshot := catalog.ProductSnapshot{Title: "Tray"}
	for _, size := range []string{"M", "S"} {
		snapshot.Variants = append(snapshot.Variants, catalog.Variant{SourceID: size, SKU: "tray-" + size, Attributes: []catalog.Attribute{{Name: "Size", Value: size}}})
	}
	rows := []collection.OwnVariant{{SourceID: "S"}, {SourceID: "M"}}
	calls := 0
	choices := []InventoryLocationChoice{first}
	read := func() ([]InventoryLocationChoice, error) { calls++; return choices, nil }
	stock, info := previewOwnStock(snapshot, rows, "", read)
	require.Nil(t, stock)
	require.Nil(t, info)
	zero, qty := 0, 100
	rows[0].Stock = &zero
	stock, info = previewOwnStock(snapshot, rows, "", read)
	require.Nil(t, stock)
	require.Equal(t, "incomplete", info.State)
	require.Zero(t, calls)
	rows[1].Stock = &qty
	stock, info = previewOwnStock(snapshot, rows, "", read)
	require.Equal(t, "ready", info.State)
	require.Equal(t, east, stock.Location)
	require.Equal(t, "tray-M", stock.Rows[0].SKU)
	require.Equal(t, 100, stock.Rows[0].Quantity)
	require.Equal(t, 0, stock.Rows[1].Quantity)
	choices = append(choices, second)
	stock, info = previewOwnStock(snapshot, rows, "", read)
	require.Nil(t, stock)
	require.Equal(t, "choose", info.State)
	choices[1].Primary = true
	stock, info = previewOwnStock(snapshot, rows, "", read)
	require.Equal(t, "ready", info.State)
	require.Equal(t, west, stock.Location)
	stock, info = previewOwnStock(snapshot, rows, east.Hash(), read)
	require.Equal(t, east, stock.Location)
	require.Equal(t, "ready", info.State)
	choices = choices[1:]
	stock, info = previewOwnStock(snapshot, rows, east.Hash(), read)
	require.Nil(t, stock)
	require.Equal(t, "changed", info.State)
	stock, info = previewOwnStock(snapshot, rows, "", func() ([]InventoryLocationChoice, error) { return nil, errors.New("missing inventory access") })
	require.Nil(t, stock)
	require.Equal(t, "unavailable", info.State)
}
