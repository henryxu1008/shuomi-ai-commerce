package shopify

import (
	"context"
	"strings"
)

const inventoryLocationFields = `id name address { city country } isActive isFulfillmentService fulfillsOnlineOrders`
const locationPageQuery = `query InitialLocations($after:String){
 primary: location { id }
 locations(first:50,after:$after,includeInactive:false,includeLegacy:false){
 pageInfo{hasNextPage endCursor} nodes{` + inventoryLocationFields + `}
 }
}`
const inventoryLocationQuery = `query InitialLocation($id:ID!){ location(id:$id){` + inventoryLocationFields + `} }`

type InventoryLocation struct{ ID, Name, City, Country string }
type remoteLocation struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address *struct {
		City    string `json:"city"`
		Country string `json:"country"`
	} `json:"address"`
	IsActive             *bool `json:"isActive"`
	IsFulfillmentService *bool `json:"isFulfillmentService"`
	FulfillsOnlineOrders *bool `json:"fulfillsOnlineOrders"`
}

func (l remoteLocation) option() (InventoryLocation, bool, error) {
	if !validGID(l.ID, "Location") || l.IsActive == nil || l.IsFulfillmentService == nil || l.FulfillsOnlineOrders == nil {
		return InventoryLocation{}, false, ErrDraftUnverified
	}
	if !*l.IsActive || *l.IsFulfillmentService || !*l.FulfillsOnlineOrders {
		return InventoryLocation{}, false, nil
	}
	if l.Address == nil || strings.TrimSpace(l.Name) == "" {
		return InventoryLocation{}, false, ErrDraftUnverified
	}
	return InventoryLocation{l.ID, l.Name, l.Address.City, l.Address.Country}, true, nil
}

// Follow each cursor within the existing pagination budget. Never offer a partial list.
func (c *AdminClient) InitialInventoryLocations(ctx context.Context, expected Installation, token string) ([]InventoryLocation, string, error) {
	if !c.inventoryAccess(ctx, expected, token) {
		return nil, "", ErrInstallationUnavailable
	}
	var result []InventoryLocation
	var primary string
	ids := map[string]bool{}
	labels := map[[3]string]bool{}
	err := visitChannelPages(func(after *string) (channelConnection[remoteLocation], error) {
		var data struct {
			Primary struct {
				ID string `json:"id"`
			} `json:"primary"`
			Locations channelConnection[remoteLocation] `json:"locations"`
		}
		err := c.query(ctx, expected.Domain, token, locationPageQuery, map[string]*string{"after": after}, &data)
		if after == nil {
			primary = data.Primary.ID
		} else if data.Primary.ID != primary {
			primary = ""
		}
		return data.Locations, err
	}, func(l remoteLocation) bool {
		if ids[l.ID] {
			return false
		}
		ids[l.ID] = true
		option, eligible, err := l.option()
		if err != nil {
			return false
		}
		if eligible {
			label := [3]string{option.Name, option.City, option.Country}
			if labels[label] {
				return false
			}
			labels[label] = true
			result = append(result, option)
		}
		return true
	})
	if err != nil {
		return nil, "", ErrDraftUnverified
	}
	return result, primary, nil
}

func (c *AdminClient) InitialInventoryLocation(ctx context.Context, expected Installation, token, id string) (InventoryLocation, error) {
	if !validGID(id, "Location") || !c.inventoryAccess(ctx, expected, token) {
		return InventoryLocation{}, ErrInstallationUnavailable
	}
	var data struct {
		Location remoteLocation `json:"location"`
	}
	if err := c.query(ctx, expected.Domain, token, inventoryLocationQuery, map[string]string{"id": id}, &data); err != nil || data.Location.ID != id {
		return InventoryLocation{}, ErrDraftUnverified
	}
	result, eligible, err := data.Location.option()
	if err != nil || !eligible {
		return InventoryLocation{}, ErrDraftUnverified
	}
	return result, nil
}

func (c *AdminClient) VerifyInitialDraftWrite(ctx context.Context, expected Installation, token string, location InventoryLocation) (*DraftWrite, error) {
	current, err := c.InitialInventoryLocation(ctx, expected, token, location.ID)
	if err != nil || current != location || !c.shopifySourceDefinitionReady(ctx, expected.Domain, token) {
		return nil, ErrInstallationUnavailable
	}
	return c.draftWriter(expected, token, location.ID), nil
}
