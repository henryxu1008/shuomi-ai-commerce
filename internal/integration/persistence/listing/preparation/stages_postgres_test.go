package preparationpersistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"sort"
	"strings"
	"testing"
	"time"
)

// Use GORM's actual statement/row counters, including the page summary,
// without imposing a latency threshold on CI.
type stageReadTrace struct {
	logger.Interface
	statements, returned, projections, projected int64
}

func (m *stageReadTrace) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	sql, n := fc()
	m.statements++
	m.returned += max(0, n)
	if strings.HasPrefix(sql, "FETCH FORWARD") {
		m.projections++
		m.projected += max(0, n)
	}
}

type stageReboundMerchant struct {
	stageMerchantFixture
	reads int
}

func (m *stageReboundMerchant) ReadTargetMerchant(ctx context.Context, scope collection.Scope, store string) (storecenter.ProductMerchantBinding, error) {
	m.reads++
	v, err := m.stageMerchantFixture.ReadTargetMerchant(ctx, scope, store)
	m.binding.SupplierIdentityHash = collection.Digest("replacement")
	return v, err
}

func TestStagePageReadCostAndCounts(t *testing.T) {
	ctx, db := preparationTestDB(t)
	require.NoError(t, InstallOperationSchema(db))
	require.NoError(t, recordstore.InstallSchema(db))
	require.NoError(t, submissionstore.InstallSchema(db))
	require.NoError(t, officialstore.InstallOfficialSchema(db))
	collectionRepo, err := collectionstore.NewRepository(ctx, db, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	scope := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	auth := fixedAuth{scope}
	collections, err := collection.NewService(collectionRepo, auth, unusedSources{})
	require.NoError(t, err)
	repo, err := NewRepository(ctx, db)
	require.NoError(t, err)
	service, err := preparation.NewService(repo, collections, auth)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(service, collections, repo, snapshots)
	require.NoError(t, err)
	merchant := storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: uuid.NewString(), Platform: storecenter.PlatformShein, Site: "shein-us", StoreVersion: 1, ConnectionRevision: 1, ApplicationRevision: "v1:self_operated", ApplicationID: "app-a", ApplicationType: storecenter.ApplicationSelfOperated, SupplierIdentityHash: collection.Digest("merchant")}
	app := listingapp.Application{Preparations: service, Sources: selector, Authorization: auth, StageProjection: listingapp.ReviewProjection{Facts: stageFactsFixture{repo}}, TargetMerchants: stageMerchantFixture{binding: merchant}}
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	for _, size := range []int{20, 200, 1000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			batchID, _ := seedPreparationBatch(t, db, scope, size)
			receipt, e := service.Transfer(actor, uuid.NewString(), preparation.TransferInput{BatchID: batchID, ExpectedRevision: 1})
			require.NoError(t, e)
			prep := receipt.Preparation.ID
			var ids []string
			require.NoError(t, db.Table("listing_preparation_sources").Where("preparation_id=?", prep).Order("id").Pluck("id", &ids).Error)
			require.Len(t, ids, size)
			if size == 20 {
				t.Run("merchant changed while reading summaries", func(t *testing.T) {
					changed := app
					target := &stageReboundMerchant{stageMerchantFixture: stageMerchantFixture{binding: merchant}}
					changed.TargetMerchants = target
					page, err := changed.Stages(actor, prep, merchant.StoreID, "all", collection.Query{Limit: 20}, "")
					require.Error(t, err)
					require.Empty(t, page.Items)
					require.Empty(t, page.Counts)
					require.Equal(t, 1, target.reads, "recheck locally, without repeating the provider identity read")
				})
			}
			require.NoError(t, db.Exec("ANALYZE").Error)
			for _, position := range []string{"first", "last"} {
				t.Run(position, func(t *testing.T) {
					q := collection.Query{Limit: 20}
					start := 0
					if position == "last" && size > 20 {
						start = size - 20
						q.After = ids[start-1]
					}
					original := db.Logger
					defer func() { db.Logger = original }()
					var times []time.Duration
					var counts stageReadTrace
					for i := 0; i < 6; i++ {
						counts = stageReadTrace{Interface: original}
						db.Logger = &counts
						begin := time.Now()
						page, err := app.Stages(actor, prep, merchant.StoreID, "all", q, "")
						elapsed := time.Since(begin)
						if i > 0 {
							times = append(times, elapsed)
						}
						require.NoError(t, err)
						require.EqualValues(t, size, page.BatchTotal)
						require.EqualValues(t, size, page.Total)
						require.EqualValues(t, size, page.Counts["all"])
						require.EqualValues(t, size, page.Counts["waiting"])
						require.Len(t, page.Items, 20)
						for j, item := range page.Items {
							require.Equal(t, ids[start+j], item.SourceID)
							require.Equal(t, "waiting", item.Stage)
							require.NotNil(t, item.Summary)
							require.Equal(t, "SKU-SECOND-PAGE", item.Summary.SKU)
						}
						if start+20 < size {
							require.Equal(t, ids[start+19], page.NextCursor)
						} else {
							require.Empty(t, page.NextCursor)
						}
					}
					sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
					t.Logf("size=%d page=%s SQL=%d rows=%d stageSQL=%d stageRows=%d median=%s", size, position, counts.statements, counts.returned, counts.projections, counts.projected, times[len(times)/2])
					require.LessOrEqual(t, counts.statements, int64(5))
					require.LessOrEqual(t, counts.returned, int64(45))
				})
			}
			if size == 200 {
				t.Run("filters", func(t *testing.T) {
					testStageFilters(t, actor, db, scope, app, prep, merchant.StoreID, ids)
				})
			}
		})
	}
}

// Exercise filtering and review decisions against the same retained products
// as the page-size regression, including decisions outside the visible page.
func testStageFilters(t *testing.T, ctx context.Context, db *gorm.DB, scope collection.Scope, app listingapp.Application, prep, store string, ids []string) {
	t.Helper()
	read := func(stage, kind, keyword, after string, limit int, plans ...string) listingapp.StagePage {
		t.Helper()
		p, err := app.Stages(ctx, prep, store, stage, collection.Query{Keyword: keyword, Limit: limit, After: after}, kind, plans...)
		require.NoError(t, err)
		return p
	}
	for _, k := range []string{"商品", "sku-second", "second-page 待适配", "完整批次"} {
		p := read("all", "own", k, ids[187], 20)
		require.EqualValues(t, 200, p.Total, k)
		require.Len(t, p.Items, 12)
		require.Empty(t, p.NextCursor)
	}
	for _, k := range []string{"%", "_", "SKU-SECOND-PAGE extra"} {
		p := read("all", "", k, "", 20)
		require.Zero(t, p.Total)
		require.Empty(t, p.Items)
		require.EqualValues(t, 200, p.Counts["waiting"])
	}
	require.Zero(t, read("all", "acquisition", "", ids[12], 20).Total)
	require.Empty(t, read("all", "", "", ids[199], 20).Items)

	var products []string
	require.NoError(t, db.Table("listing_preparation_sources").Where("preparation_id=?", prep).Order("id").Pluck("product_key", &products).Error)
	require.Len(t, products, len(ids))
	require.EqualValues(t, 1, read("all", "", strings.ToUpper(products[23]), "", 20).Total)

	// Retain Go's literal Unicode lower-case and composite search ordering.
	raw := []byte(`{"title":"İstanbul KIT 25%_","variants":[{"sku":"SKU-SECOND-PAGE"},{"sku":"Café"}]}`)
	hash := sha256.Sum256(raw)
	require.NoError(t, db.Exec("UPDATE product_snapshot_versions SET snapshot_json=?::json,payload_hash=? WHERE tenant_id=? AND product_key=? AND version=1", string(raw), hex.EncodeToString(hash[:]), scope.OrganizationID, products[183]).Error)
	for _, k := range []string{"istanbul kit", "25%_", "PAGE CAFÉ", "café 待适配"} {
		p := read("all", "own", k, "", 20)
		require.EqualValues(t, 1, p.Total, k)
		require.Equal(t, ids[183], p.Items[0].SourceID)
	}

	require.NoError(t, InstallUploadPlanSchema(db))
	plans, err := NewUploadPlanRepository(ctx, db)
	require.NoError(t, err)
	app.UploadPlans, err = preparation.NewUploadPlanService(fixedAuth{scope}, plans, uploadPlanInputsFixture{})
	require.NoError(t, err)
	input := preparation.UploadPlanInput{PreparationID: prep, ExpectedRevision: 1, StoreID: store, Rule: "standard", PublicationMode: "platform", SourceIDs: []string{ids[1], ids[23], ids[183]}}
	created, err := app.UploadPlans.Create(ctx, uuid.NewString(), input)
	require.NoError(t, err)
	plan := created.Plan.ID
	p := read("all", "", "", ids[1], 1, plan)
	require.EqualValues(t, 3, p.Total)
	require.EqualValues(t, 3, p.BatchTotal)
	require.Equal(t, ids[23], p.NextCursor)
	p = read("waiting", "", "café", ids[23], 1, plan)
	require.EqualValues(t, 1, p.Total)
	require.EqualValues(t, 3, p.Counts["all"])
	require.Equal(t, ids[183], p.Items[0].SourceID)
	_, err = app.Stages(ctx, prep, store, "all", collection.Query{Limit: 20, After: ids[5]}, "", plan)
	require.ErrorIs(t, err, preparation.ErrNotFound)

	for _, change := range []func(*collection.Scope){
		func(v *collection.Scope) { v.OrganizationID = "org-b" },
		func(v *collection.Scope) { v.ActorID = "actor-b" },
		func(v *collection.Scope) { v.MemberID = "member-b" },
	} {
		other := scope
		change(&other)
		w, err := app.StageProjection.Facts.ReadStageWindow(ctx, other, preparation.StageQuery{PreparationID: prep, StoreID: store, SupplierHash: collection.Digest("merchant"), Stage: "all", Page: collection.Query{Limit: 20}}, nil)
		require.NoError(t, err)
		require.Zero(t, w.Counts["all"])
		require.Empty(t, w.Items)
	}
	testStageReviewPages(t, ctx, db, scope, app, prep, store, ids, products, plan)
}
func testStageReviewPages(t *testing.T, ctx context.Context, db *gorm.DB, scope collection.Scope, app listingapp.Application, prep, store string, ids, products []string, plan string) {
	t.Helper()
	require.NoError(t, reviewstore.InstallSchema(db))
	reviews, err := reviewstore.NewRepository(db, func(*gorm.DB) (review.SourcePublicationReader, error) { return nil, review.ErrUnavailable })
	require.NoError(t, err)
	app.StageProjection.Reviews = reviews
	op := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO listing_preparation_operations
		(organization_id,actor_id,member_id,id,command_key,input_hash,input_json,preparation_id,store_id,action,item_count,status,execution,created_at)
		VALUES(?,?,?,?,?,?,'{}',?,?,'optimize',126,'running','started',now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, op, uuid.NewString(), collection.Digest("stage-op"), prep, store).Error)
	var last review.Record
	for i := 0; i < 126; i++ {
		target, recordID, proposal := uuid.NewString(), uuid.NewString(), uuid.NewString()
		body := fmt.Sprintf(`{"effectiveVersion":1,"result":{"ready_for_upload":%t}}`, i%2 == 0)
		require.NoError(t, db.Exec(`INSERT INTO listing_target_records(organization_id,actor_id,member_id,id,target_id,source_id,store_id,site,revision,input_hash,body_hash,body_json,created_at)
			VALUES(?,?,?,?,?,?,?,'shein-us',1,?,?,?::jsonb,now())`, scope.OrganizationID, scope.ActorID, scope.MemberID, recordID, target, ids[i], store, collection.Digest("input"), collection.Digest(body), body).Error)
		require.NoError(t, db.Exec(`INSERT INTO listing_preparation_targets(organization_id,actor_id,member_id,id,source_id,store_id,site,current_record_id,revision)
			VALUES(?,?,?,?,?,?,'shein-us',?,1)`, scope.OrganizationID, scope.ActorID, scope.MemberID, target, ids[i], store, recordID).Error)
		status := preparation.ItemReview
		rev := 1
		switch i {
		case 120:
			status = preparation.ItemRunning
		case 121:
			status = preparation.ItemUnknown
		case 122:
			rev = 2 // stale, must not read the missing proposal
		case 123:
			status = preparation.ItemFailed
		case 124:
			status = preparation.ItemPending
		case 125:
			recordID = uuid.NewString()
		default:
			state := []string{"pending", "rejected", "rejected", "accepted"}[i%4]
			last = review.Record{ID: proposal, Org: scope.OrganizationID, Owner: scope.ActorID, State: state, Revision: 1, Title: "Item", Policy: "title-review-v1", Input: review.CreateInput{ProductKey: products[i], BaseVersion: 1}}
			raw, err := json.Marshal(last)
			require.NoError(t, err)
			require.NoError(t, db.Exec("INSERT INTO product_title_proposals(org,id,owner,state,payload) VALUES(?,?,?,?,?)", last.Org, last.ID, last.Owner, last.State, raw).Error)
		}
		require.NoError(t, db.Exec(`INSERT INTO listing_preparation_operation_items
			(organization_id,actor_id,member_id,operation_id,source_id,record_id,record_revision,status,result_reference)
			VALUES(?,?,?,?,?,?,?,?,?)`, scope.OrganizationID, scope.ActorID, scope.MemberID, op, ids[i], recordID, rev, status, proposal).Error)
	}
	read := func(stage, after string, limit int, planIDs ...string) listingapp.StagePage {
		t.Helper()
		p, e := app.Stages(ctx, prep, store, stage, collection.Query{Limit: limit, After: after, Keyword: "SKU-second"}, "own", planIDs...)
		require.NoError(t, e)
		return p
	}
	counter := &stageQueryCount{Interface: db.Logger}
	original := db.Logger
	db.Logger = counter
	defer func() { db.Logger = original }()
	p := read("review", "", 20)
	db.Logger = original
	require.LessOrEqual(t, counter.reads, 8, "proposal owner must read by batch")
	require.Equal(t, map[string]int64{"all": 200, "waiting": 74, "ready": 31, "missing": 32, "uploaded": 0, "review": 63}, p.Counts)
	require.EqualValues(t, 63, p.Total)
	require.Len(t, p.Items, 20)
	require.Equal(t, ids[39], p.NextCursor)
	require.Equal(t, op, p.Items[0].OperationID)
	require.NotNil(t, p.Items[0].Review)
	require.Equal(t, ids[0], p.Items[0].Review.SourceID)
	p = read("review", ids[116], 20)
	require.Len(t, p.Items, 4)
	require.Equal(t, ids[119], p.Items[0].SourceID)
	require.Equal(t, last.ID, p.Items[0].Review.ResultReference)
	require.Equal(t, ids[120], p.Items[1].SourceID)
	require.Nil(t, p.Items[1].Review)
	require.Equal(t, op, p.Items[1].OperationID)
	require.Empty(t, p.NextCursor)
	p = read("waiting", ids[117], 2)
	require.EqualValues(t, 105, p.Total)
	require.Equal(t, ids[118], p.Items[0].SourceID)
	require.Equal(t, "ready", p.Items[0].Stage)
	require.Nil(t, p.Items[0].Review)
	require.Empty(t, p.Items[0].OperationID)
	require.Equal(t, ids[122], p.NextCursor)
	p = read("all", ids[117], 10)
	require.EqualValues(t, 200, p.Total)
	for i, item := range p.Items {
		require.Equal(t, ids[118+i], item.SourceID)
	}
	p = read("all", "", 20, plan)
	require.EqualValues(t, 3, p.Total)
	require.EqualValues(t, 1, p.Counts["review"])
	require.EqualValues(t, 1, p.Counts["missing"])
	require.EqualValues(t, 1, p.Counts["waiting"])

	// An independent writer commits between the first and second hundred.
	// The page must describe the original snapshot, never a mixture.
	between := func(t *testing.T, keyword string, mutate func() error) {
		t.Helper()
		changed := false
		var writeErr error
		require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:after_reading_first_proposals", func(tx *gorm.DB) {
			if !changed && tx.Statement.Table == "product_title_proposals" {
				changed = true
				writeErr = mutate()
			}
		}))
		defer func() { require.NoError(t, db.Callback().Query().Remove("test:after_reading_first_proposals")) }()
		stage := "review"
		if keyword != "" {
			stage = "all"
		}
		page, e := app.Stages(ctx, prep, store, stage, collection.Query{Limit: 100, After: ids[115], Keyword: keyword}, "")
		require.True(t, changed)
		require.NoError(t, writeErr)
		require.NoError(t, e)
		if keyword != "" {
			require.EqualValues(t, 1, page.Total)
			require.Len(t, page.Items, 1)
			require.Equal(t, ids[119], page.Items[0].SourceID)
			return
		}
		require.EqualValues(t, 63, page.Total)
		require.Len(t, page.Items, 5)
		for i, j := range []int{116, 119, 120, 121, 124} {
			require.Equal(t, ids[j], page.Items[i].SourceID)
		}
	}
	t.Run("swap review candidates without changing their count", func(t *testing.T) {
		defer func() {
			require.NoError(t, db.Exec(`UPDATE listing_preparation_operation_items SET
			status=CASE WHEN source_id=? THEN 'review' ELSE 'running' END,result_reference=CASE WHEN source_id=? THEN ? ELSE '' END
			WHERE operation_id=? AND source_id IN ?`, ids[119], ids[119], last.ID, op, ids[119:121]).Error)
		}()
		between(t, products[119], func() error {
			v := last
			v.ID = uuid.NewString()
			v.Input.ProductKey = products[120]
			raw, e := json.Marshal(v)
			if e != nil {
				return e
			}
			return db.Transaction(func(tx *gorm.DB) error {
				if e := tx.Exec("INSERT INTO product_title_proposals(org,id,owner,state,payload) VALUES(?,?,?,?,?)", v.Org, v.ID, v.Owner, v.State, raw).Error; e != nil {
					return e
				}
				return tx.Exec(`UPDATE listing_preparation_operation_items SET
					status=CASE WHEN source_id=? THEN 'failed' ELSE 'review' END,
					result_reference=CASE WHEN source_id=? THEN ? ELSE '' END
					WHERE operation_id=? AND source_id IN ?`, ids[119], ids[120], v.ID, op, ids[119:121]).Error
			})
		})
	})
	t.Run("two owner decisions committed together", func(t *testing.T) {
		change := func(state string) error {
			return db.Exec(`UPDATE product_title_proposals SET state=?,payload=convert_to(jsonb_set(convert_from(payload,'UTF8')::jsonb,'{State}',to_jsonb(?::text))::text,'UTF8')
				WHERE id IN (SELECT result_reference FROM listing_preparation_operation_items WHERE operation_id=? AND source_id IN ?)`,
				state, state, op, []string{ids[3], ids[119]}).Error
		}
		defer func() { require.NoError(t, change("accepted")) }()
		between(t, "", func() error { return change("rejected") })
		require.EqualValues(t, 61, read("review", "", 20).Total)
	})

	// No page or counts if even an off-page decision has the wrong original version or owner.
	last.Input.BaseVersion = 2
	raw, err := json.Marshal(last)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE product_title_proposals SET payload=? WHERE id=?", raw, last.ID).Error)
	checkClosed := func() {
		got, e := app.Stages(ctx, prep, store, "waiting", collection.Query{Limit: 1}, "")
		require.Error(t, e)
		require.Empty(t, got.Items)
		require.Empty(t, got.Counts)
	}
	checkClosed()
	last.Input.BaseVersion = 1
	last.Owner = "actor-b"
	raw, err = json.Marshal(last)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE product_title_proposals SET owner=?,payload=? WHERE id=?", last.Owner, raw, last.ID).Error)
	checkClosed()
	// An unselected source never forces an unrelated review read.
	require.EqualValues(t, 3, read("all", "", 20, plan).Total)
}

// Bind Product Review to the exact read-only transaction that owns the
// cursor. No connection or transaction is exposed to the domain layer.
type stageFactsFixture struct{ *Repository }

func (s stageFactsFixture) ReadStageWindow(ctx context.Context, scope preparation.Scope, q preparation.StageQuery, visit listingapp.StageReviewVisitor) (preparation.StageWindow, error) {
	return s.Repository.ReadStageWindow(ctx, scope, q, func(tx *gorm.DB, batch []preparation.SourceStageFacts, refs []string) error {
		if visit == nil {
			return preparation.ErrUnavailable
		}
		records, err := reviewstore.ReadOwnedBatch(ctx, tx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, refs)
		if err != nil {
			return preparation.ErrUnavailable
		}
		return visit(batch, records)
	})
}
