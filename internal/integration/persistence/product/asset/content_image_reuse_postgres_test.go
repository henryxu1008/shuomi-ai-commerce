package assetpersistence

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type contentReuseSource struct{ productasset.SourceSelection }

func (r contentReuseSource) ReadSourceSelection(context.Context, productasset.SourceSelectionRequest) (productasset.SourceSelection, error) {
	return r.SourceSelection, nil
}

type unusedImageSetPorts struct {
	productasset.ImageCandidateSelectionReader
	productasset.ImageSetTargetResolver
}

func TestPostgresContentMainReuseIsVersionedAndCannotReplace(t *testing.T) {
	dsn := os.Getenv("ISSUE487_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL ISSUE487_TEST_DSN")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	schema := "content_reuse_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE SCHEMA "+schema).Error)
	db, err := gorm.Open(postgres.Open(approvalSchemaDSN(dsn, schema)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	t.Cleanup(func() {
		pool, _ := db.DB()
		_ = pool.Close()
		_ = root.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		pool, _ = root.DB()
		_ = pool.Close()
	})
	require.NoError(t, AutoMigrate(db))
	ctx := context.Background()
	repo := &repository{db: db}
	hash := strings.Repeat("a", 64)
	first := setCommit("original", productasset.ImageInventoryHead{})
	first.ImageSet.Source.ContextKind = "supply"
	first.ImageSet.Results = []productasset.ImageSetResultBinding{{RunID: "image-run", PlanRevision: 1, ResultDigest: hash}}
	first.Assets = []productasset.ApprovedAsset{{ID: "original-image", Role: productasset.RoleMain, URL: "https://managed.example/white.png",
		RunID: "image-run", PlanRevision: 1, SlotID: "main", Attempt: 1, Width: 1024, Height: 1024,
		GenerationEvidence: &productasset.GenerationEvidence{IntentID: hash, Fingerprint: hash, ArtifactHash: hash, ProviderUsageProofDigest: hash},
		Presentation:       &productasset.ImagePresentation{Group: "carousel", Order: 1}}}
	first.ImageSet.Digest = productasset.ImageSetSelectionDigest(first)
	_, err = repo.CommitApproval(ctx, first)
	require.NoError(t, err)
	old := productasset.InventoryScope{TenantID: first.TenantID, ProductKey: first.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}
	initial, err := repo.ReadImageSetInventory(ctx, old)
	require.NoError(t, err)
	makeCommit := func(action string, expected productasset.ImageInventoryHead) productasset.ApprovalCommit {
		next := productasset.CloneApprovalCommit(first)
		next.ActionID = action
		next.SourceSnapshotVersion = 2
		next.ImageSet.Source.EffectiveCatalogVersion = 2
		next.ImageSet.Source.ApplyReceiptID = "apply-2"
		next.ImageSet.ExpectedHead = expected
		next.ImageSet.Results = nil
		next.ImageSet.ContentImageReuse = &productasset.ContentImageReuseProof{OldVersion: 1, OldActionID: first.ActionID,
			OldAssetID: first.Assets[0].ID, TargetPublicationID: "review:apply-2", LineageDigest: hash}
		next.Assets[0].ID = "selected-" + action
		next.Assets[0].SelectionReceipt = &productasset.SelectionReceipt{ActionID: first.ActionID, AssetID: first.Assets[0].ID}
		next.ImageSet.Digest = productasset.ImageSetSelectionDigest(next)
		return next
	}
	guard := func(context.Context) error { return nil }
	forged := makeCommit("changed-bytes", initial.Head)
	forged.Assets[0].URL = "https://managed.example/different.png"
	forged.ImageSet.Digest = productasset.ImageSetSelectionDigest(forged)
	_, err = repo.CommitSourceApproval(ctx, forged, guard)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)

	target := makeCommit("shape", initial.Head).ImageSet.Source
	source := contentReuseSource{productasset.SourceSelection{ContextKind: target.ContextKind, TenantID: first.TenantID, ActorID: "actor", MemberID: "member",
		ItemID: target.ItemID, ProductKey: first.ProductKey, OriginalPublicationID: target.OriginalPublicationID,
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 2, ApplyReceiptID: target.ApplyReceiptID, TargetPlatform: "product", OwnProduct: true}}
	unused := unusedImageSetPorts{}
	service, err := productasset.NewImageSetService(source, repo, repo, repo, unused, unused)
	require.NoError(t, err)
	access := productasset.ContentImageReuseAccess{
		Authorize: func(context.Context, productasset.SourceSelection) error { return nil },
		Current: func(context.Context) (productasset.ContentImageReuseSource, error) {
			return productasset.ContentImageReuseSource{Target: target, PriorVersion: 1, PublicationID: "review:apply-2", LineageDigest: hash}, nil
		},
		VerifyObject: func(_ context.Context, _ productasset.SourceSelection, image productasset.ApprovedAsset) error {
			if image.ID != first.Assets[0].ID || image.GenerationEvidence.ArtifactHash != hash {
				return productasset.ErrApprovalConflict
			}
			return nil
		},
	}
	preview, err := service.PreviewContentMainImage(ctx, target, access)
	require.NoError(t, err)
	require.Equal(t, first.Assets[0].URL, preview.URL)
	_, err = service.ConfirmContentMainImage(ctx, "different-preview", strings.Repeat("b", 64), target, access)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)

	type result struct {
		action string
		err    error
	}
	start := make(chan struct{})
	done := make(chan result, 2)
	for _, action := range []string{"choose-a", "choose-b"} {
		go func() {
			<-start
			_, err := service.ConfirmContentMainImage(ctx, action, preview.Digest, target, access)
			done <- result{action, err}
		}()
	}
	close(start)
	winner, loser := <-done, <-done
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.True(t, errors.Is(loser.err, productasset.ErrApprovalConflict))
	v2 := old
	v2.SourceSnapshotVersion = 2
	accepted, err := repo.ReadImageSetInventory(ctx, v2)
	require.NoError(t, err)
	require.Equal(t, winner.action, accepted.ApprovalActionID)
	require.Equal(t, first.Assets[0].GenerationEvidence, accepted.Assets[0].GenerationEvidence)
	_, err = repo.CommitSourceApproval(ctx, makeCommit("replace-current", accepted.Head), guard)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict, "even a current global head cannot initialize a populated target version")
	access.Current = func(context.Context) (productasset.ContentImageReuseSource, error) {
		return productasset.ContentImageReuseSource{}, productasset.ErrApprovalConflict
	}
	replay, err := service.ConfirmContentMainImage(ctx, winner.action, preview.Digest, target, access)
	require.NoError(t, err, "the immutable receipt is read before the changed Catalog guard or Asset head")
	require.Equal(t, []string{accepted.Assets[0].ID}, replay.AssetIDs)
	_, err = service.ConfirmContentMainImage(ctx, winner.action, strings.Repeat("b", 64), target, access)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)
	retained, err := repo.ReadImageSetInventory(ctx, old)
	require.NoError(t, err)
	require.Equal(t, initial.ApprovalActionID, retained.ApprovalActionID)
	require.Equal(t, initial.Assets, retained.Assets)
}
