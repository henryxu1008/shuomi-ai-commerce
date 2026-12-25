// Package printkk implements PrintKK's documented read-only catalog.
package printkk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/podcatalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
)

const provider = "printkk"

// Catalog contract: https://api-docs.printkk.com/business
// Swagger 2.0, info.version 1.0, public specification retrieved 2026-12-25.
const specificationSHA256 = "dbb8aa673d889b36692d00c5be40b63f8f8980f7aa40ac5ff7e83eff54370cf2"
const catalogPath = "/api/v1/product"

type CatalogCredentials struct {
	Scope          collection.Scope
	Connection     pod.SupplierConnection
	APIKey, Secret string
}
type CatalogCredentialSource interface {
	ReadCatalogCredential(context.Context, collection.Scope, pod.SupplierConnection) (CatalogCredentials, error)
}
type CatalogClient struct {
	reader *wire.Reader
	keys   CatalogCredentialSource
	now    func() time.Time
}

func NewCatalogClient(transport http.RoundTripper, keys CatalogCredentialSource, now func() time.Time) (*CatalogClient, error) {
	if keys == nil || now == nil {
		return nil, pod.ErrInvalid
	}
	r, err := wire.NewReader(transport, "api.printkk.com", "printkk-catalog-v1", specificationSHA256, now)
	if err != nil {
		return nil, err
	}
	return &CatalogClient{r, keys, now}, nil
}

func (c *CatalogClient) read(ctx context.Context, a pod.CatalogAccess, path string, q url.Values, result any) (pod.CatalogEvidence, error) {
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
	if err != nil || k.Scope != a.Scope || k.Connection != a.Connection || !wire.HeaderToken(k.APIKey) || !wire.HeaderToken(k.Secret) {
		return pod.CatalogEvidence{}, pod.ErrForbidden
	}
	signed, err := signedQuery(path, q, c.now(), k.Secret)
	if err != nil {
		return pod.CatalogEvidence{}, err
	}
	var envelope struct {
		Code    *int            `json:"code"`
		Success *bool           `json:"success"`
		Data    json.RawMessage `json:"data"`
	}
	proof, err := c.reader.Get(ctx, a, path, signed, http.Header{"Api-Key": []string{k.APIKey}}, 8<<20, &envelope)
	if err != nil {
		return pod.CatalogEvidence{}, err
	}
	if envelope.Code == nil || envelope.Success == nil || *envelope.Code != 200 || !*envelope.Success || len(envelope.Data) == 0 || string(envelope.Data) == "null" || !wire.Decode(envelope.Data, result) {
		return pod.CatalogEvidence{}, pod.ErrUnknown
	}
	return proof, nil
}

type productDTO struct {
	Code           string `json:"productCode"`
	Name           string `json:"productName"`
	Category       string `json:"productCategoryName"`
	MainImage      string `json:"productImageUrl"`
	EffectImage    string `json:"productEffectImageUrl"`
	Specifications []struct {
		ID            int64           `json:"productSpecificationId"`
		Name          string          `json:"productSpecificationName"`
		OriginalPrice json.RawMessage `json:"productSpecificationOriginalPrice"`
	} `json:"productSpecifications"`
	PrintGroups []struct {
		Whole *int `json:"isWhole"`
		Areas []struct {
			Code int64  `json:"printAreaCode"`
			Name string `json:"printAreaName"`
		} `json:"printAreas"`
	} `json:"productPrintAreas"`
}

func (d productDTO) summary() pod.CatalogSummary {
	out := pod.CatalogSummary{ID: d.Code, Name: d.Name, CategoryName: d.Category}
	if d.MainImage != "" {
		out.Images = append(out.Images, pod.CatalogImage{Kind: "main", URL: d.MainImage})
	}
	if d.EffectImage != "" {
		out.Images = append(out.Images, pod.CatalogImage{Kind: "effect", URL: d.EffectImage})
	}
	return out
}
func validProductType(v string) bool { return v == "template" || v == "brand" }

func (c *CatalogClient) ListCatalog(ctx context.Context, a pod.CatalogAccess, q pod.CatalogQuery) (pod.CatalogPage, error) {
	if ctx == nil || q.Validate() != nil || q.Keyword == "null" || q.CategoryID == "null" || (q.ProductType != "" && !validProductType(q.ProductType)) {
		return pod.CatalogPage{}, pod.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	params := url.Values{"current": []string{strconv.Itoa(q.Page)}, "size": []string{strconv.Itoa(q.Size)}}
	if q.Keyword != "" {
		params.Set("productName", q.Keyword)
	}
	if q.CategoryID != "" {
		params.Set("productCategoryId", q.CategoryID)
	}
	if q.ProductType != "" {
		params.Set("productType", q.ProductType)
	}
	var page struct {
		Current *int         `json:"current"`
		Size    *int         `json:"size"`
		Total   *int64       `json:"total"`
		Records []productDTO `json:"records"`
	}
	proof, err := c.read(ctx, a, catalogPath+"/page", params, &page)
	if err != nil {
		return pod.CatalogPage{}, err
	}
	if page.Current == nil || page.Size == nil || page.Total == nil || page.Records == nil || len(page.Records) > pod.MaxCatalogPageSize {
		return pod.CatalogPage{}, pod.ErrUnknown
	}
	out := pod.CatalogPage{Connection: a.Connection, Query: q, Page: *page.Current, Size: *page.Size, Total: *page.Total, Evidence: proof, Items: []pod.CatalogSummary{}}
	for _, item := range page.Records {
		out.Items = append(out.Items, item.summary())
	}
	if err := out.Validate(a, q); err != nil {
		return pod.CatalogPage{}, err
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogPage{}, err
	}
	return out, nil
}
func (c *CatalogClient) ReadCatalog(ctx context.Context, a pod.CatalogAccess, s pod.CatalogSelection) (pod.CatalogDetail, error) {
	if ctx == nil || s.Validate() != nil || s.ManufacturerID != "" {
		return pod.CatalogDetail{}, pod.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var item productDTO
	p, err := c.read(ctx, a, catalogPath+"/"+s.ProductID, nil, &item)
	if err != nil {
		return pod.CatalogDetail{}, err
	}
	if item.Code != s.ProductID || len(item.Specifications) > pod.MaxCatalogVariants || len(item.PrintGroups) > 128 {
		return pod.CatalogDetail{}, pod.ErrUnknown
	}
	out := pod.CatalogDetail{Connection: a.Connection, Selection: s, Product: item.summary(), Evidence: []pod.CatalogEvidence{p}, Missing: []string{"structured_options", "price_currency", "stock_quantity", "print_geometry", "sellable_sku", "manufacturing_provider"}}
	for _, v := range item.Specifications {
		if v.ID < 1 {
			return pod.CatalogDetail{}, pod.ErrUnknown
		}
		x := pod.CatalogVariant{ID: strconv.FormatInt(v.ID, 10), Name: v.Name}
		if len(v.OriginalPrice) > 0 && string(v.OriginalPrice) != "null" {
			x.OriginalPrice = &pod.CatalogAmount{Amount: string(v.OriginalPrice)} // no documented currency
		}
		out.Variants = append(out.Variants, x)
	}
	for _, group := range item.PrintGroups {
		if group.Whole == nil || (*group.Whole != 0 && *group.Whole != 1) || len(group.Areas) == 0 || len(group.Areas) > 128 {
			return pod.CatalogDetail{}, pod.ErrUnknown
		}
		g := pod.CatalogPrintGroup{Whole: *group.Whole == 1}
		for _, area := range group.Areas {
			if area.Code < 1 || area.Name == "" {
				return pod.CatalogDetail{}, pod.ErrUnknown
			}
			g.Areas = append(g.Areas, pod.CatalogPlacement{Code: strconv.FormatInt(area.Code, 10), Name: area.Name})
		}
		out.ProductPrintGroups = append(out.ProductPrintGroups, g)
	}
	if item.Specifications == nil {
		out.Missing = append(out.Missing, "catalog_specifications")
	}
	if item.PrintGroups == nil {
		out.Missing = append(out.Missing, "print_area_groups")
	}
	sort.Slice(out.Variants, func(i, j int) bool { return out.Variants[i].ID < out.Variants[j].ID })
	if err := out.Validate(a, s); err != nil {
		return pod.CatalogDetail{}, err
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogDetail{}, err
	}
	return out, nil
}

type categoryDTO struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	ParentID    *int64        `json:"parentId"`
	HasChildren *bool         `json:"hasChildren"`
	Children    []categoryDTO `json:"children"`
}

func (c *CatalogClient) ListCatalogCategories(ctx context.Context, a pod.CatalogAccess, productType string) (pod.CatalogCategoryList, error) {
	if ctx == nil || !validProductType(productType) {
		return pod.CatalogCategoryList{}, pod.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var dto []categoryDTO
	p, err := c.read(ctx, a, catalogPath+"/category", url.Values{"productType": []string{productType}}, &dto)
	if err != nil {
		return pod.CatalogCategoryList{}, err
	}
	if dto == nil {
		return pod.CatalogCategoryList{}, pod.ErrUnknown
	}
	count := 0
	var convert func([]categoryDTO, int) ([]pod.CatalogCategory, error)
	convert = func(items []categoryDTO, depth int) ([]pod.CatalogCategory, error) {
		if depth > 16 || len(items) > 2048-count {
			return nil, pod.ErrUnknown
		}
		out := []pod.CatalogCategory{}
		for _, r := range items {
			count++
			if r.ID < 1 || r.HasChildren == nil || r.Name == "" || r.ParentID != nil && *r.ParentID < 0 {
				return nil, pod.ErrUnknown
			}
			value := pod.CatalogCategory{ID: strconv.FormatInt(r.ID, 10), Name: r.Name, HasChildren: *r.HasChildren}
			if r.ParentID != nil {
				value.ParentID = strconv.FormatInt(*r.ParentID, 10)
			}
			if len(r.Children) > 0 {
				children, err := convert(r.Children, depth+1)
				if err != nil {
					return nil, err
				}
				value.Children = children
			}
			out = append(out, value)
		}
		return out, nil
	}
	values, err := convert(dto, 0)
	if err != nil {
		return pod.CatalogCategoryList{}, err
	}
	out := pod.CatalogCategoryList{Connection: a.Connection, ProductType: productType, Items: values, Evidence: p}
	if err := out.Validate(a, productType); err != nil {
		return pod.CatalogCategoryList{}, err
	}
	if err := a.Authorize(ctx, provider); err != nil {
		return pod.CatalogCategoryList{}, err
	}
	return out, nil
}

var _ pod.SupplierCatalogReader = (*CatalogClient)(nil)
var _ pod.SupplierCatalogCategoryReader = (*CatalogClient)(nil)
