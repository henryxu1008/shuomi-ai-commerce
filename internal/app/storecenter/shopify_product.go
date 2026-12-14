package storecenterapp

import (
	"context"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (a *OfficialProductAccess) ShopifyProductBinding(ctx context.Context, subject storecenter.ProductExecutionSubject, storeID string) (MerchantBinding, error) {
	_, binding, err := a.shopifyProductMaterial(ctx, subject, storeID)
	return binding, err
}

func (a *OfficialProductAccess) shopifyProductMaterial(ctx context.Context, subject storecenter.ProductExecutionSubject, storeID string) (storecenter.ShopifyBinding, MerchantBinding, error) {
	return a.shopifyMaterial(ctx, subject, storeID, false)
}

func (a *OfficialProductAccess) shopifyMaterial(ctx context.Context, subject storecenter.ProductExecutionSubject, storeID string, inventory bool) (storecenter.ShopifyBinding, MerchantBinding, error) {
	if a == nil || !a.applications.ShopifyConfigured() || ctx == nil {
		return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
	}
	switch subject.Purpose {
	case storecenter.ProductPurposeShopifyDelivery, storecenter.ProductPurposeShopifyRepair:
		if !inventory {
			return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
		}
	case storecenter.ProductPurposeRules, storecenter.ProductPurposePublish, storecenter.ProductPurposeStatus, storecenter.ProductPurposeShopifyChannel,
		storecenter.ProductPurposeListingTarget, storecenter.ProductPurposeShopifyDraftWrite, storecenter.ProductPurposeShopifyDraftRead:
	default:
		return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	read := a.reader.ReadProductExecution
	if inventory {
		if subject.Purpose == storecenter.ProductPurposeListingTarget || subject.Purpose == storecenter.ProductPurposeShopifyDraftRead {
			grants, ok := a.authorization.(interface {
				AuthorizeExecution(context.Context, collection.Scope, string) error
			})
			scope := collection.Scope{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID}
			if !ok || grants.AuthorizeExecution(ctx, scope, collection.PermissionRead) != nil {
				return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
			}
		}
		reader, ok := a.reader.(interface {
			ReadShopifyInventoryExecution(context.Context, storecenter.ProductExecutionSubject, string, storecenter.ProductExecutionAuthorizer, time.Time) (storecenter.ProductExecutionMaterial, error)
		})
		if !ok {
			return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
		}
		read = reader.ReadShopifyInventoryExecution
	}
	material, err := read(ctx, subject, storeID, a.authorization, a.now())
	if err != nil || material.Platform != storecenter.PlatformShopify || material.Shopify == nil || material.Shopify.AppID != a.applications.shopify.AppID {
		return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
	}
	value := *material.Shopify
	binding := MerchantBinding{Platform: storecenter.PlatformShopify, OrganizationID: subject.OrganizationID, StoreID: storeID,
		Site: "shopify", StoreVersion: material.StoreVersion, ConnectionRevision: value.Generation, ApplicationID: value.AppID,
		ApplicationRevision: "shopify-admin-2026-10", SupplierIdentityHash: shopifyDigestOf(value.ShopKey), ServiceExpiresAt: material.ServiceExpiresAt,
		Shopify: storecenter.ShopifyMerchantBinding{ShopKey: value.ShopKey, Currency: value.Currency}}
	if !binding.ValidShopifyApplication() {
		return storecenter.ShopifyBinding{}, MerchantBinding{}, ErrProductAccessChanged
	}
	return value, binding, nil
}

// ShopifyPlanDomain returns the approved installation's shop domain without contacting Shopify.
func (a *OfficialProductAccess) ShopifyPlanDomain(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding) (string, error) {
	if subject.Purpose != storecenter.ProductPurposeRules && subject.Purpose != storecenter.ProductPurposeListingTarget {
		return "", ErrProductAccessChanged
	}
	value, current, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || current != expected {
		return "", ErrProductAccessChanged
	}
	return value.Domain, nil
}

type ShopifyDraftWrite struct {
	transport *wire.DraftWrite
}

func (w *ShopifyDraftWrite) StartDeadline() time.Time { return w.transport.StartDeadline() }

func (w *ShopifyDraftWrite) Create(ctx context.Context, draft shopify.Draft) (shopify.ProductObservation, error) {
	observation, err := w.transport.Create(ctx, shopifyDraftWire(draft))
	return shopifyObservation(observation), err
}

func shopifyDraftWire(draft shopify.Draft) wire.Draft {
	input := wire.Draft{SourceKey: draft.SourceKey, Title: draft.Title, DescriptionHTML: draft.DescriptionHTML, Currency: draft.Currency}
	for _, option := range draft.Options {
		input.Options = append(input.Options, wire.DraftOption{Name: option.Name, Values: option.Values})
	}
	if draft.InitialInventory != nil {
		input.InventoryLocation = draft.InitialInventory.Location.ID
		for _, id := range draft.InventoryIDs {
			input.InventoryIDs = append(input.InventoryIDs, wire.InventoryIdentity(id))
		}
	}
	for _, variant := range draft.Variants {
		input.Variants = append(input.Variants, wire.DraftVariant{SKU: variant.SKU, Price: variant.Price, Values: variant.Values, ImageIndex: variant.ImageIndex})
		if draft.InitialInventory != nil {
			for _, r := range draft.InitialInventory.Rows {
				if r.SKU == variant.SKU {
					input.Variants[len(input.Variants)-1].Available = &r.Quantity
					break
				}
			}
		}
	}
	for _, image := range draft.Images {
		input.Images = append(input.Images, wire.DraftImage{URL: image.URL, Alt: image.Alt})
	}
	return input
}

func (w *ShopifyDraftWrite) StageImages(ctx context.Context, contents [][]byte) ([]string, error) {
	return w.transport.StageImages(ctx, contents)
}

func shopifyObservation(value wire.ProductObservation) shopify.ProductObservation {
	var ids []shopify.InventoryIdentity
	for _, id := range value.InventoryIDs {
		ids = append(ids, shopify.InventoryIdentity(id))
	}
	return shopify.ProductObservation{InventoryIDs: ids, ID: value.ID, Status: value.Status, Media: value.Media, MediaIncomplete: value.MediaIncomplete}
}

// VerifyShopifyDraftWrite checks original member and Store access again after
// the exact installation was verified. A Listing send permit is still required.
func (a *OfficialProductAccess) VerifyShopifyDraftWrite(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding) (*ShopifyDraftWrite, error) {
	if subject.Purpose != storecenter.ProductPurposeShopifyDraftWrite {
		return nil, ErrProductAccessChanged
	}
	value, binding, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || binding != expected {
		return nil, ErrProductAccessChanged
	}
	app := a.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return nil, ErrProductAccessChanged
	}
	writer, err := app.Admin.VerifyDraftWrite(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value)
	if err != nil {
		return nil, ErrProductAccessChanged
	}
	if _, current, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID); err != nil || current != expected {
		return nil, ErrProductAccessChanged
	}
	return &ShopifyDraftWrite{transport: writer}, nil
}

type ShopifyDraftReadback struct {
	Product  shopify.ProductObservation
	AdminURL string
}

func (a *OfficialProductAccess) ReadNewShopifyDraftMedia(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID string) (wire.DraftMediaEvidence, error) {
	if subject.Purpose != storecenter.ProductPurposeStatus {
		return wire.DraftMediaEvidence{}, ErrProductAccessChanged
	}
	value, binding, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || binding != expected {
		return wire.DraftMediaEvidence{}, ErrProductAccessChanged
	}
	app := a.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return wire.DraftMediaEvidence{}, ErrProductAccessChanged
	}
	evidence, err := app.Admin.ReadNewDraftMediaEvidence(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, productID)
	if err != nil {
		return wire.DraftMediaEvidence{}, err
	}
	if _, current, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID); err != nil || current != expected {
		return wire.DraftMediaEvidence{}, ErrProductAccessChanged
	}
	return evidence, nil
}

func (a *OfficialProductAccess) ReadShopifyDraft(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID, sourceKey string) (ShopifyDraftReadback, error) {
	if subject.Purpose != storecenter.ProductPurposeShopifyDraftRead || (productID == "") == (sourceKey == "") {
		return ShopifyDraftReadback{}, ErrProductAccessChanged
	}
	value, binding, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || binding != expected {
		return ShopifyDraftReadback{}, ErrProductAccessChanged
	}
	app := a.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return ShopifyDraftReadback{}, ErrProductAccessChanged
	}
	var observation wire.ProductObservation
	if productID != "" {
		observation, err = app.Admin.FindProductByID(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, productID)
	} else {
		observation, err = app.Admin.FindDraftBySource(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, sourceKey)
	}
	if err != nil {
		return ShopifyDraftReadback{}, err
	}
	if _, current, err := a.shopifyProductMaterial(ctx, subject, expected.StoreID); err != nil || current != expected {
		return ShopifyDraftReadback{}, ErrProductAccessChanged
	}
	return ShopifyDraftReadback{Product: shopifyObservation(observation), AdminURL: wire.ProductAdminURL(value.Domain, observation.ID)}, nil
}
