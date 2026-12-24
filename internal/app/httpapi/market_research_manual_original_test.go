package httpapi

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	dataservicesapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/dataservices"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The old fixture publishes test setup only in this task-owned PostgreSQL.
// Normal application composition receives only the new read capability.
func TestResearchManualOriginalApplicationAssessmentRecoveryAndIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("manual1205"), tcpostgres.WithUsername("fixture_owner"), tcpostgres.WithPassword("isolated-manual-only"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	open := func(dsn string) *gorm.DB {
		db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	owner := open(dsn)
	require.NoError(t, productsourcing.InstallAcquisitionSchema(owner))
	require.NoError(t, collectionstore.InstallSchema(owner))
	require.NoError(t, researchstore.InstallSchema(owner))
	require.NoError(t, owner.Exec("CREATE ROLE product_research_runtime LOGIN PASSWORD 'isolated-manual-runtime'; REVOKE CREATE ON SCHEMA public FROM PUBLIC").Error)
	require.NoError(t, researchstore.GrantRuntime(owner))
	require.NoError(t, researchstore.InstallSupplierReviewSchema(owner))
	require.NoError(t, researchstore.InstallAssessmentSchema(owner))
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.User = url.UserPassword(researchstore.RuntimeRole, "isolated-manual-runtime")
	repo, err := researchstore.New(ctx, open(u.String()))
	require.NoError(t, err)
	scope := collection.Scope{OrganizationID: "200", ActorID: "fixture-actor", MemberID: "fixture-member"}
	project := uuid.NewString()
	role := authz.EnterpriseRoleKey(scope.OrganizationID, 3)
	modules := &fixtureRoleModules{key: role, modules: []string{"projects", "supply-mine", "acquisition"}}
	policy, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	policy.SetRolePolicyReader(modules)
	id := authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, HomeOrganizationID: "home", UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, Roles: []string{role}, TokenExpiresAt: time.Now().Add(time.Hour)}
	resolver := &fixtureLiveResolver{productReviewResolverStub: productReviewResolverStub{value: id}}
	auth := &projectSources{resolver: resolver, policy: policy}
	projects := researchProjects{auth: auth, service: &pc.Service{Store: &fixtureProjectStore{project: pc.Project{ID: project, Scope: pc.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, Fields: pc.Fields{Kind: "PRODUCT_RESEARCH"}}}, Authorize: auth.authorize}}
	ctx, err = (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(ctx, id), "Bearer synthetic-only")
	require.NoError(t, err)
	fixture, err := dataservicesapp.NewResearchFixture(ctx, owner, scope, project, projects.authorizeFixture, false)
	require.NoError(t, err)
	batch, err := fixture.Import(ctx, scope, project)
	require.NoError(t, err)
	entry := batch.Amazon[1]
	collectionsRepo, err := collectionstore.NewRepository(ctx, owner, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	access := &sheinResearchAccess{scope: scope, project: project}
	collections, err := collection.NewService(collectionsRepo, access, access)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(owner, 2<<20)
	require.NoError(t, err)
	sources := &researchSources{collections: collections.WithSnapshots(snapshots), fixture: fixture}
	svc := research.New(repo, projects, sources)
	selection := research.Selection{ItemID: entry.Item.ID, Revision: entry.Item.Revision, PublicationID: entry.Item.Source.PublicationID, Version: entry.Item.Source.Version}
	observation, err := sources.Observe(ctx, scope, project, selection)
	require.NoError(t, err)
	linked, err := svc.Execute(ctx, scope, project, uuid.NewString(), research.Command{Action: "link", Selections: []research.Selection{selection}})
	require.NoError(t, err)
	candidate, err := repo.Load(ctx, scope, project, linked.CandidateIDs[0])
	require.NoError(t, err)
	binding := dataservicesapp.ResearchManualOriginalBinding{Scope: scope, Project: project, CandidateID: candidate.ID, LinkID: candidate.SelectedLinkID, ItemID: selection.ItemID, ItemRevision: selection.Revision, PublicationID: selection.PublicationID, CatalogVersion: selection.Version, Checksum: entry.Checksum, EnvelopeHash: entry.Receipt.EnvelopeHash, SnapshotHash: entry.Receipt.SnapshotHash}
	// The independent manual profile coexists with enabled execution but is
	// mutually exclusive with the full fixture profile at composition time.
	options := currentApplicationOptions{researchManualOriginal: &binding, marketResearchConfigs: 1, marketResearchSupplierReview: true, productAcquisitionDB: owner, productCollections: 1, dataServices: &DataServicesDependencies{ExecutionEnabled: true}}
	require.NoError(t, options.validateResearchManualOriginal("https://localhost:35444"))
	options.researchFixture = &ResearchFixtureBinding{}
	require.Error(t, options.validateResearchManualOriginal("https://localhost:35444"))
	options.researchFixture = nil
	require.NoError(t, options.validateResearchManualOriginal("https://identity.example.com"))
	require.Error(t, options.validateResearchManualOriginal("https://identity.example.com:443"))

	require.NoError(t, prepstore.InstallSchema(owner))
	prepRepository, err := prepstore.NewRepository(ctx, owner)
	require.NoError(t, err)
	preps, err := preparation.NewService(prepRepository, collections, access)
	require.NoError(t, err)
	app := &listingapp.Application{Preparations: preps}
	require.NoError(t, options.restrictManualOriginalTransfers(app))
	sourceBatch, err := collections.ReadBatch(ctx, entry.Item.BatchID)
	require.NoError(t, err)
	for name, ids := range map[string][]string{"single manual item": {entry.Item.ID}, "whole original batch": nil} {
		t.Run(name, func(t *testing.T) {
			_, e := app.Preparations.Transfer(ctx, uuid.NewString(), preparation.TransferInput{BatchID: sourceBatch.ID, ExpectedRevision: sourceBatch.Revision, ItemIDs: ids})
			require.ErrorIs(t, e, preparation.ErrForbidden)
		})
	}
	var preparations, sourcesCount int64
	require.NoError(t, owner.Table("listing_preparations").Count(&preparations).Error)
	require.Zero(t, preparations)
	require.NoError(t, owner.Table("listing_preparation_sources").Count(&sourcesCount).Error)
	require.Zero(t, sourcesCount)
	normalTransfer, err := app.Preparations.Transfer(ctx, uuid.NewString(), preparation.TransferInput{BatchID: sourceBatch.ID, ExpectedRevision: sourceBatch.Revision, ItemIDs: []string{batch.Amazon[0].Item.ID}})
	require.NoError(t, err)
	require.EqualValues(t, 1, normalTransfer.Preparation.Count)
	require.Error(t, options.restrictManualOriginalTransfers(nil))
	require.NoError(t, (currentApplicationOptions{}).restrictManualOriginalTransfers(nil))
	sources.fixture = nil
	m := researchModule{service: svc, projects: projects}
	require.NoError(t, m.enableManualOriginal(ctx, owner, binding))
	require.Nil(t, m.fixture)
	svc.SupplierSources = sources
	svc.AssessmentExpiry = supplierEvidenceExpiry
	registry := modulecontract.NewRegistry()
	require.NoError(t, m.Register(registry))
	for _, route := range registry.Routes() {
		require.NotContains(t, route.Path, "acceptance-fixture")
	}
	got, err := sources.Observe(ctx, scope, project, selection)
	require.NoError(t, err)
	require.Equal(t, observation.Ref, got.Ref)
	other := batch.Amazon[0]
	_, err = sources.Observe(ctx, scope, project, research.Selection{ItemID: other.Item.ID, Revision: other.Item.Revision, PublicationID: other.Item.Source.PublicationID, Version: other.Item.Source.Version})
	require.Error(t, err)
	cmd := research.Command{Action: research.SaveAssessment, CandidateID: candidate.ID, ExpectedRevision: candidate.Revision, LinkID: candidate.SelectedLinkID, EvidenceDigest: observation.Ref.Digest(), Assessment: &research.AssessmentInput{Cost: research.CostInput{Rule: "fixed_percent", PurchaseCurrency: "USD"}}}
	preview, err := svc.PreviewAssessment(ctx, scope, project, cmd)
	require.NoError(t, err)
	require.Equal(t, "INSUFFICIENT_INPUT", preview.Result.Status)
	key := uuid.NewString()
	saved, err := svc.Execute(ctx, scope, project, key, cmd)
	require.NoError(t, err)
	require.NotNil(t, saved.AssessmentRef)
	read, err := svc.ReadAssessment(ctx, scope, project, candidate.ID, key)
	require.NoError(t, err)
	require.NotNil(t, read.Detail)
	require.Equal(t, *saved.AssessmentRef, read.Detail.Ref)
	replay, err := svc.Execute(ctx, scope, project, key, cmd)
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, saved.AssessmentRef, replay.AssessmentRef)
	lookup, err := svc.Lookup(ctx, scope, project, key)
	require.NoError(t, err)
	require.Equal(t, saved.AssessmentRef, lookup.AssessmentRef)
	review, err := svc.Execute(ctx, scope, project, uuid.NewString(), research.Command{Action: "review", CandidateID: candidate.ID, ExpectedRevision: saved.Revisions[candidate.ID], EvidenceDigest: cmd.EvidenceDigest})
	require.NoError(t, err)
	decision := research.Command{Action: "decide", CandidateID: candidate.ID, ExpectedRevision: review.Revisions[candidate.ID], EvidenceDigest: cmd.EvidenceDigest, State: "APPROVED_FOR_TEST", Reason: "合成验收，不转入", AssessmentRef: saved.AssessmentRef}
	_, err = svc.Execute(ctx, scope, project, uuid.NewString(), decision)
	require.ErrorIs(t, err, research.ErrUnsupported)
	decision.State = "REJECTED"
	decided, err := svc.Execute(ctx, scope, project, uuid.NewString(), decision)
	require.NoError(t, err)
	require.EqualValues(t, 5, decided.Revisions[candidate.ID])
	current, err := repo.Load(ctx, scope, project, candidate.ID)
	require.NoError(t, err)
	require.Equal(t, saved.AssessmentRef, current.History[0].AssessmentRef)
	// Revoke current Sourcing permission without changing the underlying data.
	modules.modules = []string{"projects", "supply-mine"}
	read, err = svc.ReadAssessment(ctx, scope, project, candidate.ID, key)
	require.NoError(t, err)
	require.Nil(t, read.Detail)
	page, err := svc.List(ctx, scope, project, "")
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Nil(t, page.Items[0].Observation)
	require.Empty(t, page.Items[0].Reason)
	for table, expected := range map[string]int64{"product_source_publications": 3, "product_snapshot_versions": 3, "product_collection_items": 3, "research_assessments": 1, "research_commands": 4} {
		var n int64
		require.NoError(t, owner.Table(table).Count(&n).Error)
		require.Equal(t, expected, n, table)
	}
	// An incomplete source binding never degrades to the old fixture mode.
	bad := binding
	bad.SnapshotHash = strings.Repeat("0", 64)
	reader, err := dataservicesapp.NewResearchManualOriginalReader(ctx, owner, bad, func(context.Context, collection.Scope, string, bool) error { return nil })
	require.NoError(t, err)
	_, err = reader.Read(ctx, scope, project, collection.SelectionInput{ItemID: selection.ItemID, ExpectedRevision: selection.Revision, OriginalPublicationID: selection.PublicationID, OriginalVersion: selection.Version})
	require.Error(t, err)
}

func TestResearchManualOriginalCompositionIdentityAdmission(t *testing.T) {
	base := func() currentApplicationOptions {
		return currentApplicationOptions{
			researchManualOriginal: &dataservicesapp.ResearchManualOriginalBinding{
				Scope:   collection.Scope{OrganizationID: "394513989062623234", ActorID: "394513839896395778", MemberID: "394513991663091714"},
				Project: "e83d6399-1e20-4fac-ab34-93b698203602", CandidateID: "6768ffeb-490f-5616-9905-bac1f0530d8e", LinkID: "5fa57a3f-f91a-51e0-93a2-e017c8aac2e9",
				ItemID: "32f9a7c2-4345-5c28-a72e-cb75f3525c9d", ItemRevision: 1, PublicationID: "ae0aeb8c-75c7-51c4-bfdc-b696ea62c62b", CatalogVersion: 1,
				Checksum: "sha256:898b11ebf7e631565d56d3f73fbf5ed1739397f64109623b338398a44f8afaf2", EnvelopeHash: "20276049f16dc63b5c1e5957f3a09e980046ea29ad9ee8f1545b5a8bfd1462e1", SnapshotHash: "01cf35754a0d5b17b79f21a79878ec3bfb18736b0ce4a88d8cf525342e0216f5",
			},
			marketResearchConfigs: 1, marketResearchSupplierReview: true, productAcquisitionDB: &gorm.DB{}, productCollections: 1, dataServices: &DataServicesDependencies{ExecutionEnabled: true},
		}
	}
	for _, issuer := range []string{"https://localhost:35444", "https://127.0.0.1:35444", "https://auth.example.com", "https://auth.192-168-6-246.sslip.io"} {
		t.Run("admit "+issuer, func(t *testing.T) {
			require.NoError(t, base().validateResearchManualOriginal(issuer))
		})
	}
	for _, issuer := range []string{"http://auth.example.com", "https://auth.example.com:443", "https://192.168.6.246", "https://auth.example.com/path", "https://user@auth.example.com", "https://auth.example.com?query=1", "https://auth.example.com#fragment", "https://Auth.example.com", "https://auth.example.com/"} {
		t.Run("reject "+issuer, func(t *testing.T) {
			require.Error(t, base().validateResearchManualOriginal(issuer))
		})
	}
	for name, change := range map[string]func(*currentApplicationOptions){
		"full fixture":            func(o *currentApplicationOptions) { o.researchFixture = &ResearchFixtureBinding{} },
		"wrong source":            func(o *currentApplicationOptions) { o.researchManualOriginal.ItemID = uuid.NewString() },
		"missing owner":           func(o *currentApplicationOptions) { o.productAcquisitionDB = nil },
		"missing data services":   func(o *currentApplicationOptions) { o.dataServices = nil },
		"duplicate collection":    func(o *currentApplicationOptions) { o.productCollections = 2 },
		"missing research review": func(o *currentApplicationOptions) { o.marketResearchSupplierReview = false },
	} {
		t.Run(name, func(t *testing.T) {
			for _, issuer := range []string{"https://localhost:35444", "https://auth.example.com"} {
				o := base()
				change(&o)
				require.Error(t, o.validateResearchManualOriginal(issuer))
			}
		})
	}
}
