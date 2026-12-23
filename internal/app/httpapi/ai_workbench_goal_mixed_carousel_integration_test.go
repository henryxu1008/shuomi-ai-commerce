package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

// Seed the existing business-owner approval, not generated-looking rows:
// prepare and execute a real non-main slot against the synthetic transport,
// publish its approval through the workflow, and only then adopt an original.
func (f *titleToShopifyFixture) checkMixedCarousel(t *testing.T, s *httptest.Server, chat, item string, img *fullImageApplication, w *goalEditWorkflow, repo imageagent.Repository, objs *chain1ObjectStore, original []byte) {
	t.Helper()
	owner := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	ctx := authidentity.WithAuthenticatedIdentity(f.ctx, authidentity.AuthenticatedIdentity{TenantID: "B", UserID: "admin", EffectiveOrganizationID: "B", EffectiveMemberID: "member-B-admin"})
	detail, e := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, e)
	batch, e := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, e)
	runSource := prepareGoalImages(t, s, uuid.NewString(), preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}})
	goalImages := workbenchChatBase + "/" + chat + "/listing/goals/" + f.goal.id + "/image/"
	readOriginals := func() directPhotos { return directPhotoView(t, s, goalImages) }
	initial := readOriginals()
	require.Equal(t, "originals", initial.State)
	require.GreaterOrEqual(t, len(initial.Originals), 2)
	root := goalImageRoot{scope: aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, owner: owner}
	root.goal.ItemID = item
	opts, e := root.options(ctx, img)
	require.NoError(t, e)
	require.Len(t, opts, 1)
	opt := opts[0]
	prepared, e := img.service.PrepareImageSet(ctx, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceListing, ContextID: runSource.SourceID, RequestID: uuid.NewString(), EffectiveCatalogVersion: 1, Template: &opt.Template, ExpectedModeRevision: opt.ModeRevision, Route: &opt.Route, Target: imageagent.ImageTargetSelection{Platform: "product"}, Text: &imageagent.ImageTextSelection{Mode: "none"}, SelectedTaskIDs: []string{"overview"}, PerSlot: &imageagent.ImageSetSlotReferences{Selections: []imageagent.ImageSetSlotOriginal{{TaskID: "overview", OriginalID: initial.Originals[0].ID}}}})
	require.NoError(t, e, "prepare secondary slot")
	p := prepared.Projection
	_, e = img.service.ConfirmImagePlan(ctx, imageagent.ConfirmImagePlanInput{RunID: p.Run.ID, ActionID: uuid.NewString(), ExpectedRevision: p.Plan.Revision, PlanDigest: prepared.PlanDigest, QuoteDigest: prepared.QuoteDigest})
	require.NoError(t, e)
	require.Len(t, w.start.Plan.Slots, 1)
	require.NotEqual(t, imageagent.SlotRoleMain, w.start.Plan.Slots[0].Role)
	generated := finishGoalEditWorker(t, ctx, w, repo, f.ownerDB, objs, original, img.selections)
	p, e = repo.GetProjection(ctx, imageagent.ScopeForRun(w.start.Run))
	require.NoError(t, e)
	require.Len(t, p.Slots, 1)
	sl := p.Slots[0]
	require.Len(t, sl.Candidates, 1)
	candidate := sl.Candidates[0]
	require.Equal(t, goalImageHash(generated), candidate.DurableAsset.SHA256)
	invScope := asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}
	before, e := img.inventories.ReadImageSetInventory(ctx, invScope)
	require.NoError(t, e)
	require.Empty(t, before.Assets)
	action := uuid.NewString()
	choices := []asset.ImageSetChoice{
		{Kind: "generated", RunID: p.Run.ID, PlanRevision: p.Plan.Revision, ResultDigest: p.ResultDigest, SlotID: sl.Slot.ID, Attempt: sl.Attempt, AssetID: candidate.AssetID, Presentation: asset.ImagePresentation{Group: "carousel", Order: 1}},
		{Kind: "source", SourceID: initial.Originals[1].ID, Presentation: asset.ImagePresentation{Group: "carousel", Order: 2}},
	}
	command, e := fullImageSelection(p, fullImageSelectionBody{ActionID: action, PlanRevision: p.Plan.Revision, ResultDigest: p.ResultDigest, ExpectedHead: before.Head, Choices: choices})
	require.NoError(t, e)
	check, e := img.selections.Preview(ctx, command)
	require.NoError(t, e, "preview approved secondaries")
	command.SelectionDigest = check.Digest
	require.NoError(t, img.service.ApproveImageSet(ctx, p.Run.ID, p.Plan.Revision, p.ResultDigest, action, command))
	prior, e := img.inventories.ReadImageSetInventory(ctx, invScope)
	require.NoError(t, e)
	require.Len(t, prior.Assets, 2)
	require.NotNil(t, prior.Assets[0].GenerationEvidence)
	require.Equal(t, goalImageHash(generated), prior.Assets[0].GenerationEvidence.ArtifactHash)
	require.NotEmpty(t, prior.Assets[0].GenerationEvidence.SettlementProofDigest)
	require.Equal(t, p.Run.ID, prior.Assets[0].RunID)
	require.NotEqual(t, asset.RoleMain, prior.Assets[0].Role)
	require.NotNil(t, prior.Assets[1].SourceApproval)
	require.Equal(t, initial.Originals[1].ID, prior.Assets[1].SourceAssetID)
	originalBody := titleListingHTTP(t, s, "GET", goalImages+"originals", "", nil, 200)
	var choose directPhotos
	require.NoError(t, json.Unmarshal(originalBody, &choose))
	require.Equal(t, initial.Originals[0].ID, choose.Originals[0].ID)
	ledger := snapshotOwnedChannelPointLedger(t, f.ownerDB)
	key := uuid.NewString()
	titleListingHTTP(t, s, "POST", goalImages+"adopt-original", key, directSelection(choose), 200)
	require.Equal(t, "approved", readOriginals().State)
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	sourcePath := "/api/v1/workbench/collections/items/" + item + "/images/sources?effectiveCatalogVersion=1"
	rawSource := titleListingHTTP(t, s, "GET", sourcePath, "", nil, 200)
	var projected struct {
		SelectedGallery []struct {
			URL       string
			Generated bool
		}
	}
	require.NoError(t, json.Unmarshal(rawSource, &projected))
	require.Len(t, projected.SelectedGallery, 3, "sources=%s", rawSource)
	sourceURLs := []string{choose.Originals[0].URL, prior.Assets[0].URL, prior.Assets[1].URL}
	for i, entry := range projected.SelectedGallery {
		require.Equal(t, sourceURLs[i], entry.URL)
		require.Equal(t, i == 1, entry.Generated)
	}
	version := uint64(1)
	goalPath := workbenchChatBase + "/" + chat + "/listing/messages/" + f.goal.id
	var b messageListingView
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, GoalItemVersion: &version}
	bindRaw := titleListingHTTP(t, s, "POST", goalPath, uuid.NewString(), bind, 200)
	require.NoError(t, json.Unmarshal(bindRaw, &b))
	require.NotEmpty(t, b.SourceID)
	req := sourceMaterialSelectionWire{SourceSelectionRequest: asset.SourceSelectionRequest{ItemID: b.SourceID, OriginalPublicationID: detail.Item.Source.PublicationID, TargetPlatform: "product"}, OriginalSnapshotVersion: "1", EffectiveCatalogVersion: "1"}
	rawInv := titleListingHTTP(t, s, "POST", listinghttp.ListingBasePath+"/images/inventory", "", req, 200)
	var inventory struct{ Assets []asset.ApprovedAsset }
	require.NoError(t, json.Unmarshal(rawInv, &inventory))
	require.Len(t, inventory.Assets, 3)
	var ids []string
	for _, entry := range projected.SelectedGallery {
		found := ""
		for _, approved := range inventory.Assets {
			if approved.URL == entry.URL {
				require.Empty(t, found)
				found = approved.ID
			}
		}
		require.NotEmpty(t, found)
		ids = append(ids, found)
	}
	require.NotEqual(t, prior.Assets[0].ID, ids[1], "the old IDs must not be saved into the target")
	payload := record.TargetInput{SourceID: b.SourceID, StoreID: b.StoreID, EffectiveVersion: 1, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: ids}}
	sent := f.confirmSyntheticGoalDraft(t, s, goalPath, b, payload)
	require.Equal(t, "DRAFT", sent.Status)
	require.Len(t, sent.Files, 3)
	for i, file := range sent.Files {
		require.Equal(t, sourceURLs[i], file.OriginalSource)
	}
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	require.EqualValues(t, 1, w.submissions.Load())
	draft := titleListingHTTP(t, s, "GET", goalPath, "", nil, 200)
	var latest messageListingView
	require.NoError(t, json.Unmarshal(draft, &latest))
	base := listinghttp.ListingBasePath
	recordRaw := titleListingHTTP(t, s, "GET", base+"/records/"+latest.TargetID, "", nil, 200)
	var saved record.TargetRecord
	require.NoError(t, json.Unmarshal(recordRaw, &saved))
	require.NotNil(t, saved.Input.Shopify)
	require.Equal(t, ids, saved.Input.Shopify.ImageIDs)
	require.NotNil(t, saved.Shopify)
	require.Len(t, saved.Shopify.Images, 3)
	for i, img := range saved.Shopify.Images {
		require.Equal(t, sourceURLs[i], img.URL)
	}
	// The display receipt is not authorization for raw generated material or a crop/download.
	invAfter, err := img.inventories.ReadImageSetInventory(ctx, invScope)
	require.NoError(t, err)
	deliverySource := asset.SourceSelection{TenantID: "B", ActorID: "admin", MemberID: "member-B-admin", OwnProduct: true, TargetPlatform: "product", ProductKey: detail.Item.Source.ProductKey, ContextKind: asset.ImageDeliveryCollectionSource, ItemID: item, OriginalPublicationID: detail.Item.Source.PublicationID, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1}
	dl, err := imageapp.ReadApprovedDeliveryImages(ctx, img.approvals, deliverySource, invAfter.Head.ActionID)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	require.Empty(t, dl)
	// Re-reading the same product after access loss must not expose an approved image
	// or dispatch again. An authorized historical source is still readable, but
	// it must not claim the old selection is the current publication's gallery.
	code, foreign, err := acquisitionHTTPRequest(s, "GET", sourcePath, "admin2", "A", "", "")
	require.NoError(t, err)
	require.Contains(t, []int{403, 404}, code)
	for _, url := range sourceURLs {
		require.NotContains(t, string(foreign), url)
	}
	f.shop.readDenied.Store(true)
	denied := titleListingHTTP(t, s, "GET", goalImages+"originals", "", nil, 404)
	require.NotContains(t, string(denied), ids[0])
	f.shop.readDenied.Store(false)
	current, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	history, err := newOwnProductHistoryReader(f.ownerDB)
	require.NoError(t, err)
	f.collections.WithOwnHistory(history)
	revisionPhotos := []string{sourceURLs[0]}
	for i := 1; i <= 12; i++ {
		revisionPhotos = append(revisionPhotos, fmt.Sprintf("https://images.example.org/other-%02d.png", i))
	}
	_, err = f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "revise_product", ItemID: item, ExpectedRevision: current.Item.Revision, ExpectedSourceVersion: current.Item.Source.Version, ExpectedPublicationID: current.Item.Source.PublicationID, Product: &collection.OwnProduct{Title: "Revised fixture product", Images: revisionPhotos}})
	require.NoError(t, err)
	for _, v := range []string{"1", "2"} {
		raw := titleListingHTTP(t, s, "GET", "/api/v1/workbench/collections/items/"+item+"/images/sources?effectiveCatalogVersion="+v, "", nil, 200)
		var out map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &out))
		require.NotContains(t, out, "selectedGallery", "version %s: %s", v, raw)
	}
	f.checkCarouselBoundaryHeads(t, s, item)
	current, err = f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	_, err = f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: item, ExpectedRevision: current.Item.Revision})
	require.NoError(t, err)
	statusAfterArchive, afterArchive, err := acquisitionHTTPRequest(s, "GET", "/api/v1/workbench/collections/items/"+item+"/images/sources?effectiveCatalogVersion=2", "admin", "B", "", "")
	require.NoError(t, err)
	require.Contains(t, []int{403, 404}, statusAfterArchive, "archived source: %s", afterArchive)
	require.NotContains(t, string(afterArchive), "selectedGallery")
	writes, lookups, _ := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
}

// Exercise immutable legacy gallery heads using real source records of the
// revised product. These are original photos, not pseudo-generated assets.
// Each case performs a real guarded adoption and reads the collection endpoint.
func (f *titleToShopifyFixture) checkCarouselBoundaryHeads(t *testing.T, s *httptest.Server, item string) {
	t.Helper()
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	require.EqualValues(t, 2, detail.Item.Source.Version)
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	transferred := prepareGoalImages(t, s, uuid.NewString(), preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}})
	req := asset.SourceSelectionRequest{ItemID: transferred.SourceID, OriginalPublicationID: detail.Item.Source.PublicationID, TargetPlatform: "product", OriginalSnapshotVersion: 2, EffectiveCatalogVersion: 2}
	src, err := f.imageSources.ReadSourceSelection(f.ctx, req)
	require.NoError(t, err)
	require.Len(t, src.Images, 13)
	req.ContextKind = asset.ImageDeliverySupplySource
	scope := asset.InventoryScope{TenantID: src.TenantID, ProductKey: src.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 2}
	repo := f.listing.Assets.(asset.Repository)
	inventories := f.listing.Assets.(asset.ImageSetInventoryReader)
	for _, tc := range []struct {
		name     string
		n        int
		pos      asset.ImagePresentation
		complete bool
	}{
		{"color", 1, asset.ImagePresentation{Group: "carousel", Color: "blue", Order: 1}, false},
		{"variant", 1, asset.ImagePresentation{Group: "carousel", VariantID: "black-m", Order: 1}, false},
		{"detail", 1, asset.ImagePresentation{Group: "detail", Order: 1}, false},
		{"gap", 1, asset.ImagePresentation{Group: "carousel", Order: 2}, false},
		{"exactly twelve", 11, asset.ImagePresentation{Group: "carousel", Order: 1}, true},
		// The general product gallery is not subject to Shopify's 12-image limit.
		{"thirteen must not truncate", 12, asset.ImagePresentation{Group: "carousel", Order: 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pre := asset.ApprovalCommit{TenantID: src.TenantID, ProductKey: src.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 2, ActionID: uuid.NewString()}
			for i, photo := range src.Images[1 : tc.n+1] {
				position := tc.pos
				position.Order += i
				pre.Assets = append(pre.Assets, asset.ApprovedAsset{ID: uuid.NewString(), URL: photo.URL, Width: photo.Width, Height: photo.Height, Role: asset.RoleGallery, SourceAssetID: photo.ID, Presentation: &position, SourceApproval: &asset.SourceApprovalProvenance{OriginalPublicationID: req.OriginalPublicationID, OriginalSnapshotVersion: 2, ActorID: src.ActorID, MemberID: src.MemberID, ReferenceHash: photo.ReferenceHash}})
			}
			_, err := repo.CommitApproval(f.ctx, pre)
			require.NoError(t, err)
			prev, err := inventories.ReadImageSetInventory(f.ctx, scope)
			require.NoError(t, err)
			require.Equal(t, pre.ActionID, prev.Head.ActionID)
			receipt, err := f.listing.Approvals.AdoptMissingMain(f.ctx, asset.AdoptMissingMainCommand{ActionID: uuid.NewString(), OriginalID: src.Images[0].ID, Selection: req, ExpectedHead: prev.Head})
			require.NoError(t, err)
			require.Len(t, receipt.AssetIDs, tc.n+1)
			raw := titleListingHTTP(t, s, "GET", "/api/v1/workbench/collections/items/"+item+"/images/sources?effectiveCatalogVersion=2", "", nil, 200)
			var out map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &out))
			if !tc.complete {
				require.NotContains(t, out, "selectedGallery")
				return
			}
			var ordered []struct {
				URL       string
				Generated bool
			}
			require.NoError(t, json.Unmarshal(out["selectedGallery"], &ordered))
			require.Len(t, ordered, tc.n+1)
			for i, row := range ordered {
				require.Equal(t, src.Images[i].URL, row.URL)
				require.False(t, row.Generated)
			}
		})
	}
}
