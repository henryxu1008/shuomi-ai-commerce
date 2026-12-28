package storeobservationsapp

import (
	"context"
	"errors"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	o "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	"time"
)

type Access struct {
	Authorization Authorization
	Official      *storeapp.OfficialObservationAccess
}

func (a Access) ReadSavedTemuOrderBinding(ctx context.Context, s o.Scope, store string) (o.Binding, error) {
	if a.Official == nil {
		return o.Binding{}, o.ErrUnavailable
	}
	return a.Official.ReadSavedTemuOrderBinding(ctx, storecenter.ObservationSubject{OrganizationID: s.OrganizationID, ActorID: s.ActorID, MemberID: s.MemberID, Purpose: storecenter.ObservationPurposeOrders}, store)
}

func (a Access) ReadSavedTikTokOrderBinding(ctx context.Context, s o.Scope, store string) (o.Binding, error) {
	if a.Official == nil {
		return o.Binding{}, o.ErrUnavailable
	}
	return a.Official.ReadSavedTikTokOrderBinding(ctx, storecenter.ObservationSubject{OrganizationID: s.OrganizationID, ActorID: s.ActorID, MemberID: s.MemberID, Purpose: storecenter.ObservationPurposeOrders}, store)
}

func (a Access) ReadSavedWalmartOrderBinding(ctx context.Context, s o.Scope, store string) (o.Binding, error) {
	if a.Official == nil {
		return o.Binding{}, o.ErrUnavailable
	}
	return a.Official.ReadSavedWalmartOrderBinding(ctx, storecenter.ObservationSubject{OrganizationID: s.OrganizationID, ActorID: s.ActorID, MemberID: s.MemberID, Purpose: storecenter.ObservationPurposeOrders}, store)
}

func (a Access) Authorize(ctx context.Context, s o.Scope, k o.Kind, sync bool) error {
	return a.Authorization.Authorize(ctx, s, k, sync)
}
func (a Access) Open(ctx context.Context, s o.Scope, store string, k o.Kind, sync bool, b *o.Binding) (o.Merchant, error) {
	if !k.Valid() || a.Official == nil {
		return nil, o.ErrUnavailable
	}
	purpose := storecenter.ObservationPurposeProducts
	if k == o.Orders {
		purpose = storecenter.ObservationPurposeOrders
	}
	if k == o.SupplyOrders {
		purpose = storecenter.ObservationPurposeSupplyOrders
	}
	return a.Official.Authorize(ctx, storecenter.ObservationSubject{OrganizationID: s.OrganizationID, ActorID: s.ActorID, MemberID: s.MemberID, Purpose: purpose, Sync: sync}, store, b)
}

// Inject the current member-scoped Store repository; no second Store fact source.
type Directory struct {
	Stores        storecenter.Repository
	ShopifyOrders bool
	AmazonOrders  bool
}

func (d Directory) ListStores(ctx context.Context, s o.Scope, kind o.Kind, filter o.DirectoryFilter) ([]string, error) {
	if d.Stores == nil || !s.Valid() || !kind.Valid() {
		return nil, o.ErrUnavailable
	}
	platform := storecenter.Platform(filter.Platform)
	supportsIsolatedOrders := func(p storecenter.Platform) bool {
		return kind == o.Orders && (d.ShopifyOrders && p == storecenter.PlatformShopify || d.AmazonOrders && p == storecenter.PlatformAmazon)
	}
	if filter.Platform != "" && platform != storecenter.PlatformShein && platform != storecenter.PlatformTemu && platform != storecenter.PlatformWalmart && !(kind == o.Orders && platform == storecenter.PlatformTikTokShop) &&
		!supportsIsolatedOrders(platform) {
		return nil, o.ErrInvalid
	}
	if kind == o.SupplyOrders {
		platform = storecenter.PlatformShein
	}
	eligible := func(store *storecenter.Store) bool {
		if store.OrganizationID() != s.OrganizationID || store.RecordStatus() != storecenter.RecordStatusActive || (platform != "" && store.Platform() != platform) {
			return false
		}
		if kind == o.Orders {
			return store.Platform() == storecenter.PlatformShein || store.Platform() == storecenter.PlatformWalmart || store.Platform() == storecenter.PlatformTikTokShop || store.Platform() == storecenter.PlatformTemu || supportsIsolatedOrders(store.Platform())
		}
		return kind != o.Products || store.Platform() != storecenter.PlatformTikTokShop
	}
	if filter.StoreID != "" {
		if !o.ValidID(filter.StoreID) {
			return nil, o.ErrInvalid
		}
		store, err := d.Stores.Get(ctx, s.OrganizationID, filter.StoreID)
		if errors.Is(err, storecenter.ErrNotFound) {
			return nil, o.ErrNotFound
		}
		if err != nil || store == nil {
			return nil, o.ErrUnavailable
		}
		if store.ID() != filter.StoreID || !eligible(store) {
			return nil, o.ErrNotFound
		}
		return []string{store.ID()}, nil
	}
	out := []string{}
	seen := map[string]bool{}
	for page := 1; page <= 5; page++ {
		result, e := d.Stores.List(ctx, s.OrganizationID, storecenter.StoreListQuery{Page: page, PageSize: 100, Platform: platform, Status: storecenter.RecordStatusActive})
		if errors.Is(e, storecenter.ErrNotFound) {
			return nil, o.ErrForbidden
		}
		if e != nil || result.Total > 500 || result.Total < 0 || len(result.Stores) > 100 {
			return nil, o.ErrUnavailable
		}
		for _, store := range result.Stores {
			if !eligible(&store) {
				continue
			}
			if !o.ValidID(store.ID()) || seen[store.ID()] {
				return nil, o.ErrUnavailable
			}
			seen[store.ID()] = true
			out = append(out, store.ID())
		}
		if int64(page*100) >= result.Total {
			return out, nil
		}
	}
	return nil, o.ErrUnavailable
}

type Application struct {
	Service         *o.Service
	Ready           func() bool
	PreparationOnly bool
	HistoryOnly     bool
}
type Capabilities struct {
	HistoryReadOnly    bool   `json:"historyReadOnly,omitempty"`
	AmazonOrders       bool   `json:"amazonOrders,omitempty"`
	ShopifyOrders      bool   `json:"shopifyOrders,omitempty"`
	Available          bool   `json:"available"`
	CanSync            bool   `json:"canSync"`
	RuntimeReady       bool   `json:"runtimeReady"`
	ProviderConfigured bool   `json:"providerConfigured"`
	Kind               o.Kind `json:"kind"`
	Site               string `json:"site"`
	PlatformURL        string `json:"platformUrl"`
}

func Scope(ctx context.Context) (o.Scope, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	s := o.Scope{OrganizationID: id.EffectiveOrganizationID, ActorID: id.UserID, MemberID: id.EffectiveMemberID}
	if !ok || !s.Valid() || id.TenantID != s.OrganizationID || !time.Now().Before(id.TokenExpiresAt) {
		return s, o.ErrForbidden
	}
	return s, nil
}
func (a *Application) RuntimeReady() bool {
	return a != nil && !a.HistoryOnly && a.Service != nil && a.Service.HistoryBinding == nil && a.Service.Repository != nil && a.Service.Access != nil && a.Service.Directory != nil && a.Service.Starter != nil && a.Ready != nil && a.Ready()
}
func (a *Application) HistoryReady() bool {
	return a != nil && a.HistoryOnly && !a.PreparationOnly && a.Service != nil && a.Service.Repository != nil && a.Service.Access != nil && a.Service.Directory != nil && a.Service.HistoryBinding != nil && a.Service.Starter == nil && a.Ready == nil && a.Service.WalmartOrders == nil && a.Service.TikTokOrders == nil && a.Service.TemuOrders == nil && a.Service.ShopifyOrders == nil && a.Service.AmazonOrders == nil
}
func (a *Application) EntryReady() bool { return a.RuntimeReady() || a.HistoryReady() }
func (a *Application) Available() bool {
	return a.RuntimeReady() && !a.PreparationOnly
}
func (a *Application) Capabilities(ctx context.Context, s o.Scope, k o.Kind) (Capabilities, error) {
	c := Capabilities{Kind: k, Site: "shein-us", PlatformURL: "https://sellerhub.shein.com/"}
	if k == o.SupplyOrders {
		c.Site = "unknown"
		c.PlatformURL = ""
	}
	if k == o.Products {
		c.Site = "store-native"
		c.PlatformURL = ""
	}
	if a == nil || a.Service == nil || a.Service.Access == nil {
		return c, o.ErrUnavailable
	}
	if e := a.Service.Access.Authorize(ctx, s, k, false); e != nil {
		return c, e
	}
	c.RuntimeReady = a.RuntimeReady()
	if a.HistoryOnly {
		c.HistoryReadOnly = true
		c.Available = a.HistoryReady() && (k == o.Products || k == o.Orders)
		return c, nil
	}
	c.ProviderConfigured = !a.PreparationOnly
	c.Available = c.RuntimeReady && c.ProviderConfigured
	c.ShopifyOrders = c.Available && k == o.Orders && a.Service.ShopifyOrders != nil
	c.AmazonOrders = c.Available && k == o.Orders && a.Service.AmazonOrders != nil
	e := a.Service.Access.Authorize(ctx, s, k, true)
	if errors.Is(e, o.ErrForbidden) {
		return c, nil
	}
	if e != nil {
		return c, e
	}
	c.CanSync = c.Available
	return c, nil
}
