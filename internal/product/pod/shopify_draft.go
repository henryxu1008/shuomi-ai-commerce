package pod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

const ShopifyDraftPODSourcePlatform = collection.PODShopifyDraftSourcePlatform

var (
	draftCurrency = regexp.MustCompile(`^[A-Z]{3}$`)
	draftPrice    = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,8})\.[0-9]{2}$`)
)

// ShopifyDraftReview holds exactly one merchant-reviewed retail variant. Price is
// decimal in the confirmed Shopify shop currency, not a supplier quote.
type ShopifyDraftReview struct {
	SKU, Size, Color, Price, Currency string
}

// PinnedRender is supplied by the controlled-media owner after saving and
// reading back the image. The browser must never supply this structure.
type PinnedRender struct {
	OriginalURL, MediaURL, SHA256 string
	Bytes                         []byte
}

type ShopifyDraftSource struct {
	SourceID, ProductKey, FinishedDigest  string
	VariantID, Price, Currency, MediaHash string
	Product                               collection.OwnProduct
}

// PrepareShopifyDraftSource prepares facts only. The caller must recheck fresh
// operation ownership, media custody, old Shopify effects, and the target shop
// before committing these inputs; this function never writes or calls a store.
func PrepareShopifyDraftSource(scope collection.Scope, o Operation, confirmed QualifiedFinished, review ShopifyDraftReview, pinned PinnedRender, shopCurrency string) (ShopifyDraftSource, error) {
	return prepareShopifyDraftSource(scope, o, confirmed, review, pinned, shopCurrency, false)
}

// PreparePrivateShopifyDraftSource never places the private mockup in the
// public image candidate list. The original publication owns its typed proof.
func PreparePrivateShopifyDraftSource(scope collection.Scope, o Operation, confirmed QualifiedFinished, review ShopifyDraftReview, raw []byte, digest string) (ShopifyDraftSource, error) {
	return prepareShopifyDraftSource(scope, o, confirmed, review, PinnedRender{Bytes: raw, SHA256: digest}, "USD", true)
}

func prepareShopifyDraftSource(scope collection.Scope, o Operation, confirmed QualifiedFinished, review ShopifyDraftReview, pinned PinnedRender, shopCurrency string, private bool) (ShopifyDraftSource, error) {
	if scope != o.Plan.Scope || o.Plan.Validate() != nil ||
		o.Finished == nil || o.Intent == nil || o.Material == nil || o.Object == nil ||
		!confirmed.MatchesIntent(*o.Intent) {
		return ShopifyDraftSource{}, ErrConflict
	}
	f := confirmed.Reference()
	also := *o.Finished
	if !slices.Equal(f.RenderURLs, also.RenderURLs) || f.OperationID != also.OperationID ||
		f.MerchantID != also.MerchantID || f.ID != also.ID || f.KeyID != also.KeyID ||
		f.TaskID != also.TaskID || f.EvidenceDigest != also.EvidenceDigest ||
		o.Object.Hash != o.Plan.Artwork.Hash || o.Material.Hash != o.Plan.Artwork.Hash {
		return ShopifyDraftSource{}, ErrConflict
	}
	intent, payload, err := BuildSync(o.Plan, *o.Material)
	if err != nil || !confirmed.MatchesIntent(intent) || !bytes.Equal(o.Payload, payload) {
		return ShopifyDraftSource{}, ErrConflict
	}
	if _, err = FinishedEnvelope(scope, o.Plan.OperationID, o.Plan, f); err != nil {
		return ShopifyDraftSource{}, err
	}
	if !ValidShopifyDraftReview(review, shopCurrency) {
		return ShopifyDraftSource{}, ErrInvalid
	}
	if len(f.RenderURLs) == 0 || (!private && (pinned.OriginalURL != f.RenderURLs[0] || !validPinnedRender(pinned))) || (private && !validRenderBytes(pinned)) {
		return ShopifyDraftSource{}, ErrInvalid
	}
	price, err := strconv.ParseFloat(review.Price, 64)
	if err != nil {
		return ShopifyDraftSource{}, ErrInvalid
	}
	// Member, actor, operation, confirmation, and store do not affect the
	// product identity. Distinct confirmed operations for this same finished
	// supplier product therefore target the same canonical catalog identity.
	sourceID, key, e := CanonicalShopifyDraftIdentity(scope, confirmed)
	if e != nil {
		return ShopifyDraftSource{}, e
	}
	variantID := collection.StableID(sourceID, o.Plan.Template.VariantID)
	product := collection.OwnProduct{Title: o.Plan.Name, Variants: []collection.OwnVariant{{
		SourceID: variantID, Title: o.Plan.Name, SKU: review.SKU, Price: price, Currency: review.Currency,
		Attributes: map[string]string{"Color": review.Color, "Size": review.Size},
	}}}
	if !private {
		product.Images = []string{pinned.MediaURL}
	}
	if _, err = collection.OwnEnvelope(sourceID, product); err != nil {
		return ShopifyDraftSource{}, ErrInvalid
	}
	return ShopifyDraftSource{SourceID: sourceID, ProductKey: key, FinishedDigest: f.EvidenceDigest,
		VariantID: variantID, Price: review.Price, Currency: review.Currency, MediaHash: pinned.SHA256, Product: product}, nil
}

func ValidShopifyDraftReview(review ShopifyDraftReview, shopCurrency string) bool {
	return draftCurrency.MatchString(review.Currency) && review.Currency == "USD" && review.Currency == shopCurrency &&
		draftPrice.MatchString(review.Price) && review.Price != "0.00" && validReviewText(review.SKU, 80) && validReviewText(review.Size, 40) && validReviewText(review.Color, 60)
}

// CanonicalShopifyDraftIdentity is used only after loading the qualified
// evidence through the original scoped operation reader.
func CanonicalShopifyDraftIdentity(scope collection.Scope, q QualifiedFinished) (string, string, error) {
	f := q.Reference()
	if scope.Validate() != nil || q.intentDigest == "" || !hexDigest(f.EvidenceDigest) || !remoteID(f.MerchantID) || !remoteID(f.ID) {
		return "", "", ErrConflict
	}
	id := collection.StableID("pod-shopify-draft-sds-v1", scope.OrganizationID, f.MerchantID, f.ID)
	return id, sourcing.SourceIdentity{SourceType: "user_input", SourcePlatform: ShopifyDraftPODSourcePlatform, SourceID: id}.SourceKey(), nil
}

func validReviewText(v string, max int) bool {
	return v != "" && len(v) <= max && utf8.ValidString(v) && v == strings.TrimSpace(v) && !strings.ContainsAny(v, "\r\n\x00")
}

func validPinnedRender(m PinnedRender) bool {
	u, err := url.Parse(m.MediaURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" ||
		u.RawQuery != "" || m.MediaURL == m.OriginalURL {
		return false
	}
	return validRenderBytes(m)
}
func validRenderBytes(m PinnedRender) bool {
	if len(m.Bytes) < 1 || len(m.Bytes) > MaxArtworkBytes ||
		!hexDigest(m.SHA256) {
		return false
	}
	h := sha256.Sum256(m.Bytes)
	if hex.EncodeToString(h[:]) != m.SHA256 {
		return false
	}
	c, format, err := image.DecodeConfig(bytes.NewReader(m.Bytes))
	if err != nil || (format != "png" && format != "jpeg") || c.Width < 1 || c.Height < 1 ||
		c.Width > 10000 || c.Height > 10000 || int64(c.Width)*int64(c.Height) > 40000000 {
		return false
	}
	im, _, err := image.Decode(bytes.NewReader(m.Bytes))
	return err == nil && im.Bounds().Dx() == c.Width && im.Bounds().Dy() == c.Height
}

type ShopifyPreparationInput struct {
	SKU      string `json:"sku"`
	Color    string `json:"color"`
	Size     string `json:"size"`
	Price    string `json:"price"`
	Currency string `json:"currency"`
}
type ShopifyPreparationPreview struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	PreviewHash string `json:"previewHash"`
}
type ShopifyPreparedOwn struct {
	ID      string             `json:"id"`
	Status  string             `json:"status"`
	Receipt collection.Receipt `json:"receipt"`
}

func (i ShopifyPreparationInput) Review() ShopifyDraftReview {
	return ShopifyDraftReview{SKU: i.SKU, Color: i.Color, Size: i.Size, Price: i.Price, Currency: i.Currency}
}
