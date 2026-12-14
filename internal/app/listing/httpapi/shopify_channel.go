package listinghttp

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"net/http"

	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
)

func handleShopifyChannel(ctx context.Context, app *listingapp.Application, action, permission string, r *http.Request) (any, error) {
	if app.ShopifyChannel == nil {
		return nil, preparation.ErrUnavailable
	}
	scope, err := app.Authorization.Authorize(ctx, permission)
	if err != nil {
		return nil, err
	}
	if action == "shopify-channel-delivery" {
		var q struct {
			SourceID    string                      `json:"sourceId"`
			StoreID     string                      `json:"storeId"`
			ReceiptID   string                      `json:"receiptId"`
			Destination shopify.DeliveryDestination `json:"destination,omitempty"`
		}
		if _, e := listingBody(r, &q, false); e != nil {
			return nil, e
		}
		return app.ShopifyChannel.DeliveryPreview(ctx, scope, listingapp.ShopifyChannelInput{SourceID: q.SourceID, StoreID: q.StoreID, ReceiptID: q.ReceiptID}, q.Destination)
	}
	var in struct {
		listingapp.ShopifyChannelInput
		PublicationID string `json:"publicationId,omitempty"`
	}
	key, err := listingBody(r, &in, action == "shopify-channel-confirm")
	if err != nil {
		return nil, err
	}
	switch action {
	case "shopify-channel-preview":
		if in.PublicationID != "" || in.PreviewHash != "" || !in.ExpiresAt.IsZero() {
			return nil, preparation.ErrInvalid
		}
		return app.ShopifyChannel.Preview(ctx, scope, in.ShopifyChannelInput)
	case "shopify-channel-confirm":
		if in.PublicationID != "" {
			return nil, preparation.ErrInvalid
		}
		return app.ShopifyChannel.Confirm(ctx, scope, key, in.ShopifyChannelInput)
	case "shopify-channel-result":
		if in.PreviewHash != "" || !in.ExpiresAt.IsZero() {
			return nil, preparation.ErrInvalid
		}
		return app.ShopifyChannel.Result(ctx, scope, in.ShopifyChannelInput, in.PublicationID)
	default:
		return nil, preparation.ErrInvalid
	}
}
