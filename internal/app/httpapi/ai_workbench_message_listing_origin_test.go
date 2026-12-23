package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/stretchr/testify/require"
)

func TestMessageListingRequiresExactApplyNotJustSameItemAndVersion(t *testing.T) {
	after := aiworkbench.Subject{Kind: "own_product", ID: "same-item", CatalogVersion: "2", PublicationID: "review:r2"}
	head := listingapp.AdoptedSourceContent{ApplyReceiptID: "accepted-description-review", Version: 2, PublicationID: after.PublicationID}
	require.True(t, matchesMessageListingApply(&head, head.ApplyReceiptID, after))
	require.False(t, matchesMessageListingApply(&head, "different-review", after))
	require.False(t, matchesMessageListingApply(nil, head.ApplyReceiptID, after))
	other := head
	other.PublicationID = "review:other"
	require.False(t, matchesMessageListingApply(&other, head.ApplyReceiptID, after))
	other = head
	other.Version++
	require.False(t, matchesMessageListingApply(&other, head.ApplyReceiptID, after))
}
