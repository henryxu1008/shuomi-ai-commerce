package shopify

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShopifyChannelGalleryRejectsReplacedContentAtTheSamePosition(t *testing.T) {
	approved := sha256.Sum256([]byte("approved original image"))
	other := sha256.Sum256([]byte("replacement image"))
	const imageID = "gid://shopify/MediaImage/9"
	gallery := []channelProductMedia{{ID: imageID, Status: "READY", Type: "IMAGE"}}
	hashes := []string{hex.EncodeToString(approved[:])}
	evidence := []DraftGalleryEvidence{{ID: imageID, Status: "READY", Type: "IMAGE", DraftMediaFingerprint: DraftMediaFingerprint{Hash: approved}}}
	require.True(t, matchesChannelGallery(gallery, evidence, hashes))
	evidence[0].Hash = other
	require.False(t, matchesChannelGallery(gallery, evidence, hashes), "matching count and position do not verify the contents")
	evidence[0].Hash = approved
	evidence[0].ID = "gid://shopify/MediaImage/10"
	require.False(t, matchesChannelGallery(gallery, evidence, hashes), "the contents must also belong to the currently observed media ID")
}

func TestInventoryChannelRequiresOriginalVariantIDs(t *testing.T) {
	ids := []InventoryIdentity{{VariantID: "gid://shopify/ProductVariant/8"}, {VariantID: "gid://shopify/ProductVariant/5"}}
	rows := []channelProductVariant{{ID: ids[1].VariantID, SKU: "b"}, {ID: ids[0].VariantID, SKU: "a"}}
	aligned, err := alignChannelInventory(rows, ids)
	require.NoError(t, err)
	require.Equal(t, "a", aligned[0].SKU)
	rows[0].ID = "gid://shopify/ProductVariant/9"
	_, err = alignChannelInventory(rows, ids)
	require.ErrorIs(t, err, ErrChannelProductChanged)
}
