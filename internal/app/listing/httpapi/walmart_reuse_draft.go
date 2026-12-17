package listinghttp

import (
	"context"

	"github.com/gin-gonic/gin"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func handleWalmartCopyDraft(ctx context.Context, c *gin.Context, app *listingapp.Application, action string) (listingapp.TargetCopyDraftView, error) {
	var none listingapp.TargetCopyDraftView
	if app.WalmartDrafts == nil {
		return none, preparation.ErrNotFound
	}
	itemID, storeID := c.Param("item_id"), c.Param("store_id")
	if !collection.ValidID(itemID) || !collection.ValidID(storeID) || len(c.Request.Header.Values("Content-Encoding")) != 0 {
		return none, preparation.ErrInvalid
	}
	switch action {
	case "walmart-copy-draft":
		return app.WalmartDrafts.Read(ctx, itemID, storeID, "")
	case "walmart-copy-draft-command":
		key := c.Param("key")
		if !collection.ValidID(key) {
			return none, preparation.ErrInvalid
		}
		return app.WalmartDrafts.Read(ctx, itemID, storeID, key)
	case "save-walmart-copy-draft":
		var body struct {
			ReceiptID        string `json:"receiptId"`
			OriginProof      string `json:"originProof"`
			TargetProof      string `json:"targetProof"`
			ExpectedRevision *int64 `json:"expectedRevision"`
			Content          struct {
				Title       *string `json:"title"`
				Description *string `json:"description"`
			} `json:"content"`
		}
		key, err := listingBodyLimit(c.Request, &body, true, completiondraft.MaxPayloadBytes+512)
		if err != nil || body.ExpectedRevision == nil || body.Content.Title == nil || body.Content.Description == nil {
			return none, preparation.ErrInvalid
		}
		in := copydraft.SaveInput{ReceiptID: body.ReceiptID, OriginProof: body.OriginProof, TargetProof: body.TargetProof, ExpectedRevision: *body.ExpectedRevision,
			Content: copydraft.Text{Title: *body.Content.Title, Description: *body.Content.Description}}
		if in.Validate() != nil {
			return none, preparation.ErrInvalid
		}
		return app.WalmartDrafts.Save(ctx, itemID, storeID, key, in)
	}
	return none, preparation.ErrInvalid
}
