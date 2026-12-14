package storecenterapp

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// ShopifyChannelWindow is the Store owner's certification for a single
// installation and exclusive operator. It is injected only for a controlled
// development-store window, independently of existing draft authorization.
type ShopifyChannelWindow struct {
	// Store owner attests exclusive control of inventory, locations, transactions and existing writers throughout this window.
	// Version 1 additionally attests exclusive control over markets, shipping profiles and collection sources.
	DeliveryVersion                                int                             `json:",omitempty"`
	InventoryVersion                               int                             `json:",omitempty"`
	DeliverySource                                 wire.DeliverySourceRegistration `json:",omitzero"`
	Subject                                        storecenter.ProductExecutionSubject
	StoreID, ShopID, ApplicationID, InstallationID string
	Domain                                         string
	Generation                                     int64
	Channel                                        wire.OnlineStorePublication
	AttestationID, WritersDigest                   string
	OpensAt, ClosesAt                              time.Time
}

type ShopifyChannelWriter interface {
	Activate(context.Context) error
	Publish(context.Context) error
	StartDeadline() time.Time
}

type ShopifyChannelWindowReader func(context.Context) (ShopifyChannelWindow, error)

type ShopifyChannelAccess struct {
	Access *OfficialProductAccess
	Window ShopifyChannelWindowReader
}

func (w ShopifyChannelWindow) allows(subject storecenter.ProductExecutionSubject, expected MerchantBinding, current storecenter.ShopifyBinding, now time.Time) bool {
	return w.active(now) && subject.Purpose == storecenter.ProductPurposeShopifyChannel && subject == w.Subject && w.StoreID == expected.StoreID &&
		w.ShopID == current.ShopID && w.Domain == current.Domain && w.ApplicationID == current.AppID &&
		w.InstallationID == current.InstallationID && w.Generation == current.Generation &&
		(w.DeliverySource == (wire.DeliverySourceRegistration{}) || w.DeliverySource.StoreVersion == expected.StoreVersion)
}

func (w ShopifyChannelWindow) active(now time.Time) bool {
	decoded, hashErr := hex.DecodeString(w.WritersDigest)
	return (w.DeliveryVersion == 0 || w.DeliveryVersion == 1 && w.InventoryVersion == 1) && hashErr == nil && len(decoded) == 32 && authidentity.IsBoundedIdentifier(w.AttestationID) &&
		!w.OpensAt.IsZero() && !now.Before(w.OpensAt) && now.Before(w.ClosesAt) &&
		(w.DeliverySource == (wire.DeliverySourceRegistration{}) || w.DeliveryVersion == 1 && w.DeliverySource.Valid(now))
}

func (a ShopifyChannelAccess) material(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding) (storecenter.ShopifyBinding, ShopifyChannelWindow, error) {
	if a.Access == nil || a.Window == nil {
		return storecenter.ShopifyBinding{}, ShopifyChannelWindow{}, ErrProductAccessChanged
	}
	value, current, err := a.Access.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || current != expected {
		return storecenter.ShopifyBinding{}, ShopifyChannelWindow{}, ErrProductAccessChanged
	}
	window, err := a.Window(ctx)
	if err != nil || !window.allows(subject, expected, value, a.Access.now()) {
		return storecenter.ShopifyBinding{}, ShopifyChannelWindow{}, ErrProductAccessChanged
	}
	return value, window, nil
}

func (a ShopifyChannelAccess) Channel(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding) (ShopifyChannelWindow, error) {
	_, window, err := a.material(ctx, subject, expected)
	return window, err
}

func (a ShopifyChannelAccess) Preview(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID string, draft shopify.Draft, imageHashes []string) (ShopifyChannelWindow, wire.ChannelPublicationObservation, error) {
	value, window, err := a.material(ctx, subject, expected)
	if err != nil {
		return ShopifyChannelWindow{}, wire.ChannelPublicationObservation{}, err
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return ShopifyChannelWindow{}, wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	if err := a.verifyChannelDraft(ctx, subject, expected, value, window, token.Value, productID, draft, imageHashes); err != nil {
		return ShopifyChannelWindow{}, wire.ChannelPublicationObservation{}, err
	}
	observation, err := app.Admin.VerifyChannelScope(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, productID, window.Channel)
	if err != nil {
		return ShopifyChannelWindow{}, wire.ChannelPublicationObservation{}, err
	}
	return window, observation, nil
}

func (a ShopifyChannelAccess) VerifyWrite(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID string, draft shopify.Draft, imageHashes []string, window ShopifyChannelWindow, delivery shopify.DeliveryProof) (ShopifyChannelWriter, wire.ChannelPublicationObservation, error) {
	value, current, err := a.material(ctx, subject, expected)
	if err != nil || current != window {
		return nil, wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return nil, wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	if err := a.verifyChannelDraft(ctx, subject, expected, value, window, token.Value, productID, draft, imageHashes); err != nil {
		return nil, wire.ChannelPublicationObservation{}, err
	}
	if err := a.verifyDelivery(ctx, subject, expected, window, productID, draft, delivery); err != nil {
		return nil, wire.ChannelPublicationObservation{}, err
	}
	writer, observation, err := app.Admin.PrepareGuardedChannelWrite(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, productID, window.Channel)
	if err != nil {
		return nil, wire.ChannelPublicationObservation{}, err
	}
	if _, check, err := a.material(ctx, subject, expected); err != nil || check != window {
		return nil, wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	checkWindow := func(ctx context.Context) error {
		if window.DeliveryVersion == 1 {
			_, err := a.deliveryMaterial(ctx, subject, expected, window, false)
			return err
		}
		_, current, err := a.material(ctx, subject, expected)
		if err != nil || current != window {
			return ErrProductAccessChanged
		}
		return nil
	}
	return guardedShopifyChannelWriter{ChannelPublicationWrite: writer, check: checkWindow}, observation, nil
}

func (a ShopifyChannelAccess) Read(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, productID string, channel wire.OnlineStorePublication) (wire.ChannelPublicationObservation, error) {
	if a.Access == nil || subject.Purpose != storecenter.ProductPurposeStatus {
		return wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	value, current, err := a.Access.shopifyProductMaterial(ctx, subject, expected.StoreID)
	if err != nil || current.OrganizationID != expected.OrganizationID || current.StoreID != expected.StoreID ||
		current.Shopify.ShopKey != expected.Shopify.ShopKey || current.ApplicationID != expected.ApplicationID {
		return wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return wire.ChannelPublicationObservation{}, ErrProductAccessChanged
	}
	return app.Admin.ReadGuardedChannelResult(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, productID, channel)
}

type guardedShopifyChannelWriter struct {
	*wire.ChannelPublicationWrite
	check func(context.Context) error
}

func (w guardedShopifyChannelWriter) Activate(ctx context.Context) error {
	if err := w.check(ctx); err != nil {
		return err
	}
	return w.ChannelPublicationWrite.Activate(ctx)
}

func (w guardedShopifyChannelWriter) Publish(ctx context.Context) error {
	if err := w.check(ctx); err != nil {
		return err
	}
	return w.ChannelPublicationWrite.Publish(ctx)
}

func (a ShopifyChannelAccess) verifyChannelDraft(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, value storecenter.ShopifyBinding, window ShopifyChannelWindow, token, productID string, draft shopify.Draft, hashes []string) error {
	c := a.Access.applications.shopify.Admin
	identity := shopifyWireIdentity(value.ShopifyInstallation)
	if draft.InitialInventory != nil {
		if window.InventoryVersion != 1 || len(draft.InventoryIDs) == 0 {
			return ErrProductAccessChanged
		}
		before, binding, err := a.Access.shopifyMaterial(ctx, subject, expected.StoreID, true)
		if err != nil || before != value || binding != expected {
			return ErrProductAccessChanged
		}
	}
	if err := c.VerifyChannelProduct(ctx, identity, token, productID, shopifyDraftWire(draft), hashes); err != nil {
		return err
	}
	if draft.InitialInventory == nil {
		return nil
	}
	rows, err := checkShopifyInventory(ctx, c, identity, token, productID, draft)
	if err != nil || len(rows) == 0 || len(rows) != len(draft.Variants) {
		return ErrProductAccessChanged
	}
	for _, row := range rows {
		if !row.Matches {
			return ErrProductAccessChanged
		}
	}
	after, binding, err := a.Access.shopifyMaterial(ctx, subject, expected.StoreID, true)
	if err != nil || after != value || binding != expected {
		return ErrProductAccessChanged
	}
	return nil
}
