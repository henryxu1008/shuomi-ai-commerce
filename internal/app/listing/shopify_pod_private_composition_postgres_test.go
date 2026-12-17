package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	target "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type podPGAuth struct{ scope collection.Scope }

func (a *podPGAuth) Authorize(context.Context, string) (collection.Scope, error) { return a.scope, nil }

type podPGSource struct {
	operation pod.Operation
	proof     pod.QualifiedFinished
}

func (s podPGSource) ReadShopifyDraftFinished(_ context.Context, scope collection.Scope, id string) (pod.Operation, pod.QualifiedFinished, error) {
	if s.operation.Plan.Scope != scope || s.operation.Plan.OperationID != id {
		return pod.Operation{}, pod.QualifiedFinished{}, collection.ErrForbidden
	}
	return s.operation, s.proof, nil
}

type podPGRender struct {
	Value   []byte
	Receipt productsourcing.PODApprovedRenderReceipt
}

func (r podPGRender) ReadVerifiedRender(_ context.Context, scope collection.Scope, f pod.QualifiedFinished, slot int) (productsourcing.VerifiedPODRender, error) {
	p := r.Receipt
	if p.Owner != scope || p.FinishedDigest != f.Reference().EvidenceDigest || p.Slot != slot {
		return productsourcing.VerifiedPODRender{}, collection.ErrConflict
	}
	return productsourcing.VerifiedPODRender{Bytes: bytes.Clone(r.Value), SHA256: p.SHA256, PrivateApproval: &p}, nil
}

type podPGCompositionHooks struct {
	selectedPNG  []byte
	beforeTarget func(context.Context, *gorm.DB, collection.Scope, storecenter.ProductMerchantBinding, preparation.SourceItem, catalog.PublishedSnapshot, target.PODPrivateMainImage)
	afterTarget  func(context.Context, *gorm.DB, collection.Scope, target.TargetRecord, []byte, catalog.PublishedSnapshot, func(context.Context, *gorm.DB, catalog.PublishedSnapshot) (target.PODPrivateMainImage, error), func())
}

func TestPODCompositionSavesOneOwnTargetAndCreatesOneOfflineDraft(t *testing.T) {
	runPODCompositionPG(t, nil)
}

func runPODCompositionPG(t *testing.T, hooks *podPGCompositionHooks) {
	dsn := os.Getenv("POD_PREP_TEST_DSN")
	if dsn == "" {
		t.Skip("requires task-owned, initially empty loopback PostgreSQL via POD_PREP_TEST_DSN")
	}
	cfg, parseErr := pgx.ParseConfig(dsn)
	if parseErr != nil || cfg.Host != "127.0.0.1" || cfg.User != "issue398_owner" || cfg.Database != "pod_prep_fixture" {
		t.Fatal("expected the dedicated localhost fixture role and database; refusing to connect")
	}
	ctx := context.Background()
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, e)
	pool, e := db.DB()
	require.NoError(t, e)
	defer pool.Close()
	var tables int64
	require.NoError(t, db.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables).Error)
	require.Zero(t, tables, "test database must be disposable and initially empty")
	require.NoError(t, productsourcing.InstallSchema(db))
	require.NoError(t, collectionstore.InstallSchema(db))

	scope := collection.Scope{OrganizationID: "pod-fixture-tenant", ActorID: "creator", MemberID: "member-a"}
	auth := &podPGAuth{scope: scope}
	repo, e := collectionstore.NewRepository(ctx, db, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, auth)
	})
	require.NoError(t, e)
	inputRef := func(kind string) pod.InputReference {
		return pod.InputReference{ItemID: uuid.NewString(), Revision: 1, Source: collection.Source{ProductKey: kind + "-placeholder", PublicationID: uuid.NewString(), Version: 1, Kind: kind}}
	}
	var printArtwork bytes.Buffer
	require.NoError(t, png.Encode(&printArtwork, image.NewRGBA(image.Rect(0, 0, 10, 10))))
	p := pod.Plan{OperationID: uuid.NewString(), Scope: scope, Binding: pod.AccountBinding{ID: "binding-a", Revision: "revision-a", MerchantID: "36811", ProtocolRevision: pod.ProtocolRevision},
		Template:     pod.TemplateManifest{ParentID: "95146", VariantID: "95147", PrototypeID: "730897612975054849", GroupID: "15261", Type: "FREE", Layers: []pod.EditableLayer{{ID: "730897620537384960", Width: 567, Height: 850, PrintWidth: 1334, PrintHeight: 2000}}, RenderFiles: []pod.RenderFile{{ID: "753068348962332672", Thumbnail: "http://e.sdspod.com/builds?content=test"}}},
		TemplateItem: inputRef("sds_template"), Artwork: pod.ArtworkReference{Input: inputRef("own"), Version: 1, ActionID: uuid.NewString(), AssetID: "approved-a", Hash: fmt.Sprintf("%x", sha256.Sum256(printArtwork.Bytes())), Bytes: 1200, Width: 100, Height: 150, MediaType: "image/png"}, Transforms: []pod.Transform{{LayerID: "730897620537384960", X: 0.5, Y: 0.5, Scale: 1}}, Name: "Isolated POD T-shirt"}
	m := pod.MaterialReceipt{ID: "480953643", FileCode: "pattern.png", URL: "https://cdn.sdspod.com/images1000Thumbs/account/pattern.png?material_id=480953643", Width: 1200, Height: 1799, Hash: p.Artwork.Hash, Name: pod.MaterialName(p.OperationID)}
	i, payload, e := pod.BuildSync(p, m)
	require.NoError(t, e)
	const render = "https://cdn.sdspod.com/out/123/test/t-shirt.jpg"
	f := pod.FinishedRecord{ID: "70", KeyID: "finished-test", MerchantID: i.MerchantID, TaskID: "80", DesignTaskID: "80", ParentID: i.ParentID, VariantID: i.VariantID, PrototypeID: i.PrototypeID, BuildFinish: true, Status: 2, RenderURLs: []string{render}}
	q, e := pod.QualifyFinished(i, []pod.Observation{{Finished: f, Design: pod.SavedDesign{FinishedID: f.ID, ParentID: i.ParentID, VariantID: i.VariantID, PrototypeID: i.PrototypeID, GroupID: i.GroupID, Layers: i.Layers, RenderFileIDs: i.RenderFileIDs}, Task: pod.TaskRecord{ID: f.TaskID, Status: 5, Complete: 1, Success: 1, RenderURLs: []string{render}}}})
	require.NoError(t, e)
	ref := q.Reference()
	src := podPGSource{operation: pod.Operation{Plan: p, Object: &pod.ObjectReceipt{FileCode: m.FileCode, Hash: p.Artwork.Hash}, Material: &m, Intent: &i, Payload: payload, Finished: &ref}, proof: q}
	var raw bytes.Buffer
	if hooks == nil {
		require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	} else {
		_, e = raw.Write(hooks.selectedPNG)
		require.NoError(t, e)
	}
	publications, e := productsourcing.NewOwnHistoryReader(db)
	require.NoError(t, e)
	private := productsourcing.PODApprovedRenderReceipt{Owner: scope, OperationID: p.OperationID, FinishedID: ref.ID, FinishedDigest: ref.EvidenceDigest, MerchantID: ref.MerchantID, Slot: 0, ApprovalID: uuid.NewString(), ArtifactID: uuid.NewString(), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())), MIME: "image/png", Bytes: int64(raw.Len())}
	service := productsourcing.PODShopifyPreparation{Reads: repo, Publications: publications, Receiver: productsourcing.PODShopifyDraftReceiver{Authorization: auth, Finished: src, Render: podPGRender{Value: raw.Bytes(), Receipt: private}, Collections: repo, AllowPrivateRender: true}}
	in := pod.ShopifyPreparationInput{SKU: "TEE-M", Color: "Black", Size: "M", Price: "19.95", Currency: "USD"}
	_, e = service.Read(ctx, p.OperationID)
	require.Error(t, e)
	oldPublic := service
	oldPublic.Receiver.Render = podPublicHashFixture{raw.Bytes()}
	oldPublic.Receiver.AllowPrivateRender = false
	oldPreview, e := oldPublic.Preview(ctx, p.OperationID, in)
	require.NoError(t, e)
	media := collection.MediaIdentity{Hash: private.SHA256, Bytes: private.Bytes}
	legacyHash := collection.Digest(struct {
		Plan     pod.Plan
		Finished pod.FinishedReference
		Review   pod.ShopifyDraftReview
		Media    collection.MediaIdentity
	}{p, ref, in.Review(), media})
	require.Equal(t, legacyHash, oldPreview.PreviewHash, "ordinary already-issued public preview checksum must not change")
	preview, e := service.Preview(ctx, p.OperationID, in)
	require.NoError(t, e)
	require.Equal(t, "READY_TO_CONFIRM", preview.Status)
	require.NotEqual(t, legacyHash, preview.PreviewHash, "private approval is part of the frozen preview")
	for _, table := range []string{"product_source_publications", "product_snapshot_versions", "product_collection_items"} {
		var count int64
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.Zero(t, count)
	}
	changed := in
	changed.Size = "L"
	_, e = service.Confirm(ctx, p.OperationID, preview.PreviewHash, changed)
	require.ErrorIs(t, e, collection.ErrConflict)

	type result struct {
		saved pod.ShopifyPreparedOwn
		err   error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			saved, err := service.Confirm(ctx, p.OperationID, preview.PreviewHash, in)
			results <- result{saved, err}
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	prepared := first.saved
	require.Equal(t, first.saved.Receipt.ItemID, second.saved.Receipt.ItemID)
	require.Equal(t, "PRODUCT_PREPARED_NOT_LISTED", prepared.Status)
	// A different approved rendering must not adopt or claim this original receipt.
	var other bytes.Buffer
	require.NoError(t, png.Encode(&other, image.NewRGBA(image.Rect(0, 0, 5, 5))))
	changedRender := service
	changedPrivate := private
	changedPrivate.SHA256 = fmt.Sprintf("%x", sha256.Sum256(other.Bytes()))
	changedPrivate.Bytes = int64(other.Len())
	changedRender.Receiver.Render = podPGRender{Value: other.Bytes(), Receipt: changedPrivate}
	_, e = changedRender.Confirm(ctx, p.OperationID, preview.PreviewHash, in)
	require.ErrorIs(t, e, collection.ErrConflict)
	_, e = changedRender.Read(ctx, p.OperationID)
	require.ErrorIs(t, e, collection.ErrConflict)
	reopened := service
	reopened.Reads, e = collectionstore.NewRepository(ctx, db, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, auth)
	})
	require.NoError(t, e)
	read, e := reopened.Read(ctx, p.OperationID)
	require.NoError(t, e)
	require.Equal(t, prepared.Receipt.ItemID, read.Receipt.ItemID)
	again, e := service.Confirm(ctx, p.OperationID, preview.PreviewHash, in)
	require.NoError(t, e)
	require.Equal(t, read.Receipt.ItemID, again.Receipt.ItemID)
	for _, table := range []string{"product_source_publications", "product_source_publication_receipts", "product_snapshot_versions", "product_collection_items", "product_collection_operations"} {
		var count int64
		require.NoError(t, db.Table(table).Count(&count).Error)
		require.EqualValues(t, 1, count)
	}
	item, e := repo.ReadItem(ctx, scope, read.Receipt.ItemID)
	require.NoError(t, e)
	published, e := publications.Read(ctx, scope.OrganizationID, item.Source.PublicationID)
	require.NoError(t, e)
	require.Empty(t, published.Envelope.AssetCandidates)
	require.Empty(t, published.Snapshot.Images)
	snapshot := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: item.Source.ProductKey}, PublicationID: item.Source.PublicationID, Version: item.Source.Version, Snapshot: published.Snapshot}
	original := preparation.SourceItem{CollectionItemID: item.ID, Source: item.Source}
	listingImage, e := reopened.ReadPODPrivateListingImage(ctx, scope, original, snapshot)
	require.NoError(t, e)
	require.Equal(t, private.ArtifactID, listingImage.ArtifactID)
	require.Equal(t, private.ApprovalID, listingImage.ApprovalID)
	require.Equal(t, private.SHA256, listingImage.SHA256)
	require.Equal(t, "19.95", listingImage.ApprovedPrice)
	originalBytes, e := reopened.ReadPODPrivateListingBytes(ctx, scope, original, snapshot, listingImage)
	require.NoError(t, e)
	require.Equal(t, raw.Bytes(), originalBytes)
	unrelated := listingImage
	unrelated.ArtifactID = uuid.NewString()
	_, e = reopened.ReadPODPrivateListingBytes(ctx, scope, original, snapshot, unrelated)
	require.ErrorIs(t, e, collection.ErrConflict)
	stale := snapshot
	stale.Version++
	_, e = reopened.ReadPODPrivateListingImage(ctx, scope, original, stale)
	require.ErrorIs(t, e, collection.ErrConflict)
	// Run the existing Preparation Transfer and Target owner on the same real
	// PostgreSQL product/record store. It is not a second Shopify write path.
	require.NoError(t, prepstore.InstallSchema(db))
	require.NoError(t, recordstore.InstallSchema(db))
	identity := authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	collections, e := collection.NewService(repo, auth, podUnusedAcquisitions{})
	require.NoError(t, e)
	snapshots, e := catalogstore.NewBoundedSnapshotReader(db, 2<<20)
	require.NoError(t, e)
	collections.WithSnapshots(snapshots)
	preparations, e := prepstore.NewRepository(ctx, db)
	require.NoError(t, e)
	preparationService, e := preparation.NewService(preparations, collections, auth)
	require.NoError(t, e)
	batch, e := repo.ReadBatch(ctx, scope, read.Receipt.BatchID)
	require.NoError(t, e)
	transfer, e := preparationService.Transfer(ctx, uuid.NewString(), preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{read.Receipt.ItemID}})
	require.NoError(t, e)
	page, e := preparationService.ListSources(ctx, transfer.Preparation.ID, collection.Query{Limit: 10})
	require.NoError(t, e)
	require.Len(t, page.Items, 1)
	source := page.Items[0]
	selections, e := preparation.NewSourceSelector(preparationService, collections, preparations, snapshots)
	require.NoError(t, e)
	targetRows, e := recordstore.NewRepository(ctx, db)
	require.NoError(t, e)
	var gate podFixtureGate
	merchant := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: scope.OrganizationID, StoreID: uuid.NewString(), ApplicationID: "gid://shopify/App/812", ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}, StoreVersion: 1, ConnectionRevision: 1, SupplierIdentityHash: collection.Digest("test-only shop installation")}
	if hooks == nil {
		gate = newPODFixtureGate(t, ctx, db)
	} else {
		hooks.beforeTarget(ctx, db, scope, merchant, source, snapshot, listingImage)
	}
	targets, e := target.NewTargetService(target.TargetDependencies{Sources: selections, Products: target.OriginalTargetProduct{}, Assets: uploadAssets{inventory: asset.ApprovedAssetInventory{Scope: asset.InventoryScope{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}}}, Rules: uploadRules{}, Records: targetRows, Images: uploadProbe{}, Authorizer: auth, ShopifyStores: podComposedStore{merchant}, PODPrivateImage: reopened.ReadPODPrivateListingImage})
	require.NoError(t, e)
	preparedTarget, e := targets.Create(ctx, uuid.NewString(), target.TargetInput{SourceID: source.ID, StoreID: merchant.StoreID, EffectiveVersion: 1, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"19.95"}}})
	require.NoError(t, e)
	stored, e := targetRows.ReadTargetHead(ctx, scope, preparedTarget.Record.TargetID)
	require.NoError(t, e)
	require.Equal(t, &listingImage, stored.PODPrivateMainImage)
	require.Empty(t, stored.Shopify.Images)
	if hooks != nil {
		hooks.afterTarget(ctx, db, scope, stored, originalBytes, snapshot, func(c context.Context, tx *gorm.DB, currentHead catalog.PublishedSnapshot) (target.PODPrivateMainImage, error) {
			var e error
			current := reopened
			current.Publications, e = productsourcing.NewOwnHistoryReader(tx)
			if e != nil {
				return target.PODPrivateMainImage{}, e
			}
			current.Reads, e = collectionstore.NewRepository(c, tx, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
				return productsourcing.NewOwnProductWriter(tx, auth)
			})
			if e != nil {
				return target.PODPrivateMainImage{}, e
			}
			return current.ReadPODPrivateListingImage(c, scope, source, currentHead)
		}, func() { auth.scope.MemberID = "revoked-member" })
		return
	}
	const staged = "https://shopify-staged-uploads.storage.googleapis.com/tmp/isolated/pod-main.png"
	fake := &podStagingFixture{stage: func(b [][]byte) ([]string, error) {
		require.Equal(t, [][]byte{raw.Bytes()}, b)
		require.NotEqual(t, printArtwork.Bytes(), b[0])
		require.NotContains(t, string(b[0]), render)
		return []string{staged}, nil
	}}
	assembled, e := stagePODPrivateMainImage(ctx, scope, stored, podPrivateImageTrialDeps{
		facts: func(c context.Context) (podPrivateImageFacts, error) {
			current, e := targetRows.ReadTargetHead(c, scope, stored.TargetID)
			if e != nil {
				return podPrivateImageFacts{}, e
			}
			currentRef, e := reopened.ReadPODPrivateListingImage(c, scope, source, snapshot)
			if e != nil {
				return podPrivateImageFacts{}, e
			}
			return podPrivateImageFacts{Owner: scope, RecordHash: collection.Digest(current), ApprovalHash: collection.Digest(currentRef), BindingHash: collection.Digest(merchant), PartnerDevelopment: true, NoPriorEffectVerified: gate.Fresh(c, db)}, nil
		},
		read: func(c context.Context, owner collection.Scope, expected target.PODPrivateMainImage) ([]byte, error) {
			return reopened.ReadPODPrivateListingBytes(c, owner, source, snapshot, expected)
		},
		verifiedStager: func(_ context.Context, s collection.Scope, b storecenter.ProductMerchantBinding) (podPrivateStagingLease, error) {
			require.Equal(t, scope, s)
			require.Equal(t, merchant, b)
			return podPrivateStagingLease{Owner: scope, Binding: merchant, PartnerDevelopment: true, Writer: fake}, nil
		},
	})
	require.NoError(t, e)
	require.Equal(t, 1, fake.calls)
	require.Equal(t, []shopify.DraftImage{{URL: staged}}, assembled.Images)
	require.Equal(t, 1, assembled.Variants[0].ImageIndex)
	require.Equal(t, "TEE-M", assembled.Variants[0].SKU)
	stored, e = targetRows.ReadTargetHead(ctx, scope, stored.TargetID)
	require.NoError(t, e)
	require.Empty(t, stored.Shopify.Images, "temporary stage URL must not change saved Target")
	var targetsWritten int64
	require.NoError(t, db.Table("listing_target_records").Count(&targetsWritten).Error)
	require.EqualValues(t, 1, targetsWritten)
	frozen := collection.Digest(stored)
	rebound := stored
	rebound.Merchant.StoreVersion++
	require.ErrorIs(t, gate.Consume(ctx, db, scope, rebound, frozen), shopifyguard.ErrConflict)
	verifyPODFixtureDraft(t, ctx, stored, assembled, func() error { return gate.Consume(ctx, db, scope, stored, frozen) })
	var dispatches int64
	require.NoError(t, db.Table("listing_shopify_dispatches").Count(&dispatches).Error)
	require.EqualValues(t, 1, dispatches)
	auth.scope.MemberID = "different-member"
	_, e = reopened.Read(ctx, p.OperationID)
	require.ErrorIs(t, e, collection.ErrForbidden)
}

type podUnusedAcquisitions struct {
	sourcing.PublishedAcquisitionReader
}
type podComposedStore struct {
	binding storecenter.ProductMerchantBinding
}

func (s podComposedStore) ShopifyTargetBinding(_ context.Context, owner collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
	if owner.OrganizationID != s.binding.OrganizationID || id != s.binding.StoreID {
		return storecenter.ProductMerchantBinding{}, target.ErrForbidden
	}
	return s.binding, nil
}

type podPublicHashFixture struct{ raw []byte }

func (f podPublicHashFixture) ReadVerifiedRender(context.Context, collection.Scope, pod.QualifiedFinished, int) (productsourcing.VerifiedPODRender, error) {
	return productsourcing.VerifiedPODRender{PublicProductMediaApproved: true, Bytes: f.raw, SHA256: fmt.Sprintf("%x", sha256.Sum256(f.raw))}, nil
}
