package podapp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/credentialprotection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"github.com/stretchr/testify/require"
)

type bindingAuthority struct {
	scope        collection.Scope
	read, manage bool
}

func (a *bindingAuthority) Authorize(_ context.Context, p string) (collection.Scope, error) {
	if p == supplymarket.PermissionRead && a.read || p == authz.PermissionWorkbenchSourceAccountManage && a.manage {
		return a.scope, nil
	}
	return collection.Scope{}, pod.ErrForbidden
}

type fixtureBindingStore struct {
	rows        map[string]pod.SupplierBinding
	sealedReads int
}

func (s *fixtureBindingStore) ReadBinding(_ context.Context, org, provider string, sealed bool) (pod.SupplierBinding, error) {
	b, ok := s.rows[org+"/"+provider]
	if !ok {
		return pod.SupplierBinding{}, pod.ErrNotFound
	}
	if sealed {
		s.sealedReads++
	} else {
		b.KeyID = ""
		b.Ciphertext = ""
	}
	return b, nil
}
func (s *fixtureBindingStore) ChangeBinding(_ context.Context, org, provider string, f func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error) {
	k := org + "/" + provider
	b, changed, e := f(s.rows[k])
	if e != nil {
		return pod.SupplierBinding{}, e
	}
	if changed {
		s.rows[k] = b
	}
	return b, nil
}
func newTestBinding(t *testing.T) (*SupplierBindings, *fixtureBindingStore, *bindingAuthority, *int) {
	t.Helper()
	auth := &bindingAuthority{collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}, true, true}
	store := &fixtureBindingStore{rows: map[string]pod.SupplierBinding{}}
	p, e := credentialprotection.NewAESGCM("fixture-catalog-key", make([]byte, 32))
	require.NoError(t, e)
	sends := 0
	transport := transportFuncCatalog(func(r *http.Request) (*http.Response, error) {
		sends++
		require.Equal(t, "GET", r.Method)
		switch r.URL.Host {
		case "api.printify.com":
			require.Equal(t, "Bearer fixture-printify-secret", r.Header.Get("Authorization"))
			return catalogReply(`[{"id":6,"title":"Tee"}]`), nil
		case "api.printkk.com":
			require.Equal(t, "fixture-printkk-key", r.Header.Get("Api-Key"))
			return catalogReply(`{"success":true,"code":200,"data":{"current":1,"size":1,"total":1,"records":[{"productCode":"6","productName":"Tee"}]}}`), nil
		}
		t.Fatalf("unexpected fixture endpoint")
		return nil, pod.ErrUnavailable
	})
	service, e := NewSupplierBindings(auth, store, p, transport, time.Now)
	require.NoError(t, e)
	return service, store, auth, &sends
}

func TestSupplierBindingSaveVerifyRevokeAndReplay(t *testing.T) {
	svc, store, auth, sends := newTestBinding(t)
	mgr := auth.scope
	op := uuid.NewString()
	command := pod.SupplierBindingCommand{Provider: "printify", ExpectedRevision: "0", OperationID: op, Action: "save", Token: "fixture-printify-secret"}
	meta, e := svc.Configure(t.Context(), command)
	require.NoError(t, e)
	require.True(t, meta.Configured)
	require.False(t, meta.Verified)
	require.Equal(t, "1", meta.Revision)
	require.Equal(t, 0, *sends, "saving is only local")
	require.NotContains(t, store.rows["org-a/printify"].Ciphertext, command.Token)
	raw, e := json.Marshal(meta)
	require.NoError(t, e)
	require.NotContains(t, string(raw), command.Token)
	before := store.sealedReads
	all, e := svc.Metadata(t.Context())
	require.NoError(t, e)
	require.Len(t, all, 2)
	require.Equal(t, before, store.sealedReads)
	command.Token = "different"
	_, e = svc.Configure(t.Context(), command)
	require.ErrorIs(t, e, pod.ErrConflict)
	command.Token = "fixture-printify-secret"
	same, e := svc.Configure(t.Context(), command)
	require.NoError(t, e)
	require.Equal(t, meta, same)
	selected := CatalogAccountSelection{Provider: meta.Provider, AccountID: meta.AccountID, Revision: meta.Revision}
	q := pod.CatalogQuery{Page: 1, Size: 1}
	_, e = svc.Catalog.List(t.Context(), selected, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	key := uuid.NewString()
	auth.manage = false
	_, e = svc.Verify(t.Context(), selected, key, "0")
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Zero(t, *sends)
	auth.manage = true
	v, e := svc.Verify(t.Context(), selected, key, "0")
	require.NoError(t, e)
	require.True(t, v.Binding.Verified)
	require.NotNil(t, v.Page)
	require.Equal(t, 1, *sends)
	v, e = svc.Verify(t.Context(), selected, key, "0")
	require.NoError(t, e)
	require.True(t, v.Binding.Verified)
	require.Nil(t, v.Page)
	require.Equal(t, 1, *sends, "same test must not dispatch twice")
	auth.manage = false
	page, e := svc.Catalog.List(t.Context(), selected, q)
	require.NoError(t, e)
	require.Equal(t, "6", page.Items[0].ID)
	require.Equal(t, 2, *sends)
	auth.scope = collection.Scope{OrganizationID: "org-b", ActorID: "actor-b", MemberID: "member-b"}
	before = store.sealedReads
	_, e = svc.Catalog.List(t.Context(), selected, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Equal(t, before, store.sealedReads)
	auth.scope = mgr
	auth.manage = true
	d, e := svc.Configure(t.Context(), pod.SupplierBindingCommand{Provider: "printify", AccountID: meta.AccountID, ExpectedRevision: meta.Revision, OperationID: uuid.NewString(), Action: "disconnect"})
	require.NoError(t, e)
	require.False(t, d.Configured)
	require.False(t, d.Verified)
	require.Equal(t, "2", d.Revision)
	require.Empty(t, store.rows["org-a/printify"].Ciphertext)
	_, e = svc.Catalog.List(t.Context(), selected, q)
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Equal(t, 2, *sends)
}
func TestSupplierBindingPrintKKVerifiedByOneExplicitRead(t *testing.T) {
	svc, _, _, sends := newTestBinding(t)
	b, e := svc.Configure(t.Context(), pod.SupplierBindingCommand{Provider: "printkk", ExpectedRevision: "0", OperationID: uuid.NewString(), Action: "save", APIKey: "fixture-printkk-key", Secret: "fixture-printkk-secret"})
	require.NoError(t, e)
	v, e := svc.Verify(t.Context(), CatalogAccountSelection{b.Provider, b.AccountID, b.Revision}, uuid.NewString(), "0")
	require.NoError(t, e)
	require.True(t, v.Binding.Verified)
	require.Equal(t, "6", v.Page.Items[0].ID)
	require.Equal(t, 1, *sends)
}

func (s *fixtureBindingStore) ChangeBindingTest(ctx context.Context, org, provider string, f func(pod.SupplierBinding) (pod.SupplierBinding, bool, error)) (pod.SupplierBinding, error) {
	return s.ChangeBinding(ctx, org, provider, func(old pod.SupplierBinding) (pod.SupplierBinding, bool, error) {
		key, cipher := old.KeyID, old.Ciphertext
		old.KeyID = ""
		old.Ciphertext = ""
		next, changed, e := f(old)
		next.KeyID = key
		next.Ciphertext = cipher
		return next, changed, e
	})
}

func TestSupplierBindingFailedNewTestInvalidatesOldProofAndBlocksRead(t *testing.T) {
	svc, store, authority, _ := newTestBinding(t)
	calls := 0
	fail := false
	service, e := NewSupplierBindings(authority, store, svc.protection, transportFuncCatalog(func(r *http.Request) (*http.Response, error) {
		calls++
		if fail {
			// A normal request cannot use older qualification during this test claim.
			row := store.rows["org-a/printify"]
			_, e := svc.ResolveCatalogConnection(t.Context(), authority.scope, row.Provider, row.AccountID)
			require.ErrorIs(t, e, pod.ErrForbidden)
			response := catalogReply("denied fixture")
			response.StatusCode = 401
			return response, nil
		}
		return catalogReply(`[{"id":6,"title":"Tee"}]`), nil
	}), time.Now)
	require.NoError(t, e)
	svc = service
	b, e := svc.Configure(t.Context(), pod.SupplierBindingCommand{Provider: "printify", ExpectedRevision: "0", OperationID: uuid.NewString(), Action: "save", Token: "fixture-printify-secret"})
	require.NoError(t, e)
	sel := CatalogAccountSelection{b.Provider, b.AccountID, b.Revision}
	firstKey := uuid.NewString()
	v, e := svc.Verify(t.Context(), sel, firstKey, "0")
	require.NoError(t, e)
	require.True(t, v.Binding.Verified)
	fail = true
	key := uuid.NewString()
	v, e = svc.Verify(t.Context(), sel, key, "1")
	require.NoError(t, e)
	require.False(t, v.Binding.Verified)
	require.Equal(t, "failed", v.Binding.TestState)
	require.Nil(t, v.Page)
	_, e = svc.Catalog.List(t.Context(), sel, pod.CatalogQuery{Page: 1, Size: 1})
	require.ErrorIs(t, e, pod.ErrForbidden)
	_, e = svc.Verify(t.Context(), sel, firstKey, "0")
	require.ErrorIs(t, e, pod.ErrConflict)
	v, e = svc.Verify(t.Context(), sel, key, "1")
	require.NoError(t, e)
	require.False(t, v.Binding.Verified)
	require.Equal(t, 2, calls)
}
func TestSupplierBindingRateBoundAndRotationSharesBucket(t *testing.T) {
	svc, _, _, _ := newTestBinding(t)
	now := time.Now()
	svc.now = func() time.Time { return now }
	c := pod.SupplierConnection{OrganizationID: "org", Provider: "printify", AccountID: "account", Revision: "1"}
	for i := 0; i < 10; i++ {
		require.True(t, svc.allowRead(c))
	}
	c.Revision = "2"
	require.False(t, svc.allowRead(c))
	now = now.Add(2 * time.Second)
	require.True(t, svc.allowRead(c))
	c.AccountID = "other"
	require.True(t, svc.allowRead(c))
}

func TestSupplierBindingUnknownTrialReadbackNeverDispatchesAgain(t *testing.T) {
	svc, store, authority, _ := newTestBinding(t)
	now := time.Now()
	sends := 0
	service, e := NewSupplierBindings(authority, store, svc.protection, transportFuncCatalog(func(r *http.Request) (*http.Response, error) { sends++; return catalogReply("not JSON"), nil }), func() time.Time { return now })
	require.NoError(t, e)
	b, e := service.Configure(t.Context(), pod.SupplierBindingCommand{Provider: "printify", ExpectedRevision: "0", OperationID: uuid.NewString(), Action: "save", Token: "fixture-printify-secret"})
	require.NoError(t, e)
	selected := CatalogAccountSelection{b.Provider, b.AccountID, b.Revision}
	key := uuid.NewString()
	_, e = service.Verify(t.Context(), selected, key, "0")
	require.ErrorIs(t, e, pod.ErrUnknown)
	require.Equal(t, 1, sends)
	repeat, e := service.Verify(t.Context(), selected, key, "0")
	require.NoError(t, e)
	require.Equal(t, "checking", repeat.Binding.TestState)
	require.False(t, repeat.Binding.Verified)
	require.Nil(t, repeat.Page)
	now = now.Add(31 * time.Second)
	repeat, e = service.Verify(t.Context(), selected, key, "0")
	require.NoError(t, e)
	require.Equal(t, "unknown", repeat.Binding.TestState)
	require.Equal(t, 1, sends)
	_, e = service.Catalog.List(t.Context(), selected, pod.CatalogQuery{Page: 1, Size: 1})
	require.ErrorIs(t, e, pod.ErrForbidden)
	require.Equal(t, 1, sends)
}
