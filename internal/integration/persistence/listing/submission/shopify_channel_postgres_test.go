package submissionpersistence_test

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	productapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type channelTestAuth struct{ scope collection.Scope }

func (a channelTestAuth) Authorize(context.Context, string) (collection.Scope, error) {
	return a.scope, nil
}
func (a channelTestAuth) AuthorizeExecution(_ context.Context, scope collection.Scope, _ string) error {
	if scope != a.scope {
		return collection.ErrForbidden
	}
	return nil
}

type channelTestStore struct {
	mu                                                     sync.Mutex
	binding                                                storecenter.ProductMerchantBinding
	window                                                 storeapp.ShopifyChannelWindow
	drafts, activates, publishes                           int
	active, published, revealActivation, revealPublication bool
}

func (s *channelTestStore) Binding(context.Context, collection.Scope, string, string) (storecenter.ProductMerchantBinding, error) {
	return s.binding, nil
}
func (s *channelTestStore) ShopifyPlanDomain(context.Context, collection.Scope, storecenter.ProductMerchantBinding) (string, error) {
	return "example.myshopify.com", nil
}
func (s *channelTestStore) VerifyDraftWrite(context.Context, collection.Scope, storecenter.ProductMerchantBinding) (listingapp.ShopifyDraftWriter, error) {
	return s, nil
}
func (s *channelTestStore) StartDeadline() time.Time { return time.Now().Add(5 * time.Second) }
func (s *channelTestStore) Create(context.Context, shopify.Draft) (shopify.ProductObservation, error) {
	s.drafts++
	return shopify.ProductObservation{ID: "gid://shopify/Product/55", Status: "DRAFT"}, nil
}
func (s *channelTestStore) Channel(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding) (storeapp.ShopifyChannelWindow, error) {
	return s.window, nil
}
func (s *channelTestStore) Preview(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, _ shopify.Draft, _ []string) (storeapp.ShopifyChannelWindow, wire.ChannelPublicationObservation, error) {
	return s.window, wire.ChannelPublicationObservation{ProductID: product, Active: s.active, Published: s.published}, nil
}
func (s *channelTestStore) VerifyWrite(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, _ shopify.Draft, _ []string, _ storeapp.ShopifyChannelWindow, _ shopify.DeliveryProof) (storeapp.ShopifyChannelWriter, wire.ChannelPublicationObservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s, wire.ChannelPublicationObservation{ProductID: product, Active: s.active, Published: s.published}, nil
}
func (s *channelTestStore) Activate(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activates++
	s.active = true
	return errors.New("activation response lost")
}
func (s *channelTestStore) Publish(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publishes++
	s.published = true
	return errors.New("channel response lost")
}
func (s *channelTestStore) Read(_ context.Context, _ storecenter.ProductExecutionSubject, _ storecenter.ProductMerchantBinding, product string, _ wire.OnlineStorePublication) (wire.ChannelPublicationObservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return wire.ChannelPublicationObservation{ProductID: product, Active: s.active && s.revealActivation, Published: s.published && s.revealPublication}, nil
}

type channelTestUnused struct {
	listingapp.ExecutionStore
	record.TargetRuleReader
	listingapp.ImageProbe
}
type channelTestAssets struct{ value asset.ApprovedAssetInventory }

func (s channelTestAssets) GetApprovedInventory(context.Context, asset.InventoryScope) (asset.ApprovedAssetInventory, error) {
	return s.value, nil
}

func TestPostgresShopifyChannelRetainsBothOriginalAttempts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("shopify_channel"), tcpostgres.WithUsername("shopify_fixture"), tcpostgres.WithPassword("isolated-fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.Exec("CREATE ROLE source_acquisition_runtime LOGIN PASSWORD 'trial-fixture-password' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS").Error)
	for _, install := range []func(*gorm.DB) error{productapp.InstallAcquisitionSchema, collectionstore.InstallSchema, productapp.InstallListingSchema} {
		require.NoError(t, install(db))
	}
	_, err = shopifyguard.InstallIsolated(ctx, db)
	require.NoError(t, err)
	capability := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true, ShopifyChannelTrial: true}
	require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, db, capability))
	require.NoError(t, db.Exec("CREATE DATABASE shopify_channel_assets").Error)
	assetDSN, err := url.Parse(dsn)
	require.NoError(t, err)
	assetDSN.Path = "/shopify_channel_assets"
	assetDB, err := gorm.Open(postgres.Open(assetDSN.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	assetPool, err := assetDB.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, assetPool.Close()) })
	require.NoError(t, assetstore.AutoMigrate(assetDB))
	db = shopifyguard.RequireIsolated(db)
	require.NoError(t, officialstore.VerifyShopifyChannelSchema(ctx, db))
	saved, _ := temuEffectRecordFixture(t, ctx, db, assetDB)
	scope := collection.Scope{OrganizationID: saved.Merchant.OrganizationID, ActorID: "actor-a", MemberID: "member-a"}
	snapshot := catalog.ProductSnapshot{Title: "Fixture"}
	require.NoError(t, db.Model(&catalogstore.SnapshotVersionRecord{}).Where("tenant_id=? AND product_key=?", scope.OrganizationID, saved.Source.Source.ProductKey).
		Update("payload_hash", collection.Digest(snapshot)).Error)

	binding := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, OrganizationID: scope.OrganizationID, StoreID: saved.Merchant.StoreID,
		StoreVersion: 1, ConnectionRevision: 1, Site: "shopify", ApplicationID: "gid://shopify/App/32", ApplicationRevision: "shopify-admin-2026-10",
		SupplierIdentityHash: collection.Digest("shopify-shop"), ServiceExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Microsecond),
		Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}}
	inventory := asset.ApprovedAssetInventory{Scope: asset.InventoryScope{TenantID: scope.OrganizationID, ProductKey: saved.Source.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}, Assets: []asset.ApprovedAsset{}}
	input := shopify.Input{Currency: "USD", Prices: []string{"12.50"}}
	draft, err := shopify.BuildDraft(input, snapshot, inventory, "USD")
	require.NoError(t, err)
	saved.Merchant, saved.Temu, saved.TemuRuleSnapshot, saved.TemuImageObservations = binding, nil, nil, nil
	saved.Input = record.TargetInput{SourceID: saved.Source.ID, StoreID: binding.StoreID, EffectiveVersion: 1, Shopify: &input}
	saved.Shopify, saved.RulesHash, saved.InventoryHash, saved.ProductHash = &draft, collection.Digest(binding.Shopify), collection.Digest(inventory), collection.Digest(snapshot)
	replaceEffectFixtureRecord(t, db, saved)
	runtimeDSN, err := url.Parse(dsn)
	require.NoError(t, err)
	runtimeDSN.User = url.UserPassword(acquisitionstore.RuntimeRole, "trial-fixture-password")
	db, err = gorm.Open(postgres.Open(runtimeDSN.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	runtimePool, err := db.DB()
	require.NoError(t, err)
	runtimePool.SetMaxOpenConns(4)
	t.Cleanup(func() { require.NoError(t, runtimePool.Close()) })
	require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, db, capability))
	authority := channelTestAuth{scope}
	prepRepo, err := prepstore.NewRepository(ctx, db)
	require.NoError(t, err)
	coll, err := collection.NewService(struct{ collection.Repository }{}, authority, struct {
		sourcing.PublishedAcquisitionReader
	}{})
	require.NoError(t, err)
	preparations, err := preparation.NewService(prepRepo, coll, authority)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	sources, err := preparation.NewSourceSelector(preparations, coll, prepRepo, snapshots)
	require.NoError(t, err)
	sources, err = sources.WithExecution(authority, collection.ExecutionOwnerAuthority{Authorization: authority})
	require.NoError(t, err)
	targets, err := recordstore.NewRepository(ctx, db)
	require.NoError(t, err)
	effects, err := effectsstore.NewOfficialEffectsRepository(t.Context(), db)
	require.NoError(t, err)
	kernel, err := submission.NewExecutionKernel(effects)
	require.NoError(t, err)
	official, err := officialstore.NewOfficialRepository(ctx, db)
	require.NoError(t, err)
	shop := &channelTestStore{binding: binding, window: storeapp.ShopifyChannelWindow{Channel: wire.OnlineStorePublication{PublicationID: "gid://shopify/Publication/77", ChannelID: "gid://shopify/Channel/88"}, ClosesAt: time.Now().UTC().Add(time.Hour)}}
	unused := channelTestUnused{}
	uploader, err := listingapp.NewUploadService(listingapp.UploadDependencies{Sources: sources, Products: record.OriginalTargetProduct{}, Assets: channelTestAssets{inventory}, Rules: unused,
		Records: targets, Authorization: authority, Stores: unused, ShopifyStores: shop, Images: unused, Kernel: kernel, Intents: official, Receipts: official})
	require.NoError(t, err)
	original, err := uploader.Upload(ctx, scope, uuid.NewString(), saved.ID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionSucceeded, original.Status)
	var responseObserved bool
	require.NoError(t, db.Raw("SELECT response_observed FROM public.listing_shopify_dispatches WHERE attempt_id=?", original.AttemptID).Row().Scan(&responseObserved))
	require.True(t, responseObserved, "the normal restricted runtime records the original draft response")
	service, err := listingapp.NewShopifyChannelPublicationService(uploader, shop, official)
	require.NoError(t, err)
	query := listingapp.ShopifyChannelInput{SourceID: saved.Source.ID, StoreID: binding.StoreID, ReceiptID: original.AttemptID}
	preview, err := service.Preview(ctx, scope, query)
	require.NoError(t, err)
	confirmation := query
	confirmation.PreviewHash, confirmation.ExpiresAt = preview.PreviewHash, preview.ExpiresAt
	require.NoError(t, service.CheckConfirmation(ctx, scope, confirmation))
	expired := confirmation
	expired.ExpiresAt = time.Now().Add(-time.Minute).UTC()
	require.ErrorIs(t, service.CheckConfirmation(ctx, scope, expired), record.ErrNotReady)
	differentHash := confirmation
	differentHash.PreviewHash = collection.Digest("different preview")
	require.ErrorIs(t, service.CheckConfirmation(ctx, scope, differentHash), record.ErrNotReady)
	require.Equal(t, []int{1, 0, 0}, []int{shop.drafts, shop.activates, shop.publishes})
	secondPreview, err := service.Preview(ctx, scope, query)
	require.NoError(t, err)
	secondConfirmation := query
	secondConfirmation.PreviewHash, secondConfirmation.ExpiresAt = secondPreview.PreviewHash, secondPreview.ExpiresAt
	require.NotEqual(t, confirmation.PreviewHash, secondConfirmation.PreviewHash)
	key, secondKey := uuid.NewString(), uuid.NewString()
	var requests sync.WaitGroup
	results := make(chan error, 2)
	for _, request := range []struct {
		key string
		in  listingapp.ShopifyChannelInput
	}{{key, confirmation}, {secondKey, secondConfirmation}} {
		requests.Go(func() {
			_, err := service.Confirm(ctx, scope, request.key, request.in)
			results <- err
		})
	}
	requests.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	step, err := service.Result(ctx, scope, query, preview.PublicationID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionOutcomeUnknown, step.Activation)
	require.Empty(t, step.Publication)
	require.Equal(t, []int{1, 1, 0}, []int{shop.drafts, shop.activates, shop.publishes})
	originalRequest, err := service.ReadRequestResult(ctx, scope, secondKey, secondConfirmation)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionOutcomeUnknown, originalRequest.Activation)
	require.False(t, originalRequest.CanContinue)
	_, err = service.ReadRequestResult(ctx, scope, uuid.NewString(), confirmation)
	require.ErrorIs(t, err, submission.ErrExecutionNotFound, "a draft's channel root does not prove a new message request")
	_, err = service.ReadRequestResult(ctx, scope, secondKey, confirmation)
	require.ErrorIs(t, err, record.ErrConflict, "readback does not transfer another message's preview to this request")
	require.Equal(t, []int{1, 1, 0}, []int{shop.drafts, shop.activates, shop.publishes})
	_, err = service.Confirm(ctx, scope, secondKey, secondConfirmation)
	require.NoError(t, err)
	_, err = service.Confirm(ctx, scope, secondKey, confirmation)
	require.ErrorIs(t, err, record.ErrConflict, "the second request still rejects a different confirmation payload")
	require.Equal(t, 1, shop.activates)
	shop.revealActivation = true
	step, err = service.Result(ctx, scope, query, preview.PublicationID)
	require.NoError(t, err)
	require.True(t, step.CanContinue)
	require.NotNil(t, step.Continuation)
	require.Contains(t, []string{confirmation.PreviewHash, secondConfirmation.PreviewHash}, step.Continuation.PreviewHash)
	require.Equal(t, 0, shop.publishes)
	originalRequest, err = service.ReadRequestResult(ctx, scope, secondKey, secondConfirmation)
	require.NoError(t, err)
	require.True(t, originalRequest.CanContinue)
	require.Equal(t, &secondConfirmation, originalRequest.Continuation)
	step, err = service.Confirm(ctx, scope, secondKey, *originalRequest.Continuation)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionOutcomeUnknown, step.Publication)
	require.True(t, step.Active)
	require.False(t, step.Published)
	require.Equal(t, []int{1, 1, 1}, []int{shop.drafts, shop.activates, shop.publishes})
	shop.revealPublication = true
	reopened, err := listingapp.NewShopifyChannelPublicationService(uploader, shop, official)
	require.NoError(t, err)
	step, err = reopened.Result(ctx, scope, query, preview.PublicationID)
	require.NoError(t, err)
	require.Equal(t, submission.ExecutionSucceeded, step.Publication)
	require.True(t, step.Published)
	require.Equal(t, original.Shopify.ID, step.ProductID)
	discovered, err := reopened.Result(ctx, scope, query, "")
	require.NoError(t, err)
	require.Equal(t, step, discovered, "a new conversation can discover the retained result from its source and original draft")
	originalRequest, err = reopened.ReadRequestResult(ctx, scope, secondKey, secondConfirmation)
	require.NoError(t, err)
	require.True(t, originalRequest.Published)
	require.Equal(t, step.ProductID, originalRequest.ProductID)
	require.Equal(t, step.PublicationID, originalRequest.PublicationID)
	_, err = reopened.ReadRequestResult(ctx, scope, uuid.NewString(), secondConfirmation)
	require.ErrorIs(t, err, submission.ErrExecutionNotFound, "the completed original channel result is still not evidence for a different request")
	different := confirmation
	different.PreviewHash = collection.Digest("other preview")
	_, err = reopened.Confirm(ctx, scope, key, different)
	require.ErrorIs(t, err, record.ErrConflict)
	step, err = reopened.Confirm(ctx, scope, key, confirmation)
	require.NoError(t, err)
	require.True(t, step.Published)
	step, err = reopened.Confirm(ctx, scope, secondKey, secondConfirmation)
	require.NoError(t, err)
	require.True(t, step.Published)
	other := scope
	other.ActorID, other.MemberID = "other-actor", "other-member"
	_, err = reopened.Result(ctx, other, query, preview.PublicationID)
	require.Error(t, err, "another member cannot read the original release")
	require.Equal(t, []int{1, 1, 1}, []int{shop.drafts, shop.activates, shop.publishes})
	shop.binding.ConnectionRevision++
	step, err = reopened.Result(ctx, scope, query, preview.PublicationID)
	require.NoError(t, err, "a new grant for the same shop still permits read-only verification")
	require.True(t, step.Published)
	_, err = reopened.Confirm(ctx, scope, key, confirmation)
	require.ErrorIs(t, err, record.ErrConflict, "a new grant never inherits the previous send confirmation")
	require.Equal(t, []int{1, 1, 1}, []int{shop.drafts, shop.activates, shop.publishes})
}
