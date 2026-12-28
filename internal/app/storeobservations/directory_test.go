package storeobservationsapp

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	o "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	"github.com/stretchr/testify/require"
)

type mixedStoreDirectory struct {
	storecenter.Repository
	stores []storecenter.Store
}

func (r mixedStoreDirectory) List(_ context.Context, organization string, query storecenter.StoreListQuery) (storecenter.StorePage, error) {
	var out []storecenter.Store
	for _, store := range r.stores {
		if store.OrganizationID() == organization && (query.Platform == "" || query.Platform == store.Platform()) {
			out = append(out, store)
		}
	}
	return storecenter.StorePage{Stores: out, Total: int64(len(out))}, nil
}

func TestMixedDirectoryOrdersIncludeTemuAndProductsKeepOriginalPlatforms(t *testing.T) {
	repo := mixedStoreDirectory{}
	for _, platform := range []string{"shein", "temu", "walmart", "tiktokshop"} {
		input := storecenter.CreateStoreInput{ID: uuid.NewString(), OrganizationID: "org-a", ActorSubject: "actor-a", Name: platform, Platform: platform, Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: time.Now()}
		if platform == "tiktokshop" {
			input.ExternalStoreID = "USCODE"
		}
		store, err := storecenter.NewStore(input)
		require.NoError(t, err)
		repo.stores = append(repo.stores, *store)
	}
	d := Directory{Stores: repo}
	scope := o.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	orders, err := d.ListStores(context.Background(), scope, o.Orders, o.DirectoryFilter{})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[0].ID(), repo.stores[1].ID(), repo.stores[2].ID(), repo.stores[3].ID()}, orders)
	products, err := d.ListStores(context.Background(), scope, o.Products, o.DirectoryFilter{})
	require.NoError(t, err)
	require.Len(t, products, 3)
	_, err = d.ListStores(context.Background(), scope, o.Kind("unsupported"), o.DirectoryFilter{})
	require.Error(t, err)
	temu, err := d.ListStores(context.Background(), scope, o.Products, o.DirectoryFilter{Platform: "temu"})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[1].ID()}, temu)
	walmart, err := d.ListStores(context.Background(), scope, o.Orders, o.DirectoryFilter{Platform: "walmart"})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[2].ID()}, walmart)
	shein, err := d.ListStores(context.Background(), scope, o.Orders, o.DirectoryFilter{Platform: "shein"})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[0].ID()}, shein)
	tiktok, err := d.ListStores(context.Background(), scope, o.Orders, o.DirectoryFilter{Platform: "tiktokshop"})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[3].ID()}, tiktok)
	_, err = d.ListStores(context.Background(), scope, o.Products, o.DirectoryFilter{Platform: "tiktokshop"})
	require.ErrorIs(t, err, o.ErrInvalid)
	temuOrders, err := d.ListStores(context.Background(), scope, o.Orders, o.DirectoryFilter{Platform: "temu"})
	require.NoError(t, err)
	require.Equal(t, []string{repo.stores[1].ID()}, temuOrders)
}

type directStoreDirectory struct {
	storecenter.Repository
	selected *storecenter.Store
	err      error
}

func (r directStoreDirectory) Get(context.Context, string, string) (*storecenter.Store, error) {
	return r.selected, r.err
}
func (r directStoreDirectory) List(context.Context, string, storecenter.StoreListQuery) (storecenter.StorePage, error) {
	return storecenter.StorePage{Total: 501}, nil
}

func TestSingleObservationStoreMatchesMemberPlatformAndActiveState(t *testing.T) {
	s := o.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	id := uuid.NewString()
	shop, err := storecenter.NewStore(storecenter.CreateStoreInput{ID: id, OrganizationID: s.OrganizationID, ActorSubject: s.ActorID, Name: "Store 501", Platform: "shein", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: time.Now()})
	require.NoError(t, err)
	d := Directory{Stores: directStoreDirectory{selected: shop}}
	_, err = d.ListStores(t.Context(), s, o.Orders, o.DirectoryFilter{Platform: "shein"})
	require.ErrorIs(t, err, o.ErrUnavailable)
	filter := o.DirectoryFilter{Platform: "shein", StoreID: id}
	got, err := d.ListStores(t.Context(), s, o.Orders, filter)
	require.NoError(t, err)
	require.Equal(t, []string{id}, got)
	for _, invalid := range []o.DirectoryFilter{{Platform: "walmart", StoreID: id}, {StoreID: uuid.NewString()}} {
		_, err = d.ListStores(t.Context(), s, o.Orders, invalid)
		require.ErrorIs(t, err, o.ErrNotFound)
	}
	other := s
	other.OrganizationID = "org-b"
	_, err = d.ListStores(t.Context(), other, o.Orders, filter)
	require.ErrorIs(t, err, o.ErrNotFound)
	require.NoError(t, shop.TransitionTo(storecenter.RecordStatusDisabled, s.ActorID, time.Now()))
	_, err = d.ListStores(t.Context(), s, o.Orders, filter)
	require.ErrorIs(t, err, o.ErrNotFound)
	d.Stores = directStoreDirectory{err: storecenter.ErrNotFound}
	_, err = d.ListStores(t.Context(), s, o.Orders, filter)
	require.ErrorIs(t, err, o.ErrNotFound)
}
