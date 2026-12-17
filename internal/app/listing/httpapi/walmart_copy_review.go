package listinghttp

import (
	"context"

	"github.com/gin-gonic/gin"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

const walmartReviewRequestLimit = 16 << 10

func handleWalmartCopyReview(ctx context.Context, c *gin.Context, app *listingapp.Application, action string) (any, error) {
	if app.WalmartCopyReview == nil {
		return nil, preparation.ErrNotFound
	}
	itemID, storeID := c.Param("item_id"), c.Param("store_id")
	if !collection.ValidID(itemID) || !collection.ValidID(storeID) || len(c.Request.Header.Values("Content-Encoding")) > 0 {
		return nil, preparation.ErrInvalid
	}
	switch action {
	case "walmart-rule-capture-catalog":
		if c.Request.URL.ForceQuery {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartRuleCapture.RuleCatalog(ctx, itemID, storeID)
	case "walmart-rule-capture-command":
		if c.Request.URL.ForceQuery || !collection.ValidID(c.Param("key")) {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartRuleCapture.RuleCaptureCommand(ctx, itemID, storeID, c.Param("key"))
	case "walmart-rule-capture-save":
		if c.Request.URL.ForceQuery {
			return nil, preparation.ErrInvalid
		}
		var in copydraft.RuleCaptureInput
		key, e := listingBodyLimit(c.Request, &in, true, 1024)
		if e != nil || !in.Valid() {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartRuleCapture.CaptureRule(ctx, itemID, storeID, key, in)
	case "walmart-copy-review-options":
		return app.WalmartCopyReview.Options(ctx, itemID, storeID)
	case "walmart-copy-review-fields":
		rule := c.Param("rule_id")
		if !collection.ValidID(rule) {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartCopyReview.Requirements(ctx, itemID, storeID, rule)
	case "prepare-walmart-copy-review":
		var in copydraft.ReviewInput
		if _, e := listingBodyLimit(c.Request, &in, false, walmartReviewRequestLimit); e != nil || !in.Valid() {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartCopyReview.Prepare(ctx, itemID, storeID, in)
	case "confirm-walmart-copy-review":
		var in copydraft.ReviewConfirm
		key, e := listingBodyLimit(c.Request, &in, true, walmartReviewRequestLimit)
		if e != nil || !in.Valid() {
			return nil, preparation.ErrInvalid
		}
		return app.WalmartCopyReview.Confirm(ctx, itemID, storeID, key, in)
	}
	return nil, preparation.ErrInvalid
}
