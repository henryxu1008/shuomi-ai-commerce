package listinghttp

import (
	"context"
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
