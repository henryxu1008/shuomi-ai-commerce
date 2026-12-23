package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/assetpublication"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/objectstore"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func installGoalEditFixtureSchema(t *testing.T, ctx context.Context, owner, runtime *gorm.DB) {
	t.Helper()
	var dest workstore.ChatTurnTarget
	require.NoError(t, owner.Raw("SELECT current_database() AS database, host(inet_server_addr()) AS address, inet_server_port() AS port").Scan(&dest).Error)
	require.Equal(t, "127.0.0.1", dest.Address)
	require.True(t, strings.HasPrefix(dest.Database, "issue398_http_"))
	require.NoError(t, workstore.InstallMessageListingGoalImageActions(ctx, owner, "ai_workbench_runtime", dest))
	require.NoError(t, workstore.VerifyMessageListingGoalImageActions(ctx, runtime))
}

type goalEditWorkflow struct {
	imageagent.WorkflowClient
	submissions atomic.Int32
	start       imageagent.WorkflowStart
	approve     func(context.Context, imageagent.ApproveResultsCommand) error
}

func (w *goalEditWorkflow) StartManual(_ context.Context, in imageagent.WorkflowStart) error {
	w.submissions.Add(1)
	w.start = in
	return nil
}

type goalEditView struct {
	State, Reason, RequestKey string
	ItemVersion               uint64
	Originals, Options        []struct{ ID, Label, URL string }
	Quote                     *struct {
		RunID, PlanDigest, QuoteDigest string
		PlanRevision                   int64
		MaxPoints                      int64
	}
	Review map[string]any
}

func goalImageFixtureQuote(t *testing.T) publicImagePlanningTestQuotes {
	t.Helper()
	conn := aicapability.ScopedCommandID("uc-", "fixture-main-image", credential.PlatformOwner, "admin", "flare")
	route := imageagent.ImageRouteSelection{BindingID: routeconfig.PlatformGRSaiProductImageBinding, RevisionID: strings.Repeat("b", 64)}
	price := "fixture-single-edit-tariff"
	m := imageagent.GenerationProviderMetadata{Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		BillingMode: aicapability.ModelPlatformPoints, ConnectionID: conn, ConfiguredMaximumReferences: 3, RouteReference: routeconfig.PlatformGRSaiProductImageRouteReference(conn),
		CredentialReference: "fixture-synthetic", ConfigurationVersion: route.RevisionID, PromptVersion: imageagent.ImageSetSchema, PriceVersion: price, Points: 13_000_000,
		Billing: imageagent.ImageBilling{OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: price, FXVersion: "fixture-cny", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: aicapability.GRSaiFlareProductImageModel, Channel: aicapability.GRSaiPlatformImageChannel, UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}}, BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol, UsageBound: aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1}}}
	q := m.ImageQuote()
	require.True(t, q.Valid())
	require.True(t, q.AllowsProductImageSlotReferences())
	return publicImagePlanningTestQuotes{options: []imageagent.ImageGenerationOption{{Points: q.Points, Ability: "editing", Model: q.Model, Provider: q.Provider, Route: &route, UnitVersion: aicapability.AIPointMicrounitV1}}, quotes: map[imageagent.ImageRouteSelection]imageagent.ImageGenerationQuote{route: q}}
}
func (f *titleToShopifyFixture) checkGoalMainImage(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server, chat, item string) {
	t.Helper()
	owner := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	auth := titleListingAuth{owner}
	reviews, ok := a.agent.reviewLookup.(review.AppliedPublicationLookup)
	require.True(t, ok)
	own := listingapp.OwnProductImageSources{Items: f.collections, Authorization: auth, Products: imageapp.EffectiveImageProductReader{Snapshots: f.snapshots, Applied: reviews}}
	supply := listingapp.ImageSetSources{Permission: preparation.PermissionManage, ExecutionSources: f.listing.Sources, ExecutionAuthorization: auth, Products: f.listing.Products}
	readSupply := supply
	readSupply.Permission = preparation.PermissionRead
	readers := imageapp.ImageSetSourceRouter{OwnProduct: own, Supply: readSupply}
	writers := readers
	writers.Supply = supply
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	pics := detail.Product.Images
	require.NotEmpty(t, pics)
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 1024, 1024))))
	original := raw.Bytes()
	allowedURL := map[string]bool{}
	for _, img := range pics {
		allowedURL[img.URL] = true
	}
	// Pause the original read inside the real preparation owner, after its
	// durable claim but before the run exists, to emulate an unacknowledged
	// first tab. Other tabs must only inspect the original receipt.
	held := make(chan struct{})
	advance := make(chan struct{})
	var once, release sync.Once
	var hold atomic.Bool
	resume := func() { release.Do(func() { close(advance) }) }
	t.Cleanup(resume)
	reader := func(ctx context.Context, in imageagent.AuthorizedAsset, _ int64) ([]byte, error) {
		if !allowedURL[in.URL] {
			return nil, imageagent.ErrIdentityRequired
		}
		if hold.Load() {
			once.Do(func() { close(held) })
			select {
			case <-advance:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return original, nil
	}
	contexts, err := imageapp.NewImageSetContextReader(writers, listingapp.ImageSetTargetRules{}, reader, 4<<20)
	require.NoError(t, err)
	config, err := configstore.New(f.ownerDB)
	require.NoError(t, err)
	scope := agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}
	cmd := func(op string, exp uint64) agentconfig.Command {
		return agentconfig.Command{Scope: scope, Key: uuid.NewString(), AgentID: agentconfig.ImageAgentID, Operation: op, Expected: exp}
	}
	enable := cmd("enable", 0)
	enable.Absent = true
	_, err = config.Execute(f.ctx, enable)
	require.NoError(t, err)
	c := cmd("create-template", 0)
	c.Input = agentconfig.TemplateInput{Name: "Main and overview", TargetPlatform: "product", Image: &agentconfig.SetTemplate{Schema: agentconfig.ImageParameterSchema, Mode: "standard", ShareOriginals: true, Background: "white", Language: "en", Carousel: []agentconfig.ContentTask{{ID: "main", Purpose: "product_identity"}}, Detail: []agentconfig.ContentTask{{ID: "overview", Purpose: "product_overview"}}}}
	created, err := config.Execute(f.ctx, c)
	require.NoError(t, err)
	def := cmd("default", 1)
	def.Default = &agentconfig.TemplateRef{TemplateID: created.TemplateID, Revision: "1"}
	_, err = config.Execute(f.ctx, def)
	require.NoError(t, err)
	capacity, _ := imageapp.NewConfigurationCapacity(8)
	require.NoError(t, imagestore.AutoMigrateOrganizationScope(f.ownerDB))
	repo := imagestore.NewOrganizationRepository(f.ownerDB)
	transport := &goalEditWorkflow{}
	quotes := goalImageFixtureQuote(t)
	makeService := func(points int64) *imageagent.Service {
		t.Helper()
		service, err := imageagent.NewService(repo, transport, closedImageSetCatalog{}, imageagent.WithOrganizationScope(), imageagent.WithImageSetDependencies(imageagent.ImageSetDependencies{PlatformDefaultEnabled: true, Contexts: contexts, Configuration: config, ConfigurationCapacity: capacity, Quotes: quotes, HardLimits: agentconfig.ImageRunLimits{UnitVersion: aicapability.AIPointMicrounitV1, Images: 5, Points: points, ElapsedSeconds: 3600}}))
		require.NoError(t, err)
		return service
	}
	service := makeService(26_000_000)
	assets, err := assetstore.NewRepository(f.ownerDB)
	require.NoError(t, err)
	objects := newChain1ObjectStore()
	artifacts, err := objectstore.NewDurableArtifactStore(objects, objectstore.DurableArtifactStoreConfig{MaxArtifactBytes: 4 << 20, OperationTimeout: time.Second})
	require.NoError(t, err)
	candidates, err := assetpublication.NewImageSetCandidateReader(repo, repo.(imageagent.GenerationFactRepository), repo.(assetpublication.ImageMaterializationReader), artifacts)
	require.NoError(t, err)
	target := imageapp.ImageSetMaterialTargetResolver{ReadBytes: reader, ReadGeneratedBytes: imageapp.GeneratedMaterialReader{PublicBase: "https://cdn.example.test", Objects: objects}.Read}
	selections, err := asset.NewImageSetService(imageapp.ImageSetSourceSelectionReader{Sources: writers}, assets, assets.(asset.ImageSetInventoryReader), assets.(asset.ApprovalCommitReader), candidates, target)
	require.NoError(t, err)
	images := &fullImageApplication{selections: selections, service: service, readSources: readers, contexts: contexts, capacity: capacity, configuration: config, memberConfiguration: config, memberSettingsAccess: func(ctx context.Context, s collection.Scope) error {
		return auth.AuthorizeExecution(ctx, s, preparation.PermissionManage)
	}, platformDefaultEnabled: true, quotes: quotes, inventories: assets.(asset.ImageSetInventoryReader), approvals: assets.(asset.ApprovalCommitReader), publicURLs: objects}
	a.messageListings.contentImages = images
	a.attachGoalOriginals(readers, "")
	if f.mixedImages != nil {
		*f.mixedImages = *images
		f.listing.Approvals.WithUploadedOriginals(nil, f.imageSources.RequireCurrentUploadedOriginal)
		f.checkMixedCarousel(t, s, chat, item, images, transport, repo, objects, original)
		return
	}
	path := workbenchChatBase + "/" + chat + "/listing/goals/" + f.goal.id + "/image/"
	read := func() goalEditView {
		t.Helper()
		var v goalEditView
		require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path+"status", "", nil, 200), &v))
		return v
	}
	if strings.Contains(t.Name(), "/capacity/image-edit/") {
		f.checkGoalImageCapacity(t, s, path, item, detail.Item.Source, read, transport, allowedURL, func() {
			finishGoalEditWorker(t, f.ctx, transport, repo, f.ownerDB, objects, original, selections)
		})
		return
	}
	state := read()
	require.Equal(t, "choose", state.State, state.Reason)
	direct := directPhotoView(t, s, path)
	require.Equal(t, "originals", direct.State, direct.Reason)
	require.NotEmpty(t, direct.Originals)
	require.NotEmpty(t, state.Originals)
	require.Len(t, state.Options, 1)
	require.EqualValues(t, 1, state.ItemVersion)
	chosen := state.Originals[0].ID
	opt := state.Options[0].ID
	body := map[string]any{"itemVersion": 1, "originalId": chosen, "optionId": opt}
	var n int64
	require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_goal_image_actions").Count(&n).Error)
	require.Zero(t, n)
	require.Zero(t, transport.submissions.Load())
	f.shop.readDenied.Store(true)
	denied := titleListingHTTP(t, s, "GET", path+"status", "", nil, 404)
	require.NotContains(t, string(denied), chosen)
	f.shop.readDenied.Store(false)
	f.snapshots.headUnknown.Store(true)
	titleListingHTTP(t, s, "GET", path+"status", "", nil, 409)
	f.snapshots.headUnknown.Store(false)
	onlyGeneration := goalImageFixtureQuote(t)
	onlyGeneration.options[0].Ability = "generation"
	images.quotes = onlyGeneration
	require.Equal(t, "blocked", read().State)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), body, 409)
	images.quotes = quotes
	images.service = makeService(quotes.options[0].Points - 1)
	require.Equal(t, "blocked", read().State)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), body, 409)
	images.service = service
	require.NoError(t, f.ownerDB.Table("listing_preparation_sources").Where("collection_item_id = ?", item).Count(&n).Error)
	require.Zero(t, n)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), map[string]any{"itemVersion": 1, "originalId": "unowned-image", "optionId": opt}, 404)
	require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_goal_image_actions").Count(&n).Error)
	require.Zero(t, n)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), map[string]any{"itemVersion": 1, "originalId": chosen, "optionId": opt, "sourceId": uuid.NewString()}, 400)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), map[string]any{"itemVersion": 99, "originalId": chosen, "optionId": opt}, 409)
	key := uuid.NewString()
	post := func(step, k string, body any) goalEditView {
		t.Helper()
		var v goalEditView
		out := titleListingHTTP(t, s, "POST", path+step, k, body, 200)
		require.NoError(t, json.Unmarshal(out, &v))
		return v
	}
	hold.Store(true)
	type pendingResponse struct {
		code int
		raw  []byte
		err  error
	}
	initial := make(chan pendingResponse, 1)
	payload := string(mustEncodeGoalFixture(t, body))
	go func() {
		c, b, e := acquisitionHTTPRequest(s, "POST", path+"prepare", "admin", "B", key, payload)
		initial <- pendingResponse{c, b, e}
	}()
	select {
	case <-held:
	case unexpected := <-initial:
		t.Fatalf("expected live preparation to read its original, got %d: %s (%v)", unexpected.code, unexpected.raw, unexpected.err)
	case <-time.After(10 * time.Second):
		t.Fatal("timed out observing pending preparation")
	}
	func() {
		defer resume()
		pending := read()
		require.Equal(t, "unknown", pending.State)
		require.Equal(t, key, pending.RequestKey)
		require.Equal(t, "editing", directPhotoView(t, s, path).State)
		titleListingHTTP(t, s, "POST", path+"adopt-original", uuid.NewString(), directSelection(direct), 409)
		require.Equal(t, pending, post("prepare", key, body))
		titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), body, 409)
		require.Zero(t, transport.submissions.Load())
	}()
	first := <-initial
	require.NoError(t, first.err)
	require.Equal(t, 200, first.code, string(first.raw))
	quoted := post("prepare", key, body)
	require.Equal(t, "quote", quoted.State, quoted.Reason)
	require.NotNil(t, quoted.Quote)
	require.NotZero(t, quoted.Quote.MaxPoints)
	require.Equal(t, quoted.Quote, read().Quote)
	require.Zero(t, transport.submissions.Load())
	q := quoted.Quote
	confirm := map[string]any{"itemVersion": 1, "runId": q.RunID, "planRevision": q.PlanRevision, "planDigest": q.PlanDigest, "quoteDigest": q.QuoteDigest}
	badConfirm := map[string]any{"itemVersion": 1, "runId": q.RunID, "planRevision": q.PlanRevision, "planDigest": q.PlanDigest, "quoteDigest": strings.Repeat("0", 64)}
	titleListingHTTP(t, s, "POST", path+"confirm", uuid.NewString(), badConfirm, 409)
	require.Zero(t, transport.submissions.Load())
	ck := raceGoalImageConfirm(t, s, path+"confirm", confirm)
	// Forget the first response and recover using its original key only.
	acknowledged := post("confirm", ck, confirm)
	require.Equal(t, "processing", acknowledged.State, acknowledged.Reason)
	require.EqualValues(t, 1, transport.submissions.Load())
	require.Equal(t, q.RunID, transport.start.Run.ID)
	require.Len(t, transport.start.Plan.Slots, 1)
	slot := transport.start.Plan.Slots[0]
	require.Equal(t, imageagent.SlotRoleMain, slot.Role)
	require.Equal(t, []string{chosen}, slot.SourceAssetIDs)
	set := transport.start.Plan.Set
	require.NotNil(t, set)
	require.Equal(t, imageagent.ImageSourceListing, set.Source.ContextKind)
	require.Equal(t, detail.Item.Source.PublicationID, set.Source.OriginalPublicationID)
	require.Equal(t, detail.Item.Source.ProductKey, set.Source.ProductID)
	require.EqualValues(t, 1, set.Source.EffectiveVersion)
	hash := sha256.Sum256(original)
	require.Contains(t, string(mustEncodeGoalFixture(t, transport.start.Plan)), hex.EncodeToString(hash[:]))
	f.goal.notReadyForImages(t, s, workbenchChatBase+"/"+chat, item, f.shop.binding.StoreID, 1)
	require.Zero(t, f.shop.publishes+f.shop.activates)
	writes, _, _ := f.shop.firstDraft.provider.outcome()
	require.Zero(t, writes)
	// The secondary photo is already approved by its normal business owner.
	// Filling the missing first position must not overwrite that decision.
	sid := set.Source.OperationID
	src, err := f.listing.Source(f.ctx, sid)
	require.NoError(t, err)
	require.NotEmpty(t, src.Images)
	gallery := src.Images[len(src.Images)-1]
	titleListingHTTP(t, s, "POST", listinghttp.ListingBasePath+"/images/approve", uuid.NewString(), map[string]any{
		"selection": map[string]any{"itemId": sid, "originalPublicationId": detail.Item.Source.PublicationID, "originalSnapshotVersion": "1", "effectiveCatalogVersion": "1", "targetPlatform": "product"},
		"images":    []asset.SourceImageChoice{{ID: gallery.ID, Role: asset.RoleGallery}},
	}, 200)
	invscope := asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}
	before, err := f.listing.Assets.GetApprovedInventory(f.ctx, invscope)
	require.NoError(t, err)
	require.Len(t, before.Assets, 1)
	require.Equal(t, asset.RoleGallery, before.Assets[0].Role)
	generated := finishGoalEditWorker(t, f.ctx, transport, repo, f.ownerDB, objects, original, selections)
	ready := read()
	require.Equal(t, "review", ready.State, ready.Reason)
	require.Equal(t, q.RunID, ready.Review["runId"])
	url, ok := ready.Review["url"].(string)
	require.True(t, ok)
	require.NotEmpty(t, url)
	f.goal.notReadyForImages(t, s, workbenchChatBase+"/"+chat, item, f.shop.binding.StoreID, 1)
	approve := map[string]any{}
	for k, v := range ready.Review {
		if k != "url" {
			approve[k] = v
		}
	}
	ak, ok := approve["actionId"].(string)
	require.True(t, ok)
	titleListingHTTP(t, s, "POST", path+"approve", uuid.NewString(), approve, 409)
	require.Equal(t, "approved", post("approve", ak, approve).State)
	require.Equal(t, "approved", read().State)
	require.Equal(t, "approved", post("approve", ak, approve).State)
	titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), body, 409)
	inv, err := f.listing.Assets.GetApprovedInventory(f.ctx, invscope)
	require.NoError(t, err)
	require.Len(t, inv.Assets, 2)
	var main, retained asset.ApprovedAsset
	for _, a := range inv.Assets {
		switch a.Role {
		case asset.RoleMain:
			main = a
		case asset.RoleGallery:
			retained = a
		}
	}
	require.Equal(t, q.RunID, main.RunID)
	require.Equal(t, url, main.URL)
	require.NotNil(t, main.GenerationEvidence)
	bytesHash := sha256.Sum256(generated)
	require.Equal(t, hex.EncodeToString(bytesHash[:]), main.GenerationEvidence.ArtifactHash)
	require.NotEmpty(t, main.GenerationEvidence.SettlementProofDigest)
	require.Equal(t, before.Assets[0].URL, retained.URL)
	require.Equal(t, before.Assets[0].SourceAssetID, retained.SourceAssetID)
	require.Equal(t, before.Assets[0].SourceApproval, retained.SourceApproval)
	// The inherited transfer comes from this message; the browser never supplies its ID.
	goalPath := workbenchChatBase + "/" + chat + "/listing/messages/" + f.goal.id
	version := uint64(1)
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, GoalItemVersion: &version}
	var bound, reopened messageListingView
	bk := uuid.NewString()
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", goalPath, bk, bind, 200), &bound))
	require.Equal(t, sid, bound.SourceID)
	require.NotEmpty(t, bound.PreparationID)
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", goalPath, "", nil, 200), &reopened))
	require.Equal(t, bound.SourceID, reopened.SourceID)
	require.Equal(t, bound.PreparationID, reopened.PreparationID)
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	titleListingHTTP(t, s, "POST", goalPath+"/transfer", uuid.NewString(), preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}}, 409)
	targetIn := record.TargetInput{SourceID: sid, StoreID: bound.StoreID, EffectiveVersion: 1, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: []string{main.ID, retained.ID}}}
	sent := f.confirmSyntheticGoalDraft(t, s, goalPath, bound, targetIn)
	require.Equal(t, "DRAFT", sent.Status)
	require.Len(t, sent.Files, 2)
	require.Equal(t, url, sent.Files[0].OriginalSource)
	require.Equal(t, retained.URL, sent.Files[1].OriginalSource)
	require.EqualValues(t, 1, transport.submissions.Load())
	require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_goal_image_actions").Count(&n).Error)
	require.EqualValues(t, 3, n)
	require.NoError(t, f.ownerDB.Table("listing_preparation_sources").Where("collection_item_id = ?", item).Count(&n).Error)
	require.EqualValues(t, 1, n)
	require.NoError(t, f.ownerDB.Table("listing_preparations").Where("source_batch_id = ?", batch.ID).Count(&n).Error)
	require.EqualValues(t, 1, n)

	t.Run("managed-choose-contract", func(t *testing.T) { f.checkManagedGoalImageContract(t, a, s, own, readers, original) })

}
func mustEncodeGoalFixture(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

// Two separate logical browser operations compete for one frozen quotation.
// Recovering the accepted key must never turn the other request into a write.
func raceGoalImageConfirm(t *testing.T, s *httptest.Server, path string, body any) string {
	t.Helper()
	type receipt struct {
		key  string
		code int
		raw  []byte
		err  error
	}
	ch := make(chan receipt, 2)
	begin := make(chan struct{})
	payload := string(mustEncodeGoalFixture(t, body))
	for range 2 {
		go func(k string) {
			<-begin
			c, r, e := acquisitionHTTPRequest(s, "POST", path, "admin", "B", k, payload)
			ch <- receipt{k, c, r, e}
		}(uuid.NewString())
	}
	close(begin)
	var codes []int
	var accepted string
	for range 2 {
		v := <-ch
		require.NoError(t, v.err)
		codes = append(codes, v.code)
		if v.code == 200 {
			accepted = v.key
		}
		if v.code != 200 && v.code != 409 {
			t.Errorf("unexpected %d: %s", v.code, v.raw)
		}
	}
	require.ElementsMatch(t, []int{200, 409}, codes)
	return accepted
}
