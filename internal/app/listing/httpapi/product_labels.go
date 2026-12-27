package listinghttp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
)

// Only decorate reads. Transfer receipts and command inputs stay unchanged.
type preparationView struct {
	preparation.Preparation
	Product *preparation.ProductLabel `json:"product,omitempty"`
}

func preparationViews(ctx context.Context, sources *preparation.SourceSelector, items []preparation.Preparation) []preparationView {
	picks := make([]preparation.ProductPick, len(items))
	for i, item := range items {
		picks[i] = preparation.ProductPick{PreparationID: item.ID}
	}
	labels := sources.ProductLabels(ctx, picks)
	views := make([]preparationView, len(items))
	for i, item := range items {
		views[i] = preparationView{Preparation: item, Product: labels[picks[i]]}
	}
	return views
}
