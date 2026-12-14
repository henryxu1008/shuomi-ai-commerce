package storecenterapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type ShopifyApplication struct {
	AppID                  string
	InstallURL             string
	StartedInstallation    bool
	LifecycleNotifications bool
	ChannelWindow          ShopifyChannelWindowReader
	OAuth                  *wire.OAuthClient
	Admin                  *wire.AdminClient
	Issuer                 *wire.AppTokenIssuer
	Protection             *wire.PairingProtection
}

type ShopifyConnections struct {
	store          *storecenter.MemberScopedStoreRepository
	app            ShopifyApplication
	trialLifecycle *shopifyTrialLifecycle
}

func NewShopifyConnections(store *storecenter.MemberScopedStoreRepository, app ShopifyApplication) (*ShopifyConnections, error) {
	if store == nil || !validShopifyApplication(app) {
		return nil, storecenter.ErrOfficialConnectionUnavailable
	}
	return &ShopifyConnections{store: store, app: app}, nil
}

func validShopifyApplication(app ShopifyApplication) bool {
	target, err := url.Parse(app.InstallURL)
	return err == nil && target.Scheme == "https" && target.User == nil && target.Fragment == "" &&
		(target.Host == "apps.shopify.com" || target.Host == "admin.shopify.com") && target.Path != "" &&
		strings.HasPrefix(app.AppID, "gid://shopify/App/") && app.Admin != nil && app.OAuth != nil && app.Issuer != nil && app.Protection != nil
}

func (a *ShopifyConnections) Begin(ctx context.Context, c storecenter.OfficialConnectionCommand, browser, state string) (storecenter.OfficialConnectionBegin, error) {
	return a.beginPairing(ctx, c, browser, state, "")
}
func (a *ShopifyConnections) BeginInventory(ctx context.Context, c storecenter.OfficialConnectionCommand, browser, state, purpose string) (storecenter.OfficialConnectionBegin, error) {
	if purpose != "inventory" && purpose != "inventory_channel" && purpose != "delivery_channel" {
		return storecenter.OfficialConnectionBegin{}, storecenter.ErrNotFound
	}
	return a.beginPairing(ctx, c, browser, state, purpose)
}
func (a *ShopifyConnections) beginPairing(ctx context.Context, c storecenter.OfficialConnectionCommand, browser, state, purpose string) (storecenter.OfficialConnectionBegin, error) {
	if !validShopifyNonce(browser) || !validShopifyNonce(state) {
		return storecenter.OfficialConnectionBegin{}, storecenter.ErrNotFound
	}
	now := time.Now()
	digest := shopifyDigestOf(state)
	if identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx); ok && identity.EffectiveOrganizationID == c.OrganizationID {
		owner := storecenter.ShopifyPairing{
			OrganizationID: c.OrganizationID, StoreID: c.StoreID, AttemptID: c.AttemptID,
			ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
			ShopifyInstallation: storecenter.ShopifyInstallation{AppID: a.app.AppID},
		}
		if purpose == "inventory" {
			digest = inventoryPairingDigest(owner, state, nil)
		} else if window := a.channelPairingWindow(ctx, owner, "", now); window != nil {
			if purpose == "delivery_channel" {
				if window.DeliveryVersion != 1 {
					return storecenter.OfficialConnectionBegin{}, storecenter.ErrVersionConflict
				}
				digest = deliveryPairingDigest(owner, state, *window)
			} else if purpose == "inventory_channel" {
				digest = inventoryPairingDigest(owner, state, window)
			} else {
				digest = channelPairingDigest(owner, state, *window)
			}
		} else if purpose != "" {
			return storecenter.OfficialConnectionBegin{}, storecenter.ErrVersionConflict
		}
	} else if purpose != "" {
		return storecenter.OfficialConnectionBegin{}, storecenter.ErrNotFound
	}
	row, err := a.store.BeginShopifyPairing(ctx, c, a.app.AppID, shopifyDigestOf(browser), digest, now)
	if err != nil {
		return storecenter.OfficialConnectionBegin{}, err
	}
	return storecenter.OfficialConnectionBegin{AttemptID: row.AttemptID, AuthorizationURL: a.app.InstallURL, ExpiresAt: row.ExpiresAt,
		AuthorizationMethod: storecenter.OfficialAuthorizationMethod("shopify_oauth")}, nil
}

func (a *ShopifyConnections) Launch(ctx context.Context, key storecenter.ShopifyPairingKey, browser, state, query string) (string, error) {
	row, err := a.store.ReadShopifyPairing(ctx, key, shopifyDigestOf(browser), time.Now())
	if err != nil {
		return "", err
	}
	if row.State != "created" || row.AppID != a.app.AppID {
		return "", storecenter.ErrVersionConflict
	}
	shop, err := a.app.OAuth.VerifyLaunch(query, time.Now())
	if err != nil {
		return "", storecenter.ErrNotFound
	}
	window, err := a.checkChannelPairing(ctx, row, state, shop)
	if err != nil {
		return "", err
	}
	if row.DeliveryConsent() {
		return a.app.OAuth.DeliveryAuthorizationURL(shop, state)
	}
	if row.InventoryConsent() {
		return a.app.OAuth.InventoryAuthorizationURL(shop, state, row.ChannelConsent())
	}
	if window != nil {
		return a.app.OAuth.ChannelAuthorizationURL(shop, state)
	}
	return a.app.OAuth.AuthorizationURL(shop, state)
}

func (a *ShopifyConnections) Stage(ctx context.Context, key storecenter.ShopifyPairingKey, browser, state, query string) (string, bool, error) {
	proof, err := a.app.OAuth.VerifyCallback(query, state, time.Now())
	if err != nil {
		return "", false, storecenter.ErrNotFound
	}
	session := shopifyDigestOf(browser)
	row, err := a.store.ReadShopifyPairing(ctx, key, session, time.Now())
	if err != nil {
		return "", false, err
	}
	if row.AppID != a.app.AppID {
		return "", false, storecenter.ErrVersionConflict
	}
	window, err := a.checkChannelPairing(ctx, row, state, proof.Shop())
	if err != nil {
		return "", false, err
	}
	row, err = a.store.ClaimShopifyPairing(ctx, key, session, row.StateDigest, time.Now())
	if err != nil {
		return "", false, err
	}
	exchange := a.app.OAuth.ExchangeOwnerCode
	if row.DeliveryConsent() {
		exchange = a.app.OAuth.ExchangeDeliveryOwnerCode
	} else if row.InventoryConsent() {
		exchange = func(ctx context.Context, proof wire.OwnerCallback) (wire.OwnerAccessToken, error) {
			return a.app.OAuth.ExchangeInventoryOwnerCode(ctx, proof, row.ChannelConsent())
		}
	} else if window != nil {
		exchange = a.app.OAuth.ExchangeChannelOwnerCode
	}
	token, err := exchange(ctx, proof)
	if err != nil {
		if errors.Is(err, wire.ErrShopOwnerRequired) {
			return "", false, storecenter.ErrShopifyOwnerRequired
		}
		return "", false, storecenter.ErrOfficialConnectionUnavailable
	}
	installation, err := a.app.Admin.Installation(ctx, proof.Shop(), token.Value, a.app.AppID)
	if err != nil {
		return "", false, storecenter.ErrOfficialConnectionUnavailable
	}
	if row.DeliveryConsent() && a.app.Admin.VerifyDeliveryInstallation(ctx, installation, token.Value) != nil || row.InventoryConsent() && a.app.Admin.VerifyInventoryInstallation(ctx, installation, token.Value, row.ChannelConsent()) != nil {
		return "", false, storecenter.ErrShopifyOwnerRequired
	}
	if window != nil {
		if installation.ShopID != window.ShopID || installation.Domain != window.Domain {
			return "", false, storecenter.ErrNotFound
		}
		if _, err := a.checkChannelPairing(ctx, row, state, installation.Domain); err != nil {
			return "", false, err
		}
	}
	generation, err := a.store.ShopifyPairingGeneration(ctx, key, session, shopifyIdentity(installation), time.Now())
	if err != nil {
		return "", false, err
	}
	keyID, ciphertext, err := a.app.Protection.Seal(pairingAAD(row, installation, generation), token, time.Now())
	if err != nil {
		return "", false, storecenter.ErrOfficialConnectionUnavailable
	}
	staged, err := a.store.StageShopifyPairing(ctx, key, session, shopifyIdentity(installation), generation, keyID, ciphertext, time.Now())
	return staged.Domain, staged.ChannelConsent(), err
}

func (a *ShopifyConnections) Confirm(ctx context.Context, key storecenter.ShopifyPairingKey, browser, state string) (storecenter.ShopifyBinding, error) {
	session := shopifyDigestOf(browser)
	row, err := a.store.ReadShopifyPairing(ctx, key, session, time.Now())
	if err != nil {
		return storecenter.ShopifyBinding{}, err
	}
	if row.AppID != a.app.AppID {
		return storecenter.ShopifyBinding{}, storecenter.ErrVersionConflict
	}
	if row.InventoryConsent() {
		if _, err := a.checkChannelPairing(ctx, row, state, row.Domain); err != nil {
			return storecenter.ShopifyBinding{}, err
		}
	}
	if row.State == "confirmed" {
		binding, err := a.store.ReadShopifyBinding(ctx, key.OrganizationID, key.StoreID)
		if err != nil {
			return storecenter.ShopifyBinding{}, err
		}
		return a.store.ConfirmShopifyPairing(ctx, key, session, binding.ShopifyInstallation, time.Now(), 0)
	}
	if row.State != "staged" {
		return storecenter.ShopifyBinding{}, storecenter.ErrVersionConflict
	}
	if row.ChannelConsent() && !row.InventoryConsent() {
		if _, err := a.checkChannelPairing(ctx, row, state, row.Domain); err != nil {
			return storecenter.ShopifyBinding{}, err
		}
	}
	expected := shopifyWireIdentity(row.ShopifyInstallation)
	token, err := a.app.Protection.Open(pairingAAD(row, expected, row.Generation), row.KeyID, row.Ciphertext, time.Now())
	if err != nil {
		return storecenter.ShopifyBinding{}, storecenter.ErrOfficialConnectionUnavailable
	}
	revision, err := a.store.ReadShopifyLifecycleRevision(ctx, row.ShopifyInstallation)
	if err != nil {
		return storecenter.ShopifyBinding{}, err
	}
	actual, err := a.app.Admin.Installation(ctx, expected.Domain, token.Value, a.app.AppID)
	if err != nil || actual != expected {
		return storecenter.ShopifyBinding{}, storecenter.ErrVersionConflict
	}
	if row.DeliveryConsent() && a.app.Admin.VerifyDeliveryInstallation(ctx, actual, token.Value) != nil || row.InventoryConsent() && a.app.Admin.VerifyInventoryInstallation(ctx, actual, token.Value, row.ChannelConsent()) != nil {
		return storecenter.ShopifyBinding{}, storecenter.ErrShopifyOwnerRequired
	}
	if row.ChannelConsent() {
		if err := a.app.Admin.VerifyChannelInstallation(ctx, expected, token.Value); err != nil {
			return storecenter.ShopifyBinding{}, storecenter.ErrShopifyOwnerRequired
		}
		if _, err := a.checkChannelPairing(ctx, row, state, actual.Domain); err != nil {
			return storecenter.ShopifyBinding{}, err
		}
	}
	return a.store.ConfirmShopifyPairing(ctx, key, session, shopifyIdentity(actual), time.Now(), revision)
}

func (a *ShopifyConnections) Read(ctx context.Context, org, storeID string) (storecenter.ShopifyBinding, error) {
	return a.store.ReadShopifyBinding(ctx, org, storeID)
}

func (a *ShopifyConnections) Status(ctx context.Context, org, storeID string) (storecenter.ConnectionStatus, error) {
	_, err := a.store.ReadShopifyBinding(ctx, org, storeID)
	if errors.Is(err, storecenter.ErrShopifyLifecyclePending) {
		return storecenter.ConnectionStatusUnavailable, nil
	}
	if errors.Is(err, storecenter.ErrNotFound) {
		return storecenter.ConnectionStatusDisconnected, nil
	}
	if err != nil {
		return storecenter.ConnectionStatusUnavailable, err
	}
	return storecenter.ConnectionStatusConnected, nil
}

func (a *ShopifyConnections) verifyServiceConnection(ctx context.Context, input storecenter.ConnectionStatusInput) (storecenter.ShopifyBinding, error) {
	binding, err := a.store.ReadShopifyBinding(ctx, input.OrganizationID, input.StoreID)
	if errors.Is(err, storecenter.ErrNotFound) {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionNotFresh
	}
	if err != nil || binding.ShopKey != input.ConnectionRef || binding.AppID != a.app.AppID {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionUnavailable
	}
	token, err := a.app.Issuer.Issue(ctx, binding.Domain)
	if err != nil {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionUnavailable
	}
	installation, err := a.app.Admin.Installation(ctx, binding.Domain, token.Value, binding.AppID)
	if err != nil {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionUnavailable
	}
	if shopifyIdentity(installation) != binding.ShopifyInstallation {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionNotFresh
	}
	current, err := a.store.ReadShopifyBinding(ctx, input.OrganizationID, input.StoreID)
	if err != nil || current != binding {
		return storecenter.ShopifyBinding{}, storecenter.ErrConnectionSnapshotChanged
	}
	return binding, nil
}

func pairingAAD(row storecenter.ShopifyPairing, identity wire.Installation, generation int64) wire.PairingBinding {
	binding := wire.PairingBinding{OrganizationID: row.OrganizationID, ActorID: row.ActorID, MemberID: row.MemberID, StoreID: row.StoreID,
		AttemptID: row.AttemptID, SessionDigest: row.SessionDigest, Installation: identity, Generation: generation, ExpiresAt: row.ExpiresAt}
	if row.ChannelConsent() || row.InventoryConsent() {
		binding.ChannelStateDigest = row.StateDigest
	}
	return binding
}

func shopifyIdentity(v wire.Installation) storecenter.ShopifyInstallation {
	return storecenter.ShopifyInstallation{AppID: v.AppID, ShopID: v.ShopID, InstallationID: v.ID, Domain: v.Domain, Currency: v.Currency}
}

func shopifyWireIdentity(v storecenter.ShopifyInstallation) wire.Installation {
	return wire.Installation{AppID: v.AppID, ShopID: v.ShopID, ID: v.InstallationID, Domain: v.Domain, Currency: v.Currency}
}

func validShopifyNonce(value string) bool {
	return len(value) == 43 && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) == -1
}

func shopifyDigestOf(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
