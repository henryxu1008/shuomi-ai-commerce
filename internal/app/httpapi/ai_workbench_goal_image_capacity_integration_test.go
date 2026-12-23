package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

// Only the input photographs and their source port are synthetic. Inventory
// changes go through the normal Asset service + database, not fixture SQL.
type capacityPhotoSource struct{ asset.SourceSelection }

func (p capacityPhotoSource) ReadSourceSelection(context.Context, asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	return p.SourceSelection, nil
}

func (f *titleToShopifyFixture) checkGoalImageCapacity(t *testing.T, server *httptest.Server, path, item string, original collection.Source, read func() goalEditView, w *goalEditWorkflow, allowedURL map[string]bool, finish func()) {
	t.Helper()
	const full = 40
	ctx := f.ctx
	assetRepo, err := assetstore.NewRepository(f.ownerDB)
	require.NoError(t, err)
	source := capacityPhotoSource{asset.SourceSelection{TenantID: "B", ActorID: "admin", MemberID: "member-B-admin", ItemID: item, ProductKey: original.ProductKey, OriginalPublicationID: original.PublicationID, OriginalSnapshotVersion: original.Version, EffectiveCatalogVersion: original.Version, TargetPlatform: "product", OwnProduct: true}}
	sel := asset.SourceSelectionRequest{ItemID: item, OriginalPublicationID: original.PublicationID, OriginalSnapshotVersion: original.Version, EffectiveCatalogVersion: original.Version, TargetPlatform: "product"}
	scope := asset.InventoryScope{TenantID: "B", ProductKey: original.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: original.Version}
	choices := make([]asset.SourceImageChoice, full)
	for i := range choices {
		id := fmt.Sprintf("capacity-gallery-%d", i+1)
		url := "https://photos.example.test/" + id + ".png"
		allowedURL[url] = true
		source.Images = append(source.Images, asset.SourceImage{ID: id, URL: url, ReferenceHash: asset.ReferenceHash(id, url), Width: 1024, Height: 1024})
		choices[i] = asset.SourceImageChoice{ID: id, Role: asset.RoleGallery}
	}
	approval, err := asset.NewSourceApprovalService(source, assetRepo, assetRepo.(asset.ApprovalCommitReader))
	require.NoError(t, err)
	// Each call models a separate, explicit human selection in Product Images.
	selectPhotos := func(number int) asset.ApprovedAssetInventory {
		t.Helper()
		_, e := approval.Approve(ctx, asset.SourceApprovalCommand{ActionID: uuid.NewString(), Selection: sel, Images: choices[:number]})
		require.NoError(t, e)
		current, e := assetRepo.GetApprovedInventory(ctx, scope)
		require.NoError(t, e)
		require.Len(t, current.Assets, number)
		for _, im := range current.Assets {
			require.Equal(t, asset.RoleGallery, im.Role)
		}
		return current
	}
	post := func(stage, key string, body any, status int) goalEditView {
		t.Helper()
		raw := titleListingHTTP(t, server, "POST", path+stage, key, body, status)
		if status != 200 {
			return goalEditView{}
		}
		var view goalEditView
		require.NoError(t, json.Unmarshal(raw, &view))
		return view
	}
	count := func(table string) int64 {
		t.Helper()
		var n int64
		require.NoError(t, f.ownerDB.Table(table).Count(&n).Error)
		return n
	}
	fences := func() []int64 {
		t.Helper()
		return []int64{count("ai_workbench.message_listing_goal_image_actions"), count("listing_preparation_sources"), count("image_agent_v2_runs"), int64(w.submissions.Load())}
	}
	choose := read()
	require.Equal(t, "choose", choose.State)
	require.NotEmpty(t, choose.Originals)
	require.NotEmpty(t, choose.Options)
	prep := map[string]any{"itemVersion": choose.ItemVersion, "originalId": choose.Originals[0].ID, "optionId": choose.Options[0].ID}
	baseline := fences()
	ledger := snapshotOwnedChannelPointLedger(t, f.ownerDB)
	expectFull := func() {
		t.Helper()
		state := read()
		require.Equal(t, "blocked", state.State)
		require.Contains(t, state.Reason, "40")
		require.Empty(t, state.Options)
		require.Nil(t, state.Quote)
	}
	selectPhotos(full)
	expectFull()
	post("prepare", uuid.NewString(), prep, 409)
	require.Equal(t, baseline, fences(), "full inventory must not freeze an action, transfer, create a run or dispatch")
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	selectPhotos(full - 1)
	require.Equal(t, "choose", read().State)
	quote := post("prepare", uuid.NewString(), prep, 200)
	require.Equal(t, "quote", quote.State)
	require.NotNil(t, quote.Quote)
	q := quote.Quote
	confirm := map[string]any{"itemVersion": choose.ItemVersion, "runId": q.RunID, "planRevision": q.PlanRevision, "planDigest": q.PlanDigest, "quoteDigest": q.QuoteDigest}
	selectPhotos(full) // Another user operation filled the last position after the quotation.
	beforeConfirm := fences()
	expectFull()
	post("confirm", uuid.NewString(), confirm, 409)
	require.Equal(t, beforeConfirm, fences(), "stale quote must not be claimed or dispatched")
	require.Zero(t, w.submissions.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.ownerDB), "no reservation, debit or settlement")
	prior := selectPhotos(full - 1)
	readback := read()
	require.Equal(t, "quote", readback.State)
	require.Equal(t, q, readback.Quote)
	require.Equal(t, "processing", post("confirm", uuid.NewString(), confirm, 200).State)
	require.EqualValues(t, 1, w.submissions.Load())
	finish()
	review := read()
	require.Equal(t, "review", review.State, review.Reason)
	body := map[string]any{}
	for k, v := range review.Review {
		if k != "url" {
			body[k] = v
		}
	}
	key, ok := body["actionId"].(string)
	require.True(t, ok)
	require.Equal(t, "approved", post("approve", key, body, 200).State)
	inv, e := assetRepo.GetApprovedInventory(ctx, scope)
	require.NoError(t, e)
	require.Len(t, inv.Assets, full)
	gallery := map[string]asset.ApprovedAsset{}
	mains := 0
	for _, im := range inv.Assets {
		if im.Role == asset.RoleMain {
			mains++
			require.Equal(t, q.RunID, im.RunID)
			require.NotNil(t, im.GenerationEvidence)
			continue
		}
		require.Equal(t, asset.RoleGallery, im.Role)
		gallery[im.SourceAssetID] = im
	}
	require.Equal(t, 1, mains)
	require.Len(t, gallery, full-1)
	for _, previous := range prior.Assets {
		retained, ok := gallery[previous.SourceAssetID]
		require.True(t, ok)
		require.Equal(t, previous.URL, retained.URL)
		require.Equal(t, previous.SourceApproval, retained.SourceApproval)
	}
	require.Equal(t, "approved", read().State)
}
