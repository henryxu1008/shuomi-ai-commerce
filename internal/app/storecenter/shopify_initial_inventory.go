package storecenterapp

import (
	"context"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (a *OfficialProductAccess) withInventory(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, fn func(*wire.AdminClient, wire.Installation, string) error) error {
	value, current, err := a.shopifyMaterial(ctx, subject, expected.StoreID, true)
	if err != nil || current != expected {
		return ErrProductAccessChanged
	}
	app := a.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return ErrProductAccessChanged
	}
	if err := fn(app.Admin, shopifyWireIdentity(value.ShopifyInstallation), token.Value); err != nil {
		return ErrProductAccessChanged
	}
	latest, check, err := a.shopifyMaterial(ctx, subject, expected.StoreID, true)
	if err != nil || check != expected || latest != value {
		return ErrProductAccessChanged
	}
	return nil
}

func (a *OfficialProductAccess) ShopifyLocations(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, id string) ([]shopify.InventoryLocation, string, error) {
	switch subject.Purpose {
	case storecenter.ProductPurposeListingTarget:
	case storecenter.ProductPurposeShopifyDraftWrite:
		if id == "" {
			return nil, "", ErrProductAccessChanged
		}
	default:
		return nil, "", ErrProductAccessChanged
	}
	var result []shopify.InventoryLocation
	var primary string
	err := a.withInventory(ctx, subject, expected, func(c *wire.AdminClient, installation wire.Installation, token string) error {
		var rows []wire.InventoryLocation
		if id == "" {
			list, defaultID, err := c.InitialInventoryLocations(ctx, installation, token)
			if err != nil {
				return err
			}
			rows, primary = list, defaultID
		} else {
			row, err := c.InitialInventoryLocation(ctx, installation, token, id)
			if err != nil {
				return err
			}
			rows = []wire.InventoryLocation{row}
		}
		for _, v := range rows {
			location := shopify.InventoryLocation(v)
			if !location.Valid() {
				return ErrProductAccessChanged
			}
			result = append(result, location)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return result, primary, nil
}

func (a *OfficialProductAccess) VerifyInitialDraftWrite(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, location shopify.InventoryLocation) (*ShopifyDraftWrite, error) {
	if subject.Purpose != storecenter.ProductPurposeShopifyDraftWrite || !location.Valid() {
		return nil, ErrProductAccessChanged
	}
	var w *wire.DraftWrite
	err := a.withInventory(ctx, subject, expected, func(c *wire.AdminClient, installation wire.Installation, token string) error {
		var e error
		w, e = c.VerifyInitialDraftWrite(ctx, installation, token, wire.InventoryLocation(location))
		return e
	})
	if err != nil {
		return nil, err
	}
	return &ShopifyDraftWrite{transport: w}, nil
}

func checkShopifyInventory(ctx context.Context, c *wire.AdminClient, installation wire.Installation, token, productID string, draft shopify.Draft) ([]wire.InventoryObservation, error) {
	inv := draft.InitialInventory
	if inv == nil || !inv.Location.Valid() || (len(draft.InventoryIDs) != 0 && len(draft.InventoryIDs) != len(inv.Rows)) {
		return nil, ErrProductAccessChanged
	}
	loc, err := c.InitialInventoryLocation(ctx, installation, token, inv.Location.ID)
	if err != nil || shopify.InventoryLocation(loc) != inv.Location {
		return nil, ErrProductAccessChanged
	}
	ids := make([]wire.InventoryIdentity, len(draft.InventoryIDs))
	for j, id := range draft.InventoryIDs {
		ids[j] = wire.InventoryIdentity(id)
	}
	return c.CheckInitialInventory(ctx, installation, token, productID, shopifyDraftWire(draft), ids)
}
func (a *OfficialProductAccess) CheckShopifyInventory(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID string, draft shopify.Draft) ([]wire.InventoryObservation, error) {
	if subject.Purpose != storecenter.ProductPurposeShopifyDraftRead {
		return nil, ErrProductAccessChanged
	}
	var rows []wire.InventoryObservation
	err := a.withInventory(ctx, subject, expected, func(c *wire.AdminClient, installation wire.Installation, token string) error {
		var e error
		rows, e = checkShopifyInventory(ctx, c, installation, token, productID, draft)
		return e
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (a *OfficialProductAccess) LookupInventoryDraft(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, source string) (ShopifyDraftReadback, error) {
	if subject.Purpose != storecenter.ProductPurposeShopifyDraftRead {
		return ShopifyDraftReadback{}, ErrProductAccessChanged
	}
	var result ShopifyDraftReadback
	err := a.withInventory(ctx, subject, expected, func(c *wire.AdminClient, installation wire.Installation, token string) error {
		v, e := c.LookupInventoryDraft(ctx, installation, token, source)
		if e != nil {
			return e
		}
		result = ShopifyDraftReadback{Product: shopifyObservation(v), AdminURL: wire.ProductAdminURL(installation.Domain, v.ID)}
		return nil
	})
	if err != nil {
		return ShopifyDraftReadback{}, err
	}
	return result, nil
}
