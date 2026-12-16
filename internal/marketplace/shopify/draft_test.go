package shopify

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/stretchr/testify/require"
)

func TestUnsavedPreviewUsesRealDraftRulesWithoutApprovingImages(t *testing.T) {
	product := catalog.ProductSnapshot{Title: "Tray", Variants: []catalog.Variant{{SKU: "TRAY"}}}
	urls := []string{"https://media.example/top", "https://media.example/front"}
	preview, err := PreviewOwnDraft(product, "USD", []string{"24.99"}, urls, []string{urls[1]})
	require.NoError(t, err)
	require.Equal(t, urls[0], preview.Images[0].URL)
	require.Equal(t, 2, preview.Variants[0].ImageIndex)
	input := Input{Currency: "USD", Prices: []string{"24.99"}, ImageIDs: urls, VariantImageIDs: []string{urls[1]}}
	_, err = BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.ErrorIs(t, err, ErrDraft)
	_, err = PreviewOwnDraft(product, "USD", input.Prices, urls, []string{"https://media.example/unknown"})
	require.ErrorIs(t, err, ErrDraft)
	_, err = PreviewOwnDraft(product, "USD", input.Prices, []string{urls[1], urls[1]}, nil)
	require.ErrorIs(t, err, ErrDraft)
}

func TestBuildDraftRejectsOptionsShopifyCannotDistinguish(t *testing.T) {
	product := catalog.ProductSnapshot{Title: "Sample", Variants: []catalog.Variant{
		{SKU: "red-a", Attributes: []catalog.Attribute{{Name: "Color", Value: "Red"}}},
		{SKU: "red-b", Attributes: []catalog.Attribute{{Name: "Color", Value: "red"}}},
	}}
	input := Input{Currency: "USD", Prices: []string{"1", "2"}}
	_, err := BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.ErrorIs(t, err, ErrDraft)
	product.Variants[1].Attributes[0].Value = "Blue"
	draft, err := BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.NoError(t, err)
	require.Equal(t, []string{"Red", "Blue"}, draft.Options[0].Values)
	require.Equal(t, "2", draft.Variants[1].Price)
	_, err = BuildDraft(input, product, asset.ApprovedAssetInventory{}, "EUR")
	require.ErrorIs(t, err, ErrDraft)
}

func TestBuildDraftBindsVariantToFrozenApprovedGalleryOrder(t *testing.T) {
	product := catalog.ProductSnapshot{Title: "Sample", Variants: []catalog.Variant{
		{SKU: "red", Attributes: []catalog.Attribute{{Name: "Color", Value: "Red"}}},
		{SKU: "blue", Attributes: []catalog.Attribute{{Name: "Color", Value: "Blue"}}},
	}}
	inventory := asset.ApprovedAssetInventory{Assets: []asset.ApprovedAsset{
		{ID: "red", URL: "https://localhost:36522/red.png"},
		{ID: "blue", URL: "https://localhost:36522/blue.png"},
	}}
	var input Input
	require.NoError(t, json.Unmarshal([]byte(`{"currency":"USD","prices":["1","2"],"imageIds":["blue","red"],"variantImageIds":["red","blue"]}`), &input))
	draft, err := BuildDraft(input, product, inventory, "USD")
	require.NoError(t, err)
	encoded, err := json.Marshal(draft.Variants)
	require.NoError(t, err)
	require.JSONEq(t, `[{"sku":"red","price":"1","values":["Red"],"imageIndex":2},{"sku":"blue","price":"2","values":["Blue"],"imageIndex":1}]`, string(encoded))
	require.NoError(t, json.Unmarshal([]byte(`{"variantImageIds":["outside","blue"]}`), &input))
	_, err = BuildDraft(input, product, inventory, "USD")
	require.ErrorIs(t, err, ErrDraft)
}

func TestInspectDraftProductUsesCurrentProductRequirements(t *testing.T) {
	product := catalog.ProductSnapshot{Title: "Travel mug", Variants: []catalog.Variant{
		{SKU: "black-m", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "M"}}},
		{SKU: "white-m", Attributes: []catalog.Attribute{{Name: "Color", Value: "White"}}},
	}}
	check := InspectDraftProduct(product)
	require.Equal(t, 2, check.PriceCount)
	require.Equal(t, &DraftProductProblem{Field: "variantOptionMissing", Variant: 2, Option: "Size"}, check.Problem)
	input := Input{Currency: "USD", Prices: []string{"12.50", "13.50"}}
	_, err := BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.ErrorIs(t, err, ErrDraft)
	// Variant order does not determine which SKU is missing a saved option.
	product.Variants[0], product.Variants[1] = product.Variants[1], product.Variants[0]
	require.Equal(t, &DraftProductProblem{Field: "variantOptionMissing", Variant: 1, Option: "Size"}, InspectDraftProduct(product).Problem)
	_, err = BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.ErrorIs(t, err, ErrDraft)
	product.Variants[0], product.Variants[1] = product.Variants[1], product.Variants[0]

	product.Variants[1].Attributes = append(product.Variants[1].Attributes, catalog.Attribute{Name: "Style", Value: "Gloss"})
	require.Equal(t, &DraftProductProblem{Field: "variantOptions", Variant: 2}, InspectDraftProduct(product).Problem)
	product.Variants[1].Attributes = product.Variants[1].Attributes[:1]

	product.Variants[1].Attributes = append(product.Variants[1].Attributes, catalog.Attribute{Name: "Size", Value: "M"})
	require.Nil(t, InspectDraftProduct(product).Problem)
	_, err = BuildDraft(input, product, asset.ApprovedAssetInventory{}, "USD")
	require.NoError(t, err)

	other := catalog.ProductSnapshot{Title: "Hand coffee grinder"}
	require.Equal(t, DraftProductCheck{PriceCount: 1}, InspectDraftProduct(other))
	_, err = BuildDraft(Input{Currency: "USD", Prices: []string{"25"}}, other, asset.ApprovedAssetInventory{}, "USD")
	require.NoError(t, err)
}
