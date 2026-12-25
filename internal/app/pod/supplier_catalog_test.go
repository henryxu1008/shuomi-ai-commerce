package podapp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/printify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/printkk"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"github.com/stretchr/testify/require"
)

type catalogAuthority struct {
	scope     collection.Scope
	forbidden bool
}

func (a *catalogAuthority) Authorize(_ context.Context, p string) (collection.Scope, error) {
	if a.forbidden || p != supplymarket.PermissionRead {
		return collection.Scope{}, pod.ErrForbidden
	}
	return a.scope, nil
}

type catalogAccounts map[string]pod.SupplierConnection

func (a catalogAccounts) ResolveCatalogConnection(_ context.Context, s collection.Scope, provider, id string) (pod.SupplierConnection, error) {
	current, ok := a[provider]
	if !ok || current.OrganizationID != s.OrganizationID || current.AccountID != id {
		return pod.SupplierConnection{}, pod.ErrForbidden
	}
	return current, nil
}

type transportFuncCatalog func(*http.Request) (*http.Response, error)

func (f transportFuncCatalog) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type keyFuncPrintify func(context.Context, collection.Scope, pod.SupplierConnection) (printify.CatalogCredentials, error)

func (f keyFuncPrintify) ReadCatalogCredential(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (printify.CatalogCredentials, error) {
	return f(ctx, s, c)
}

type keyFuncPrintKK func(context.Context, collection.Scope, pod.SupplierConnection) (printkk.CatalogCredentials, error)

func (f keyFuncPrintKK) ReadCatalogCredential(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (printkk.CatalogCredentials, error) {
	return f(ctx, s, c)
}
func catalogReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestSupplierCatalogApplicationReadsBothProvidersWithCurrentScopeAndAccount(t *testing.T) {
	owner := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	authority := &catalogAuthority{scope: owner}
	accounts := catalogAccounts{}
	for _, provider := range []string{"printify", "printkk"} {
		accounts[provider] = pod.SupplierConnection{OrganizationID: owner.OrganizationID, Provider: provider, AccountID: "supplier-account", Revision: "r1"}
	}
	var keys, sends int
	var change func()
	var changeAtKey func()
	transport := transportFuncCatalog(func(r *http.Request) (*http.Response, error) {
		sends++
		require.Equal(t, "GET", r.Method)
		require.Empty(t, r.Header.Get("Cookie"))
		if change != nil {
			change()
		}
		switch r.URL.Host + r.URL.Path {
		case "api.printify.com/v1/catalog/blueprints.json":
			return catalogReply(`[{"id":6,"title":"Tee"}]`), nil
		case "api.printify.com/v1/catalog/blueprints/6.json":
			return catalogReply(`{"id":6,"title":"Tee"}`), nil
		case "api.printify.com/v1/catalog/blueprints/6/print_providers.json":
			return catalogReply(`[{"id":7,"title":"Factory"}]`), nil
		case "api.printify.com/v1/catalog/blueprints/6/print_providers/7/variants.json":
			return catalogReply(`{"id":7,"variants":[{"id":1,"title":"Black M","options":{"color":"Black","size":"M"},"placeholders":[{"position":"front","decoration_method":"dtg","width":50,"height":80}]}]}`), nil
		case "api.printkk.com/api/v1/product/page":
			return catalogReply(`{"success":true,"code":200,"data":{"current":1,"size":10,"total":1,"records":[{"productCode":"6","productName":"Tee"}]}}`), nil
		case "api.printkk.com/api/v1/product/6":
			return catalogReply(`{"success":true,"code":200,"data":{"productCode":"6","productName":"Tee","productSpecifications":[{"productSpecificationId":1,"productSpecificationName":"Black M","productSpecificationOriginalPrice":0}],"productPrintAreas":[{"isWhole":0,"printAreas":[{"printAreaCode":9,"printAreaName":"Front"}]}]}}`), nil
		case "api.printkk.com/api/v1/product/category":
			return catalogReply(`{"success":true,"code":200,"data":[]}`), nil
		default:
			t.Fatalf("unexpected external request %s %s", r.Method, r.URL.Host+r.URL.Path)
			return nil, pod.ErrUnavailable
		}
	})
	fakeAuth := func(s collection.Scope, c pod.SupplierConnection) {
		keys++
		require.Equal(t, owner, s)
		require.Equal(t, accounts[c.Provider], c)
		if changeAtKey != nil {
			changeAtKey()
		}
	}
	pf, err := printify.NewCatalogClient(transport, keyFuncPrintify(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (printify.CatalogCredentials, error) {
		fakeAuth(s, c)
		return printify.CatalogCredentials{Scope: s, Connection: c, Token: "printify-fixture"}, nil
	}), time.Now)
	require.NoError(t, err)
	pk, err := printkk.NewCatalogClient(transport, keyFuncPrintKK(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (printkk.CatalogCredentials, error) {
		fakeAuth(s, c)
		return printkk.CatalogCredentials{Scope: s, Connection: c, APIKey: "kk-fixture-token", Secret: "kk-fixture-secret"}, nil
	}), time.Now)
	require.NoError(t, err)
	app, err := NewSupplierCatalog(&Service{Authorization: authority}, accounts, map[string]pod.SupplierCatalogReader{"printify": pf, "printkk": pk})
	require.NoError(t, err)
	q := pod.CatalogQuery{Page: 1, Size: 10}
	pfAccount := CatalogAccountSelection{"printify", "supplier-account", "r1"}
	kkAccount := CatalogAccountSelection{"printkk", "supplier-account", "r1"}
	for _, account := range []CatalogAccountSelection{pfAccount, kkAccount} {
		p, e := app.List(t.Context(), account, q)
		require.NoError(t, e)
		require.Equal(t, accounts[account.Provider], p.Connection)
		require.Equal(t, "6", p.Items[0].ID)
	}
	require.Equal(t, 2, sends)
	require.Equal(t, 2, keys)
	pfd, e := app.Detail(t.Context(), pfAccount, pod.CatalogSelection{ProductID: "6", ManufacturerID: "7"})
	require.NoError(t, e)
	kkd, e := app.Detail(t.Context(), kkAccount, pod.CatalogSelection{ProductID: "6"})
	require.NoError(t, e)
	require.Equal(t, pfd.Product.ID, kkd.Product.ID)
	require.NotEqual(t, pfd.StableVersion(), kkd.StableVersion(), "same remote product ID is not the same supplier identity")
	require.Equal(t, "1", pfd.Variants[0].ID)
	require.Equal(t, "1", kkd.Variants[0].ID)
	require.Nil(t, pfd.Variants[0].OriginalPrice)
	require.Equal(t, &pod.CatalogAmount{Amount: "0"}, kkd.Variants[0].OriginalPrice)
	cat, e := app.Categories(t.Context(), kkAccount, "template")
	require.NoError(t, e)
	require.Empty(t, cat.Items)
	_, e = app.Categories(t.Context(), pfAccount, "template")
	require.ErrorIs(t, e, pod.ErrUnavailable)
	require.Equal(t, 7, sends)
	require.Equal(t, 7, keys)
	inaccessible := kkAccount
	inaccessible.Revision = "old-rev"
	_, e = app.List(t.Context(), inaccessible, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	inaccessible = kkAccount
	inaccessible.AccountID = "other-account"
	_, e = app.List(t.Context(), inaccessible, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	authority.scope.OrganizationID = "org-b"
	_, e = app.List(t.Context(), kkAccount, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	authority.scope = owner
	authority.forbidden = true
	_, e = app.List(t.Context(), kkAccount, q)
	require.Error(t, e)
	require.Equal(t, 7, keys, "unapproved reads never reach credential owner")
	require.Equal(t, 7, sends)
	authority.forbidden = false
	change = func() { authority.scope.MemberID = "member-b"; change = nil }
	d, e := app.Detail(t.Context(), pfAccount, pod.CatalogSelection{ProductID: "6", ManufacturerID: "7"})
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Empty(t, d)
	require.Equal(t, 8, keys, "no second provider read after membership changes")
	require.Equal(t, 8, sends)
	authority.scope = owner
	change = func() { c := accounts["printkk"]; c.Revision = "r2"; accounts["printkk"] = c; change = nil }
	p, e := app.List(t.Context(), kkAccount, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Empty(t, p)
	require.Equal(t, 9, sends)
	require.Equal(t, 9, keys)
	// Even if a binding is revoked while an authorized key is being read,
	// it is revalidated before dispatch, preventing a stale call.
	changeAtKey = func() { c := accounts["printify"]; c.Revision = "r2"; accounts["printify"] = c; changeAtKey = nil }
	p, e = app.List(t.Context(), pfAccount, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Empty(t, p)
	require.Equal(t, 10, keys)
	require.Equal(t, 9, sends)
}
