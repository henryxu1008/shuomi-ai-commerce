package httpapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
)

func TestProjectAdoptedSheinPreviewUsesSavedCopyAndOnlyExplicitSKUPackaging(t *testing.T) {
	snapshot := catalog.ProductSnapshot{
		Title:          "Stainless Steel Manual Coffee Grinder",
		SellingPoints:  []string{"Made of stainless steel.", "Uses a hand crank."},
		Specifications: &catalog.Specifications{Package: &catalog.PackageInfo{Quantity: 10, Dimensions: &catalog.Dimensions{Length: 5, Unit: "cm"}}},
		Variants: []catalog.Variant{
			{SKU: "blank", Stock: new(8)},
			{SKU: "measured", Packaging: &catalog.SKUPackaging{WidthCm: new(2.5), WeightGrams: new(150.0)}},
		},
	}
	preview, err := projectAdoptedSheinPreview(context.Background(), "selected-item", 2, snapshot)
	require.NoError(t, err)
	require.Equal(t, snapshot.Title, preview.Title)
	require.Equal(t, snapshot.SellingPoints, preview.SellingPoints)
	require.Len(t, preview.SKUs, 2)
	require.Equal(t, "blank", preview.SKUs[0].Label)
	require.Nil(t, preview.SKUs[0].Packaging)
	require.Equal(t, snapshot.Variants[1].Packaging, preview.SKUs[1].Packaging)
	snapshot.Variants = nil
	preview, err = projectAdoptedSheinPreview(context.Background(), "selected-item", 2, snapshot)
	require.NoError(t, err)
	require.Empty(t, preview.SKUs)
}
