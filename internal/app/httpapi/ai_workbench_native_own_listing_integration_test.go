//go:build integration

package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Continue the actual native retained Chat preparation and saved Collection
// item through the existing isolated Shopify owner fixture. No real provider.
func (f *titleToShopifyFixture) checkNativeOwnListing(t *testing.T, s *httptest.Server, runtime *gorm.DB, base, user, assistant, itemID string, product collection.OwnProduct) {
	t.Helper()
	call := func(method, path, key string, input any, code int) []byte {
		return titleListingHTTP(t, s, method, path, key, input, code)
	}
	selection := base + "/listing/goals/" + user + "/selection"
	message := base + "/listing/messages/" + user
	choose := map[string]string{"itemId": itemID, "storeId": f.shop.binding.StoreID}
	var original struct {
		Messages []struct {
			ID           string
			CommerceGoal *struct {
				DraftSourceMessageID string
				OwnPreparation       *ownIntakeView
			}
			ListingSavedOwn                                *struct{ ItemID, Title string }
			ListingManualAllowed, ListingResearchSuggested bool
		}
	}
	require.NoError(t, json.Unmarshal(call("GET", base+"?limit=50", "", nil, 200), &original))
	var owner, card bool
	for _, m := range original.Messages {
		if m.ID == user {
			owner = m.ListingSavedOwn != nil && m.ListingSavedOwn.ItemID == itemID && !m.ListingManualAllowed && !m.ListingResearchSuggested
		}
		if m.ID == assistant {
			card = m.CommerceGoal != nil && m.CommerceGoal.DraftSourceMessageID == user && m.CommerceGoal.OwnPreparation != nil && m.CommerceGoal.OwnPreparation.ItemID == itemID
		}
	}
	require.True(t, owner, "the original USER owns the fixed saved item")
	require.True(t, card, "the native saved card links the exact original USER")
	require.False(t, readSyntheticGoal(t, s, selection).Selected)
	// A valid but *different* owned item is not this saved product.
	other, err := f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Unrelated owned product", Images: []string{}}})
	require.NoError(t, err)
	require.NotEqual(t, itemID, other.ItemID)
	call("POST", selection, uuid.NewString(), map[string]string{"itemId": other.ItemID, "storeId": f.shop.binding.StoreID}, 404)
	call("POST", base+"/listing/goals/"+assistant+"/selection", uuid.NewString(), choose, 404)
	call("POST", message, uuid.NewString(), choose, 409)
	f.shop.readDenied.Store(true)
	call("POST", selection, uuid.NewString(), choose, 404)
	f.shop.readDenied.Store(false)
	var locked atomic.Bool
	require.NoError(t, runtime.Callback().Query().After("gorm:query").Register("fixture:revoke-native-store", func(db *gorm.DB) {
		if _, locking := db.Statement.Clauses["FOR"]; locking && strings.Contains(db.Statement.SQL.String(), "conversations") && locked.CompareAndSwap(false, true) {
			f.shop.readDenied.Store(true)
		}
	}))
	choice, err := json.Marshal(choose)
	require.NoError(t, err)
	code, _, err := acquisitionHTTPRequest(s, "POST", selection, "admin", "B", uuid.NewString(), string(choice))
	require.NoError(t, runtime.Callback().Query().Remove("fixture:revoke-native-store"))
	f.shop.readDenied.Store(false)
	require.NoError(t, err)
	require.True(t, locked.Load())
	require.Equal(t, 404, code)
	require.False(t, readSyntheticGoal(t, s, selection).Selected)
	key := uuid.NewString()
	selected := call("POST", selection, key, choose, 200)
	require.JSONEq(t, string(selected), string(call("POST", selection, key, choose, 200)))
	foreign, _, e := acquisitionHTTPRequest(s, "GET", selection, "admin", "A", "", "")
	require.NoError(t, e)
	require.Contains(t, []int{403, 404}, foreign)
	call("POST", selection, uuid.NewString(), choose, 409)
	v1 := readSyntheticGoal(t, s, selection)
	require.EqualValues(t, 1, v1.ItemVersion)
	require.False(t, v1.MainImageApproved)
	f.goal = &syntheticListingGoal{id: user, selection: selection}
	f.goal.notReadyForImages(t, s, base, itemID, f.shop.binding.StoreID, 1)
	// Use the ordinary own-product editor's exact CAS to attach user-selected
	// image evidence and preserve both existing explicit SKU rows. No new item.
	old, err := f.collections.ReadItem(f.ctx, itemID)
	require.NoError(t, err)
	product.Images = []string{"https://images.example.org/native-owned-tray.png"}
	revise := collection.Mutation{Action: "revise_product", ItemID: itemID, ExpectedRevision: old.Item.Revision, ExpectedSourceVersion: old.Item.Source.Version, ExpectedPublicationID: old.Item.Source.PublicationID, Product: &product}
	updated, err := f.collections.Mutate(f.ctx, uuid.NewString(), revise)
	require.NoError(t, err)
	require.Equal(t, itemID, updated.ItemID)
	current, err := f.collections.ReadItem(f.ctx, itemID)
	require.NoError(t, err)
	require.Equal(t, old.Item.Source.ProductKey, current.Item.Source.ProductKey)
	require.Greater(t, current.Item.Source.Version, old.Item.Source.Version)
	require.Len(t, current.Product.Variants, 2)
	root, err := f.collections.ReadOwnVersion(f.ctx, itemID, 1)
	require.NoError(t, err, "real Collection owner must prove the original v1 after revision")
	require.Equal(t, old.Item.Source.PublicationID, root.Version.PublicationID)
	require.Equal(t, current.Item.Source, root.Item.Source)
	v := readSyntheticGoal(t, s, selection)
	require.Equal(t, current.Item.Source.Version, v.ItemVersion)
	require.False(t, v.MainImageApproved)
	call("POST", message, uuid.NewString(), bindMessageListingInput{ItemID: itemID, StoreID: f.shop.binding.StoreID, GoalItemVersion: &v1.ItemVersion}, 409)
	batch, err := f.collections.ReadBatch(f.ctx, current.Item.BatchID)
	require.NoError(t, err)
	in := preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{itemID}}
	transferKey := uuid.NewString()
	prepared := prepareGoalImages(t, s, transferKey, in)
	src, err := f.listing.Source(f.ctx, prepared.SourceID)
	require.NoError(t, err)
	require.Equal(t, itemID, src.Source.CollectionItemID)
	require.Len(t, src.Images, 1)
	require.Equal(t, product.Images[0], src.Images[0].URL)
	call("POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"selection": map[string]any{"itemId": prepared.SourceID, "originalPublicationId": current.Item.Source.PublicationID, "originalSnapshotVersion": "2", "effectiveCatalogVersion": "2", "targetPlatform": "product"},
		"images":    []asset.SourceImageChoice{{ID: src.Images[0].ID, Role: asset.RoleMain}},
	}, 200)
	inv, err := f.listing.Assets.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: current.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: v.ItemVersion})
	require.NoError(t, err)
	require.Len(t, inv.Assets, 1)
	bind := bindMessageListingInput{ItemID: itemID, StoreID: f.shop.binding.StoreID, GoalItemVersion: &v.ItemVersion}
	bindKey := uuid.NewString()
	bound := call("POST", message, bindKey, bind, 200)
	require.JSONEq(t, string(bound), string(call("POST", message, bindKey, bind, 200)))
	call("POST", message, uuid.NewString(), bind, 409)
	var transferred messageListingView
	require.NoError(t, json.Unmarshal(call("POST", message+"/transfer", transferKey, in, 200), &transferred))
	require.Equal(t, prepared.SourceID, transferred.SourceID)
	// Human explicitly enters target-store USD prices, not unconverted source
	// prices and not inferred Cartesian variants. Normal draft approval remains.
	target := record.TargetInput{SourceID: transferred.SourceID, StoreID: f.shop.binding.StoreID, EffectiveVersion: v.ItemVersion, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: []string{inv.Assets[0].ID}}}
	sent := f.confirmSyntheticGoalDraft(t, s, message, transferred, target)
	require.Equal(t, product.Title, sent.Title)
	require.Equal(t, "DRAFT", sent.Status)
	require.Len(t, sent.Variants, 2)
	require.Equal(t, "BM", sent.Variants[0].SKU)
	require.Equal(t, "WM", sent.Variants[1].SKU)
	require.Equal(t, "12.50", sent.Variants[0].Price)
	require.Equal(t, "13.50", sent.Variants[1].Price)
	require.Len(t, sent.Files, 1)
	require.Equal(t, product.Images[0], sent.Files[0].OriginalSource)
	require.Zero(t, f.shop.publishes+f.shop.activates)
	var rows int64
	require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_bindings").Where("message_id=?", user).Count(&rows).Error)
	require.EqualValues(t, 1, rows)
	_, err = f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: itemID, ExpectedRevision: current.Item.Revision})
	require.NoError(t, err)
	call("GET", selection, "", nil, 404)
	call("POST", message+"/draft", uuid.NewString(), map[string]any{}, 404)
	writes, lookups, _ := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
}
