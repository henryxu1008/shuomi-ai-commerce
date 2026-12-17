package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"os"
	"testing"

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
	Receipt PODApprovedRenderReceipt
}

func (r podPGRender) ReadVerifiedRender(_ context.Context, scope collection.Scope, f pod.QualifiedFinished, slot int) (VerifiedPODRender, error) {
	p := r.Receipt
	if !p.matches(scope, f.Reference(), slot) {
		return VerifiedPODRender{}, collection.ErrConflict
	}
	return VerifiedPODRender{Bytes: bytes.Clone(r.Value), SHA256: p.SHA256, PrivateApproval: &p}, nil
}
func TestPODPreparationUsesActualOwnPostgresAndReadsOriginalReceipt(t *testing.T) {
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
	require.NoError(t, InstallSchema(db))
	require.NoError(t, collectionstore.InstallSchema(db))

	scope := collection.Scope{OrganizationID: "pod-fixture-tenant", ActorID: "creator", MemberID: "member-a"}
	auth := &podPGAuth{scope: scope}
	repo, e := collectionstore.NewRepository(ctx, db, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) { return NewOwnProductWriter(tx, auth) })
	require.NoError(t, e)
	inputRef := func(kind string) pod.InputReference {
		return pod.InputReference{ItemID: uuid.NewString(), Revision: 1, Source: collection.Source{ProductKey: kind + "-placeholder", PublicationID: uuid.NewString(), Version: 1, Kind: kind}}
	}
	p := pod.Plan{OperationID: uuid.NewString(), Scope: scope, Binding: pod.AccountBinding{ID: "binding-a", Revision: "revision-a", MerchantID: "36811", ProtocolRevision: pod.ProtocolRevision},
		Template:     pod.TemplateManifest{ParentID: "95146", VariantID: "95147", PrototypeID: "730897612975054849", GroupID: "15261", Type: "FREE", Layers: []pod.EditableLayer{{ID: "730897620537384960", Width: 567, Height: 850, PrintWidth: 1334, PrintHeight: 2000}}, RenderFiles: []pod.RenderFile{{ID: "753068348962332672", Thumbnail: "http://e.sdspod.com/builds?content=test"}}},
		TemplateItem: inputRef("sds_template"), Artwork: pod.ArtworkReference{Input: inputRef("own"), Version: 1, ActionID: uuid.NewString(), AssetID: "approved-a", Hash: collection.Digest("artwork"), Bytes: 1200, Width: 100, Height: 150, MediaType: "image/png"}, Transforms: []pod.Transform{{LayerID: "730897620537384960", X: 0.5, Y: 0.5, Scale: 1}}, Name: "Isolated POD T-shirt"}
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
	require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	publications, e := NewOwnHistoryReader(db)
	require.NoError(t, e)
	private := PODApprovedRenderReceipt{Owner: scope, OperationID: p.OperationID, FinishedID: ref.ID, FinishedDigest: ref.EvidenceDigest, MerchantID: ref.MerchantID, Slot: 0, ApprovalID: uuid.NewString(), ArtifactID: uuid.NewString(), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())), MIME: "image/png", Bytes: int64(raw.Len())}
	service := PODShopifyPreparation{Reads: repo, Publications: publications, Receiver: PODShopifyDraftReceiver{Authorization: auth, Finished: src, Render: podPGRender{Value: raw.Bytes(), Receipt: private}, Collections: repo, AllowPrivateRender: true}}
	in := pod.ShopifyPreparationInput{SKU: "TEE-M", Color: "Black", Size: "M", Price: "19.95", Currency: "USD"}
	_, e = service.Read(ctx, p.OperationID)
	require.Error(t, e)
	preview, e := service.Preview(ctx, p.OperationID, in)
	require.NoError(t, e)
	require.Equal(t, "READY_TO_CONFIRM", preview.Status)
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
	reopened.Reads, e = collectionstore.NewRepository(ctx, db, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) { return NewOwnProductWriter(tx, auth) })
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
	auth.scope.MemberID = "different-member"
	_, e = reopened.Read(ctx, p.OperationID)
	require.ErrorIs(t, e, collection.ErrForbidden)
}
