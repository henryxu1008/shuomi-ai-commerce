package httpapi

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

type recheckImageReaders struct {
	asset.ImageSetInventoryReader
	asset.ApprovalCommitReader
}

func TestMessageListingCanRecheckMainImageWithoutImageDelivery(t *testing.T) {
	chat := &aiWorkbenchApplication{messageListings: &messageListingDependencies{}}
	readers := recheckImageReaders{}
	type currentReader = func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)
	images := &fullImageApplication{
		inventories: readers, approvals: readers,
		previewContentImage: func(context.Context, collection.Scope, asset.SourceSelectionRequest, currentReader) (asset.ContentMainImagePreview, error) {
			return asset.ContentMainImagePreview{}, nil
		},
		confirmContentImage: func(context.Context, collection.Scope, string, string, asset.SourceSelectionRequest, currentReader) (asset.ApprovalReceipt, error) {
			return asset.ApprovalReceipt{}, nil
		},
	}
	chat.attachMessageListingContentImages(images)
	require.Same(t, images, chat.messageListings.contentImages)
	require.Nil(t, chat.imageRuntime, "this path does not open image delivery tasks")
	partial := *images
	partial.confirmContentImage = nil
	chat.messageListings.contentImages = nil
	chat.attachMessageListingContentImages(&partial)
	require.Nil(t, chat.messageListings.contentImages)
}
