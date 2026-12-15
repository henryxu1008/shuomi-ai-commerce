package shopify

import (
	"cmp"
	"errors"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/description"
)

const MaxDraftImages = 12
const ExpandedDraftImages = 11
const maxDraftOptions = 3

var ErrDraft = errors.New("invalid Shopify draft")

var pricePattern = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,11})(?:\.[0-9]{1,4})?$`)

// Input contains explicit prices in the displayed shop currency and references
// to approved images. The saved product supplies the remaining facts.
type Input struct {
	InitialInventory   *InitialInventoryInput `json:"initialInventory,omitempty"`
	InventoryLocations bool                   `json:"inventoryLocations,omitempty"`
	Currency           string                 `json:"currency"`
	Prices             []string               `json:"prices"`
	ImageIDs           []string               `json:"imageIds,omitempty"`
	VariantImageIDs    []string               `json:"variantImageIds,omitempty"`
}

type InventoryIdentity struct {
	VariantID string `json:"variantId"`
	ItemID    string `json:"itemId"`
}
type Draft struct {
	InventoryIDs     []InventoryIdentity `json:"-"`
	InitialInventory *InitialInventory   `json:"initialInventory,omitempty"`
	SourceKey        string              `json:"sourceKey,omitempty"`
	Title            string              `json:"title"`
	DescriptionHTML  string              `json:"descriptionHtml,omitempty"`
	Currency         string              `json:"currency"`
	Options          []DraftOption       `json:"options,omitempty"`
	Variants         []DraftVariant      `json:"variants"`
	Images           []DraftImage        `json:"images,omitempty"`
}

type DraftOption struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

type DraftVariant struct {
	SKU        string   `json:"sku,omitempty"`
	Price      string   `json:"price"`
	Values     []string `json:"values,omitempty"`
	ImageIndex int      `json:"imageIndex,omitempty"`
}

type DraftImage struct {
	URL string `json:"url"`
	Alt string `json:"alt,omitempty"`
}

type ProductObservation struct {
	InventoryIDs    []InventoryIdentity `json:"-"`
	ID              string              `json:"id"`
	Status          string              `json:"status"`
	Media           []string            `json:"media,omitempty"`
	MediaIncomplete bool                `json:"mediaIncomplete,omitempty"`
}

func (p ProductObservation) Valid() bool {
	if !productGID.MatchString(p.ID) || len(p.Media) > MaxDraftImages {
		return false
	}
	switch p.Status {
	case "DRAFT", "ACTIVE", "ARCHIVED", "UNLISTED":
	default:
		return false
	}
	for _, status := range p.Media {
		switch status {
		case "UPLOADED", "PROCESSING", "READY", "FAILED", "UNKNOWN":
		default:
			return false
		}
	}
	return true
}

var productGID = regexp.MustCompile(`^gid://shopify/Product/[1-9][0-9]{0,19}$`)

type DraftProductCheck struct {
	PriceCount int                  `json:"priceCount"`
	Problem    *DraftProductProblem `json:"problem,omitempty"`
}

type DraftProductProblem struct {
	Field   string `json:"field"`
	Variant int    `json:"variant,omitempty"` // One-based when the issue belongs to a variant.
	Option  string `json:"option,omitempty"`
}

// InspectDraftProduct reports what is required from the exact same snapshot
// that BuildDraft validates. Prices are entered for the selected store.
func InspectDraftProduct(snapshot catalog.ProductSnapshot) DraftProductCheck {
	variants := draftVariants(snapshot)
	_, problem := buildDraftProduct(snapshot, variants)
	if problem != nil && problem.Field == "variantOptions" {
		if missing := findMissingVariantOption(variants); missing != nil {
			problem = missing
		}
	}
	return DraftProductCheck{PriceCount: len(variants), Problem: problem}
}

// A SKU that already has every recorded option can identify omissions in
// other SKUs. When their option sets disagree, keep the consistency error.
func findMissingVariantOption(variants []catalog.Variant) *DraftProductProblem {
	complete := slices.MaxFunc(variants, func(a, b catalog.Variant) int {
		return cmp.Compare(len(a.Attributes), len(b.Attributes))
	})
	if len(complete.Attributes) > maxDraftOptions {
		return nil
	}
	names := make([]string, 0, len(complete.Attributes))
	for _, option := range complete.Attributes {
		if !draftText(option.Name) || slices.ContainsFunc(names, func(name string) bool { return strings.EqualFold(name, option.Name) }) {
			return nil
		}
		names = append(names, option.Name)
	}

	var missing *DraftProductProblem
	for i, variant := range variants {
		remaining := slices.Clone(names)
		for _, option := range variant.Attributes {
			index := slices.Index(remaining, option.Name)
			if index < 0 || !draftText(option.Value) {
				return nil
			}
			remaining = slices.Delete(remaining, index, index+1)
		}
		if missing == nil && len(remaining) > 0 {
			missing = &DraftProductProblem{Field: "variantOptionMissing", Variant: i + 1, Option: remaining[0]}
		}
	}
	return missing
}

func (check DraftProductCheck) AcceptsPrices(prices []string) bool {
	return check.Problem == nil && validDraftPrices(prices, check.PriceCount)
}

func validDraftPrices(prices []string, count int) bool {
	return count > 0 && len(prices) == count && !slices.ContainsFunc(prices, func(price string) bool {
		return !pricePattern.MatchString(price)
	})
}

func draftVariants(snapshot catalog.ProductSnapshot) []catalog.Variant {
	if len(snapshot.Variants) == 0 {
		return []catalog.Variant{{}}
	}
	return snapshot.Variants
}

func buildDraftProduct(snapshot catalog.ProductSnapshot, variants []catalog.Variant) (Draft, *DraftProductProblem) {
	if !draftText(snapshot.Title) {
		return Draft{}, &DraftProductProblem{Field: "title"}
	}
	if len(variants) > 30 {
		return Draft{}, &DraftProductProblem{Field: "variantCount"}
	}
	if len(variants[0].Attributes) > maxDraftOptions {
		return Draft{}, &DraftProductProblem{Field: "optionCount"}
	}
	result := Draft{Title: snapshot.Title}
	for _, attribute := range variants[0].Attributes {
		if !draftText(attribute.Name) || slices.ContainsFunc(result.Options, func(option DraftOption) bool { return strings.EqualFold(option.Name, attribute.Name) }) {
			return Draft{}, &DraftProductProblem{Field: "optionName", Variant: 1}
		}
		result.Options = append(result.Options, DraftOption{Name: attribute.Name})
	}
	seen := make(map[string]bool, len(variants))
	for i, variant := range variants {
		if variant.SKU != "" && (!draftText(variant.SKU) || utf8.RuneCountInString(variant.SKU) > 128) {
			return Draft{}, &DraftProductProblem{Field: "sku", Variant: i + 1}
		}
		optionValues := make([]string, len(result.Options))
		for _, attribute := range variant.Attributes {
			position := slices.IndexFunc(result.Options, func(option DraftOption) bool { return option.Name == attribute.Name })
			if position < 0 || optionValues[position] != "" {
				return Draft{}, &DraftProductProblem{Field: "variantOptions", Variant: i + 1}
			}
			if attribute.Value == "" {
				return Draft{}, &DraftProductProblem{Field: "variantOptionMissing", Variant: i + 1, Option: attribute.Name}
			}
			if !draftText(attribute.Value) {
				return Draft{}, &DraftProductProblem{Field: "variantOptionValue", Variant: i + 1, Option: attribute.Name}
			}
			optionValues[position] = attribute.Value
			for _, value := range result.Options[position].Values {
				if value != attribute.Value && strings.EqualFold(value, attribute.Value) {
					return Draft{}, &DraftProductProblem{Field: "variantOptionValue", Variant: i + 1, Option: attribute.Name}
				}
			}
			if !slices.Contains(result.Options[position].Values, attribute.Value) {
				result.Options[position].Values = append(result.Options[position].Values, attribute.Value)
			}
		}
		if missing := slices.Index(optionValues, ""); missing >= 0 {
			return Draft{}, &DraftProductProblem{Field: "variantOptionMissing", Variant: i + 1, Option: result.Options[missing].Name}
		}
		key := strings.Join(optionValues, "\x00")
		if seen[key] {
			return Draft{}, &DraftProductProblem{Field: "duplicateVariant", Variant: i + 1}
		}
		seen[key] = true
		result.Variants = append(result.Variants, DraftVariant{SKU: variant.SKU, Values: optionValues})
	}
	if plain := snapshot.PlainDescription(); plain != "" {
		result.DescriptionHTML = "<p>" + html.EscapeString(plain) + "</p>"
		if description.Validate(result.DescriptionHTML, description.HTML, []string{}) != nil {
			return Draft{}, &DraftProductProblem{Field: "description"}
		}
	}
	return result, nil
}

// PreviewOwnDraft projects owned photo URLs before the user has chosen to
// save a product. This result cannot be submitted as a target or an approval.
func PreviewOwnDraft(snapshot catalog.ProductSnapshot, currency string, prices, urls, variantURLs []string) (Draft, error) {
	return assembleDraft(Input{Currency: currency, Prices: prices, ImageIDs: urls, VariantImageIDs: variantURLs}, snapshot, currency, func(url string) string { return url })
}

func BuildDraft(input Input, snapshot catalog.ProductSnapshot, inventory asset.ApprovedAssetInventory, currency string) (Draft, error) {
	return assembleDraft(input, snapshot, currency, func(id string) string {
		index := slices.IndexFunc(inventory.Assets, func(item asset.ApprovedAsset) bool { return id == item.ID })
		if index < 0 || inventory.Assets[index].Role == asset.RoleDesign {
			return ""
		}
		return inventory.Assets[index].URL
	})
}

func assembleDraft(input Input, snapshot catalog.ProductSnapshot, currency string, imageURL func(string) string) (Draft, error) {
	if input.InitialInventory != nil || input.InventoryLocations || currency == "" || input.Currency != currency || len(input.ImageIDs) > MaxDraftImages {
		return Draft{}, ErrDraft
	}
	variants := draftVariants(snapshot)
	if !validDraftPrices(input.Prices, len(variants)) || len(input.VariantImageIDs) != 0 && len(input.VariantImageIDs) != len(variants) {
		return Draft{}, ErrDraft
	}
	result, problem := buildDraftProduct(snapshot, variants)
	if problem != nil {
		return Draft{}, ErrDraft
	}
	result.Currency = currency
	for i := range result.Variants {
		result.Variants[i].Price = input.Prices[i]
		if len(input.VariantImageIDs) > 0 && input.VariantImageIDs[i] != "" {
			index := slices.Index(input.ImageIDs, input.VariantImageIDs[i]) + 1
			if index == 0 {
				return Draft{}, ErrDraft
			}
			result.Variants[i].ImageIndex = index
		}
	}
	var included []string
	for _, id := range input.ImageIDs {
		url := imageURL(id)
		if slices.Contains(included, url) || !validDraftImageURL(url) {
			return Draft{}, ErrDraft
		}
		included = append(included, url)
		result.Images = append(result.Images, DraftImage{URL: url})
	}
	return result, nil
}

func validDraftImageURL(value string) bool {
	if len(value) > 2048 || strings.ContainsAny(value, "\\ \x00\r\n\t") {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil && parsed.Fragment == ""
}

func draftText(value string) bool {
	return value != "" && utf8.ValidString(value) && strings.TrimSpace(value) == value && utf8.RuneCountInString(value) <= 255 && strings.IndexFunc(value, unicode.IsControl) < 0
}
