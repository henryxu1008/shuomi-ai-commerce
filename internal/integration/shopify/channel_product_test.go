package shopify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelProductDescriptionReadback(t *testing.T) {
	const original = "<p>Women&#39;s &amp; men&#39;s slippers</p>"
	const observed = "<p>Women's &amp; men's slippers</p>"
	for _, tc := range []struct {
		name, sent, received string
		match                bool
	}{
		{"unchanged", original, original, true},
		{"Shopify returns literal apostrophes", original, observed, true},
		{"different text", original, "<p>Women's &amp; men's boots</p>", false},
		{"different spacing", original, "<p>Women's &amp; men's  slippers</p>", false},
		{"different tags", original, "<p><b>Women's</b> &amp; men's slippers</p>", false},
		{"literal entity in input", "<p>Women&amp;#39;s</p>", "<p>Women&#39;s</p>", false},
		{"escaped markup", "<p>&lt;b&gt;Women&#39;s&lt;/b&gt;</p>", "<p><b>Women's</b></p>", false},
		{"nested attributes", "<p><a title='Women&#39;s'>Link</a></p>", "<p><a title='Women's'>Link</a></p>", false},
		{"different escape", "<p>Women&#39;s &amp; men</p>", "<p>Women's & men</p>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := productDraft()
			draft.DescriptionHTML = tc.sent
			description, err := json.Marshal(tc.received)
			require.NoError(t, err)
			body := `{"data":{"product":{"id":"gid://shopify/Product/55","status":"DRAFT","title":"Sample",
				"descriptionHtml":` + string(description) + `,"metafield":{"value":"` + fixtureSourceKey + `"},
				"media":{"nodes":[],"pageInfo":{"hasNextPage":false}},
				"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"sku":"SAMPLE-GREEN","price":"15.90",
				"selectedOptions":[{"name":"Color","value":"Green"}],"media":{"nodes":[],"pageInfo":{"hasNextPage":false}}}]}}}}`
			client := NewAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				var request struct{ Query string }
				require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
				require.Equal(t, channelDraftProductQuery, request.Query)
				return fixtureResponse(http.StatusOK, body), nil
			})})
			err = client.VerifyChannelProduct(t.Context(), productInstallation(), "fixture-token", "gid://shopify/Product/55", draft, nil)
			if tc.match {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrChannelProductChanged)
			}
		})
	}
}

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
