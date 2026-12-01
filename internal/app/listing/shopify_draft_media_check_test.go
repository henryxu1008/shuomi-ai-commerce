package listingapp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
)

func TestExpandedShopifyDraftRequiresTwelveOrderedOriginalsAndSixVariantFiles(t *testing.T) {
	colors := []string{"Black", "Gray", "White"}
	sizes := []string{"S", "M"}
	draft := shopify.Draft{Options: []shopify.DraftOption{{Name: "Color", Values: colors}, {Name: "Size", Values: sizes}}}
	var evidence wire.DraftMediaEvidence
	var hashes []string
	for i := range 12 {
		hash := sha256.Sum256([]byte(fmt.Sprintf("approved-image-%d", i+1)))
		hashes = append(hashes, hex.EncodeToString(hash[:]))
		evidence.Gallery = append(evidence.Gallery, wire.DraftGalleryEvidence{
			ID: fmt.Sprintf("gid://shopify/MediaImage/%d", i+1), Type: "IMAGE", Status: "READY",
			DraftMediaFingerprint: wire.DraftMediaFingerprint{Hash: hash},
		})
	}
	for group, color := range colors {
		for _, size := range sizes {
			sku := color + "-" + size
			position := []int{1, 5, 12}[group]
			draft.Variants = append(draft.Variants, shopify.DraftVariant{SKU: sku, Values: []string{color, size}, ImageIndex: position})
			evidence.Variants = append(evidence.Variants, wire.DraftMediaVariant{ID: sku, SKU: sku,
				Options:  []wire.DraftMediaOption{{Name: "Size", Value: size}, {Name: "Color", Value: color}},
				MediaIDs: []string{evidence.Gallery[position-1].ID},
			})
		}
	}
	require.Equal(t, ShopifyDraftMediaCheck{Status: "verified", ImageCount: 12, Variants: 6}, compareShopifyDraftMedia(draft, hashes, evidence))

	evidence.Gallery[0], evidence.Gallery[1] = evidence.Gallery[1], evidence.Gallery[0]
	require.Equal(t, "unverified", compareShopifyDraftMedia(draft, hashes, evidence).Status)
	evidence.Gallery[0], evidence.Gallery[1] = evidence.Gallery[1], evidence.Gallery[0]
	evidence.Gallery[11].Status = "PROCESSING"
	require.Equal(t, "processing", compareShopifyDraftMedia(draft, hashes, evidence).Status)
	evidence.Gallery[11].Status = "READY"
	evidence.Variants[5].MediaIDs = []string{evidence.Gallery[4].ID}
	require.Equal(t, "unverified", compareShopifyDraftMedia(draft, hashes, evidence).Status)
	evidence.Gallery = evidence.Gallery[:11]
	require.Equal(t, "unverified", compareShopifyDraftMedia(draft, hashes, evidence).Status)
}
