package pod

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// SupplierCatalogReader describes observed catalog facts, not a design,
// approved artwork, stock commitment, sellable SKU or supplier order.
type SupplierCatalogReader interface {
	ListCatalog(context.Context, CatalogAccess, CatalogQuery) (CatalogPage, error)
	ReadCatalog(context.Context, CatalogAccess, CatalogSelection) (CatalogDetail, error)
}

// CatalogAccess is constructed by the current application owner from live
// membership and an exact account selection. Every external read checks again
// before resolving credentials, before dispatch and before releasing facts.
type CatalogAccess struct {
	Scope      collection.Scope
	Connection SupplierConnection
	Recheck    func(context.Context) error
}

func (a CatalogAccess) Authorize(ctx context.Context, provider string) error {
	if ctx == nil || ctx.Err() != nil || a.Scope.Validate() != nil || !validSupplier(a.Connection, a.Scope) ||
		a.Connection.Provider != provider || a.Recheck == nil {
		return ErrForbidden
	}
	if err := a.Recheck(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	return nil
}

const MaxCatalogPageSize = 50
const MaxCatalogProducts = 10000
const MaxCatalogVariants = 1024

type CatalogQuery struct {
	Page, Size                       int
	Keyword, CategoryID, ProductType string
}

func (q CatalogQuery) Validate() error {
	if q.Page < 1 || q.Page > 10000 || q.Size < 1 || q.Size > MaxCatalogPageSize ||
		(q.Keyword != "" && !catalogText(q.Keyword, 200)) || (q.CategoryID != "" && !ValidCatalogID(q.CategoryID)) ||
		(q.ProductType != "" && !ValidCatalogID(q.ProductType)) {
		return ErrInvalid
	}
	return nil
}

// ManufacturerID identifies a print factory, not a supplier connection or
// merchant shop. Only an explicitly requested manufacturer may yield variants.
type CatalogSelection struct{ ProductID, ManufacturerID string }

func (s CatalogSelection) Validate() error {
	if !ValidCatalogID(s.ProductID) || (s.ManufacturerID != "" && !ValidCatalogID(s.ManufacturerID)) {
		return ErrInvalid
	}
	return nil
}

type CatalogImage struct{ Kind, URL string }
type CatalogSummary struct {
	ID, Name, Description, Brand, Model, CategoryName string
	Images                                            []CatalogImage
}
type CatalogManufacturer struct{ ID, Name, Country, Region, City string }
type CatalogOption struct{ Name, Value string }

// CatalogAmount preserves the supplier's original decimal literal. A blank
// Currency is unknown, and OriginalPrice is not an actionable quote.
type CatalogAmount struct{ Amount, Currency string }
type CatalogGeometry struct {
	Width, Height int
	Unit          string
}
type CatalogPlacement struct {
	Code, Name, Position, DecorationMethod string
	Geometry                               *CatalogGeometry
}
type CatalogPrintGroup struct {
	Whole bool
	Areas []CatalogPlacement
}
type CatalogVariant struct {
	ID, Name          string
	Options           []CatalogOption
	OriginalPrice     *CatalogAmount
	DecorationMethods []string
	Placements        []CatalogPlacement
}
type CatalogEvidence struct {
	Protocol, SpecificationSHA256, Endpoint, SHA256 string
	ObservedAt                                      time.Time
}

type CatalogPage struct {
	Connection SupplierConnection
	Query      CatalogQuery
	Page, Size int
	Total      int64
	Items      []CatalogSummary
	Evidence   CatalogEvidence
}

// CatalogAvailableSubset records a documented provider filter, never a
// reserved SKU or an inventory quantity.
const CatalogAvailableSubset = "available_subset"

type CatalogDetail struct {
	Connection    SupplierConnection
	Selection     CatalogSelection
	Product       CatalogSummary
	Manufacturers []CatalogManufacturer
	Variants      []CatalogVariant
	VariantFilter string
	// PrintKK documents product-level groups, not a relationship to each
	// specification. Do not flatten/attach these groups to individual variants.
	ProductPrintGroups []CatalogPrintGroup
	Evidence           []CatalogEvidence
	// Missing facts describe absent supplier data, not guessed zero values.
	Missing []string
}

// StableVersion binds normalized facts and protocol revisions without making a
// new observation time or document formatting change a different product.
func (d CatalogDetail) StableVersion() string {
	type protocol struct{ Contract, Schema string }
	proofs := make([]protocol, 0, len(d.Evidence))
	for _, e := range d.Evidence {
		proofs = append(proofs, protocol{e.Protocol, e.SpecificationSHA256})
	}
	copy := d
	copy.Evidence = nil
	return collection.Digest(struct {
		Detail    CatalogDetail
		Protocols []protocol
	}{copy, proofs})
}

func (p CatalogPage) Validate(a CatalogAccess, q CatalogQuery) error {
	if q.Validate() != nil {
		return ErrInvalid
	}
	offset := int64(q.Page-1) * int64(q.Size)
	if p.Connection != a.Connection || p.Query != q || !validSupplier(p.Connection, a.Scope) || p.Page != q.Page ||
		p.Size != q.Size || p.Total < 0 || p.Items == nil || len(p.Items) > q.Size || (offset >= p.Total && len(p.Items) > 0) ||
		(offset < p.Total && int64(len(p.Items)) != min(int64(q.Size), p.Total-offset)) || !p.Evidence.valid() {
		return ErrUnknown
	}
	seen := map[string]bool{}
	for _, item := range p.Items {
		if !item.valid() || seen[item.ID] {
			return ErrUnknown
		}
		seen[item.ID] = true
	}
	return nil
}

func (d CatalogDetail) Validate(a CatalogAccess, s CatalogSelection) error {
	if s.Validate() != nil || d.Connection != a.Connection || !validSupplier(d.Connection, a.Scope) || d.Selection != s ||
		d.Product.ID != s.ProductID || !d.Product.valid() || len(d.Manufacturers) > 256 || len(d.Variants) > MaxCatalogVariants ||
		len(d.ProductPrintGroups) > 128 || len(d.Evidence) == 0 || len(d.Evidence) > 4 || len(d.Missing) > 32 {
		return ErrUnknown
	}
	seen := map[string]bool{}
	for _, m := range d.Manufacturers {
		if !ValidCatalogID(m.ID) || seen[m.ID] || !catalogText(m.Name, 1024) || !optionalCatalogText(m.Country, 60) || !optionalCatalogText(m.Region, 120) || !optionalCatalogText(m.City, 120) {
			return ErrUnknown
		}
		seen[m.ID] = true
	}
	if s.ManufacturerID != "" && !seen[s.ManufacturerID] {
		return ErrUnknown
	}
	if (d.VariantFilter != "" && (d.VariantFilter != CatalogAvailableSubset || s.ManufacturerID == "")) || s.ManufacturerID == "" && len(d.Manufacturers) > 0 && len(d.Variants) > 0 {
		return ErrUnknown
	}
	seen = map[string]bool{}
	for _, v := range d.Variants {
		if !ValidCatalogID(v.ID) || seen[v.ID] || !catalogText(v.Name, 1024) || len(v.Options) > 32 || len(v.DecorationMethods) > 32 || len(v.Placements) > 128 || !validPlacements(v.Placements) {
			return ErrUnknown
		}
		seen[v.ID] = true
		if v.OriginalPrice != nil && !v.OriginalPrice.valid() {
			return ErrUnknown
		}
		opts := map[string]bool{}
		for _, o := range v.Options {
			if !catalogText(o.Name, 128) || !catalogText(o.Value, 512) || opts[o.Name] {
				return ErrUnknown
			}
			opts[o.Name] = true
		}
		methods := map[string]bool{}
		for _, m := range v.DecorationMethods {
			if !catalogText(m, 128) || methods[m] {
				return ErrUnknown
			}
			methods[m] = true
		}
	}
	for _, g := range d.ProductPrintGroups {
		if len(g.Areas) == 0 || len(g.Areas) > 128 || !validPlacements(g.Areas) {
			return ErrUnknown
		}
	}
	for _, e := range d.Evidence {
		if !e.valid() {
			return ErrUnknown
		}
	}
	for _, m := range d.Missing {
		if !catalogText(m, 128) {
			return ErrUnknown
		}
	}
	return nil
}
func (c CatalogSummary) valid() bool {
	if !ValidCatalogID(c.ID) || !catalogText(c.Name, 1024) || !optionalCatalogDescription(c.Description) || !optionalCatalogText(c.Brand, 512) ||
		!optionalCatalogText(c.Model, 256) || !optionalCatalogText(c.CategoryName, 512) || len(c.Images) > 64 {
		return false
	}
	for _, im := range c.Images {
		if !catalogText(im.Kind, 32) || len(im.URL) > 2048 {
			return false
		}
		u, err := url.Parse(im.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.Opaque != "" {
			return false
		}
	}
	return true
}

func validPlacements(items []CatalogPlacement) bool {
	seen := map[[3]string]bool{}
	for _, p := range items {
		key := [3]string{p.Code, p.Position, p.DecorationMethod}
		if (p.Code == "" && p.Position == "") || seen[key] || !optionalCatalogText(p.Code, 128) || !optionalCatalogText(p.Name, 512) ||
			!optionalCatalogText(p.Position, 128) || !optionalCatalogText(p.DecorationMethod, 128) {
			return false
		}
		seen[key] = true
		if p.Geometry != nil && (p.Geometry.Width < 1 || p.Geometry.Width > 100000 || p.Geometry.Height < 1 || p.Geometry.Height > 100000 || p.Geometry.Unit != "px") {
			return false
		}
	}
	return true
}

var catalogID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$")

func ValidCatalogID(v string) bool { return catalogID.MatchString(v) }

func catalogText(v string, limit int) bool {
	return utf8.ValidString(v) && v != "" && v == strings.TrimSpace(v) && len(v) <= limit && strings.IndexFunc(v, unicode.IsControl) < 0
}
func optionalCatalogText(v string, limit int) bool { return v == "" || catalogText(v, limit) }
func optionalCatalogDescription(v string) bool {
	return utf8.ValidString(v) && len(v) <= 32768 && !strings.ContainsRune(v, 0)
}

var originalAmount = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
var currencyCodeCatalog = regexp.MustCompile("^[A-Z]{3}$")

func (p CatalogAmount) valid() bool {
	return len(p.Amount) <= 80 && json.Valid([]byte(p.Amount)) && originalAmount.MatchString(p.Amount) && (p.Currency == "" || currencyCodeCatalog.MatchString(p.Currency))
}
func (e CatalogEvidence) valid() bool {
	return catalogText(e.Protocol, 80) && hexDigest(e.SpecificationSHA256) && hexDigest(e.SHA256) &&
		strings.HasPrefix(e.Endpoint, "/") && len(e.Endpoint) <= 512 && !strings.ContainsAny(e.Endpoint, "?#\\\x00\r\n") && !strings.HasPrefix(e.Endpoint, "//") && !e.ObservedAt.IsZero()
}

// Category discovery is optional: PrintKK documents a taxonomy endpoint;
// Printify's selected v1 catalog list does not supply category IDs.
type SupplierCatalogCategoryReader interface {
	ListCatalogCategories(context.Context, CatalogAccess, string) (CatalogCategoryList, error)
}
type CatalogCategory struct {
	ID, Name, ParentID string
	HasChildren        bool
	Children           []CatalogCategory
}
type CatalogCategoryList struct {
	Connection  SupplierConnection
	ProductType string
	Items       []CatalogCategory
	Evidence    CatalogEvidence
}

func (c CatalogCategoryList) Validate(a CatalogAccess, kind string) error {
	if !ValidCatalogID(kind) || c.Connection != a.Connection || !validSupplier(c.Connection, a.Scope) || c.ProductType != kind || c.Items == nil || !c.Evidence.valid() {
		return ErrUnknown
	}
	seen := map[string]bool{}
	var valid func([]CatalogCategory, string, int) bool
	valid = func(items []CatalogCategory, parent string, depth int) bool {
		if depth > 16 {
			return false
		}
		for _, item := range items {
			if !ValidCatalogID(item.ID) || !catalogText(item.Name, 1024) || seen[item.ID] || len(seen) >= 2048 ||
				(item.ParentID != "" && item.ParentID != "0" && !ValidCatalogID(item.ParentID)) ||
				(parent != "" && item.ParentID != "" && item.ParentID != parent) ||
				(!item.HasChildren && len(item.Children) > 0) {
				return false
			}
			seen[item.ID] = true
			if len(item.Children) > 0 && !valid(item.Children, item.ID, depth+1) {
				return false
			}
		}
		return true
	}
	if !valid(c.Items, "", 0) {
		return ErrUnknown
	}
	return nil
}

func (c CatalogSummary) Validate() error {
	if !c.valid() {
		return ErrUnknown
	}
	return nil
}
