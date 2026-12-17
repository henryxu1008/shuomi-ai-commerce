package shopify

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
)

var ErrChannelProductChanged = errors.New("Shopify product differs from the confirmed draft")

const channelDraftProductQuery = `query ChannelDraftProduct($id:ID!) {
	product(id:$id) {
		id status title descriptionHtml
		metafield(namespace:"$app",key:"product_upload_source") { value }
		media(first:13,sortKey:POSITION) { pageInfo { hasNextPage } nodes { id status mediaContentType } }
		variants(first:31) {
			pageInfo { hasNextPage }
			nodes { sku price selectedOptions { name value } media(first:2) { pageInfo { hasNextPage } nodes { id } } }
		}
	}
}`

type channelProductMedia struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Type   string `json:"mediaContentType"`
}

type channelProductVariant struct {
	ID      string                       `json:"id"`
	SKU     string                       `json:"sku"`
	Price   string                       `json:"price"`
	Options []DraftMediaOption           `json:"selectedOptions"`
	Media   channelConnection[channelID] `json:"media"`
}

func (c *AdminClient) VerifyChannelProduct(ctx context.Context, expected Installation, token, productID string, draft Draft, imageHashes []string) error {
	return c.verifyChannelProduct(ctx, expected, token, productID, draft, imageHashes, false, nil)
}

// VerifyReadOnlyPODDraft checks the exact retained product ID on the original
// Shopify installation. It can never perform a creation or publication.
func (c *AdminClient) VerifyReadOnlyPODDraft(ctx context.Context, expected Installation, token, productID string, draft Draft, imageHash string) error {
	return c.verifyPODDraft(ctx, expected, token, productID, draft, imageHash, nil)
}

func (c *AdminClient) verifyPODDraft(ctx context.Context, expected Installation, token, productID string, draft Draft, imageHash string, images *http.Client) error {
	if ctx == nil || !validGID(productID, "Product") || expected.Currency != "USD" || draft.Currency != expected.Currency ||
		draft.InventoryLocation != "" || len(draft.InventoryIDs) != 0 || len(draft.Variants) != 1 || len(draft.Images) != 1 ||
		draft.Variants[0].Available != nil || !sourceKeyPattern.MatchString(imageHash) {
		return ErrDraftUnverified
	}
	if err := c.verifyReadOnlyPODInstallation(ctx, expected, token); err != nil {
		return err
	}
	return c.verifyChannelProduct(ctx, expected, token, productID, draft, []string{imageHash}, true, images)
}

func (c *AdminClient) verifyReadOnlyPODInstallation(ctx context.Context, expected Installation, token string) error {
	current, scopes, err := c.readInstallationScopes(ctx, expected.Domain, token, expected.AppID)
	if err != nil || current != expected || !slices.Contains(scopes, "read_products") {
		return ErrDraftUnverified
	}
	return nil
}

func (c *AdminClient) verifyChannelProduct(ctx context.Context, expected Installation, token, productID string, draft Draft, imageHashes []string, strictlyDraft bool, images *http.Client) error {

	if !validGID(productID, "Product") || !sourceKeyPattern.MatchString(draft.SourceKey) || len(draft.Variants) == 0 || len(imageHashes) != len(draft.Images) {
		return ErrInvalidRequest
	}
	var data struct {
		Product *struct {
			ID              string `json:"id"`
			Status          string `json:"status"`
			Title           string `json:"title"`
			DescriptionHTML string `json:"descriptionHtml"`
			Source          *struct {
				Value string `json:"value"`
			} `json:"metafield"`
			Media    channelConnection[channelProductMedia]   `json:"media"`
			Variants channelConnection[channelProductVariant] `json:"variants"`
		} `json:"product"`
	}
	query := channelDraftProductQuery
	if draft.InventoryLocation != "" || strictlyDraft {
		query = strings.Replace(query, "nodes { sku price", "nodes { id sku price", 1)
	}
	if err := c.query(ctx, expected.Domain, token, query, map[string]string{"id": productID}, &data); err != nil || data.Product == nil {
		return ErrChannelProductChanged
	}
	product := data.Product
	if product.ID != productID || product.Status != "DRAFT" && (strictlyDraft || product.Status != "ACTIVE") || product.Title != draft.Title ||
		!matchesChannelDescription(draft.DescriptionHTML, product.DescriptionHTML) || product.Source == nil || product.Source.Value != draft.SourceKey ||
		!completeChannelProductPage(product.Media, len(draft.Images)) || !completeChannelProductPage(product.Variants, len(draft.Variants)) {
		return ErrChannelProductChanged
	}
	for _, media := range product.Media.Nodes {
		if media.ID == "" || media.Type != "IMAGE" || media.Status != "READY" {
			return ErrChannelProductChanged
		}
	}
	if len(imageHashes) > 0 {
		if images == nil {
			images = newDraftOriginalClient()
			defer images.CloseIdleConnections()
		}
		evidence, err := c.readDraftMediaEvidenceInScope(ctx, expected, token, productID, images, newDraftMediaQuery, maxDraftImages, product.Status, strictlyDraft)
		if err != nil || evidence.ID != productID || !matchesChannelGallery(product.Media.Nodes, evidence.Gallery, imageHashes) {
			return ErrChannelProductChanged
		}
	}
	if draft.InventoryLocation != "" {
		aligned, e := alignChannelInventory(product.Variants.Nodes, draft.InventoryIDs)
		if e != nil {
			return e
		}
		product.Variants.Nodes = aligned
	}
	for i, expected := range draft.Variants {
		actual := product.Variants.Nodes[i]
		if (strictlyDraft && !validGID(actual.ID, "ProductVariant")) || actual.SKU != expected.SKU || normalizeChannelPrice(actual.Price) != normalizeChannelPrice(expected.Price) ||
			!matchChannelOptions(actual.Options, draft.Options, expected.Values) {
			return ErrChannelProductChanged
		}
		mediaCount := 0
		if expected.ImageIndex > 0 {
			mediaCount = 1
		}
		if !completeChannelProductPage(actual.Media, mediaCount) ||
			mediaCount == 1 && (expected.ImageIndex > len(product.Media.Nodes) || actual.Media.Nodes[0].ID != product.Media.Nodes[expected.ImageIndex-1].ID) {
			return ErrChannelProductChanged
		}
	}
	return nil
}

func matchesChannelDescription(sent, received string) bool {
	if sent == received {
		return true
	}
	// Shopify returns literal apostrophes in the single escaped text paragraph
	// produced by buildDraftProduct. Never decode markup or attribute values.
	text, start := strings.CutPrefix(sent, "<p>")
	text, end := strings.CutSuffix(text, "</p>")
	return start && end && !strings.ContainsAny(text, "<>") &&
		strings.ReplaceAll(sent, "&#39;", "'") == received
}

func completeChannelProductPage[T any](value channelConnection[T], count int) bool {
	return value.Nodes != nil && len(value.Nodes) == count && value.PageInfo.HasNextPage != nil && !*value.PageInfo.HasNextPage
}

func normalizeChannelPrice(price string) string {
	if strings.Contains(price, ".") {
		return strings.TrimSuffix(strings.TrimRight(price, "0"), ".")
	}
	return price
}

func matchChannelOptions(actual []DraftMediaOption, options []DraftOption, values []string) bool {
	if len(options) == 0 {
		return len(actual) == 1 && actual[0] == (DraftMediaOption{Name: "Title", Value: "Default Title"})
	}
	if len(actual) != len(options) || len(values) != len(options) {
		return false
	}
	for i, option := range options {
		if !slices.Contains(actual, DraftMediaOption{Name: option.Name, Value: values[i]}) {
			return false
		}
	}
	return true
}
func matchesChannelGallery(current []channelProductMedia, proven []DraftGalleryEvidence, hashes []string) bool {
	if len(current) != len(proven) || len(current) != len(hashes) {
		return false
	}
	for i, item := range proven {
		if item.ID != current[i].ID || item.Type != "IMAGE" || item.Status != "READY" ||
			item.Hash == ([32]byte{}) || hex.EncodeToString(item.Hash[:]) != hashes[i] {
			return false
		}
	}
	return true
}

func alignChannelInventory(rows []channelProductVariant, ids []InventoryIdentity) ([]channelProductVariant, error) {
	if len(ids) == 0 || len(rows) != len(ids) {
		return nil, ErrChannelProductChanged
	}
	result := make([]channelProductVariant, len(ids))
	for _, row := range rows {
		i := slices.IndexFunc(ids, func(id InventoryIdentity) bool { return id.VariantID == row.ID })
		if i < 0 || !validGID(row.ID, "ProductVariant") || result[i].ID != "" {
			return nil, ErrChannelProductChanged
		}
		result[i] = row
	}
	return result, nil
}
