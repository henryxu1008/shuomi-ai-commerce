package preparationpersistence

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"testing"
	"time"
)

func TestPostgresTransferReceivedProductsRetainsKindsAndRejectsBlankTemplates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("received_supply"), tcpostgres.WithUsername("owner"), tcpostgres.WithPassword("isolated-test"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	dsn, err := c.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, catalogstore.AutoMigrate(db))
	require.NoError(t, collectionstore.InstallSchema(db))
	require.NoError(t, InstallSchema(db))
	scope := collection.Scope{"org", "actor", "member"}
	auth := fixedAuth{scope}
	collectionsRepo, err := collectionstore.NewRepository(ctx, db, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	collections, err := collection.NewService(collectionsRepo, auth, unusedSources{})
	require.NoError(t, err)
	repo, err := NewRepository(ctx, db)
	require.NoError(t, err)
	service, err := preparation.NewService(repo, collections, auth)
	require.NoError(t, err)
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	// Owner-only fixture tampering proves an old admission cannot silently serve.
	require.NoError(t, db.Exec(`ALTER TABLE listing_preparation_sources DROP CONSTRAINT listing_preparation_sources_source_kind_check;
 ALTER TABLE listing_preparation_sources ADD CONSTRAINT listing_preparation_sources_source_kind_check CHECK(source_kind IN ('acquisition','own'))`).Error)
	require.ErrorIs(t, VerifySchema(ctx, db), preparation.ErrUnavailable)
	require.NoError(t, db.Exec(`ALTER TABLE listing_preparation_sources DROP CONSTRAINT listing_preparation_sources_source_kind_check;
 ALTER TABLE listing_preparation_sources ADD CONSTRAINT listing_preparation_sources_source_kind_check CHECK(source_kind IN ('acquisition','own','market','sds_finished','amazon_data'))`).Error)
	require.NoError(t, VerifySchema(ctx, db))

	t.Run("own product and moved template", func(t *testing.T) {
		batch, own, template, key := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		require.NoError(t, db.Exec(`INSERT INTO product_collection_batches(organization_id,actor_id,member_id,id,name,kind,revision,created_at) VALUES(?,?,?,?,?,'own',2,now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, batch, "mixed").Error)
		for id, kind := range map[string]string{own: "own", template: "sds_template"} {
			product, publication := uuid.NewString(), uuid.NewString()
			require.NoError(t, db.Create(&catalogstore.SnapshotVersionRecord{TenantID: scope.OrganizationID, ProductKey: product, Version: 1, PublicationID: publication, PayloadHash: collection.Digest("source"), SnapshotJSON: []byte(`{"title":"mixed"}`)}).Error)
			require.NoError(t, db.Exec(`INSERT INTO product_collection_items(organization_id,actor_id,member_id,id,batch_id,product_key,publication_id,original_version,source_kind,source_operation_id,revision,created_at) VALUES(?,?,?,?,?,?,?,1,?,?,1,now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, id, batch, product, publication, kind, uuid.NewString()).Error)
		}
		current, e := collectionsRepo.ReadBatch(ctx, scope, batch)
		require.NoError(t, e)
		visible, e := collectionsRepo.ListBatches(ctx, scope, collection.Query{Limit: 10})
		require.NoError(t, e)
		require.Equal(t, []collection.Batch{current}, visible.Items)
		require.False(t, current.ListingTransferSupported)
		require.EqualValues(t, 2, current.Count)
		raw, e := json.Marshal(current)
		require.NoError(t, e)
		require.Contains(t, string(raw), `"selectableSourceKinds":["own"]`)
		input := preparation.TransferInput{BatchID: batch, ExpectedRevision: 2}
		for _, ids := range [][]string{nil, {}, {own, template}, {template}} {
			input.ItemIDs = ids
			_, e = service.Transfer(actor, key, input)
			require.ErrorIs(t, e, preparation.ErrInvalid)
			var n int64
			require.NoError(t, db.Table("listing_preparations").Where("command_key=?", key).Count(&n).Error)
			require.Zero(t, n)
		}
		input.ItemIDs = []string{own}
		r, e := service.Transfer(actor, key, input)
		require.NoError(t, e)
		sources, e := service.ListSources(actor, r.Preparation.ID, collection.Query{Limit: 10})
		require.NoError(t, e)
		require.Len(t, sources.Items, 1)
		require.Equal(t, own, sources.Items[0].CollectionItemID)
		input.ItemIDs = []string{}
		_, e = service.ReadTransfer(actor, key, input)
		require.ErrorIs(t, e, preparation.ErrInvalid)
		require.NoError(t, db.Exec("UPDATE product_collection_items SET archived_at=now() WHERE id=?", template).Error)
		require.NoError(t, db.Exec("UPDATE product_collection_batches SET revision=3 WHERE id=?", batch).Error)
		input.ItemIDs = []string{own}
		_, e = service.Transfer(actor, uuid.NewString(), input)
		require.ErrorIs(t, e, collection.ErrConflict)
		replayed, e := service.Transfer(actor, key, input)
		require.NoError(t, e)
		require.True(t, replayed.Replayed)
		current, e = collectionsRepo.ReadBatch(ctx, scope, batch)
		require.NoError(t, e)
		require.True(t, current.ListingTransferSupported)
		require.EqualValues(t, 1, current.Count)
		input.ExpectedRevision = 3
		input.ItemIDs = []string{}
		_, e = service.Transfer(actor, uuid.NewString(), input)
		require.ErrorIs(t, e, preparation.ErrInvalid)
	})
	for _, kind := range []string{"market", "sds_finished", "amazon_data", "sds_template", "custom_dataset"} {
		t.Run(kind, func(t *testing.T) {
			batch, item, product, publication, op, key := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			require.NoError(t, db.Exec(`INSERT INTO product_collection_batches(organization_id,actor_id,member_id,id,name,kind,revision,created_at) VALUES(?,?,?,?,?,'manual',1,now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, batch, "received").Error)
			require.NoError(t, db.Create(&catalogstore.SnapshotVersionRecord{TenantID: scope.OrganizationID, ProductKey: product, Version: 1, PublicationID: publication, PayloadHash: collection.Digest("source"), SnapshotJSON: []byte(`{"title":"received"}`)}).Error)
			require.NoError(t, db.Exec(`INSERT INTO product_collection_items(organization_id,actor_id,member_id,id,batch_id,product_key,publication_id,original_version,source_kind,source_operation_id,revision,created_at) VALUES(?,?,?,?,?,?,?,1,?,?,1,now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, item, batch, product, publication, kind, op).Error)
			visible, e := collectionsRepo.ListBatches(ctx, scope, collection.Query{Limit: 10})
			require.NoError(t, e)
			var found bool
			for _, candidate := range visible.Items {
				if candidate.ID == batch {
					found = true
					require.Equal(t, collection.ListingTransferKind(kind), candidate.ListingTransferSupported, kind)
				}
			}
			require.True(t, found)
			input := preparation.TransferInput{BatchID: batch, ExpectedRevision: 1}
			r, e := service.Transfer(actor, key, input)
			if !collection.ListingTransferKind(kind) {
				require.ErrorIs(t, e, preparation.ErrInvalid)
				var n int64
				require.NoError(t, db.Table("listing_preparations").Where("command_key=?", key).Count(&n).Error)
				require.Zero(t, n)
				return
			}
			require.NoError(t, e)
			items, e := service.ListSources(actor, r.Preparation.ID, collection.Query{Limit: 10})
			require.NoError(t, e)
			require.Len(t, items.Items, 1)
			require.Equal(t, kind, items.Items[0].Source.Kind)
			require.Equal(t, op, items.Items[0].Source.OperationID)
			require.Equal(t, publication, items.Items[0].Source.PublicationID)
			replay, e := service.Transfer(actor, key, input)
			require.NoError(t, e)
			require.True(t, replay.Replayed)
			require.Equal(t, r.Preparation, replay.Preparation)
		})
	}
}
