package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchProductProjectionIsBoundedAndTextOnly(t *testing.T) {
	p := projectWorkbenchProduct(catalog.ProductSnapshot{Title: strings.Repeat("衣", 300), Description: "描述", SellingPoints: []string{"卖点", "二", "三", "四", "五", "六"}, Images: []catalog.Image{{URL: "https://secret.invalid/image"}}}, false)
	require.LessOrEqual(t, len(p.Title), 512)
	require.True(t, p.Truncated)
	require.Equal(t, "描述", p.Description)
	require.Len(t, p.SellingPoints, 5)
	require.NotContains(t, p.Title, "\ufffd")
}

func TestWorkbenchFullFactsProjectionKeepsExactSKUCombinations(t *testing.T) {
	snapshot := catalog.ProductSnapshot{
		Title: "Cotton T-Shirt", Description: strings.Repeat("Cotton", 683) + " 棉",
		SellingPoints: []string{"unselected selling point"},
		Variants: []catalog.Variant{
			{SKU: "black-m", Title: "unselected variant title", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "M"}},
				Price: &catalog.Price{Amount: 99}, Barcode: "barcode"},
			{SKU: "black-l", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "L"}}},
			{SKU: "white-m", Attributes: []catalog.Attribute{{Name: "Color", Value: "White"}, {Name: "Size", Value: "M"}}},
			{SKU: "sample", Attributes: []catalog.Attribute{{Name: "Size"}}},
		},
	}
	facts := projectWorkbenchProduct(snapshot, true)
	require.Equal(t, snapshot.Description, facts.Description)
	require.False(t, facts.Truncated)
	wire, err := json.Marshal(facts.Variants)
	require.NoError(t, err)
	require.JSONEq(t, `[
		{"sku":"black-m","attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}]},
		{"sku":"black-l","attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"L"}]},
		{"sku":"white-m","attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"M"}]},
		{"sku":"sample","attributes":[{"name":"Size"}]}
	]`, string(wire))
	require.Empty(t, facts.SellingPoints)
}
