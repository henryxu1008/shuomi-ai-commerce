// Package printify implements the documented Printify read-only catalog.
package printify

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/podcatalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
)

const provider = "printify"

// Catalog contract: https://developers.printify.com/openapi.json
// OpenAPI 3.0.3, info.version 1.0.0, public specification retrieved 2026-12-25.
const specificationSHA256 = "2e5647c9aeff3f279b42d1eb04cf300e50b18c4527ed323682e0979bd8b8458b"

type CatalogCredentials struct {
	Scope      collection.Scope
	Connection pod.SupplierConnection
	Token      string
}
type CatalogCredentialSource interface {
	ReadCatalogCredential(context.Context, collection.Scope, pod.SupplierConnection) (CatalogCredentials, error)
}
type CatalogClient struct {
	reader *wire.Reader
	keys   CatalogCredentialSource
}

func NewCatalogClient(transport http.RoundTripper, keys CatalogCredentialSource, now func() time.Time) (*CatalogClient, error) {
	if keys == nil {
		return nil, pod.ErrInvalid
	}
	r, err := wire.NewReader(transport, "api.printify.com", "printify-catalog-v1", specificationSHA256, now)
	if err != nil {
		return nil, err
	}
	return &CatalogClient{r, keys}, nil
}
func (c *CatalogClient) read(ctx context.Context, a pod.CatalogAccess, path string, q url.Values, limit int64, out any) (pod.CatalogEvidence, error) {
	if c == nil {
		return pod.CatalogEvidence{}, pod.ErrUnavailable
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogEvidence{}, err
	}
	k, err := c.keys.ReadCatalogCredential(ctx, a.Scope, a.Connection)
	if errors.Is(err, pod.ErrUnavailable) {
		return pod.CatalogEvidence{}, pod.ErrUnavailable
	}
	if err != nil || k.Scope != a.Scope || k.Connection != a.Connection || !wire.HeaderToken(k.Token) {
		return pod.CatalogEvidence{}, pod.ErrForbidden
	}
	return c.reader.Get(ctx, a, path, q, http.Header{"Authorization": []string{"Bearer " + k.Token}}, limit, out)
}

const catalogPath = "/v1/catalog/blueprints"

type blueprintDTO struct {
	ID          int64    `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Brand       string   `json:"brand"`
	Model       string   `json:"model"`
	Images      []string `json:"images"`
}

func (d blueprintDTO) summary() pod.CatalogSummary {
	o := pod.CatalogSummary{ID: strconv.FormatInt(d.ID, 10), Name: d.Title, Description: d.Description, Brand: d.Brand, Model: d.Model}
	for _, u := range d.Images {
		o.Images = append(o.Images, pod.CatalogImage{Kind: "catalog", URL: u})
	}
	return o
}

type manufacturerDTO struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Location struct {
		Country string `json:"country"`
		Region  string `json:"region"`
		City    string `json:"city"`
	} `json:"location"`
}
type variantDTO struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Options struct {
		Color string `json:"color"`
		Size  string `json:"size"`
	} `json:"options"`
	Placeholders []struct {
		Position string `json:"position"`
		Method   string `json:"decoration_method"`
		Width    *int   `json:"width"`
		Height   *int   `json:"height"`
	} `json:"placeholders"`
	Methods []string `json:"decoration_methods"`
}

func canonicalNumber(s string) bool {
	id, err := strconv.ParseInt(s, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == s
}

func (c *CatalogClient) ListCatalog(ctx context.Context, a pod.CatalogAccess, q pod.CatalogQuery) (pod.CatalogPage, error) {
	if ctx == nil || q.Validate() != nil || q.CategoryID != "" || q.ProductType != "" {
		return pod.CatalogPage{}, pod.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var items []blueprintDTO
	proof, err := c.read(ctx, a, catalogPath+".json", nil, 16<<20, &items)
	if err != nil {
		return pod.CatalogPage{}, err
	}
	if items == nil || len(items) > pod.MaxCatalogProducts {
		return pod.CatalogPage{}, pod.ErrUnknown
	}
	// The documented blueprint list is an array, not a remote page.
	// Bound the complete result before local filtering/pagination.
	filtered := make([]pod.CatalogSummary, 0, len(items))
	seen := map[int64]bool{}
	for _, item := range items {
		if item.ID < 1 || seen[item.ID] || item.Title == "" {
			return pod.CatalogPage{}, pod.ErrUnknown
		}
		seen[item.ID] = true
		value := item.summary()
		if value.Validate() != nil {
			return pod.CatalogPage{}, pod.ErrUnknown
		}
		if strings.Contains(strings.ToLower(item.Title), strings.ToLower(q.Keyword)) {
			filtered = append(filtered, value)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].ID < filtered[j].ID })
	start := min((q.Page-1)*q.Size, len(filtered))
	end := min(start+q.Size, len(filtered))
	out := pod.CatalogPage{Connection: a.Connection, Query: q, Page: q.Page, Size: q.Size, Total: int64(len(filtered)), Items: append([]pod.CatalogSummary{}, filtered[start:end]...), Evidence: proof}
	if err := out.Validate(a, q); err != nil {
		return pod.CatalogPage{}, err
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogPage{}, err
	}
	return out, nil
}

func (c *CatalogClient) ReadCatalog(ctx context.Context, a pod.CatalogAccess, s pod.CatalogSelection) (pod.CatalogDetail, error) {
	if ctx == nil || s.Validate() != nil || !canonicalNumber(s.ProductID) || (s.ManufacturerID != "" && !canonicalNumber(s.ManufacturerID)) {
		return pod.CatalogDetail{}, pod.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	path := catalogPath + "/" + s.ProductID
	var b blueprintDTO
	p, err := c.read(ctx, a, path+".json", nil, 2<<20, &b)
	if err != nil {
		return pod.CatalogDetail{}, err
	}
	if strconv.FormatInt(b.ID, 10) != s.ProductID {
		return pod.CatalogDetail{}, pod.ErrUnknown
	}
	out := pod.CatalogDetail{Connection: a.Connection, Selection: s, Product: b.summary(), Evidence: []pod.CatalogEvidence{p}, Missing: []string{"production_cost", "stock_quantity", "sellable_sku"}}
	var makers []manufacturerDTO
	p, err = c.read(ctx, a, path+"/print_providers.json", nil, 2<<20, &makers)
	if err != nil {
		return pod.CatalogDetail{}, err
	}
	if makers == nil || len(makers) > 256 {
		return pod.CatalogDetail{}, pod.ErrUnknown
	}
	out.Evidence = append(out.Evidence, p)
	found := false
	seen := map[int64]bool{}
	for _, m := range makers {
		if m.ID < 1 || seen[m.ID] || m.Title == "" {
			return pod.CatalogDetail{}, pod.ErrUnknown
		}
		seen[m.ID] = true
		id := strconv.FormatInt(m.ID, 10)
		found = found || id == s.ManufacturerID
		out.Manufacturers = append(out.Manufacturers, pod.CatalogManufacturer{ID: id, Name: m.Title, Country: m.Location.Country, Region: m.Location.Region, City: m.Location.City})
	}
	sort.Slice(out.Manufacturers, func(i, j int) bool { return out.Manufacturers[i].ID < out.Manufacturers[j].ID })
	if s.ManufacturerID != "" {
		if !found {
			return pod.CatalogDetail{}, pod.ErrNotFound
		}
		var v struct {
			ID       int64        `json:"id"`
			Variants []variantDTO `json:"variants"`
		}
		p, err = c.read(ctx, a, path+"/print_providers/"+s.ManufacturerID+"/variants.json", url.Values{"show-out-of-stock": []string{"0"}}, 4<<20, &v)
		if err != nil {
			return pod.CatalogDetail{}, err
		}
		// The variants response id is the selected provider, not the blueprint.
		if strconv.FormatInt(v.ID, 10) != s.ManufacturerID || v.Variants == nil || len(v.Variants) > pod.MaxCatalogVariants {
			return pod.CatalogDetail{}, pod.ErrUnknown
		}
		out.Evidence = append(out.Evidence, p)
		out.VariantFilter = pod.CatalogAvailableSubset
		seen := map[int64]bool{}
		for _, row := range v.Variants {
			if row.ID < 1 || seen[row.ID] || len(row.Placeholders) > 128 || len(row.Methods) > 32 {
				return pod.CatalogDetail{}, pod.ErrUnknown
			}
			seen[row.ID] = true
			x := pod.CatalogVariant{ID: strconv.FormatInt(row.ID, 10), Name: row.Title, DecorationMethods: row.Methods}
			if row.Options.Color != "" {
				x.Options = append(x.Options, pod.CatalogOption{Name: "color", Value: row.Options.Color})
			}
			if row.Options.Size != "" {
				x.Options = append(x.Options, pod.CatalogOption{Name: "size", Value: row.Options.Size})
			}
			for _, p := range row.Placeholders {
				place := pod.CatalogPlacement{Position: p.Position, DecorationMethod: p.Method}
				if p.Width != nil && *p.Width <= 0 || p.Height != nil && *p.Height <= 0 {
					return pod.CatalogDetail{}, pod.ErrUnknown
				}
				if p.Width != nil && p.Height != nil {
					place.Geometry = &pod.CatalogGeometry{Width: *p.Width, Height: *p.Height, Unit: "px"}
				}
				x.Placements = append(x.Placements, place)
			}
			sort.Strings(x.DecorationMethods)
			sort.Slice(x.Placements, func(i, j int) bool {
				a, b := x.Placements[i], x.Placements[j]
				if a.Position != b.Position {
					return a.Position < b.Position
				}
				return a.DecorationMethod < b.DecorationMethod
			})
			out.Variants = append(out.Variants, x)
		}
		sort.Slice(out.Variants, func(i, j int) bool { return out.Variants[i].ID < out.Variants[j].ID })
	} else {
		out.Missing = append(out.Missing, "manufacturer_selection")
	}
	if err := out.Validate(a, s); err != nil {
		return pod.CatalogDetail{}, err
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogDetail{}, err
	}
	return out, nil
}

var _ pod.SupplierCatalogReader = (*CatalogClient)(nil)
