package listingapp

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

const reuseReviewSKU = "own-spec-42"
const reuseReviewRuleVersion = "isolated-spec-5"
const reuseReviewSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","required":["MPItem"],"properties":{"MPItem":{"type":"array","items":{"type":"object","required":["Orderable","Visible"],"properties":{"Orderable":{"required":["price","ShippingWeight","condition","offerQuantity"],"properties":{"price":{"type":"number","minimum":1},"ShippingWeight":{"type":"number","minimum":0.1},"condition":{"type":"string","enum":["New"]},"offerQuantity":{"title":"Initial quantity","type":"integer","minimum":1}}},"Visible":{"required":["Storage"],"properties":{"Storage":{"required":["productName","shortDescription","mainImageUrl","material"],"properties":{"material":{"title":"Material","type":"string","enum":["Oak","Birch"]}}}}}}}}}}`

type draftRuleStore struct {
	*walmartDraftStore
	spec string
}

func (s *draftRuleStore) FullSpecVersion() string { return s.spec }

type retainedRuleFixture struct {
	scope collection.Scope
	rows  []record.TargetRecord
}

func (r *retainedRuleFixture) ListWalmartRuleRecordIDs(_ context.Context, scope collection.Scope, q recordstore.WalmartRuleHistoryQuery) ([]string, error) {
	if r.scope != scope {
		return nil, preparation.ErrForbidden
	}
	var ids []string
	seen := map[string]bool{}
	for i := len(r.rows) - 1; i >= 0; i-- {
		row := r.rows[i]
		s := row.WalmartRuleSnapshot.Selection
		if !seen[s.ProductType] && row.Input.StoreID == q.StoreID && s.Version == q.Version &&
			(q.ProductType == "" || q.ProductType == s.ProductType) && !row.CreatedAt.Before(q.NotBefore) {
			ids = append(ids, row.ID)
			seen[s.ProductType] = true
		}
	}
	return ids, nil
}
func (r *retainedRuleFixture) ReadTargetRecord(_ context.Context, scope collection.Scope, id string) (record.TargetRecord, error) {
	if r.scope == scope {
		for _, row := range r.rows {
			if row.ID == id {
				return row, nil
			}
		}
	}
	return record.TargetRecord{}, preparation.ErrNotFound
}

type reuseReviewInventory struct {
	active    bool
	inventory asset.ApprovedAssetInventory
}

func (i *reuseReviewInventory) GetApprovedInventory(_ context.Context, scope asset.InventoryScope) (asset.ApprovedAssetInventory, error) {
	if !i.active || i.inventory.Scope != scope {
		return asset.ApprovedAssetInventory{}, asset.ErrApprovedAssetsNotReady
	}
	return i.inventory, nil
}

func reuseRuleRecord(t *testing.T, f *reuseFixture, merchant storecenter.ProductMerchantBinding, version string, now time.Time) record.TargetRecord {
	t.Helper()
	s := f.records.saved.Source
	selection := walmart.RuleSelection{FeedType: walmart.FullFeed, Version: version, ProductType: "Storage"}
	rules := walmart.RuleSnapshot{Selection: selection, Header: walmart.FeedHeader{BusinessUnit: "WALMART_US", Locale: "en", Version: version}, Schema: []byte(reuseReviewSchema), ObservedAt: now}
	in := walmart.DraftInput{Selection: selection, SKUs: []walmart.SKUInput{{SourceSKUKey: reuseReviewSKU, Identifier: walmart.Identifier{Type: "GTIN", ID: "00012345678905"}, Condition: "New", Price: json.Number("21.42"), ShippingWeight: json.Number("0.7"),
		Attributes: map[string]any{"offerQuantity": float64(8)}, Visible: map[string]any{"productName": "Separate rule evidence item", "shortDescription": "This is not the reused Shopify listing.", "mainImageUrl": "https://fixture.invalid/retained.png", "material": "Birch"}}}}
	wire, e := walmart.BuildDraft(in, rules, walmart.SKUNamespace(merchant.SupplierIdentityHash, merchant.Walmart.GrantID), s.Source.ProductKey, []string{reuseReviewSKU})
	require.NoError(t, e)
	inp := record.TargetInput{SourceID: s.ID, StoreID: merchant.StoreID, EffectiveVersion: f.versions[2].Version, Walmart: &in}
	row := record.TargetRecord{ID: uuid.NewString(), TargetID: record.RecordIdentity(f.scope, inp), Source: s, Revision: 1, EffectiveVersion: inp.EffectiveVersion,
		ProductHash: collection.Digest(f.versions[2].Snapshot), InventoryHash: collection.Digest("test-approved-images"), RulesHash: rules.Hash(),
		Merchant: merchant, Input: inp, Walmart: &wire, WalmartRuleSnapshot: &rules, CreatedAt: now}
	require.True(t, record.PublicationReady(row))
	return row
}

func TestWalmartReuseLocalReviewBindsWholeNewVersionAndCurrentAuthorities(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixtureWithSKU(t, "en-US", reuseReviewSKU)
	f.item.BatchID = uuid.NewString()
	original := &reuseReadOnlyStore{shopifyDraftFixture: f.store, allowed: true}
	f.service.Upload.dependencies.ShopifyStores = original
	store, other := uuid.NewString(), uuid.NewString()
	token := collection.Digest(store)
	stores := &draftRuleStore{walmartDraftStore: &walmartDraftStore{scope: f.scope, ids: map[string]string{store: token, other: collection.Digest(other)}}, spec: reuseReviewRuleVersion}
	merchant, e := stores.ReadWalmartDraftBinding(ctx, f.scope, store)
	require.NoError(t, e)
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := reuseRuleRecord(t, f, merchant, stores.spec, now.Add(-time.Minute))
	retained := &retainedRuleFixture{scope: f.scope, rows: []record.TargetRecord{row}}
	inventory := &reuseReviewInventory{active: true, inventory: asset.ApprovedAssetInventory{Scope: asset.InventoryScope{TenantID: f.scope.OrganizationID,
		ProductKey: f.item.Source.ProductKey, TargetPlatform: copydraft.Platform, SourceSnapshotVersion: 2}, Assets: []asset.ApprovedAsset{
		{ID: "walmart-approved", Role: asset.RoleMain, URL: "https://fixture.invalid/approved.png", Width: 640, Height: 640},
		{ID: "gallery-only", Role: asset.RoleGallery, URL: "https://fixture.invalid/gallery.png", Width: 640, Height: 640},
	}}}
	mem := &reuseDraftMemory{}
	drafts := &WalmartSavedDrafts{Reuse: f.service, Stores: stores, Drafts: mem}
	review := &WalmartCopyReview{Drafts: drafts, Rules: RetainedWalmartRules{Store: stores, Records: retained}, Assets: inventory, now: func() time.Time { return now }}
	drafts.Review = review
	originBefore := collection.Digest(f.records.saved)
	preview, e := f.service.Preview(ctx, f.item.ID, f.ref.ReceiptID)
	require.NoError(t, e)
	start, e := drafts.Read(ctx, f.item.ID, store, "")
	require.NoError(t, e)
	copy := copydraft.SaveInput{ReceiptID: preview.Source.ReceiptID, OriginProof: preview.OriginProof, TargetProof: start.TargetProof,
		Content: copydraft.Text{Title: "English case", Description: "English detail."}}
	saved, e := drafts.Save(ctx, f.item.ID, store, uuid.NewString(), copy)
	require.NoError(t, e)
	opts, e := review.Options(ctx, f.item.ID, store)
	require.NoError(t, e)
	require.Equal(t, "ready", opts.State)
	require.Equal(t, reuseReviewSKU, opts.SourceSKU)
	require.Len(t, opts.Rules, 1)
	require.Equal(t, []WalmartReviewImage{{"walmart-approved", 640, 640}}, opts.Images)
	fields, e := review.Requirements(ctx, f.item.ID, store, row.ID)
	require.NoError(t, e)
	require.Len(t, fields.Fields, 2)
	require.Equal(t, "Initial quantity", fields.Fields[0].Label)
	require.Equal(t, []string{"New"}, fields.ConditionChoices)
	blank := copydraft.ReviewInput{DraftID: saved.Draft.ID, ExpectedRevision: 1, RuleRecordID: row.ID, SourceSKU: reuseReviewSKU,
		Identifier: walmart.Identifier{Type: "GTIN", ID: "00012345678905"}, Condition: "New", Price: "27.50", ShippingWeight: "1.6", MainImageID: "walmart-approved", EnglishConfirmed: true,
		Values: map[string]string{"visible.material": "Oak"}}
	_, e = review.Prepare(ctx, f.item.ID, store, blank)
	require.ErrorIs(t, e, ErrLocalWalmartValidation)
	require.Len(t, mem.records, 1)
	in := blank
	in.Values = map[string]string{"visible.material": "Oak", "orderable.offerQuantity": "3"}
	wrongSKU := in
	wrongSKU.SourceSKU = "Shopify never supplies this"
	_, e = review.Prepare(ctx, f.item.ID, store, wrongSKU)
	require.ErrorIs(t, e, ErrLocalWalmartValidation)
	wrongImg := in
	wrongImg.MainImageID = "gallery-only"
	_, e = review.Prepare(ctx, f.item.ID, store, wrongImg)
	require.ErrorIs(t, e, preparation.ErrConflict)
	wrongRule := in
	wrongRule.RuleRecordID = uuid.NewString()
	_, e = review.Prepare(ctx, f.item.ID, store, wrongRule)
	require.ErrorIs(t, e, preparation.ErrNotFound)
	wrongPrice := in
	wrongPrice.Price = "0.1"
	_, e = review.Prepare(ctx, f.item.ID, store, wrongPrice)
	require.ErrorIs(t, e, ErrLocalWalmartValidation, "schema minimum must be validated, not just form shapes")
	ok, e := review.Prepare(ctx, f.item.ID, store, in)
	require.NoError(t, e)
	require.Len(t, mem.records, 1, "prepare never saves")
	claim := copydraft.ReviewConfirm{ReviewInput: in, Digest: ok.Digest}
	key := uuid.NewString()
	altered := claim
	altered.Price = "31"
	_, e = review.Confirm(ctx, f.item.ID, store, key, altered)
	require.ErrorIs(t, e, preparation.ErrConflict)
	mem.beforeCommit = func() { inventory.active = false }
	_, e = review.Confirm(ctx, f.item.ID, store, key, claim)
	require.ErrorIs(t, e, preparation.ErrConflict)
	inventory.active = true
	mem.beforeCommit = func() { original.allowed = false }
	_, e = review.Confirm(ctx, f.item.ID, store, key, claim)
	require.ErrorIs(t, e, preparation.ErrForbidden)
	original.allowed = true
	mem.beforeCommit = nil
	require.Len(t, mem.records, 1)
	confirmed, e := review.Confirm(ctx, f.item.ID, store, key, claim)
	require.NoError(t, e)
	require.EqualValues(t, 2, confirmed.Draft.Revision)
	require.Equal(t, "confirmed", confirmed.Draft.LocalReview.State)
	require.Equal(t, copy.Content, confirmed.Draft.Content)
	require.Equal(t, in, confirmed.Draft.LocalReview.Input)
	replay, e := review.Confirm(ctx, f.item.ID, store, key, claim)
	require.NoError(t, e)
	require.Equal(t, confirmed, replay)
	_, e = review.Confirm(ctx, f.item.ID, other, key, claim)
	require.ErrorIs(t, e, preparation.ErrConflict)
	_, e = review.Confirm(ctx, f.item.ID, store, key, altered)
	require.ErrorIs(t, e, preparation.ErrConflict)
	latest, e := drafts.Read(ctx, f.item.ID, store, "")
	require.NoError(t, e)
	require.Equal(t, confirmed.Draft, latest.Draft)
	original.allowed = false
	_, e = drafts.Read(ctx, f.item.ID, store, key)
	require.ErrorIs(t, e, preparation.ErrForbidden)
	_, e = review.Confirm(ctx, f.item.ID, store, key, claim)
	require.ErrorIs(t, e, preparation.ErrForbidden)
	original.allowed = true
	retained.rows = append(retained.rows, reuseRuleRecord(t, f, merchant, stores.spec, now))
	stale, e := drafts.Read(ctx, f.item.ID, store, "")
	require.NoError(t, e)
	require.Equal(t, "needs_recheck", stale.Draft.LocalReview.State)
	_, e = review.Requirements(ctx, f.item.ID, store, row.ID)
	require.ErrorIs(t, e, preparation.ErrConflict)
	now = now.Add(copydraft.RuleUseWindow)
	opts, e = review.Options(ctx, f.item.ID, store)
	require.NoError(t, e)
	require.Equal(t, "rules_unavailable", opts.State)
	copy.ExpectedRevision = 2
	copy.Content.Title = "Changed after approval"
	changed, e := drafts.Save(ctx, f.item.ID, store, uuid.NewString(), copy)
	require.NoError(t, e)
	require.Nil(t, changed.Draft.LocalReview)
	require.Len(t, mem.records, 3)
	require.Equal(t, originBefore, collection.Digest(f.records.saved))
	require.Equal(t, 1, f.store.writes)
}
