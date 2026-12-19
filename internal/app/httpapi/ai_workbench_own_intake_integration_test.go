package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/stretchr/testify/require"
)

var fixtureLocation = shopify.InventoryLocation{ID: "gid://shopify/Location/72", Name: "Second site", City: "London"}

func proposalToDraftFixture(t *testing.T) bool {
	return strings.Contains(t.Name(), "/own-proposal/to-draft/")
}

func proposalToChannelFixture(t *testing.T) bool {
	return strings.Contains(t.Name(), "/own-proposal/to-draft/channel/")
}

func isChatOwnIntakeFixture(t *testing.T) bool {
	return strings.Contains(t.Name(), "/own-proposal/") || strings.HasPrefix(t.Name(), titleToShopifyTestName+"/own-intake/") || strings.HasPrefix(t.Name(), titleToShopifyTestName+"/own-intake-inventory/")
}

func checkOwnIntakeHTTP(t *testing.T, chat *aiWorkbenchApplication, server *httptest.Server, fixture *titleToShopifyFixture) {
	t.Helper()
	media := productsourcing.SourceMedia{Storage: &ownIntakeFixtureMedia{objects: map[string]s3.ImmutableObjectPut{}},
		Authorization: titleListingAuth{collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}}}
	chat.ownIntake = fixture.collections.WithMedia(media)
	fixture.listing.Approvals.WithUploadedOriginals(media.ReadUploadedOriginal, fixture.imageSources.RequireCurrentUploadedOriginal)
	fixture.listing.MatchesUploadedOriginal = media.MatchesPublishedReference
	upload := func(red uint8) collection.MediaImage {
		t.Helper()
		imageData := image.NewNRGBA(image.Rect(0, 0, 8, 8))
		imageData.Set(0, 0, color.NRGBA{R: red, A: 255})
		var buffer bytes.Buffer
		require.NoError(t, png.Encode(&buffer, imageData))
		hash := sha256.Sum256(buffer.Bytes())
		req, err := http.NewRequest(http.MethodPost, server.URL+collectionhttp.BasePath+"/media", &buffer)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("X-Requested-Organization-ID", "B")
		req.Header.Set("X-Expected-Member-ID", "member-B-admin")
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Content-SHA256", hex.EncodeToString(hash[:]))
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(raw))
		var result collection.MediaImage
		require.NoError(t, json.Unmarshal(raw, &result))
		require.Equal(t, hex.EncodeToString(hash[:]), result.Hash)
		return result
	}

	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	selection := aiworkbench.ScopeSelection{Kind: "general"}
	_, confirmation, err := chat.scopes.reader.Preview(fixture.ctx, scope, selection)
	require.NoError(t, err)
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		var payload []byte
		if body != nil {
			payload, err = json.Marshal(body)
			require.NoError(t, err)
		}
		request, err := http.NewRequest(method, server.URL+path, bytes.NewReader(payload))
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer admin")
		request.Header.Set("X-Requested-Organization-ID", "B")
		request.Header.Set("X-Expected-Member-ID", "member-B-admin")
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		if body != nil {
			request.Header.Set("Content-Type", "application/json")
		}
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.Equal(t, status, response.StatusCode, method+" "+path+": "+string(raw))
		return raw
	}
	var created struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(call(http.MethodPost, workbenchChatBase, uuid.NewString(),
		map[string]any{"scopeSelection": selection, "scopeConfirmation": confirmation}, http.StatusOK), &created))
	chatPath := workbenchChatBase + "/" + created.Conversation.ID
	if strings.Contains(t.Name(), "/to-draft/browser/") {
		checkChatDraftBrowser(t, server.URL, fixture, chat, media, created.Conversation.ID)
		return
	}
	intakes := chatPath + "/own-product-intakes"
	message, saveKey := uuid.NewString(), uuid.NewString()
	path := intakes + "/" + message
	opened := call(http.MethodPost, intakes, message, nil, http.StatusOK)
	require.JSONEq(t, string(opened), string(call(http.MethodPost, intakes, message, nil, http.StatusOK)))

	picture, variantPic, detailPic := upload(20), upload(40), upload(60)
	stock := 100
	command := collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{
		Title: "Intake fixture tray", Images: []string{picture.URL, detailPic.URL},
		Variants: []collection.OwnVariant{{SourceID: uuid.NewString(), SKU: "TRAY-01", Currency: "USD", Price: 9.90, Stock: &stock, Images: []string{variantPic.URL}}},
	}}
	initial := strings.Contains(t.Name(), "/own-intake-inventory/")
	if initial {
		fixture.shop.window.InventoryVersion = 1
		stock = 34
		command.Product.Variants[0].Attributes = map[string]string{"Size": "36"}
		for _, size := range []string{"38", "40"} {
			n := 33
			command.Product.Variants = append(command.Product.Variants, collection.OwnVariant{SourceID: uuid.NewString(), SKU: "TRAY-" + size, Attributes: map[string]string{"Size": size}, Currency: "USD", Price: 9.90, Stock: &n})
		}
	}
	raw, err := json.Marshal(command)
	require.NoError(t, err)
	input := ownIntakeInput{Command: raw, Images: []collection.OwnIntakeImage{
		{Hash: picture.Hash, Bytes: picture.Bytes, URL: picture.URL}, {Hash: variantPic.Hash, Bytes: variantPic.Bytes, URL: variantPic.URL},
		{Hash: detailPic.Hash, Bytes: detailPic.Bytes, URL: detailPic.URL},
	}}
	if strings.Contains(t.Name(), "/own-proposal/") {
		input = checkProposalHTTP(t, chat, fixture, media, created.Conversation.ID, message, call, input, command.Product)
		if !proposalToDraftFixture(t) {
			return
		}
		// The proposal picked the third uploaded photo as the cover.
		picture, detailPic = detailPic, picture
	}
	wrong := input
	wrong.Images = wrong.Images[:1]
	require.JSONEq(t, `{"code":"INVALID_REQUEST","commandAccepted":false}`,
		string(call(http.MethodPost, path, saveKey, wrong, http.StatusBadRequest)))
	if !proposalToDraftFixture(t) {
		require.JSONEq(t, string(opened), string(call(http.MethodGet, path, "", nil, http.StatusOK)))
	}
	call(http.MethodPost, path, saveKey, input, http.StatusOK)
	require.NotContains(t, string(call(http.MethodPost, path, saveKey, wrong, http.StatusBadRequest)), "commandAccepted")
	var result ownIntakeView
	saved := call(http.MethodGet, path, "", nil, http.StatusOK)
	require.NoError(t, json.Unmarshal(saved, &result))
	require.Equal(t, "saved", result.State)
	require.NotEmpty(t, result.ItemID)
	require.Equal(t, command.Product.Title, result.Title)
	require.JSONEq(t, string(saved), string(call(http.MethodPost, path, saveKey, input, http.StatusOK)))
	call(http.MethodPost, path, uuid.NewString(), input, http.StatusConflict)
	var writes int
	require.NoError(t, fixture.ownerDB.Raw("SELECT count(*) FROM product_collection_operations WHERE command_key=?", saveKey).Scan(&writes).Error)
	require.Equal(t, 1, writes)

	product, err := fixture.collections.ReadItem(fixture.ctx, result.ItemID)
	require.NoError(t, err)
	require.Equal(t, command.Product.Title, product.Product.Title)
	require.Len(t, product.Product.Images, 2)
	require.Equal(t, picture.URL, product.Product.Images[0].URL)
	require.Len(t, product.Product.Variants, len(command.Product.Variants))
	require.Len(t, product.Product.Variants[0].Images, 1)
	require.Equal(t, variantPic.URL, product.Product.Variants[0].Images[0].URL)
	require.True(t, product.Product.Variants[0].OwnStockDeclared)
	require.Equal(t, &stock, product.Product.Variants[0].Stock)
	if proposalToChannelFixture(t) {
		require.NotNil(t, result.Scene)
		require.NotNil(t, result.Scene.Gallery)
		require.Equal(t, product.Item.Source.PublicationID, result.Scene.PublicationID)
		checkGalleryOriginalOwnerProof(t, chat, fixture, media, created.Conversation.ID, message, result, input)
		require.Zero(t, fixture.shop.drafts)
	}
	listingPath := chatPath + "/listing/messages/" + message
	bind := bindMessageListingInput{ItemID: uuid.NewString(), StoreID: fixture.shop.binding.StoreID}
	call(http.MethodPost, listingPath, uuid.NewString(), bind, http.StatusNotFound)
	bind.ItemID = result.ItemID
	call(http.MethodPost, listingPath, uuid.NewString(), bind, http.StatusOK)
	batch, err := fixture.collections.ReadBatch(fixture.ctx, product.Item.BatchID)
	require.NoError(t, err)
	var listing messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listingPath+"/transfer", uuid.NewString(),
		preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{result.ItemID}}, http.StatusOK), &listing))
	require.NotEmpty(t, listing.SourceID)
	require.Equal(t, result.ItemID, listing.ItemID)
	source, err := fixture.listing.Source(fixture.ctx, listing.SourceID)
	require.NoError(t, err)
	require.Len(t, source.Images, 3)
	require.Equal(t, picture.URL, source.Images[0].URL)
	require.Equal(t, detailPic.URL, source.Images[1].URL)
	require.Equal(t, variantPic.URL, source.Images[2].URL)
	v := strconv.FormatUint(product.Item.Source.Version, 10)
	call(http.MethodPost, listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"uploadedOriginals": true,
		"selection": map[string]any{"itemId": listing.SourceID, "originalPublicationId": product.Item.Source.PublicationID,
			"originalSnapshotVersion": v, "effectiveCatalogVersion": v, "targetPlatform": "product"},
		"images": []asset.SourceImageChoice{{ID: source.Images[0].ID, Role: asset.RoleMain},
			{ID: source.Images[1].ID, Role: asset.RoleGallery}, {ID: source.Images[2].ID, Role: asset.RoleGallery}},
	}, http.StatusOK)
	inventory, err := fixture.listing.Assets.GetApprovedInventory(fixture.ctx, asset.InventoryScope{
		TenantID: scope.OrganizationID, ProductKey: product.Item.Source.ProductKey, TargetPlatform: "product",
		SourceSnapshotVersion: product.Item.Source.Version,
	})
	require.NoError(t, err)
	ids := make(map[string]string, len(inventory.Assets))
	for _, approved := range inventory.Assets {
		ids[approved.URL] = approved.ID
	}
	require.Len(t, ids, 3)
	require.Zero(t, fixture.shop.drafts, "product save and transfer must not create a Shopify draft")

	target := record.TargetInput{SourceID: listing.SourceID, StoreID: bind.StoreID, EffectiveVersion: product.Item.Source.Version,
		Shopify: &shopify.Input{Currency: "USD", Prices: []string{"9.90"},
			ImageIDs: []string{ids[picture.URL], ids[detailPic.URL], ids[variantPic.URL]}, VariantImageIDs: []string{ids[variantPic.URL]}}}
	if initial {
		target.Shopify.Prices = []string{"9.90", "9.90", "9.90"}
		target.Shopify.VariantImageIDs = []string{ids[variantPic.URL], "", ""}
		initialInput := &shopify.InitialInventoryInput{Version: 1, LocationID: fixtureLocation.ID, LocationHash: fixtureLocation.Hash()}
		for _, v := range product.Product.Variants {
			initialInput.Rows = append(initialInput.Rows, shopify.InventoryQuantity{SourceID: v.SourceID, Quantity: v.Stock})
		}
		target.Shopify.InitialInventory = initialInput
		original := initialInput.Rows[0].Quantity
		initialInput.Rows[0].Quantity = nil
		require.JSONEq(t, `{"code":"INVALID_REQUEST","commandAccepted":false}`, string(call(http.MethodPost, listingPath+"/target", uuid.NewString(), target, http.StatusBadRequest)))
		initialInput.Rows[0].Quantity = original
	}
	call(http.MethodPost, listingPath+"/target", uuid.NewString(), target, http.StatusOK)
	plan := preparation.UploadPlanInput{PreparationID: listing.PreparationID, ExpectedRevision: 1, StoreID: bind.StoreID,
		SourceIDs: []string{listing.SourceID}, Rule: "standard", PublicationMode: "platform_draft"}
	var prepared messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listingPath+"/plan", uuid.NewString(), plan, http.StatusOK), &prepared))
	advance := preparation.UploadPlanContinueInput{ExpectedRevision: 1, SourceIDs: plan.SourceIDs}
	var preview preparation.UploadPlanPreview
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/upload-plans/"+prepared.PlanID+"/preview",
		"", advance, http.StatusOK), &preview))
	require.Zero(t, fixture.shop.drafts)
	if fixture.shop.firstDraft != nil {
		sent, _, _ := fixture.shop.firstDraft.provider.outcome()
		require.Zero(t, sent, "preview must not send a Shopify draft")
	}
	advance.PreviewHash = preview.Hash
	if initial {
		confirmed := preview.Items[0].Facts.ShopifyConfirmation
		require.NotNil(t, confirmed.InitialInventory)
		require.Equal(t, confirmed.InitialInventory.Hash(), confirmed.InitialInventoryHash)
		require.Len(t, confirmed.InitialInventory.Rows, 3)
		advance.InitialInventoryHash = confirmed.InitialInventoryHash
		missing := advance
		missing.InitialInventoryHash = ""
		_, e := fixture.listing.UploadPlans.Continue(fixture.ctx, prepared.PlanID, uuid.NewString(), missing)
		require.ErrorIs(t, e, preparation.ErrConflict)
		_, e = fixture.listing.Uploader.Upload(fixture.ctx, collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}, uuid.NewString(), preview.Items[0].Facts.Target.RecordID)
		require.Error(t, e)
		require.Zero(t, fixture.shop.drafts)
	}
	draftKey := uuid.NewString()
	draft := messageListingDraftInput{PlanID: prepared.PlanID, UploadPlanContinueInput: advance}
	if proposalToChannelFixture(t) {
		stale := draft
		stale.PreviewHash = strings.Repeat("0", 64)
		require.JSONEq(t, `{"code":"PROPOSAL_STALE","commandAccepted":false}`, string(call(http.MethodPost, listingPath+"/draft", draftKey, stale, http.StatusConflict)))
		var original messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &original))
		require.NotContains(t, original.Stages, aiworkbench.MessageListingDraft)
		require.Nil(t, original.Draft)
		_, err := fixture.listing.UploadPlans.ReadConfirmedContinuation(fixture.ctx, prepared.PlanID, draftKey, stale.UploadPlanContinueInput)
		require.ErrorIs(t, err, preparation.ErrNotFound)
		require.Zero(t, fixture.shop.drafts)
	}
	var workflowRecovery *draftWorkflowRecovery
	if strings.Contains(t.Name(), "/to-draft/temporal/") {
		workflowRecovery = startDraftWorkflowRecovery(t, fixture)
		call(http.MethodPost, listingPath+"/draft", draftKey, draft, http.StatusServiceUnavailable)
	} else {
		call(http.MethodPost, listingPath+"/draft", draftKey, draft, http.StatusOK)
	}
	op, err := fixture.listing.UploadPlans.ReadConfirmedContinuation(fixture.ctx, prepared.PlanID, draftKey, advance)
	require.NoError(t, err)
	require.Len(t, op.OperationIDs, 1)
	execution := listingapp.OperationExecution{OrganizationID: "B", OperationID: op.OperationIDs[0]}
	var processed preparation.OperationItem
	if workflowRecovery != nil {
		var pending messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &pending))
		require.True(t, pending.DraftCanContinue)
		require.Nil(t, pending.Draft)
		call(http.MethodPost, listingPath+"/continue-draft", "", nil, http.StatusOK)
		processed = workflowRecovery.finish(t, fixture, execution, listing.SourceID)
	} else {
		processed, err = fixture.worker.Process(fixture.ctx, execution, listing.SourceID)
		require.NoError(t, err)
	}
	require.Equal(t, preparation.ItemSucceeded, processed.Status, processed.Note)
	if fixture.shop.firstDraft != nil {
		var first, reopened messageListingView
		require.NoError(t, json.Unmarshal(call("GET", listingPath, "", nil, 200), &first))
		require.NotNil(t, first.Draft)
		require.NotNil(t, first.Draft.Shopify)
		require.Equal(t, "DRAFT", first.Draft.Shopify.Status)
		require.Equal(t, processed.ResultReference, first.Draft.ReceiptID)
		require.Equal(t, "gid://shopify/Product/55", first.Draft.Shopify.ID)
		require.Equal(t, result.ItemID, first.ItemID)
		require.Equal(t, result.ItemID, first.SelectedProduct.ItemID)
		require.Equal(t, product.Item.Source.Version, first.SelectedProduct.BoundVersion)
		require.Equal(t, first.TargetID, first.Draft.RecordID)
		require.Equal(t, first.SourceID, first.Draft.SourceID)
		require.Equal(t, first.StoreID, first.Draft.StoreID)
		require.Equal(t, listing.SourceID, first.SourceID)
		require.Equal(t, bind.StoreID, first.StoreID)
		require.Nil(t, first.Channel)
		call("POST", listingPath+"/draft", draftKey, draft, 200)
		var detail struct{ Messages []projectedWorkbenchMessage }
		require.NoError(t, json.Unmarshal(call("GET", chatPath, "", nil, 200), &detail))
		require.Len(t, detail.Messages, 1)
		require.Equal(t, message, detail.Messages[0].ID)
		require.True(t, detail.Messages[0].ListingBound)
		require.NoError(t, json.Unmarshal(call("GET", listingPath, "", nil, 200), &reopened))
		require.Equal(t, first, reopened)
		var stored record.TargetRecord
		require.NoError(t, json.Unmarshal(call("GET", listinghttp.ListingBasePath+"/sources/"+reopened.SourceID+"/targets/"+reopened.StoreID, "", nil, 200), &stored))
		require.Equal(t, reopened.TargetID, stored.ID)
		require.Equal(t, product.Item.Source.Version, stored.EffectiveVersion)
		require.NotNil(t, fixture.shop.firstDraft)
		provider := fixture.shop.firstDraft.provider
		require.Zero(t, provider.readCount())
		statusPath := listinghttp.ListingBasePath + "/sources/" + reopened.SourceID + "/publications/" + reopened.StoreID + "/status/"
		call(http.MethodGet, statusPath+uuid.NewString(), "", nil, http.StatusConflict)
		require.Zero(t, provider.readCount(), "a different receipt must not reach Shopify")
		for i := 1; i <= 2; i++ {
			var checked listingapp.PublicationView
			require.NoError(t, json.Unmarshal(call(http.MethodGet, statusPath+reopened.Draft.ReceiptID, "", nil, http.StatusOK), &checked))
			require.NotNil(t, checked.ShopifyStatus)
			require.Equal(t, reopened.SourceID, checked.SourceID)
			require.Equal(t, reopened.StoreID, checked.StoreID)
			require.Equal(t, reopened.Draft.ReceiptID, checked.ReceiptID)
			require.Equal(t, reopened.Draft.RecordID, checked.RecordID)
			require.Equal(t, reopened.Draft.Shopify.ID, checked.ShopifyStatus.ID)
			require.Equal(t, "DRAFT", checked.ShopifyStatus.Status)
			require.Equal(t, i, provider.readCount())
		}
		sent := requireOneChatDraft(t, fixture)
		require.Equal(t, command.Product.Title, sent.Title)
		require.Equal(t, picture.URL, sent.Files[0].OriginalSource)
		require.Equal(t, detailPic.URL, sent.Files[1].OriginalSource)
		require.Equal(t, variantPic.URL, sent.Files[2].OriginalSource)
		t.Log("Reopened the saved product and the same Shopify DRAFT receipt on the original message")
		return
	}

	require.Equal(t, 1, fixture.shop.drafts)
	if initial {
		actual := fixture.shop.observedDraft.InitialInventory
		require.NotNil(t, actual)
		require.Equal(t, advance.InitialInventoryHash, actual.Hash())
		got := map[string]int{}
		for _, r := range actual.Rows {
			got[r.SKU] = r.Quantity
		}
		require.Equal(t, map[string]int{"TRAY-01": 34, "TRAY-38": 33, "TRAY-40": 33}, got)
	}
	require.Equal(t, command.Product.Title, fixture.shop.observedDraft.Title)
	if proposalToChannelFixture(t) {
		require.Equal(t, "Cotton tray", fixture.shop.observedDraft.Title)
		require.Equal(t, "<p>Tray with raised rim</p>", fixture.shop.observedDraft.DescriptionHTML)
	}
	require.Equal(t, "TRAY-01", fixture.shop.observedDraft.Variants[0].SKU)
	require.Equal(t, "9.90", fixture.shop.observedDraft.Variants[0].Price)
	require.Len(t, fixture.shop.observedDraft.Images, 3)
	require.Equal(t, picture.URL, fixture.shop.observedDraft.Images[0].URL)
	require.Equal(t, detailPic.URL, fixture.shop.observedDraft.Images[1].URL)
	require.Equal(t, variantPic.URL, fixture.shop.observedDraft.Images[2].URL)
	require.Equal(t, 3, fixture.shop.observedDraft.Variants[0].ImageIndex)
	require.Zero(t, fixture.shop.publishes)

	confirm := listingapp.ShopifyChannelInput{SourceID: listing.SourceID, StoreID: bind.StoreID, ReceiptID: processed.ResultReference}
	recovery := strings.Contains(t.Name(), "delivery-shopify-web-recovery")
	var legacyProof shopify.DeliveryProof
	if strings.Contains(t.Name(), "/delivery") {
		fixture.shop.window.DeliveryVersion = 1
		fixture.shop.lost = strings.Contains(t.Name(), "/delivery-lost") || strings.Contains(t.Name(), "/delivery-shopify-web-lost")
		fixture.shop.revoked = strings.Contains(t.Name(), "/delivery-revoked")
		fixture.shop.changed = strings.Contains(t.Name(), "/delivery-changed")
		fixture.shop.deliveryRefused = strings.Contains(t.Name(), "/delivery-shopify-web-refused")
		bound := strings.Contains(t.Name(), "/delivery-shopify-web")
		originalBindingDigest := collection.Digest("original registered Shopify Web source")
		if bound {
			fixture.shop.deliveryBindingDigest = originalBindingDigest
		}
		req := map[string]any{"sourceId": confirm.SourceID, "storeId": confirm.StoreID, "receiptId": confirm.ReceiptID, "destination": shopify.DeliveryDestination{MarketID: "gid://shopify/Market/10", Country: "US"}}
		readCheck := func() listingapp.ShopifyDeliveryView {
			var v listingapp.ShopifyDeliveryView
			require.NoError(t, json.Unmarshal(call(http.MethodPost, listingPath+"/delivery-check", "", req, http.StatusOK), &v))
			return v
		}
		check := func() listingapp.ShopifyDeliveryView {
			v := readCheck()
			require.NotNil(t, v.Check, "%+v", v)
			require.Len(t, v.Check.Rows, 3)
			return v
		}
		fixture.shop.active = true
		unavailable := check()
		require.Nil(t, unavailable.Proposal)
		require.Equal(t, "draft_changed", unavailable.Check.Reason)
		require.Zero(t, fixture.shop.additions)
		fixture.shop.active = false
		v := check()
		require.Empty(t, v.Check.Reason)
		require.NotNil(t, v.Proposal, "%+v", v.Check)
		key := uuid.NewString()
		changed := v.Proposal.Input
		changed.CollectionID = "gid://shopify/Collection/99"
		call(http.MethodPost, listingPath+"/delivery_repair", key, changed, http.StatusConflict)
		require.Zero(t, fixture.shop.additions)
		if bound {
			fixture.shop.deliveryBindingDigest = collection.Digest("mutated registration at same window")
			call(http.MethodPost, listingPath+"/delivery_repair", key, v.Proposal.Input, http.StatusConflict)
			require.Zero(t, fixture.shop.additions)
			fixture.shop.deliveryBindingDigest = originalBindingDigest
			// A binding change invalidates the prior confirmation. Use the
			// current fresh preview after restoring the fixture registration.
			v = check()
			require.NotNil(t, v.Proposal)
			key = uuid.NewString()
		}
		call(http.MethodPost, listingPath+"/delivery_repair", key, v.Proposal.Input, http.StatusOK)
		call(http.MethodPost, listingPath+"/delivery_repair", key, v.Proposal.Input, http.StatusOK)
		call(http.MethodPost, listingPath+"/delivery_repair", uuid.NewString(), v.Proposal.Input, http.StatusConflict)
		readRepair := func() string {
			var status struct {
				Repair listingapp.DeliveryResult `json:"repair"`
			}
			require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &status))
			return status.Repair.State
		}
		if fixture.shop.revoked {
			require.Equal(t, "stopped", readRepair())
			call(http.MethodPost, listingPath+"/delivery-recheck", "", nil, http.StatusOK)
			require.Equal(t, "stopped", readRepair())
			require.Zero(t, fixture.shop.additions)
			return
		}
		require.Equal(t, 1, fixture.shop.additions)
		if fixture.shop.deliveryRefused {
			var rejected bool
			require.NoError(t, fixture.ownerDB.Raw("SELECT EXISTS (SELECT 1 FROM public.listing_shopify_dispatches WHERE delivery_response_v1->>'rejected'='true' AND NOT response_observed)").Row().Scan(&rejected))
			require.True(t, rejected, "keep the refusal against the original send without settling it")
			require.Equal(t, "stopped", readRepair(), "Shopify's refusal is visible without recovering a write")
			fixture.shop.jobDone = true
			call(http.MethodPost, listingPath+"/delivery-recheck", "", nil, http.StatusOK)
			require.Equal(t, "stopped", readRepair(), "visible membership cannot override a refusal")
			blocked := confirm
			blocked.Delivery = check().Check.PublicationProof
			call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", blocked, http.StatusConflict)
			require.Equal(t, 1, fixture.shop.additions)
			return
		}
		require.Equal(t, "pending", readRepair())
		before := check()
		require.Nil(t, before.Proposal)
		require.Equal(t, shopify.DeliveryMatched, before.Check.Status)
		premature := confirm
		premature.Delivery = before.Check.PublicationProof
		call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", premature, http.StatusConflict)
		fixture.shop.jobDone = true
		require.Equal(t, "pending", readRepair(), "GET cannot settle a pending job")
		if bound {
			fixture.shop.deliveryBindingDigest = collection.Digest("mutated registration after send")
			call(http.MethodPost, listingPath+"/delivery-recheck", "", nil, http.StatusOK)
			require.Equal(t, "pending", readRepair())
			require.Equal(t, 1, fixture.shop.additions)
			fixture.shop.deliveryBindingDigest = originalBindingDigest
		}
		call(http.MethodPost, listingPath+"/delivery-recheck", "", nil, http.StatusOK)
		require.Equal(t, 1, fixture.shop.additions)
		require.Zero(t, fixture.shop.activates)
		if fixture.shop.lost {
			require.Equal(t, "pending", readRepair())
			return
		}
		require.Equal(t, "complete", readRepair())
		call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", confirm, http.StatusConflict)
		if bound {
			fixture.shop.deliveryBindingDigest = ""
			changed := readCheck()
			require.Equal(t, "delivery_source_changed", changed.Reason)
			require.Nil(t, changed.Proposal)
			call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", premature, http.StatusConflict)
			fixture.shop.window.DeliveryVersion = 0
			call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", confirm, http.StatusConflict)
			fixture.shop.window.DeliveryVersion = 1
			fixture.shop.deliveryBindingDigest = originalBindingDigest
			fixture.shop.deliveryShippingOff = true
			noShipping := check().Check
			require.Equal(t, shopify.DeliveryBlocked, noShipping.Status)
			require.Equal(t, "shipping_off", noShipping.Reason)
			fixture.shop.deliveryShippingOff = false
			fixture.shop.deliveryShortage = true
			lowStock := check().Check
			require.Equal(t, shopify.DeliveryBlocked, lowStock.Status)
			blocked := confirm
			blocked.Delivery = confirm.Delivery
			call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", blocked, http.StatusConflict)
			require.Equal(t, "complete", readRepair(), "a delivery mismatch does not erase the addition receipt")
			fixture.shop.deliveryShortage = false
		}
		covered := check().Check
		legacy := confirm
		legacyProof = covered.Proof()
		legacy.Delivery = legacyProof
		call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", legacy, http.StatusConflict)
		confirm.Delivery = covered.PublicationProof
	}
	var channel listingapp.ShopifyChannelPreview
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview",
		"", confirm, http.StatusOK), &channel))
	require.Zero(t, fixture.shop.activates)
	confirm.PreviewHash, confirm.ExpiresAt = channel.PreviewHash, channel.ExpiresAt
	var originalRoot submission.OfficialIntent
	owner := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: "member-B-admin"}
	originKey := uuid.NewString()
	if recovery {
		confirm.Delivery = legacyProof
		originalRoot = seedOldShopifyRelease(t, fixture, owner, originKey, &confirm)
		stage, err := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingPublish, originKey, confirm)
		require.NoError(t, err)
		_, first, err := chat.store.FreezeMessageListingStage(fixture.ctx, scope, created.Conversation.ID, message, owner.MemberID, stage)
		require.NoError(t, err)
		require.True(t, first)
		_, err = fixture.listing.ShopifyChannel.Confirm(fixture.ctx, owner, originKey, confirm)
		require.NoError(t, err)
	} else {
		call(http.MethodPost, listingPath+"/publish", originKey, confirm, http.StatusOK)
	}
	fixture.shop.revealActivation = true
	call(http.MethodGet, listingPath, "", nil, http.StatusOK)
	if recovery {
		fixture.shop.deliveryRate = "9"
	}
	call(http.MethodPost, listingPath+"/continue-publication", "", nil, http.StatusOK)
	if recovery {
		var stopped messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &stopped))
		require.NotNil(t, stopped.Channel)
		require.Equal(t, submission.ExecutionSucceeded, stopped.Channel.Activation)
		require.Equal(t, submission.ExecutionNotSent, stopped.Channel.Publication)
		require.True(t, stopped.Channel.RecoveryAvailable)
		require.Equal(t, []int{1, 1, 1, 0}, []int{fixture.shop.drafts, fixture.shop.additions, fixture.shop.activates, fixture.shop.publishes})
		var corrected listingapp.ShopifyChannelPreview
		require.NoError(t, json.Unmarshal(call(http.MethodPost, listingPath+"/resume-publication-preview", "", nil, http.StatusOK), &corrected))
		require.Equal(t, channel.Delivery.Destination(), corrected.Delivery.Destination())
		require.NotEqual(t, channel.Delivery.Digest, corrected.Delivery.Digest)
		require.NotNil(t, corrected.DeliveryCheck)
		require.Equal(t, "9", corrected.DeliveryCheck.Groups[0].Rates[0].Price)
		require.Zero(t, fixture.shop.publishes)
		next := listingapp.ShopifyChannelRecoveryConfirmation{PreviewHash: corrected.PreviewHash, ExpiresAt: corrected.ExpiresAt}
		fixture.shop.deliveryRate = "10"
		call(http.MethodPost, listingPath+"/resume-publication", uuid.NewString(), next, http.StatusConflict)
		require.Zero(t, fixture.shop.publishes)
		fixture.shop.deliveryRate = "9"
		key := uuid.NewString()
		call(http.MethodPost, listingPath+"/resume-publication", key, next, http.StatusOK)
		call(http.MethodPost, listingPath+"/resume-publication", key, next, http.StatusOK)
		require.Equal(t, []int{1, 1, 1, 1}, []int{fixture.shop.drafts, fixture.shop.additions, fixture.shop.activates, fixture.shop.publishes})
		history := fixture.listing.PublicationReceipts.(submission.OfficialIntentRepository)
		storedRoot, err := history.ReadOfficialIntent(fixture.ctx, owner, originalRoot.Key)
		require.NoError(t, err)
		require.Equal(t, originalRoot, storedRoot, "the v1 parent and its frozen data must survive a v2 recovery")
	}
	if fixture.shop.changed {
		var stopped messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &stopped))
		require.NotNil(t, stopped.Channel)
		require.Equal(t, submission.ExecutionNotSent, stopped.Channel.Publication)
		require.Equal(t, 1, fixture.shop.activates)
		require.Zero(t, fixture.shop.publishes)
		return
	}
	fixture.shop.revealPublication = true
	var published messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &published))
	require.NotNil(t, published.Channel)
	require.True(t, published.Channel.Published)
	require.Equal(t, channel.ProductID, published.Channel.ProductID)
	require.Equal(t, channel.PublicationID, published.Channel.PublicationID)
	if proposalToChannelFixture(t) {
		var reopened messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, listingPath, "", nil, http.StatusOK), &reopened))
		require.Equal(t, result.ItemID, reopened.ItemID)
		require.Equal(t, listing.SourceID, reopened.SourceID)
		require.Equal(t, bind.StoreID, reopened.StoreID)
		require.NotNil(t, reopened.Draft)
		require.Equal(t, processed.ResultReference, reopened.Draft.ReceiptID)
		require.NotNil(t, reopened.Channel)
		require.True(t, reopened.Channel.Published)
		require.Equal(t, channel.ProductID, reopened.Channel.ProductID)
		require.Equal(t, channel.PublicationID, reopened.Channel.PublicationID)
	}
	require.Equal(t, []int{1, 1, 1}, []int{fixture.shop.drafts, fixture.shop.activates, fixture.shop.publishes})
	require.JSONEq(t, string(saved), string(call(http.MethodGet, path, "", nil, http.StatusOK)))
}

// Seed the accepted records a v1 release created before the upgrade. The
// current endpoint intentionally refuses to create brand-new v1 requests.
func seedOldShopifyRelease(t *testing.T, fixture *titleToShopifyFixture, owner collection.Scope, key string, in *listingapp.ShopifyChannelInput) submission.OfficialIntent {
	t.Helper()
	ctx, cancel := context.WithTimeout(fixture.ctx, time.Minute)
	defer cancel()
	repo := fixture.listing.PublicationReceipts
	intents := repo.(submission.OfficialIntentRepository)
	draft, err := repo.ReadOfficial(ctx, owner, in.ReceiptID)
	require.NoError(t, err)
	target, err := fixture.listing.Records.ReadTargetRecord(ctx, owner, draft.RecordID)
	require.NoError(t, err)
	target.Shopify.InventoryIDs = draft.InventoryIdentities(*target.Shopify)
	proof, err := fixture.listing.Sources.SelectForExecution(ctx, owner, in.SourceID)
	require.NoError(t, err)
	require.Equal(t, 1, in.Delivery.Version)
	window := fixture.shop.window
	in.PreviewHash = collection.Digest([]any{draft, collection.Digest(target), window, in.ExpiresAt.UTC(), in.Delivery})
	frozen, err := submission.PrepareShopifyChannelConfirmation(ctx, proof, target, draft, window.Channel.PublicationID, window.Channel.ChannelID,
		in.PreviewHash, in.ExpiresAt, time.Now().UTC(), in.Delivery)
	require.NoError(t, err)
	root, err := frozen.Read(ctx)
	require.NoError(t, err)
	alias, err := submission.PrepareShopifyChannelRequest(ctx, proof, root, key)
	require.NoError(t, err)
	_, err = intents.PrepareOfficial(ctx, alias)
	require.NoError(t, err)
	stored, err := intents.PrepareOfficial(ctx, frozen)
	require.NoError(t, err)
	return stored
}
