package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func (f *titleToShopifyFixture) checkDescriptionListing(t *testing.T, server *httptest.Server, conversation, proposal, task string, selected aiworkbench.Subject, reviewID string, accepted review.View) {
	t.Helper()
	item := selected.ID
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
				ID                   string
				ListingManualAllowed bool
				Author               aiworkbench.MessageAuthor
				ListingTitle         json.RawMessage
				ListingAdopted       *struct {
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
			require.False(t, message.ListingManualAllowed, "a protected proposal source must not acquire the manual fallback")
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
	// Omitting the proposal/task pair cannot downgrade a pending adopted
	// source into a new independent manual selection.
	manual := bindMessageListingInput{ItemID: item, StoreID: bind.StoreID}
	call("POST", path, uuid.NewString(), manual, 409)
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
	require.Equal(t, selected.CatalogVersion, fmt.Sprint(applied.Receipt.ProductVersion-1))
	require.NotEqual(t, selected.PublicationID, applied.Receipt.PublicationID)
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
	denied, raw, readErr := acquisitionHTTPRequest(server, "GET", workbenchSubjectBase+"/own_product/"+item, "admin", "B", "", "")
	require.NoError(t, readErr)
	require.Contains(t, []int{403, 404, 503}, denied, string(raw))
	require.NotContains(t, string(raw), "contentFacts")
	checkProjection("", nil)
	status, response, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), mustDescriptionBindJSON(t, bind))
	require.NoError(t, err)
	require.Contains(t, []int{404, 409}, status, string(response))
	f.revocation.denied.Store(false)
	wrong := bind
	wrong.TaskID = uuid.NewString()
	call("POST", path, uuid.NewString(), wrong, 404)
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	transferInput := preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}}
	transferKey := uuid.NewString()
	var transferred messageListingView
	if f.goal == nil {
		key := uuid.NewString()
		boundRaw := call("POST", path, key, bind, 200)
		require.JSONEq(t, string(boundRaw), string(call("POST", path, key, bind, 200)))
		var bound messageListingView
		require.NoError(t, json.Unmarshal(boundRaw, &bound))
		require.Equal(t, applied.Receipt.ProductVersion, bound.SelectedProduct.BoundVersion)
		require.Equal(t, oldTitle, bound.SelectedProduct.Title)
		require.NoError(t, json.Unmarshal(call("POST", path+"/transfer", transferKey, transferInput, 200), &transferred))
	} else {
		transferred = prepareGoalImages(t, server, transferKey, transferInput)
	}
	sourceView, err := f.listing.Source(f.ctx, transferred.SourceID)
	require.NoError(t, err)
	require.Len(t, sourceView.Images, 2)
	require.Equal(t, detail.Product.Images[0].URL, sourceView.Images[0].URL)
	require.Equal(t, detail.Product.Images[1].URL, sourceView.Images[1].URL)
	if strings.Contains(t.Name(), "/complete-gaps/") {
		// An approved selection for r1 is not approval for the reviewed r3.
		v := fmt.Sprint(detail.Item.Source.Version)
		call("POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
			"selection": map[string]any{"itemId": transferred.SourceID, "originalPublicationId": detail.Item.Source.PublicationID, "originalSnapshotVersion": v, "effectiveCatalogVersion": v, "targetPlatform": "product"},
			"images":    []asset.SourceImageChoice{{ID: sourceView.Images[1].ID, Role: asset.RoleMain}},
		}, 200)
		scope := asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: detail.Item.Source.Version}
		original, err := f.listing.Assets.GetApprovedInventory(f.ctx, scope)
		require.NoError(t, err)
		require.Len(t, original.Assets, 1)
		require.Equal(t, sourceView.Images[1].URL, original.Assets[0].URL)
		scope.SourceSnapshotVersion = applied.Receipt.ProductVersion
		_, err = f.listing.Assets.GetApprovedInventory(f.ctx, scope)
		require.ErrorIs(t, err, asset.ErrApprovedAssetsNotReady)
	}
	if f.goal != nil {
		f.goal.notReadyForImages(t, server, chat, item, bind.StoreID, applied.Receipt.ProductVersion)
	}
	call("POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"selection": map[string]any{"itemId": transferred.SourceID, "originalPublicationId": detail.Item.Source.PublicationID, "originalSnapshotVersion": fmt.Sprint(detail.Item.Source.Version), "effectiveCatalogVersion": fmt.Sprint(applied.Receipt.ProductVersion), "applyReceiptId": reviewID, "targetPlatform": "product"},
		"images":    []asset.SourceImageChoice{{ID: sourceView.Images[0].ID, Role: asset.RoleMain}, {ID: sourceView.Images[1].ID, Role: asset.RoleGallery}},
	}, 200)
	if f.goal != nil {
		path, transferred = f.finishGoalBinding(t, server, chat, item, source, applied.Receipt.ProductVersion, transferred, transferKey, transferInput)
	}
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
	sent := f.confirmSyntheticGoalDraft(t, server, path, transferred, target)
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
	if strings.Contains(t.Name(), "/complete-gaps/") {
		require.EqualValues(t, 3, head.Version)
		require.Equal(t, []string{"Holds 600 mL.", "Stainless steel material"}, head.Snapshot.SellingPoints)
		for _, point := range head.Snapshot.SellingPoints {
			require.NotContains(t, sent.DescriptionHTML, point, "Shopify must not synthesize extra claims from Catalog selling points")
		}
		// Reopening the now-complete subject is a read, not a new generation,
		// store operation, payment, or listing. Both reads resolve the same r3.
		var current aiworkbench.Subject
		for range 2 {
			current = readGapSubject(t, server, item, true, 2)
			require.Equal(t, applied.Receipt.PublicationID, current.PublicationID)
			require.Equal(t, "3", current.CatalogVersion)
			readGapWorkState(t, server, current, conversation, "clear")
		}
		// Even an explicit stale UI action cannot overwrite completed content.
		filled := aiworkbench.TaskSelection{Subject: current, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
		call("POST", chat+"/messages", uuid.NewString(), workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &filled, PrepareProductContent: true, CompleteMissing: true}, 409)
		require.Equal(t, current, readGapSubject(t, server, item, true, 2))
	}
	require.Equal(t, usage, firstDraftUsage(t, f.ownerDB, "B"))
	require.Zero(t, f.shop.publishes+f.shop.activates)
}

func mustDescriptionBindJSON(t *testing.T, bind bindMessageListingInput) string {
	t.Helper()
	raw, err := json.Marshal(bind)
	require.NoError(t, err)
	return string(raw)
}

// The second field selection comes from the subject read after the first
// Review.Apply, not from an in-memory increment or a directly seeded product.
func (f *titleToShopifyFixture) completeSellingPointGap(t *testing.T, server *httptest.Server, conversation string, selected aiworkbench.TaskSelection, db *gorm.DB, calls, plans *atomic.Int32) (aiworkbench.Subject, priorUnconfirmedGap) {
	t.Helper()
	chat := workbenchChatBase + "/" + conversation
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		return titleListingHTTP(t, server, method, path, key, body, status)
	}
	beforeCalls, beforePlans := calls.Load(), plans.Load()
	ledger := snapshotOwnedChannelPointLedger(t, db)
	r1 := readGapSubject(t, server, selected.Subject.ID, false, 0)
	require.Equal(t, selected.Subject, r1)
	require.Equal(t, "1", r1.CatalogVersion)
	readGapWorkState(t, server, r1, conversation, "clear")
	selected.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}
	count := 2
	body := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, RequestedSellingPointsCount: &count, CompleteMissing: true}
	if f.goal != nil {
		body.ListingGoalMessageID = f.goal.id
	}
	var plan struct {
		ProposalID, UserMessageID string
		Proposal                  workbenchProposalCard
	}
	// Selected selling points without an explicit count must not run or use a default.
	missingCount := body
	missingCount.RequestedSellingPointsCount = nil
	bad, encodeErr := json.Marshal(missingCount)
	require.NoError(t, encodeErr)
	status, response, postErr := acquisitionHTTPRequest(server, "POST", chat+"/messages", "admin", "B", uuid.NewString(), string(bad))
	require.NoError(t, postErr)
	require.Contains(t, []int{400, 409}, status, string(response))
	require.Equal(t, beforeCalls, calls.Load())
	require.Equal(t, beforePlans, plans.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	// Race two independent tabs with different user keys. Only one may
	// prepare this gap; replay of the winning key must still return its card.
	type attempt struct {
		key    string
		status int
		raw    []byte
		err    error
	}
	request, err := json.Marshal(body)
	require.NoError(t, err)
	attempts := make(chan attempt, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			key := uuid.NewString()
			code, data, e := acquisitionHTTPRequest(server, "POST", chat+"/messages", "admin", "B", key, string(request))
			attempts <- attempt{key, code, data, e}
		}()
	}
	close(start)
	winner, other := <-attempts, <-attempts
	require.NoError(t, winner.err)
	require.NoError(t, other.err)
	if winner.status != 200 {
		winner, other = other, winner
	}
	require.Equal(t, 200, winner.status, string(winner.raw))
	require.Equal(t, 409, other.status, string(other.raw))
	requestKey, first := winner.key, winner.raw
	require.NoError(t, json.Unmarshal(first, &plan))
	require.JSONEq(t, string(first), string(call("POST", chat+"/messages", requestKey, body, 200)))
	require.NotEmpty(t, plan.ProposalID)
	if f.goal != nil {
		require.NotEmpty(t, plan.UserMessageID)
		f.goal.sellingPointChild = plan.UserMessageID
	}
	require.Equal(t, count, plan.Proposal.SellingPointsCount)
	readGapWorkState(t, server, r1, conversation, "outstanding")
	require.Equal(t, beforeCalls, calls.Load())
	require.Equal(t, beforePlans, plans.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
	var confirmed, reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", chat+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString(), nil, 200), &confirmed))
	require.True(t, confirmed.Task.CanReview, confirmed.Task.Reason)
	require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+confirmed.Task.ID+"/review", uuid.NewString(), nil, 200), &reviewed))
	unconfirmed := f.checkPendingGapInOlderChatPage(t, server, conversation, selected, plan.ProposalID)
	reviewPath := titleBasePath + "/" + reviewed.Task.ReviewID
	before := titleCall(t, server, "GET", reviewPath, "admin", "B", "", "", 200)
	require.Len(t, before.Content.After, 1)
	require.Equal(t, "selling_points", before.Content.After[0].Field)
	require.JSONEq(t, `["600 mL capacity","Stainless steel material"]`, before.Content.After[0].Value)
	edit, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: before.Revision, Content: []review.ContentValue{{Field: "selling_points", Value: `["Holds 600 mL.","Stainless steel material"]`}}})
	require.NoError(t, err)
	edited := titleCall(t, server, "POST", reviewPath+"/decisions", "admin", "B", uuid.NewString(), string(edit), 200)
	accepted := titleDecision(t, server, edited, "accept", "admin", "", 200)
	require.Equal(t, r1, readGapSubject(t, server, r1.ID, false, 0), "accept alone does not fill the gap")
	readGapWorkState(t, server, r1, conversation, "outstanding")
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	r2 := readGapSubject(t, server, r1.ID, false, 2)
	require.Equal(t, "2", r2.CatalogVersion)
	readGapWorkState(t, server, r2, conversation, "clear")
	require.Equal(t, applied.Receipt.PublicationID, r2.PublicationID)
	require.NotEqual(t, r1.PublicationID, r2.PublicationID)
	// Stale first-page reads cannot launch description on r1 after Apply.
	selected.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	call("POST", chat+"/messages", uuid.NewString(), workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, PrepareProductContent: true}, 409)
	require.Equal(t, beforeCalls+1, calls.Load())
	require.Equal(t, beforePlans, plans.Load())
	return r2, unconfirmed
}

func readGapSubject(t *testing.T, server *httptest.Server, item string, description bool, points int) aiworkbench.Subject {
	t.Helper()
	var view struct {
		Subject      aiworkbench.Subject
		ContentFacts json.RawMessage
	}
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, "GET", workbenchSubjectBase+"/own_product/"+item, "", nil, 200), &view))
	require.Equal(t, item, view.Subject.ID)
	require.NotEmpty(t, view.ContentFacts, "existing or missing contents must be distinguishable from unavailable facts")
	require.JSONEq(t, fmt.Sprintf(`{"titlePresent":true,"descriptionPresent":%t,"sellingPointCount":%d}`, description, points), string(view.ContentFacts))
	return view.Subject
}

type observedGapRead struct {
	ownProductReader
	read atomic.Bool
}

func (r *observedGapRead) ReadItem(ctx context.Context, id string) (collection.ItemDetail, error) {
	item, err := r.ownProductReader.ReadItem(ctx, id)
	if err == nil {
		r.read.Store(true)
	}
	return item, err
}

// Seed only an ordinary, completed same-Chat text turn using the Chat store.
// Its reply is not a listing suggestion, task or proposal. The actor's read,
// explicit item/store bind, and reopen go through actual HTTP endpoints.
func (f *titleToShopifyFixture) checkExplicitGapListing(t *testing.T, app *aiWorkbenchApplication, server *httptest.Server, chat, item string) {
	t.Helper()
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	conversation, err := app.store.Get(f.ctx, scope, chat)
	require.NoError(t, err)
	frozen, err := app.scopes.reader.Freeze(f.ctx, scope, chat, "member-B-admin", *conversation.BusinessScope)
	require.NoError(t, err)
	key := uuid.NewString()
	turn, _, err := app.store.AppendUser(f.ctx, scope, chat, key, aiworkbench.MessageInput{Content: "Check the catalog", PlainReply: aiworkbench.PlainReplyVersion}, func(history []aiworkbench.Message, inputID string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{FrozenScope: &frozen, MemberID: frozen.MemberID, HistoryStartSequence: history[0].Sequence, InputHash: inputID, ModelProfile: []byte(`{"profile_id":"synthetic-history"}`), Deadline: time.Now().Add(time.Minute)}, nil
	})
	require.NoError(t, err)
	closed, _, err := app.store.CompletePlan(f.ctx, scope, key, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: "Which catalog item?"})
	require.NoError(t, err)
	require.Empty(t, closed.ProposalID)
	require.Equal(t, turn.UserMessageID, closed.UserMessageID)
	require.True(t, closed.PlainReplyCommand())
	call := func(method, path, key string, body any) []byte {
		t.Helper()
		return titleListingHTTP(t, server, method, path, key, body, 200)
	}
	chatPath := workbenchChatBase + "/" + chat
	var page struct {
		Messages []projectedWorkbenchMessage
	}
	require.NoError(t, json.Unmarshal(call("GET", chatPath, "", nil), &page))
	separate := false
	for _, m := range page.Messages {
		if m.ID == turn.UserMessageID {
			separate = true
			require.Equal(t, aiworkbench.AuthorUser, m.Author)
			require.Nil(t, m.ListingTitle)
			require.Nil(t, m.ListingAdopted)
			require.False(t, m.ListingBound)
			require.True(t, m.ListingManualAllowed, "the merchant can explicitly select a product on this ordinary message")
		}
	}
	require.True(t, separate)
	path := chatPath + "/listing/messages/" + turn.UserMessageID
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID}
	var result, reopened messageListingView
	require.NoError(t, json.Unmarshal(call("POST", path, uuid.NewString(), bind), &result))
	require.Equal(t, item, result.ItemID)
	require.EqualValues(t, 3, result.SelectedProduct.BoundVersion)
	require.Empty(t, result.SourceID)
	require.Nil(t, result.Draft)
	require.NoError(t, json.Unmarshal(call("GET", path, "", nil), &reopened))
	require.Equal(t, result.ItemID, reopened.ItemID)
	require.Equal(t, result.SelectedProduct.BoundVersion, reopened.SelectedProduct.BoundVersion)
	writes, lookups, _ := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
}

func checkGapReadMemberChange(t *testing.T, app *aiWorkbenchApplication, server *httptest.Server, item, chat string) {
	t.Helper()
	original := app.agent.resolver
	reader := &observedGapRead{ownProductReader: app.agent.ownProducts}
	app.agent.ownProducts = reader
	defer func() { app.agent.resolver = original; app.agent.ownProducts = reader.ownProductReader }()
	var checks atomic.Int32
	app.agent.resolver = storeChoiceApprovalResolver(func(ctx context.Context, policy httproute.OrganizationAccessPolicy, in workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
		i, err := original.Resolve(ctx, policy, in)
		if err == nil && reader.read.Load() {
			checks.Add(1)
			i.EffectiveMemberID = "member-B-replacement"
		}
		return i, err
	})
	for _, query := range []string{"", "?conversationId=" + chat} {
		reader.read.Store(false)
		checks.Store(0)
		expected := http.StatusForbidden
		if query != "" {
			// Reading private chat state also verifies its original member.
			// For a replacement member this chat is not visible.
			expected = http.StatusNotFound
		}
		body := titleListingHTTP(t, server, "GET", workbenchSubjectBase+"/own_product/"+item+query, "", nil, expected)
		require.Positive(t, checks.Load(), "same actor/org but a different member after reading the item")
		require.NotContains(t, string(body), "contentFacts")
		require.NotContains(t, string(body), "gapWorkState")
	}
}

func readGapWorkState(t *testing.T, server *httptest.Server, want aiworkbench.Subject, chat, state string) {
	t.Helper()
	var got struct {
		Subject      aiworkbench.Subject
		GapWorkState string
	}
	path := workbenchSubjectBase + "/own_product/" + want.ID + "?conversationId=" + chat
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, "GET", path, "", nil, 200), &got))
	require.Equal(t, want, got.Subject)
	require.Equal(t, state, got.GapWorkState)
}

type priorUnconfirmedGap struct {
	subject  aiworkbench.Subject
	proposal string
}

// The last proposal is B; A's confirmed content is still with its Review
// owner. Neither reopening nor reading a page without A can change that.
func (f *titleToShopifyFixture) checkPendingGapInOlderChatPage(t *testing.T, server *httptest.Server, chat string, a aiworkbench.TaskSelection, aProposal string) priorUnconfirmedGap {
	t.Helper()
	path := workbenchChatBase + "/" + chat
	another, err := f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Synthetic product B", Description: "B's existing facts"}})
	require.NoError(t, err)
	b := a
	b.Subject = readGapSubject(t, server, another.ItemID, true, 0)
	readGapWorkState(t, server, b.Subject, chat, "clear")
	count := 2
	var plan struct{ ProposalID string }
	body := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &b, RequestedSellingPointsCount: &count}
	if f.goal != nil {
		wrong := body
		wrong.CompleteMissing = true
		wrong.ListingGoalMessageID = f.goal.id
		raw := titleListingHTTP(t, server, "POST", path+"/messages", uuid.NewString(), wrong, 404)
		require.NotContains(t, string(raw), a.Subject.ID)
	}
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, "POST", path+"/messages", uuid.NewString(), body, 200), &plan))
	require.NotEmpty(t, plan.ProposalID)
	require.NotEqual(t, aProposal, plan.ProposalID)
	var root struct {
		Proposals []struct{ ID string }
		Messages  []struct {
			ID       string
			Sequence uint64
		}
		Before string
	}
	fetch := func(query string) {
		t.Helper()
		root.Proposals = nil
		root.Messages = nil
		require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, "GET", path+query, "", nil, 200), &root))
		require.Len(t, root.Proposals, 1)
		require.Equal(t, plan.ProposalID, root.Proposals[0].ID)
	}
	var aMessage string
	require.NoError(t, f.ownerDB.Raw("SELECT source_user_message_id::text FROM ai_workbench.execution_proposals WHERE id=?", aProposal).Scan(&aMessage).Error)
	require.NotEmpty(t, aMessage)
	containsA := func() bool {
		for _, m := range root.Messages {
			if m.ID == aMessage {
				return true
			}
		}
		return false
	}
	fetch("?limit=2")
	require.NotEmpty(t, root.Before, "A has scrolled off the visible page")
	require.False(t, containsA())
	fetch("?limit=2&before=" + root.Before)
	require.True(t, containsA(), "the older page must actually contain the hidden A origin")
	readGapWorkState(t, server, a.Subject, chat, "outstanding")
	fetch("")
	readGapWorkState(t, server, a.Subject, chat, "outstanding")
	readGapWorkState(t, server, b.Subject, chat, "outstanding")
	// The browser can be stale; the original /messages handler must check
	// the selected A and current Review, not allow a newer proposal for B to mask it.
	titleListingHTTP(t, server, "POST", path+"/messages", uuid.NewString(), workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &a, RequestedSellingPointsCount: &count, CompleteMissing: true}, 409)
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
	require.NoError(t, err)
	require.Equal(t, 200, code, string(raw))
	var other struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(raw, &other))
	require.NotEmpty(t, other.Conversation.ID)
	readGapWorkState(t, server, a.Subject, other.Conversation.ID, "clear")

	denied, raw, err := acquisitionHTTPRequest(server, "GET", workbenchSubjectBase+"/own_product/"+a.Subject.ID+"?conversationId="+uuid.NewString(), "admin", "B", "", "")
	require.NoError(t, err)
	if denied == 200 {
		var state struct{ GapWorkState string }
		require.NoError(t, json.Unmarshal(raw, &state))
		require.Equal(t, "unverified", state.GapWorkState)
	} else {
		require.Contains(t, []int{403, 404}, denied, string(raw))
		require.NotContains(t, string(raw), "contentFacts")
	}
	require.NotContains(t, string(raw), `"clear"`)
	denied, raw, err = acquisitionHTTPRequest(server, "GET", workbenchSubjectBase+"/own_product/"+a.Subject.ID+"?conversationId="+chat, "admin2", "A", "", "")
	require.NoError(t, err)
	require.Contains(t, []int{403, 404, 503}, denied, string(raw))
	require.NotContains(t, string(raw), "contentFacts")
	require.NotContains(t, string(raw), `"clear"`)
	return priorUnconfirmedGap{subject: b.Subject, proposal: plan.ProposalID}
}

// Shared by the original adopted-description draft and the ordinary goal tests.
// The simulated shop deliberately loses the write ACK; the reopened original
// message must own the same DRAFT receipt and must not dispatch twice.
func (f *titleToShopifyFixture) confirmSyntheticGoalDraft(t *testing.T, server *httptest.Server, path string, transferred messageListingView, target record.TargetInput) firstShopifyDraftInput {
	t.Helper()
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		return titleListingHTTP(t, server, method, path, key, body, status)
	}
	missingPrice := target
	incomplete := *target.Shopify
	incomplete.Prices = []string{"12.50", ""}
	missingPrice.Shopify = &incomplete
	call("POST", path+"/target", uuid.NewString(), missingPrice, 400)
	var saved messageListingView
	require.NoError(t, json.Unmarshal(call("POST", path+"/target", uuid.NewString(), target, 200), &saved))
	require.NotEmpty(t, saved.TargetID)
	plan := preparation.UploadPlanInput{PreparationID: transferred.PreparationID, ExpectedRevision: 1, StoreID: target.StoreID, SourceIDs: []string{transferred.SourceID}, Rule: "standard", PublicationMode: "platform_draft"}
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
	if f.goal != nil {
		for _, step := range []string{"publish", "continue-publication"} {
			call("POST", path+"/"+step, uuid.NewString(), map[string]any{}, 404)
		}
		require.Zero(t, f.shop.publishes+f.shop.activates)
	}
	return sent
}
