package assetpersistence

import (
	"context"
	"fmt"
	"strings"
	"testing"

	asset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type ownMainSource struct{ s asset.SourceSelection }

func (r *ownMainSource) ReadSourceSelection(context.Context, asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	return r.s, nil
}

func TestDirectOriginalUsesExactOwnerKeyAndKeepsInventory(t *testing.T) {
	ctx := context.Background()
	db := openRepositoryTestDB(t)
	require.NoError(t, AutoMigrate(db))
	repo, err := NewRepository(db)
	require.NoError(t, err)
	reader := repo.(asset.ApprovalCommitReader)
	pre := setCommit("secondaries", asset.ImageInventoryHead{})
	pre.Assets[1].Presentation.Color = "red"
	pre.Assets[1].Presentation.Order = 1
	pre.ImageSet.Digest = asset.ImageSetSelectionDigest(pre)
	_, err = repo.CommitApproval(ctx, pre)
	require.NoError(t, err)
	url := "https://example.com/original.jpg"
	source := &ownMainSource{asset.SourceSelection{TenantID: pre.TenantID, ActorID: "actor", MemberID: "member", OwnProduct: true, ProductKey: pre.ProductKey, ItemID: "supply-item", OriginalPublicationID: "original-publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product", Images: []asset.SourceImage{{ID: "original", URL: url, ReferenceHash: asset.ReferenceHash("original", url)}}}}
	svc, err := asset.NewSourceApprovalService(source, repo, reader)
	require.NoError(t, err)
	current := true
	svc.WithUploadedOriginals(nil, func(ctx context.Context, r asset.SourceSelectionRequest) error {
		if !current {
			return asset.ErrUploadedOriginalsChanged
		}
		return nil
	})
	scope := asset.InventoryScope{TenantID: pre.TenantID, ProductKey: pre.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1}
	inv, err := repo.(asset.ImageSetInventoryReader).ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	cmd := asset.AdoptMissingMainCommand{ActionID: "adopt", Selection: asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: source.s.ItemID, OriginalPublicationID: source.s.OriginalPublicationID, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}, OriginalID: "original", ExpectedHead: inv.Head}
	_, err = svc.ReadMissingMainAdoption(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrApprovedAssetsNotReady)
	bad := cmd
	bad.ExpectedHead.PayloadHash = strings.Repeat("b", 64)
	_, err = svc.AdoptMissingMain(ctx, bad)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	current = false
	_, err = svc.AdoptMissingMain(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrUploadedOriginalsChanged)
	_, err = reader.ReadApprovalCommit(ctx, pre.TenantID, cmd.ActionID)
	require.ErrorIs(t, err, asset.ErrApprovedAssetsNotReady)
	current = true
	rec, err := svc.AdoptMissingMain(ctx, cmd)
	require.NoError(t, err)
	after, err := repo.(asset.ImageSetInventoryReader).ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, cmd.ActionID, after.Head.ActionID)
	require.Len(t, after.Assets, 3)
	main := after.Assets[0]
	require.Equal(t, asset.RoleMain, main.Role)
	require.Equal(t, asset.OriginHumanSource, main.OriginKind())
	require.Empty(t, main.RunID)
	require.Zero(t, main.Width)
	require.Zero(t, main.Height)
	require.Equal(t, url, main.URL)
	for i, old := range pre.Assets {
		a := after.Assets[i+1]
		require.NotEqual(t, old.ID, a.ID)
		a.ID = old.ID
		require.Equal(t, old, a)
	}
	original, err := reader.ReadApprovalCommit(ctx, pre.TenantID, pre.ActionID)
	require.NoError(t, err)
	require.Equal(t, pre, original)
	exact, err := svc.ReadMissingMainAdoption(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, rec, exact)
	replay, err := svc.AdoptMissingMain(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, rec, replay)
	_, err = svc.ReadMissingMainAdoption(ctx, bad)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	other := cmd
	other.ActionID = "different"
	other.ExpectedHead = after.Head
	_, err = svc.AdoptMissingMain(ctx, other)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	source.s.MemberID = "another-member"
	_, err = svc.ReadMissingMainAdoption(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
}

// injectBeforeCommit emulates a competing owner winning after the human's
// preview and the service's inventory read, before the real SQL transaction.
type injectBeforeCommit struct {
	asset.Repository
	asset.ImageSetInventoryReader
	store     asset.GuardedSourceApprovalRepository
	intervene func()
}

func (r *injectBeforeCommit) CommitSourceApproval(ctx context.Context, c asset.ApprovalCommit, guard func(context.Context) error) (asset.ApprovalReceipt, error) {
	if r.intervene != nil {
		fn := r.intervene
		r.intervene = nil
		fn()
	}
	return r.store.CommitSourceApproval(ctx, c, guard)
}

func TestDirectOriginalFencesAfterReadAndVerifiesManagedBytes(t *testing.T) {
	ctx := context.Background()
	db := openRepositoryTestDB(t)
	require.NoError(t, AutoMigrate(db))
	raw, err := NewRepository(db)
	require.NoError(t, err)
	reader := raw.(asset.ApprovalCommitReader)
	repo := &injectBeforeCommit{Repository: raw, ImageSetInventoryReader: raw.(asset.ImageSetInventoryReader), store: raw.(asset.GuardedSourceApprovalRepository)}
	url := "https://media.example.org/private-original"
	source := &ownMainSource{asset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", OwnProduct: true, ProductKey: "product", ItemID: "supply", OriginalPublicationID: "pub", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 2, ApplyReceiptID: "apply", TargetPlatform: "product", Images: []asset.SourceImage{{ID: "original", URL: url, ReferenceHash: asset.ReferenceHash("original", url)}}}}
	cmd := asset.AdoptMissingMainCommand{ActionID: "mine", Selection: asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: "supply", OriginalPublicationID: "pub", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 2, ApplyReceiptID: "apply", TargetPlatform: "product"}, OriginalID: "original", Managed: true}
	svc, err := asset.NewSourceApprovalService(source, repo, reader)
	require.NoError(t, err)
	media := asset.ManualImageReference{Hash: strings.Repeat("a", 64), Bytes: 371}
	reads := 0
	guard := func(context.Context, asset.SourceSelectionRequest) error { return nil }
	svc.WithUploadedOriginals(nil, guard)
	_, err = svc.AdoptMissingMain(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	svc.WithUploadedOriginals(func(ctx context.Context, actor, ref string) (asset.UploadedOriginal, error) {
		require.Equal(t, "actor", actor)
		require.Equal(t, url, ref)
		reads++
		return asset.UploadedOriginal{Media: media, Width: 570, Height: 900}, nil
	}, guard)
	competing := sourceCommit("competing", 2, "existing")
	competing.ProductKey = "product"
	competing.TenantID = "org"
	competing.TargetPlatform = "product"
	competing.Assets[0].Role = asset.RoleGallery
	repo.intervene = func() { _, e := raw.CommitApproval(ctx, competing); require.NoError(t, e) }
	_, err = svc.AdoptMissingMain(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	_, err = reader.ReadApprovalCommit(ctx, "org", "mine")
	require.ErrorIs(t, err, asset.ErrApprovedAssetsNotReady)
	scope := asset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 2}
	rebased, err := repo.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, "competing", rebased.ApprovalActionID)
	require.Equal(t, competing.Assets, rebased.Assets)
	cmd.ActionID = "fresh"
	cmd.ExpectedHead = rebased.Head
	receipt, err := svc.AdoptMissingMain(ctx, cmd)
	require.NoError(t, err)
	require.Len(t, receipt.AssetIDs, 2)
	exact, err := reader.ReadApprovalCommit(ctx, "org", "fresh")
	require.NoError(t, err)
	require.Nil(t, exact.ImageSet)
	require.Equal(t, cmd, *exact.MissingMain)
	main := exact.Assets[0]
	require.Equal(t, "source-media-"+media.Hash, main.SourceAssetID)
	require.Equal(t, media, *main.SourceApproval.ManualMedia)
	require.Equal(t, 570, main.Width)
	require.Equal(t, 900, main.Height)
	require.NotEqual(t, media.Hash, main.SourceApproval.ReferenceHash, "published URL reference and stored byte digest are separate evidence")
	later := sourceCommit("later", 2, "alternate")
	later.ProductKey = "product"
	later.TenantID = "org"
	later.TargetPlatform = "product"
	_, err = raw.CommitApproval(ctx, later)
	require.NoError(t, err)
	withoutGuard := asset.CloneApprovalCommit(exact)
	_, err = raw.CommitApproval(ctx, withoutGuard)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	read, err := svc.ReadMissingMainAdoption(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, receipt, read)
	same, err := svc.AdoptMissingMain(ctx, cmd)
	require.NoError(t, err)
	require.Equal(t, receipt, same)
	require.Equal(t, 2, reads, "lost response reads original receipt without new private byte reads")
	final, err := repo.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, "later", final.ApprovalActionID)
	require.Equal(t, later.Assets, final.Assets)
	cmd.Managed = false
	_, err = svc.ReadMissingMainAdoption(ctx, cmd)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
}

func TestDirectOriginalCapacityAndScopedCopies(t *testing.T) {
	for _, count := range []int{39, 40} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			ctx := context.Background()
			db := openRepositoryTestDB(t)
			require.NoError(t, AutoMigrate(db))
			raw, e := NewRepository(db)
			require.NoError(t, e)
			reader := raw.(asset.ApprovalCommitReader)
			invReader := raw.(asset.ImageSetInventoryReader)
			pre := asset.ApprovalCommit{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1, ActionID: "photos"}
			for i := 0; i < count; i++ {
				id := fmt.Sprintf("a%02d", i)
				a := asset.ApprovedAsset{ID: id, Role: asset.RoleGallery, URL: "https://img.example.org/" + id, SlotID: id, RunID: "saved-run", PlanRevision: 1, Attempt: 1, GenerationEvidence: &asset.GenerationEvidence{ArtifactHash: strings.Repeat("c", 64)}, Operations: []string{"adopted"}}
				if i%2 == 0 {
					a.Presentation = &asset.ImagePresentation{Group: "carousel", Order: i/2 + 1}
					a.SelectionReceipt = &asset.SelectionReceipt{ActionID: "previous", AssetID: "prev-" + id}
				} else {
					a.Presentation = &asset.ImagePresentation{Group: "detail", Color: "red", Order: i/2 + 1}
				}
				pre.Assets = append(pre.Assets, a)
			}
			_, e = raw.CommitApproval(ctx, pre)
			require.NoError(t, e)
			scope := asset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1}
			base, e := invReader.ReadImageSetInventory(ctx, scope)
			require.NoError(t, e)
			url := "https://img.example.org/main"
			src := &ownMainSource{asset.SourceSelection{TenantID: "org", ActorID: "a", MemberID: "m", OwnProduct: true, ProductKey: "product", ItemID: "item", OriginalPublicationID: "pub", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product", Images: []asset.SourceImage{{ID: "main", URL: url, ReferenceHash: asset.ReferenceHash("main", url)}}}}
			c := asset.AdoptMissingMainCommand{ActionID: "new", Selection: asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: "item", OriginalPublicationID: "pub", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}, OriginalID: "main", ExpectedHead: base.Head}
			service, e := asset.NewSourceApprovalService(src, raw, reader)
			require.NoError(t, e)
			service.WithUploadedOriginals(nil, func(context.Context, asset.SourceSelectionRequest) error { return nil })
			_, e = service.AdoptMissingMain(ctx, c)
			if count == 40 {
				require.ErrorIs(t, e, asset.ErrApprovalConflict)
				_, e = reader.ReadApprovalCommit(ctx, "org", "new")
				require.ErrorIs(t, e, asset.ErrApprovedAssetsNotReady)
				return
			}
			require.NoError(t, e)
			cur, e := invReader.ReadImageSetInventory(ctx, scope)
			require.NoError(t, e)
			require.Len(t, cur.Assets, count+1)
			for i, old := range base.Assets {
				copied := cur.Assets[i+1]
				require.NotEqual(t, old.ID, copied.ID)
				copied.ID = old.ID
				if old.Presentation.Group == "carousel" {
					require.NotNil(t, copied.SelectionReceipt)
					require.Equal(t, "previous", copied.SelectionReceipt.ActionID)
					copied.Presentation.Order--
				} else {
					require.Equal(t, asset.SelectionReceipt{ActionID: "photos", AssetID: old.ID}, *copied.SelectionReceipt)
					copied.SelectionReceipt = nil
				}
				require.Equal(t, old, copied)
			}
		})
	}
}
