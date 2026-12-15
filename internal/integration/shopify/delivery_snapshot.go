package shopify

import (
	"context"
	"slices"
	"time"
)

const deliveryInventoryQuery = `query DeliveryStock($id:ID!,$location:ID!){
 location(id:$location){id isActive fulfillsOnlineOrders isFulfillmentService}
 product(id:$id){requiresSellingPlan ` + inventoryProductFields + "requiresShipping " + inventoryQuantityFields + `}
}`

func (r *deliveryReader) stock(ctx context.Context, d Draft, f *DeliveryFacts) error {
	var data struct {
		Location remoteLocation `json:"location"`
		Product  struct {
			remoteProduct
			Subscription *bool `json:"requiresSellingPlan"`
		} `json:"product"`
	}
	if r.read(ctx, deliveryInventoryQuery, map[string]string{"id": f.ProductID, "location": f.LocationID}, &data) != nil {
		return ErrDeliveryIncomplete
	}
	l, p := data.Location, data.Product
	if l.ID != f.LocationID || l.IsActive == nil || l.IsFulfillmentService == nil || l.FulfillsOnlineOrders == nil ||
		p.ID != f.ProductID || p.Subscription == nil || *p.Subscription || p.Metafield.Value != d.SourceKey || p.Status != "DRAFT" && p.Status != "ACTIVE" {
		return ErrDeliveryIncomplete
	}
	f.LocationReady = *l.IsActive && !*l.IsFulfillmentService && *l.FulfillsOnlineOrders
	rows, err := checkQuantities(d, d.InventoryIDs, p.Variants)
	if err != nil {
		return ErrDeliveryIncomplete
	}
	for i, obs := range rows {
		id := d.InventoryIDs[i]
		item := p.Variants.Nodes[slices.IndexFunc(p.Variants.Nodes, func(v inventoryVariant) bool { return v.ID == id.VariantID })].Item
		f.Stock = append(f.Stock, DeliveryStock{Identity: id, SKU: d.Variants[i].SKU, Available: obs.Available, Matches: obs.Matches, Physical: item.RequiresShipping != nil && *item.RequiresShipping})
	}
	return nil
}
func (r *deliveryReader) profilePair(ctx context.Context) ([]DeliveryProfile, []DeliveryProfile, error) {
	all, err := r.profiles(ctx, false)
	if err != nil {
		return nil, nil, err
	}
	merchant, err := r.profiles(ctx, true)
	if err != nil || !slices.Equal(all, merchant) {
		return nil, nil, ErrDeliveryProfiles
	}
	return all, merchant, nil
}
func (c *AdminClient) DeliveryFacts(ctx context.Context, expected Installation, token, productID string, d Draft, marketID string, scope DeliverySourceScope, resolveMarket func([]DeliveryMarket) string) (DeliveryFacts, error) {
	var empty DeliveryFacts
	if !validGID(productID, "Product") || !validGID(d.InventoryLocation, "Location") || len(d.InventoryIDs) == 0 ||
		!sourceKeyPattern.MatchString(d.SourceKey) || !validGID(marketID, "Market") || resolveMarket == nil {
		return empty, ErrInvalidRequest
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	r, err := c.deliveryReader(ctx, expected, token)
	if err != nil {
		return empty, err
	}
	r.sourceScope = scope
	f := DeliveryFacts{Version: DeliveryVersion, MarketDriven: true, ProductID: productID, LocationID: d.InventoryLocation, Collections: map[string]DeliveryCollection{}}
	f.Markets, err = r.markets(ctx)
	if err != nil {
		return empty, err
	}
	if err = r.stock(ctx, d, &f); err != nil {
		return empty, err
	}
	market := resolveMarket(f.Markets)
	if market == "" {
		return f, nil
	}
	if !validGID(market, "Market") {
		return empty, ErrInvalidRequest
	}
	f.RuleMarketID = market
	f.Profiles, f.MerchantProfiles, err = r.profilePair(ctx)
	if err != nil {
		return empty, err
	}
	f.Groups, err = r.groups(ctx, market)
	if err != nil {
		return empty, err
	}
	for _, g := range f.Groups {
		if !slices.Contains(g.Origins, f.LocationID) {
			continue
		}
		for _, id := range g.Collections {
			if _, ok := f.Collections[id]; ok {
				continue
			}
			member, err := r.collection(ctx, productID, id)
			if err != nil {
				return empty, err
			}
			for _, variant := range member.Variants {
				if !slices.ContainsFunc(d.InventoryIDs, func(v InventoryIdentity) bool { return v.VariantID == variant }) {
					return empty, ErrDeliveryIncomplete
				}
			}
			f.Collections[id] = member
		}
	}
	all, merchant, err := r.profilePair(ctx)
	if err != nil || !slices.Equal(all, f.Profiles) || !slices.Equal(merchant, f.MerchantProfiles) {
		return empty, ErrDeliveryProfiles
	}
	if err := c.VerifyDeliveryInstallation(ctx, expected, token); err != nil {
		return empty, err
	}
	return f, nil
}
