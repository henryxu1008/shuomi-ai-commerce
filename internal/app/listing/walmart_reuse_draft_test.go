package listingapp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type walmartDraftStore struct {
	scope collection.Scope
	ids   map[string]string
}

func (s *walmartDraftStore) ReadWalmartDraftBinding(_ context.Context, scope collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
	if s.scope != scope || s.ids[id] == "" {
		return storecenter.ProductMerchantBinding{}, preparation.ErrForbidden
	}
	return storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: id, Platform: storecenter.PlatformWalmart, Site: "walmart-us",
		ApplicationID: "isolated", ApplicationRevision: "fixture-1", CredentialExpiresAt: time.Now().Add(time.Hour), ScopesHash: strings.Repeat("b", 64), SupplierIdentityHash: s.ids[id],
		Walmart: storecenter.WalmartMerchantBinding{Market: "US", Environment: "sandbox", GrantID: "d0d1d2d3-d4d5-46d7-88d9-dadbdcdddedf", Generation: 1, GrantVersion: 1}}, nil
}

type reuseDraftMemory struct {
	records      []copydraft.Revision
	beforeCommit func()
}

func (m *reuseDraftMemory) Latest(_ context.Context, t copydraft.Target) (copydraft.Revision, error) {
	for i := len(m.records) - 1; i >= 0; i-- {
		if m.records[i].Target == t {
			return m.records[i], nil
		}
	}
	return copydraft.Revision{}, preparation.ErrNotFound
}
func (m *reuseDraftMemory) Command(_ context.Context, scope collection.Scope, key string) (copydraft.Revision, error) {
	for _, r := range m.records {
		if r.Target.Scope == scope && r.CommandKey == key {
			return r, nil
		}
	}
	return copydraft.Revision{}, preparation.ErrNotFound
}
func (m *reuseDraftMemory) Append(ctx context.Context, c copydraft.Commit) (copydraft.Revision, error) {
	if !c.Valid() {
		return copydraft.Revision{}, preparation.ErrInvalid
	}
	old, err := m.Latest(ctx, c.Target)
	if err != nil && !errors.Is(err, preparation.ErrNotFound) {
		return copydraft.Revision{}, err
	}
	if old.Revision != c.Input.ExpectedRevision {
		return copydraft.Revision{}, preparation.ErrConflict
	}
	if m.beforeCommit != nil {
		m.beforeCommit()
	}
	if err = c.CheckAccess(ctx); err != nil {
		return copydraft.Revision{}, err
	}
	row := copydraft.Revision{Target: c.Target, Origin: c.Origin, ID: copydraft.ID(c.Target.Scope, c.Key), CommandKey: c.Key,
		InputHash: c.RequestHash(), TargetProof: c.Input.TargetProof, Revision: c.Input.ExpectedRevision + 1,
		Content: c.Input.Content, CreatedAt: time.Now().UTC(), LocalReview: c.Review}
	m.records = append(m.records, row)
	return row, nil
}

func TestTargetCopyRequestRejectsForeignProofAndUnexpectedRevision(t *testing.T) {
	h := strings.Repeat("b", 64)
	in := copydraft.SaveInput{ReceiptID: uuid.NewString(), OriginProof: h, TargetProof: h, Content: copydraft.Text{Title: "Oak case", Description: "Solid oak."}}
	require.NoError(t, in.Validate())
	for _, alter := range []func(*copydraft.SaveInput){
		func(i *copydraft.SaveInput) { i.ReceiptID = "latest" },
		func(i *copydraft.SaveInput) { i.ExpectedRevision = -1 },
		func(i *copydraft.SaveInput) { i.OriginProof = strings.Repeat("z", 64) },
		func(i *copydraft.SaveInput) { i.TargetProof = "walmart-us" },
		func(i *copydraft.SaveInput) { i.Content.Title = "Oak\x00" },
		func(i *copydraft.SaveInput) { i.Content.Title = strings.Repeat("图", 350) },
	} {
		tmp := in
		alter(&tmp)
		require.ErrorIs(t, tmp.Validate(), preparation.ErrInvalid)
	}
}

func TestTargetCopyReplayAndReloadStillRequireBothOriginalAndDestination(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f := newReuseFixture(t, "en-US")
	f.item.BatchID = uuid.NewString()
	original := &reuseReadOnlyStore{shopifyDraftFixture: f.store, allowed: true}
	f.service.Upload.dependencies.ShopifyStores = original
	store := uuid.NewString()
	storeHash := collection.Digest("destination seller")
	stores := &walmartDraftStore{scope: f.scope, ids: map[string]string{store: storeHash}}
	repo := &reuseDraftMemory{}
	service := &WalmartSavedDrafts{Reuse: f.service, Stores: stores, Drafts: repo}
	preview, err := f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID)
	require.NoError(t, err)
	empty, err := service.Read(ctx, f.item.ID, store, "")
	require.NoError(t, err)
	require.Nil(t, empty.Draft)
	in := copydraft.SaveInput{ReceiptID: f.ref.ReceiptID, OriginProof: preview.OriginProof, TargetProof: empty.TargetProof,
		Content: copydraft.Text{Title: "Only this destination", Description: "My local edit"}}
	key := uuid.NewString()
	forged := in
	forged.OriginProof = collection.Digest("fabricated approval")
	_, err = service.Save(ctx, f.item.ID, store, key, forged)
	require.ErrorIs(t, err, preparation.ErrConflict)
	forged = in
	forged.ReceiptID = uuid.NewString()
	_, err = service.Save(ctx, f.item.ID, store, key, forged)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	// A revocation after the preview and original checks prevents append.
	repo.beforeCommit = func() { original.allowed = false }
	_, err = service.Save(ctx, f.item.ID, store, key, in)
	require.ErrorIs(t, err, preparation.ErrForbidden)
	require.Empty(t, repo.records)
	repo.beforeCommit = nil
	original.allowed = true
	saved, err := service.Save(ctx, f.item.ID, store, key, in)
	require.NoError(t, err)
	require.NotNil(t, saved.Draft)
	require.Equal(t, key, saved.CommandKey)
	require.Equal(t, in.Content, saved.Draft.Content)
	updated := f.versions[2]
	updated.Version++
	updated.Snapshot.Title = "Changed"
	f.versions[3] = updated
	reloaded, err := service.Read(ctx, f.item.ID, store, "")
	require.NoError(t, err)
	require.Empty(t, reloaded.CommandKey)
	require.True(t, reloaded.Draft.Outdated)
	require.Equal(t, saved.Draft.ID, reloaded.Draft.ID)
	replayed, err := service.Save(ctx, f.item.ID, store, key, in)
	require.NoError(t, err)
	require.Equal(t, reloaded.Draft, replayed.Draft)
	revision := in
	revision.ExpectedRevision = 1
	_, err = service.Save(ctx, f.item.ID, store, uuid.NewString(), revision)
	require.ErrorIs(t, err, preparation.ErrConflict)

	assertHidden := func() {
		t.Helper()
		for _, command := range []string{"", key} {
			out, err := service.Read(ctx, f.item.ID, store, command)
			require.ErrorIs(t, err, preparation.ErrForbidden)
			require.Empty(t, out)
		}
		out, err := service.Save(ctx, f.item.ID, store, key, in)
		require.Error(t, err)
		require.Empty(t, out)
	}
	original.allowed = false
	assertHidden()
	original.allowed = true
	delete(stores.ids, store)
	assertHidden()
	stores.ids[store] = collection.Digest("different seller re-paired")
	assertHidden()
	require.Len(t, repo.records, 1)
	require.Equal(t, 1, f.store.writes)
}

func TestTargetCopyProvenanceIsBoundToExactPreviewAndCurrentStore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	f := newReuseFixture(t, "en-US")
	f.item.BatchID = uuid.NewString()
	a, b := uuid.NewString(), uuid.NewString()
	stores := &walmartDraftStore{scope: f.scope, ids: map[string]string{a: strings.Repeat("c", 64), b: strings.Repeat("d", 64)}}
	drafts := &WalmartSavedDrafts{Reuse: f.service, Stores: stores}
	first, err := f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID)
	require.NoError(t, err)
	require.True(t, copydraft.ValidProof(first.OriginProof))
	scope, item, target, err := drafts.context(ctx, f.item.ID, a, true)
	require.NoError(t, err)
	_, _, other, err := drafts.context(ctx, f.item.ID, b, true)
	require.NoError(t, err)
	require.NotEqual(t, target.Proof(), other.Proof())
	src, err := drafts.Reuse.approvedCopy(ctx, scope, item, f.ref.ReceiptID)
	require.NoError(t, err)
	require.Equal(t, first.OriginProof, src.origin.Proof(scope, item))
	require.Equal(t, f.ref.ReceiptID, src.origin.ReceiptID)
	// The original stays fixed when another Catalog version is published.
	latest := f.versions[2]
	latest.Version++
	latest.Snapshot.Title = "Latest"
	f.versions[3] = latest
	old, err := drafts.Reuse.approvedCopy(ctx, scope, item, f.ref.ReceiptID)
	require.NoError(t, err)
	require.Equal(t, "changed", old.summary.State)
	require.Equal(t, src.origin, old.origin)
	delete(stores.ids, a)
	_, _, _, err = drafts.context(ctx, f.item.ID, a, true)
	require.ErrorIs(t, err, preparation.ErrForbidden)
}
