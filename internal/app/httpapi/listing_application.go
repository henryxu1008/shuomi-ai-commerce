package httpapi

import (
	"context"
	"errors"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listingrecordstore"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	completionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/completiondraft"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	temurules "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/rules"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	storehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"net/http"
	"time"

	"gorm.io/gorm"
)

type ListingDependencies struct {
	uploadedOriginals    *collectionSourceMediaDependencies
	ShopifyChannelWindow storeapp.ShopifyChannelWindowReader
	// Injected before any execution/rules consumer captures Store access.
	localDraftPolicy       *record.LocalTrialPolicy
	AssetDB                *gorm.DB
	Starter                listingapp.OperationStarter
	NewWorker              listingapp.OperationWorkerFactory
	Worker                 *listingapp.OperationWorker
	shopifyGeneratedImages imageapp.GeneratedMaterialByteReader
	shopifyManualImages    func(context.Context, collection.Scope, asset.ApprovedAsset, int64) ([]byte, error)
	shopifyOwnedImages     listingapp.ShopifyOwnedSourceReader
	shopifyPreviewOnly     bool
	walmartReuseDrafts     bool
	shopifyMediaTrial      *listingapp.ShopifyMediaConfirmation
	shopifyMediaWindow     storecenter.ShopifyMediaTrialWindow
}

func (d ListingDependencies) shopifyMediaTrialEnabled() bool { return d.shopifyMediaTrial != nil }

func WithListing(d ListingDependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.listings++; o.listing = &d }
}

func WithShopifyDraftPreview(assets *gorm.DB, images imageapp.GeneratedMaterialByteReader) CurrentApplicationOption {
	return WithListing(ListingDependencies{AssetDB: assets, shopifyGeneratedImages: images, shopifyPreviewOnly: true})
}

func WithShopifyMediaTrial(assets *gorm.DB, owned listingapp.ShopifyOwnedSourceReader, confirmation *listingapp.ShopifyMediaConfirmation, window storecenter.ShopifyMediaTrialWindow, policies authz.RolePolicyReader) CurrentApplicationOption {
	return func(o *currentApplicationOptions) {
		o.listings++
		o.listing = &ListingDependencies{AssetDB: assets, shopifyPreviewOnly: true, shopifyMediaTrial: confirmation, shopifyOwnedImages: owned, shopifyMediaWindow: window}
		o.shopifyMediaTrial = true
		o.shopifyMediaRolePolicies = policies
	}
}

type listingModule struct {
	// Set only by the completed normal full Supply composition. The report
	// reader must not infer provenance from a read-guard callback.
	formalTargetReports    bool
	executionAuthorization listingapp.OrganizationExecutionAuthorizer
	app                    *listingapp.Application
	worker                 listingapp.OperationWorker
	routes                 []httproute.Descriptor
}

func (s listingModule) Name() string                  { return "supply-chain" }
func (s listingModule) Enabled(c *config.Config) bool { return c != nil && c.Workbench.Enabled }
func (s listingModule) Register(r *modulecontract.Registry) error {
	r.AddRoutes(s.routes...)
	return nil
}

func buildListingModule(ctx context.Context, productDB, storeDB *gorm.DB, d ListingDependencies, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, apps *storeapp.OfficialApplicationRegistry, cfg *config.Config, productAgent *productAgentApplication, capabilities storecenter.RuntimeCapabilities, productCapabilities acquisitionstore.RuntimeCapabilities) (listingModule, error) {
	var empty listingModule
	resolver, ok := deps.organizationResolver.(*workbenchcontext.Resolver)
	if !ok || resolver == nil || permissions == nil || d.AssetDB == nil || apps == nil || productDB == nil || storeDB == nil || cfg == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "" {
		return empty, preparation.ErrUnavailable
	}
	if d.walmartReuseDrafts && (d.shopifyPreviewOnly || d.shopifyMediaTrialEnabled() || d.localDraftPolicy != nil || !apps.ShopifyConfigured() || !apps.WalmartConfigured()) {
		return empty, preparation.ErrUnavailable
	}
	if d.shopifyPreviewOnly {
		if !apps.ShopifyConfigured() {
			return empty, preparation.ErrUnavailable
		}
		if d.shopifyMediaTrialEnabled() {
			if d.shopifyOwnedImages == nil || d.shopifyGeneratedImages != nil {
				return empty, preparation.ErrUnavailable
			}
		} else if capabilities.ShopifyLifecycle || capabilities.ShopifyStartedInstallation || d.shopifyGeneratedImages == nil {
			return empty, preparation.ErrUnavailable
		}
	} else if d.Starter == nil || d.NewWorker == nil || d.Worker == nil {
		return empty, preparation.ErrUnavailable
	}
	if err := assetstore.VerifySourceRuntimePermissions(ctx, d.AssetDB); err != nil {
		return empty, err
	}
	if err := storecenter.VerifyCurrentSchemaForCapabilities(ctx, storeDB, capabilities); err != nil {
		return empty, err
	}
	if err := storecenter.VerifyRuntimePermissionsForCapabilities(ctx, storeDB, capabilities); err != nil {
		return empty, err
	}
	core, err := buildNativeDraftBase(ctx, productDB, deps, permissions, nil, productCapabilities)
	if err != nil {
		return empty, err
	}
	collections, auth := core.collections, core.app.Authorization
	preparations, sources, effective, records := core.app.Preparations, core.app.Sources, core.app.Products, core.app.Records
	executionAuth := listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(cfg.ListingKit.Zitadel.AuthorizationAPIURL, &http.Client{Timeout: 5 * time.Second}), ServiceToken: func(context.Context) (string, error) { return cfg.ListingKit.Zitadel.TenantDirectoryToken, nil }, ProjectID: cfg.ListingKit.Zitadel.ProjectID, Permissions: permissions, OrganizationStatus: resolver.BusinessStatusChecker()}
	sources, err = sources.WithExecution(executionAuth, collection.ExecutionOwnerAuthority{Authorization: executionAuth})
	if err != nil {
		return empty, err
	}
	operationsRepo, err := prepstore.NewOperationRepository(ctx, productDB)
	if err != nil {
		return empty, err
	}
	operations, err := preparation.NewOperationService(preparations, collections, operationsRepo)
	if err != nil {
		return empty, err
	}
	storeRepo, err := storecenter.NewMemberScopedStoreRepository(storeDB, currentStoreMemberAuthorizer{authorizer: permissions})
	if err != nil {
		return empty, err
	}
	storeRepo = storeRepo.WithShopifyLifecycle(capabilities.ShopifyLifecycle)
	var executionStores storecenter.ProductExecutionReader = storeRepo
	if d.shopifyPreviewOnly {
		if !d.shopifyMediaTrialEnabled() {
			executionStores = storeRepo.ShopifyPreviewReader()
		}
	} else if d.localDraftPolicy != nil {
		executionStores = formalDraftStores{storeRepo, d.localDraftPolicy.Scope.OrganizationID, d.localDraftPolicy.Binding.StoreID}
	}
	operations, err = operations.WithExecution(listingapp.OperationExecutionAuthorization{OrganizationExecutionAuthorizer: executionAuth, Stores: executionStores})
	if err != nil {
		return empty, err
	}
	access, err := storeapp.NewOfficialProductAccess(executionStores, executionAuth, apps)
	if err != nil {
		return empty, err
	}
	rules := listingapp.RuleReader{Stores: listingapp.OfficialRuleStore{Access: access}}
	temuCatalog, err := temurules.NewOfficialCatalog()
	if err != nil {
		return empty, err
	}
	temuRules := listingapp.TemuRuleReader{Stores: listingapp.OfficialTemuRuleStore{Access: access}, Catalog: temuCatalog}
	tiktokRules := listingapp.TikTokRuleReader{Stores: listingapp.OfficialTikTokRuleStore{Access: access}}
	walmartStores := listingapp.OfficialWalmartRuleStore{Access: access}
	walmartRules := listingapp.WalmartRuleReader{Stores: walmartStores}
	selections := listingapp.SourceImageReader{Sources: sources, Products: effective, Authorization: auth}
	assets, approvals, err := composeSourceApprovals(d.AssetDB, selections)
	if err != nil {
		return empty, err
	}
	imageProbe := listingapp.NewPublicImageProbe()
	var completionVersions record.TargetCompletionVersionReader
	if productCapabilities.CompletionDrafts {
		versions, e := completionstore.NewRepository(ctx, productDB)
		if e != nil {
			return empty, e
		}
		completionVersions = versions
	}
	targets, err := record.NewTargetService(record.TargetDependencies{Sources: sources, Products: effective, Assets: assets, Rules: rules, TemuRules: temuRules, TemuImages: imageProbe, TikTokRules: tiktokRules, TikTokImages: imageProbe, WalmartRules: walmartRules, WalmartImages: imageProbe, ShopifyStores: listingapp.OfficialShopifyExecutionStore{Access: access}, CompletionVersions: completionVersions, Records: records, Images: imageProbe, Authorizer: auth, ExecutionSources: sources, ExecutionAuthorization: executionAuth})
	if err != nil {
		return empty, err
	}
	official, err := officialstore.NewOfficialRepository(ctx, productDB)
	if err != nil {
		return empty, err
	}
	if apps.ShopifyConfigured() {
		if err := recordstore.VerifyShopifySchema(ctx, productDB); err != nil {
			return empty, err
		}
		if err := submissionstore.VerifyShopifySchema(ctx, productDB); err != nil {
			return empty, err
		}
	}
	effects, err := submissionstore.NewOfficialEffectsRepository(ctx, productDB)
	if err != nil {
		return empty, err
	}
	kernel, err := submission.NewExecutionKernel(effects)
	if err != nil {
		return empty, err
	}
	stageProjection := core.app.StageProjection
	app := &listingapp.Application{Preparations: preparations, Sources: sources, Operations: operations, Execution: listingapp.OperationApplication{Service: operations, Repository: operationsRepo, Starter: d.Starter}, Targets: targets, Records: records, Products: effective, Rules: rules, TemuRules: temuRules, TikTokRules: tiktokRules, TikTokCatalog: tiktokRules, TikTokStatusStores: listingapp.OfficialTikTokRuleStore{Access: access}, WalmartRules: walmartRules, WalmartCatalog: walmartRules, WalmartStatusStores: walmartStores, WalmartResults: official, Assets: assets, Approvals: approvals, Authorization: auth, PublicationReceipts: official, PublicationStores: listingapp.OfficialRuleStore{Access: access}, TargetMerchants: listingapp.OfficialTargetMerchantStore{Access: access}}
	var uploaded asset.UploadedOriginalReader
	if d.uploadedOriginals != nil {
		app.MatchesUploadedOriginal = d.uploadedOriginals.matchesPublishedReference
		uploaded = d.uploadedOriginals.readUploadedOriginal
	}
	// Both ordinary and private originals must still be current when the asset is adopted.
	approvals.WithUploadedOriginals(uploaded, selections.RequireCurrentUploadedOriginal)
	if apps.ShopifyConfigured() && (d.shopifyGeneratedImages != nil || d.shopifyMediaTrialEnabled()) {
		inventoryRepo, e := assetstore.NewRepository(d.AssetDB)
		if e != nil {
			return empty, e
		}
		inventory, ok := inventoryRepo.(asset.ImageSetInventoryReader)
		if !ok {
			return empty, preparation.ErrUnavailable
		}
		mediaAccess := access
		if d.shopifyMediaTrialEnabled() {
			mediaAccess, e = storeapp.NewOfficialProductAccess(storeRepo.ShopifyMediaTrialReader(d.shopifyMediaWindow), executionAuth, apps)
			if e != nil {
				return empty, e
			}
		}
		app.ShopifyMedia = &listingapp.ShopifyMediaPreviewService{Store: mediaAccess, Inventory: inventory, ReadImage: d.shopifyGeneratedImages, ReadSourceImage: d.shopifyOwnedImages}
	}
	if d.shopifyMediaTrial != nil {
		app.ShopifyMediaConfirm = d.shopifyMediaTrial
	}
	app.ValidateDraftRead = formalDraftRead
	app.StageProjection = stageProjection
	binder := productReviewCapabilityBinder{now: time.Now}
	if d.shopifyPreviewOnly {
		return listingModule{app: app, routes: listinghttp.ListingRoutes(app, binder.Bind), executionAuthorization: executionAuth}, nil
	}
	var currentShopifyContent func(context.Context, collection.Scope, record.TargetRecord, preparation.AuthorizedSource) error
	// The merchant confirmed this version for the draft itself. Revalidate it
	// before sending even when sales-channel publication is disabled.
	shopifyProducts, hasShopifyProducts := effective.(listingapp.EffectiveProductReader)
	if apps.ShopifyConfigured() {
		if !hasShopifyProducts {
			return empty, preparation.ErrUnavailable
		}
		app.ReadShopifyDraftContent = shopifyProducts.AdoptedContent
		currentShopifyContent = shopifyProducts.RequireCurrentShopifyContent
	}
	uploader, err := listingapp.NewUploadService(listingapp.UploadDependencies{ShopifyInventoryReady: func(ctx context.Context) error { return officialstore.VerifyShopifyChannelSchema(ctx, productDB) }, ShopifyCurrentContent: currentShopifyContent, ShopifyGeneratedImages: d.shopifyGeneratedImages, ShopifyManualImages: d.shopifyManualImages, Sources: sources, Products: effective, Assets: assets, Rules: rules, TemuRules: temuRules, TemuImages: imageProbe, TikTokRules: tiktokRules, TikTokImages: imageProbe, WalmartRules: walmartRules, WalmartImages: imageProbe, ShopifyStores: listingapp.OfficialShopifyExecutionStore{Access: access}, TikTokStores: listingapp.OfficialTikTokExecutionStore{Access: access}, WalmartStores: listingapp.OfficialWalmartExecutionStore{Access: access}, WalmartReadStores: walmartStores, Records: records, Authorization: executionAuth, Stores: listingapp.OfficialExecutionStore{Access: access}, TemuStores: listingapp.OfficialTemuExecutionStore{Access: access}, Images: imageProbe, Kernel: kernel, Intents: official, Receipts: official, ReviewGate: stageProjection.RequireUploadReady})
	if err != nil {
		return empty, err
	}
	if d.ShopifyChannelWindow != nil {
		if !apps.ShopifyConfigured() {
			return empty, errors.New("Shopify channel trial requires a configured development application")
		}
		if err := officialstore.VerifyShopifyChannelSchema(ctx, productDB); err != nil {
			return empty, err
		}
		app.ShopifyChannel, err = listingapp.NewShopifyChannelPublicationService(uploader, storeapp.ShopifyChannelAccess{Access: access, Window: d.ShopifyChannelWindow}, official)
		if err != nil {
			return empty, err
		}
	}
	app.ShopifyStatus = &listingapp.ShopifyStatusService{Store: access, Attempts: effects, Kernel: kernel, Intents: official, Resolutions: official, Records: records, Assets: assets}
	app.WalmartFeedSource = official
	app.WalmartFeedMerchant = func(ctx context.Context, scope collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
		return access.ReadSavedWalmartFeedBinding(ctx, storecenter.ProductExecutionSubject{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, Purpose: storecenter.ProductPurposeRules,
		}, id)
	}
	app.TemuCreateSource = official
	app.TemuCreateMerchant = func(ctx context.Context, scope collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
		return access.ReadSavedTemuCreationBinding(ctx, storecenter.ProductExecutionSubject{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, Purpose: storecenter.ProductPurposeRules,
		}, id)
	}
	app.SheinPublishSource = official
	app.SheinPublishMerchant = func(ctx context.Context, scope collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
		handle, err := access.Authorize(ctx, storecenter.ProductExecutionSubject{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, Purpose: storecenter.ProductPurposeRules,
		}, id, nil)
		if err != nil {
			return storecenter.ProductMerchantBinding{}, err
		}
		return handle.Binding(), nil
	}
	app.TikTokPublishSource = official
	app.TikTokPublishMerchant = func(ctx context.Context, scope collection.Scope, id string) (submission.TikTokGlobalPublishReadScope, error) {
		shop, err := access.ReadSavedTikTokShopIdentity(ctx, storecenter.ProductExecutionSubject{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, Purpose: storecenter.ProductPurposeRules,
		}, id)
		return submission.TikTokGlobalPublishReadScope{
			StoreID: id, ApplicationID: shop.ApplicationID, MerchantIdentityHash: shop.MerchantIdentityHash, ShopID: shop.ShopID,
		}, err
	}
	var optimizer listingapp.OperationOptimizer
	app.CockpitStoreAccess = func(ctx context.Context, scope collection.Scope, ids []string) error {
		fresh, err := freshWorkbenchIdentity(ctx, resolver, permissions, []string{scope.OrganizationID}, authz.PermissionWorkbenchStoreRead)
		if errors.Is(err, review.ErrForbidden) {
			return record.ErrForbidden
		}
		if err != nil {
			return record.ErrUnavailable
		}
		if fresh.UserID != scope.ActorID || fresh.TenantID != scope.OrganizationID || fresh.EffectiveMemberID != scope.MemberID {
			return record.ErrForbidden
		}
		allowed, err := authz.AuthorizeOrganization(ctx, permissions, scope.ActorID, scope.OrganizationID, fresh.Roles, collection.PermissionRead)
		if err != nil {
			return record.ErrUnavailable
		}
		if !allowed {
			return record.ErrForbidden
		}
		ctx = authidentity.WithAuthenticatedIdentity(ctx, fresh)
		for _, id := range ids {
			store, err := storeRepo.Get(ctx, scope.OrganizationID, id)
			if errors.Is(err, storecenter.ErrNotFound) {
				return record.ErrForbidden
			}
			if err != nil || store == nil || store.ID() != id {
				return record.ErrUnavailable
			}
		}
		return nil
	}
	app.CockpitSubmissionStores = func(ctx context.Context, scope collection.Scope, ids []string) ([]listingapp.CockpitSubmissionStore, error) {
		// Store metadata is local and organization scoped; access is checked by the
		// aggregate before and after this read, in addition to every native projection.
		result := make([]listingapp.CockpitSubmissionStore, 0, len(ids))
		for _, id := range ids {
			store, err := storeRepo.Get(ctx, scope.OrganizationID, id)
			if err != nil || store == nil || store.ID() != id {
				return nil, record.ErrUnavailable
			}
			result = append(result, listingapp.CockpitSubmissionStore{ID: id, Platform: string(store.Platform()), Region: store.Region()})
		}
		return result, nil
	}
	app.Uploader = uploader
	if currentShopifyContent != nil && d.localDraftPolicy == nil && !d.shopifyMediaTrialEnabled() {
		reuse := &listingapp.ShopifyReuseService{Authorization: auth, Items: collections, Index: official, Upload: uploader, Products: shopifyProducts}
		app.ShopifyReuse = reuse
		if d.walmartReuseDrafts {
			drafts, err := copydraftstore.NewCopyDraftRepository(ctx, productDB)
			if err != nil {
				return empty, err
			}
			history, ok := records.(listingapp.WalmartRuleHistoryReader)
			if !ok {
				return empty, preparation.ErrUnavailable
			}
			saved := &listingapp.WalmartSavedDrafts{Reuse: reuse, Stores: walmartStores, Drafts: drafts}
			review := &listingapp.WalmartCopyReview{Drafts: saved, Rules: listingapp.RetainedWalmartRules{Store: walmartStores, Records: history}, Assets: assets}
			saved.Review = review
			app.WalmartDrafts, app.WalmartCopyReview = saved, review
		}
	}
	app.SheinPublication, err = listingapp.NewSheinPublicationService(listingapp.SheinPublicationDependencies{Sources: sources, Records: records, Authorization: auth, ExecutionAuthorization: executionAuth, Receipts: official, Intents: official, Kernel: kernel, Attempts: effects, Stores: listingapp.OfficialSheinPublicationStore{Access: access}})
	if err != nil {
		return empty, err
	}
	if productAgent != nil {
		bridge, e := connectListingProductAgent(ctx, productAgent.config.ReviewDB, app, productAgent, executionAuth)
		if e != nil {
			return empty, e
		}
		if bridge != nil {
			optimizer = bridge
			app.AuthorizeOptimization = bridge.authorizeRequest
			app.OptimizationOptions = bridge.options
		}
	}
	plansRepo, err := prepstore.NewUploadPlanRepository(ctx, productDB)
	if err != nil {
		return empty, err
	}
	app.UploadPlans, err = preparation.NewUploadPlanService(auth, plansRepo, listingapp.UploadPlanInputs{Application: app, Operations: plansRepo, ShopifyStore: listingapp.OfficialShopifyExecutionStore{Access: access}, WalmartAttempts: effects})
	if err != nil {
		return empty, err
	}
	currentWorker, err := d.NewWorker(&listingapp.OperationActivities{Operations: operations, Repository: operationsRepo, Sources: sources, Products: effective, TargetMerchants: listingapp.OfficialTargetMerchantStore{Access: access}, Targets: records, Creator: targets, Uploader: uploader, Optimizer: optimizer})
	if err != nil {
		return empty, err
	}
	routes := listinghttp.ListingRoutes(app, binder.Bind)
	googleStore, err := storecenter.NewMemberScopedStoreRepository(storeDB, googleListingStoreAccess{
		live:   &productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now},
		member: currentStoreMemberAuthorizer{authorizer: permissions},
	})
	if err != nil {
		return empty, err
	}
	google, err := apps.GoogleConnections(googleStore)
	if err != nil {
		return empty, err
	}
	if google != nil {
		plans, err := submissionstore.NewGooglePlanStore(ctx, productDB)
		if err != nil {
			return empty, err
		}
		publication := &listingapp.GooglePublication{Authorization: auth, Sources: sources, Assets: assets, Stores: google, Plans: plans, Kernel: kernel}
		routes = append(routes, listinghttp.GoogleRoutes(publication, binder.Bind)...)
	}
	return listingModule{app: app, worker: currentWorker, routes: routes, executionAuthorization: executionAuth, formalTargetReports: true}, nil
}

func shopifyDraftPreviewRoutes(routes []httproute.Descriptor) []httproute.Descriptor {
	const base = listinghttp.ListingBasePath
	var reads []httproute.Descriptor
	for _, route := range routes {
		switch route.Method {
		case http.MethodGet:
			switch route.Path {
			case "/api/v1/workbench/context", "/api/v1/workbench/stores",
				base, base + "/:preparation_id", base + "/:preparation_id/sources",
				base + "/sources/:source_id", base + "/:preparation_id/stages",
				base + "/:preparation_id/operations", base + "/sources/:source_id/targets/:store_id",
				base + "/sources/:source_id/publications/:store_id":
				reads = append(reads, route)
			}
		case http.MethodPost:
			if route.Path == base+"/shopify-draft-media-preview" {
				reads = append(reads, route)
			}
		}
	}
	return reads
}

// shopifyMediaTrialRoutes is the fixed-fixture boundary for the isolated
// development-store media trial. It deliberately does not inherit normal
// Listing, Store lifecycle, or recovery routes.
func shopifyMediaTrialRoutes(routes []httproute.Descriptor) []httproute.Descriptor {
	const base = listinghttp.ListingBasePath
	allowed := map[string]bool{
		http.MethodGet + " /api/v1/workbench/context":                 true,
		http.MethodGet + " /api/v1/workbench/stores/:store_id":        true,
		http.MethodPost + " " + base + "/shopify-draft-media-preview": true,
		http.MethodPost + " " + base + "/shopify-draft-media-confirm": true,
		http.MethodPost + " " + storehttp.ShopifyUninstalledPath:      true,
		http.MethodPost + " " + storehttp.ShopifyShopRedactPath:       true,
	}
	result := make([]httproute.Descriptor, 0, len(allowed))
	for _, route := range routes {
		if allowed[route.Method+" "+route.Path] {
			result = append(result, route)
		}
	}
	return result
}

// Google credential operations must recheck Store read access against current
// Organization roles, including on the detached save following OAuth.
type googleListingStoreAccess struct {
	live   *productReviewLiveOrganizationAccess
	member currentStoreMemberAuthorizer
}

func (a googleListingStoreAccess) AuthorizeStoreMember(ctx context.Context, org string) (storecenter.StoreMemberAccess, error) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok {
		return storecenter.StoreMemberAccess{}, storecenter.ErrNotFound
	}
	roles, err := a.live.ResolveLiveRoles(ctx, org, identity.UserID)
	if err != nil {
		return storecenter.StoreMemberAccess{}, storecenter.ErrNotFound
	}
	identity.Roles = roles
	return a.member.AuthorizeStoreMember(authidentity.WithAuthenticatedIdentity(ctx, identity), org)
}

func validateListingDescriptor(route httproute.Descriptor, options listinghttp.ListingRouteOptions) error {
	for _, expected := range append(append(listinghttp.ListingRouteContracts(options), listinghttp.SourceMaterialRoutes(nil, nil)...), listinghttp.GoogleRoutes(nil, nil)...) {
		if route.Method == expected.Method && route.Path == expected.Path {
			if route.Module != expected.Module || route.Permission != expected.Permission || route.AuthPolicy != expected.AuthPolicy || route.OrganizationAccessPolicy != expected.OrganizationAccessPolicy || route.OrganizationTargetResolver != nil || route.RequestTimeout != expected.RequestTimeout || route.RejectUnreadRequestBody != expected.RejectUnreadRequestBody || route.Handler == nil {
				return errors.New("supply route loses live private source boundary")
			}
			return nil
		}
	}
	return errors.New("supply route not admitted")
}
