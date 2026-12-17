package submissionpersistence_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	copydraftadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listingrecordstore"
	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func testCopyDraftPostgres(t *testing.T, ctx context.Context, db *gorm.DB, saved record.TargetRecord, r submission.OfficialReceipt) {
	t.Helper()
	require.NoError(t, copydraftstore.InstallSchema(db))
	require.NoError(t, copydraftstore.InstallSchema(db), "an opted-in schema install is repeatable")
	repo, err := copydraftadapter.NewCopyDraftRepository(ctx, db)
	require.NoError(t, err)
	sc := r.Owner
	item := collection.Item{ID: saved.Source.CollectionItemID, Source: saved.Source.Source, Revision: saved.Source.CollectionRevision}
	require.NoError(t, db.Raw("SELECT batch_id FROM public.product_collection_items WHERE id=?", item.ID).Scan(&item.BatchID).Error)
	identity := catalog.SnapshotIdentity{TenantID: sc.OrganizationID, ProductKey: item.Source.ProductKey}
	cat, err := catalogstore.NewRepository(db)
	require.NoError(t, err)
	base := catalog.PublishedSnapshot{Identity: identity, Version: saved.EffectiveVersion, PublicationID: item.Source.PublicationID, Snapshot: catalog.ProductSnapshot{Title: "Fixture"}}
	require.NoError(t, db.Create(&catalogstore.SnapshotHeadRecord{TenantID: identity.TenantID, ProductKey: identity.ProductKey, CurrentVersion: base.Version, PublicationID: base.PublicationID}).Error)
	// The upstream Review chain is exercised by the app-slice tests. This
	// storage test pins a synthetic approved version onto an actual receipt.
	origin := copydraft.Origin{ReceiptID: r.ID, SourceID: saved.Source.ID, RecordID: saved.ID, RecordRevision: saved.Revision,
		ProductVersion: base.Version, PublicationID: base.PublicationID, ProductHash: collection.Digest(base.Snapshot), ApplyReceiptID: uuid.NewString(),
		ApplyRevision: 2, ApprovalHash: collection.Digest("synthetic approval"), Language: "en-US"}
	target := copydraft.Target{Scope: sc, ItemID: item.ID, ProductKey: item.Source.ProductKey, StoreID: uuid.NewString()}
	commit := func(to copydraft.Target, title string, expected int64) copydraft.Commit {
		return copydraft.Commit{Target: to, Item: item, Origin: origin, Key: uuid.NewString(), CheckAccess: func(context.Context) error { return nil },
			Input: copydraft.SaveInput{ReceiptID: origin.ReceiptID, OriginProof: origin.Proof(sc, item), TargetProof: collection.Digest("isolated store " + to.StoreID), ExpectedRevision: expected,
				Content: copydraft.Text{Title: title, Description: "Prepared text, still needs review"}}}
	}
	initial := commit(target, "first", 0)
	first, err := repo.Append(ctx, initial)
	require.NoError(t, err)
	again, err := repo.Append(ctx, initial)
	require.NoError(t, err)
	require.Equal(t, first, again)
	stored, err := repo.Latest(ctx, target)
	require.NoError(t, err)
	require.Equal(t, first, stored)
	altered := initial
	altered.Input.Content.Title = "diff payload"
	_, err = repo.Append(ctx, altered)
	require.ErrorIs(t, err, preparation.ErrConflict)
	other := target
	other.StoreID = uuid.NewString()
	_, err = repo.Latest(ctx, other)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	fromOther := commit(other, "another store", 0)
	reuseKey := fromOther
	reuseKey.Key = initial.Key
	_, err = repo.Append(ctx, reuseKey)
	require.ErrorIs(t, err, preparation.ErrConflict)
	separate, err := repo.Append(ctx, fromOther)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, separate.ID)

	type result struct {
		value copydraft.Revision
		err   error
	}
	results := make(chan result, 2)
	for _, title := range []string{"edit A", "edit B"} {
		go func(c copydraft.Commit) { v, e := repo.Append(ctx, c); results <- result{v, e} }(commit(target, title, 1))
	}
	n := 0
	for range 2 {
		got := <-results
		if got.err == nil {
			n++
			require.Equal(t, int64(2), got.value.Revision)
		} else {
			require.ErrorIs(t, got.err, preparation.ErrConflict)
		}
	}
	require.Equal(t, 1, n)
	again, err = repo.Command(ctx, sc, initial.Key)
	require.NoError(t, err)
	require.Equal(t, first, again, "command recovery does not return head")
	again, err = repo.Append(ctx, initial)
	require.NoError(t, err)
	require.Equal(t, first, again, "lost response to revision 1 recovers revision 1")
	denied := commit(target, "revoked while saving", 2)
	denied.CheckAccess = func(context.Context) error { return preparation.ErrForbidden }
	_, err = repo.Append(ctx, denied)
	require.ErrorIs(t, err, preparation.ErrForbidden)
	_, err = repo.Command(ctx, sc, denied.Key)
	require.ErrorIs(t, err, preparation.ErrNotFound, "no partial row")
	for n := 0; n < 4; n++ {
		wrong := target
		switch n {
		case 0:
			wrong.Scope.MemberID = "other"
		case 1:
			wrong.Scope.ActorID = "other"
		case 2:
			wrong.Scope.OrganizationID = "other"
		case 3:
			wrong.ItemID = uuid.NewString()
		}
		_, err = repo.Latest(ctx, wrong)
		require.ErrorIs(t, err, preparation.ErrNotFound)
	}
	var beforeOwner string
	require.NoError(t, db.Raw("SELECT body_hash FROM listing_submission_official_receipts WHERE attempt_id=?", r.ID).Scan(&beforeOwner).Error)
	require.Equal(t, collection.Digest(r), beforeOwner)
	stale := commit(target, "must not overwrite", 2)
	// Changing Catalog first must invalidate the expected source in the
	// database even when the application's preflight data was valid.
	collected := base.Snapshot
	collected.Title = "Product facts changed"
	newer, err := cat.PublishSnapshot(ctx, catalog.PublishRequest{Identity: identity, PublicationID: "changed:" + uuid.NewString(), Snapshot: collected, ExpectedBaseVersion: &base.Version})
	require.NoError(t, err)
	require.Greater(t, newer.Version, base.Version)
	_, err = repo.Append(ctx, stale)
	require.ErrorIs(t, err, preparation.ErrConflict)
	require.Equal(t, "first", first.Content.Title)
	var total int64
	require.NoError(t, db.Table(copydraftstore.Table).Count(&total).Error)
	require.Equal(t, int64(3), total)
	// This append-only table's minimum privileges do not include overwriting.
	name := "copy_draft_fixture_only"
	require.NoError(t, db.Exec("CREATE ROLE "+name+" NOLOGIN").Error)
	require.NoError(t, db.Exec("GRANT SELECT,INSERT ON public."+copydraftstore.Table+" TO "+name).Error)
	for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
		var ok bool
		require.NoError(t, db.Raw("SELECT has_table_privilege(?,?,?)", name, "public."+copydraftstore.Table, privilege).Scan(&ok).Error)
		require.Equal(t, privilege == "SELECT" || privilege == "INSERT", ok, fmt.Sprintf("unexpected runtime %s", privilege))
	}
}
