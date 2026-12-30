package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type syntheticListingGoal struct {
	id, selection, sellingPointChild string
}

const syntheticGoalText = "把这款商品准备好并刊登到 Shopify"

// The acquisition fixture connects to a loopback-only published port. PostgreSQL
// sees its own private address when running on a container bridge.
func checkGoalFixtureTarget(t *testing.T, target workstore.ChatTurnTarget) {
	t.Helper()
	require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", target.Database)
	address := net.ParseIP(target.Address)
	require.True(t, address != nil && (address.IsLoopback() || address.IsPrivate()))
}

func installSyntheticGoal(t *testing.T, ctx context.Context, owner, runtime *gorm.DB) {
	t.Helper()
	var target workstore.ChatTurnTarget
	require.NoError(t, owner.Raw("SELECT current_database() AS database, host(inet_server_addr()) AS address, inet_server_port() AS port").Scan(&target).Error)
	checkGoalFixtureTarget(t, target)
	require.NoError(t, workstore.InstallMessageListingGoalSelections(ctx, owner, "ai_workbench_runtime", target))
	require.NoError(t, workstore.VerifyMessageListingGoalSelections(ctx, runtime))
}

type syntheticGoalView struct {
	Selected, MainImageApproved bool
	ItemID, StoreID             string
	ItemVersion                 uint64
	ChildMessageIDs             []string
}

func readSyntheticGoal(t *testing.T, s *httptest.Server, path string) syntheticGoalView {
	t.Helper()
	var v syntheticGoalView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path, "", nil, 200), &v))
	return v
}
func (f *titleToShopifyFixture) startSyntheticGoal(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server, chatID string, selected aiworkbench.TaskSelection) *syntheticListingGoal {
	t.Helper()
	if strings.Contains(t.Name(), "/research-goal/") {
		return f.startResearchGoal(t, a, s, chatID, selected.Subject.ID)
	}
	chat := workbenchChatBase + "/" + chatID
	var other, manualID, id, assistant string
	t.Run("structured-model", func(mt *testing.T) {
		testProductAgentOwnersWithFixtures(mt, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
			plainReply: true,
			transport: func(mt *testing.T, calls *atomic.Int32) http.RoundTripper {
				return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
					var body struct {
						Messages []aicapability.PlainReplyMessage
						Format   json.RawMessage `json:"response_format"`
					}
					if e := json.NewDecoder(req.Body).Decode(&body); e != nil {
						return nil, e
					}
					if len(body.Messages) < 2 || req.URL.Path != "/v1/chat/completions" {
						return nil, fmt.Errorf("unexpected synthetic request")
					}
					require.JSONEq(mt, aicapability.PlainReplyFormat, string(body.Format))
					calls.Add(1)
					latest := body.Messages[len(body.Messages)-1]
					require.Equal(mt, "user", latest.Role)
					raw, e := json.Marshal(map[string]any{"answer": "Choose your saved product and store.", "listingRequest": latest.Content == syntheticGoalText, "revisionHint": "none"})
					if e != nil {
						return nil, e
					}
					r := httptest.NewRecorder()
					r.Header().Set("Content-Type", "application/json")
					_, e = fmt.Fprintf(r, `{"id":"fixture","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, aicapability.SingleImageMiniModel, raw)
					return r.Result(), e
				})
			},
			exercise: func(mt *testing.T, _ context.Context, _ *acquisitionHTTPFixture, mini *aiWorkbenchApplication, _ *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
				// The existing Mini fixture supplies the isolated admitted text account,
				// in-process provider transport and model ledger while this original Chat's
				// actual planner, roles, metadata, commands, messages and service stay live.
				org, routes, executor, limits := a.plainReplyOrganizationID, a.plan.routes, a.plan.text, a.plan.agent.config.Limits
				a.plainReplyOrganizationID = mini.plainReplyOrganizationID
				a.plan.routes = mini.plan.routes
				a.plan.text = mini.plan.text
				a.plan.agent.config.Limits = mini.plan.agent.config.Limits
				defer func() {
					a.plainReplyOrganizationID = org
					a.plan.routes = routes
					a.plan.text = executor
					a.plan.agent.config.Limits = limits
				}()
				t := mt
				send := func(content string) (string, string) {
					t.Helper()
					var msg struct{ State, UserMessageID, AssistantMessageID string }
					key := uuid.NewString()
					body := map[string]string{"content": content, "plainReply": aiworkbench.PlainReplyVersion}
					raw := titleListingHTTP(t, s, "POST", chat+"/messages", key, body, 200)
					require.NoError(t, json.Unmarshal(raw, &msg))
					require.Equal(t, "COMPLETE", msg.State, string(raw))
					require.NotEmpty(t, msg.UserMessageID)
					require.NotEmpty(t, msg.AssistantMessageID)
					require.JSONEq(t, string(raw), string(titleListingHTTP(t, s, "GET", chat+"/plain-replies/"+key, "", nil, 200)))
					return msg.UserMessageID, msg.AssistantMessageID
				}
				other, _ = send("Which store currencies are supported?")
				manualID, _ = send(syntheticGoalText)
				id, assistant = send(syntheticGoalText)
				require.EqualValues(t, 3, calls.Load())
				require.Zero(t, plans.Load())
			},
		})
	})
	require.NotEmpty(t, id)
	selection := func(mid string) string { return chat + "/listing/goals/" + mid + "/selection" }
	chosen := map[string]string{"itemId": selected.Subject.ID, "storeId": f.shop.binding.StoreID}
	for _, invalid := range []string{other, assistant} {
		titleListingHTTP(t, s, "POST", selection(invalid), uuid.NewString(), chosen, 404)
	}
	require.False(t, readSyntheticGoal(t, s, selection(id)).Selected)
	// An existing hint is only a suggestion, not a persisted choice. Explicit legacy
	// manual selection on its own earlier message remains compatible.
	require.False(t, readSyntheticGoal(t, s, selection(manualID)).Selected)
	titleListingHTTP(t, s, "POST", chat+"/listing/messages/"+manualID, uuid.NewString(), chosen, 200)
	// The same installed new schema must not filter delivery actions on a manually bound hint.
	titleListingHTTP(t, s, "POST", chat+"/listing/messages/"+manualID+"/delivery-check", "", map[string]string{"unexpected": "invalid"}, 400)
	key := uuid.NewString()
	raw := titleListingHTTP(t, s, "POST", selection(id), key, chosen, 200)
	require.JSONEq(t, string(raw), string(titleListingHTTP(t, s, "POST", selection(id), key, chosen, 200)))
	titleListingHTTP(t, s, "POST", selection(id), uuid.NewString(), chosen, 409)
	titleListingHTTP(t, s, "POST", chat+"/listing/messages/"+id, uuid.NewString(), chosen, 409)
	v := readSyntheticGoal(t, s, selection(id))
	require.True(t, v.Selected)
	require.EqualValues(t, 1, v.ItemVersion)
	require.Equal(t, chosen["itemId"], v.ItemID)
	require.Equal(t, chosen["storeId"], v.StoreID)
	require.False(t, v.MainImageApproved)
	require.Empty(t, v.ChildMessageIDs)
	var state struct {
		Messages []struct {
			ID                  string
			ListingGoalSelected bool
		}
	}
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", chat, "", nil, 200), &state))
	seen := false
	for _, m := range state.Messages {
		if m.ListingGoalSelected {
			require.Equal(t, id, m.ID)
			seen = true
		}
	}
	require.True(t, seen)
	// Read receipt and negative grants must never generate another answer or reveal the saved selection.
	denied := func(server *httptest.Server, code int) {
		t.Helper()
		raw := titleListingHTTP(t, server, "GET", selection(id), "", nil, code)
		require.NotContains(t, string(raw), chosen["itemId"])
		require.NotContains(t, string(raw), chosen["storeId"])
	}
	f.shop.readDenied.Store(true)
	denied(s, 404)
	f.shop.readDenied.Store(false)
	f.snapshots.headUnknown.Store(true)
	denied(s, 409)
	f.snapshots.headUnknown.Store(false)
	checkGoalMemberReplacement(t, a, s, denied)
	return &syntheticListingGoal{id: id, selection: selection(id)}
}

func checkGoalMemberReplacement(t *testing.T, a *aiWorkbenchApplication, server *httptest.Server, denied func(*httptest.Server, int)) {
	t.Helper()
	original := a.agent.resolver
	replacement := storeChoiceApprovalResolver(func(ctx context.Context, policy httproute.OrganizationAccessPolicy, in workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
		i, err := original.Resolve(ctx, policy, in)
		if err == nil {
			i.EffectiveMemberID += "-replacement"
		}
		return i, err
	})
	a.agent.resolver = replacement
	defer func() { a.agent.resolver = original }()
	// A member change between route authentication and the live check
	// invalidates this request before any conversation can be loaded.
	denied(server, http.StatusForbidden)

	// After rejoining, both checks see the new member. The previous member's
	// conversation still must not be visible to the same user and organization.
	deps := routeAuthDependencies{workbenchVerifier: titleVerifier{}, organizationResolver: replacement, authorizer: a.agent.authorizer}
	rejoined := httptest.NewServer(buildCurrentApplicationHTTPServer(aiWorkbenchRoutes(a), deps).Handler)
	defer rejoined.Close()
	denied(rejoined, http.StatusNotFound)
}

func prepareGoalImages(t *testing.T, s *httptest.Server, key string, in preparation.TransferInput) messageListingView {
	t.Helper()
	var transfer preparation.TransferReceipt
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", listinghttp.ListingBasePath+"/transfer", key, in, 200), &transfer))
	var sources collection.Page[preparation.SourceItem]
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", listinghttp.ListingBasePath+"/"+transfer.Preparation.ID+"/sources", "", nil, 200), &sources))
	require.Len(t, sources.Items, 1)
	require.Equal(t, in.ItemIDs[0], sources.Items[0].CollectionItemID)
	return messageListingView{PreparationID: transfer.Preparation.ID, SourceID: sources.Items[0].ID}
}
func (g *syntheticListingGoal) notReadyForImages(t *testing.T, s *httptest.Server, chat, item, store string, version uint64) {
	t.Helper()
	v := readSyntheticGoal(t, s, g.selection)
	require.False(t, v.MainImageApproved)
	require.Equal(t, version, v.ItemVersion)
	titleListingHTTP(t, s, "POST", chat+"/listing/messages/"+g.id, uuid.NewString(), bindMessageListingInput{ItemID: item, StoreID: store, GoalItemVersion: &version}, 409)
}
func (f *titleToShopifyFixture) finishGoalBinding(t *testing.T, s *httptest.Server, chat, item, lastChild string, v uint64, prepared messageListingView, key string, in preparation.TransferInput) (string, messageListingView) {
	t.Helper()
	g := f.goal
	path := chat + "/listing/messages/" + g.id
	state := readSyntheticGoal(t, s, g.selection)
	require.True(t, state.MainImageApproved)
	require.Equal(t, v, state.ItemVersion)
	require.Len(t, state.ChildMessageIDs, int(v-1))
	if lastChild != "" {
		require.Contains(t, state.ChildMessageIDs, lastChild)
	}
	require.NotContains(t, state.ChildMessageIDs, g.id)
	if v == 3 {
		require.NotEmpty(t, g.sellingPointChild)
		require.ElementsMatch(t, []string{g.sellingPointChild, lastChild}, state.ChildMessageIDs)
	}
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, GoalItemVersion: &v}
	stale := v + 1
	wrong := bind
	wrong.GoalItemVersion = &stale
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), wrong, 409)
	wrong = bind
	wrong.ItemID = uuid.NewString()
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), wrong, 409)
	var bound messageListingView
	freeze := uuid.NewString()
	raw := titleListingHTTP(t, s, "POST", path, freeze, bind, 200)
	require.NoError(t, json.Unmarshal(raw, &bound))
	require.Equal(t, v, bound.SelectedProduct.BoundVersion)
	require.JSONEq(t, string(raw), string(titleListingHTTP(t, s, "POST", path, freeze, bind, 200)))
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), bind, 409)
	var out messageListingView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", path+"/transfer", key, in, 200), &out))
	require.Equal(t, prepared.SourceID, out.SourceID)
	require.Equal(t, prepared.PreparationID, out.PreparationID)
	return path, out
}

func (f *titleToShopifyFixture) checkOptionalGoalDraft(t *testing.T, s *httptest.Server, chat, item string) {
	t.Helper()
	path := workbenchChatBase + "/" + chat
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	require.Empty(t, detail.Product.Description)
	require.Empty(t, detail.Product.SellingPoints)
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	in := preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}}
	key := uuid.NewString()
	current := prepareGoalImages(t, s, key, in)
	src, err := f.listing.Source(f.ctx, current.SourceID)
	require.NoError(t, err)
	version := detail.Item.Source.Version
	require.EqualValues(t, 1, version)
	f.goal.notReadyForImages(t, s, path, item, f.shop.binding.StoreID, version)
	titleListingHTTP(t, s, "POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"selection": map[string]any{"itemId": current.SourceID, "originalPublicationId": detail.Item.Source.PublicationID, "originalSnapshotVersion": "1", "effectiveCatalogVersion": "1", "targetPlatform": "product"},
		"images":    []asset.SourceImageChoice{{ID: src.Images[0].ID, Role: asset.RoleMain}},
	}, 200)
	inv, err := f.listing.Assets.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: version})
	require.NoError(t, err)
	require.Len(t, inv.Assets, 1)
	goalPath, current := f.finishGoalBinding(t, s, path, item, "", version, current, key, in)
	target := record.TargetInput{SourceID: current.SourceID, StoreID: f.shop.binding.StoreID, EffectiveVersion: version, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: []string{inv.Assets[0].ID}}}
	sent := f.confirmSyntheticGoalDraft(t, s, goalPath, current, target)
	require.Empty(t, sent.DescriptionHTML)
	require.Equal(t, detail.Product.Title, sent.Title)
	require.Zero(t, f.shop.publishes+f.shop.activates)
	if f.researchGoalRevoke != nil {
		// Explicitly match the final provider payload to the chosen owned SKU,
		// its approved inventory and the human-entered prices, not the same-name
		// research competitor (29.99 and its separate market image).
		require.Equal(t, item, src.Source.CollectionItemID)
		require.Equal(t, "own", src.Source.Source.Kind)
		require.Len(t, sent.Variants, 2)
		require.Equal(t, "12.50", sent.Variants[0].Price)
		require.Equal(t, "13.50", sent.Variants[1].Price)
		require.Equal(t, src.Images[0].URL, inv.Assets[0].URL)
		require.Len(t, sent.Files, 1)
		require.Equal(t, inv.Assets[0].URL, sent.Files[0].OriginalSource)
		require.NotContains(t, sent.Files[0].OriginalSource, "research-competitor-only.jpg")
	}
	if f.researchGoalRevoke != nil {
		f.researchGoalRevoke(false)
	}
	f.checkArchivedGoal(t, s, path, goalPath)
	if f.researchGoalRevoke != nil {
		f.researchGoalRevoke(true)
	}
}

// The draft is already confirmed and its acknowledgement recovered. None of these
// later operations is part of preparing a draft, even with a real receipt ID.
func (f *titleToShopifyFixture) checkDraftOnlyGoal(t *testing.T, s *httptest.Server, path string, saved messageListingView) {
	t.Helper()
	usage := firstDraftUsage(t, f.ownerDB, "B")
	stages := func() []string {
		t.Helper()
		var keys []string
		require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_stages").Where("message_id=?", f.goal.id).Order("kind").Pluck("request_key", &keys).Error)
		return keys
	}
	before := stages()
	require.NotEmpty(t, before)
	for _, step := range []string{"delivery-check", "delivery_repair", "delivery-recheck", "publish", "continue-publication", "resume-publication-preview", "resume-publication"} {
		var body any
		if step == "delivery-check" || step == "delivery_repair" || step == "publish" {
			body = map[string]string{"sourceId": saved.SourceID, "storeId": saved.StoreID, "receiptId": saved.Draft.ReceiptID}
		}
		titleListingHTTP(t, s, "POST", path+"/"+step, uuid.NewString(), body, 404)
	}
	require.Equal(t, before, stages())
	require.Equal(t, usage, firstDraftUsage(t, f.ownerDB, "B"))
	var checked messageListingView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path, "", nil, 200), &checked))
	require.Equal(t, saved.Draft, checked.Draft)
	writes, lookups, _ := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
	require.Zero(t, f.shop.additions+f.shop.publishes+f.shop.activates)
}

// Use the original message and the real Chat archive endpoint in a case where
// a description is still missing, so "already complete" cannot explain the refusal.
func (f *titleToShopifyFixture) checkArchivedGoal(t *testing.T, s *httptest.Server, chat, path string) {
	t.Helper()
	choice := readSyntheticGoal(t, s, f.goal.selection)
	var saved messageListingView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path, "", nil, 200), &saved))
	require.NotNil(t, saved.Draft)
	subject := readGapSubject(t, s, choice.ItemID, false, 0)
	var meta struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", chat, "", nil, 200), &meta))
	require.False(t, meta.Conversation.Archived)
	req, err := http.NewRequest("PATCH", s.URL+chat, strings.NewReader(`{"archived":true}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("X-Requested-Organization-ID", "B")
	req.Header.Set("If-Match", fmt.Sprint(meta.Conversation.MetadataRevision))
	resp, err := s.Client().Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&meta))
	require.True(t, meta.Conversation.Archived)

	usage := firstDraftUsage(t, f.ownerDB, "B")
	titleListingHTTP(t, s, "POST", f.goal.selection, uuid.NewString(), map[string]string{"itemId": choice.ItemID, "storeId": choice.StoreID}, 404)
	bind := bindMessageListingInput{ItemID: choice.ItemID, StoreID: choice.StoreID, GoalItemVersion: &choice.ItemVersion}
	require.Contains(t, string(titleListingHTTP(t, s, "POST", path, uuid.NewString(), bind, 409)), "CONVERSATION_ARCHIVED")
	selected := aiworkbench.TaskSelection{Subject: subject, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
	body := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, PrepareProductContent: true, CompleteMissing: true, ListingGoalMessageID: f.goal.id}
	raw := titleListingHTTP(t, s, "POST", chat+"/messages", uuid.NewString(), body, 404)
	require.Contains(t, string(raw), `"messageAccepted":false`)

	require.Equal(t, choice, readSyntheticGoal(t, s, f.goal.selection))
	var after messageListingView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path, "", nil, 200), &after))
	require.Equal(t, saved.Draft, after.Draft)
	var reread struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", chat, "", nil, 200), &reread))
	require.Equal(t, meta.Conversation.NextSequence, reread.Conversation.NextSequence)
	require.Equal(t, usage, firstDraftUsage(t, f.ownerDB, "B"))
	writes, lookups, _ := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
	require.Zero(t, f.shop.additions+f.shop.publishes+f.shop.activates)
}
