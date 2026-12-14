package shopify

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"slices"
	"time"
)

const DeliveryVersion = "2026-10"
const DeliveryScopes = "write_products,write_publications,read_inventory,read_markets,read_shipping"

var ErrDeliveryIncomplete = errors.New("Shopify delivery facts incomplete")
var ErrDeliveryModel = errors.New("Shopify market driven shipping unavailable")
var ErrDeliveryProfiles = errors.New("Shopify delivery profiles not verified")

type deliveryReader struct {
	api         AdminClient
	shop, token string
	remaining   int
	sourceScope DeliverySourceScope
}

func (c *AdminClient) VerifyDeliveryInstallation(ctx context.Context, expected Installation, token string) error {
	if c == nil || !c.developmentStoresOnly {
		return ErrInstallationUnavailable
	}
	api := *c
	api.responseVersion = DeliveryVersion
	current, grants, err := api.readInstallationScopes(ctx, expected.Domain, token, expected.AppID)
	if err != nil || current != expected || !containsScopes(grants, DeliveryScopes) {
		return ErrInstallationUnavailable
	}
	return nil
}
func (c *AdminClient) deliveryReader(ctx context.Context, expected Installation, token string) (*deliveryReader, error) {
	if err := c.VerifyDeliveryInstallation(ctx, expected, token); err != nil {
		return nil, err
	}
	r := &deliveryReader{api: *c, shop: expected.Domain, token: token, remaining: 48}
	r.api.responseVersion = DeliveryVersion
	return r, nil
}
func (r *deliveryReader) read(ctx context.Context, doc string, vars any, v any) error {
	if r.remaining <= 0 {
		return ErrDeliveryIncomplete
	}
	r.remaining--
	return r.api.query(ctx, r.shop, r.token, doc, vars, v)
}
func completeDeliveryPage[T any](p channelConnection[T]) bool {
	return p.PageInfo.HasNextPage != nil && !*p.PageInfo.HasNextPage && p.Nodes != nil
}

const deliveryMarketQuery = `query DeliveryMarkets($after:String){
 shop {features {marketDrivenShipping}}
 markets(first:5,after:$after){pageInfo{hasNextPage endCursor} nodes{
  id name status type
  conditions{conditionTypes regionsCondition{applicationLevel regions(first:50){pageInfo{hasNextPage} nodes{__typename ... on MarketRegionCountry{code}}}}}
  parentMarkets(first:2){pageInfo{hasNextPage} nodes{id}}
  delivery { shipping {isEnabled} }
 }}
}`

type marketRegion struct {
	Type string `json:"__typename"`
	Code string `json:"code"`
}
type marketNode struct {
	ID         string                       `json:"id"`
	Name       string                       `json:"name"`
	Status     string                       `json:"status"`
	Type       string                       `json:"type"`
	Conditions json.RawMessage              `json:"conditions"`
	Parents    channelConnection[channelID] `json:"parentMarkets"`
	Delivery   struct {
		Shipping json.RawMessage `json:"shipping"`
	} `json:"delivery"`
}

func parseMarket(n marketNode) (domain.DeliveryMarket, error) {
	m := domain.DeliveryMarket{ID: n.ID, Name: n.Name, Shipping: "inherit"}
	if !validGID(n.ID, "Market") || n.Name == "" || !completeDeliveryPage(n.Parents) || len(n.Conditions) == 0 || len(n.Delivery.Shipping) == 0 {
		return m, ErrDeliveryIncomplete
	}
	for _, parent := range n.Parents.Nodes {
		if !validGID(parent.ID, "Market") || parent.ID == n.ID {
			return m, ErrDeliveryIncomplete
		}
		m.Parents = append(m.Parents, parent.ID)
	}
	if string(n.Delivery.Shipping) != "null" {
		var s struct {
			Enabled *bool `json:"isEnabled"`
		}
		if !decodeAdminJSON(n.Delivery.Shipping, &s) || s.Enabled == nil {
			return m, ErrDeliveryIncomplete
		}
		m.Shipping = "disabled"
		if *s.Enabled {
			m.Shipping = "enabled"
		}
	}
	if n.Type == "NONE" && string(n.Conditions) == "null" {
		return m, nil
	}
	var conditions struct {
		Types   []string `json:"conditionTypes"`
		Regions struct {
			Level string                          `json:"applicationLevel"`
			Page  channelConnection[marketRegion] `json:"regions"`
		} `json:"regionsCondition"`
	}
	if !decodeAdminJSON(n.Conditions, &conditions) || conditions.Types == nil {
		return m, ErrDeliveryIncomplete
	}
	if n.Type == "NONE" && len(conditions.Types) == 0 {
		return m, nil
	}
	if n.Type != "REGION" || !slices.Equal(conditions.Types, []string{"REGION"}) || conditions.Regions.Level != "SPECIFIED" {
		m.Unsupported = true
		return m, nil
	}
	if !completeDeliveryPage(conditions.Regions.Page) || len(conditions.Regions.Page.Nodes) == 0 {
		return m, ErrDeliveryIncomplete
	}
	for _, reg := range conditions.Regions.Page.Nodes {
		if reg.Type != "MarketRegionCountry" || len(reg.Code) != 2 || slices.Contains(m.Countries, reg.Code) {
			return m, ErrDeliveryIncomplete
		}
		m.Countries = append(m.Countries, reg.Code)
	}
	slices.Sort(m.Countries)
	return m, nil
}
func (r *deliveryReader) markets(ctx context.Context) ([]domain.DeliveryMarket, error) {
	out := []domain.DeliveryMarket{}
	seen := map[string]bool{}
	legacy := false
	err := visitChannelPages(func(after *string) (channelConnection[marketNode], error) {
		var data struct {
			Shop struct {
				Features struct {
					Driven *bool `json:"marketDrivenShipping"`
				} `json:"features"`
			} `json:"shop"`
			Markets channelConnection[marketNode] `json:"markets"`
		}
		err := r.read(ctx, deliveryMarketQuery, map[string]any{"after": after}, &data)
		if err != nil || data.Shop.Features.Driven == nil {
			return data.Markets, ErrDeliveryIncomplete
		}
		if !*data.Shop.Features.Driven {
			legacy = true
			return data.Markets, ErrDeliveryModel
		}
		return data.Markets, nil
	}, func(n marketNode) bool {
		if seen[n.ID] {
			return false
		}
		seen[n.ID] = true
		if n.Status == "DRAFT" {
			return true
		}
		m, e := parseMarket(n)
		if e != nil || n.Status != "ACTIVE" {
			return false
		}
		out = append(out, m)
		return true
	})
	if legacy {
		return nil, ErrDeliveryModel
	}
	if err != nil {
		return nil, ErrDeliveryIncomplete
	}
	slices.SortFunc(out, func(a, b domain.DeliveryMarket) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}
func (c *AdminClient) DeliveryMarkets(ctx context.Context, expected Installation, token string) ([]domain.DeliveryMarket, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	r, err := c.deliveryReader(ctx, expected, token)
	if err != nil {
		return nil, err
	}
	return r.markets(ctx)
}

func addDeliveryCollections(g *domain.DeliveryGroup, raw json.RawMessage) error {
	if string(raw) == "null" {
		return nil
	}
	var page channelConnection[channelID]
	if !decodeAdminJSON(raw, &page) || !completeDeliveryPage(page) || len(page.Nodes) == 0 {
		return ErrDeliveryIncomplete
	}
	for _, c := range page.Nodes {
		if !validGID(c.ID, "Collection") || slices.Contains(g.Collections, c.ID) {
			return ErrDeliveryIncomplete
		}
		g.Collections = append(g.Collections, c.ID)
	}
	slices.Sort(g.Collections)
	return nil
}

const deliveryProfilesQuery = `query DeliveryProfiles($after:String){
 deliveryProfiles(first:50,after:$after){pageInfo{hasNextPage endCursor}nodes{id version}}
}`

type profileNode struct {
	ID      string `json:"id"`
	Version *int   `json:"version"`
}

func (r *deliveryReader) profiles(ctx context.Context, merchant bool) ([]domain.DeliveryProfile, error) {
	doc := deliveryProfilesQuery
	if merchant {
		doc = `query MerchantProfiles($after:String){deliveryProfiles(first:50,after:$after,merchantOwnedOnly:true){pageInfo{hasNextPage endCursor}nodes{id version}}}`
	}
	out := []domain.DeliveryProfile{}
	seen := map[string]bool{}
	err := visitChannelPages(func(after *string) (channelConnection[profileNode], error) {
		var data struct {
			Profiles channelConnection[profileNode] `json:"deliveryProfiles"`
		}
		err := r.read(ctx, doc, map[string]any{"after": after}, &data)
		return data.Profiles, err
	}, func(p profileNode) bool {
		if p.Version == nil || *p.Version < 0 || !validGID(p.ID, "DeliveryProfile") || seen[p.ID] {
			return false
		}
		seen[p.ID] = true
		out = append(out, domain.DeliveryProfile{ID: p.ID, Version: *p.Version})
		return true
	})
	if err != nil {
		return nil, ErrDeliveryProfiles
	}
	slices.SortFunc(out, func(a, b domain.DeliveryProfile) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}
