package preparationpersistence

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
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
	if strings.Contains(sql, "listing_preparation_sources") && strings.Contains(sql, "listing_preparation_targets") {
		m.projections++
		m.projected += max(0, n)
	}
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
	app := listingapp.Application{Preparations: service, Sources: selector, Authorization: auth, StageProjection: listingapp.ReviewProjection{Facts: repo}, TargetMerchants: stageMerchantFixture{binding: merchant}}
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
		})
	}
}
