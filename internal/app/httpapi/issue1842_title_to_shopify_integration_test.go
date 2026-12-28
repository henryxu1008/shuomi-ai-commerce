package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const titleToShopifyTestName = "TestUnifiedSavedProductContentHTTPTitleToShopify"

func TestUnifiedSavedProductContentHTTPTitleToShopify(t *testing.T) {
	t.Run("0", func(t *testing.T) {
		testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
	})
	for _, fixture := range []string{"two-variant-draft", "grinder-draft", "channel-not-sent", "first-isolated-draft", "own-intake", "own-intake-inventory", "own-intake-inventory/delivery", "own-intake-inventory/delivery-lost", "own-intake-inventory/delivery-revoked", "own-intake-inventory/delivery-changed", "own-intake-inventory/delivery-shopify-web", "own-intake-inventory/delivery-shopify-web-recovery", "own-intake-inventory/delivery-shopify-web-lost", "own-intake-inventory/delivery-shopify-web-refused", "own-proposal"} {
		t.Run(fixture, func(t *testing.T) {
			if fixture == "own-proposal" {
				t.Run("to-draft/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				t.Run("to-draft/channel/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				t.Run("to-draft/temporal/0", func(t *testing.T) {
					if os.Getenv("CHAT_SHOPIFY_TEMPORAL_TEST") != "1" {
						t.Skip("set CHAT_SHOPIFY_TEMPORAL_TEST=1 to start an isolated Temporal container")
					}
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				for _, browser := range []string{"0", "first-confirm/0", "first-confirm-recovery/0", "continuous/0"} {
					t.Run("to-draft/browser/"+browser, func(t *testing.T) {
						if os.Getenv("CHAT_SHOPIFY_BROWSER_TEST") != "1" {
							t.Skip("set CHAT_SHOPIFY_BROWSER_TEST=1 for the isolated Next.js and Temporal test")
						}
						testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
					})
				}
				t.Run("gallery-storyboard/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				t.Run("gallery-proof/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				t.Run("frozen-output/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
			}
			if fixture == "first-isolated-draft" {
				t.Run("inventory-confirmed/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
				t.Run("inventory/0", func(t *testing.T) {
					testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
				})
			}
			t.Run("0", func(t *testing.T) {
				testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
			})
		})
	}
}

func TestUnifiedSavedProductContentHTTPDescriptionToShopify(t *testing.T) {
	for _, scenario := range []string{"0", "complete-gaps/0", "complete-gaps/natural-goal/0", "skip-points/natural-goal/0", "skip-all/natural-goal/0", "research-goal/skip-all/natural-goal/0", "image-edit/skip-all/natural-goal/0", "capacity/image-edit/skip-all/natural-goal/0", "direct-original/skip-all/natural-goal/0", "mixed-carousel/image-edit/skip-all/natural-goal/0"} {
		t.Run(scenario, func(t *testing.T) {
			// The ordinary PG suite may skip when no task-owned DSN exists;
			// explicit browser acceptance must fail instead of silently skipping.
			if strings.HasPrefix(scenario, "research-goal/") && os.Getenv("RESEARCH_LISTING_EDGE") == "1" {
				require.NotEmpty(t, os.Getenv("ISSUE398_TEST_DSN"), "research listing Edge requires task-owned PostgreSQL")
			}
			testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
		})
	}
}

func isDescriptionToShopifyFixture(t *testing.T) bool {
	return strings.HasPrefix(t.Name(), "TestUnifiedSavedProductContentHTTPDescriptionToShopify/") && !strings.HasSuffix(t.Name(), "/structured-model")
}

func isRetainedOwnListingFixture(t *testing.T) bool {
	return strings.HasPrefix(t.Name(), "TestRetainedFullCommerceGoalOnOriginalChat/")
}

func isTitleToShopifyFixture(t *testing.T) bool {
	return strings.HasPrefix(t.Name(), titleToShopifyTestName+"/") || isDescriptionToShopifyFixture(t)
}

type titleToShopifyFixture struct {
	directMedia   *collectionSourceMediaDependencies
	directPreview *protectedOriginalModule
	mixedImages   *fullImageApplication

	goal               *syntheticListingGoal
	researchGoalRevoke func(bool)
	ctx                context.Context
	ownerDB            *gorm.DB
	listing            *listingapp.Application
	worker             listingapp.OperationActivities
	collections        *collection.Service
	revocation         *revocableOwnProductReader
	snapshots          *titleListingSnapshots
	shop               *titleListingStore
	kernel             *titleListingKernel
	secondDraft        *secondShopifyDraftFixture
	imageSources       listingapp.SourceImageReader
}

type titleListingSnapshots struct {
	catalog.CompleteSnapshotReader
	headUnknown atomic.Bool
}

func (s *titleListingSnapshots) GetCurrentSnapshot(ctx context.Context, identity catalog.SnapshotIdentity) (catalog.PublishedSnapshot, error) {
	if s.headUnknown.Load() {
		return catalog.PublishedSnapshot{}, record.ErrNotReady
	}
	return s.CompleteSnapshotReader.GetCurrentSnapshot(ctx, identity)
}

func newTitleToShopifyFixture(t *testing.T, ctx context.Context, ownerDB *gorm.DB, chat *aiWorkbenchApplication, authDependencies routeAuthDependencies, policy *authz.ListingKitAuthorizer) *titleToShopifyFixture {
	t.Helper()
	for _, install := range []func(*gorm.DB) error{
		prepstore.InstallSchema, recordstore.InstallSchema, prepstore.InstallOperationSchema,
		prepstore.InstallUploadPlanSchema, effectsstore.InstallSchema, officialstore.InstallOfficialSchema,
	} {
		require.NoError(t, install(ownerDB))
	}
	_, err := shopifyguard.InstallIsolated(ctx, ownerDB)
	require.NoError(t, err)
	caps := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true, ShopifyChannelTrial: true}
	require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, ownerDB, caps))
	if strings.Contains(t.Name(), "/delivery") {
		require.NoError(t, ownerDB.Transaction(func(tx *gorm.DB) error {
			for _, table := range []string{"listing_submission_official_intents", "listing_submission_official_receipts"} {
				if err := tx.Exec("ALTER TABLE public." + table + " DROP CONSTRAINT " + table + "_kind_check, ADD CONSTRAINT " + table + "_kind_check CHECK(kind IN ('publish','image','global_create','shelf_on','shopify_release','shopify_request','shopify_activate','shopify_channel','shopify_repair'))").Error; err != nil {
					return err
				}
			}
			if err := effectsstore.InstallDeliveryConstraint(tx); err != nil {
				return err
			}
			if err := tx.Exec("ALTER TABLE public.listing_shopify_dispatches ADD COLUMN delivery_response_v1 jsonb; GRANT UPDATE(delivery_response_v1) ON public.listing_shopify_dispatches TO source_acquisition_runtime").Error; err != nil {
				return err
			}
			return tx.Exec("ALTER TABLE ai_workbench.message_listing_stages DROP CONSTRAINT message_listing_stages_kind_check, ADD CONSTRAINT message_listing_stages_kind_check CHECK(kind IN ('transfer','target','plan','draft','publish','delivery_repair'))").Error
		}))
	}
	var database string
	require.NoError(t, ownerDB.Raw("SELECT current_database()").Scan(&database).Error)
	// Only the task-owned fixture has this generated role and database.
	require.True(t, strings.HasPrefix(database, "issue398_http_"))
	open := func(role, password string) *gorm.DB {
		t.Helper()
		db, e := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+database+" user="+role+" password="+password), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(4)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	db := open(acquisitionstore.RuntimeRole, fmt.Sprintf("%x", sha256.Sum256([]byte(os.Getenv("ISSUE398_TEST_DSN")))))
	require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, db, caps))
	require.NoError(t, officialstore.VerifyShopifyChannelSchema(ctx, db))
	chatDB := open("ai_workbench_runtime", "chat808-fixture")
	collections, ok := chat.agent.ownProducts.(*collection.Service)
	require.True(t, ok)
	reviews, ok := chat.agent.reviewLookup.(review.Store)
	require.True(t, ok)
	snapshots := &titleListingSnapshots{CompleteSnapshotReader: chat.agent.snapshots}
	effective := listingapp.EffectiveProductReader{Snapshots: snapshots, Reviews: reviews}
	scope := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	authority := titleListingAuth{scope}
	binding := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, OrganizationID: scope.OrganizationID, StoreID: uuid.NewString(),
		StoreVersion: 1, ConnectionRevision: 1, Site: "shopify", ApplicationID: "gid://shopify/App/32", ApplicationRevision: "shopify-admin-2026-10",
		SupplierIdentityHash: collection.Digest("title-listing-shop"), ServiceExpiresAt: time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond),
		Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}}
	shop := &titleListingStore{binding: binding, window: storeapp.ShopifyChannelWindow{Channel: wire.OnlineStorePublication{
		PublicationID: "gid://shopify/Publication/77", ChannelID: "gid://shopify/Channel/88"}, Domain: "example.myshopify.com", ClosesAt: time.Now().UTC().Add(time.Hour)}}
	// The draft-only provider has no channel permissions. The end-to-end
	// case uses the same isolated Online Store as the manual intake cases.
	if isRetainedOwnListingFixture(t) || isDescriptionToShopifyFixture(t) || strings.Contains(t.Name(), "/first-isolated-draft/") || proposalToDraftFixture(t) && !proposalToChannelFixture(t) {
		installFirstShopifyDraftSchema(t, ctx, ownerDB)
		shop.firstDraft = newFirstShopifyDraftFixture(t, ctx, ownerDB, scope, false)
		if proposalToDraftFixture(t) {
			shop.firstDraft.provider.confirmed = true
		}
		shop.binding = shop.firstDraft.binding
		binding = shop.binding
	}
	var requestAuthority preparation.Authorizer = authority
	if shop.firstDraft != nil {
		requestAuthority, err = preparation.NewContextAuthorizer(&productReviewLiveOrganizationAccess{resolver: authDependencies.organizationResolver}, policy)
		require.NoError(t, err)
	}
	fixture := newTitleListingApplication(t, ctx, ownerDB, db, collections, snapshots, effective, authority, requestAuthority, shop)
	if shop.firstDraft != nil && !proposalToDraftFixture(t) && !isDescriptionToShopifyFixture(t) && !isRetainedOwnListingFixture(t) {
		secondScope := collection.Scope{OrganizationID: "A", ActorID: "admin2", MemberID: "member-A-admin2"}
		secondContext, cancel := context.WithTimeout(context.Background(), time.Minute)
		t.Cleanup(cancel)
		connected := newFirstShopifyDraftFixture(t, secondContext, ownerDB, secondScope, true)
		second := newTitleListingApplication(t, secondContext, ownerDB, db, collections, snapshots, effective,
			titleListingAuth{secondScope}, requestAuthority, &titleListingStore{binding: connected.binding, firstDraft: connected})
		server := httptest.NewServer(buildCurrentApplicationHTTPServer(second.routes(), authDependencies).Handler)
		t.Cleanup(server.Close)
		fixture.secondDraft = &secondShopifyDraftFixture{listing: second, server: server}
	}
	chat.scopes.reader.Store = func(_ context.Context, owner aiworkbench.Scope, store string) (aiworkbench.StoreScopeFacts, error) {
		if owner.OrganizationID != scope.OrganizationID || owner.ActorID != scope.ActorID || store != binding.StoreID || shop.readDenied.Load() {
			return aiworkbench.StoreScopeFacts{}, aiworkbench.ErrNotFound
		}
		return aiworkbench.StoreScopeFacts{ID: binding.StoreID, Name: "Isolated Online Store", Platform: "shopify", Version: uint64(binding.StoreVersion)}, nil
	}
	revocation := &revocableOwnProductReader{delegate: collections}
	chat.agent.ownProducts = revocation
	chat.listingReferences = true
	if strings.Contains(t.Name(), "/natural-goal/") {
		installSyntheticGoal(t, ctx, ownerDB, chatDB)
	}
	if strings.Contains(t.Name(), "/image-edit/") || strings.Contains(t.Name(), "/direct-original/") {
		installGoalEditFixtureSchema(t, ctx, ownerDB, chatDB)
	}
	chat.attachMessageListings(ctx, chatDB, collections, fixture.listing)
	require.NotNil(t, chat.messageListings)
	if strings.Contains(t.Name(), "/direct-original/") {
		fixture.installDirectPhotoReader(t, chat)
	}
	if strings.Contains(t.Name(), "/mixed-carousel/") {
		fixture.mixedImages = &fullImageApplication{}
	}
	fixture.revocation = revocation
	return fixture
}

func newTitleListingApplication(t *testing.T, ctx context.Context, ownerDB, db *gorm.DB, collections *collection.Service,
	snapshots *titleListingSnapshots, effective listingapp.EffectiveProductReader, authority titleListingAuth,
	requestAuthority preparation.Authorizer, shop *titleListingStore) *titleToShopifyFixture {
	t.Helper()
	prepRepo, err := prepstore.NewRepository(ctx, db)
	require.NoError(t, err)
	preparations, err := preparation.NewService(prepRepo, collections, requestAuthority)
	require.NoError(t, err)
	sources, err := preparation.NewSourceSelector(preparations, collections, prepRepo, snapshots)
	require.NoError(t, err)
	sources, err = sources.WithExecution(authority, collection.ExecutionOwnerAuthority{Authorization: authority})
	require.NoError(t, err)
	targets, err := recordstore.NewRepository(ctx, db)
	require.NoError(t, err)
	effects, err := effectsstore.NewOfficialEffectsRepository(t.Context(), db)
	require.NoError(t, err)
	kernel, err := submission.NewExecutionKernel(effects)
	require.NoError(t, err)
	channelKernel := &titleListingKernel{ExecutionKernel: kernel}
	official, err := officialstore.NewOfficialRepository(ctx, db)
	require.NoError(t, err)
	unused := titleListingUnused{}
	var inventory record.ApprovedAssetReader = titleListingAssets{}
	var approvals *asset.SourceApprovalService
	selections := listingapp.SourceImageReader{Sources: sources, Products: effective, Authorization: authority}
	if isChatOwnIntakeFixture(t) || isDescriptionToShopifyFixture(t) || isRetainedOwnListingFixture(t) {
		require.NoError(t, assetstore.InstallSourceApprovalSchema(ownerDB))
		inventory, approvals, err = composeSourceApprovals(ownerDB, selections)
		require.NoError(t, err)
	}
	uploader, err := listingapp.NewUploadService(listingapp.UploadDependencies{ShopifyInventoryReady: func(ctx context.Context) error { return officialstore.VerifyShopifyChannelSchema(ctx, db) }, Sources: sources, Products: effective, Assets: inventory, Rules: unused,
		Records: targets, Authorization: authority, Stores: unused, ShopifyStores: shop, Images: unused, Kernel: channelKernel, Intents: official, Receipts: official})
	require.NoError(t, err)
	service, err := listingapp.NewShopifyChannelPublicationService(uploader, shop, official)
	require.NoError(t, err)
	operationsRepo, err := prepstore.NewOperationRepository(ctx, db)
	require.NoError(t, err)
	operations, err := preparation.NewOperationService(preparations, collections, operationsRepo)
	require.NoError(t, err)
	var operationAuthority preparation.OperationExecutionAuthorizer = authority
	if shop.firstDraft != nil {
		operationAuthority = shop.firstDraft.operationAuthority
	}
	operations, err = operations.WithExecution(operationAuthority)
	require.NoError(t, err)
	plansRepo, err := prepstore.NewUploadPlanRepository(ctx, db)
	require.NoError(t, err)
	listing := &listingapp.Application{ShopifyChannel: service, ReadShopifyDraftContent: effective.AdoptedContent, Preparations: preparations, Sources: sources, Operations: operations, Authorization: requestAuthority,
		Products: effective, Records: targets, TargetMerchants: shop, Uploader: uploader, PublicationReceipts: official, Assets: inventory, Approvals: approvals}
	if shop.firstDraft != nil {
		listing.ShopifyStatus = &listingapp.ShopifyStatusService{Store: shop.firstDraft.access, Attempts: effects,
			Kernel: kernel, Intents: official, Resolutions: official, Records: targets, Assets: inventory}
	}
	listing.Targets, err = record.NewTargetService(record.TargetDependencies{ShopifyStores: shop, Sources: sources, Products: effective, Assets: inventory,
		Rules: unused, Records: targets, Images: unused, Authorizer: requestAuthority})
	require.NoError(t, err)
	listing.UploadPlans, err = preparation.NewUploadPlanService(requestAuthority, plansRepo, listingapp.UploadPlanInputs{Application: listing, Operations: plansRepo, ShopifyStore: shop})
	require.NoError(t, err)
	listing.Execution = listingapp.OperationApplication{Service: operations, Repository: operationsRepo, Starter: &titleListingOperationStarter{}}
	worker := listingapp.OperationActivities{Operations: operations, Repository: operationsRepo, Sources: sources, Products: effective, TargetMerchants: shop, Targets: targets, Uploader: uploader}
	return &titleToShopifyFixture{ctx: ctx, ownerDB: ownerDB, listing: listing, worker: worker, collections: collections, snapshots: snapshots, shop: shop, kernel: channelKernel, imageSources: selections}
}

func (f *titleToShopifyFixture) routes() []httproute.Descriptor {
	all := listinghttp.ListingRoutes(f.listing, (productReviewCapabilityBinder{}).Bind)
	var selected []httproute.Descriptor
	if f.mixedImages != nil {
		for _, route := range (fullImageModule{ownProduct: true, application: f.mixedImages, bind: (productReviewCapabilityBinder{now: time.Now}).Bind}).routes() {
			if route.Path == ownProductImageSetBase+"/sources" {
				selected = append(selected, route)
			}
		}
	}
	if f.directPreview != nil {
		selected = append(selected, f.directPreview.ownRoute())
	}
	for _, route := range collectionhttp.Routes(f.collections, (productReviewCapabilityBinder{}).Bind) {
		if route.Path == collectionhttp.BasePath+"/commands" || route.Path == collectionhttp.BasePath+"/media" ||
			(f.shop.firstDraft != nil && (route.Path == collectionhttp.BasePath+"/batches/:batch_id" || route.Path == collectionhttp.BasePath+"/items/:item_id")) {
			selected = append(selected, route)
		}
	}
	for _, r := range all {
		if r.Path == listinghttp.ListingBasePath+"/upload-plans/:plan_id/preview" ||
			r.Path == listinghttp.ListingBasePath+"/shopify-channel/preview" ||
			r.Path == listinghttp.ListingBasePath+"/target-rules" || r.Path == listinghttp.ListingBasePath+"/sources/:source_id/targets/:store_id" ||
			f.listing.Approvals != nil && r.Path == listinghttp.ListingBasePath+"/images/approve" {
			selected = append(selected, r)
		}
		if f.shop.firstDraft != nil {
			switch r.Path {
			case listinghttp.ListingBasePath + "/images/inventory", listinghttp.ListingBasePath + "/:preparation_id",
				listinghttp.ListingBasePath + "/sources/:source_id", listinghttp.ListingBasePath + "/records/:record_id",
				listinghttp.ListingBasePath + "/target-commands/:key", listinghttp.ListingBasePath + "/upload-plans/:plan_id":
				if r.Method == http.MethodGet || r.Path == listinghttp.ListingBasePath+"/images/inventory" {
					selected = append(selected, r)
				}
			case listinghttp.ListingBasePath + "/transfer", listinghttp.ListingBasePath + "/:preparation_id/sources", listinghttp.ListingBasePath + "/targets":
				selected = append(selected, r)
			case listinghttp.ListingBasePath + "/upload-plans", listinghttp.ListingBasePath + "/upload-plans/:plan_id/continue",
				listinghttp.ListingBasePath + "/upload-plans/:plan_id/commands/:key",
				listinghttp.ListingBasePath + "/sources/:source_id/publications/:store_id/status",
				listinghttp.ListingBasePath + "/sources/:source_id/publications/:store_id/status/:receipt_id":
				if r.Method == http.MethodPost || strings.Contains(r.Path, "/publications/") || strings.Contains(r.Path, "/commands/") {
					selected = append(selected, r)
				}
			}
		}
	}
	return selected
}

func titleListingHTTP(t *testing.T, server *httptest.Server, method, path, key string, input any, status int) []byte {
	t.Helper()
	var body string
	if input != nil {
		data, err := json.Marshal(input)
		require.NoError(t, err)
		body = string(data)
	}
	code, result, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
	require.NoError(t, err)
	require.Equal(t, status, code, method+" "+path+": "+string(result))
	return result
}

func titleListingSourceMessage(t *testing.T, server *httptest.Server, conversation, item string) projectedWorkbenchMessage {
	t.Helper()
	var detail struct{ Messages []projectedWorkbenchMessage }
	raw := titleListingHTTP(t, server, http.MethodGet, workbenchChatBase+"/"+conversation, "", nil, http.StatusOK)
	require.NoError(t, json.Unmarshal(raw, &detail))
	var matched []projectedWorkbenchMessage
	for _, message := range detail.Messages {
		if message.ListingTitle != nil && message.ListingTitle.ItemID == item {
			matched = append(matched, message)
		}
	}
	require.Len(t, matched, 1, string(raw))
	require.Equal(t, aiworkbench.AuthorUser, matched[0].Author)
	return matched[0]
}

func (f *titleToShopifyFixture) rejectBeforeAdoption(t *testing.T, server *httptest.Server, conversation, proposal, task, item string) {
	t.Helper()
	source := titleListingSourceMessage(t, server, conversation, item)
	require.Equal(t, messageListingChoice{ItemID: item, ProposalID: proposal, TaskID: task}, *source.ListingTitle)
	path := workbenchChatBase + "/" + conversation + "/listing/messages/" + source.ID
	titleListingHTTP(t, server, http.MethodPost, path, uuid.NewString(), bindMessageListingInput{
		ItemID: item, StoreID: f.shop.binding.StoreID, TaskID: task, ProposalID: proposal}, http.StatusConflict)
	require.Zero(t, f.shop.drafts)
}

func (f *titleToShopifyFixture) checkRevokedRead(t *testing.T, server *httptest.Server, conversation string) {
	t.Helper()
	f.revocation.denied.Store(true)
	defer f.revocation.denied.Store(false)
	reopened := titleListingHTTP(t, server, http.MethodGet, workbenchChatBase+"/"+conversation, "", nil, http.StatusOK)
	var page struct {
		Messages                []projectedWorkbenchMessage
		MessageListingAvailable bool
		ContentReviewLinks      []chatContentReviewLink
	}
	require.NoError(t, json.Unmarshal(reopened, &page))
	require.True(t, page.MessageListingAvailable)
	require.NotEmpty(t, page.Messages)
	require.Empty(t, page.ContentReviewLinks)
	for _, message := range page.Messages {
		require.Nil(t, message.ListingTitle)
	}
}

func (f *titleToShopifyFixture) checkContentReviewPage(t *testing.T, server *httptest.Server, conversation string, source projectedWorkbenchMessage, reviewID string) {
	t.Helper()
	var originalAssistant string
	require.NoError(t, f.ownerDB.Raw("SELECT assistant_message_id::text FROM ai_workbench.execution_proposals WHERE id = ?", source.ListingTitle.ProposalID).Scan(&originalAssistant).Error)
	pagePath := workbenchChatBase + "/" + conversation
	getPage := func(query string) (page struct {
		Messages           []projectedWorkbenchMessage
		Proposals          []workbenchProposalCard
		ContentReviewLinks []chatContentReviewLink
		Before             string
	}) {
		raw := titleListingHTTP(t, server, http.MethodGet, pagePath+query, "", nil, http.StatusOK)
		require.NoError(t, json.Unmarshal(raw, &page))
		return page
	}
	wantLink := chatContentReviewLink{AssistantMessageID: originalAssistant, ProposalID: source.ListingTitle.ProposalID,
		TaskID: source.ListingTitle.TaskID, ReviewID: reviewID}
	page := getPage("")
	require.Equal(t, []chatContentReviewLink{wantLink}, page.ContentReviewLinks)
	require.Len(t, page.Proposals, 1)
	require.Equal(t, wantLink.TaskID, page.Proposals[0].ConfirmedTaskID)
	var original projectedWorkbenchMessage
	for _, message := range page.Messages {
		if message.ID == originalAssistant {
			original = message
			break
		}
	}
	require.Equal(t, aiworkbench.AuthorAssistant, original.Author)
	require.Greater(t, original.Sequence, source.Sequence)
	isolatedPage := getPage(fmt.Sprintf("?limit=1&before=%d", original.Sequence+1))
	require.Len(t, isolatedPage.Messages, 1)
	require.Equal(t, originalAssistant, isolatedPage.Messages[0].ID)
	require.Equal(t, []chatContentReviewLink{wantLink}, isolatedPage.ContentReviewLinks)
	require.Empty(t, getPage(fmt.Sprintf("?limit=1&before=%d", original.Sequence)).ContentReviewLinks)

	// Insert disposable messages only in this isolated PostgreSQL fixture.
	// The same text carries no binding, and the large following messages make
	// the HTTP serializer trim the original assistant from the first page.
	var extraIDs []string
	defer func() {
		if len(extraIDs) != 0 {
			require.NoError(t, f.ownerDB.Exec("DELETE FROM ai_workbench.messages WHERE conversation_id = ? AND id IN ?", conversation, extraIDs).Error)
		}
	}()
	addMessage := func(author, text string) string {
		msgID := uuid.NewString()
		require.NoError(t, f.ownerDB.Exec(`
			INSERT INTO ai_workbench.messages (id, organization_id, owner_user_id, conversation_id, sequence, author_kind, content, created_at)
			SELECT ?, base.organization_id, base.owner_user_id, base.conversation_id,
			       (SELECT MAX(sequence) + 1 FROM ai_workbench.messages WHERE conversation_id = base.conversation_id),
			       ?, ?, base.created_at
			FROM ai_workbench.messages AS base WHERE base.id = ?`, msgID, author, text, originalAssistant).Error)
		extraIDs = append(extraIDs, msgID)
		return msgID
	}
	lookalike := addMessage(string(aiworkbench.AuthorAssistant), original.Content)
	latestTwo := getPage("?limit=2")
	require.Len(t, latestTwo.Messages, 2)
	require.Equal(t, lookalike, latestTwo.Messages[1].ID)
	var lookalikeText string
	require.NoError(t, f.ownerDB.Raw("SELECT content FROM ai_workbench.messages WHERE id = ?", lookalike).Scan(&lookalikeText).Error)
	require.Equal(t, original.Content, lookalikeText)
	require.Equal(t, []chatContentReviewLink{wantLink}, latestTwo.ContentReviewLinks)
	for range 17 {
		addMessage(string(aiworkbench.AuthorUser), strings.Repeat("x", 16384))
	}
	clipped := getPage("?limit=50")
	require.NotEmpty(t, clipped.Before)
	require.Empty(t, clipped.ContentReviewLinks)
	require.Equal(t, []chatContentReviewLink{wantLink}, getPage("?limit=50&before="+clipped.Before).ContentReviewLinks)
}

func (f *titleToShopifyFixture) correctMissingVariantOption(t *testing.T, server *httptest.Server, item string) collection.Item {
	t.Helper()
	incomplete, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	batch, err := f.collections.ReadBatch(f.ctx, incomplete.Item.BatchID)
	require.NoError(t, err)
	transfer, err := f.listing.Preparations.Transfer(f.ctx, uuid.NewString(), preparation.TransferInput{
		BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item},
	})
	require.NoError(t, err)
	sources, err := f.listing.Preparations.ListSources(f.ctx, transfer.Preparation.ID, preparation.Query{Limit: 2})
	require.NoError(t, err)
	require.Len(t, sources.Items, 1)
	input := record.TargetInput{SourceID: sources.Items[0].ID, StoreID: f.shop.binding.StoreID,
		EffectiveVersion: incomplete.Item.Source.Version, Shopify: &shopify.Input{Prices: []string{}}}
	response := titleListingHTTP(t, server, http.MethodPost, listinghttp.ListingBasePath+"/target-rules", "", input, http.StatusOK)
	var rules listingapp.TargetRules
	require.NoError(t, json.Unmarshal(response, &rules))
	require.NotNil(t, rules.Shopify)
	require.Equal(t, shopify.DraftProductCheck{PriceCount: 2,
		Problem: &shopify.DraftProductProblem{Field: "variantOptionMissing", Variant: 2, Option: "size"}}, rules.Shopify.ProductCheck)
	require.Zero(t, f.shop.drafts)

	product := collection.OwnProduct{Title: incomplete.Product.Title, Description: incomplete.Product.Description,
		Images: []string{incomplete.Product.Images[0].URL}}
	for _, variant := range incomplete.Product.Variants {
		attributes := make(map[string]string, len(variant.Attributes))
		for _, attribute := range variant.Attributes {
			attributes[attribute.Name] = attribute.Value
		}
		if variant.SKU == "white-m" {
			attributes["size"] = "M"
		}
		product.Variants = append(product.Variants, collection.OwnVariant{
			SourceID: variant.SourceID, SKU: variant.SKU, Title: variant.Title, Currency: "CNY", Attributes: attributes,
		})
	}
	titleListingHTTP(t, server, http.MethodPost, collectionhttp.BasePath+"/commands", uuid.NewString(), collection.Mutation{
		Action: "revise_product", ItemID: item, ExpectedRevision: incomplete.Item.Revision,
		ExpectedSourceVersion: incomplete.Item.Source.Version, ExpectedPublicationID: incomplete.Item.Source.PublicationID,
		Product: &product,
	}, http.StatusOK)
	updated, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	require.Equal(t, incomplete.Item.Source.Version+1, updated.Item.Source.Version)
	return updated.Item
}

func (f *titleToShopifyFixture) saveAndReopen(t *testing.T, server *httptest.Server, conversation, item string, adopted listingapp.AdoptedSourceContent) {
	t.Helper()
	var usage firstDraftUsageSnapshot
	if f.shop.firstDraft != nil {
		usage = f.firstDraftUsageBeforeListing(t)
	}
	source := titleListingSourceMessage(t, server, conversation, item)
	f.checkContentReviewPage(t, server, conversation, source, adopted.ApplyReceiptID)
	path := workbenchChatBase + "/" + conversation + "/listing/messages/" + source.ID
	call := func(method, url, key string, input any, status int) []byte {
		t.Helper()
		return titleListingHTTP(t, server, method, url, key, input, status)
	}
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, TaskID: source.ListingTitle.TaskID, ProposalID: source.ListingTitle.ProposalID}
	bindKey := uuid.NewString()
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	var bound struct {
		SourceID        string
		SelectedProduct struct {
			ItemID, ProductKey, BoundVersion, CurrentVersion, Title string
		}
	}
	boundResponse := call(http.MethodPost, path, bindKey, bind, http.StatusOK)
	require.NoError(t, json.Unmarshal(boundResponse, &bound))
	require.Empty(t, bound.SourceID, "a first binding does not transfer the product")
	require.Equal(t, item, bound.SelectedProduct.ItemID)
	require.Equal(t, detail.Item.Source.ProductKey, bound.SelectedProduct.ProductKey)
	require.Equal(t, fmt.Sprint(adopted.Version), bound.SelectedProduct.BoundVersion)
	require.Equal(t, bound.SelectedProduct.BoundVersion, bound.SelectedProduct.CurrentVersion)
	require.Equal(t, adopted.Title, bound.SelectedProduct.Title)
	require.JSONEq(t, string(boundResponse), string(call(http.MethodPost, path, bindKey, bind, http.StatusOK)))
	require.JSONEq(t, string(boundResponse), string(call(http.MethodGet, path, "", nil, http.StatusOK)))

	f.shop.readDenied.Store(true)
	denied := call(http.MethodGet, path, "", nil, http.StatusNotFound)
	require.NotContains(t, string(denied), "selectedProduct")
	f.shop.readDenied.Store(false)
	otherOrgStatus, otherOrg, err := acquisitionHTTPRequest(server, http.MethodGet, path, "admin", "A", "", "")
	require.NoError(t, err)
	require.NotEqual(t, http.StatusOK, otherOrgStatus, "another organization cannot read the original binding")
	require.NotContains(t, string(otherOrg), "selectedProduct")

	var transferred messageListingView
	batch, err := f.collections.ReadBatch(f.ctx, detail.Item.BatchID)
	require.NoError(t, err)
	transfer := preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item}}
	f.snapshots.headUnknown.Store(true)
	var unknown messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodGet, path, "", nil, http.StatusOK), &unknown))
	require.True(t, unknown.Stale)
	require.Equal(t, adopted.Version, unknown.SelectedProduct.BoundVersion)
	require.Zero(t, unknown.SelectedProduct.CurrentVersion)
	require.Empty(t, unknown.SelectedProduct.Title, "an older item's title cannot stand in for the adopted version")
	call(http.MethodPost, path+"/transfer", uuid.NewString(), transfer, http.StatusConflict)
	f.snapshots.headUnknown.Store(false)
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/transfer", uuid.NewString(), transfer, http.StatusOK), &transferred))
	require.NotEmpty(t, transferred.SourceID)
	wantSKUs := []string{"black-m", "white-m"}
	prices := []string{"12.50", "13.50"}
	if strings.Contains(t.Name(), "/grinder-draft/") {
		wantSKUs, prices = []string{"coffee-grinder"}, []string{"25.00"}
	}
	rulesInput := record.TargetInput{SourceID: transferred.SourceID, StoreID: bind.StoreID, EffectiveVersion: adopted.Version, ApplyReceiptID: adopted.ApplyReceiptID, Shopify: &shopify.Input{Prices: []string{}}}
	rulesPath := listinghttp.ListingBasePath + "/target-rules"
	rawRules := call(http.MethodPost, rulesPath, "", rulesInput, http.StatusOK)
	var rules listingapp.TargetRules
	require.NoError(t, json.Unmarshal(rawRules, &rules))
	require.NotNil(t, rules.Shopify)
	require.Equal(t, "USD", rules.Shopify.Currency)
	require.Equal(t, shopify.DraftProductCheck{PriceCount: len(wantSKUs)}, rules.Shopify.ProductCheck)
	price := shopify.Input{Currency: rules.Shopify.Currency, Prices: append(append([]string{}, prices[:len(prices)-1]...), "")}
	target := rulesInput
	target.Shopify = &price
	require.JSONEq(t, `{"code":"INVALID_REQUEST","commandAccepted":false}`,
		string(call(http.MethodPost, path+"/target", uuid.NewString(), target, http.StatusBadRequest)))
	require.Zero(t, f.shop.drafts)
	var pending messageListingView
	beforeTarget := call(http.MethodGet, path, "", nil, http.StatusOK)
	require.NoError(t, json.Unmarshal(beforeTarget, &pending))
	require.NotContains(t, pending.Stages, aiworkbench.MessageListingTarget)
	price.Prices[len(prices)-1] = prices[len(prices)-1]
	wrongCurrency := target
	previousPrice := price
	previousPrice.Currency = "CAD"
	wrongCurrency.Shopify = &previousPrice
	require.JSONEq(t, `{"code":"INVALID_REQUEST","commandAccepted":false}`,
		string(call(http.MethodPost, path+"/target", uuid.NewString(), wrongCurrency, http.StatusBadRequest)))
	require.JSONEq(t, string(beforeTarget), string(call(http.MethodGet, path, "", nil, http.StatusOK)))
	targetKey := uuid.NewString()
	var beforeCounts struct{ Stages, Targets, Commands int64 }
	require.NoError(t, f.ownerDB.Raw(`SELECT (SELECT count(*) FROM ai_workbench.message_listing_stages) AS stages,
		(SELECT count(*) FROM listing_target_records) AS targets,
		(SELECT count(*) FROM listing_target_record_commands) AS commands`).Scan(&beforeCounts).Error)
	var check struct{ State, TargetID string }
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/target-check", targetKey, target, http.StatusOK), &check))
	require.Equal(t, "pending", check.State)
	require.Empty(t, check.TargetID)
	var afterCounts = beforeCounts
	require.NoError(t, f.ownerDB.Raw(`SELECT (SELECT count(*) FROM ai_workbench.message_listing_stages) AS stages,
		(SELECT count(*) FROM listing_target_records) AS targets,
		(SELECT count(*) FROM listing_target_record_commands) AS commands`).Scan(&afterCounts).Error)
	require.Equal(t, beforeCounts, afterCounts, "checking an unfrozen request creates no records")
	var savedTarget messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/target", targetKey, target, http.StatusOK), &savedTarget))
	require.NotEmpty(t, savedTarget.TargetID)
	require.NotNil(t, savedTarget.TargetStage)
	require.Equal(t, targetKey, savedTarget.TargetStage.Key)
	require.NoError(t, f.ownerDB.Raw(`SELECT (SELECT count(*) FROM ai_workbench.message_listing_stages) AS stages,
		(SELECT count(*) FROM listing_target_records) AS targets,
		(SELECT count(*) FROM listing_target_record_commands) AS commands`).Scan(&beforeCounts).Error)
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/target-check", targetKey, target, http.StatusOK), &check))
	require.Equal(t, "complete", check.State)
	require.Equal(t, savedTarget.TargetID, check.TargetID)
	changedTarget := target
	changedPrice := price
	changedPrice.Prices = append([]string(nil), price.Prices...)
	changedPrice.Prices[0] = "99.00"
	changedTarget.Shopify = &changedPrice
	check = struct{ State, TargetID string }{}
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/target-check", targetKey, changedTarget, http.StatusOK), &check))
	require.Equal(t, "conflict", check.State)
	require.Empty(t, check.TargetID)
	f.shop.readDenied.Store(true)
	call(http.MethodPost, path+"/target-check", targetKey, target, http.StatusNotFound)
	f.shop.readDenied.Store(false)
	require.NoError(t, f.ownerDB.Raw(`SELECT (SELECT count(*) FROM ai_workbench.message_listing_stages) AS stages,
		(SELECT count(*) FROM listing_target_records) AS targets,
		(SELECT count(*) FROM listing_target_record_commands) AS commands`).Scan(&afterCounts).Error)
	require.Equal(t, beforeCounts, afterCounts, "target checks create no records")
	check = struct{ State, TargetID string }{}
	lateKey := uuid.NewString()
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/target-check", lateKey, target, http.StatusOK), &check))
	require.Equal(t, "superseded", check.State)
	require.Empty(t, check.TargetID)
	require.NotContains(t, string(call(http.MethodPost, path+"/target", lateKey, target, http.StatusConflict)), "commandAccepted")
	require.NoError(t, f.ownerDB.Raw(`SELECT (SELECT count(*) FROM ai_workbench.message_listing_stages) AS stages,
		(SELECT count(*) FROM listing_target_records) AS targets,
		(SELECT count(*) FROM listing_target_record_commands) AS commands`).Scan(&afterCounts).Error)
	require.Equal(t, beforeCounts, afterCounts, "late losing request creates no records")
	plan := preparation.UploadPlanInput{PreparationID: transferred.PreparationID, ExpectedRevision: 1, StoreID: bind.StoreID,
		SourceIDs: []string{transferred.SourceID}, Rule: "standard", PublicationMode: "platform_draft"}
	if f.shop.firstDraft != nil {
		f.checkTwoShopifyDrafts(t, server, plan, rulesInput, adopted.Title, wantSKUs, prices, usage)
		return
	}
	var prepared messageListingView
	require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/plan", uuid.NewString(), plan, http.StatusOK), &prepared))
	require.NotEmpty(t, prepared.PlanID)
	advance := preparation.UploadPlanContinueInput{ExpectedRevision: 1, SourceIDs: plan.SourceIDs}
	var planPreview struct{ Hash string }
	previewPath := listinghttp.ListingBasePath + "/upload-plans/" + prepared.PlanID + "/preview"
	require.NoError(t, json.Unmarshal(call(http.MethodPost, previewPath, "", advance, http.StatusOK), &planPreview))
	require.NotEmpty(t, planPreview.Hash)
	require.Zero(t, f.shop.drafts)
	advance.PreviewHash = planPreview.Hash
	draftKey := uuid.NewString()
	draft := messageListingDraftInput{PlanID: prepared.PlanID, UploadPlanContinueInput: advance}
	call(http.MethodPost, path+"/draft", draftKey, draft, http.StatusOK)
	call(http.MethodPost, path+"/draft", draftKey, draft, http.StatusOK)
	operation, err := f.listing.UploadPlans.ReadConfirmedContinuation(f.ctx, prepared.PlanID, draftKey, advance)
	require.NoError(t, err)
	require.Len(t, operation.OperationIDs, 1)
	execution := listingapp.OperationExecution{OrganizationID: "B", OperationID: operation.OperationIDs[0]}
	processed, err := f.worker.Process(f.ctx, execution, transferred.SourceID)
	require.NoError(t, err)
	require.Equal(t, preparation.ItemSucceeded, processed.Status, processed.Note)
	require.Equal(t, 1, f.shop.drafts)
	require.Equal(t, adopted.Title, f.shop.observedDraft.Title)
	require.Len(t, f.shop.observedDraft.Variants, len(wantSKUs))
	for index, variant := range f.shop.observedDraft.Variants {
		require.Equal(t, wantSKUs[index], variant.SKU)
		require.Equal(t, prices[index], variant.Price)
	}
	if strings.Contains(t.Name(), "-draft/0/") {
		var first, reopened messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, path, "", nil, http.StatusOK), &first))
		require.NotNil(t, first.Draft)
		require.NotNil(t, first.Draft.Shopify)
		require.Equal(t, "DRAFT", first.Draft.Shopify.Status)
		require.Equal(t, processed.ResultReference, first.Draft.ReceiptID)
		require.Equal(t, "gid://shopify/Product/55", first.Draft.Shopify.ID)
		messageAfterRefresh := titleListingSourceMessage(t, server, conversation, item)
		require.Equal(t, source.ID, messageAfterRefresh.ID)
		require.True(t, messageAfterRefresh.ListingBound)
		require.NoError(t, json.Unmarshal(call(http.MethodGet, path, "", nil, http.StatusOK), &reopened))
		require.Equal(t, first, reopened)
		var storedTarget record.TargetRecord
		targetPath := listinghttp.ListingBasePath + "/sources/" + reopened.SourceID + "/targets/" + reopened.StoreID
		rawTarget := call(http.MethodGet, targetPath, "", nil, http.StatusOK)
		require.NoError(t, json.Unmarshal(rawTarget, &storedTarget))
		require.Equal(t, reopened.TargetID, storedTarget.ID)
		require.Equal(t, adopted.Version, storedTarget.EffectiveVersion)
		require.Equal(t, adopted.ApplyReceiptID, storedTarget.ApplyReceiptID)
		require.Equal(t, adopted.Title, storedTarget.Shopify.Title)
		require.Equal(t, f.shop.observedDraft.Variants, storedTarget.Shopify.Variants)
		require.Equal(t, []int{1, 0, 0}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
		require.Nil(t, reopened.Channel)
		return
	}
	confirmation := listingapp.ShopifyChannelInput{SourceID: transferred.SourceID, StoreID: bind.StoreID, ReceiptID: processed.ResultReference}
	recoverChannel := strings.Contains(t.Name(), "/channel-not-sent/")
	if recoverChannel {
		f.shop.window.ClosesAt = time.Now().UTC().Add(8 * time.Second)
	}
	var channelPreview listingapp.ShopifyChannelPreview
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", confirmation, http.StatusOK), &channelPreview))
	require.Equal(t, adopted.Title, channelPreview.Title)
	require.Equal(t, f.shop.window.Channel.PublicationID, channelPreview.PublicationID)
	require.Equal(t, "gid://shopify/Product/55", channelPreview.ProductID)
	require.Zero(t, f.shop.activates)
	require.Zero(t, f.shop.publishes)
	confirmation.PreviewHash, confirmation.ExpiresAt = channelPreview.PreviewHash, channelPreview.ExpiresAt
	publishKey := uuid.NewString()
	call(http.MethodPost, path+"/publish", publishKey, confirmation, http.StatusOK)
	call(http.MethodPost, path+"/publish", publishKey, confirmation, http.StatusOK)
	require.Equal(t, 1, f.shop.activates)
	require.Zero(t, f.shop.publishes)
	read := func() messageListingView {
		t.Helper()
		var view messageListingView
		require.NoError(t, json.Unmarshal(call(http.MethodGet, path, "", nil, http.StatusOK), &view))
		require.NotNil(t, view.Draft)
		require.NotNil(t, view.Channel)
		return view
	}
	require.Equal(t, submission.ExecutionOutcomeUnknown, read().Channel.Activation)
	f.shop.revealActivation = true
	require.True(t, read().Channel.CanContinue)
	if recoverChannel {
		f.shop.rejectPublicationPreflight = true
		call(http.MethodPost, path+"/continue-publication", "", nil, http.StatusOK)
		interrupted := read()
		require.Equal(t, submission.ExecutionSucceeded, interrupted.Channel.Activation)
		require.Equal(t, submission.ExecutionNotSent, interrupted.Channel.Publication)
		require.False(t, interrupted.Channel.CanContinue, "the original confirmation cannot repeat the stopped attempt")
		require.Equal(t, []int{1, 1, 0}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
		// A merchant may have published in Shopify after the original local preflight stopped.
		f.shop.published, f.shop.revealPublication = true, true
		manual := read().Channel
		require.True(t, manual.Observed)
		require.True(t, manual.Published)
		require.Equal(t, submission.ExecutionNotSent, manual.Publication)
		require.False(t, manual.CanContinue || manual.RecoveryAvailable)
		require.Nil(t, manual.RecoveryContinuation)
		require.Zero(t, f.shop.publishes)
		f.shop.published, f.shop.revealPublication = false, false
		removed := read().Channel
		require.True(t, removed.Observed)
		require.False(t, removed.Published)
		require.Equal(t, submission.ExecutionNotSent, removed.Publication)
		f.shop.rejectPublicationPreflight = false
		require.Eventually(t, func() bool { return time.Now().After(confirmation.ExpiresAt) }, 9*time.Second, 50*time.Millisecond)
		f.shop.window.ClosesAt = time.Now().UTC().Add(time.Minute)
		f.shop.window.AttestationID = "renewed-isolated-window"
		var resume listingapp.ShopifyChannelPreview
		require.NoError(t, json.Unmarshal(call(http.MethodPost, path+"/resume-publication-preview", "", nil, http.StatusOK), &resume))
		require.Equal(t, confirmation.ReceiptID, resume.ReceiptID)
		require.Equal(t, channelPreview.ProductID, resume.ProductID)
		require.Equal(t, channelPreview.PublicationID, resume.PublicationID)
		require.NotEqual(t, confirmation.PreviewHash, resume.PreviewHash)
		resumeInput := map[string]any{"previewHash": resume.PreviewHash, "expiresAt": resume.ExpiresAt}
		resumeKey := uuid.NewString()
		call(http.MethodPost, path+"/resume-publication", resumeKey, map[string]any{"previewHash": confirmation.PreviewHash, "expiresAt": confirmation.ExpiresAt}, http.StatusConflict)
		require.Equal(t, []int{1, 1, 0}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
		f.kernel.stopBeforeRecoveryAcquire.Store(true)
		call(http.MethodPost, path+"/resume-publication", resumeKey, resumeInput, http.StatusServiceUnavailable)
		pending := read().Channel.RecoveryContinuation
		require.Equal(t, &listingapp.ShopifyChannelRecoveryContinuation{Key: resumeKey, PreviewHash: resume.PreviewHash, ExpiresAt: resume.ExpiresAt}, pending)
		require.False(t, read().Channel.RecoveryAvailable, "the stored confirmation replaces the new preview")
		call(http.MethodPost, path+"/resume-publication", uuid.NewString(), resumeInput, http.StatusConflict)
		require.Equal(t, []int{1, 1, 0}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
		request, err := json.Marshal(resumeInput)
		require.NoError(t, err)
		var confirmations sync.WaitGroup
		results := make(chan error, 2)
		for range 2 {
			confirmations.Go(func() {
				status, _, err := acquisitionHTTPRequest(server, http.MethodPost, path+"/resume-publication", "admin", "B", resumeKey, string(request))
				if err == nil && status != http.StatusOK {
					err = fmt.Errorf("duplicate recovery confirmation returned %d", status)
				}
				results <- err
			})
		}
		confirmations.Wait()
		close(results)
		for err := range results {
			require.NoError(t, err)
		}
		require.Equal(t, submission.ExecutionOutcomeUnknown, read().Channel.Publication)
		require.Nil(t, read().Channel.RecoveryContinuation)
		call(http.MethodPost, path+"/resume-publication", resumeKey, resumeInput, http.StatusOK)
		require.Equal(t, []int{1, 1, 1}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
		f.shop.revealPublication = true
		reopened := titleListingSourceMessage(t, server, conversation, item)
		require.Equal(t, source.ID, reopened.ID)
		receipt := read()
		require.True(t, receipt.Channel.Published)
		require.Equal(t, channelPreview.ProductID, receipt.Channel.ProductID)
		require.Equal(t, processed.ResultReference, receipt.Draft.ReceiptID)
		var attempts []struct{ Action, Status string }
		require.NoError(t, f.ownerDB.Table("listing_submission_execution_attempts").
			Where("organization_id=? AND platform=?", "B", "shopify").Select("action, status").Order("created_at").Find(&attempts).Error)
		require.Equal(t, []struct{ Action, Status string }{
			{submission.ShopifyDraftAction, "succeeded"}, {submission.ShopifyActivateAction, "succeeded"},
			{submission.ShopifyChannelAction, "not_sent"}, {submission.ShopifyChannelAction, "succeeded"},
		}, attempts)
		return
	}
	call(http.MethodPost, path+"/continue-publication", "", nil, http.StatusOK)
	require.Equal(t, submission.ExecutionOutcomeUnknown, read().Channel.Publication)
	f.shop.revealPublication = true
	reopened := titleListingSourceMessage(t, server, conversation, item)
	require.Equal(t, source.ID, reopened.ID)
	require.True(t, reopened.ListingBound)
	receipt := read()
	require.True(t, receipt.Channel.Published)
	require.Equal(t, processed.ResultReference, receipt.Draft.ReceiptID)
	require.Equal(t, processed.ResultReference, receipt.Channel.ReceiptID)
	require.Equal(t, channelPreview.ProductID, receipt.Channel.ProductID)
	require.Equal(t, channelPreview.PublicationID, receipt.Channel.PublicationID)
	call(http.MethodPost, path+"/publish", publishKey, confirmation, http.StatusOK)
	require.Equal(t, []int{1, 1, 1}, []int{f.shop.drafts, f.shop.activates, f.shop.publishes})
	var kinds []string
	require.NoError(t, f.ownerDB.Table("listing_submission_official_receipts").Where("organization_id=?", "B").Pluck("kind", &kinds).Error)
	require.ElementsMatch(t, []string{"publish", submission.ShopifyActivateKind, submission.ShopifyChannelKind}, kinds)
}

type titleListingKernel struct {
	*submission.ExecutionKernel
	stopBeforeRecoveryAcquire atomic.Bool
}

func (k *titleListingKernel) PrepareShopifyExecution(ctx context.Context, command submission.AcquireExecutionCommand) (submission.TikTokPreparedAcquisition, error) {
	if strings.HasPrefix(command.IntentKey, "shopify-channel-recovery-") && k.stopBeforeRecoveryAcquire.Swap(false) {
		return submission.TikTokPreparedAcquisition{}, aiworkbench.ErrUnavailable
	}
	return k.ExecutionKernel.PrepareShopifyExecution(ctx, command)
}

type titleListingAuth struct{ scope collection.Scope }

func (a titleListingAuth) Authorize(context.Context, string) (collection.Scope, error) {
	return a.scope, nil
}
func (a titleListingAuth) AuthorizeExecution(_ context.Context, scope collection.Scope, _ string) error {
	if scope != a.scope {
		return collection.ErrForbidden
	}
	return nil
}

type titleListingStore struct {
	mu                                                     sync.Mutex
	binding                                                storecenter.ProductMerchantBinding
	window                                                 storeapp.ShopifyChannelWindow
	observedDraft                                          shopify.Draft
	drafts, activates, publishes                           int
	active, published, revealActivation, revealPublication bool
	rejectPublicationPreflight                             bool
	deliveryRate                                           string
	readDenied                                             atomic.Bool
	firstDraft                                             *firstShopifyDraftFixture
	additions                                              int
	joined, jobDone, lost, revoked, changed                bool
	deliveryBindingDigest                                  string
	deliveryRefused, deliveryShortage                      bool
	deliveryShippingOff                                    bool
}

func (s *titleListingStore) Binding(ctx context.Context, scope collection.Scope, storeID, purpose string) (storecenter.ProductMerchantBinding, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.Binding(ctx, scope, storeID, purpose)
	}
	return s.binding, nil
}
func (s *titleListingStore) ShopifyPlanDomain(ctx context.Context, scope collection.Scope, binding storecenter.ProductMerchantBinding) (string, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.ShopifyPlanDomain(ctx, scope, binding)
	}
	return "example.myshopify.com", nil
}
func (s *titleListingStore) ShopifyDraftPlanDomain(ctx context.Context, scope collection.Scope, binding storecenter.ProductMerchantBinding) (string, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.ShopifyDraftPlanDomain(ctx, scope, binding)
	}
	return s.ShopifyPlanDomain(ctx, scope, binding)
}
func (s *titleListingStore) VerifyDraftWrite(ctx context.Context, scope collection.Scope, binding storecenter.ProductMerchantBinding) (listingapp.ShopifyDraftWriter, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.VerifyDraftWrite(ctx, scope, binding)
	}
	return s, nil
}
func (s *titleListingStore) StartDeadline() time.Time { return time.Now().Add(5 * time.Second) }
func (s *titleListingStore) Create(_ context.Context, draft shopify.Draft) (shopify.ProductObservation, error) {
	s.observedDraft = draft
	s.drafts++
	if draft.InitialInventory != nil {
		result := shopify.ProductObservation{ID: "gid://shopify/Product/55", Status: "DRAFT"}
		for j := range draft.Variants {
			result.InventoryIDs = append(result.InventoryIDs, shopify.InventoryIdentity{VariantID: fmt.Sprintf("gid://shopify/ProductVariant/%d", j+1), ItemID: fmt.Sprintf("gid://shopify/InventoryItem/%d", j+10)})
		}
		return result, nil
	}
	return shopify.ProductObservation{ID: "gid://shopify/Product/55", Status: "DRAFT"}, nil
}
func (s *titleListingStore) Channel(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding) (storeapp.ShopifyChannelWindow, error) {
	return s.window, nil
}
func (s *titleListingStore) Preview(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, _ shopify.Draft, _ []string) (storeapp.ShopifyChannelWindow, wire.ChannelPublicationObservation, error) {
	return s.window, wire.ChannelPublicationObservation{ProductID: product, Active: s.active, Published: s.published}, nil
}
func (s *titleListingStore) VerifyWrite(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, draft shopify.Draft, _ []string, window storeapp.ShopifyChannelWindow, proof shopify.DeliveryProof) (storeapp.ShopifyChannelWriter, wire.ChannelPublicationObservation, error) {
	if product != "gid://shopify/Product/55" || window.Channel.PublicationID != s.window.Channel.PublicationID || window.Channel.ChannelID != s.window.Channel.ChannelID {
		return nil, wire.ChannelPublicationObservation{}, errors.New("unexpected isolated shop publication target")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active && (s.rejectPublicationPreflight || s.changed) {
		return nil, wire.ChannelPublicationObservation{}, errors.New("isolated channel preflight stopped before sending")
	}
	if window.DeliveryVersion == 1 {
		_, checked, err := s.Delivery(context.Background(), storecenter.ProductExecutionSubject{}, s.binding, window, product, draft, proof.Destination())
		if err != nil || !proof.Allows(window.DeliveryVersion, checked) {
			return nil, wire.ChannelPublicationObservation{}, errors.New("isolated shipping preflight stopped before sending")
		}
	}
	return s, wire.ChannelPublicationObservation{ProductID: product, Active: s.active, Published: s.published}, nil
}
func (s *titleListingStore) Activate(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activates++
	s.active = true
	return errors.New("activation response lost")
}
func (s *titleListingStore) Publish(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publishes++
	s.published = true
	return errors.New("channel response lost")
}
func (s *titleListingStore) Read(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, channel wire.OnlineStorePublication) (wire.ChannelPublicationObservation, error) {
	if product != "gid://shopify/Product/55" || channel.PublicationID != s.window.Channel.PublicationID || channel.ChannelID != s.window.Channel.ChannelID {
		return wire.ChannelPublicationObservation{}, errors.New("unexpected isolated shop publication read")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return wire.ChannelPublicationObservation{ProductID: product, Active: s.active && s.revealActivation, Published: s.published && s.revealPublication}, nil
}

type titleListingUnused struct {
	listingapp.ExecutionStore
	record.TargetRuleReader
	listingapp.ImageProbe
}
type titleListingAssets struct{}

func (titleListingAssets) GetApprovedInventory(_ context.Context, scope asset.InventoryScope) (asset.ApprovedAssetInventory, error) {
	return asset.ApprovedAssetInventory{Scope: scope, Assets: []asset.ApprovedAsset{}}, nil
}

func (a titleListingAuth) AuthorizeOperationExecution(_ context.Context, op preparation.Operation) error {
	if op.Owner != a.scope {
		return preparation.ErrForbidden
	}
	return nil
}
func (s *titleListingStore) StageMerchantCurrent(ctx context.Context, scope collection.Scope, expected storecenter.ProductMerchantBinding) bool {
	got, err := s.ReadTargetMerchant(ctx, scope, expected.StoreID)
	return err == nil && expected == got
}
func (s *titleListingStore) ReadTargetMerchant(ctx context.Context, scope collection.Scope, store string) (storecenter.ProductMerchantBinding, error) {
	if s.firstDraft != nil {
		return (listingapp.OfficialTargetMerchantStore{Access: s.firstDraft.access}).ReadTargetMerchant(ctx, scope, store)
	}
	if scope.OrganizationID != s.binding.OrganizationID || store != s.binding.StoreID {
		return storecenter.ProductMerchantBinding{}, preparation.ErrForbidden
	}
	return s.binding, nil
}

type titleListingOperationStarter struct{}

func (*titleListingOperationStarter) Ensure(context.Context, string, string) error { return nil }

func (s *titleListingStore) ShopifyTargetBinding(ctx context.Context, scope collection.Scope, store string) (storecenter.ProductMerchantBinding, error) {
	return s.ReadTargetMerchant(ctx, scope, store)
}

func (s *titleListingStore) ShopifyLocationOptions(ctx context.Context, scope collection.Scope, b storecenter.ProductMerchantBinding) ([]listingapp.InventoryLocationChoice, error) {
	if s.firstDraft == nil {
		location, err := s.ShopifyLocation(ctx, scope, b, fixtureLocation.ID, "preview")
		if err != nil {
			return nil, err
		}
		return []listingapp.InventoryLocationChoice{{InventoryLocation: location, Hash: location.Hash()}}, nil
	}
	return (listingapp.OfficialTargetMerchantStore{Access: s.firstDraft.access}).ShopifyLocationOptions(ctx, scope, b)
}
func (s *titleListingStore) ShopifyLocation(ctx context.Context, scope collection.Scope, b storecenter.ProductMerchantBinding, id, purpose string) (shopify.InventoryLocation, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.ShopifyLocation(ctx, scope, b, id, purpose)
	}
	if id != fixtureLocation.ID || b != s.binding {
		return shopify.InventoryLocation{}, record.ErrForbidden
	}
	return fixtureLocation, nil
}
func (s *titleListingStore) VerifyInitialDraftWrite(ctx context.Context, scope collection.Scope, b storecenter.ProductMerchantBinding, location shopify.InventoryLocation) (listingapp.ShopifyDraftWriter, error) {
	if s.firstDraft != nil {
		return s.firstDraft.execution.VerifyInitialDraftWrite(ctx, scope, b, location)
	}
	if location != fixtureLocation {
		return nil, record.ErrForbidden
	}
	return s.VerifyDraftWrite(ctx, scope, b)
}

func (s *titleListingStore) Delivery(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, _ storeapp.ShopifyChannelWindow, product string, d shopify.Draft, to shopify.DeliveryDestination) ([]shopify.DeliveryMarket, shopify.DeliveryCheck, error) {
	const id = "gid://shopify/Collection/23"
	const market = "gid://shopify/Market/10"
	f := shopify.DeliveryFacts{Version: "2026-10", ProductID: product, RuleMarketID: market, LocationID: fixtureLocation.ID, LocationReady: true, MarketDriven: true,
		Profiles: []shopify.DeliveryProfile{{ID: "A"}}, MerchantProfiles: []shopify.DeliveryProfile{{ID: "A"}},
		Markets:     []shopify.DeliveryMarket{{ID: market, Name: "USA", Countries: []string{"US"}, Shipping: "enabled"}},
		Groups:      []shopify.DeliveryGroup{{ID: "group", Option: "Standard", Origins: []string{fixtureLocation.ID}, Collections: []string{id}, Rates: []shopify.DeliveryRate{{Currency: "USD", Price: "8", Min: "0"}}}},
		Collections: map[string]shopify.DeliveryCollection{id: {ID: id, Title: "Toronto", SourceID: "gid://shopify/CollectionConditionsSource/53", CanAdd: !s.joined, Member: s.joined, Revision: "1"}}}
	if s.active {
		c := f.Collections[id]
		c.Revision = "refreshed-by-activation"
		f.Collections[id] = c
	}
	if s.deliveryRate != "" {
		f.Groups[0].Rates[0].Price = s.deliveryRate
	}
	if s.deliveryShippingOff {
		f.Markets[0].Shipping = "disabled"
	}
	if s.deliveryBindingDigest != "" {
		c := f.Collections[id]
		e := s.deliveryCompletionEvidence()
		c.SourceEvidence = e
		if !s.joined {
			c.SourceEvidence.MembersDigest = collection.Digest([]string{"another product"})
		}
		c.ExpectedMembersDigest = e.MembersDigest
		f.Collections[id] = c
	}
	for i, v := range d.Variants {
		qty := 33
		if v.SKU == "TRAY-01" {
			qty = 34
		} else if s.deliveryShortage && i == 1 {
			qty = 0
		}
		f.Stock = append(f.Stock, shopify.DeliveryStock{Identity: d.InventoryIDs[i], SKU: v.SKU, Available: &qty, Matches: true, Physical: true})
	}
	return f.Markets, shopify.CheckDelivery(d, f, to), nil
}
func (s *titleListingStore) CanRepairDelivery(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow) bool {
	return true
}
func (s *titleListingStore) VerifyDeliveryAddition(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow, string, shopify.Draft, []string, shopify.DeliveryProof) (storeapp.DeliveryWriter, error) {
	if s.revoked {
		return nil, storeapp.ErrProductAccessChanged
	}
	return s, nil
}
func (s *titleListingStore) Add(context.Context) (wire.DeliveryResponse, error) {
	s.additions++
	s.joined = true
	if s.lost {
		return wire.DeliveryResponse{}, errors.New("response lost")
	}
	if s.deliveryRefused {
		return wire.DeliveryResponse{Rejected: true, Digest: collection.Digest("Shopify refused this source update")}, nil
	}
	return wire.DeliveryResponse{JobID: "gid://shopify/Job/90", Digest: collection.Digest("response")}, nil
}
func (s *titleListingStore) deliveryCompletionEvidence() shopify.DeliverySourceEvidence {
	if s.deliveryBindingDigest == "" {
		return shopify.DeliverySourceEvidence{}
	}
	return shopify.DeliverySourceEvidence{BindingDigest: s.deliveryBindingDigest, MembersDigest: collection.Digest([]string{"another product", "gid://shopify/Product/55"})}
}

func (s *titleListingStore) DeliveryMember(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, _ storeapp.ShopifyChannelWindow, product, id, source, job string, evidence shopify.DeliverySourceEvidence) bool {
	return s.jobDone && s.joined && job == "gid://shopify/Job/90" && product == "gid://shopify/Product/55" &&
		id == "gid://shopify/Collection/23" && source == "gid://shopify/CollectionConditionsSource/53" && evidence == s.deliveryCompletionEvidence()
}
