package httpapi

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
)

func (f *titleToShopifyFixture) checkDescriptionListing(t *testing.T, server *httptest.Server, conversation, proposal, task, item, reviewID string, accepted review.View) {
	t.Helper()
	chat := workbenchChatBase + "/" + conversation
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		return titleListingHTTP(t, server, method, path, key, body, status)
	}
	// All task and Review identities originate from the ordinary Chat fixture;
	// no synthetic review, proposal, or apply row is inserted here.
	var source string
	var sequence int64
	require.NoError(t, f.ownerDB.Raw("SELECT source_user_message_id::text FROM ai_workbench.execution_proposals WHERE id=?", proposal).Scan(&source).Error)
	require.NoError(t, f.ownerDB.Raw("SELECT sequence FROM ai_workbench.messages WHERE id=?", source).Scan(&sequence).Error)
	require.NotEmpty(t, source)
	path := chat + "/listing/messages/" + source
	checkProjection := func(query string, applied *review.View) {
		t.Helper()
		var page struct {
			Messages []struct {
				ID             string
				Author         aiworkbench.MessageAuthor
				ListingTitle   json.RawMessage
				ListingAdopted *struct {
					ItemID, TaskID, ProposalID, ReviewID, Field, PublicationID string
					ProductVersion                                             uint64 `json:"productVersion,string"`
				}
			}
		}
		raw := call("GET", chat+query, "", nil, 200)
		require.NoError(t, json.Unmarshal(raw, &page))
		found := false
		for _, message := range page.Messages {
			if message.ID != source {
				continue
			}
			found = true
			require.Equal(t, aiworkbench.AuthorUser, message.Author)
			require.Empty(t, message.ListingTitle)
			if applied == nil {
				require.Nil(t, message.ListingAdopted)
				continue
			}
			require.NotNil(t, message.ListingAdopted, string(raw))
			got := message.ListingAdopted
			require.Equal(t, item, got.ItemID)
			require.Equal(t, task, got.TaskID)
			require.Equal(t, proposal, got.ProposalID)
			require.Equal(t, reviewID, got.ReviewID)
			require.Equal(t, "description", got.Field)
			require.Equal(t, applied.Receipt.PublicationID, got.PublicationID)
			require.Equal(t, applied.Receipt.ProductVersion, got.ProductVersion)
		}
		require.True(t, found, "the exact original user message must be in this page")
	}
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, TaskID: task, ProposalID: proposal}
	checkProjection("", nil)
	// Even an accepted but not applied Review provides no bind grant.
	status, response, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), mustDescriptionBindJSON(t, bind))
	require.NoError(t, err)
	require.Contains(t, []int{404, 409}, status, string(response))
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	oldTitle := detail.Product.Title
	require.Empty(t, detail.Product.Description)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	require.Equal(t, detail.Item.Source.Version+1, applied.Receipt.ProductVersion)
	head, err := f.snapshots.GetCurrentSnapshot(f.ctx, catalog.SnapshotIdentity{TenantID: "B", ProductKey: detail.Item.Source.ProductKey})
	require.NoError(t, err)
	require.Equal(t, oldTitle, head.Snapshot.Title)
	require.Equal(t, accepted.Content.After[0].Value, head.Snapshot.Description)
	require.Equal(t, detail.Product.Images, head.Snapshot.Images)
	checkProjection("", &applied)
	// The original reply need not be on this page.
	checkProjection(fmt.Sprintf("?limit=1&before=%d", sequence+1), &applied)

	usage := f.firstDraftUsageBeforeListing(t)
	f.revocation.denied.Store(true)
	checkProjection("", nil)
	status, response, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), mustDescriptionBindJSON(t, bind))
	require.NoError(t, err)
	require.Contains(t, []int{404, 409}, status, string(response))
	f.revocation.denied.Store(false)
	wrong := bind
	wrong.TaskID = uuid.NewString()
	call("POST", path, uuid.NewString(), wrong, 404)
	key := uuid.NewString()
	boundRaw := call("POST", path, key, bind, 200)
	require.JSONEq(t, string(boundRaw), string(call("POST", path, key, bind, 200)))
	var bound messageListingView
	require.NoError(t, json.Unmarshal(boundRaw, &bound))
	require.Equal(t, applied.Receipt.ProductVersion, bound.SelectedProduct.BoundVersion)
	require.Equal(t, oldTitle, bound.SelectedProduct.Title)
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	var transferred messageListingView
	require.NoError(t, json.Unmarshal(call("POST", path+"/transfer", uuid.NewString(), preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}}, 200), &transferred))
	sourceView, err := f.listing.Source(f.ctx, transferred.SourceID)
	require.NoError(t, err)
	require.Len(t, sourceView.Images, 2)
	require.Equal(t, detail.Product.Images[0].URL, sourceView.Images[0].URL)
	require.Equal(t, detail.Product.Images[1].URL, sourceView.Images[1].URL)
	call("POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"selection": map[string]any{"itemId": transferred.SourceID, "originalPublicationId": detail.Item.Source.PublicationID, "originalSnapshotVersion": fmt.Sprint(detail.Item.Source.Version), "effectiveCatalogVersion": fmt.Sprint(applied.Receipt.ProductVersion), "applyReceiptId": reviewID, "targetPlatform": "product"},
		"images":    []asset.SourceImageChoice{{ID: sourceView.Images[0].ID, Role: asset.RoleMain}, {ID: sourceView.Images[1].ID, Role: asset.RoleGallery}},
	}, 200)
	inventory, err := f.listing.Assets.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: applied.Receipt.ProductVersion})
	require.NoError(t, err)
	require.Len(t, inventory.Assets, 2)
	ids := map[string]string{}
	for _, image := range inventory.Assets {
		ids[image.URL] = image.ID
	}
	require.NotEmpty(t, ids[detail.Product.Images[0].URL])
	require.NotEmpty(t, ids[detail.Product.Images[1].URL])
	target := record.TargetInput{SourceID: transferred.SourceID, StoreID: bind.StoreID, EffectiveVersion: applied.Receipt.ProductVersion, ApplyReceiptID: reviewID, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: []string{ids[detail.Product.Images[0].URL], ids[detail.Product.Images[1].URL]}}}
	missingPrice := target
	incomplete := *target.Shopify
	incomplete.Prices = []string{"12.50", ""}
	missingPrice.Shopify = &incomplete
	call("POST", path+"/target", uuid.NewString(), missingPrice, 400)
	var saved messageListingView
	require.NoError(t, json.Unmarshal(call("POST", path+"/target", uuid.NewString(), target, 200), &saved))
	require.NotEmpty(t, saved.TargetID)
	plan := preparation.UploadPlanInput{PreparationID: transferred.PreparationID, ExpectedRevision: 1, StoreID: bind.StoreID, SourceIDs: []string{transferred.SourceID}, Rule: "standard", PublicationMode: "platform_draft"}
	var prepared messageListingView
	require.NoError(t, json.Unmarshal(call("POST", path+"/plan", uuid.NewString(), plan, 200), &prepared))
	advance := preparation.UploadPlanContinueInput{ExpectedRevision: 1, SourceIDs: plan.SourceIDs}
	var preview preparation.UploadPlanPreview
	require.NoError(t, json.Unmarshal(call("POST", listinghttp.ListingBasePath+"/upload-plans/"+prepared.PlanID+"/preview", "", advance, 200), &preview))
	require.NotEmpty(t, preview.Hash)
	writes, _, _ := f.shop.firstDraft.provider.outcome()
	require.Zero(t, writes)
	advance.PreviewHash = preview.Hash
	draftKey := uuid.NewString()
	draft := messageListingDraftInput{PlanID: prepared.PlanID, UploadPlanContinueInput: advance}
	call("POST", path+"/draft", draftKey, draft, 200)
	call("POST", path+"/draft", draftKey, draft, 200)
	operation, err := f.listing.UploadPlans.ReadConfirmedContinuation(f.ctx, prepared.PlanID, draftKey, advance)
	require.NoError(t, err)
	require.Len(t, operation.OperationIDs, 1)
	execution := listingapp.OperationExecution{OrganizationID: "B", OperationID: operation.OperationIDs[0]}
	processed, err := f.worker.Process(f.ctx, execution, transferred.SourceID)
	require.NoError(t, err)
	require.Equal(t, preparation.ItemUnknown, processed.Status, processed.Note)
	var first, reopened messageListingView
	require.NoError(t, json.Unmarshal(call("GET", path, "", nil, 200), &first))
	require.NotNil(t, first.Draft)
	require.NotNil(t, first.Draft.Shopify)
	require.Equal(t, "DRAFT", first.Draft.Shopify.Status)
	require.Equal(t, processed.ResultReference, first.Draft.ShopifyAttemptID)
	call("POST", path+"/draft", draftKey, draft, 200)
	require.NoError(t, json.Unmarshal(call("GET", path, "", nil, 200), &reopened))
	require.Equal(t, first.Draft.ReceiptID, reopened.Draft.ReceiptID)
	require.Equal(t, first.Draft.Shopify.ID, reopened.Draft.Shopify.ID)
	writes, lookups, sent := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
	require.Equal(t, oldTitle, sent.Title)
	require.Len(t, sent.Variants, 2)
	require.Equal(t, "black-m", sent.Variants[0].SKU)
	require.Equal(t, "12.50", sent.Variants[0].Price)
	require.Equal(t, "white-m", sent.Variants[1].SKU)
	require.Equal(t, "13.50", sent.Variants[1].Price)
	for _, variant := range sent.Variants {
		require.False(t, variant.InventoryItem.Tracked)
		require.Empty(t, variant.InventoryQuantities, "unspecified inventory must not be synthesized")
	}
	require.Equal(t, "<p>600 mL stainless steel bottle &amp; manual flip lid.</p>", sent.DescriptionHTML)
	require.Equal(t, "<p>"+html.EscapeString(head.Snapshot.PlainDescription())+"</p>", sent.DescriptionHTML)
	require.Len(t, sent.Files, 2)
	require.Equal(t, detail.Product.Images[0].URL, sent.Files[0].OriginalSource)
	require.Equal(t, detail.Product.Images[1].URL, sent.Files[1].OriginalSource)
	require.Equal(t, usage, firstDraftUsage(t, f.ownerDB, "B"))
	require.Zero(t, f.shop.publishes+f.shop.activates)
}

func mustDescriptionBindJSON(t *testing.T, bind bindMessageListingInput) string {
	t.Helper()
	raw, err := json.Marshal(bind)
	require.NoError(t, err)
	return string(raw)
}
