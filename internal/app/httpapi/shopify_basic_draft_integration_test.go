package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Use the application composition root without enabling Chat or granting the
// acquisition role access to the separate Shopify channel publication trial.
func TestShopifyBasicDraftWithoutChannel(t *testing.T) {
	for _, scenario := range []string{"draft", "reinstalled", "revised"} {
		t.Run(scenario, func(t *testing.T) { testShopifyBasicDraft(t, scenario) })
	}
}

func testShopifyBasicDraft(t *testing.T, scenario string) {
	t.Helper()
	ctx := t.Context()
	f := newAcquisitionHTTPFixture(t)
	for _, install := range []func(*gorm.DB) error{
		collectionstore.InstallSchema, reviewstore.InstallSchema, prepstore.InstallSchema,
		recordstore.InstallSchema, prepstore.InstallOperationSchema, prepstore.InstallUploadPlanSchema,
		submissionstore.InstallSchema, officialstore.InstallOfficialSchema, resourceadapter.AutoMigrate,
	} {
		require.NoError(t, install(f.owner))
	}
	require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, f.owner, acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true}))
	installFirstShopifyDraftSchema(t, ctx, f.owner)
	stores := openBasicDraftStore(t, f.owner)
	scope := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	merchant := newFirstShopifyDraftFixture(t, ctx, stores, scope, false)
	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	deps.organizationResolver = workbenchcontext.NewResolver(f.grants, "project", "v1", nil)
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	cfg := currentApplicationTestConfig()
	cfg.ListingKit.Zitadel.AuthorizationAPIURL = merchant.iamURL
	cfg.ListingKit.Zitadel.TenantDirectoryToken = "isolated-shopify-iam"
	var worker listingapp.OperationWorker
	var activities *listingapp.OperationActivities
	productCapabilities := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true}
	// The role check and the official repository each verify the two
	// relations. Installing the read projection must not construct a third.
	officialChecks := 0
	require.NoError(t, f.db.Callback().Raw().Before("gorm:raw").Register("test:count_intent_probes", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "FROM listing_submission_official_intents LIMIT 0") {
			officialChecks++
		}
	}))
	mod, err := buildListingModule(ctx, f.db, stores, ListingDependencies{
		AssetDB: sourceMaterialAssetFixture(t, f), Starter: &titleListingOperationStarter{}, Worker: &worker,
		NewWorker: func(a *listingapp.OperationActivities) (listingapp.OperationWorker, error) {
			activities = a
			return basicDraftWorker{}, nil
		},
	}, deps, permissions, merchant.apps, cfg, nil, storecenter.RuntimeCapabilities{Shopify: true, ShopifyStartedInstallation: true, ShopifyLifecycle: true}, productCapabilities)
	require.NoError(t, err)
	require.Equal(t, 2, officialChecks)
	require.NotNil(t, activities)
	require.Nil(t, mod.app.ShopifyChannel)
	for _, route := range mod.routes {
		require.False(t, strings.HasPrefix(route.Path, listinghttp.ListingBasePath+"/shopify-channel/"), route.Path)
	}
	items, err := buildProductCollectionModule(ctx, f.db, deps, permissions, productCapabilities)
	require.NoError(t, err)
	server := httptest.NewServer(buildCurrentApplicationHTTPServer(append(mod.routes, items.(productCollectionModule).routes...), deps).Handler)
	t.Cleanup(server.Close)
	listing := &titleToShopifyFixture{ctx: ctx, ownerDB: f.owner, worker: *activities, shop: &titleListingStore{binding: merchant.binding, firstDraft: merchant}}
	require.NoError(t, f.owner.Exec(`INSERT INTO saas_organization_resource_buckets
        (organization_id,resource_type,quantity_unit,available,allocated,reserved,consumed,created_at,updated_at)
        VALUES (?,'ai_point','ai-micropoint-v1',3,0,0,0,now(),now())`, scope.OrganizationID).Error)
	before := listing.firstDraftUsageBeforeListing(t)
	const title, sku, price = "Isolated merchant kettle", "BASIC-KETTLE", "27.50"
	plan, rules := listing.prepareOriginalShopifyProduct(t, server, title, sku, price)
	if scenario != "draft" {
		_, _, command := listing.confirmShopifyPlan(t, server, plan)
		var revisionStatus int
		var revisionErr error
		var reason string
		switch scenario {
		case "reinstalled":
			merchant.provider.installation = "gid://shopify/AppInstallation/300"
			reason = submission.NoSendAccessRecheckFailed
		case "revised":
			// An independent request corrects the product while Shopify is being
			// queried for the last time before the draft write permit.
			reason = submission.NoSendFactsChanged
			call := merchant.request(t, server)
			var sources collection.Page[preparation.SourceItem]
			require.NoError(t, json.Unmarshal(call(http.MethodGet, listinghttp.ListingBasePath+"/"+plan.PreparationID+"/sources", "", nil, http.StatusOK), &sources))
			require.Len(t, sources.Items, 1)
			source := sources.Items[0]
			change, err := json.Marshal(collection.Mutation{
				Action: "revise_product", ItemID: source.CollectionItemID, ExpectedRevision: source.CollectionRevision,
				ExpectedSourceVersion: source.Source.Version, ExpectedPublicationID: source.Source.PublicationID,
				Product: &collection.OwnProduct{Title: "Corrected kettle", Images: []string{}, Variants: []collection.OwnVariant{
					{SourceID: sku, Title: title, SKU: sku, Currency: "CNY", Price: 18},
				}},
			})
			require.NoError(t, err)
			merchant.provider.onDefinitionCheck = func() {
				revisionStatus, _, revisionErr = acquisitionHTTPRequest(server, http.MethodPost, collectionhttp.BasePath+"/commands", scope.ActorID, scope.OrganizationID, uuid.NewString(), string(change))
			}
		}
		item, err := activities.Process(ctx, command, plan.SourceIDs[0])
		if scenario == "revised" {
			require.NoError(t, revisionErr)
			require.Equal(t, http.StatusOK, revisionStatus)
		}
		require.NoError(t, err)
		require.Equal(t, preparation.ItemFailed, item.Status)
		effects, err := submissionstore.NewOfficialEffectsRepository(t.Context(), f.db)
		require.NoError(t, err)
		key := preparation.ItemCommandID(command.OperationID, plan.SourceIDs[0], preparation.OperationUpload)
		attempt, err := effects.ReadIntent(ctx, submission.ExecutionScope{OrganizationID: scope.OrganizationID}, key)
		require.NoError(t, err)
		require.Equal(t, submission.ExecutionNotSent, attempt.Status)
		require.Equal(t, item.ResultReference, attempt.AttemptID)
		require.NotNil(t, attempt.Evidence)
		require.Equal(t, reason, attempt.Evidence.Reason)
		replayed, err := activities.Process(ctx, command, plan.SourceIDs[0])
		require.NoError(t, err)
		require.Equal(t, item.ResultReference, replayed.ResultReference)
		writes, _, _ := merchant.provider.outcome()
		require.Zero(t, writes, "the original confirmation cannot authorize a changed installation or product")
		require.Equal(t, before, firstDraftUsage(t, f.owner, scope.OrganizationID))
		require.Equal(t, merchant.service, readFirstDraftService(t, f.owner, scope.OrganizationID, plan.StoreID))
		return
	}
	result := listing.checkFirstShopifyDraft(t, server, plan, rules, title, []string{sku}, []string{price}, before)
	merchant.request(t, server)(http.MethodPost, listinghttp.ListingBasePath+"/shopify-channel/preview", "", nil, http.StatusNotFound)
	listing.checkDraftAfterServiceChangeAndRevocation(t, server, rules, result, before)
}

type basicDraftWorker struct{}

func (basicDraftWorker) Start() error { return nil }
func (basicDraftWorker) Stop()        {}

func openBasicDraftStore(t *testing.T, owner *gorm.DB) *gorm.DB {
	t.Helper()
	var name string
	require.NoError(t, owner.Raw("SELECT current_database()").Scan(&name).Error)
	require.True(t, strings.HasPrefix(name, "issue398_http_"))
	require.NoError(t, owner.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='store_center_runtime') THEN
        CREATE ROLE store_center_runtime NOLOGIN; END IF; END $$`).Error)
	require.NoError(t, owner.Exec("GRANT CONNECT ON DATABASE "+name+" TO store_center_runtime").Error)
	require.NoError(t, owner.Exec(`GRANT USAGE ON SCHEMA public TO store_center_runtime;
        GRANT SELECT,INSERT,UPDATE ON workbench_stores,workbench_store_member_grants,workbench_store_service_operations,
            workbench_store_connections,workbench_store_connection_attempts,workbench_store_groups,workbench_store_profiles,
            workbench_store_shopify_shops,workbench_store_shopify_authorizations,workbench_store_shopify_pairings,
            workbench_store_shopify_lifecycle_events TO store_center_runtime;
        GRANT SELECT,INSERT ON workbench_store_audit_logs,workbench_store_member_grant_operations,workbench_store_merchant_bindings,workbench_store_metadata_operations TO store_center_runtime;
        GRANT SELECT,INSERT,UPDATE,DELETE ON workbench_store_shopify_installs TO store_center_runtime`).Error)
	db, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+name+" options='-c role=store_center_runtime'"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	return db
}
