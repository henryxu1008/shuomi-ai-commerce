package recordpersistence_test

import (
	"context"
	"encoding/json"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	preparationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/completiondraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	model "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/model"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	temumodel "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/model"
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

type importCandidateVersion struct {
	scope collection.Scope
	value completiondraft.Record
}

func (v importCandidateVersion) ReadVersion(_ context.Context, scope collection.Scope, id string) (completiondraft.Record, error) {
	if scope != v.scope || id != v.value.ID {
		return completiondraft.Record{}, record.ErrNotFound
	}
	return v.value, nil
}

type stableImportRules struct{ expires time.Time }

func (r stableImportRules) ReadTargetRules(ctx context.Context, scope collection.Scope, store string, in goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error) {
	m, rules, err := (currentRules{}).ReadTargetRules(ctx, scope, store, in)
	m.ServiceExpiresAt = r.expires
	return m, rules, err
}

type fixedAuth struct{ scope collection.Scope }

func (a fixedAuth) Authorize(context.Context, string) (collection.Scope, error) { return a.scope, nil }

type unusedSources struct {
	sourcing.PublishedAcquisitionReader
}
type missingAssets struct{}

type executionAuth struct{ scope collection.Scope }

func (a executionAuth) AuthorizeExecution(_ context.Context, scope collection.Scope, permission string) error {
	if scope != a.scope || permission != collection.PermissionRead && permission != preparation.PermissionRead && permission != preparation.PermissionManage && permission != preparation.PermissionSubmit {
		return collection.ErrForbidden
	}
	return nil
}

func (missingAssets) GetApprovedInventory(context.Context, asset.InventoryScope) (asset.ApprovedAssetInventory, error) {
	return asset.ApprovedAssetInventory{}, asset.ErrApprovedAssetsNotReady
}

type currentRules struct{}

type capturedTargetRepository struct {
	record.TargetRepository
	prepared record.TargetPrepared
}

func (r *capturedTargetRepository) SaveTarget(ctx context.Context, proof record.TargetPrepared) (record.TargetReceipt, error) {
	r.prepared = proof
	return r.TargetRepository.SaveTarget(ctx, proof)
}

type readyAssets struct{}

func (readyAssets) GetApprovedInventory(_ context.Context, scope asset.InventoryScope) (asset.ApprovedAssetInventory, error) {
	values := []asset.ApprovedAsset{}
	for _, id := range []string{"main", "detail", "square"} {
		values = append(values, asset.ApprovedAsset{ID: id, URL: "https://images.example.org/" + id + ".jpg", Width: 900, Height: 900})
	}
	return asset.ApprovedAssetInventory{Scope: scope, Assets: values}, nil
}
func pointer[T any](value T) *T { return &value }

type readyRules struct{}

func (readyRules) ReadTargetRules(ctx context.Context, scope collection.Scope, storeID string, input goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error) {
	binding, _, err := (currentRules{}).ReadTargetRules(ctx, scope, storeID, input)
	return binding, goods.OfficialRuleSnapshot{ApplicationMode: model.ModeSelfOperated, Warehouses: []model.Warehouse{}, Categories: []model.Category{{ID: 123, ProductTypeID: 456, Leaf: pointer(true)}}, Sites: []model.MainSite{{ID: "shein", Sites: []model.Site{{Abbreviation: "shein-us", Status: pointer(1), StoreType: pointer(2), Currency: "USD"}}}}, Fill: model.FillStandards{DefaultLanguage: "en", DefaultTitleMaximum: pointer(150), SupplierCodeInSPU: pointer(false), Fields: []model.FillRule{}, Pictures: []model.PictureRule{{Field: "switch_spu_picture", Enabled: pointer(false)}, {Field: "sku_image_required", Enabled: pointer(false)}}}, Attributes: model.AttributeTemplate{ProductTypeID: 456, MainAttributeStatus: pointer(1), Attributes: []model.Attribute{{ID: 12, Name: "Default", Type: pointer(1), Show: pointer(1), MainLabel: pointer(1), Mode: pointer(2), Status: pointer(3), MaximumSelections: pointer(1), Options: []model.AttributeOption{{ID: 34, Show: pointer(1), Name: "Default"}}}}}, Linked: []model.LinkedRules{{GroupID: "product", Attributes: []model.LinkedAttributeRule{}}, {GroupID: "sku-0-0", Attributes: []model.LinkedAttributeRule{}}}, Brands: []model.Brand{{Code: "brand-a", Name: "Fixture brand"}}}, err
}

func (currentRules) ReadTargetRules(_ context.Context, scope collection.Scope, storeID string, _ goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error) {
	return storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: storeID, Site: "shein-us", StoreVersion: 1, ConnectionRevision: 1, ApplicationRevision: "app-v1:self_operated", ApplicationID: "app-a", ApplicationType: storecenter.ApplicationSelfOperated, SupplierIdentityHash: collection.Digest("merchant-a"), ServiceExpiresAt: time.Now().Add(time.Hour)}, goods.OfficialRuleSnapshot{ApplicationMode: model.ModeSelfOperated}, nil
}

func TestPostgresTargetImmutableRevisionsCommandReplayAndConcurrentCAS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("target605"), tcpostgres.WithUsername("target_owner"), tcpostgres.WithPassword("isolated-target-test"), tcpostgres.BasicWaitStrategies())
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
	require.NoError(t, preparationstore.InstallSchema(db))
	_, err = recordstore.NewRepository(ctx, db)
	require.ErrorIs(t, err, record.ErrUnavailable, "serving construction never installs missing schema")
	require.NoError(t, recordstore.InstallSchema(db))
	repository, err := recordstore.NewRepository(ctx, db)
	require.NoError(t, err)
	scope := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	authority := fixedAuth{scope}
	collectionsRepo, err := collectionstore.NewRepository(ctx, db, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	collections, err := collection.NewService(collectionsRepo, authority, unusedSources{})
	require.NoError(t, err)
	prepRepo, err := preparationstore.NewRepository(ctx, db)
	require.NoError(t, err)
	preparations, err := preparation.NewService(prepRepo, collections, authority)
	require.NoError(t, err)
	batchID, itemID, productKey, publication := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	snapshot := catalog.ProductSnapshot{Title: "Original"}
	raw, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NoError(t, db.Create(&catalogstore.SnapshotVersionRecord{TenantID: scope.OrganizationID, ProductKey: productKey, Version: 1, PublicationID: publication, PayloadHash: collection.Digest(snapshot), SnapshotJSON: raw}).Error)
	require.NoError(t, db.Exec("INSERT INTO product_collection_batches(organization_id,actor_id,member_id,id,name,kind,revision,created_at) VALUES(?,?,?,?,?,'manual',1,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, batchID, "原始资料").Error)
	require.NoError(t, db.Exec("INSERT INTO product_collection_items(organization_id,actor_id,member_id,id,batch_id,product_key,publication_id,original_version,source_kind,source_operation_id,revision,created_at) VALUES(?,?,?,?,?,?,?,1,'own','',1,now())", scope.OrganizationID, scope.ActorID, scope.MemberID, itemID, batchID, productKey, publication).Error)
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	transfer, err := preparations.Transfer(actor, uuid.NewString(), preparation.TransferInput{BatchID: batchID, ExpectedRevision: 1})
	require.NoError(t, err)
	page, err := preparations.ListSources(actor, transfer.Preparation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, record.MaxPayloadBytes)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, prepRepo, snapshots)
	require.NoError(t, err)
	execution := executionAuth{scope}
	selector, err = selector.WithExecution(execution, collection.ExecutionOwnerAuthority{Authorization: execution})
	require.NoError(t, err)
	service, err := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: execution, Products: record.OriginalTargetProduct{}, Assets: missingAssets{}, Rules: currentRules{}, Records: repository, Images: recordTestImages{}, Authorizer: authority})
	require.NoError(t, err)
	key := uuid.NewString()
	input := record.TargetInput{SourceID: page.Items[0].ID, StoreID: uuid.NewString(), EffectiveVersion: 1, Draft: goods.OfficialDraftInput{Product: model.PublishProduct{Names: []model.LanguageContent{{Language: "en", Name: "Manual title"}}}}}
	first, err := service.Create(actor, key, input)
	require.NoError(t, err)
	require.EqualValues(t, 1, first.Record.Revision)
	require.NotEmpty(t, first.Record.Result.Issues)
	replay, err := service.Create(actor, key, input)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, first.Record, replay.Record, "jsonb ordering and timestamp precision preserve the immutable receipt")
	changed := input
	changed.ExpectedRevision = 1
	_, err = service.Create(actor, key, changed)
	require.ErrorIs(t, err, record.ErrConflict)
	_, err = service.Create(actor, uuid.NewString(), input)
	require.ErrorIs(t, err, record.ErrConflict, "new command cannot overwrite revision 1 using expected revision 0")
	var outcomes [2]error
	var candidates [2]record.TargetReceipt
	var wait sync.WaitGroup
	for i := range outcomes {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			candidates[i], outcomes[i] = service.Create(actor, uuid.NewString(), changed)
		}(i)
	}
	wait.Wait()
	winner := 0
	if outcomes[0] != nil {
		winner = 1
	}
	require.NoError(t, outcomes[winner])
	require.ErrorIs(t, outcomes[1-winner], record.ErrConflict)
	require.EqualValues(t, 2, candidates[winner].Record.Revision)
	head, err := repository.ReadTargetHead(actor, scope, first.Record.TargetID)
	require.NoError(t, err)
	require.Equal(t, candidates[winner].Record, head)
	firstSavedAt := first.Record.CreatedAt
	inRange, err := repository.ListNewTargetIDs(actor, scope, []string{input.StoreID}, firstSavedAt, firstSavedAt.Add(time.Second), 10)
	require.NoError(t, err)
	require.Equal(t, []string{head.TargetID}, inRange, "target edits do not add to the first-revision cohort")
	for _, query := range []struct {
		scope      collection.Scope
		store      string
		start, end time.Time
	}{
		{scope, input.StoreID, firstSavedAt.Add(time.Microsecond), firstSavedAt.Add(time.Second)},
		{scope, input.StoreID, firstSavedAt.Add(-time.Second), firstSavedAt},
		{scope, uuid.NewString(), firstSavedAt, firstSavedAt.Add(time.Second)},
		{collection.Scope{OrganizationID: "org-b", ActorID: scope.ActorID, MemberID: scope.MemberID}, input.StoreID, firstSavedAt, firstSavedAt.Add(time.Second)},
	} {
		ids, err := repository.ListNewTargetIDs(actor, query.scope, []string{query.store}, query.start, query.end, 10)
		require.NoError(t, err)
		require.Empty(t, ids)
	}
	original, err := repository.ReadTargetCommand(actor, scope, key)
	require.NoError(t, err)
	require.Equal(t, first.Record, original.Record, "new target revision never mutates the original record")
	for _, foreign := range []collection.Scope{{"org-b", scope.ActorID, scope.MemberID}, {scope.OrganizationID, "actor-b", scope.MemberID}, {scope.OrganizationID, scope.ActorID, "rejoined-member"}} {
		_, err = repository.ReadTargetHead(actor, foreign, first.Record.TargetID)
		require.ErrorIs(t, err, record.ErrNotFound)
		_, err = repository.ReadTargetCommand(actor, foreign, key)
		require.ErrorIs(t, err, record.ErrNotFound)
	}
	_, err = repository.SaveTarget(actor, record.TargetPrepared{})
	require.ErrorIs(t, err, record.ErrForbidden)
	var count int64
	require.NoError(t, db.Table("listing_target_records").Count(&count).Error)
	require.EqualValues(t, 2, count, "losing CAS rolls back its record and command together")
	t.Run("SHEIN candidate import uses original record transaction CAS and replay", func(t *testing.T) {
		candidate := completiondraft.Record{ID: uuid.NewString(), Revision: 3, Source: page.Items[0], Content: completiondraft.Content{Title: "fixed candidate", Description: ""}}
		importService, err := record.NewTargetService(record.TargetDependencies{Sources: selector, Products: record.OriginalTargetProduct{}, Assets: missingAssets{}, Rules: stableImportRules{time.Now().Add(time.Hour)}, Records: repository, Images: recordTestImages{}, Authorizer: authority, CompletionVersions: importCandidateVersion{scope, candidate}})
		require.NoError(t, err)
		baseline, err := importService.Create(actor, uuid.NewString(), record.TargetInput{SourceID: candidate.Source.ID, StoreID: uuid.NewString(), EffectiveVersion: 1, Draft: input.Draft})
		require.NoError(t, err)
		preview, err := importService.PreviewSheinImport(actor, record.SheinImportRequest{SourceID: candidate.Source.ID, BaseRecordID: baseline.Record.ID, CompletionDraft: record.CompletionDraftSelection{RecordID: candidate.ID, Revision: 3}, Selection: record.SheinImportSelection{Title: true}})
		require.NoError(t, err)
		keys := [2]string{uuid.NewString(), uuid.NewString()}
		var results [2]record.TargetReceipt
		var failures [2]error
		var group sync.WaitGroup
		for i := range keys {
			group.Add(1)
			go func(i int) {
				defer group.Done()
				results[i], failures[i] = importService.Create(actor, keys[i], preview.Input)
			}(i)
		}
		group.Wait()
		winner := 0
		if failures[0] != nil {
			winner = 1
		}
		require.NoError(t, failures[winner])
		require.ErrorIs(t, failures[1-winner], record.ErrConflict)
		readback, err := importService.ReadCommand(actor, keys[winner])
		require.NoError(t, err)
		require.Equal(t, results[winner].Record, readback.Record)
		require.Equal(t, candidate.ID, readback.Record.Input.SheinImport.CompletionDraft.RecordID)
		replay, err := importService.Create(actor, keys[winner], preview.Input)
		require.NoError(t, err)
		require.True(t, replay.Replayed)
		require.Equal(t, readback.Record, replay.Record)
	})
	changed.ExpectedRevision = 2
	worker, err := service.CreateForExecution(ctx, scope, uuid.NewString(), changed)
	require.NoError(t, err, "worker commits use live execution proof without a fabricated authenticated identity")
	require.EqualValues(t, 3, worker.Record.Revision)
	_, authenticated := authidentity.AuthenticatedIdentityFromContext(ctx)
	require.False(t, authenticated)
	_, err = service.CreateForExecution(ctx, collection.Scope{scope.OrganizationID, scope.ActorID, "replacement-member"}, uuid.NewString(), changed)
	require.ErrorIs(t, err, record.ErrForbidden)
	t.Run("agent adoption guard checks new writes and preserves committed replay", func(t *testing.T) {
		captured := &capturedTargetRepository{TargetRepository: repository}
		guarded, err := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: execution, Products: record.OriginalTargetProduct{}, Assets: missingAssets{}, Rules: currentRules{}, Records: captured, Images: recordTestImages{}, Authorizer: authority})
		require.NoError(t, err)
		candidate := record.TargetInput{SourceID: page.Items[0].ID, StoreID: uuid.NewString(), EffectiveVersion: 1}
		_, err = guarded.CreateForAgent(actor, uuid.NewString(), candidate, nil)
		require.ErrorIs(t, err, record.ErrForbidden)
		_, err = guarded.CreateForExecutionForAgent(ctx, scope, uuid.NewString(), candidate, nil)
		require.ErrorIs(t, err, record.ErrForbidden)
		calls, deny := 0, false
		guard := func(_ context.Context, facts record.TargetCommitFacts) error {
			calls++
			if deny {
				return record.ErrForbidden
			}
			require.Equal(t, candidate.SourceID, facts.Record.Source.ID)
			require.Equal(t, scope.OrganizationID, facts.Record.Merchant.OrganizationID)
			require.Equal(t, collection.Digest(facts.Rules), facts.Record.RulesHash)
			require.Equal(t, collection.Digest(facts.Inventory), facts.Record.InventoryHash)
			return nil
		}
		command := uuid.NewString()
		first, err := guarded.CreateForAgent(actor, command, candidate, guard)
		require.NoError(t, err)
		require.Equal(t, 2, calls, "Agent guard runs before mutation and again before commit")
		deny = true // Current mode/configuration no longer permits a new write.
		replay, err := guarded.CreateForAgent(actor, command, candidate, guard)
		require.NoError(t, err)
		require.Equal(t, first.Record, replay.Record)
		require.Equal(t, 2, calls, "service replay must not reapply a write gate")
		transactionReplay, err := repository.SaveTarget(actor, captured.prepared)
		require.NoError(t, err, "transaction receipt replay precedes the new-write gate")
		require.Equal(t, first.Record, transactionReplay.Record)
		require.Equal(t, 2, calls)
		changed := candidate
		changed.ExpectedRevision = first.Record.Revision
		_, err = guarded.CreateForExecutionForAgent(ctx, scope, uuid.NewString(), changed, guard)
		require.ErrorIs(t, err, record.ErrForbidden)
		require.Equal(t, 3, calls)
		head, err := repository.ReadTargetHead(actor, scope, first.Record.TargetID)
		require.NoError(t, err)
		require.Equal(t, first.Record, head)
		original, err := guarded.ReadCommand(actor, command)
		require.NoError(t, err)
		require.Equal(t, first.Record, original.Record)
	})
	t.Run("agent mode revoked at final commit rolls back record head and command", func(t *testing.T) {
		candidate := record.TargetInput{SourceID: page.Items[0].ID, StoreID: uuid.NewString(), EffectiveVersion: 1}
		calls := 0
		guard := func(context.Context, record.TargetCommitFacts) error {
			calls++
			if calls == 2 {
				return record.ErrForbidden
			}
			return nil
		}
		command := uuid.NewString()
		_, err := service.CreateForAgent(actor, command, candidate, guard)
		require.ErrorIs(t, err, record.ErrForbidden)
		require.Equal(t, 2, calls)
		var count int64
		require.NoError(t, db.Table("listing_target_records").Where("organization_id=? AND actor_id=? AND store_id=?", scope.OrganizationID, scope.ActorID, candidate.StoreID).Count(&count).Error)
		require.Zero(t, count, "late revocation must roll back the inserted immutable record")
		_, err = repository.ReadTargetHead(actor, scope, record.TargetIdentity(scope, candidate.SourceID, candidate.StoreID))
		require.ErrorIs(t, err, record.ErrNotFound)
		_, err = repository.ReadTargetCommand(actor, scope, command)
		require.ErrorIs(t, err, record.ErrNotFound)

	})
	t.Run("three TEMU modes share immutable source command and revision storage", func(t *testing.T) {
		for _, mode := range []storecenter.OfficialMerchantMode{storecenter.MerchantLocal, storecenter.MerchantFullyManaged, storecenter.MerchantSemiManaged} {
			targetService, err := record.NewTargetService(record.TargetDependencies{Sources: selector, Products: record.OriginalTargetProduct{}, Assets: missingAssets{}, Rules: currentRules{}, TemuRules: currentTemuSaveRules{mode}, Records: repository, Images: recordTestImages{}, Authorizer: authority})
			require.NoError(t, err)
			command := uuid.NewString()
			in := record.TargetInput{SourceID: page.Items[0].ID, StoreID: uuid.NewString(), EffectiveVersion: 1, Temu: &temugoods.DraftInput{Mode: string(mode), Selection: temumodel.RuleSelection{CatID: 34}}}
			if mode == storecenter.MerchantLocal {
				in.Temu.Local = &temumodel.LocalGoodsV2{Basic: temumodel.LocalGoodsBasic{Name: "Explicit local title", CatID: 34}}
			} else {
				in.Temu.Supplier = &temumodel.SupplierGoods{Name: "Explicit supplier title"}
			}
			saved, err := targetService.Create(actor, command, in)
			require.NoError(t, err)
			require.NotNil(t, saved.Record.Temu)
			require.False(t, saved.Record.Temu.ReadyForUpload)
			replay, err := targetService.Create(actor, command, in)
			require.NoError(t, err)
			require.True(t, replay.Replayed)
			require.Equal(t, saved.Record, replay.Record)
			read, err := repository.ReadTargetRecord(actor, scope, saved.Record.ID)
			require.NoError(t, err)
			require.Equal(t, saved.Record, read)
			foreign := scope
			foreign.OrganizationID = "org-other"
			_, err = repository.ReadTargetRecord(actor, foreign, saved.Record.ID)
			require.ErrorIs(t, err, record.ErrNotFound)
			in.ExpectedRevision = 1
			if in.Temu.Local != nil {
				in.Temu.Local.Basic.Name = "Revised local"
			} else {
				in.Temu.Supplier.Name = "Revised supplier"
			}
			second, err := targetService.Create(actor, uuid.NewString(), in)
			require.NoError(t, err)
			require.EqualValues(t, 2, second.Record.Revision)
			original, err := repository.ReadTargetRecord(actor, scope, saved.Record.ID)
			require.NoError(t, err)
			require.Equal(t, saved.Record, original)
		}
	})
	t.Run("official intent and full result share the existing execution transaction", func(t *testing.T) {
		ready, err := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: execution, Products: record.OriginalTargetProduct{}, Assets: readyAssets{}, Rules: readyRules{}, Records: repository, Images: recordTestImages{}, Authorizer: authority})
		require.NoError(t, err)
		input := record.TargetInput{SourceID: page.Items[0].ID, StoreID: uuid.NewString(), EffectiveVersion: 1}
		input.Draft.Product = model.PublishProduct{CategoryID: 123, BrandCode: "brand-a", Names: []model.LanguageContent{{Language: "en", Name: "Manual complete title"}}, Descriptions: []model.LanguageContent{{Language: "en", Name: "Actual test product description"}}, Attributes: []model.AttributeValue{}}
		input.Draft.Product.SKCs = []model.ProductSKC{{
			SupplierCode: "merchant-product", SaleAttribute: model.AttributeValue{AttributeID: 12, AttributeValueID: pointer(int64(34))},
			SKUs: []model.ProductSKU{{SupplierSKU: "merchant-sku", Length: "10", Width: "10", Height: "10", Weight: pointer(100.0), MallState: 1, Prices: []model.ProductPrice{{BasePrice: 12.5, Currency: "USD", SubSite: "shein-us"}}, Stock: []model.ProductStock{{Quantity: 5}}, SaleAttributes: []model.AttributeValue{}}},
		}}
		input.Draft.Images = []goods.OfficialImageSlot{{Group: "skc", AssetID: "main", Type: 1, Sort: 1}, {Group: "skc", AssetID: "detail", Type: 2, Sort: 2}, {Group: "skc", AssetID: "square", Type: 5, Sort: 3}}
		completed, err := ready.CreateForExecution(ctx, scope, uuid.NewString(), input)
		require.NoError(t, err)
		require.True(t, completed.Record.Result.ReadyForUpload, "%v", completed.Record.Result.Issues)
		_, rules, err := (readyRules{}).ReadTargetRules(ctx, scope, input.StoreID, input.Draft)
		require.NoError(t, err)
		inventory, err := (readyAssets{}).GetApprovedInventory(ctx, asset.InventoryScope{TenantID: scope.OrganizationID, ProductKey: productKey, TargetPlatform: "shein", SourceSnapshotVersion: 1})
		require.NoError(t, err)
		observations := []goods.OfficialImageObservation{}
		for i, item := range inventory.Assets {
			observations = append(observations, goods.OfficialImageObservation{AssetID: item.ID, SourceURL: item.URL, Width: 900, Height: 900, Type: input.Draft.Images[i].Type, RemoteURL: "https://img.shein.com/" + item.ID + ".jpg", ContentHash: collection.Digest("bounded image bytes"), Bytes: 1000, MediaType: "image/jpeg", ResponseHash: collection.Digest("confirmed image response")})
		}
		wire := goods.BuildOfficial(input.Draft, rules, inventory, observations)
		require.NotEmpty(t, wire.SubmissionPayload)
		require.NoError(t, submissionstore.InstallSchema(db))
		_, err = officialstore.NewOfficialRepository(ctx, db)
		require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
		require.NoError(t, officialstore.InstallOfficialSchema(db))
		// Official intents/receipts are append-only for the serving role. Run
		// this existing prepare/complete/readback/rollback suite with that bound.
		require.NoError(t, db.Exec(`CREATE ROLE official_effects_serving NOLOGIN;
GRANT USAGE ON SCHEMA public TO official_effects_serving;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO official_effects_serving;
GRANT INSERT ON listing_submission_official_intents,listing_submission_official_receipts TO official_effects_serving;
GRANT INSERT,UPDATE ON listing_preparation_targets,listing_submission_execution_attempts,listing_submission_target_fences,listing_walmart_sku_bindings TO official_effects_serving`).Error)
		conn, err := pool.Conn(ctx)
		require.NoError(t, err)
		defer conn.Close()
		_, err = conn.ExecContext(ctx, "SET ROLE official_effects_serving")
		require.NoError(t, err)
		defer conn.ExecContext(context.Background(), "RESET ROLE")
		serving, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		var mayUpdate, mayDelete bool
		require.NoError(t, serving.Raw("SELECT has_table_privilege(current_user,'listing_submission_official_intents','UPDATE')").Scan(&mayUpdate).Error)
		require.NoError(t, serving.Raw("SELECT has_table_privilege(current_user,'listing_submission_official_intents','DELETE')").Scan(&mayDelete).Error)
		require.False(t, mayUpdate)
		require.False(t, mayDelete)
		official, err := officialstore.NewOfficialRepository(ctx, serving)
		require.NoError(t, err)
		// Acquire the short-lived owner proof only after all DDL and role setup.
		sourceProof, err := selector.SelectForExecution(ctx, scope, input.SourceID)
		require.NoError(t, err)
		intentKey := uuid.NewString()
		intentProof, err := submission.PrepareOfficialIntent(ctx, sourceProof, completed.Record, intentKey, wire.SubmissionPayload, nil)
		require.NoError(t, err)
		_, err = intentProof.Read(ctx)
		require.NoError(t, err)
		intent, err := official.PrepareOfficial(ctx, intentProof)
		require.NoError(t, err)
		replay, err := official.PrepareOfficial(ctx, intentProof)
		require.NoError(t, err)
		require.Equal(t, intent, replay)
		core, err := submissionstore.NewOfficialEffectsRepository(t.Context(), db)
		require.NoError(t, err)
		kernel, err := submission.NewExecutionKernel(core)
		require.NoError(t, err)
		command := submission.AcquireExecutionCommand{Scope: submission.ExecutionScope{OrganizationID: scope.OrganizationID}, IntentKey: intent.Key, Target: intent.Target, Action: submission.OfficialPublishAction, Payload: wire.SubmissionPayload, ClaimOwnerID: "worker-a", Lease: time.Minute}
		acquired, err := kernel.Acquire(ctx, command)
		require.NoError(t, err)
		require.NotNil(t, acquired.Permit)
		readAttempt, err := kernel.ReadIntent(ctx, command.Scope, intent.Key)
		require.NoError(t, err)
		require.Equal(t, acquired.Attempt, readAttempt)
		_, err = kernel.ReadIntent(ctx, submission.ExecutionScope{OrganizationID: "org-b"}, intent.Key)
		require.ErrorIs(t, err, submission.ErrExecutionNotFound)
		claim := submission.ExecutionClaim{Scope: command.Scope, AttemptID: acquired.Attempt.AttemptID, FenceEpoch: acquired.Permit.FenceEpoch, OwnerID: acquired.Permit.ClaimOwnerID, Token: acquired.Permit.ClaimToken}
		result := model.PublishResult{SPUName: "spu-a", Version: "v1", SKCs: []model.PublishedSKC{{SKCName: "skc-a", SKUs: []model.PublishedSKU{{SupplierSKU: "merchant-sku", SKUCode: "code-a"}}}}, ResponseHash: collection.Digest("full matched official response")}
		proof, err := submission.NewPublishCompletion(scope, completed.Record.ID, productKey, completed.Record.Merchant, acquired.Attempt, claim, wire.Product, result)
		require.NoError(t, err)
		require.NoError(t, db.Exec("CREATE FUNCTION skip_official_receipt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$").Error)
		require.NoError(t, db.Exec("CREATE TRIGGER skip_receipt BEFORE INSERT ON listing_submission_official_receipts FOR EACH ROW EXECUTE FUNCTION skip_official_receipt()").Error)
		_, err = official.CompleteOfficial(ctx, proof)
		require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
		actual, err := kernel.Get(ctx, command.Scope, acquired.Attempt.AttemptID)
		require.NoError(t, err)
		require.Equal(t, submission.ExecutionClaimed, actual.Status, "a failed receipt insert rolls back kernel success and target release together")
		unknown, err := kernel.MarkUnknown(ctx, claim, submission.UnknownResponseLost)
		require.NoError(t, err)
		cohort := submission.SheinPublishReadScope{StoreID: intent.Binding.StoreID, ApplicationID: intent.Binding.ApplicationID, ApplicationType: intent.Binding.ApplicationType, MerchantIdentityHash: intent.Binding.SupplierIdentityHash}
		ids, err := official.ListSheinPublishAttemptIDs(ctx, scope, cohort, unknown.CreatedAt, unknown.CreatedAt.Add(time.Minute), 251)
		require.NoError(t, err)
		require.Equal(t, []string{unknown.AttemptID}, ids, "original UNKNOWN is a candidate before readback")
		readback := model.ProductReadback{CategoryID: wire.Product.CategoryID, ProductTypeID: wire.Product.ProductTypeID, BrandCode: wire.Product.BrandCode, SupplierCode: wire.Product.SupplierCode, Names: wire.Product.Names, SKCSupplierCodes: map[string]string{"skc-a": wire.Product.SKCs[0].SupplierCode}, Product: result}
		resolution, err := submission.NewPublishResolution(scope, intent, completed.Record, unknown, wire.Product, "spu-a", readback)
		require.NoError(t, err)
		wrongEpoch := unknown
		wrongEpoch.FenceEpoch++
		staleProof, err := submission.NewPublishResolution(scope, intent, completed.Record, wrongEpoch, wire.Product, "spu-a", readback)
		require.NoError(t, err)
		_, err = official.ResolveOfficial(ctx, staleProof)
		require.ErrorIs(t, err, submission.ErrExecutionClaimRejected)
		_, err = official.ResolveOfficial(ctx, resolution)
		require.ErrorIs(t, err, submission.ErrExecutionUnavailable)
		actual, err = kernel.Get(ctx, command.Scope, acquired.Attempt.AttemptID)
		require.NoError(t, err)
		require.Equal(t, submission.ExecutionOutcomeUnknown, actual.Status, "failed receipt insert must preserve original UNKNOWN fence")
		require.NoError(t, db.Exec("DROP TRIGGER skip_receipt ON listing_submission_official_receipts").Error)
		require.NoError(t, db.Exec("DROP FUNCTION skip_official_receipt()").Error)
		saved, err := official.ResolveOfficial(ctx, resolution)
		require.NoError(t, err)
		require.Equal(t, "code-a", saved.Product.SKCs[0].SKUs[0].SKUCode)
		repeated, err := official.ResolveOfficial(ctx, resolution)
		require.NoError(t, err)
		require.Equal(t, saved, repeated)
		actual, err = kernel.Get(ctx, command.Scope, acquired.Attempt.AttemptID)
		require.NoError(t, err)
		require.Equal(t, submission.EvidenceProviderReadBack, actual.Evidence.Kind)
		actual, err = kernel.Get(ctx, command.Scope, acquired.Attempt.AttemptID)
		require.NoError(t, err)
		require.Equal(t, submission.ExecutionSucceeded, actual.Status)
		require.Equal(t, saved.ID, actual.Evidence.Reference)
		ids, err = official.ListSheinPublishAttemptIDs(ctx, scope, cohort, actual.CreatedAt, actual.CreatedAt.Add(time.Minute), 251)
		require.NoError(t, err)
		require.Equal(t, []string{saved.ID}, ids, "resolving UNKNOWN retains the original candidate identity")
		ids, err = official.ListSheinPublishAttemptIDs(ctx, scope, cohort, actual.CreatedAt.Add(-time.Minute), actual.CreatedAt, 251)
		require.NoError(t, err)
		require.Empty(t, ids, "the end boundary is exclusive")
		foreignScope := scope
		foreignScope.ActorID = "another-actor"
		ids, err = official.ListSheinPublishAttemptIDs(ctx, foreignScope, cohort, actual.CreatedAt, actual.CreatedAt.Add(time.Minute), 251)
		require.NoError(t, err)
		require.Empty(t, ids)
		foreignMerchant := cohort
		foreignMerchant.MerchantIdentityHash = collection.Digest("another merchant")
		ids, err = official.ListSheinPublishAttemptIDs(ctx, scope, foreignMerchant, actual.CreatedAt, actual.CreatedAt.Add(time.Minute), 251)
		require.NoError(t, err)
		require.Empty(t, ids)
		t.Run("SHEIN shelf binds original receipt after a newer local head and completes atomically", func(t *testing.T) {
			changed := input
			changed.ExpectedRevision = completed.Record.Revision
			newer, e := ready.CreateForExecution(ctx, scope, uuid.NewString(), changed)
			require.NoError(t, e)
			require.NotEqual(t, completed.Record.ID, newer.Record.ID)
			prepare, e := submission.NewShelfIntent(ctx, sourceProof, completed.Record, saved, completed.Record.Merchant, uuid.NewString(), "skc-a", uuid.NewString(), collection.Digest("audit2:off"), time.Now())
			require.NoError(t, e)
			shelf, e := official.PrepareShelfIntent(ctx, prepare)
			require.NoError(t, e)
			_, e = kernel.ReadIntent(ctx, command.Scope, shelf.Key)
			require.ErrorIs(t, e, submission.ErrExecutionNotFound, "T1 has no attempt or send permit")
			send := submission.AcquireExecutionCommand{Scope: command.Scope, IntentKey: shelf.Key, Target: shelf.Target, Action: submission.SheinShelfAction, Payload: submission.ShelfPayload(shelf), ClaimOwnerID: "shelf-worker", Lease: time.Minute}
			first, e := kernel.Acquire(ctx, send)
			require.NoError(t, e)
			require.NotNil(t, first.Permit)
			replay, e := kernel.Acquire(ctx, send)
			require.NoError(t, e)
			require.Nil(t, replay.Permit)
			secondProof, e := submission.NewShelfIntent(ctx, sourceProof, completed.Record, saved, completed.Record.Merchant, uuid.NewString(), "skc-a", uuid.NewString(), collection.Digest("audit2:off"), time.Now())
			require.NoError(t, e)
			second, e := official.PrepareShelfIntent(ctx, secondProof)
			require.NoError(t, e)
			duplicate := send
			duplicate.IntentKey = second.Key
			duplicate.Payload = submission.ShelfPayload(second)
			_, e = kernel.Acquire(ctx, duplicate)
			require.ErrorIs(t, e, submission.ErrExecutionTargetClaimed)
			shelfClaim := submission.ExecutionClaim{Scope: send.Scope, AttemptID: first.Attempt.AttemptID, FenceEpoch: first.Permit.FenceEpoch, OwnerID: first.Permit.ClaimOwnerID, Token: first.Permit.ClaimToken}
			completion, e := submission.NewShelfCompletion(shelf, first.Attempt, shelfClaim, model.ShelfResult{SKC: "skc-a", Site: "shein-us", ResponseHash: collection.Digest("shelf response")})
			require.NoError(t, e)
			require.NoError(t, db.Exec("CREATE FUNCTION skip_official_shelf_receipt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$").Error)
			require.NoError(t, db.Exec("CREATE TRIGGER skip_receipt BEFORE INSERT ON listing_submission_official_receipts FOR EACH ROW EXECUTE FUNCTION skip_official_shelf_receipt()").Error)
			_, e = official.CompleteOfficial(ctx, completion)
			require.Error(t, e)
			kept, e := kernel.Get(ctx, send.Scope, first.Attempt.AttemptID)
			require.NoError(t, e)
			require.Equal(t, submission.ExecutionClaimed, kept.Status)
			require.NoError(t, db.Exec("DROP TRIGGER skip_receipt ON listing_submission_official_receipts").Error)
			require.NoError(t, db.Exec("DROP FUNCTION skip_official_shelf_receipt()").Error)
			_, e = official.CompleteOfficial(ctx, completion)
			require.NoError(t, e)
			_, e = kernel.Acquire(ctx, duplicate)
			require.ErrorIs(t, e, submission.ErrExecutionTargetSucceeded)
		})
		retained, err := official.ReadOfficial(ctx, scope, saved.ID)
		require.NoError(t, err)
		require.Equal(t, saved, retained)
		_, err = official.ReadOfficial(ctx, collection.Scope{scope.OrganizationID, scope.ActorID, "replacement-member"}, saved.ID)
		require.ErrorIs(t, err, submission.ErrExecutionNotFound)
		command.IntentKey = uuid.NewString()
		blocked, err := kernel.Acquire(ctx, command)
		require.ErrorIs(t, err, submission.ErrExecutionTargetSucceeded, "another batch or record cannot publish a second product into the same confirmed channel")
		require.Nil(t, blocked.Permit)
		for _, loseResponse := range []bool{false, true} {
			input.StoreID = uuid.NewString()
			local, err := ready.CreateForExecution(ctx, scope, uuid.NewString(), input)
			require.NoError(t, err)
			merchant := &uploadExecutionMerchant{binding: local.Record.Merchant, loseResponse: loseResponse}
			uploader, err := listingapp.NewUploadService(listingapp.UploadDependencies{
				Sources: selector, Products: record.OriginalTargetProduct{}, Assets: readyAssets{},
				Rules: uploadExecutionRules{local.Record.Merchant, rules}, Records: repository, Authorization: execution,
				Stores: uploadExecutionStore{merchant}, Images: uploadExecutionProbe{}, Kernel: kernel, Intents: official, Receipts: official,
			})
			require.NoError(t, err)
			key := uuid.NewString()
			result, err := uploader.Upload(ctx, scope, key, local.Record.ID)
			require.NoError(t, err)
			want := submission.ExecutionSucceeded
			if loseResponse {
				want = submission.ExecutionOutcomeUnknown
			}
			require.Equal(t, want, result.Status)
			require.Equal(t, 3, merchant.images)
			require.Equal(t, 1, merchant.products)
			for _, retryKey := range []string{key, uuid.NewString()} {
				replay, err := uploader.Upload(ctx, scope, retryKey, local.Record.ID)
				require.NoError(t, err)
				require.Equal(t, want, replay.Status)
				require.Equal(t, 1, merchant.products)
				require.Equal(t, 3, merchant.images)
			}
		}
	})
}

type recordTestImages struct{}

func (recordTestImages) Probe(_ context.Context, a asset.ApprovedAsset, typ int) (goods.OfficialImageObservation, error) {
	return goods.OfficialImageObservation{AssetID: a.ID, SourceURL: a.URL, Width: 900, Height: 900, Type: typ, ContentHash: collection.Digest(a.ID), Bytes: 1000, MediaType: "image/jpeg"}, nil
}
