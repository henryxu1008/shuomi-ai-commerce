package preparationpersistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"sort"
	"sync"
	"testing"
	"time"
)

type fixedAuth struct{ scope collection.Scope }

func (a fixedAuth) Authorize(context.Context, string) (collection.Scope, error) { return a.scope, nil }

type stageQueryCount struct {
	logger.Interface
	reads int
}

func (c *stageQueryCount) Trace(_ context.Context, _ time.Time, _ func() (string, int64), _ error) {
	c.reads++
}

type stageMerchantFixture struct {
	binding storecenter.ProductMerchantBinding
}

func (f stageMerchantFixture) StageMerchantCurrent(ctx context.Context, scope collection.Scope, expected storecenter.ProductMerchantBinding) bool {
	got, err := f.ReadTargetMerchant(ctx, scope, expected.StoreID)
	return err == nil && expected == got
}
func (f stageMerchantFixture) ReadTargetMerchant(context.Context, collection.Scope, string) (storecenter.ProductMerchantBinding, error) {
	return f.binding, nil
}

type unusedSources struct {
	sourcing.PublishedAcquisitionReader
}

type operationExecutionAuth struct{ denied bool }

type operationUploadConsumer struct {
	scope         collection.Scope
	key, recordID string
	calls         int
}

func (u *operationUploadConsumer) Upload(_ context.Context, scope collection.Scope, key, recordID string) (listingapp.UploadResult, error) {
	u.scope, u.key, u.recordID = scope, key, recordID
	u.calls++
	return listingapp.UploadResult{RecordID: recordID, AttemptID: uuid.NewString(), Status: submission.ExecutionSucceeded}, nil
}

func (a *operationExecutionAuth) AuthorizeOperationExecution(ctx context.Context, op preparation.Operation) error {
	return a.AuthorizeExecution(ctx, op.Owner, preparation.PermissionManage)
}

func (a *operationExecutionAuth) AuthorizeExecution(context.Context, collection.Scope, string) error {
	if a.denied {
		return collection.ErrForbidden
	}
	return nil
}

func preparationTestDB(t *testing.T) (context.Context, *gorm.DB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("preparation605"), tcpostgres.WithUsername("preparation_owner"), tcpostgres.WithPassword("isolated-preparation-test"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, catalogstore.AutoMigrate(db))
	require.NoError(t, collectionstore.InstallSchema(db))
	require.NoError(t, InstallSchema(db))
	return ctx, db
}

func seedPreparationBatch(t *testing.T, db *gorm.DB, scope collection.Scope, size int) (string, []string) {
	t.Helper()
	batchID := uuid.NewString()
	require.NoError(t, db.Exec("INSERT INTO product_collection_batches(organization_id,actor_id,member_id,id,name,kind,revision,created_at) VALUES(?,?,?,?,?,'manual',1,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, batchID, "待适配的完整批次").Error)
	var chosen []string
	for index := 0; index < size; index++ {
		itemID, publication, product := uuid.NewString(), uuid.NewString(), uuid.NewString()
		chosen = append(chosen, itemID)
		snapshotJSON := []byte(`{"title":"商品","variants":[{"sku":"SKU-SECOND-PAGE"}]}`)
		hash := sha256.Sum256(snapshotJSON)
		require.NoError(t, db.Create(&catalogstore.SnapshotVersionRecord{TenantID: scope.OrganizationID, ProductKey: product, Version: 1, PublicationID: publication, PayloadHash: hex.EncodeToString(hash[:]), SnapshotJSON: snapshotJSON}).Error)
		require.NoError(t, db.Exec("INSERT INTO product_collection_items(organization_id,actor_id,member_id,id,batch_id,product_key,publication_id,original_version,source_kind,source_operation_id,revision,created_at) VALUES(?,?,?,?,?,?,?,1,'own','',1,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, itemID, batchID, product, publication).Error)
	}
	return batchID, chosen
}

func TestPostgresTransferCapturesAllPagesAndReplaysOriginalMembership(t *testing.T) {
	ctx, db := preparationTestDB(t)
	collectionRepo, err := collectionstore.NewRepository(ctx, db, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	scope := collection.Scope{"org-a", "actor-a", "member-a"}
	authority := fixedAuth{scope}
	collections, err := collection.NewService(collectionRepo, authority, unusedSources{})
	require.NoError(t, err)
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	// 205 immutable source references: a UI page of 100 must not truncate transfer.
	batchID, chosen := seedPreparationBatch(t, db, scope, 205)
	repository, err := NewRepository(ctx, db)
	require.NoError(t, err)
	service, err := preparation.NewService(repository, collections, authority)
	require.NoError(t, err)
	key := uuid.NewString()
	input := preparation.TransferInput{BatchID: batchID, ExpectedRevision: 1}
	receipt, err := service.Transfer(actor, key, input)
	require.NoError(t, err)
	require.EqualValues(t, 205, receipt.Preparation.Count)

	t.Run("manual original exclusion is atomic and preserves original receipts", func(t *testing.T) {
		ordered := append([]string(nil), chosen...)
		sort.Strings(ordered)
		blocked := ordered[len(ordered)-1]
		var publication string
		require.NoError(t, db.Raw("SELECT publication_id FROM product_collection_items WHERE id=?", blocked).Scan(&publication).Error)
		restricted, e := service.WithManualOriginalExclusion(scope, blocked, publication)
		require.NoError(t, e)
		// A committed pre-profile transfer is still an original-key read, never a new write.
		old, e := restricted.Transfer(actor, key, input)
		require.NoError(t, e)
		require.True(t, old.Replayed)
		require.Equal(t, receipt.Preparation, old.Preparation)
		changed := input
		changed.ItemIDs = []string{blocked}
		_, e = restricted.Transfer(actor, key, changed)
		require.ErrorIs(t, e, preparation.ErrConflict)
		before := map[string]int64{}
		for _, table := range []string{"listing_preparations", "listing_preparation_sources"} {
			var count int64
			require.NoError(t, db.Table(table).Count(&count).Error)
			before[table] = count
		}
		for name, ids := range map[string][]string{"single": {blocked}, "whole batch": nil, "mixed subset": {ordered[0], blocked}} {
			t.Run(name, func(t *testing.T) {
				denied := input
				denied.ItemIDs = ids
				request := uuid.NewString()
				_, e := restricted.Transfer(actor, request, denied)
				require.ErrorIs(t, e, preparation.ErrForbidden)
				_, e = restricted.ReadByKey(actor, request)
				require.ErrorIs(t, e, preparation.ErrNotFound)
				for table, count := range before {
					var after int64
					require.NoError(t, db.Table(table).Count(&after).Error)
					require.Equal(t, count, after, table)
				}
			})
		}
		// Only an unrelated item is admitted; the old service itself stays unchanged.
		normal := input
		normal.ItemIDs = []string{ordered[0]}
		good, e := restricted.Transfer(actor, uuid.NewString(), normal)
		require.NoError(t, e)
		require.EqualValues(t, 1, good.Preparation.Count)
	})
	// A whole-batch action persists all fixed source references before Temporal.
	_, err = NewOperationRepository(ctx, db)
	require.ErrorIs(t, err, preparation.ErrUnavailable, "serving never installs omitted operation schema")
	require.NoError(t, InstallOperationSchema(db))
	operations, err := NewOperationRepository(ctx, db)
	require.NoError(t, err)
	require.NoError(t, recordstore.InstallSchema(db))
	require.NoError(t, submissionstore.InstallSchema(db))
	require.NoError(t, officialstore.InstallOfficialSchema(db))
	readFacts := func(store, key, hash, after string) ([]preparation.SourceStageFacts, error) {
		window, e := repository.ReadStageWindow(ctx, scope, preparation.StageQuery{PreparationID: receipt.Preparation.ID,
			StoreID: store, ShopifyShopKey: key, SupplierHash: hash, Stage: "all", SourceKind: "own", Page: collection.Query{After: after, Limit: 100, Keyword: "sku-second-page"}}, nil)
		if e == nil {
			require.EqualValues(t, 205, window.Total, "all original own snapshots match the SKU")
		}
		return window.Items, e
	}
	projected := []preparation.SourceStageFacts{}
	projectionAfter := ""
	for {
		facts, err := readFacts(uuid.NewString(), "", collection.Digest("supplier"), projectionAfter)
		require.NoError(t, err)
		projected = append(projected, facts...)
		if len(facts) < 100 {
			break
		}
		projectionAfter = facts[len(facts)-1].SourceID
	}
	require.Len(t, projected, 205, "projection must traverse the complete batch")
	// The same current TargetRecord projection must read the native TEMU
	// readiness field rather than the empty qualified SHEIN result.
	for _, site := range []string{"temu-supplier", "temu-local"} {
		storeID, targetID, recordID := uuid.NewString(), uuid.NewString(), uuid.NewString()
		encoded, err := json.Marshal(struct {
			EffectiveVersion int `json:"effectiveVersion"`
			Merchant         struct {
				Platform string `json:"platform"`
			} `json:"merchant"`
			Temu temugoods.Draft `json:"temu"`
		}{EffectiveVersion: 1, Merchant: struct {
			Platform string `json:"platform"`
		}{"temu"}, Temu: temugoods.Draft{ReadyForUpload: true}})
		require.NoError(t, err)
		body := string(encoded)
		require.NoError(t, db.Exec("INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at) VALUES(?,?,?,?,?,?,?,?,1,?,?,?::jsonb,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, recordID, targetID, projected[0].SourceID, storeID, site, collection.Digest("input"), collection.Digest(body), body).Error)
		require.NoError(t, db.Exec("INSERT INTO listing_preparation_targets(organization_id,actor_id,member_id,id,source_id,store_id,site,current_record_id,revision) VALUES(?,?,?,?,?,?,?,?,1)", scope.OrganizationID, scope.ActorID, scope.MemberID, targetID, projected[0].SourceID, storeID, site, recordID).Error)
		facts, err := readFacts(storeID, "", collection.Digest("supplier"), "")
		require.NoError(t, err)
		require.Equal(t, recordID, facts[0].RecordID)
		require.True(t, facts[0].Ready)
		require.Empty(t, facts[0].PublishedRecordID)
	}
	t.Run("Shopify stage shows the current shop's confirmed draft", func(t *testing.T) {
		storeID, shopKey, targetID, recordID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		source := projected[0]
		supplierHash := collection.Digest(shopKey)
		targetBody := `{"effectiveVersion":1,"merchant":{"platform":"shopify","supplier_identity_hash":"` + supplierHash + `","shopify":{"shopKey":"` + shopKey + `"}},"shopify":{"title":"Shopify draft"}}`
		require.NoError(t, db.Exec("INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at) VALUES(?,?,?,?,?,?,?,'shopify',1,?,?,?::jsonb,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, recordID, targetID, source.SourceID, storeID, collection.Digest("shopify-stage-input"), collection.Digest(targetBody), targetBody).Error)
		require.NoError(t, db.Exec("INSERT INTO listing_preparation_targets(organization_id,actor_id,member_id,id,source_id,store_id,site,current_record_id,revision) VALUES(?,?,?,?,?,?,'shopify',?,1)", scope.OrganizationID, scope.ActorID, scope.MemberID, targetID, source.SourceID, storeID, recordID).Error)
		// Seed the rows read by this projection. The official repository separately
		// tests creating a receipt from a validated Shopify observation.
		intentKey, subjectID := uuid.NewString(), "shopify-stage-projection"
		attemptID, err := uuid.NewV7()
		require.NoError(t, err)
		reservation, err := submission.NewExecutionReservation(submission.AcquireExecutionCommand{
			Scope: submission.ExecutionScope{OrganizationID: scope.OrganizationID}, IntentKey: intentKey,
			Target: submission.ExecutionTarget{Platform: "shopify", StoreID: shopKey, SubjectID: subjectID},
			Action: submission.ShopifyDraftAction, Payload: []byte("{}"), ClaimOwnerID: scope.ActorID, Lease: time.Minute,
		}, attemptID.String(), "fixture-claim", time.Now())
		require.NoError(t, err)
		attempt := reservation.Attempt
		require.NoError(t, db.Exec(`INSERT INTO listing_submission_execution_attempts(organization_id,attempt_id,intent_key,platform,store_id,subject_id,action,payload_fingerprint,provider_execution_key,status,fence_epoch,claim_token_hash,claim_owner_id,lease_expires_at,created_at,updated_at)
			VALUES(?,?,?,'shopify',?,?,?, ?,?,'claimed',1,?,?,?, ?,?)`, scope.OrganizationID, attempt.AttemptID, intentKey, shopKey, subjectID, attempt.Action, attempt.PayloadFingerprint, attempt.ProviderExecutionKey, reservation.ClaimTokenHash, scope.ActorID, attempt.LeaseExpiresAt, attempt.CreatedAt, attempt.UpdatedAt).Error)
		digest := collection.Digest("projection-rows")
		require.NoError(t, db.Exec("INSERT INTO listing_submission_official_intents(organization_id,actor_id,member_id,intent_key,record_id,kind,input_hash,body_hash,body_json) VALUES(?,?,?,?,?,'publish',?,?,'{}')", scope.OrganizationID, scope.ActorID, scope.MemberID, intentKey, recordID, digest, digest).Error)
		receiptBody, err := json.Marshal(map[string]any{
			"record_id": recordID, "product_key": source.ProductKey, "observed_at": time.Now(),
			"binding": map[string]string{"platform": "shopify", "supplier_identity_hash": supplierHash},
		})
		require.NoError(t, err)
		require.NoError(t, db.Exec("INSERT INTO listing_submission_official_receipts(organization_id,actor_id,member_id,attempt_id,intent_key,store_id,subject_id,kind,body_hash,body_json) VALUES(?,?,?,?,?,?,?,'publish',?,?::jsonb)", scope.OrganizationID, scope.ActorID, scope.MemberID, reservation.Attempt.AttemptID, intentKey, shopKey, subjectID, digest, string(receiptBody)).Error)
		facts, err := readFacts(storeID, shopKey, supplierHash, "")
		require.NoError(t, err)
		require.Equal(t, recordID, facts[0].RecordID)
		require.True(t, facts[0].Ready)
		require.Equal(t, recordID, facts[0].PublishedRecordID)

		replacement := uuid.NewString()
		binding := storecenter.ProductMerchantBinding{
			Platform: storecenter.PlatformShopify, OrganizationID: scope.OrganizationID, StoreID: replacement, Site: "shopify",
			StoreVersion: 1, ConnectionRevision: 2, ApplicationID: "gid://shopify/App/32", ApplicationRevision: "shopify-admin-2026-10",
			SupplierIdentityHash: supplierHash, Shopify: storecenter.ShopifyMerchantBinding{ShopKey: shopKey, Currency: "USD"},
		}
		snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
		require.NoError(t, err)
		selector, err := preparation.NewSourceSelector(service, collections, repository, snapshots)
		require.NoError(t, err)
		app := listingapp.Application{
			Sources:      selector,
			Preparations: service, Authorization: authority, StageProjection: listingapp.ReviewProjection{Facts: stageFactsFixture{repository}},
			TargetMerchants: stageMerchantFixture{binding: binding},
		}
		page, err := app.Stages(actor, receipt.Preparation.ID, replacement, "uploaded", collection.Query{Limit: 20}, "")
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.Equal(t, source.SourceID, page.Items[0].SourceID)
		require.Equal(t, "uploaded", page.Items[0].Stage)
		t.Run("one bounded summary page with the same access and snapshot checks as opening an item", func(t *testing.T) {
			counter := &stageQueryCount{Interface: db.Logger}
			original := db.Logger
			db.Logger = counter
			defer func() { db.Logger = original }()
			read := func(limit int, after string) (listingapp.StagePage, int) {
				t.Helper()
				counter.reads = 0
				page, err := app.Stages(actor, receipt.Preparation.ID, replacement, "all", collection.Query{Limit: limit, After: after}, "")
				require.NoError(t, err)
				require.Len(t, page.Items, limit)
				require.EqualValues(t, 205, page.Total)
				return page, counter.reads
			}
			one, single := read(1, "")
			first, many := read(20, "")
			require.Equal(t, single, many, "reading 20 rows must not issue per-item queries")
			require.Positive(t, single)
			t.Logf("SQL statements per stage page, 1 item %d, 20 items %d", single, many)
			require.Equal(t, one.Items[0], first.Items[0])
			// A whole batch and a plan limited to a different member need distinct labels.
			batch := preparation.ProductPick{PreparationID: receipt.Preparation.ID}
			picks := []preparation.ProductPick{batch}
			for _, item := range first.Items {
				picks = append(picks, preparation.ProductPick{PreparationID: batch.PreparationID, SourceID: item.SourceID})
			}
			counter.reads = 0
			labels := selector.ProductLabels(actor, picks[:1])
			require.Len(t, labels, 1)
			require.Equal(t, "商品", labels[batch].Title)
			require.Equal(t, "SKU-SECOND-PAGE", labels[batch].SKU)
			labelReads := counter.reads
			counter.reads = 0
			require.Len(t, selector.ProductLabels(actor, picks), len(picks))
			require.Equal(t, labelReads, counter.reads, "one page must not read labels per row")
			t.Logf("SQL statements for labels, 1 pick %d, %d picks %d", labelReads, len(picks), counter.reads)
			require.Empty(t, selector.ProductLabels(actor, []preparation.ProductPick{{PreparationID: uuid.NewString(), SourceID: picks[1].SourceID}}))
			next, _ := read(20, first.NextCursor)
			require.Equal(t, projected[20].SourceID, next.Items[0].SourceID)
			summary := func(item listingapp.StageItem) map[string]any {
				t.Helper()
				data, err := json.Marshal(item)
				require.NoError(t, err)
				var view struct {
					Summary map[string]any `json:"summary"`
				}
				require.NoError(t, json.Unmarshal(data, &view))
				return view.Summary
			}
			for _, item := range append(first.Items, next.Items...) {
				s := summary(item)
				require.Equal(t, "商品", s["title"])
				require.Equal(t, "SKU-SECOND-PAGE", s["sku"])
				require.Equal(t, item.SourceID, s["source"].(map[string]any)["id"])
				require.NotContains(t, s, "product")
			}

			// A failed integrity check can only withhold this item, never replace it with the raw JSON title.
			stmt := "UPDATE product_snapshot_versions SET payload_hash=? WHERE tenant_id=? AND product_key=? AND version=1"
			var originalHash string
			require.NoError(t, db.Raw("SELECT payload_hash FROM product_snapshot_versions WHERE tenant_id=? AND product_key=? AND version=1", scope.OrganizationID, source.ProductKey).Scan(&originalHash).Error)
			require.NoError(t, db.Exec(stmt, collection.Digest("changed"), scope.OrganizationID, source.ProductKey).Error)
			broken, _ := read(20, "")
			require.Nil(t, summary(broken.Items[0]))
			require.Equal(t, "商品", summary(broken.Items[1])["title"])
			labels = selector.ProductLabels(actor, picks)
			require.NotContains(t, labels, batch)
			require.NotContains(t, labels, picks[1])
			require.Contains(t, labels, picks[2])
			require.NoError(t, db.Exec(stmt, originalHash, scope.OrganizationID, source.ProductKey).Error)

			otherOwner, err := collection.NewService(collectionRepo, fixedAuth{collection.Scope{scope.OrganizationID, scope.ActorID, "different-member"}}, unusedSources{})
			require.NoError(t, err)
			app.Sources, err = preparation.NewSourceSelector(service, otherOwner, repository, snapshots)
			require.NoError(t, err)
			_, err = app.Stages(actor, receipt.Preparation.ID, replacement, "all", collection.Query{Limit: 20}, "")
			require.Error(t, err, "Supply read cannot substitute for this member's Data read")
			require.Empty(t, app.Sources.ProductLabels(actor, picks))
		})

		// Rebinding this Workbench store cannot surface the former shop's draft.
		otherShop := uuid.NewString()
		rebound, err := readFacts(storeID, otherShop, collection.Digest(otherShop), "")
		require.NoError(t, err)
		require.False(t, rebound[0].Ready)
		require.Empty(t, rebound[0].PublishedRecordID)
	})
	// Local color heads must never multiply the ordinary source projection or
	// become candidates for existing upload/optimization operations.
	colorStore, colorFamily := uuid.NewString(), uuid.NewString()
	for range 2 {
		targetID, recordID, partitionID := uuid.NewString(), uuid.NewString(), uuid.NewString()
		require.NoError(t, db.Exec("INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,purpose,partition_id,family_id,revision,input_hash,body_hash,body_json,created_at) VALUES(?,?,?,?,?,?,?,'shein-us','shein_color_local',?,?,1,?,?,?::jsonb,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, recordID, targetID, projected[0].SourceID, colorStore, partitionID, colorFamily, collection.Digest("input"), collection.Digest("body"), "{}").Error)
		require.NoError(t, db.Exec("INSERT INTO listing_preparation_targets(organization_id,actor_id,member_id,id,source_id,store_id,site,purpose,partition_id,family_id,current_record_id,revision) VALUES(?,?,?,?,?,?,'shein-us','shein_color_local',?,?,?,1)", scope.OrganizationID, scope.ActorID, scope.MemberID, targetID, projected[0].SourceID, colorStore, partitionID, colorFamily, recordID).Error)
	}
	colorFacts, err := readFacts(colorStore, "", collection.Digest("supplier"), "")
	require.NoError(t, err)
	require.Len(t, colorFacts, 100)
	require.Empty(t, colorFacts[0].RecordID, "local-only children are discovered separately, never ordinary current Target")
	opService, err := preparation.NewOperationService(service, collections, operations)
	require.NoError(t, err)
	_, err = opService.WithExecution(&operationExecutionAuth{})
	require.NoError(t, err)
	// The formal upload producer must retain every admitted platform's exact
	// Target record, so the worker can dispatch to the native uploader.
	for _, site := range []string{"shein-us", "temu-supplier", "temu-local", "tiktokshop-us", "walmart-us"} {
		storeID, targetID, recordID := uuid.NewString(), uuid.NewString(), uuid.NewString()
		require.NoError(t, db.Exec("INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at) VALUES(?,?,?,?,?,?,?,?,3,?,?,?::jsonb,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, recordID, targetID, projected[0].SourceID, storeID, site, collection.Digest("input"), collection.Digest("body"), "{}").Error)
		require.NoError(t, db.Exec("INSERT INTO listing_preparation_targets(organization_id,actor_id,member_id,id,source_id,store_id,site,current_record_id,revision) VALUES(?,?,?,?,?,?,?,?,3)", scope.OrganizationID, scope.ActorID, scope.MemberID, targetID, projected[0].SourceID, storeID, site, recordID).Error)
		input := preparation.OperationInput{PreparationID: receipt.Preparation.ID, ExpectedRevision: 1, StoreID: storeID, Action: preparation.OperationUpload, SourceIDs: []string{projected[0].SourceID}}
		if site == "walmart-us" {
			hash := collection.Digest("exact approved wire")
			require.NoError(t, db.Exec("UPDATE listing_target_records SET body_json=jsonb_build_object('walmart',jsonb_build_object('wireHash',?::text)) WHERE id=?", hash, recordID).Error)
			_, e := opService.Create(actor, uuid.NewString(), input)
			require.ErrorIs(t, e, preparation.ErrConflict, "no implicit Walmart batch approval")
			input.WalmartApprovals = []preparation.WalmartUploadApproval{{SourceID: projected[0].SourceID, RecordID: recordID, Revision: 2, WireHash: hash}}
			_, e = opService.Create(actor, uuid.NewString(), input)
			require.ErrorIs(t, e, preparation.ErrConflict, "a changed target cannot follow the old approval")
			input.WalmartApprovals[0].Revision = 3
		}
		input.TargetApprovals = []preparation.TargetApproval{{SourceID: projected[0].SourceID, RecordID: recordID, Revision: 2}}
		_, stale := opService.Create(actor, uuid.NewString(), input)
		require.ErrorIs(t, stale, preparation.ErrConflict, "every platform must reject the user's stale confirmation before binding current head")
		input.TargetApprovals[0].Revision = 3
		upload, err := opService.Create(actor, uuid.NewString(), input)
		require.NoError(t, err)
		access, err := opService.RequestAccess(actor, upload.Operation.ID)
		require.NoError(t, err)
		item, err := operations.BeginOperationItem(actor, access, projected[0].SourceID)
		require.NoError(t, err)
		require.Equal(t, preparation.ItemRunning, item.Status, site)
		require.Equal(t, recordID, item.RecordID, site)
		require.EqualValues(t, 3, item.RecordRevision, site)
		consumer := &operationUploadConsumer{}
		activities := listingapp.OperationActivities{Operations: opService, Repository: operations, Uploader: consumer}
		finished, err := activities.Process(actor, listingapp.OperationExecution{OrganizationID: scope.OrganizationID, OperationID: upload.Operation.ID}, item.SourceID)
		require.NoError(t, err)
		require.Equal(t, preparation.ItemSucceeded, finished.Status, site)
		require.Equal(t, scope, consumer.scope)
		require.Equal(t, recordID, consumer.recordID, site)
		require.Equal(t, preparation.ItemCommandID(upload.Operation.ID, item.SourceID, preparation.OperationUpload), consumer.key)
		_, err = activities.Process(actor, listingapp.OperationExecution{OrganizationID: scope.OrganizationID, OperationID: upload.Operation.ID}, item.SourceID)
		require.NoError(t, err)
		require.Equal(t, 1, consumer.calls, "worker redelivery must consume durable terminal item")
	}
	opInput := preparation.OperationInput{PreparationID: receipt.Preparation.ID, ExpectedRevision: 1, StoreID: uuid.NewString(), Action: preparation.OperationAdapt}
	opKey := uuid.NewString()
	op, err := opService.Create(actor, opKey, opInput)
	require.NoError(t, err)
	require.EqualValues(t, 205, op.Operation.Count)
	retained, err := service.Read(actor, receipt.Preparation.ID)
	require.NoError(t, err)
	require.Equal(t, receipt.Preparation, retained)
	_, err = repository.Read(actor, collection.Scope{scope.OrganizationID, scope.ActorID, "rejoined"}, retained.ID)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	secondOperation, err := opService.Create(actor, uuid.NewString(), opInput)
	require.NoError(t, err)
	otherStore := opInput
	otherStore.StoreID = uuid.NewString()
	otherOperation, err := opService.Create(actor, uuid.NewString(), otherStore)
	require.NoError(t, err)
	history, err := opService.List(actor, retained.ID, opInput.StoreID, collection.Query{Limit: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, history.Total)
	require.Len(t, history.Items, 1)
	require.Equal(t, secondOperation.Operation.ID, history.Items[0].ID)
	require.Equal(t, secondOperation.Operation.ID, history.NextCursor)
	older, err := opService.List(actor, retained.ID, opInput.StoreID, collection.Query{Limit: 1, After: history.NextCursor})
	require.NoError(t, err)
	require.Len(t, older.Items, 1)
	require.Equal(t, op.Operation.ID, older.Items[0].ID)
	require.Empty(t, older.NextCursor)
	_, err = opService.List(actor, retained.ID, opInput.StoreID, collection.Query{Limit: 1, After: otherOperation.Operation.ID})
	require.ErrorIs(t, err, preparation.ErrNotFound, "cursor cannot cross store boundaries")
	_, err = operations.ListOperations(actor, collection.Scope{scope.OrganizationID, "other-actor", "other-member"}, retained.ID, opInput.StoreID, collection.Query{Limit: 1})
	require.ErrorIs(t, err, preparation.ErrNotFound)
	opPage, err := opService.ListItems(actor, op.Operation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Len(t, opPage.Items, 100)
	require.EqualValues(t, 205, opPage.Total)
	opInput.SourceIDs = []string{opPage.Items[0].SourceID, uuid.NewString()}
	_, err = opService.Create(actor, uuid.NewString(), opInput)
	require.ErrorIs(t, err, preparation.ErrConflict)
	opInput.SourceIDs = nil
	replayedOperation, err := opService.Create(actor, opKey, opInput)
	require.NoError(t, err)
	require.True(t, replayedOperation.Replayed)
	_, err = operations.ReadOperation(actor, collection.Scope{scope.OrganizationID, scope.ActorID, "rejoined"}, op.Operation.ID)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	access, err := opService.RequestAccess(actor, op.Operation.ID)
	require.NoError(t, err)
	claimed, err := operations.BeginOperationItem(actor, access, opPage.Items[0].SourceID)
	require.NoError(t, err)
	require.Equal(t, preparation.ItemRunning, claimed.Status)
	cancelled, err := opService.Cancel(actor, op.Operation.ID)
	require.NoError(t, err)
	require.Equal(t, preparation.OperationCancelled, cancelled.Status)
	stopped, err := operations.BeginOperationItem(actor, access, opPage.Items[1].SourceID)
	require.NoError(t, err, "cancel between list and claim returns the durable terminal result")
	require.Equal(t, preparation.ItemCancelled, stopped.Status)
	claimed.Status, claimed.Note = preparation.ItemSucceeded, "适配资料已保存"
	require.NoError(t, operations.FinishOperationItem(actor, access, claimed))
	afterCancel, err := opService.Read(actor, op.Operation.ID)
	require.NoError(t, err)
	require.EqualValues(t, 205, afterCancel.Completed)
	// Revocation terminalizes only execution progress. Existing UNKNOWN and
	// successful results, references and provider facts remain untouched.
	executionAuth := &operationExecutionAuth{}
	_, err = opService.WithExecution(executionAuth)
	require.NoError(t, err)
	workerProof, err := opService.AuthorizeExecution(ctx, scope.OrganizationID, secondOperation.Operation.ID)
	require.NoError(t, err)
	priorUnknown, err := operations.BeginOperationItem(ctx, workerProof, opPage.Items[0].SourceID)
	require.NoError(t, err)
	priorUnknown.Status, priorUnknown.ResultReference = preparation.ItemUnknown, uuid.NewString()
	require.NoError(t, operations.FinishOperationItem(ctx, workerProof, priorUnknown))
	running, err := operations.BeginOperationItem(ctx, workerProof, opPage.Items[1].SourceID)
	require.NoError(t, err)
	priorSuccess, err := operations.BeginOperationItem(ctx, workerProof, opPage.Items[3].SourceID)
	require.NoError(t, err)
	priorSuccess.Status, priorSuccess.ResultReference = preparation.ItemSucceeded, uuid.NewString()
	require.NoError(t, operations.FinishOperationItem(ctx, workerProof, priorSuccess))
	racingClaim, err := opService.RequestAccess(actor, secondOperation.Operation.ID)
	require.NoError(t, err)
	executionAuth.denied = true
	_, err = opService.StopExecution(actor, scope.OrganizationID, secondOperation.Operation.ID, "")
	require.ErrorIs(t, err, preparation.ErrForbidden)
	var concurrent sync.WaitGroup
	concurrentErrors := make(chan error, 2)
	concurrent.Add(2)
	go func() {
		defer concurrent.Done()
		_, e := operations.BeginOperationItem(actor, racingClaim, opPage.Items[4].SourceID)
		concurrentErrors <- e
	}()
	go func() {
		defer concurrent.Done()
		_, e := opService.StopExecution(ctx, scope.OrganizationID, secondOperation.Operation.ID, "")
		concurrentErrors <- e
	}()
	concurrent.Wait()
	close(concurrentErrors)
	for e := range concurrentErrors {
		require.NoError(t, e)
	}
	for range 2 {
		stoppedItem, stopErr := opService.StopExecution(ctx, scope.OrganizationID, secondOperation.Operation.ID, running.SourceID)
		require.NoError(t, stopErr)
		require.Equal(t, preparation.ItemUnknown, stoppedItem.Status)
		require.Empty(t, stoppedItem.ResultReference, "an operation command key is not a provider attempt ID")
	}
	deniedOperation, err := operations.ReadExecutionOperation(ctx, scope.OrganizationID, secondOperation.Operation.ID)
	require.NoError(t, err)
	require.Equal(t, preparation.OperationCompleted, deniedOperation.Status)
	require.EqualValues(t, 205, deniedOperation.Completed, "replayed stop never increments progress twice")
	deniedPage, err := operations.ListOperationItems(ctx, scope, secondOperation.Operation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Equal(t, priorUnknown, deniedPage.Items[0])
	require.Equal(t, preparation.ItemUnknown, deniedPage.Items[1].Status)
	require.Equal(t, preparation.ItemDenied, deniedPage.Items[2].Status)
	require.Equal(t, priorSuccess, deniedPage.Items[3])
	require.Contains(t, []string{preparation.ItemDenied, preparation.ItemUnknown}, deniedPage.Items[4].Status, "stop and claim serialize without a surviving runnable item")
	executionAuth.denied = false
	workerProof, err = opService.AuthorizeExecution(ctx, scope.OrganizationID, secondOperation.Operation.ID)
	require.NoError(t, err)
	lateClaim, err := operations.BeginOperationItem(ctx, workerProof, deniedPage.Items[2].SourceID)
	require.NoError(t, err)
	require.Equal(t, preparation.ItemDenied, lateClaim.Status, "restored grants do not restart the stopped batch")
	page, err := service.ListSources(actor, receipt.Preparation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 100)
	require.EqualValues(t, 205, page.Total)
	require.NotEmpty(t, page.NextCursor)
	second, err := service.ListSources(actor, receipt.Preparation.ID, collection.Query{Limit: 100, After: page.NextCursor})
	require.NoError(t, err)
	require.Len(t, second.Items, 100)
	third, err := service.ListSources(actor, receipt.Preparation.ID, collection.Query{Limit: 100, After: second.NextCursor})
	require.NoError(t, err)
	require.Len(t, third.Items, 5)
	subsetKey := uuid.NewString()
	subset := preparation.TransferInput{BatchID: batchID, ExpectedRevision: 1, ItemIDs: []string{chosen[0], chosen[204]}}
	subsetReceipt, err := service.Transfer(actor, subsetKey, subset)
	require.NoError(t, err)
	require.EqualValues(t, 2, subsetReceipt.Preparation.Count)
	subset.ItemIDs[0], subset.ItemIDs[1] = subset.ItemIDs[1], subset.ItemIDs[0]
	subsetReplay, err := service.Transfer(actor, subsetKey, subset)
	require.NoError(t, err)
	require.True(t, subsetReplay.Replayed, "item order is canonical and jsonb key ordering does not corrupt the command digest")
	missingKey := uuid.NewString()
	_, err = service.Transfer(actor, missingKey, preparation.TransferInput{BatchID: batchID, ExpectedRevision: 1, ItemIDs: []string{chosen[0], uuid.NewString()}})
	require.ErrorIs(t, err, collection.ErrConflict)
	_, err = service.ReadByKey(actor, missingKey)
	require.ErrorIs(t, err, preparation.ErrNotFound, "partial selection and its operation must roll back together")
	_, err = repository.Transfer(actor, preparation.TransferCommit{})
	require.ErrorIs(t, err, preparation.ErrForbidden)
	require.NoError(t, db.Exec("UPDATE product_collection_items SET archived_at=now(),revision=revision+1 WHERE organization_id=? AND actor_id=? AND id=?", scope.OrganizationID, scope.ActorID, chosen[0]).Error)
	require.NoError(t, db.Exec("UPDATE product_collection_batches SET name='后续改名',archived_at=now(),revision=revision+1 WHERE organization_id=? AND actor_id=? AND id=?", scope.OrganizationID, scope.ActorID, batchID).Error)
	replay, err := service.Transfer(actor, key, input)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, receipt.Preparation, replay.Preparation)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, 2<<20)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(service, collections, repository, snapshots)
	require.NoError(t, err)
	var archivedSource preparation.SourceItem
	for _, source := range append(append(page.Items, second.Items...), third.Items...) {
		if source.CollectionItemID == chosen[0] {
			archivedSource = source
		}
	}
	require.NotEmpty(t, archivedSource.ID)
	selected, err := selector.Select(actor, archivedSource.ID)
	require.NoError(t, err, "fixed source must survive later collection archive")
	selectedScope, source, snapshot, err := selected.Read(actor)
	require.NoError(t, err)
	require.Equal(t, scope, selectedScope)
	require.Equal(t, archivedSource, source)
	require.Equal(t, "商品", snapshot.Snapshot.Title)
	_, _, _, err = (preparation.AuthorizedSource{}).Read(actor)
	require.ErrorIs(t, err, preparation.ErrForbidden)
	_, err = repository.ReadRetainedSource(actor, collection.Scope{scope.OrganizationID, scope.ActorID, "rejoined-member"}, archivedSource.ID)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	changed := input
	changed.ExpectedRevision++
	_, err = service.Transfer(actor, key, changed)
	require.ErrorIs(t, err, preparation.ErrConflict)
	foreign := collection.Scope{scope.OrganizationID, "other-actor", "other-member"}
	_, err = repository.ReadByKey(actor, foreign, key)
	require.ErrorIs(t, err, preparation.ErrNotFound)
	_, err = repository.ListSources(actor, foreign, receipt.Preparation.ID, collection.Query{Limit: 100})
	require.ErrorIs(t, err, preparation.ErrNotFound)
	// Constructor is read-only: it does not repair an omitted required table.
	require.NoError(t, db.Exec("DROP TABLE listing_walmart_feed_observations; DROP TABLE listing_walmart_sku_bindings; DROP TABLE listing_submission_official_receipts; DROP TABLE listing_submission_official_intents; DROP TABLE listing_target_split_commands; DROP TABLE listing_target_record_commands; DROP TABLE listing_preparation_targets; DROP TABLE listing_target_records").Error)
	require.NoError(t, db.Exec("DROP TABLE listing_preparation_operation_items; DROP TABLE listing_preparation_operations").Error)
	require.NoError(t, db.Exec("DROP TABLE listing_preparation_sources").Error)
	_, err = NewRepository(ctx, db)
	require.ErrorIs(t, err, preparation.ErrUnavailable)
}
