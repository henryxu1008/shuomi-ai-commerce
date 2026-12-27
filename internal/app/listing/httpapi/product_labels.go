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

type uploadPlanView struct {
	preparation.UploadPlan
	Product *preparation.ProductLabel `json:"product,omitempty"`
}

func uploadPlanViews(ctx context.Context, sources *preparation.SourceSelector, items []preparation.UploadPlan) []uploadPlanView {
	picks := make([]preparation.ProductPick, len(items))
	for i, plan := range items {
		picks[i].PreparationID = plan.Input.PreparationID
		if ids := plan.Input.SourceIDs; len(ids) > 0 {
			picks[i].SourceID = ids[0]
		}
	}
	labels := sources.ProductLabels(ctx, picks)
	views := make([]uploadPlanView, len(items))
	for i, plan := range items {
		views[i] = uploadPlanView{UploadPlan: plan, Product: labels[picks[i]]}
	}
	return views
}
