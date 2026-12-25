package httpapi

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	dataservicesapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/dataservices"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	keystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	jobstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/dataacquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// Build real product publications, Collection links and optionally an existing
// market assessment before entering Chat. The IAM and downloaded provider bytes
// are synthetic. The later read-only tools do not receive this fixture or its case.
type savedGoalOwner struct {
	db       *gorm.DB
	research *research.Service
	products *collection.Service
	access   *sheinResearchAccess
	actor    context.Context
}

func newSavedGoalOwner(t *testing.T, db *gorm.DB, project string) *savedGoalOwner {
	t.Helper()
	ctx := context.Background()
	scope := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: scope.MemberID, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)})
	access := &sheinResearchAccess{scope: scope, project: project}
	for _, install := range []func(*gorm.DB) error{collectionstore.InstallSchema, keystore.InstallSchema, keystore.InstallCustomSchema, jobstore.InstallSchema, researchstore.InstallSchema} {
		require.NoError(t, install(db))
	}
	require.NoError(t, db.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='product_research_runtime') THEN CREATE ROLE product_research_runtime LOGIN PASSWORD 'goal-local-research'; END IF; END $$; REVOKE CREATE ON SCHEMA public FROM PUBLIC`).Error)
	require.NoError(t, researchstore.GrantRuntime(db))
	require.NoError(t, researchstore.InstallSupplierReviewSchema(db))
	require.NoError(t, researchstore.InstallAssessmentSchema(db))
	var name string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&name).Error)
	runtime, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+name+" options='-c role=product_research_runtime'"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := runtime.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	repo, err := researchstore.New(ctx, runtime)
	require.NoError(t, err)
	cr, err := collectionstore.NewRepository(ctx, db, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	cs, err := collection.NewService(cr, access, access)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	cs.WithSnapshots(snapshots)
	data, err := dataservicesapp.NewModule(ctx, dataservicesapp.Dependencies{ProductDB: db, Access: access, Live: access, Specialist: access})
	require.NoError(t, err)
	sources := researchSources{collections: cs, data: data}
	svc := research.New(repo, sheinResearchProject{access}, sources)
	svc.SupplierSources = sources
	svc.AssessmentExpiry = supplierEvidenceExpiry
	return &savedGoalOwner{db: db, research: svc, products: cs, access: access, actor: ctx}
}
func goalStorageSample(asin, title, pack string, price float64, captured time.Time) dataacquisition.Evidence {
	return dataacquisition.Evidence{Site: "us", ASIN: asin, Title: title, MainImage: "https://m.media-amazon.com/images/I/fixture.jpg", Availability: "available", Price: price, Currency: "USD", CapturedAt: captured.UTC().Format(time.RFC3339), ParserVersion: "amazon-v1", Attributes: map[string]string{"pack": pack, "unit": "piece"}}
}
func (f *savedGoalOwner) save(t *testing.T, assessment bool, samples ...dataacquisition.Evidence) []research.CandidateView {
	t.Helper()
	ctx, p, s := f.actor, f.access.project, f.access.scope
	if len(samples) > 0 {
		sources := publishResearchAmazonFixture(t, ctx, f.db, f.access, "under sink organizer", samples...)
		for _, sample := range samples {
			in := sources[sample.ASIN]
			var id string
			require.NoError(t, f.db.Table("product_collection_items").Select("id").Where("organization_id = ? AND actor_id = ? AND source_operation_id = ?", s.OrganizationID, s.ActorID, in.OperationID).Scan(&id).Error)
			item, err := f.products.ReadItem(ctx, id)
			require.NoError(t, err)
			require.Equal(t, in, item.Item.Source)
			_, err = f.research.Execute(ctx, s, p, uuid.NewString(), research.Command{Action: "link", Selections: []research.Selection{{ItemID: item.Item.ID, Revision: item.Item.Revision, PublicationID: in.PublicationID, Version: in.Version}}})
			require.NoError(t, err)
		}
	}
	page, err := f.research.List(ctx, s, p, "")
	require.NoError(t, err)
	if assessment {
		require.NotEmpty(t, page.Items)
		row := page.Items[0]
		for _, next := range page.Items[1:] {
			if next.Observation.Ref.Selection.ItemID < row.Observation.Ref.Selection.ItemID {
				row = next
			}
		} // Inspector orders by the immutable item ID.
		rec, err := f.research.Execute(ctx, s, p, uuid.NewString(), research.Command{Action: research.SaveAssessment, CandidateID: row.ID, ExpectedRevision: row.Revision, LinkID: row.SelectedLinkID, EvidenceDigest: row.EvidenceDigest, Assessment: &research.AssessmentInput{Cost: research.CostInput{Rule: "fixed_percent", PurchaseCurrency: "USD"}}})
		require.NoError(t, err)
		require.NotNil(t, rec.AssessmentRef)
		as, err := f.research.ReadAssessment(ctx, s, p, row.ID, rec.Key)
		require.NoError(t, err)
		require.NotNil(t, as.Detail)
		require.Equal(t, *rec.AssessmentRef, as.Detail.Ref)
		page, err = f.research.List(ctx, s, p, "")
		require.NoError(t, err)
	}
	return page.Items
}

// Settle a synthetic original through its existing acquisition owner. No
// execution worker, provider or model is involved.
func (f *savedGoalOwner) saveTerminalQuery(t *testing.T, scope collection.Scope, keyword, category string, sample dataacquisition.Evidence) dataacquisition.Job {
	t.Helper()
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID,
		EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Hour)})
	access := &sheinResearchAccess{scope: scope, project: f.access.project}
	source := publishResearchAmazonQueryFixture(t, ctx, f.db, access, dataacquisition.Query{Site: "us", Mode: "keyword", Keyword: keyword, CategoryNode: category, Limit: 5, Fields: []string{"attributes", "price", "currency"}}, sample)[sample.ASIN]
	publisher, err := dataservicesapp.NewProductPublisher(access)
	require.NoError(t, err)
	repo, err := jobstore.NewRepository(ctx, f.db, access, publisher, func(*gorm.DB) (dataacquisition.CapturedResultReader, error) {
		return nil, dataacquisition.ErrUnavailable
	})
	require.NoError(t, err)
	job, item, err := repo.ReadCaptured(ctx, scope, source.OperationID)
	require.NoError(t, err)
	require.Equal(t, "SAVED", item.State)
	require.Equal(t, &source, item.Source)
	job, err = repo.Finish(ctx, job)
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", job.State)
	require.Equal(t, 1, job.Saved)
	require.Zero(t, job.Pending)
	return job
}

// Move the selected candidate to an actual later publication with the same ASIN.
// Old links and the original stored assessment remain readable, but not current.
func (f *savedGoalOwner) makeAssessmentHistorical(t *testing.T, id string, now time.Time) {
	t.Helper()
	setup := *f
	svc := *f.research
	svc.Projects = sheinResearchProject{f.access}
	setup.research = &svc
	scope, project := f.access.scope, f.access.project
	rows, err := svc.List(f.actor, scope, project, "")
	require.NoError(t, err)
	var original research.CandidateView
	for _, c := range rows.Items {
		if c.ID == id {
			original = c
		}
	}
	require.NotNil(t, original.Observation)
	old, err := svc.Assessments(f.actor, scope, project, id, 0)
	require.NoError(t, err)
	require.Len(t, old.Items, 1)
	require.Equal(t, "CURRENT", old.Items[0].Applicability)
	setup.save(t, false, goalStorageSample(original.Observation.ASIN, original.Observation.Title, "1 piece", 31.75, now.Add(time.Minute)))
	curr, err := svc.Store.Load(f.actor, scope, project, id)
	require.NoError(t, err)
	require.Len(t, curr.Links, 2)
	for _, link := range curr.Links {
		if link.ID != original.SelectedLinkID {
			_, err = svc.Execute(f.actor, scope, project, uuid.NewString(), research.Command{Action: "select", CandidateID: id, ExpectedRevision: curr.Revision, LinkID: link.ID})
			require.NoError(t, err)
		}
	}
	prior, err := svc.ReadAssessment(f.actor, scope, project, id, old.Items[0].ID)
	require.NoError(t, err)
	require.NotNil(t, prior.Detail)
	require.Equal(t, "HISTORICAL", prior.Applicability)
}
func TestMessageGoalSavedMarketOwner(t *testing.T) {
	f := newAcquisitionHTTPFixture(t)
	m := newSavedGoalOwner(t, f.owner, uuid.NewString())
	now := time.Now().UTC()
	items := m.save(t, true, goalStorageSample("B000123456", "Single adjustable organizer", "1 piece", 29.99, now), goalStorageSample("B000123457", "Single fixed organizer", "1 piece", 24.99, now))
	require.Len(t, items, 2)
	for _, c := range items {
		require.NotNil(t, c.Observation)
		require.Equal(t, "USD", c.Observation.Currency)
		require.Equal(t, "displayed_listing_offer", c.Observation.PriceBasis)
	}
}
