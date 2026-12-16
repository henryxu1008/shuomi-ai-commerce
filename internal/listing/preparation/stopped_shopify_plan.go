package preparation

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type StoppedShopifyPlanInput struct {
	PlanID, PreparationID, SourceID, StoreID string
	SourceVersion                            uint64
	Revision                                 int64
}

// ReadStoppedShopifyPlan proves the fixed single member cannot form an upload.
// Advance and Cancel serialize on the plan row. Once cancelled, no member can
// acquire an operation. This proof does not cover other plans for the product.
func (s *UploadPlanService) ReadStoppedShopifyPlan(ctx context.Context, in StoppedShopifyPlanInput) (string, error) {
	scope, err := s.authorize(ctx, PermissionManage)
	if err != nil {
		return "", err
	}
	plan, err := s.repository.ReadUploadPlan(ctx, scope, in.PlanID)
	if err != nil {
		return "", err
	}
	if plan.ID != in.PlanID || !plan.Cancelled || plan.Owner != scope || plan.Revision != in.Revision ||
		plan.Count != 1 || plan.Input.PreparationID != in.PreparationID || plan.Input.StoreID != in.StoreID ||
		plan.Input.PublicationMode != "platform_draft" || len(plan.Input.SourceIDs) != 1 || plan.Input.SourceIDs[0] != in.SourceID {
		return "", ErrConflict
	}
	members, err := s.repository.ListUploadPlanItems(ctx, scope, plan.ID, Query{Limit: 2})
	if err != nil {
		return "", err
	}
	if len(members.Items) != 1 || members.Total != 1 || members.NextCursor != "" {
		return "", ErrConflict
	}
	item := members.Items[0]
	if item.SourceID != in.SourceID || item.SourceVersion != in.SourceVersion || item.UploadOperationID != "" {
		return "", ErrConflict
	}
	return collection.Digest(plan.Input), nil
}
