package httpapi

import (
	"context"
	"errors"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	fulfillmentapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/fulfillment"
	fulfillmentmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/app/httpapi/fulfillment"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	podhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/scheduledreport"
	imageworker "github.com/henryxu1008/shuomi-ai-commerce/internal/app/worker/imageagent"
	billinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/commercial/billing/httpapi"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/appenv"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	marketdomain "github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	markethttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/shopdiagnosis"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	customhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentcustomization/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	ph "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	dataservicesapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/dataservices"
	registration "github.com/henryxu1008/shuomi-ai-commerce/internal/app/referralregistration"
	appruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	observationapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations"
	observationhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations/httpapi"
	zitadelruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	kernelhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/browserkernel/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	datahttp "github.com/henryxu1008/shuomi-ai-commerce/internal/dataservice/httpapi"
	ehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/ecoservices/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	commercialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/commercialbilling"
	moneystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/money"
	referralstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/referral"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	sourceaccountstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/sourceaccountregistry"
	capacitystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillauth"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/zitadelregistration"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	knowledgehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/httpapi"
	officialhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/httpapi/official"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	notificationhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/notificationcenter/httpapi"
	cockpithttp "github.com/henryxu1008/shuomi-ai-commerce/internal/operationscockpit/httpapi"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	rh "github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	skillhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/skill/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	storehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/httpapi"
	o "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	verificationhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/subjectverification/httpapi"
	tm "github.com/henryxu1008/shuomi-ai-commerce/internal/toolmarket"
	tmhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/toolmarket/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

type currentApplicationRoute struct {
	Method string
	Path   string
}

var currentWorkbenchApplicationRoutes = []currentApplicationRoute{
	{Method: http.MethodGet, Path: "/api/v1/workbench/context"},
	{Method: http.MethodPut, Path: "/api/v1/workbench/context/effective-organization"},
	{Method: http.MethodGet, Path: "/api/v1/account/profile"},
	{Method: http.MethodGet, Path: "/api/v1/account/organization"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/overview"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/source-accounts"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/source-accounts"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/source-accounts/:source_account_id"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/source-accounts/:source_account_id/disable"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/source-accounts/:source_account_id/enable"},
}

var currentAccountProfileApplicationRoutes = []currentApplicationRoute{
	{Method: http.MethodGet, Path: "/api/v1/account/preferences"},
	{Method: http.MethodGet, Path: accountRegionCatalogPath},
	{Method: http.MethodPut, Path: "/api/v1/account/preferences"},
	{Method: http.MethodGet, Path: "/api/v1/account/identity/facts"},
	{Method: http.MethodGet, Path: accountBusinessProfilePath},
	{Method: http.MethodPut, Path: accountBusinessProfilePath},
	{Method: http.MethodGet, Path: accountIdentityProfilePath},
	{Method: http.MethodPut, Path: accountIdentityProfilePath},
	{Method: http.MethodPut, Path: accountIdentityEmailPath},
	{Method: http.MethodPost, Path: accountIdentityEmailResendPath},
	{Method: http.MethodPost, Path: accountIdentityEmailVerifyPath},
	{Method: http.MethodPut, Path: accountIdentityPhonePath},
	{Method: http.MethodPost, Path: accountIdentityPhoneResendPath},
	{Method: http.MethodPost, Path: accountIdentityPhoneVerifyPath},
	{Method: http.MethodPut, Path: accountIdentityPasswordPath},
}

var currentCommercialBillingApplicationRoutes = []currentApplicationRoute{
	{Method: http.MethodGet, Path: "/api/v1/commercial/resource-offers"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/resource-offers"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/wallet"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/wallet/entries"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/commercial/quotes"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/commercial/orders"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/orders"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/orders/:order_id"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/orders/summary"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/commercial/wallet/top-up-intents"},
	{Method: http.MethodGet, Path: "/api/v1/workbench/commercial/wallet/top-up-options"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/commercial/orders/:order_id/checkout"},
	{Method: http.MethodPost, Path: "/api/v1/workbench/commercial/orders/:order_id/cancel-payment"},
	{Method: http.MethodPost, Path: "/api/v1/admin/commercial/top-up-orders/:order_id/refunds"},
	{Method: http.MethodPost, Path: "/api/v1/payments/alipay/notify"},
	{Method: http.MethodPost, Path: "/api/v1/payments/wechat/notify"},
}

type currentApplicationFactories struct {
	buildStoreCenter         func(context.Context, *gorm.DB, *authz.ListingKitAuthorizer, orgresource.ConsumerChargePort, *storeapp.OfficialApplicationRegistry, storecenter.RuntimeCapabilities) (modulecontract.Module, error)
	buildLocalTrial          func(context.Context, *gorm.DB, *authz.ListingKitAuthorizer, routeAuthDependencies) (modulecontract.Module, error)
	buildResourceCharges     func(context.Context, *gorm.DB, *gorm.DB, *gorm.DB, *authz.ListingKitAuthorizer, storecenter.RuntimeCapabilities) (*orgresource.ConsumerChargeService, error)
	buildCommercialResources func(context.Context, *gorm.DB) (modulecontract.Module, error)
	buildWorkbench           workbenchContextModuleBuilder
	buildSourceAccount       func(*gorm.DB, *authz.ListingKitAuthorizer) (modulecontract.Module, error)
	buildCommercial          func(*gorm.DB, *gorm.DB, *authz.ListingKitAuthorizer) (modulecontract.Module, error)
	buildCommercialBilling   func(context.Context, *gorm.DB, *gorm.DB, *authz.ListingKitAuthorizer, *config.Config) (modulecontract.Module, error)
	buildAcquisition         func(*authz.ListingKitAuthorizer, routeAuthDependencies) (modulecontract.Module, error)
	buildAcquisitionImage    func(*authz.ListingKitAuthorizer, routeAuthDependencies) (modulecontract.Module, error)
	buildBrowserCapture      func(*authz.ListingKitAuthorizer, routeAuthDependencies) (modulecontract.Module, error)
	buildMembership          func(context.Context, *authz.ListingKitAuthorizer, routeAuthDependencies) (modulecontract.Module, error)
	buildMemberPointLimits   func(context.Context, *config.Config, *gorm.DB, MembershipDependencies, *authz.ListingKitAuthorizer) (modulecontract.Module, error)
	buildMemberResources     func(context.Context, *config.Config, *gorm.DB, *gorm.DB, MembershipDependencies, *authz.ListingKitAuthorizer) (modulecontract.Module, error)
	buildAccountAudit        func(*gorm.DB, *gorm.DB, *gorm.DB, invocationAuditSources, *authz.ListingKitAuthorizer) (modulecontract.Module, error)
	buildAccountProfile      func(*gorm.DB) (modulecontract.Module, error)
	buildAccountIdentity     func(*config.Config) (modulecontract.Module, error)
	buildSubjectVerification func(*gorm.DB, *config.Config) (modulecontract.Module, error)
}

type CurrentApplicationOption func(*currentApplicationOptions)
type currentApplicationOptions struct {
	fulfillments                 int
	fulfillment                  *fulfillmentmodule.Dependencies
	modelRoutePricing            *ModelRoutePricingDependencies
	dataServicesConfigs          int
	dataServices                 *DataServicesDependencies
	adoptedSheinDrafts           bool
	walmartReuseDrafts           bool
	offlineRecords               int
	offlineRecordAssets          *gorm.DB
	reportCenters                int
	reportCenterDB               *gorm.DB
	sheinTargetReportSources     int
	operationsCockpits           int
	privateDraftTrials           int
	privateDraftTrial            *PrivateDraftTrialDependencies
	controlledLocalDrafts        int
	controlledLocalDraft         *ControlledLocalDraftDependencies
	agentCustomizations          int
	agentCustomizationDB         *gorm.DB
	toolMarketConfigs            int
	toolMarket                   *ToolMarketDependencies
	ecoservicesConfigs           int
	ecoservices                  *EcoservicesDependencies
	notifications                int
	notificationDB               *gorm.DB
	browserKernels               int
	browserKernelDB              *gorm.DB
	browserKernelOrigins         []string
	browserKernelInventory       bool
	agentConfigurationDB         *gorm.DB
	knowledgeServices            int
	knowledge                    *knowledge.Service
	storeObservations            int
	storeObservationDependencies *StoreObservationsDependencies
	storeCenters                 int
	storeCenterDB                *gorm.DB
	shopifyPairingTrial          bool
	shopifyMediaTrial            bool
	shopifyMediaRolePolicies     authz.RolePolicyReader
	localTrials                  int
	localTrialDB                 *gorm.DB
	officialStoreApplications    *storeapp.OfficialApplicationRegistry
	officialStoreConfigs         int

	amazonStoreAuthorizationCount int
	amazonStoreAuthorization      storehttp.AmazonAuthorizationService

	runtimeContext               context.Context
	commercialOwnerDB            *gorm.DB
	moneyOwnerDB                 *gorm.DB
	billingRecoveryStop          *func()
	resourceConsumerRecoveryStop *func()
	referralDB                   *gorm.DB
	referralMaturityStop         *func()
	productAcquisitionDB         *gorm.DB
	imageAgentDB                 *gorm.DB
	accountAuditImageDB          *gorm.DB
	accountAuditProductDB        *gorm.DB
	accountAuditSources          int
	imageAgentWorkflows          imageagent.WorkflowClient
	fullImages                   *FullImageSetDependencies
	membership                   *MembershipDependencies
	referrals                    int
	productAcquisitions          int
	collectionSourceMedias       int
	collectionSourceMedia        *collectionSourceMediaDependencies
	productCollections           int
	acquisitionPlans             int
	sourceMaterials              int
	sourceMaterialDB             *gorm.DB
	listingCompletionDrafts      int
	listings                     int
	listing                      *ListingDependencies
	supplyMarkets                int
	supplyMarket                 *SupplyMarketDependencies
	pods                         int
	pod                          *PODDependencies
	imageAgents                  int
	memberships                  int
	browserCaptures              int
	amazonBrowserCaptures        int
	productAgent                 *ProductAgentDependencies
	productAgents                int
	aiWorkbench                  *AIWorkbenchDependencies
	aiWorkbenches                int
	marketResearchDB             *gorm.DB
	researchFixture              *ResearchFixtureBinding
	researchManualOriginal       *dataservicesapp.ResearchManualOriginalBinding
	marketResearchSupplierReview bool
	marketResearchConfigs        int
	sheinTrial                   *sheinTrialDependencies
	sheinTrialConfigs            int
	amazonFirstPage              *amazonFirstPageInputs
	amazonFirstPageConfigs       int
	projectCenterDB              *gorm.DB
	projectCenters               int
}

func (o currentApplicationOptions) listingRouteFeatures() (full, trial bool) {
	return o.listings > 0, o.privateDraftTrials > 0
}

func (o currentApplicationOptions) installListingWorker(module *listingModule) {
	if o.listings > 0 && module != nil {
		*o.listing.Worker = module.worker
	}
}

// WithRuntimeContext supplies the long-lived application context for bounded
// background recovery. Construction itself continues to use the caller's
// bounded startup context.
func WithRuntimeContext(ctx context.Context) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.runtimeContext = ctx }
}

// WithCommercialOwnerDatabase supplies the independently owned commercial
// pool used by commercial billing and the canonical resource owner.
func WithCommercialOwnerDatabase(db *gorm.DB) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.commercialOwnerDB = db }
}
func WithMoneyOwnerDatabase(db *gorm.DB) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.moneyOwnerDB = db }
}

// WithCommercialBillingRecoveryStop lets the caller stop recovery before closing its pools.
func WithCommercialBillingRecoveryStop(stop *func()) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.billingRecoveryStop = stop }
}

// WithResourceConsumerRecoveryStop lets the caller stop resource recovery before closing its pools.
func WithResourceConsumerRecoveryStop(stop *func()) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.resourceConsumerRecoveryStop = stop }
}

// WithBrowserCapture enables the #399 exact-click browser capture ingress. It
// shares the independently owned product pool supplied by WithProductAcquisition.
func WithBrowserCapture() CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.browserCaptures++ }
}

// WithReferrals supplies an independently owned pool. The caller closes it.
func WithReferrals(db *gorm.DB) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.referrals++; options.referralDB = db }
}

// WithReferralMaturityStop lets the caller stop the sweep before closing the referral pool.
func WithReferralMaturityStop(stop *func()) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.referralMaturityStop = stop }
}

// WithProductAcquisition supplies the independently owned product pool.
func WithProductAcquisition(db *gorm.DB) CurrentApplicationOption {
	return func(options *currentApplicationOptions) {
		options.productAcquisitions++
		options.productAcquisitionDB = db
	}
}

func WithWalmartReuseDrafts() CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.walmartReuseDrafts = true }
}

func WithAdoptedSheinDrafts() CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.adoptedSheinDrafts = true }
}

// WithProductCollections opts the supplied Product pool into the admitted
// collection schema/privilege footprint and atomic new-source references.
func WithProductCollections() CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.productCollections++ }
}

// WithAcquisitionImageAgent enables only the receipt-backed, single-main-image
// current Product entry. The caller owns the ImageAgent pool and Temporal client.
func WithAcquisitionImageAgent(db *gorm.DB, workflows imageagent.WorkflowClient) CurrentApplicationOption {
	return func(options *currentApplicationOptions) {
		options.imageAgents++
		options.imageAgentDB = db
		options.imageAgentWorkflows = workflows
	}
}

// WithAccountAuditUsageSources supplies audit-only ledger pools for namespaces
// without an enabled Agent. A nil pool must be supplied by that namespace's Agent.
func WithAccountAuditUsageSources(image, product *gorm.DB) CurrentApplicationOption {
	return func(options *currentApplicationOptions) {
		options.accountAuditSources++
		options.accountAuditImageDB = image
		options.accountAuditProductDB = product
	}
}

func currentInvocationAuditSources(options currentApplicationOptions) (invocationAuditSources, error) {
	sources := invocationAuditSources{}
	// Full Image HTTP has no ledger SELECT. Bind the existing dedicated reader
	// once, rather than broadening execution privileges or querying two sources.
	if options.fullImages != nil {
		if options.accountAuditSources != 1 || options.accountAuditImageDB == nil || options.accountAuditImageDB == options.imageAgentDB {
			return nil, errors.New("full image requires its independent current invocation audit reader")
		}
	} else if options.imageAgentDB != nil {
		sources["image"] = options.imageAgentDB
	}
	if options.productAgent != nil && options.productAgent.RunDB != nil {
		sources["product"] = options.productAgent.RunDB
	}
	if options.accountAuditSources == 0 {
		return sources, nil
	}
	if options.accountAuditImageDB == nil && options.accountAuditProductDB == nil {
		return nil, errors.New("account audit read-only sources require at least one owner pool")
	}
	readers := invocationAuditSources{"image": options.accountAuditImageDB, "product": options.accountAuditProductDB}
	for namespace, pool := range readers {
		if pool == nil {
			continue
		}
		if sources[namespace] != nil {
			return nil, fmt.Errorf("account audit %s source supplied by both Agent and reader", namespace)
		}
		sources[namespace] = pool
	}
	if sources["image"] == nil || sources["product"] == nil || sources["image"] == sources["product"] {
		return nil, errors.New("account audit requires two independent invocation owners")
	}
	return sources, nil
}

// WithMembership supplies the independently owned membership receipt pool and provider credentials.
func WithMembership(deps MembershipDependencies) CurrentApplicationOption {
	return func(options *currentApplicationOptions) { options.memberships++; options.membership = &deps }
}

func defaultCurrentApplicationFactories(ctx context.Context, projectIDs ...string) currentApplicationFactories {
	projectID := ""
	if len(projectIDs) > 0 {
		projectID = projectIDs[0]
	}
	return currentApplicationFactories{
		buildWorkbench:   buildDefaultWorkbenchContextModule,
		buildStoreCenter: buildCurrentStoreCenterModule,
		buildLocalTrial: func(ctx context.Context, db *gorm.DB, authorizer *authz.ListingKitAuthorizer, dependencies routeAuthDependencies) (modulecontract.Module, error) {
			resolver, ok := dependencies.organizationResolver.(*workbenchcontext.Resolver)
			if !ok || resolver == nil {
				return nil, errors.New("#36 local trial requires current workbench resolver")
			}
			return buildIssue36TrialModule(ctx, db, resolver, authorizer, appenv.ComponentLoggers())
		},
		buildSourceAccount: func(db *gorm.DB, authorizer *authz.ListingKitAuthorizer) (modulecontract.Module, error) {
			if err := sourceaccountstore.VerifyRuntimePermissions(ctx, db); err != nil {
				return nil, err
			}
			return buildSourceAccountModule(ctx, db, authorizer)
		},
		buildCommercial: func(resourceDB, storeDB *gorm.DB, authorizer *authz.ListingKitAuthorizer) (modulecontract.Module, error) {
			return buildUnifiedCommercialRead(ctx, resourceDB, storeDB, authorizer)
		},
		buildCommercialBilling:   buildCommercialBillingModule,
		buildCommercialResources: buildCommercialResourcesModule,
		buildAccountAudit: func(sourceDB, membershipDB, resourceDB *gorm.DB, sources invocationAuditSources, authorizer *authz.ListingKitAuthorizer) (modulecontract.Module, error) {
			return buildAccountAuditModule(ctx, sourceDB, membershipDB, resourceDB, sources, authorizer, projectID)
		},
		buildAccountProfile: func(db *gorm.DB) (modulecontract.Module, error) { return buildAccountProfileModule(db) },
		buildSubjectVerification: func(db *gorm.DB, cfg *config.Config) (modulecontract.Module, error) {
			return buildSubjectVerificationModule(ctx, db, cfg)
		},
		buildAccountIdentity: func(cfg *config.Config) (modulecontract.Module, error) {
			return accountIdentityModule{client: zitadelruntime.NewSelfServiceClient(cfg.ListingKit.Zitadel.IssuerURL, &http.Client{Timeout: 5 * time.Second})}, nil
		},
		buildMemberPointLimits: buildMemberPointLimitModule,
		buildMemberResources:   buildMemberResourcesModule,
	}
}

// NewCurrentApplication assembles the admitted RUN-1 application shell. The
// caller owns both existing database pools, the listener and server lifecycle.
// Construction does not migrate, seed, repair or invoke default legacy feature
// composition.
func NewCurrentApplication(ctx context.Context, sourceAccountDB *gorm.DB, cfg *config.Config, logger *logrus.Logger) (*http.Server, error) {
	return NewCurrentApplicationWithOptions(ctx, sourceAccountDB, cfg, logger)
}

func NewCurrentApplicationWithOptions(ctx context.Context, sourceAccountDB *gorm.DB, cfg *config.Config, logger *logrus.Logger, options ...CurrentApplicationOption) (*http.Server, error) {
	if ctx == nil || cfg == nil {
		return nil, errors.New("current application startup context unavailable")
	}
	return buildCurrentApplication(ctx, sourceAccountDB, cfg, logger, defaultCurrentApplicationFactories(ctx, cfg.ListingKit.Zitadel.ProjectID), options...)
}

func buildCurrentApplication(ctx context.Context, sourceAccountDB *gorm.DB, cfg *config.Config, logger *logrus.Logger, factories currentApplicationFactories, options ...CurrentApplicationOption) (*http.Server, error) {
	if sourceAccountDB == nil || cfg == nil || logger == nil || !cfg.Workbench.Enabled {
		return nil, errors.New("current application dependencies unavailable")
	}
	if factories.buildWorkbench == nil || factories.buildSourceAccount == nil || factories.buildCommercial == nil {
		return nil, errors.New("current application factories unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("current application startup canceled: %w", err)
	}
	var supplied currentApplicationOptions
	for _, option := range options {
		if option == nil {
			return nil, errors.New("current application option unavailable")
		}
		option(&supplied)
	}
	if !cfg.StorageCapacity && (supplied.commercialOwnerDB != nil || supplied.collectionSourceMedias > 0 || supplied.knowledgeServices > 0 || supplied.ecoservicesConfigs > 0 || supplied.imageAgents > 0 || supplied.fullImages != nil) {
		if err := commercialstore.VerifyStorageCapacityDisabled(ctx, supplied.commercialOwnerDB); err != nil {
			return nil, err
		}
	}
	if supplied.operationsCockpits > 1 || supplied.storeObservations > 1 || supplied.storeCenters > 1 || supplied.localTrials > 1 || supplied.referrals > 1 || supplied.productAcquisitions > 1 || supplied.productCollections > 1 || supplied.imageAgents > 1 || supplied.memberships > 1 || supplied.productAgents > 1 || supplied.aiWorkbenches > 1 || supplied.projectCenters > 1 || supplied.projectCenters == 1 && supplied.projectCenterDB == nil || supplied.accountAuditSources > 1 {
		return nil, errors.New("current application feature pool supplied more than once")
	}
	if supplied.collectionSourceMedias > 1 || cfg.ProductCollectionSourceMedia.Enabled != (supplied.collectionSourceMedias == 1) || supplied.collectionSourceMedias == 1 && (supplied.productCollections != 1 || supplied.collectionSourceMedia == nil || supplied.collectionSourceMedia.Storage == nil) {
		return nil, errors.New("source media requires its explicit current storage port and collections")
	}
	if supplied.amazonStoreAuthorizationCount > 1 || supplied.amazonStoreAuthorizationCount == 1 && (supplied.storeCenters != 1 || supplied.amazonStoreAuthorization == nil) {
		return nil, errors.New("Amazon Store authorization requires one explicitly configured current Store module")
	}
	if supplied.storeObservations > 0 && (supplied.storeCenters != 1 || !supplied.storeObservationDependencies.valid(supplied.officialStoreApplications) || cfg.ListingKit.Zitadel.TenantDirectoryToken == "") {
		return nil, errors.New("Store observations require current Store, official registry, exact authorization and worker lifecycle")
	}
	if supplied.operationsCockpits > 0 && (supplied.storeCenters != 1 || supplied.storeCenterDB == nil) {
		return nil, errors.New("operations cockpit requires current Store owner")
	}
	historyOnly := supplied.storeObservations == 1 && supplied.storeObservationDependencies.HistoryOnly
	storeCapabilities := storecenter.RuntimeCapabilities{
		ObservationHistory: historyOnly, Observations: supplied.storeObservations == 1 && !historyOnly, OperationsCockpit: supplied.operationsCockpits == 1,
		TikTokShop: supplied.officialStoreApplications.TikTokConfigured(), WalmartUS: supplied.officialStoreApplications.WalmartConfigured(),
		AmazonAuthorization: supplied.amazonStoreAuthorization != nil,
		GoogleMerchant:      supplied.officialStoreApplications.GoogleMerchantConfigured(),
		Shopify:             supplied.officialStoreApplications.ShopifyConfigured(),

		ShopifyStartedInstallation: supplied.officialStoreApplications.ShopifyStartedInstallationConfigured(),
	}
	if storeCapabilities.Shopify {
		installed, err := storecenter.ShopifyLifecycleInstalled(ctx, supplied.storeCenterDB, supplied.officialStoreApplications.ShopifyLifecycleConfigured())
		if err != nil {
			return nil, err
		}
		storeCapabilities.ShopifyLifecycle = installed
	}
	if err := validateDataServicesDependencies(supplied, sourceAccountDB, cfg); err != nil {
		return nil, err
	}
	if supplied.supplyMarkets > 1 || supplied.supplyMarkets == 1 && (supplied.supplyMarket == nil || supplied.supplyMarket.Storage == nil || supplied.productCollections != 1 || supplied.productAcquisitionDB == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "") {
		return nil, errors.New("supply market requires current Product, collections, private storage and live authorization")
	}
	if supplied.pods > 1 || supplied.pods == 1 && (supplied.supplyMarkets != 1 || supplied.pod == nil || supplied.pod.AssetDB == nil || supplied.pod.Credentials == nil || supplied.pod.HTTP == nil || supplied.pod.Starter == nil || supplied.pod.NewWorker == nil || supplied.pod.Worker == nil) {
		return nil, errors.New("POD requires explicit current market, canonical Asset, credentials and worker lifecycle")
	}
	if supplied.productCollections > 0 && supplied.productAcquisitionDB == nil {
		return nil, errors.New("collections require their current Product owner pool")
	}
	if supplied.acquisitionPlans > 1 || supplied.acquisitionPlans > 0 && (supplied.productCollections != 1 || supplied.productAcquisitions != 1 || supplied.productAcquisitionDB == nil || cfg.BrowserCollector.Endpoint == "" || cfg.BrowserCollector.Credential == "" || supplied.privateDraftTrials > 0) {
		return nil, errors.New("acquisition plans require current Product Collections and public collector")
	}
	if supplied.listingCompletionDrafts > 1 || supplied.listingCompletionDrafts > 0 && (supplied.productCollections != 1 || supplied.productAcquisitions != 1 || supplied.productAcquisitionDB == nil || supplied.privateDraftTrials > 0 || cfg.ListingKit.Zitadel.TenantDirectoryToken == "") {
		return nil, errors.New("completion drafts require current Product Collections and live authorization")
	}
	if supplied.privateDraftTrials > 1 || supplied.privateDraftTrials > 0 && (supplied.privateDraftTrial == nil || supplied.privateDraftTrial.Scope.Validate() != nil || !collection.ValidID(supplied.privateDraftTrial.StoreID) || supplied.supplyMarkets > 0 || supplied.pods > 0 || supplied.listings > 0 || supplied.localTrials > 0 || supplied.officialStoreApplications != nil || supplied.productAgents > 0 || supplied.imageAgents > 0 || supplied.agentCustomizations != 1 || supplied.productCollections != 1 || supplied.storeCenters != 1 || supplied.productAcquisitionDB == nil) {
		return nil, errors.New("private draft trial assembly not admitted")
	}
	if supplied.sourceMaterials > 1 || supplied.sourceMaterials > 0 && (supplied.sourceMaterialDB == nil || supplied.sourceMaterialDB == supplied.productAcquisitionDB || supplied.productCollections != 1 || supplied.acquisitionPlans != 1 || supplied.privateDraftTrials > 0 || cfg.ListingKit.Zitadel.TenantDirectoryToken == "" || supplied.listing != nil && supplied.listing.AssetDB != supplied.sourceMaterialDB) {
		return nil, errors.New("source materials require one current Preparation and independent canonical Asset owner")
	}
	if supplied.listings > 1 || supplied.listings > 0 && (supplied.listing == nil || supplied.listing.AssetDB == nil || supplied.productCollections != 1 || supplied.productAcquisitionDB == nil || supplied.storeCenters != 1 || supplied.officialStoreApplications == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "") {
		return nil, errors.New("supply chain requires current Product, Store and Asset owners")
	}
	if supplied.listing != nil && !supplied.listing.shopifyPreviewOnly && (supplied.listing.Starter == nil || supplied.listing.NewWorker == nil || supplied.listing.Worker == nil) {
		return nil, errors.New("supply chain execution requires its workflow owner")
	}
	if supplied.localTrials > 0 {
		if supplied.localTrialDB == nil || supplied.storeCenters != 1 || supplied.storeCenterDB == nil || factories.buildLocalTrial == nil || supplied.productAcquisitionDB != nil || supplied.productAgent != nil || supplied.aiWorkbench != nil || supplied.imageAgentDB != nil {
			return nil, errors.New("local trial requires its Store Center and excludes provider execution")
		}
		for _, other := range []*gorm.DB{sourceAccountDB, supplied.storeCenterDB, supplied.commercialOwnerDB, supplied.moneyOwnerDB, supplied.referralDB, supplied.accountAuditImageDB, supplied.accountAuditProductDB} {
			if supplied.localTrialDB == other {
				return nil, errors.New("local trial requires an independent narrow pool")
			}
		}
	}
	auditSources, auditSourceErr := currentInvocationAuditSources(supplied)
	if supplied.offlineRecords > 0 && cfg.ListingKit.Zitadel.TenantDirectoryToken == "" {
		return nil, errors.New("offline records require live membership")
	}
	if err := validateReportCenterPool(supplied, sourceAccountDB); err != nil {
		return nil, err
	}
	if err := validateAgentCustomizationPool(supplied, sourceAccountDB); err != nil {
		return nil, err
	}
	if auditSourceErr != nil {
		return nil, auditSourceErr
	}
	if supplied.knowledgeServices > 1 || supplied.knowledgeServices > 0 && supplied.knowledge == nil {
		return nil, errors.New("knowledge service unavailable or supplied more than once")
	}
	if cfg.StorageCapacity && supplied.knowledgeServices > 0 && !supplied.knowledge.StorageCapacityConfigured() {
		return nil, errors.New("knowledge storage capacity consumer is not wired")
	}
	if supplied.ecoservicesConfigs > 1 || supplied.ecoservicesConfigs > 0 && !supplied.ecoservices.available(supplied.commercialOwnerDB, supplied.moneyOwnerDB) {
		return nil, errors.New("ecoservices dependencies unavailable or supplied more than once")
	}
	if supplied.toolMarketConfigs > 1 || supplied.toolMarketConfigs > 0 && (supplied.toolMarket == nil || supplied.toolMarket.DB == nil) {
		return nil, errors.New("tool market dependencies unavailable or supplied more than once")
	}
	if supplied.ecoservices != nil {
		if supplied.listing != nil && supplied.ecoservices.DB == supplied.listing.AssetDB {
			return nil, errors.New("ecoservices requires its independent owner pool")
		}
		for _, existing := range []*gorm.DB{sourceAccountDB, supplied.commercialOwnerDB, supplied.moneyOwnerDB, supplied.referralDB, supplied.productAcquisitionDB, supplied.imageAgentDB, supplied.storeCenterDB, supplied.localTrialDB, supplied.agentConfigurationDB, supplied.notificationDB} {
			if supplied.ecoservices.DB == existing {
				return nil, errors.New("ecoservices requires its independent owner pool")
			}
		}
	}
	if supplied.storeCenters > 0 {
		if supplied.storeCenterDB == nil || factories.buildStoreCenter == nil || supplied.commercialOwnerDB == nil {
			return nil, errors.New("store center dependencies unavailable")
		}
		others := []*gorm.DB{sourceAccountDB, supplied.commercialOwnerDB, supplied.moneyOwnerDB, supplied.referralDB, supplied.productAcquisitionDB, supplied.imageAgentDB}
		if supplied.membership != nil {
			others = append(others, supplied.membership.ReceiptDB)
		}
		if supplied.productAgent != nil {
			others = append(others, supplied.productAgent.RunDB, supplied.productAgent.AssetDB, supplied.productAgent.ReviewDB)
		}
		for _, db := range others {
			if supplied.storeCenterDB == db {
				return nil, errors.New("store center requires independent pools")
			}
		}
	}
	if supplied.commercialOwnerDB != nil && (supplied.commercialOwnerDB == sourceAccountDB) {
		return nil, errors.New("commercial owner requires an independent pool")
	}
	if supplied.productAgent != nil && supplied.productAcquisitionDB == nil {
		return nil, errors.New("product agent requires current acquisition owner")
	}
	if p := supplied.productAgent; p != nil && (p.ContentConfigurationOnly || p.ContentImageConfigurationOnly) {
		chat := supplied.aiWorkbench
		if p.OwnedResearchSelection && (supplied.marketResearchDB == nil || supplied.productCollections != 1) || !p.ContentOnly || chat == nil || !chat.ContentTasks || chat.ConversationOnly ||
			len(p.AllowedOrganizationIDs) != 1 || len(chat.AllowedOrganizationIDs) != 1 ||
			p.AllowedOrganizationIDs[0] != chat.AllowedOrganizationIDs[0] ||
			p.ContentConfigurationOnly && (supplied.imageAgents != 0 || p.ContentImageConfigurationOnly) || supplied.agentCustomizations != 0 {
			return nil, errors.New("content configuration scope requires one shared content organization without additional consumers")
		}
		if p.OwnedTitleOptimization && (supplied.listing == nil || p.AssetDB == nil || supplied.listing.AssetDB != p.AssetDB) {
			return nil, errors.New("title optimization requires the shared approved asset reader")
		}
		if p.ContentImageConfigurationOnly {
			i := cfg.ImageAgent
			if supplied.imageAgents != 1 || supplied.fullImages == nil || !i.Admission.Enabled || len(i.Admission.AllowedTenantIDs) != 1 ||
				i.Admission.AllowedTenantIDs[0] != p.AllowedOrganizationIDs[0] || i.RestrictedOrganization != p.AllowedOrganizationIDs[0] ||
				i.DeliveryStorage != nil || i.DeliveryTaskStartEnabled || i.DeliveryBatchEnabled {
				return nil, errors.New("content and image configuration requires a shared manual image consumer")
			}
		}
	}
	if chat := supplied.aiWorkbench; chat != nil {
		if chat.DB == nil || chat.DB == sourceAccountDB || chat.DB == supplied.commercialOwnerDB || chat.DB == supplied.productAcquisitionDB ||
			supplied.productAgent != nil && chat.DB == supplied.productAgent.RunDB ||
			chat.ConversationOnly && len(chat.PlanningTextPolicies) != 0 ||
			chat.ConversationOnly && supplied.productAgent != nil && !supplied.productAgent.ContentTitleOnly && !supplied.productAgent.ContentOnly ||
			!chat.ConversationOnly && chat.StoreRouteChoiceRuntime == nil && (supplied.productAgent == nil || supplied.productAgent.ContentTitleOnly || supplied.productAgent.ContentOnly && !chat.ContentTasks) ||
			chat.ContentTasks && (chat.ConversationOnly || supplied.productCollections != 1 || supplied.productAgent == nil || len(supplied.productAgent.ContentTextPolicies) == 0) {
			return nil, errors.New("AI Workbench requires distinct bounded pool and explicit execution mode")
		}
	}
	if supplied.productAcquisitionDB != nil && (supplied.productAcquisitionDB == sourceAccountDB) {
		return nil, errors.New("product acquisition requires an independent pool")
	}
	if supplied.imageAgents > 0 && (supplied.imageAgentDB == nil || (supplied.fullImages == nil || cfg.ImageAgent.Generation.Enabled) && supplied.imageAgentWorkflows == nil || supplied.productAcquisitionDB == nil || supplied.imageAgentDB == sourceAccountDB || supplied.imageAgentDB == supplied.productAcquisitionDB || supplied.imageAgentDB == supplied.commercialOwnerDB || supplied.imageAgentDB == supplied.referralDB) {
		return nil, errors.New("acquisition image agent requires its owner pool, organization workflow, and product acquisition pool")
	}
	if d := supplied.fullImages; d != nil && (d.AssetDB == nil || d.AssetDB == supplied.imageAgentDB || d.AssetDB == d.WorkerDB || d.AssetDB == supplied.productAcquisitionDB || d.AssetDB == sourceAccountDB || d.AssetDB == supplied.commercialOwnerDB || cfg.ImageAgent.Generation.Enabled && (d.WorkerDB == nil || d.WorkerDB == supplied.imageAgentDB || d.WorkerConfig == nil || d.Client == nil || d.Worker == nil) || supplied.agentConfigurationDB == nil || supplied.commercialOwnerDB == nil || factories.buildAcquisitionImage != nil || supplied.listing != nil && supplied.listing.AssetDB != d.AssetDB) {
		return nil, errors.New("full image application requires all current owner ports and an explicit worker")
	}
	if supplied.referralDB != nil && (supplied.referralDB == sourceAccountDB || supplied.referralDB == supplied.productAcquisitionDB) {
		return nil, errors.New("referrals requires an independent pool")
	}
	if supplied.membership != nil && (supplied.membership.ReceiptDB == nil || supplied.membership.ReceiptDB == sourceAccountDB || supplied.membership.ReceiptDB == supplied.productAcquisitionDB || supplied.membership.ReceiptDB == supplied.referralDB) {
		return nil, errors.New("membership requires an independent receipt pool")
	}
	var consumerCharges *orgresource.ConsumerChargeService
	var modelPointRecovery func(context.Context) (int, error)
	authorizer, err := authz.NewListingKitAuthorizer(cfg.ListingKit.PlatformAdminUsers, cfg.ListingKit.PlatformAdminRoles)
	if err != nil {
		return nil, fmt.Errorf("build current application authorizer: %w", err)
	}
	if supplied.officialStoreConfigs > 1 || (supplied.officialStoreConfigs > 0 && supplied.storeCenters == 0) || (supplied.officialStoreConfigs > 0 && supplied.officialStoreApplications == nil) {
		return nil, errors.New("official Store configuration must accompany its owner and protection")
	}
	if supplied.dataServices == nil && (supplied.productAcquisitionDB != nil || supplied.storeCenters > 0) {
		if supplied.commercialOwnerDB == nil {
			return nil, errors.New("resource consumers require their resource owner pool")
		}
		builder := factories.buildResourceCharges
		if builder == nil {
			builder = buildCurrentResourceCharges
		}
		consumerCharges, err = builder(ctx, supplied.productAcquisitionDB, supplied.storeCenterDB, supplied.commercialOwnerDB, authorizer, storeCapabilities)
		if err != nil {
			return nil, err
		}
		if consumerCharges == nil {
			return nil, errors.New("resource consumer service unavailable")
		}
	}
	if supplied.productAcquisitionDB != nil {
		if supplied.commercialOwnerDB == nil {
			return nil, errors.New("product acquisition requires its resource owner pool")
		}
		if factories.buildAcquisition != nil {
			return nil, errors.New("product acquisition factory and pool cannot both be supplied")
		}
		productDB := supplied.productAcquisitionDB
		factories.buildAcquisition = func(authorizer *authz.ListingKitAuthorizer, dependencies routeAuthDependencies) (modulecontract.Module, error) {
			// Only an explicit collector enables new dispatch. Without it the
			// module retains original-key verification and published reads.
			provider, browserService, err := publicAcquisitionProvider(cfg)
			if err != nil {
				return nil, err
			}
			return buildProductAcquisitionModule(ctx, productDB, dependencies, authorizer, provider, browserService, consumerCharges, supplied.productCollections > 0, supplied.listings > 0 || supplied.privateDraftTrials > 0 || supplied.controlledLocalDrafts > 0, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		}
	}
	if supplied.browserCaptures > 1 {
		return nil, errors.New("browser capture supplied more than once")
	}
	if supplied.browserCaptures > 0 {
		if supplied.productAcquisitionDB == nil {
			return nil, errors.New("browser capture requires the product acquisition pool")
		}
		if factories.buildBrowserCapture != nil {
			return nil, errors.New("browser capture factory and option cannot both be supplied")
		}
		browserDB := supplied.productAcquisitionDB
		factories.buildBrowserCapture = func(authorizer *authz.ListingKitAuthorizer, dependencies routeAuthDependencies) (modulecontract.Module, error) {
			return buildBrowserCaptureModule(ctx, browserDB, dependencies, authorizer, supplied.productCollections > 0, supplied.listings > 0 || supplied.privateDraftTrials > 0 || supplied.controlledLocalDrafts > 0, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		}
	}
	if supplied.imageAgents > 0 && supplied.fullImages == nil {
		if factories.buildAcquisitionImage != nil {
			return nil, errors.New("acquisition image agent factory and option cannot both be supplied")
		}
		productDB, imageDB, workflows := supplied.productAcquisitionDB, supplied.imageAgentDB, supplied.imageAgentWorkflows
		factories.buildAcquisitionImage = func(authorizer *authz.ListingKitAuthorizer, dependencies routeAuthDependencies) (modulecontract.Module, error) {
			receipts, err := buildPublishedAcquisitionReader(ctx, productDB, cfg, dependencies, authorizer)
			if err != nil {
				return nil, err
			}
			return buildAcquisitionImageModule(ctx, receipts, imageDB, supplied.commercialOwnerDB, workflows, cfg)
		}
	}
	if supplied.membership != nil {
		if factories.buildMembership != nil {
			return nil, errors.New("membership factory and dependencies cannot both be supplied")
		}
		membershipDeps := *supplied.membership
		factories.buildMembership = func(startup context.Context, authorizer *authz.ListingKitAuthorizer, dependencies routeAuthDependencies) (modulecontract.Module, error) {
			return buildMembershipModule(startup, cfg, membershipDeps, authorizer, dependencies)
		}
	}
	if supplied.shopifyMediaTrial {
		if supplied.shopifyMediaRolePolicies == nil || supplied.membership != nil || factories.buildMembership != nil {
			return nil, errors.New("isolated Shopify media requires the existing read-only enterprise role policy")
		}
		authorizer.SetRolePolicyReader(supplied.shopifyMediaRolePolicies)
	}
	workbench, err := factories.buildWorkbench(cfg, logger)
	if err != nil {
		return nil, err
	}
	if workbench.module == nil || workbench.authDependencies == nil {
		return nil, errors.New("current application workbench dependencies unavailable")
	}
	workbench.authDependencies.authorizer = authorizer
	if workbench.handler != nil {
		workbench.handler.SetWorkbenchAuthorizer(authorizer)
	}
	sourceAccount, err := factories.buildSourceAccount(sourceAccountDB, authorizer)
	if err != nil {
		return nil, fmt.Errorf("build current source account module: %w", err)
	}
	commercial, err := factories.buildCommercial(supplied.commercialOwnerDB, supplied.storeCenterDB, authorizer)
	if err != nil {
		return nil, fmt.Errorf("build current commercial module: %w", err)
	}
	modules := []modulecontract.Module{workbench.module, commercial, sourceAccount}
	if cfg.Workbench.Enabled {
		officialModule, err := buildOfficialKnowledgeModule()
		if err != nil {
			return nil, err
		}
		modules = append(modules, officialModule)
	}
	var researchData *dataservicesapp.Module
	if supplied.aiWorkbench != nil && (supplied.aiWorkbench.CommerceDecision != nil || supplied.aiWorkbench.DynamicCommerceGoal != nil || supplied.aiWorkbench.RetainedFullDynamicCommerceGoal) && (supplied.marketResearchDB == nil || supplied.projectCenterDB == nil || supplied.modelRoutePricing == nil) {
		return nil, errors.New("commerce decision requires research, project and model route owners")
	}
	if supplied.marketResearchSupplierReview && supplied.marketResearchConfigs != 1 || supplied.marketResearchConfigs > 1 || supplied.marketResearchDB != nil && supplied.marketResearchConfigs != 1 || supplied.marketResearchConfigs == 1 && (supplied.marketResearchDB == nil || supplied.projectCenterDB == nil || supplied.dataServices == nil || supplied.productCollections != 1) {
		return nil, errors.New("market research requires current owners and one explicit pool")
	}
	if supplied.sheinTrialConfigs != 0 && (supplied.sheinTrialConfigs != 1 || supplied.sheinTrial == nil || !supplied.sheinTrial.complete() || supplied.marketResearchConfigs != 1) {
		return nil, errors.New("SHEIN trial requires market research and one complete explicit composition")
	}
	if supplied.amazonFirstPageConfigs != 0 && (supplied.amazonFirstPageConfigs != 1 || supplied.amazonFirstPage == nil ||
		supplied.marketResearchConfigs != 1 || supplied.dataServices == nil || !supplied.dataServices.ExecutionEnabled) {
		return nil, errors.New("Amazon first-page trial requires one explicit research and data service composition")
	}
	if err := supplied.validateResearchManualOriginal(cfg.ListingKit.Zitadel.IssuerURL); err != nil {
		return nil, err
	}
	if supplied.researchFixture != nil && (supplied.marketResearchConfigs != 1 || !supplied.marketResearchSupplierReview ||
		supplied.productAcquisitionDB == nil || supplied.dataServices == nil || supplied.dataServices.ExecutionEnabled ||
		supplied.sheinTrial != nil || supplied.listings != 0 || supplied.officialStoreApplications != nil ||
		supplied.productAgent != nil) {
		return nil, errors.New("local synthetic fixture requires a closed research-only composition")
	}
	if supplied.dataServices != nil {
		module, charges, err := buildDataServices(ctx, supplied, *workbench.authDependencies, authorizer, cfg, storeCapabilities)
		if err != nil {
			return nil, fmt.Errorf("build current data services: %w", err)
		}
		researchData = module.owner
		consumerCharges = charges
		modules = append(modules, module)
	}
	var ecoservicesRecovery func(context.Context) error
	if supplied.ecoservices != nil {
		handler, recover, err := buildEcoservices(ctx, *supplied.ecoservices, supplied.commercialOwnerDB, supplied.moneyOwnerDB, authorizer, cfg)
		if err != nil {
			return nil, err
		}
		modules = append(modules, ecoservicesRouteModule{handler: handler})
		ecoservicesRecovery = recover
	}
	if supplied.knowledgeServices > 0 {
		handler, err := knowledgehttp.NewHandler(supplied.knowledge)
		if err != nil {
			return nil, err
		}
		if supplied.knowledge.OriginalDeletionConfigured() {
			handler.ConfigureOriginalDeletionAuthority(authorizeKnowledgeOriginalDelete(*workbench.authDependencies))
		}
		modules = append(modules, knowledgehttp.NewModule(handler))
	}
	var storeCatalogModule modulecontract.Module
	if supplied.storeCenters > 0 {
		stores, err := factories.buildStoreCenter(ctx, supplied.storeCenterDB, authorizer, consumerCharges, supplied.officialStoreApplications, storeCapabilities)
		if err != nil {
			return nil, fmt.Errorf("build current store center: %w", err)
		}
		if stores == nil {
			return nil, errors.New("current store center unavailable")
		}
		modules = append(modules, stores)
		if supplied.amazonStoreAuthorization != nil {
			configurable, ok := stores.(interface {
				ConfigureAmazonAuthorizations(storehttp.AmazonAuthorizationService, func(context.Context) [32]byte) error
			})
			if !ok {
				return nil, errors.New("current Store module cannot configure Amazon authorization")
			}
			if err := configurable.ConfigureAmazonAuthorizations(supplied.amazonStoreAuthorization, currentAmazonSessionProof); err != nil {
				return nil, err
			}
		}
		storeCatalogModule = stores
		if configurable, ok := stores.(interface {
			ConfigureBrowser(*storecenter.BrowserOperations) error
		}); ok {
			access := currentStoreMemberAuthorizer{authorizer: authorizer}
			operations, err := storecenter.NewBrowserOperations(supplied.storeCenterDB, access, access, cfg.ListingKit.Zitadel.IssuerURL, time.Now)
			if err != nil {
				return nil, fmt.Errorf("build Store browser operations: %w", err)
			}
			if err := configurable.ConfigureBrowser(operations); err != nil {
				return nil, err
			}
		}
	}
	var savedObservations *o.Service
	if supplied.fulfillments > 0 && (supplied.fulfillments != 1 || supplied.fulfillment == nil || supplied.storeCenters != 1 || supplied.storeCenterDB == nil || supplied.officialStoreApplications == nil) {
		return nil, errors.New("fulfillment requires current Store composition")
	}
	if supplied.storeCenters == 1 {
		resolver, ok := workbench.authDependencies.organizationResolver.(*workbenchcontext.Resolver)
		var authorization fulfillmentapp.Authorization
		if ok && resolver != nil {
			authorization = fulfillmentapp.Authorization{
				Client: zitadelruntime.NewAuthorizationClient(cfg.ListingKit.Zitadel.AuthorizationAPIURL, &http.Client{Timeout: 5 * time.Second}),
				ServiceToken: func(context.Context) (string, error) {
					return cfg.ListingKit.Zitadel.TenantDirectoryToken, nil
				},
				ProjectID:          cfg.ListingKit.Zitadel.ProjectID,
				Permissions:        authorizer,
				OrganizationStatus: resolver.BusinessStatusChecker(),
			}
		}
		bind := (productReviewCapabilityBinder{now: time.Now}).Bind
		if supplied.fulfillment == nil {
			modules = append(modules, fulfillmentmodule.NewUnconfigured(authorization, bind))
		} else {
			if !ok || resolver == nil {
				return nil, errors.New("fulfillment requires current organization resolver")
			}
			stores, err := storecenter.NewMemberScopedStoreRepository(supplied.storeCenterDB, currentStoreMemberAuthorizer{authorizer: authorizer})
			if err != nil {
				return nil, err
			}
			d := *supplied.fulfillment
			d.Stores = stores
			d.Applications = supplied.officialStoreApplications
			d.Authorization = authorization
			d.Bind = bind
			module, err := fulfillmentmodule.New(ctx, d)
			if err != nil {
				return nil, err
			}
			modules = append(modules, module)
		}
	}
	if supplied.storeObservations > 0 {
		module, err := buildCurrentStoreObservations(ctx, supplied.storeCenterDB, *supplied.storeObservationDependencies, *workbench.authDependencies, authorizer, supplied.officialStoreApplications, cfg, storeCapabilities)
		if err != nil {
			return nil, fmt.Errorf("build current Store observations: %w", err)
		}
		modules = append(modules, module)
		if workbench.handler != nil {
			workbench.handler.SetStoreObservationsReadiness(module.application.EntryReady)
			workbench.handler.SetStoreObservationsHistoryReadOnly(module.application.HistoryOnly)
		}
		if !module.application.PreparationOnly && !module.application.HistoryOnly {
			savedObservations = module.application.Service
		}
	}
	if configurable, ok := storeCatalogModule.(interface {
		ConfigureCatalog(*storecenter.Catalog, *storecenter.MetadataRepository)
	}); ok {
		catalog, metadata, err := buildStoreCatalog(supplied.storeCenterDB, authorizer, supplied.officialStoreApplications, savedObservations, supplied.membership, cfg, storeCapabilities)
		if err != nil {
			return nil, fmt.Errorf("build current Store catalog: %w", err)
		}
		configurable.ConfigureCatalog(catalog, metadata)
	}
	if supplied.localTrials > 0 {
		// The local trial shares no Cockpit facts or schema ownership.
		trial, err := factories.buildLocalTrial(ctx, supplied.localTrialDB, authorizer, *workbench.authDependencies)
		if err != nil {
			return nil, fmt.Errorf("build #36 local trial: %w", err)
		}
		if trial == nil {
			return nil, errors.New("#36 local trial unavailable")
		}
		modules = append(modules, trial)
	}
	var cockpitReads *shopdiagnosis.NativeReader
	var dailyReportService *reportcenter.Service
	var dailyReports *scheduledreport.Application
	var cockpitBind func(context.Context, string) (context.Context, error)
	if supplied.operationsCockpits > 0 {
		module, err := buildOperationsCockpit(ctx, supplied.storeCenterDB, *workbench.authDependencies, authorizer, storeCapabilities, savedObservations)
		if err != nil {
			return nil, fmt.Errorf("build operations cockpit: %w", err)
		}
		native := module.(operationsCockpitModule)
		cockpitReads, cockpitBind = native.diagnosisReads, native.bind
		modules = append(modules, module)
		if workbench.handler != nil {
			workbench.handler.SetOperationsCockpitAvailable(true)
		}
	}
	sms, err := buildZitadelSMSModule(ctx, appenv.ComponentLoggers()("zitadel-sms"))
	if err != nil {
		return nil, err
	}
	modules = append(modules, sms)
	var modelPricing *modelRoutePricingModule
	if supplied.modelRoutePricing != nil {
		module := &modelRoutePricingModule{services: *supplied.modelRoutePricing, authorizer: authorizer, organizationResolver: workbench.authDependencies.organizationResolver}
		if supplied.fullImages != nil && cfg.ImageAgent.Generation.Configured() && cfg.ImageAgent.Admission.Enabled {
			if cfg.ImageAgent.Generation.OwnedGRSaiProductImage {
				module.ownedImageTenants = cfg.ImageAgent.Admission.AllowedTenantIDs
			}
			if cfg.ImageAgent.Generation.OwnedToAPIsProductImage {
				module.ownedToAPIsTenants = cfg.ImageAgent.Admission.AllowedTenantIDs
			}
		}
		modelPricing = module
		modules = append(modules, module)
	}
	var resourceRecovery func(context.Context) error
	var usageObjects *commercialUsageLookup
	includeResources := supplied.commercialOwnerDB != nil && factories.buildCommercialResources != nil
	if includeResources {
		resources, err := factories.buildCommercialResources(ctx, supplied.commercialOwnerDB)
		if err != nil {
			return nil, fmt.Errorf("build current commercial resources: %w", err)
		}
		if resources == nil {
			return nil, errors.New("current commercial resources unavailable")
		}
		modules = append(modules, resources)
		if resources, ok := resources.(commercialResourcesModule); ok {
			usageObjects = resources.objects
		}
	}
	var topUpRecovery func(context.Context) error
	// Billing requires both its commercial owner and the canonical money owner.
	if (cfg.WalletTopUp.Alipay.Enabled || cfg.WalletTopUp.WeChat.Enabled) && supplied.moneyOwnerDB == nil {
		return nil, errors.New("wallet top-up requires the canonical money owner pool")
	}
	moneyDB := supplied.moneyOwnerDB
	if supplied.commercialOwnerDB != nil && moneyDB != nil && factories.buildCommercialBilling != nil {
		commercialBilling, billingErr := factories.buildCommercialBilling(ctx, supplied.commercialOwnerDB, moneyDB, authorizer, cfg)
		if billingErr != nil {
			return nil, fmt.Errorf("build current commercial billing module: %w", billingErr)
		}
		if commercialBilling == nil {
			return nil, errors.New("current commercial billing module unavailable")
		}
		modules = append(modules, commercialBilling)
		if typed, ok := commercialBilling.(commercialBillingModule); ok {
			resourceRecovery = typed.reconcileResources
			topUpRecovery = typed.reconcileTopUps
		}
	}
	var referralMaturity func(context.Context, time.Time) error
	var personalKYC personalKYCReader
	var merchantNames marketdomain.VerifiedMerchantReader
	if factories.buildSubjectVerification != nil {
		verification, err := factories.buildSubjectVerification(sourceAccountDB, cfg)
		if err != nil {
			return nil, err
		}
		if verification == nil {
			return nil, errors.New("subject verification module unavailable")
		}
		modules = append(modules, verification)
		if verificationModule, ok := verification.(subjectVerificationModule); ok {
			personalKYC = verificationModule.personalKYC
			merchantNames = verificationModule.merchants
		}
	}
	includeAccountProfile := factories.buildAccountProfile != nil
	if includeAccountProfile {
		accountProfile, profileErr := factories.buildAccountProfile(sourceAccountDB)
		if profileErr != nil {
			return nil, fmt.Errorf("build current account profile module: %w", profileErr)
		}
		if accountProfile == nil {
			return nil, errors.New("current account profile module unavailable")
		}
		modules = append(modules, accountProfile)
		if factories.buildAccountIdentity != nil {
			accountIdentity, identityErr := factories.buildAccountIdentity(cfg)
			if identityErr != nil {
				return nil, fmt.Errorf("build current account identity module: %w", identityErr)
			}
			if accountIdentity == nil {
				return nil, errors.New("current account identity module unavailable")
			}
			modules = append(modules, accountIdentity)
		}
	}
	acquisitionModuleIndex := -1
	var planCollections *collection.Service
	if factories.buildAcquisition != nil {
		acquisition, err := factories.buildAcquisition(authorizer, *workbench.authDependencies)
		if err != nil {
			return nil, fmt.Errorf("build current product acquisition module: %w", err)
		}
		if acquisition == nil {
			return nil, errors.New("current product acquisition module unavailable")
		}
		acquisitionModuleIndex = len(modules)
		modules = append(modules, acquisition)
	}
	if supplied.productCollections > 0 {
		if cfg.StorageCapacity && supplied.collectionSourceMedia != nil {
			s := cfg.ProductCollectionSourceMedia.S3
			ns, e := s3integration.ResolveSourceMediaCapacityNamespace(ctx, s3integration.ClientConfig{Region: s.Region, Endpoint: s.Endpoint, AccessKeyID: s.AccessKeyID, SecretAccessKey: s.SecretAccessKey, UsePathStyle: s.UsePathStyle}, s.Bucket, s.ArtifactMode, cfg.ProductCollectionSourceMediaIsolatedTrial, cfg.ProductCollectionSourceMediaIsolatedTrialDeploymentID)
			if e != nil {
				return nil, e
			}
			capacity, e := capacitystore.New(supplied.commercialOwnerDB)
			if e != nil {
				return nil, e
			}
			if e = capacity.RequireNamespace(ctx, ns, "product-source/"); e != nil {
				return nil, e
			}
			supplied.collectionSourceMedia.Capacity = &storagecapacity.Meter{Writer: capacity, Namespace: ns}
		}
		var reviewDB *gorm.DB
		if supplied.productAgent != nil {
			reviewDB = supplied.productAgent.ReviewDB
		}
		collections, err := buildProductCollectionModuleWithSourceMedia(ctx, supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, cfg, supplied.listings > 0 || supplied.privateDraftTrials > 0 || supplied.controlledLocalDrafts > 0, supplied.collectionSourceMedia, reviewDB, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		if err != nil {
			return nil, fmt.Errorf("build current product collections: %w", err)
		}
		modules = append(modules, collections)
		if actual, ok := collections.(productCollectionModule); ok {
			planCollections = actual.service
		}
	}
	if factories.buildAcquisitionImage != nil {
		image, imageErr := factories.buildAcquisitionImage(authorizer, *workbench.authDependencies)
		if imageErr != nil {
			return nil, fmt.Errorf("build current acquisition image module: %w", imageErr)
		}
		if image == nil {
			return nil, errors.New("current acquisition image module unavailable")
		}
		modules = append(modules, image)
	}
	var productRuntime *productAgentApplication
	if supplied.toolMarket != nil {
		readiness := tm.Readiness{LocalCapture: factories.buildBrowserCapture != nil}
		if acquisitionModuleIndex >= 0 {
			// Product history can be mounted without a provider. Only a
			// concrete acquisition module with a provider can dispatch.
			acquisition, ok := modules[acquisitionModuleIndex].(productAcquisitionModule)
			readiness.OnlineCapture = ok && acquisition.provider != nil
		}
		module, err := buildToolMarket(ctx, *supplied.toolMarket, *workbench.authDependencies, authorizer, readiness)
		if err != nil {
			return nil, fmt.Errorf("build current tool market: %w", err)
		}
		modules = append(modules, module)
	}
	var supplyRuntime *listingModule
	var imageRuntime *fullImageApplication
	var imageAnalysisRuntime *imageAnalysisApplication
	var marketRuntime *supplyMarketModule
	if supplied.pod != nil && supplied.fullImages != nil {
		guard, err := buildArtworkOriginGuard(supplied.productAcquisitionDB, supplied.imageAgentDB, supplied.agentConfigurationDB)
		if err != nil {
			return nil, err
		}
		guard.URLs = imageAgentDurableAssetPublicURLResolver(cfg)
		if cfg.ImageAgent.Generation.Enabled {
			materials, err := imageworker.NewImageSetMaterialReader(supplied.fullImages.WorkerConfig)
			if err != nil {
				return nil, err
			}
			guard.ReadGeneratedBytes = materials.Read
		}
		supplied.pod.GeneratedArtworkBytes = guard.ReadArtworkSourceBytes
		supplied.pod.ArtworkOriginGuard = guard
		supplied.pod.SourceApprovalGuard = guard.AuthorizeSourceApproval
	}
	if supplied.supplyMarket != nil {
		marketDependencies := *supplied.supplyMarket
		marketDependencies.Merchants = merchantNames
		module, e := buildSupplyMarketModule(ctx, supplied.productAcquisitionDB, marketDependencies, supplied.pod, *workbench.authDependencies, authorizer, cfg, supplied.listings > 0 || supplied.privateDraftTrials > 0 || supplied.controlledLocalDrafts > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		if e != nil {
			return nil, fmt.Errorf("build current supply market: %w", e)
		}
		modules = append(modules, module)
		marketRuntime = &module
	}
	if supplied.productAgent != nil {
		agentConfig := *supplied.productAgent
		agentConfig.TextLogger = logrus.NewEntry(logger).WithField("component", "governed-text")
		agentConfig.Knowledge = supplied.knowledge
		agentConfig.PointAccountingDB = supplied.commercialOwnerDB
		agentModule, agentErr := buildProductAgentModule(ctx, supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, agentConfig, cfg)
		if agentErr != nil {
			return nil, fmt.Errorf("build current product agent: %w", agentErr)
		}
		if planCollections != nil {
			m := agentModule.(productAgentModule)
			m.application.ownProducts = planCollections
			if m.application.content != nil {
				m.application.content.ownProducts = planCollections
			}
			m.routes = append(m.routes, ownContentAgentRoutes(m.application.content)...)
			agentModule = m
		}
		modules = append(modules, agentModule)
		modelPointRecovery = agentModule.(productAgentModule).recoverPoints
		productRuntime = agentModule.(productAgentModule).application
		if op := productRuntime.config.TitlePilotOperator; op != nil {
			handler, err := productRuntime.titlePilotOperatorHandler(ctx, *workbench.authDependencies)
			if err != nil {
				return nil, fmt.Errorf("build title pilot operator: %w", err)
			}
			op.Register(handler)
		}
	}
	var diagnosisRuntime *shopDiagnosisApplication
	if cockpitReads != nil {
		var e error
		diagnosisRuntime, e = buildShopDiagnosisApplication(ctx, productRuntime, cockpitReads, cockpitBind, supplied.agentConfigurationDB, workbench.authDependencies.organizationResolver, authorizer)
		if e != nil {
			return nil, fmt.Errorf("build current shop diagnosis: %w", e)
		}
		modules = append(modules, shopDiagnosisModule{app: diagnosisRuntime})
	}
	var researchRuntime *marketResearchApplication
	var supplierReviewReady bool
	var researchAssessmentsReady bool
	var selectionRuntime *productSelectionApplication
	var intakeRuntime *ownIntakeApplication
	if planCollections != nil {
		var e error
		selectionRuntime, e = buildProductSelectionApplication(ctx, productRuntime, planCollections, supplied.agentConfigurationDB, workbench.authDependencies.organizationResolver, authorizer)
		if e != nil {
			return nil, fmt.Errorf("build current product selection: %w", e)
		}
		// Reuse the admitted Collection/Catalog pool, not the Agent execution pool.
		selectionRuntime.catalog, e = catalogstore.NewBoundedSnapshotReader(supplied.productAcquisitionDB, sourcing.MaxEncodedSnapshotBytes)
		if e != nil {
			return nil, fmt.Errorf("build selection listing advice reader: %w", e)
		}
		modules = append(modules, productSelectionModule{app: selectionRuntime})
		intakeRuntime, e = buildCurrentOwnIntake(productRuntime, supplied.collectionSourceMedia, workbench.authDependencies.organizationResolver, authorizer)
		if e != nil {
			return nil, fmt.Errorf("build current own product intake: %w", e)
		}
		if intakeRuntime != nil {
			productRuntime.ownIntake = intakeRuntime
			modules = append(modules, ownIntakeModule{app: intakeRuntime})
		}
	}
	if supplied.walmartReuseDrafts && (supplied.listings != 1 || supplied.listing == nil || supplied.listing.shopifyPreviewOnly ||
		supplied.productCollections != 1 || supplied.productAcquisitionDB == nil || supplied.storeCenterDB == nil ||
		supplied.controlledLocalDraft != nil || supplied.privateDraftTrials > 0) {
		return nil, fmt.Errorf("Walmart reuse drafts require the normal Supply Chain and Collection composition")
	}
	var listingOriginalMedia *collectionSourceMediaDependencies
	if supplied.listing != nil {
		listingDependencies := *supplied.listing
		listingDependencies.walmartReuseDrafts = supplied.walmartReuseDrafts
		if media := supplied.collectionSourceMedia; !listingDependencies.shopifyPreviewOnly && supplied.officialStoreApplications.ShopifyConfigured() && media != nil && media.Storage != nil {
			listingDependencies.shopifyManualImages = media.readApprovedManualMedia
			listingDependencies.uploadedOriginals = media
			listingOriginalMedia = media
		}
		if supplied.officialStoreApplications.ShopifyConfigured() && !storeCapabilities.ShopifyLifecycle &&
			supplied.fullImages != nil && supplied.fullImages.WorkerConfig != nil && cfg.ImageAgent.Generation.Enabled {
			apiArtifacts := cfg.ImageAgent.ArtifactStore
			workerArtifacts := supplied.fullImages.WorkerConfig.ImageAgent.ArtifactStore
			if apiArtifacts.IsolatedTrialGeneratedURLs && workerArtifacts.IsolatedTrialGeneratedURLs &&
				apiArtifacts.PublicBase == workerArtifacts.PublicBase && apiArtifacts.S3.Bucket == workerArtifacts.S3.Bucket {
				reader, err := imageworker.NewImageSetMaterialReader(supplied.fullImages.WorkerConfig)
				if err != nil {
					return nil, fmt.Errorf("build isolated Shopify generated image reader: %w", err)
				}
				listingDependencies.shopifyGeneratedImages = reader.Read
			}
		}
		if supplied.controlledLocalDraft != nil {
			listingDependencies.localDraftPolicy = &supplied.controlledLocalDraft.Policy
		}
		module, e := buildListingModule(ctx, supplied.productAcquisitionDB, supplied.storeCenterDB, listingDependencies, *workbench.authDependencies, authorizer, supplied.officialStoreApplications, cfg, productRuntime, storeCapabilities, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		if e != nil {
			return nil, fmt.Errorf("build current supply chain: %w", e)
		}
		if e := supplied.restrictManualOriginalTransfers(module.app); e != nil {
			return nil, e
		}
		modules = append(modules, module)
		supplyRuntime = &module
	}
	if supplied.listing != nil && productRuntime != nil {
		materials, e := buildListingMaterialsApplication(ctx, productRuntime, supplyRuntime.app)
		if e != nil {
			return nil, fmt.Errorf("build current listing materials agent: %w", e)
		}
		productRuntime.materials = materials
		modules = append(modules, listingMaterialsModule{app: materials})
	}
	if supplied.privateDraftTrial != nil {
		// Private draft trial is intentionally separate from normal plan composition.
		module, e := buildPrivateDraftTrialModule(ctx, supplied.productAcquisitionDB, supplied.storeCenterDB, *supplied.privateDraftTrial, *workbench.authDependencies, authorizer, cfg)
		if e != nil {
			return nil, fmt.Errorf("build private draft trial: %w", e)
		}
		if e := supplied.restrictManualOriginalTransfers(module.app); e != nil {
			return nil, e
		}
		modules = append(modules, module)
		supplyRuntime = &module
	}
	var sourceMaterialsRuntime *sourceMaterialsModule
	if supplied.controlledLocalDraft != nil {
		if supplied.controlledLocalDrafts != 1 || supplied.privateDraftTrials > 0 || supplied.offlineRecords > 0 || supplied.localTrials > 0 || supplied.listingCompletionDrafts != 1 || supplied.productCollections != 1 {
			return nil, errors.New("invalid controlled local draft composition")
		}
		module, e := buildControlledLocalDraftModule(ctx, supplied.productAcquisitionDB, supplied.storeCenterDB, *supplied.controlledLocalDraft, *workbench.authDependencies, authorizer, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil)
		if e != nil {
			return nil, fmt.Errorf("build controlled local draft: %w", e)
		}
		// Keep this distinct from supplyRuntime: source/material/completion
		// owners must retain their normal independent composition and routes.
		modules = append(modules, module)
	}
	if supplied.sourceMaterials > 0 {
		var full *listingapp.Application
		if supplyRuntime != nil {
			full = supplyRuntime.app
		}
		module, e := buildSourceMaterialsModule(ctx, supplied.productAcquisitionDB, supplied.sourceMaterialDB, *workbench.authDependencies, authorizer, planCollections, full)
		if e != nil {
			return nil, fmt.Errorf("compose current source materials: %w", e)
		}
		if e := supplied.restrictManualOriginalTransfers(module.app); e != nil {
			return nil, e
		}
		modules = append(modules, module)
		sourceMaterialsRuntime = &module
	}
	var completionRuntime *completionDraftModule
	if supplied.listingCompletionDrafts > 0 {
		var full *listingapp.Application
		if supplyRuntime != nil {
			full = supplyRuntime.app
		} else if sourceMaterialsRuntime != nil {
			full = sourceMaterialsRuntime.app
		}
		module, e := composeCompletionDrafts(ctx, supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, planCollections, full)
		if e != nil {
			return nil, fmt.Errorf("compose current completion drafts: %w", e)
		}
		if e := supplied.restrictManualOriginalTransfers(module.app); e != nil {
			return nil, e
		}
		modules = append(modules, module)
		completionRuntime = &module
	}
	if supplied.acquisitionPlans > 0 {
		if acquisitionModuleIndex < 0 {
			return nil, sourcing.ErrAcquisitionUnavailable
		}
		module, ok := modules[acquisitionModuleIndex].(productAcquisitionModule)
		if !ok {
			return nil, sourcing.ErrAcquisitionUnavailable
		}
		var full *listingapp.Application
		if supplyRuntime != nil {
			full = supplyRuntime.app
		} else if completionRuntime != nil {
			full = completionRuntime.app
		} else if sourceMaterialsRuntime != nil {
			full = sourceMaterialsRuntime.app
		}
		module, e := composeAcquisitionPlans(ctx, module, supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, planCollections, full, supplied.researchManualOriginal)
		if e != nil {
			return nil, fmt.Errorf("compose current acquisition plans: %w", e)
		}
		modules[acquisitionModuleIndex] = module
	}
	var offlineReader record.Reader
	if supplied.offlineRecords > 0 {
		module, err := buildOfflineRecords(ctx, supplied.productAcquisitionDB, supplied.offlineRecordAssets, supplied.storeCenterDB, *workbench.authDependencies, authorizer, planCollections)
		if err != nil {
			return nil, fmt.Errorf("build offline SHEIN records: %w", err)
		}
		offlineReader = module.app
		modules = append(modules, module)
	}
	if supplied.reportCenterDB != nil {
		var targetReader *listingapp.Application
		if supplied.sheinTargetReportSources > 0 && supplyRuntime != nil {
			targetReader = supplyRuntime.app
		}
		module, err := buildReportCenter(ctx, supplied.reportCenterDB, *workbench.authDependencies, authorizer, productRuntime, targetReader, offlineReader)
		if err != nil {
			return nil, fmt.Errorf("build current report center: %w", err)
		}
		dailyReportService = module.(reportCenterModule).service
		dailyReports = buildCurrentDailyReports(ctx, cfg, workbench.authDependencies.organizationResolver, authorizer, supplied.storeCenterDB, supplied.reportCenterDB, cockpitReads != nil, dailyReportService, savedObservations, supplied.officialStoreApplications)
		modules = append(modules, module)
	}
	var modePrivateDeliveries privateModeDeliveryReader
	if supplied.agentCustomizations > 0 {
		m, err := buildAgentCustomizationModule(ctx, supplied.agentCustomizationDB, privateDraftInspector(supplyRuntime))
		if err != nil {
			return nil, fmt.Errorf("build current agent customization: %w", err)
		}
		var ok bool
		modePrivateDeliveries, ok = m.(agentCustomizationModule).handler.Service.(privateModeDeliveryReader)
		if !ok {
			return nil, agentconfig.ErrUnavailable
		}
		modules = append(modules, m)
	}
	if supplied.agentConfigurationDB != nil {
		if supplied.fullImages != nil {
			if cfg.ImageAgent.Generation.Enabled && (supplied.fullImages.Worker == nil || supplied.fullImages.Client == nil) {
				return nil, imageagent.ErrCommandBlocked
			}
			products, live, e := buildFullImageProducts(supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, cfg)
			if e != nil {
				return nil, fmt.Errorf("build full image Product context: %w", e)
			}
			var imagePreparationSources *preparation.SourceSelector
			if completionRuntime != nil && completionRuntime.app != nil {
				imagePreparationSources = completionRuntime.app.Sources
			}
			var confirmedCopy imageagent.ImageTextReviewReader
			if productRuntime != nil && productRuntime.content != nil {
				confirmedCopy = imageTextReviewReader{content: productRuntime.content}
			}
			policies := supplied.fullImages.CurrentImagePolicies
			if cfg.ImageAgent.Generation.PlatformDefaultProductImage {
				if supplied.modelRoutePricing == nil || supplied.modelRoutePricing.PlatformChannels == nil || supplied.modelRoutePricing.PlatformChannels.Service == nil || policies == nil {
					return nil, errors.New("platform product image default requires the platform model owner")
				}
				service := supplied.modelRoutePricing.PlatformChannels.Service
				policies = productImagePolicies{SharedCategoryReader: policies, ProductImageDefaultReader: service, PlatformGRSaiProductImageReader: service, autoFill: service}
			}
			full, dependencies, e := buildFullImageApplication(ctx, supplied.productAcquisitionDB, supplied.imageAgentDB, supplied.fullImages.WorkerDB, supplied.agentConfigurationDB, supplied.commercialOwnerDB, supplied.fullImages.AssetDB, supplied.imageAgentWorkflows, products, live, supplyRuntime, imagePreparationSources, cfg, supplied.fullImages.WorkerConfig, planCollections, logger, policies, supplied.fullImages.ChannelCredentials, confirmedCopy, supplied.collectionSourceMedia)
			if e != nil {
				return nil, fmt.Errorf("build full image application: %w", e)
			}
			if cfg.ImageAgent.Generation.Enabled {
				if cfg.ImageAgent.Generation.PlatformImageActualUsageDebit {
					queue, e := imagetemporal.NewProductImagePlanningClient(supplied.fullImages.Client)
					if e != nil {
						return nil, fmt.Errorf("build product image planning worker: %w", e)
					}
					full.autonomous.planningWorkerQueue = queue
					dependencies.ProductImagePlanning = full.autonomous.processWorkerImagePlanning
				}
				worker, e := appruntime.NewOrganizationImageSetWorker(supplied.fullImages.Client, dependencies)
				if e != nil {
					return nil, e
				}
				*supplied.fullImages.Worker = worker
			}

			imageRuntime = full
			modules = append(modules, fullImageModule{ownProduct: planCollections != nil, application: full, bind: (productReviewCapabilityBinder{now: time.Now}).Bind})
		}
		var analysisSupply *listingapp.Application
		if completionRuntime != nil {
			analysisSupply = completionRuntime.app
		} else if sourceMaterialsRuntime != nil {
			analysisSupply = sourceMaterialsRuntime.app
		} else if supplyRuntime != nil {
			analysisSupply = supplyRuntime.app
		}
		analysis, e := buildImageAnalysisApplication(productRuntime, analysisSupply, supplied.fullImages, supplied.collectionSourceMedia)
		if e != nil {
			return nil, fmt.Errorf("build image analysis: %w", e)
		}
		if analysis != nil {
			configureImageAnalysisOrigin(analysis, supplied.productAcquisitionDB, supplied.imageAgentDB, cfg)
			imageAnalysisRuntime = analysis
			modules = append(modules, imageAnalysisModule{app: analysis})
		}
	}
	var workbenchSkillService *skill.Service
	var workbenchSkillRepo *skillstore.Store
	var workbenchSkillAccess *skillauth.Authorizer
	if supplied.agentConfigurationDB != nil {
		access, e := skillauth.New(workbench.authDependencies.organizationResolver, authorizer)
		if e != nil {
			return nil, e
		}
		h := &skillhttp.Handler{Bind: access.Bind}
		// Optional capability: verification performs no DDL. An uninstalled
		// Skill schema reports unavailable without changing existing Agent paths.
		if skillstore.VerifySchema(ctx, supplied.agentConfigurationDB) == nil {
			repo, e := skillstore.New(supplied.agentConfigurationDB)
			if e != nil {
				return nil, e
			}
			prepareOfficialSkills(ctx, repo, logger)
			h.Service, e = skill.NewService(repo, access.Resolve)
			if e != nil {
				return nil, e
			}
			workbenchSkillService, workbenchSkillRepo, workbenchSkillAccess = h.Service, repo, access
			h.ImageService, e = skill.NewService(repo, access.ResolveImage)
			if e != nil {
				return nil, e
			}
			h.Policy, e = configstore.New(supplied.agentConfigurationDB)
			if e != nil {
				return nil, e
			}
		}
		modules = append(modules, skillhttp.Module{Handler: h})
	}
	var projectChat *aiWorkbenchApplication
	var standaloneOriginalPreview bool
	if cfg.ImageAgent.Generation.PlatformImageActualUsageDebit && supplied.aiWorkbench == nil {
		return nil, fmt.Errorf("actual image usage debit requires the full image task entry")
	}
	if supplied.aiWorkbench != nil {
		chatConfig := *supplied.aiWorkbench
		chatConfig.resolver, chatConfig.authorizer = workbench.authDependencies.organizationResolver, authorizer
		chatConfig.ScheduleSourceDB = supplied.productAcquisitionDB
		chatConfig.listingReferences = supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil
		if chatConfig.StoreRouteChoiceRuntime != nil {
			chatConfig.storeRouteChoiceAccountingDB = supplied.commercialOwnerDB
		}
		if chatConfig.DynamicCommerceGoal != nil {
			if supplied.agentConfigurationDB != chatConfig.DynamicCommerceGoal.RunDB || supplied.productAgent != nil {
				return nil, errors.New("dynamic commerce requires the original Run owner without Product Agent execution")
			}
			chatConfig.dynamicCommerceAccountingDB = supplied.commercialOwnerDB
		}
		module, e := buildAIWorkbenchModule(ctx, chatConfig, productRuntime)
		if e != nil {
			return nil, fmt.Errorf("build AI Workbench: %w", e)
		}
		modules = append(modules, module)
		projectChat = module.(aiWorkbenchModule).application
		if (chatConfig.DynamicCommerceGoal != nil || chatConfig.RetainedFullDynamicCommerceGoal) && planCollections != nil && workstore.VerifyOwnIntakes(ctx, chatConfig.DB) == nil {
			projectChat.nativeOwnIntake = planCollections
		}
		if chatConfig.OwnProductIntakeEnabled && supplied.collectionSourceMedia != nil && planCollections != nil &&
			workstore.VerifyOwnIntakes(ctx, chatConfig.DB) == nil {
			projectChat.ownIntake = planCollections
			if chatConfig.intakeProposal != nil || chatConfig.OwnProductAnalysis != nil {
				readSource, e := supplied.collectionSourceMedia.ownIntakeReader(workbench.authDependencies.organizationResolver, authorizer)
				if e != nil {
					return nil, e
				}
				if chatConfig.OwnProductAnalysis != nil {
					if chatConfig.intakeProposal != nil {
						return nil, errors.New("conflicting Chat new product runtime")
					}
					// A missing trial dependency leaves manual intake available.
					if e = projectChat.installOwnProductAnalysis(ctx, productRuntime, &chatConfig, readSource); e != nil {
						logger.WithError(e).Warn("Chat new product trial is unavailable")
					}
				} else if e = projectChat.installIntakeProposal(chatConfig.intakeProposal, readSource); e != nil {
					return nil, e
				}
			}
		}
		if chatConfig.StoreRouteChoiceRuntime != nil {
			modelPointRecovery = projectChat.storeRoute.Gateway.(*workbenchStoreRouter).points.RecoverDue
		}
		// Native commerce is usage-only; it does not own platform recovery.
		if imageRuntime != nil && projectChat.store != nil && projectChat.ownIntake != nil && projectChat.proposals != nil {
			imageRuntime.verifyChatGallery = projectChat.verifyChatGallery
		}
		if cfg.ImageAgent.ChatGalleryDeliveryEnabled && supplyRuntime != nil && supplied.fullImages != nil {
			if e = projectChat.attachChatGallery(ctx, supplied.fullImages.AssetDB, imageRuntime, planCollections, supplyRuntime.app.Preparations); e != nil {
				logger.WithError(e).Warn("Chat product gallery delivery is not ready")
			} else {
				projectChat.galleryStoryboardEnabled = cfg.ImageAgent.ChatGalleryStoryboardEnabled
			}
		}
		if imageRuntime != nil && imageRuntime.delivery != nil && projectChat.store != nil && !projectChat.conversationOnly && projectChat.store.CanReadImageTasks(ctx) {
			projectChat.imageRuntime = imageRuntime
			imageRuntime.imageTasks = projectChat
			imageRuntime.deliveryTaskStartEnabled = cfg.ImageAgent.DeliveryTaskStartEnabled
		}
		if cfg.ImageAgent.Generation.PlatformImageActualUsageDebit {
			if supplied.fullImages == nil || imageRuntime == nil || imageRuntime.imageTasks != projectChat || !imageRuntime.deliveryTaskStartEnabled {
				return nil, fmt.Errorf("actual image usage debit requires the full image task entry")
			}
			if e = imageRuntime.autonomous.enableDirectPlanning(ctx, supplied.fullImages.SharedImagePlanningPolicy); e != nil {
				return nil, fmt.Errorf("actual image usage debit: %w", e)
			}
		}
		if imageRuntime != nil && supplied.fullImages != nil {
			if e = modelPricing.attachImagePurposeAccess(imageRuntime, supplied.fullImages.CurrentImagePolicies); e != nil {
				return nil, fmt.Errorf("enterprise image purpose consumer: %w", e)
			}
		}
		if supplyRuntime != nil {
			projectChat.attachMessageListings(ctx, chatConfig.DB, planCollections, supplyRuntime.app)
			projectChat.attachMessageListingContentImages(imageRuntime)
			preview, err := projectChat.composeGoalOriginals(supplied.productAcquisitionDB, listingOriginalMedia, supplyRuntime.executionAuthorization, cfg.ImageAgent.RestrictedOrganization)
			if err != nil {
				return nil, fmt.Errorf("build Chat product originals: %w", err)
			}
			if preview != nil && imageRuntime == nil {
				modules = append(modules, *preview)
				standaloneOriginalPreview = true
			}
		}
		if e := projectChat.attachSkillAuthoring(ctx, workbenchSkillService, workbenchSkillRepo, workbenchSkillAccess); e != nil {
			return nil, fmt.Errorf("build Chat skill authoring: %w", e)
		}
		projectChat.attachDailyReports(ctx, dailyReports)
		if supplied.storeCenterDB != nil {
			stores, e := storecenter.NewMemberScopedStoreRepository(supplied.storeCenterDB, currentStoreMemberAuthorizer{authorizer: authorizer})
			if e != nil {
				return nil, e
			}
			stores = stores.WithShopifyLifecycle(storeCapabilities.ShopifyLifecycle)
			projectChat.attachStoreScopes(stores)
			var chatConnections *storeapp.OfficialConnections
			if supplied.officialStoreApplications == nil {
				chatConnections, e = storeapp.NewUnconfiguredOfficialConnections(stores)
			} else {
				chatConnections, e = storeapp.NewOfficialConnections(stores, supplied.officialStoreApplications)
			}
			if e != nil {
				return nil, e
			}
			projectChat.attachStoreConnectionScope(stores, chatConnections)
			catalog, e := storecenter.NewCatalog(supplied.storeCenterDB, currentStoreMemberAuthorizer{authorizer: authorizer}, nil)
			if e != nil {
				return nil, e
			}
			projectChat.attachStoreOverview(catalog)
			if projectChat.schedules != nil && projectChat.agent != nil {
				executionStores, e := storecenter.NewMemberScopedStoreRepository(supplied.storeCenterDB, scheduledStoreMemberAuthorizer{app: projectChat})
				if e != nil {
					return nil, e
				}
				executionStores = executionStores.WithShopifyLifecycle(storeCapabilities.ShopifyLifecycle)
				var scheduledConnections *storeapp.OfficialConnections
				if supplied.officialStoreApplications == nil {
					scheduledConnections, e = storeapp.NewUnconfiguredOfficialConnections(executionStores)
				} else {
					scheduledConnections, e = storeapp.NewOfficialConnections(executionStores, supplied.officialStoreApplications)
				}
				if e != nil {
					return nil, e
				}
				projectChat.scopes.scheduledConnectionRead = readStoreConnection(executionStores, scheduledConnections)
				projectChat.scopes.scheduledStoreRead = func(ctx context.Context, org, id string) (aiworkbench.StoreScopeFacts, error) {
					s, err := executionStores.Get(ctx, org, id)
					if err != nil {
						return aiworkbench.StoreScopeFacts{}, err
					}
					return aiworkbench.StoreScopeFacts{ID: s.ID(), Name: s.Name(), Platform: string(s.Platform()), Region: s.Region(), Version: uint64(s.Version())}, nil
				}
			}
		}
		if workbench.handler != nil {
			workbench.handler.SetAIWorkbenchAvailable(true)
			workbench.handler.SetImageDeliveryTasksAvailable(projectChat.imageRuntime != nil)
			workbench.handler.SetAIWorkbenchAdmission(module.(aiWorkbenchModule).AdmittedOrganization)
			workbench.handler.SetAIWorkbenchGeneralComposeAvailable(module.(aiWorkbenchModule).GeneralComposeAvailable)
			workbench.handler.SetAIWorkbenchCommerceRouteState(module.(aiWorkbenchModule).CommerceRouteState)
			workbench.handler.SetAIWorkbenchPlanningReadiness(module.(aiWorkbenchModule).PlanningReadiness)
			workbench.handler.SetAIWorkbenchStoreRouteReadiness(module.(aiWorkbenchModule).StoreRouteReadiness)
			workbench.handler.SetAIWorkbenchStoreChoiceSelected(module.(aiWorkbenchModule).StoreChoiceSelected)
			workbench.handler.SetAIWorkbenchChatIntentReadiness(module.(aiWorkbenchModule).ChatIntentReadiness)
			workbench.handler.SetAIWorkbenchChatTurnsReady(module.(aiWorkbenchModule).ChatTurnsReady)
			workbench.handler.SetAIWorkbenchTitleReadiness(module.(aiWorkbenchModule).TitleReadiness)
			workbench.handler.SetAIWorkbenchExecution(module.(aiWorkbenchModule).ExecutionKind(), module.(aiWorkbenchModule).ExecutionReadiness)
		}
	}
	if supplied.aiWorkbench != nil && supplied.aiWorkbench.CommerceGoals != nil && (supplied.projectCenterDB == nil || supplied.marketResearchDB == nil) {
		return nil, errors.New("commerce goals require project and research owners")
	}
	if supplied.projectCenterDB != nil {
		for _, other := range []*gorm.DB{sourceAccountDB, supplied.commercialOwnerDB, supplied.storeCenterDB, supplied.productAcquisitionDB, supplied.agentCustomizationDB} {
			if other == supplied.projectCenterDB {
				return nil, errors.New("project center requires its own pool")
			}
		}
		if supplied.aiWorkbench != nil && supplied.aiWorkbench.DB == supplied.projectCenterDB {
			return nil, errors.New("project and chat pools must be distinct")
		}
		var products sourcing.PublishedAcquisitionReader
		if supplied.productAcquisitionDB != nil {
			var e error
			products, e = buildPublishedAcquisitionReader(ctx, supplied.productAcquisitionDB, cfg, *workbench.authDependencies, authorizer)
			if e != nil {
				return nil, e
			}
		}
		module, e := buildProjectCenter(ctx, supplied.projectCenterDB, *workbench.authDependencies, authorizer, projectChat, supplied.knowledge, supplied.storeCenterDB, products)
		if e != nil {
			return nil, e
		}
		modules = append(modules, module)
		if supplied.marketResearchDB != nil {
			if supplied.marketResearchDB == supplied.projectCenterDB || supplied.marketResearchDB == supplied.productAcquisitionDB || supplied.marketResearchDB == supplied.dataServices.ProductDB {
				return nil, errors.New("research requires its own restricted pool")
			}
			if e := verifySameProductDatabase(ctx, supplied.productAcquisitionDB, supplied.marketResearchDB); e != nil {
				return nil, e
			}
			researchMod, e := composeMarketResearch(ctx, supplied.marketResearchDB, module.(projectModule), planCollections, researchData, supplied.marketResearchSupplierReview)
			if e != nil {
				return nil, e
			}
			researchOwner := researchMod.(researchModule)
			if supplied.researchFixture != nil {
				if e := researchOwner.enableFixture(ctx, supplied.productAcquisitionDB, *supplied.researchFixture); e != nil {
					return nil, e
				}
			}
			if supplied.researchManualOriginal != nil {
				if e := researchOwner.enableManualOriginal(ctx, supplied.productAcquisitionDB, *supplied.researchManualOriginal); e != nil {
					return nil, e
				}
			}
			supplierReviewReady = researchOwner.service.SupplierReviewsEnabled()
			researchAssessmentsReady = researchOwner.service.AssessmentsEnabled()
			if supplied.sheinTrial != nil {
				researchOwner.trial, e = composeMarketResearchSHEINTrial(ctx, researchData, *supplied.sheinTrial, researchOwner.projects, researchOwner.handler.Bind)
				if e != nil {
					return nil, fmt.Errorf("build SHEIN trial entry: %w", e)
				}
			}
			if input := supplied.amazonFirstPage; input != nil {
				trial, e := researchData.AmazonFirstPageTrial(input.approval, researchOwner.projects.Authorize, input.send)
				if e != nil {
					return nil, fmt.Errorf("build Amazon first-page entry: %w", e)
				}
				researchOwner.amazonFirstPage = &marketResearchAmazonFirstPage{trial: trial, bind: researchOwner.handler.Bind}
			}
			modules = append(modules, researchOwner)
			researchRuntime, e = buildMarketResearchApplication(ctx, productRuntime, planCollections, researchOwner.service, supplied.agentConfigurationDB, workbench.authDependencies.organizationResolver, authorizer)
			if e != nil {
				return nil, fmt.Errorf("build current research analysis: %w", e)
			}
			modules = append(modules, marketResearchAnalysisModule{app: researchRuntime})
			if supplied.aiWorkbench != nil && (supplied.aiWorkbench.CommerceGoals != nil || supplied.aiWorkbench.CommerceDecision != nil || supplied.aiWorkbench.DynamicCommerceGoal != nil || supplied.aiWorkbench.RetainedFullDynamicCommerceGoal) {
				if projectChat == nil || researchRuntime == nil {
					return nil, errors.New("commerce goals require chat and research owners")
				}
				models := supplied.aiWorkbench.CommerceGoals
				if settings := supplied.aiWorkbench.CommerceDecision; settings != nil {
					if models != nil || projectChat.commerceRouteOwner() == nil || !settings.Valid() || settings.Task.OrganizationID != projectChat.plainReplyOrganizationID || projectChat.plan == nil || projectChat.plan.text == nil || projectChat.agent == nil || projectChat.agent.points == nil {
						return nil, errors.New("commerce decision requires existing route, invocation, resource and source owners")
					}
					models, e = NewGovernedCommerceGoalModels(settings.Task, projectChat.commerceRouteOwner(), projectChat.plan.text, configuredCommerceDestination{*settings}, projectChat.agent.points, supplied.aiWorkbench.CommercePlatformRisk)
					if e != nil {
						return nil, e
					}
				}
				if dynamic := projectChat.commerceGoalRuntime; dynamic != nil {
					if models != nil {
						return nil, errors.New("dynamic commerce cannot borrow a legacy model owner")
					}
					models, e = newDynamicCommerceGoalModels(projectChat, dynamic.routes, dynamic.executor, dynamic.usage, nil)
					if e != nil {
						return nil, e
					}
				}
				if supplied.aiWorkbench.RetainedFullDynamicCommerceGoal {
					routes := projectChat.fullCommerceRouteOwner()
					if models != nil || routes == nil || projectChat.agent.config.RunDB != supplied.agentConfigurationDB {
						return nil, errors.New("retained commerce requires the existing full Chat, Run and usage owners")
					}
					models, e = newDynamicCommerceGoalModels(projectChat, routes, projectChat.plan.text, projectChat.agent.points, nil)
					if e != nil {
						return nil, e
					}
				}
				if err := projectChat.attachCommerceGoals(models, researchOwner.projects, researchOwner.service, researchRuntime.inspector, researchRuntime.store); err != nil {
					return nil, err
				}
			}
		}

		if workbench.handler != nil {
			workbench.handler.SetProjectCenterAvailable(true)
			workbench.handler.SetProjectExecutionAvailable(projectChat != nil && projectChat.projectExecution != nil)
			workbench.handler.SetMarketResearchAvailable(supplied.marketResearchDB != nil)
		}
	}
	if supplied.agentConfigurationDB != nil {
		m, e := buildAgentConfigurationModule(ctx, supplied.agentConfigurationDB, workbench.authDependencies.organizationResolver, authorizer, supplied.knowledge, productRuntime, modePrivateDeliveries, selectionRuntime, diagnosisRuntime, researchRuntime, imageRuntime)
		if e != nil {
			return nil, fmt.Errorf("build current agent configuration: %w", e)
		}
		modules = append(modules, m)
	}

	if supplied.amazonBrowserCaptures > 1 || supplied.amazonBrowserCaptures > 0 && (supplied.productAcquisitionDB == nil || supplied.productCollections != 1) {
		return nil, errors.New("amazon capture requires Product pool and Collection capability")
	}
	if supplied.amazonBrowserCaptures == 1 {
		capabilities, _, err := collectionAcquisitionOptions([]bool{true, supplied.listings > 0 || supplied.privateDraftTrials > 0 || supplied.controlledLocalDrafts > 0, supplied.supplyMarkets > 0, supplied.pods > 0, supplied.fullImages != nil, supplied.acquisitionPlans > 0, supplied.listingCompletionDrafts > 0, supplied.offlineRecords > 0, supplied.listing != nil && supplied.listing.ShopifyChannelWindow != nil, supplied.adoptedSheinDrafts, supplied.walmartReuseDrafts, supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil})
		if err != nil {
			return nil, err
		}
		amazon, err := buildAmazonCaptureModule(ctx, supplied.productAcquisitionDB, *workbench.authDependencies, authorizer, capabilities)
		if err != nil {
			return nil, err
		}
		modules = append(modules, amazon)
	}
	if factories.buildBrowserCapture != nil {
		browser, err := factories.buildBrowserCapture(authorizer, *workbench.authDependencies)
		if err != nil {
			return nil, fmt.Errorf("build current Browser capture module: %w", err)
		}
		if browser == nil {
			return nil, errors.New("current Browser capture module unavailable")
		}
		modules = append(modules, browser)
	}
	if cfg.Referrals.Enabled {
		if supplied.referralDB == nil {
			return nil, errors.New("referrals dependencies unavailable")
		}
		module, err := buildReferralHTTPModule(ctx, supplied.referralDB, cfg, personalKYC)
		if err != nil {
			return nil, err
		}
		modules = append(modules, module)
		if referralModule, ok := module.(referralHTTPModule); ok && referralModule.economics != nil {
			referralMaturity = referralModule.economics.Mature
		}
	} else if supplied.referralDB != nil {
		return nil, errors.New("disabled referrals must not receive a pool")
	}
	if factories.buildAccountAudit != nil {
		var audit modulecontract.Module
		var auditErr error
		var membershipDB *gorm.DB
		if supplied.membership != nil {
			membershipDB = supplied.membership.ReceiptDB
		}
		audit, auditErr = factories.buildAccountAudit(sourceAccountDB, membershipDB, supplied.commercialOwnerDB, auditSources, authorizer)

		if auditErr != nil {
			return nil, fmt.Errorf("build current account audit module: %w", auditErr)
		}
		if audit == nil || reflect.ValueOf(audit).Kind() == reflect.Ptr && reflect.ValueOf(audit).IsNil() {
			return nil, errors.New("current account audit module unavailable")
		}
		modules = append(modules, audit)
	}
	if factories.buildMembership != nil {
		membership, err := factories.buildMembership(ctx, authorizer, *workbench.authDependencies)
		if err != nil {
			return nil, fmt.Errorf("build current membership module: %w", err)
		}
		if membership == nil {
			return nil, errors.New("current membership module unavailable")
		}
		modules = append(modules, membership)
	}
	includeAccountAllocation := false
	includeMemberPoints := factories.buildMemberPointLimits != nil && supplied.membership != nil && supplied.commercialOwnerDB != nil
	if includeMemberPoints {
		points, err := factories.buildMemberPointLimits(ctx, cfg, supplied.commercialOwnerDB, *supplied.membership, authorizer)
		if err != nil {
			return nil, fmt.Errorf("build member AI point limits: %w", err)
		}
		if points == nil {
			return nil, errors.New("member AI point limits unavailable")
		}
		modules = append(modules, points)
	}
	includeMemberResources := factories.buildMemberResources != nil && supplied.membership != nil && supplied.commercialOwnerDB != nil
	if includeMemberResources {
		resources, err := factories.buildMemberResources(ctx, cfg, supplied.commercialOwnerDB, supplied.storeCenterDB, *supplied.membership, authorizer)
		if err != nil {
			return nil, fmt.Errorf("build member resources: %w", err)
		}
		if resources == nil {
			return nil, errors.New("member resources unavailable")
		}
		modules = append(modules, resources)
	}
	if supplied.notifications > 0 {
		notifications, err := buildNotificationModule(ctx, supplied.notificationDB, cfg, authorizer, modules, supplied)
		if err != nil {
			return nil, err
		}
		modules = append(modules, notifications)
	}
	if supplied.browserKernels > 0 {
		module, err := buildBrowserKernelModule(ctx, sourceAccountDB, supplied)
		if err != nil {
			return nil, err
		}
		modules = append(modules, module)
		if workbench.handler != nil {
			workbench.handler.SetBrowserKernelCatalogOnly(supplied.browserKernelInventory)
		}
	}
	if usageObjects != nil {
		if supplied.storeCenterDB != nil && supplied.storeCenters > 0 {
			stores, err := storecenter.NewMemberScopedStoreRepository(supplied.storeCenterDB, currentStoreMemberAuthorizer{authorizer: authorizer})
			if err != nil {
				return nil, fmt.Errorf("build usage object store reader: %w", err)
			}
			usageObjects.store = storeUsageObjectReader(stores)
		}
		if researchData != nil {
			usageObjects.amazon = researchData.UsageProduct
		}
		if projectChat != nil {
			usageObjects.model = projectChat.usageModelDetails
			usageObjects.modelPurposes = projectChat.usageModelPurposes
			if projectChat.agent != nil {
				usageObjects.ownedModels = projectChat.ownedModelUsage
			}
		}
	}
	bundle, err := buildRuntimeBundleFromModules(cfg, modules)
	if err != nil {
		return nil, err
	}
	fullListing, privateDraftTrial := supplied.listingRouteFeatures()
	routeFeatures := currentApplicationOptionalRoutes{
		ControlledLocalDraft:  supplied.controlledLocalDrafts == 1,
		ControlledLocalWrites: supplied.controlledLocalDraft != nil && supplied.controlledLocalDraft.Policy.Enabled,

		StorageCapacity:      cfg.StorageCapacity,
		AmazonBrowserCapture: supplied.amazonBrowserCaptures == 1,
		ReportCenter:         supplied.reportCenterDB != nil,
		OfflineRecords:       supplied.offlineRecords > 0,
		OperationsCockpit:    supplied.operationsCockpits > 0,
		AgentCustomization:   supplied.agentCustomizations > 0,
		PrivateDraftTrial:    privateDraftTrial,
		ToolMarket:           supplied.toolMarket != nil,
		DataServices:         supplied.dataServices != nil,
		Ecoservices:          supplied.ecoservices != nil,
		SupplyChain:          fullListing,
		SourceMaterials:      supplied.sourceMaterials > 0,
		AcquisitionPlans:     supplied.acquisitionPlans > 0,
		CompletionDrafts:     supplied.listingCompletionDrafts > 0,
		SupplyMarket:         supplied.supplyMarkets > 0,
		POD:                  supplied.pods > 0,
		PODCatalog:           supplied.supplyMarket != nil && supplied.supplyMarket.CatalogProtection != nil,
		Collections:          supplied.productCollections > 0,
		ProductSelection:     selectionRuntime != nil,
		ShopDiagnosis:        diagnosisRuntime != nil,
		NotificationCenter:   supplied.notifications > 0,
		BrowserKernel:        supplied.browserKernels > 0,
		BrowserInventory:     supplied.browserKernelInventory,
		ZitadelSMS:           true,
		StoreCenter:          supplied.storeCenters > 0,
		TikTokShop:           supplied.officialStoreApplications.TikTokConfigured(),
		Shopify:              supplied.officialStoreApplications.ShopifyConfigured(),
		ShopifyInstall:       storeCapabilities.ShopifyStartedInstallation,
		ShopifyLifecycle:     supplied.officialStoreApplications.ShopifyLifecycleConfigured(),
		GoogleMerchant:       supplied.officialStoreApplications.GoogleMerchantConfigured(),
		StoreObservations:    supplied.storeObservations > 0,
		ObservationHistory:   historyOnly,
		Fulfillment:          supplied.fulfillments == 1,
		LocalTrial:           supplied.localTrials > 0,
		Knowledge:            supplied.knowledgeServices > 0,
		OfficialKnowledge:    cfg.Workbench.Enabled,
		AcquisitionImage:     factories.buildAcquisitionImage != nil,
		OriginalPreview:      standaloneOriginalPreview,
		FullImageSet:         imageRuntime != nil,
		ImageAnalysis:        imageAnalysisRuntime != nil,
		OwnIntake:            intakeRuntime != nil,
		ProductAgent:         supplied.productAgent != nil,
		ContentTitleOnly:     supplied.productAgent != nil && supplied.productAgent.ContentTitleOnly,
		ContentOnly:          supplied.productAgent != nil && supplied.productAgent.ContentOnly && supplied.productAgent.contentRoutesOnly(),
		AIWorkbench:          supplied.aiWorkbench != nil,
		ShopTitleReceipts:    projectChat != nil && projectChat.shopTitleReceipts,
		ProjectCenter:        supplied.projectCenterDB != nil,
		MarketResearch:       supplied.marketResearchDB != nil,
		ResearchFixture:      supplied.researchFixture != nil,
		SupplierReview:       supplierReviewReady,
		ResearchAssessments:  researchAssessmentsReady,
		SHEINTrial:           supplied.sheinTrial != nil,
		AmazonFirstPage:      supplied.amazonFirstPage != nil,
		AgentConfiguration:   supplied.agentConfigurationDB != nil,
		ModelRoutePricing:    supplied.modelRoutePricing != nil,
		MemberPoints:         includeMemberPoints,
		MemberResources:      includeMemberResources,
		Resources:            includeResources,
		OwnedModelUsage:      includeResources && usageObjects != nil && usageObjects.ownedModels != nil,
		SubjectVerification:  factories.buildSubjectVerification != nil,

		AmazonStoreAuthorization:  supplied.amazonStoreAuthorization != nil,
		ResearchPaginationFixture: supplied.researchFixture != nil && supplied.researchFixture.PaginationEnabled,
	}
	routeFeatures.ShopifyMediaTrial = supplied.shopifyMediaTrial
	if err := validateCurrentApplicationRoutesInternal(bundle.routes, factories.buildAccountAudit != nil, factories.buildAcquisition != nil, cfg.Referrals.Enabled, factories.buildMembership != nil, includeAccountProfile, includeAccountAllocation, factories.buildBrowserCapture != nil, routeFeatures); err != nil {
		return nil, err
	}
	// Availability is published only after admission verifies the storage
	// routes and their live enterprise read boundary on the mounted bundle.
	if workbench.handler != nil {
		workbench.handler.SetStorageCapacityAvailable(cfg.StorageCapacity)
	}
	if supplied.shopifyMediaTrial {
		return buildCurrentApplicationHTTPServer(shopifyMediaTrialRoutes(bundle.routes), *workbench.authDependencies), nil
	}
	if supplied.listing != nil && supplied.listing.shopifyPreviewOnly {
		return buildCurrentApplicationHTTPServer(shopifyDraftPreviewRoutes(bundle.routes), *workbench.authDependencies), nil
	}
	if supplied.shopifyPairingTrial {
		return buildCurrentApplicationHTTPServer(shopifyPairingTrialRoutes(bundle.routes), *workbench.authDependencies), nil
	}
	server := buildCurrentApplicationHTTPServer(bundle.routes, *workbench.authDependencies)
	if storeCapabilities.ShopifyStartedInstallation {
		expiry, ok := storeCatalogModule.(interface{ ExpireStartedShopifyInstallations(context.Context) error })
		if !ok {
			return nil, errors.New("Shopify-started installation proof expiry unavailable")
		}
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		startCommercialRecoveryLoop(runtimeContext, server, expiry.ExpireStartedShopifyInstallations, time.Minute, "Shopify installation proof expiry", logger)
	}
	if storeCapabilities.ShopifyLifecycle {
		recovery, ok := storeCatalogModule.(interface{ ReconcileShopifyLifecycle(context.Context) error })
		if !ok {
			return nil, errors.New("Shopify lifecycle recovery unavailable")
		}
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		startCommercialRecoveryLoop(runtimeContext, server, recovery.ReconcileShopifyLifecycle, time.Minute, "Shopify authorization notifications", logger)
	}
	if projectChat != nil && projectChat.schedules != nil {
		stopWorker, err := projectChat.schedules.Start(projectChat)
		if err != nil || stopWorker == nil {
			return nil, fmt.Errorf("start Workbench scheduled worker: %w", errors.Join(aiworkbench.ErrUnavailable, err))
		}
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		stopRecovery := startCommercialRecoveryLoop(runtimeContext, server, projectChat.recoverScheduledPlans, scheduledRecoveryInterval, "workbench scheduled execution", logger)
		// HTTP shutdown and runtime cleanup share one stop that waits for recovery.
		stop := sync.OnceFunc(func() {
			stopRecovery()
			stopWorker()
		})
		if projectChat.scheduleStop != nil {
			*projectChat.scheduleStop = stop
		}
		server.RegisterOnShutdown(stop)
	}
	if ecoservicesRecovery != nil {
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		startCommercialRecoveryLoop(runtimeContext, server, ecoservicesRecovery, 15*time.Second, "ecoservices original commands", logger)
	}
	supplied.installListingWorker(supplyRuntime)
	if marketRuntime != nil && supplied.pod != nil {
		*supplied.pod.Worker = marketRuntime.worker
	}
	if resourceRecovery != nil || topUpRecovery != nil {
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		recoveryContext, cancel := context.WithCancel(runtimeContext)
		server.RegisterOnShutdown(cancel)
		stopResources := startCommercialRecoveryLoop(recoveryContext, server, resourceRecovery, 30*time.Second, "resource purchase", logger)
		stopTopUps := startCommercialRecoveryLoop(recoveryContext, server, topUpRecovery, 30*time.Second, "wallet top-up", logger)
		if supplied.billingRecoveryStop != nil {
			*supplied.billingRecoveryStop = func() {
				cancel()
				stopResources()
				stopTopUps()
			}
		}
	}
	if referralMaturity != nil {
		stop := startReferralMaturityLoop(server, referralMaturity, time.Hour, logger)
		if supplied.referralMaturityStop != nil {
			*supplied.referralMaturityStop = stop
		}
	}
	if consumerCharges != nil || modelPointRecovery != nil {
		runtimeContext := supplied.runtimeContext
		if runtimeContext == nil {
			runtimeContext = context.Background()
		}
		stop := startCommercialRecoveryLoop(runtimeContext, server, func(ctx context.Context) error {
			var failures []error
			if consumerCharges != nil {
				_, err := consumerCharges.RecoverDue(ctx)
				failures = append(failures, err)
			}
			if modelPointRecovery != nil {
				_, err := modelPointRecovery(ctx)
				failures = append(failures, err)
			}
			return errors.Join(failures...)
		}, 30*time.Second, "resource consumers", logger)
		if supplied.resourceConsumerRecoveryStop != nil {
			*supplied.resourceConsumerRecoveryStop = stop
		}
	}
	return server, nil
}

type currentApplicationOptionalRoutes struct {
	ControlledLocalDraft  bool
	ControlledLocalWrites bool

	Fulfillment          bool
	StorageCapacity      bool
	AmazonBrowserCapture bool
	DataServices         bool
	ReportCenter         bool
	OfflineRecords       bool
	SupplyMarket         bool
	POD                  bool
	PODCatalog           bool
	OperationsCockpit    bool
	PrivateDraftTrial    bool
	AgentCustomization   bool
	ToolMarket           bool
	Ecoservices          bool
	SupplyChain          bool
	SourceMaterials      bool
	AcquisitionPlans     bool
	CompletionDrafts     bool
	Collections          bool
	ProductSelection     bool
	ShopDiagnosis        bool
	NotificationCenter   bool
	BrowserKernel        bool
	BrowserInventory     bool
	AgentConfiguration   bool
	ModelRoutePricing    bool
	Knowledge            bool
	OfficialKnowledge    bool
	StoreCenter          bool
	TikTokShop           bool
	Shopify              bool
	ShopifyInstall       bool
	ShopifyLifecycle     bool
	ShopifyMediaTrial    bool
	GoogleMerchant       bool
	StoreObservations    bool
	ObservationHistory   bool
	LocalTrial           bool
	Resources            bool
	OwnedModelUsage      bool
	ZitadelSMS           bool
	SubjectVerification  bool
	AcquisitionImage     bool
	OriginalPreview      bool
	FullImageSet         bool
	ImageAnalysis        bool
	OwnIntake            bool
	ProductAgent         bool
	ContentTitleOnly     bool
	ContentOnly          bool
	AIWorkbench          bool
	ShopTitleReceipts    bool
	ProjectCenter        bool
	MarketResearch       bool
	ResearchFixture      bool
	SupplierReview       bool
	ResearchAssessments  bool
	SHEINTrial           bool
	AmazonFirstPage      bool
	MemberPoints         bool
	MemberResources      bool

	AmazonStoreAuthorization  bool
	ResearchPaginationFixture bool
}

func validateCurrentApplicationRoutesInternal(routes []httproute.Descriptor, includeAudit, includeAcquisition, includeReferrals, includeMembership, includeAccountProfile, includeAllocation, includeBrowser bool, optional currentApplicationOptionalRoutes) error {
	if optional.ShopTitleReceipts && !optional.AIWorkbench {
		return errors.New("Shopify title receipts require AI Workbench")
	}
	workbenchDescriptors := aiWorkbenchRouteDescriptors(nil, optional.ShopTitleReceipts)
	if optional.OwnedModelUsage && !optional.Resources {
		return errors.New("owned model usage requires commercial resources")
	}
	if optional.ResearchAssessments && !optional.MarketResearch {
		return errors.New("research assessment routes require market research")
	}
	if optional.ResearchPaginationFixture && !optional.ResearchFixture {
		return errors.New("pagination fixture requires the local research fixture")
	}
	if optional.SHEINTrial && !optional.MarketResearch {
		return errors.New("SHEIN trial routes require market research")
	}
	if optional.AmazonFirstPage && (!optional.MarketResearch || !optional.DataServices) {
		return errors.New("Amazon first-page trial requires market research and data services")
	}
	if (optional.ContentTitleOnly || optional.ContentOnly) && !optional.ProductAgent {
		return errors.New("title-only routes require the current product agent")
	}
	if optional.PrivateDraftTrial && (optional.SupplyMarket || optional.POD || optional.PODCatalog) {
		return errors.New("private draft trial excludes market/POD services")
	}
	admitted := append([]currentApplicationRoute(nil), currentWorkbenchApplicationRoutes...)
	fulfillmentRoutes := currentFulfillmentRoutes(optional)
	for _, route := range fulfillmentRoutes {
		admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
	}
	if optional.DataServices {
		for _, r := range datahttp.BuildRoutes(datahttp.Dependencies{}) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SupplyMarket {
		for _, r := range markethttp.Routes(nil, nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.PODCatalog {
		if !optional.SupplyMarket || !optional.Collections {
			return errors.New("POD catalog requires supply market and collections")
		}
		for _, r := range podhttp.SupplierCatalogRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.POD {
		for _, r := range podhttp.Routes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.OperationsCockpit {
		if !optional.StoreCenter {
			return errors.New("operations cockpit requires current Store routes")
		}
		for _, r := range cockpithttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.AgentCustomization {
		for _, r := range customhttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ToolMarket {
		for _, r := range tmhttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.OfflineRecords {
		for _, r := range offlineRecordRoutes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ReportCenter {
		for _, r := range reporthttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.Ecoservices {
		for _, r := range ehttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.PrivateDraftTrial {
		for _, r := range listinghttp.PrivateDraftReadRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SupplyChain {
		for _, r := range listinghttp.ListingRouteContracts(optional.ShopifyMediaTrial) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
		if optional.GoogleMerchant {
			for _, r := range listinghttp.GoogleRoutes(nil, nil) {
				admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
			}
		}
	}
	if optional.ControlledLocalDraft {
		if optional.PrivateDraftTrial || optional.OfflineRecords || !optional.Collections || !optional.CompletionDrafts {
			return errors.New("invalid controlled local Target route composition")
		}
		for _, r := range listinghttp.ControlledLocalDraftRoutes(nil, nil, optional.ControlledLocalWrites) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SourceMaterials {
		if !optional.Collections || !optional.AcquisitionPlans || optional.PrivateDraftTrial {
			return errors.New("source materials require normal current Preparation")
		}
		for _, r := range listinghttp.SourceMaterialRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SupplyChain && optional.ProductAgent {
		for _, r := range listingMaterialsRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.CompletionDrafts {
		if !optional.Collections || optional.PrivateDraftTrial {
			return errors.New("completion drafts require current collections and exclude synthetic trial")
		}
		for _, r := range listinghttp.CompletionDraftRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
		if !optional.SupplyChain && !optional.AcquisitionPlans {
			for _, r := range listinghttp.PreparationRoutes(nil, nil) {
				admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
			}
		}
	}
	if optional.AcquisitionPlans {
		for _, r := range acquisitionPlanRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
		if !optional.SupplyChain {
			for _, r := range listinghttp.PreparationRoutes(nil, nil) {
				admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
			}
		}
	}
	if optional.Collections {
		for _, r := range collectionhttp.Routes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ShopDiagnosis {
		if !optional.OperationsCockpit || !optional.StoreCenter {
			return errors.New("shop diagnosis requires native cockpit and stores")
		}
		for _, r := range shopDiagnosisRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ProductSelection {
		if !optional.Collections {
			return errors.New("product selection requires current private collections")
		}
		for _, r := range productSelectionRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.NotificationCenter {
		for _, r := range notificationhttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.BrowserInventory && !optional.BrowserKernel {
		return errors.New("browser inventory requires its current owner")
	}
	if optional.BrowserKernel {
		routes := kernelhttp.Routes(nil)
		if optional.BrowserInventory {
			routes = []httproute.Descriptor{kernelhttp.InventoryRoute(nil)}
		}
		for _, r := range routes {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ModelRoutePricing {
		for _, r := range (modelRoutePricingModule{}).routes() {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.AgentConfiguration {
		for _, r := range confighttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
		for _, r := range skillhttp.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.Knowledge {
		for _, r := range knowledgehttp.Routes(&knowledgehttp.Handler{}) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.OfficialKnowledge {
		for _, r := range officialhttp.Routes(&officialhttp.Handler{}) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.StoreCenter {
		for _, r := range currentStoreCenterRoutes {
			admitted = append(admitted, currentApplicationRoute{Method: r.method, Path: r.path})
		}
		for _, r := range currentStoreBrowserRoutes {
			admitted = append(admitted, currentApplicationRoute{Method: r.method, Path: r.path})
		}
		if optional.GoogleMerchant {
			for _, r := range storehttp.GoogleStoreRoutes(nil) {
				admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
			}
		}
	}
	if optional.AmazonStoreAuthorization {
		if !optional.StoreCenter {
			return errors.New("Amazon authorization requires current Store owner")
		}
		for _, path := range storehttp.AmazonAuthorizationPaths() {
			method := http.MethodPost
			if path == storehttp.AmazonAuthorizationStatusPath {
				method = http.MethodGet
			}
			admitted = append(admitted, currentApplicationRoute{Method: method, Path: path})
		}
	}
	if optional.TikTokShop {
		if !optional.StoreCenter {
			return errors.New("TikTok Shop requires current Store owner")
		}
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodPost, Path: storehttp.TikTokLifecyclePath})
		for _, descriptor := range routes {
			if descriptor.Path == storehttp.TikTokLifecyclePath && (descriptor.Method != http.MethodPost || descriptor.Module != storehttp.ModuleName || descriptor.AuthPolicy != httproute.AuthPolicyPublic || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone || descriptor.Permission != "" || descriptor.OrganizationTargetResolver != nil || descriptor.RequestTimeout != 5*time.Second || descriptor.Handler == nil) {
				return errors.New("TikTok Shop lifecycle loses signature authority boundary")
			}
		}
	}
	if optional.Shopify {
		if !optional.StoreCenter {
			return errors.New("Shopify requires current Store owner")
		}
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodPost, Path: storehttp.ShopifyPairingPath})
	}
	if optional.ShopifyInstall {
		if !optional.Shopify || !optional.StoreCenter {
			return errors.New("Shopify-started installation requires current Shopify Store owner")
		}
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodPost, Path: storehttp.ShopifyStartedInstallationPath})
	}
	if optional.ShopifyLifecycle {
		if !optional.Shopify || !optional.StoreCenter {
			return errors.New("Shopify lifecycle requires current Shopify Store owner")
		}
		admitted = append(admitted,
			currentApplicationRoute{Method: http.MethodPost, Path: storehttp.ShopifyUninstalledPath},
			currentApplicationRoute{Method: http.MethodPost, Path: storehttp.ShopifyScopesUpdatedPath})
	}
	if optional.ShopifyMediaTrial {
		if !optional.ShopifyLifecycle || !optional.Shopify || !optional.StoreCenter {
			return errors.New("isolated Shopify media trial requires current Shopify lifecycle and Store owners")
		}
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodPost, Path: storehttp.ShopifyShopRedactPath})
	}
	if optional.ObservationHistory && !optional.StoreObservations {
		return errors.New("observation history requires current observation routes")
	}
	if optional.StoreObservations {
		if !optional.StoreCenter {
			return errors.New("Store observations require current Store routes")
		}
		for _, route := range observationhttp.Routes(&observationapp.Application{HistoryOnly: optional.ObservationHistory}, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
	}
	if optional.LocalTrial {
		for _, descriptor := range trialRouteDescriptorsForAdmission() {
			admitted = append(admitted, currentApplicationRoute{Method: descriptor.Method, Path: descriptor.Path})
		}
	}
	if optional.ZitadelSMS {
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodPost, Path: zitadelSMSPath})
		for _, route := range routes {
			if route.Path == zitadelSMSPath && (route.Module != "zitadel-sms" || route.AuthPolicy != httproute.AuthPolicyPublic || route.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone || route.Permission != "" || route.OrganizationTargetResolver != nil || route.RequestTimeout != 30*time.Second || route.Handler == nil) {
				return errors.New("ZITADEL SMS route loses signature-authenticated delivery boundary")
			}
		}
	}
	if includeAccountProfile {
		admitted = append(admitted, currentAccountProfileApplicationRoutes...)
	}
	if includeAcquisition {
		admitted = append(admitted,
			currentApplicationRoute{Method: http.MethodPost, Path: productAcquisitionBase},
			currentApplicationRoute{Method: http.MethodPost, Path: productAcquisitionBase + "/verify"},
			currentApplicationRoute{Method: http.MethodGet, Path: productAcquisitionBase + "/:operation_id"},
			currentApplicationRoute{Method: http.MethodGet, Path: productAcquisitionBase + "/:operation_id/product"},
		)
	}
	if optional.AmazonBrowserCapture {
		for _, route := range amazonCaptureRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
	}
	if includeBrowser {
		admitted = append(admitted,
			currentApplicationRoute{Method: http.MethodPost, Path: browserCaptureBase},
			currentApplicationRoute{Method: http.MethodPost, Path: browserCaptureBase + "/verify"},
			currentApplicationRoute{Method: http.MethodGet, Path: browserCaptureBase + "/by-key/:key"},
			currentApplicationRoute{Method: http.MethodGet, Path: browserCaptureBase + "/:operation_id"},
		)
	}
	if optional.AcquisitionImage {
		for _, route := range []currentApplicationRoute{
			{Method: http.MethodGet, Path: acquisitionImageBase + "/candidates"},
			{Method: http.MethodPost, Path: acquisitionImageBase},
			{Method: http.MethodGet, Path: acquisitionImageBase + "/runs/:run_id"},
			{Method: http.MethodPost, Path: acquisitionImageBase + "/runs/:run_id/approve"},
		} {
			admitted = append(admitted, route)
		}
	}
	if optional.OriginalPreview {
		if optional.FullImageSet || !optional.AIWorkbench || !optional.Collections || !optional.SupplyChain {
			return errors.New("standalone original preview requires listing Chat and product collections without a full image module")
		}
		r := (protectedOriginalModule{}).ownRoute()
		admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
	}
	if optional.FullImageSet {
		for _, route := range (fullImageModule{ownProduct: optional.Collections}).routes() {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
	}
	if optional.OwnIntake {
		for _, route := range ownIntakeRoutes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
	}
	if optional.ImageAnalysis {
		for _, route := range imageAnalysisRoutes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
	}
	if optional.SubjectVerification {
		for _, route := range (verificationhttp.PersonalHandler{}).Routes() {
			admitted = append(admitted, currentApplicationRoute{Method: route.Method, Path: route.Path})
		}
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: verificationhttp.BasePath}, currentApplicationRoute{Method: http.MethodPost, Path: verificationhttp.BasePath + "/applications"}, currentApplicationRoute{Method: http.MethodPost, Path: verificationhttp.CallbackPath})
		for _, route := range routes {
			if route.Path == verificationhttp.PersonalBasePath || strings.HasPrefix(route.Path, verificationhttp.PersonalBasePath+"/") {
				if route.Module != "subject-verification" || route.AuthPolicy != httproute.AuthPolicyCurrentIdentity || route.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone || route.Permission != "" || route.OrganizationTargetResolver != nil {
					return errors.New("personal verification route loses account boundary")
				}
			}
			if route.Path == verificationhttp.BasePath || route.Path == verificationhttp.BasePath+"/applications" {
				if route.Module != "subject-verification" || route.AuthPolicy != httproute.AuthPolicyCurrentIdentity || route.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || route.Permission != authz.PermissionWorkbenchOrganizationMemberManage || route.OrganizationTargetResolver == nil || route.RequestTimeout != 15*time.Second {
					return errors.New("verification route loses live admin boundary")
				}
			}
		}
	}
	if optional.ProductAgent {
		for _, r := range productAgentProfileRoutes(nil, optional.ContentTitleOnly || optional.ContentOnly) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
		if optional.Collections {
			for _, r := range ownContentAgentRoutes(nil) {
				admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
			}
		}
		for _, r := range productReviewRoutes(nil, nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.MarketResearch {
		for _, r := range append(rh.Routes(nil), marketResearchAnalysisRoutes(nil, nil)...) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SupplierReview {
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: rh.SupplierReviewPath})
	}
	if optional.ResearchAssessments {
		prefix := rh.Base + "/:project_id/candidates/:candidate"
		admitted = append(admitted,
			currentApplicationRoute{Method: http.MethodPost, Path: prefix + "/assessment-preview"},
			currentApplicationRoute{Method: http.MethodGet, Path: prefix + "/assessments"},
			currentApplicationRoute{Method: http.MethodGet, Path: prefix + "/assessments/:assessment_id"},
		)
	}
	if optional.ResearchFixture {
		for _, r := range marketResearchFixtureRoutes(researchModule{}, researchFixturePath) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ResearchPaginationFixture {
		for _, r := range marketResearchFixtureRoutes(researchModule{}, researchPaginationFixturePath) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.SHEINTrial {
		for _, r := range marketResearchSHEINTrialRoutes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.AmazonFirstPage {
		for _, r := range amazonFirstPageRoutes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.ProjectCenter {
		for _, r := range ph.Routes(nil) {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.AIWorkbench {
		for _, r := range workbenchDescriptors {
			admitted = append(admitted, currentApplicationRoute{Method: r.Method, Path: r.Path})
		}
	}
	if optional.MemberPoints {
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: memberPointLimitBase}, currentApplicationRoute{Method: http.MethodPut, Path: memberPointLimitBase + "/:member_id"})
	}
	if optional.MemberResources {
		for _, descriptor := range (memberResourcesModule{}).routes() {
			admitted = append(admitted, currentApplicationRoute{Method: descriptor.Method, Path: descriptor.Path})
		}
	}
	expected := make(map[currentApplicationRoute]struct{}, len(admitted))
	if optional.Resources {
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: commercialResourcesPath})
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: commercialResourceEventsPath}, currentApplicationRoute{Method: http.MethodGet, Path: commercialResourceObjectPath})
	}
	if optional.OwnedModelUsage {
		admitted = append(admitted, currentApplicationRoute{Method: http.MethodGet, Path: commercialOwnedModelUsagePath})
	}
	for _, route := range admitted {
		expected[route] = struct{}{}
	}
	if includeAudit {
		expected[currentApplicationRoute{Method: http.MethodGet, Path: accountAuditPath}] = struct{}{}
		expected[currentApplicationRoute{Method: http.MethodGet, Path: accountAuditPath + "/summary"}] = struct{}{}
	}
	if includeMembership {
		for _, route := range currentMembershipRoutes {
			expected[route] = struct{}{}
		}
		if err := validateMembershipDescriptors(routes); err != nil {
			return err
		}
	}
	if includeAllocation {
		expected[currentApplicationRoute{Method: http.MethodGet, Path: "/api/v1/account/organization/resources/member-allocations"}] = struct{}{}
		expected[currentApplicationRoute{Method: http.MethodPut, Path: "/api/v1/account/organization/resources/member-allocations/:member_id"}] = struct{}{}
	}
	includeCommercialBilling := false
	for _, descriptor := range routes {
		// Analysis lives below existing image/source paths but has its own
		// exact readonly-Run boundary, not the generation permission/worker.
		analysis, e := validateImageAnalysisRouteDescriptor(descriptor)
		if e != nil {
			return e
		}
		if analysis {
			if !optional.ImageAnalysis {
				return errors.New("image analysis application not admitted")
			}
			continue
		}
		_, knownRoute := expected[currentApplicationRoute{Method: descriptor.Method, Path: descriptor.Path}]
		standalonePreview := optional.OriginalPreview && knownRoute && descriptor.Method == http.MethodGet && descriptor.Path == ownProductImageSetBase+"/originals/:asset_id"
		ownImage := standalonePreview || optional.FullImageSet && knownRoute && strings.HasPrefix(descriptor.Path, ownProductImageSetBase+"/")
		if optional.Collections && !ownImage && (descriptor.Path == collectionhttp.BasePath || strings.HasPrefix(descriptor.Path, collectionhttp.BasePath+"/")) {
			if err := validateCollectionDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, shopDiagnosisBase+"/") {
			if !optional.ShopDiagnosis || !optional.OperationsCockpit || !optional.StoreCenter {
				return errors.New("shop diagnosis requires native cockpit and stores")
			}
			if e := validateShopDiagnosisDescriptor(descriptor); e != nil {
				return e
			}
		}
		if strings.HasPrefix(descriptor.Path, productSelectionBase+"/") {
			if !optional.Collections || !optional.ProductSelection {
				return errors.New("product selection requires current private collections")
			}
			if e := validateProductSelectionDescriptor(descriptor); e != nil {
				return e
			}
		}
		if descriptor.Path == billinghttp.StorageSummaryPath || descriptor.Path == billinghttp.StorageOffersPath || descriptor.Path == billinghttp.PublicStorageOffersPath {
			if !optional.StorageCapacity || !billinghttp.ValidateStorageDescriptor(descriptor) {
				return errors.New("storage capacity route loses its current enterprise read boundary")
			}
		}
		if descriptor.Module == "data-services" || descriptor.Path == datahttp.ConsoleBase || strings.HasPrefix(descriptor.Path, datahttp.ConsoleBase+"/") || descriptor.Path == datahttp.SpecialistBase || strings.HasPrefix(descriptor.Path, datahttp.SpecialistBase+"/") || descriptor.Path == datahttp.APIBase || strings.HasPrefix(descriptor.Path, datahttp.APIBase+"/") {
			if !optional.DataServices {
				return errors.New("data services not admitted")
			}
			if err := validateDataServicesDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == offlineRecordsPath || strings.HasPrefix(descriptor.Path, offlineRecordsPath+"/") {
			if !optional.OfflineRecords {
				return errors.New("offline SHEIN records not admitted")
			}
			if err := validateOfflineRecordDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == reporthttp.Base || strings.HasPrefix(descriptor.Path, reporthttp.Base+"/") {
			if !optional.ReportCenter {
				return errors.New("report center not admitted")
			}
			if err := reporthttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if marketPODRoute(descriptor.Path) {
			isPOD := descriptor.Path == podhttp.BasePath || strings.HasPrefix(descriptor.Path, podhttp.BasePath+"/")
			isCatalog := supplierCatalogRoute(descriptor.Path)
			if isCatalog && !optional.PODCatalog || isPOD && !isCatalog && !optional.POD || !isPOD && !optional.SupplyMarket {
				return errors.New("market/POD feature not admitted")
			}
			if err := validateMarketPODDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == cockpithttp.Base || strings.HasPrefix(descriptor.Path, cockpithttp.Base+"/") {
			if !optional.OperationsCockpit {
				return errors.New("operations cockpit feature not admitted")
			}
			if err := cockpithttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == customhttp.Base || strings.HasPrefix(descriptor.Path, customhttp.Base+"/") || descriptor.Path == customhttp.AdminBase || strings.HasPrefix(descriptor.Path, customhttp.AdminBase+"/") || descriptor.Path == customhttp.PrivateBase || strings.HasPrefix(descriptor.Path, customhttp.PrivateBase+"/") {
			if !optional.AgentCustomization {
				return errors.New("agent customization not admitted")
			}
			if err := customhttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == tmhttp.Base || strings.HasPrefix(descriptor.Path, tmhttp.Base+"/") || descriptor.Path == tmhttp.AdminBase || strings.HasPrefix(descriptor.Path, tmhttp.AdminBase+"/") {
			if !optional.ToolMarket {
				return errors.New("tool market feature not admitted")
			}
			if err := tmhttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == ehttp.NotifyPath || descriptor.Path == ehttp.Base || strings.HasPrefix(descriptor.Path, ehttp.Base+"/") || descriptor.Path == ehttp.AdminBase || strings.HasPrefix(descriptor.Path, ehttp.AdminBase+"/") {
			if !optional.Ecoservices {
				return errors.New("ecoservices feature not admitted")
			}
			if err := validateEcoservicesDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, listinghttp.ControlledLocalDraftBasePath+"/") {
			if !optional.ControlledLocalDraft {
				return errors.New("local drafts not admitted")
			}
			valid := false
			for _, r := range listinghttp.ControlledLocalDraftRoutes(nil, nil, optional.ControlledLocalWrites) {
				if descriptor.Method == r.Method && descriptor.Path == r.Path && descriptor.Module == r.Module && descriptor.Permission == r.Permission && descriptor.AuthPolicy == r.AuthPolicy && descriptor.OrganizationAccessPolicy == r.OrganizationAccessPolicy && descriptor.RequestTimeout == r.RequestTimeout && descriptor.Handler != nil && descriptor.OrganizationTargetResolver == nil {
					valid = true
				}
			}
			if !valid {
				return errors.New("invalid local draft descriptor")
			}
			continue
		}
		if (descriptor.Path == listinghttp.ListingBasePath || strings.HasPrefix(descriptor.Path, listinghttp.ListingBasePath+"/")) && !strings.HasPrefix(descriptor.Path, listingImageSetBase) {
			if strings.HasPrefix(descriptor.Path, listingMaterialsBase+"/") {
				if !optional.SupplyChain || !optional.ProductAgent || optional.PrivateDraftTrial {
					return errors.New("listing materials requires normal supply and product agent owners")
				}
				if e := validateListingMaterialsDescriptor(descriptor); e != nil {
					return e
				}
				continue
			}
			if listinghttp.IsCompletionDraftRoute(descriptor.Method, descriptor.Path) {
				if !optional.CompletionDrafts {
					return errors.New("completion drafts not admitted")
				}
				if e := listinghttp.ValidateCompletionDraftDescriptor(descriptor); e != nil {
					return e
				}
				continue
			}
			if !optional.SupplyChain && !(optional.SourceMaterials && listinghttp.IsSourceMaterialRoute(descriptor.Method, descriptor.Path)) && (!(optional.AcquisitionPlans || optional.CompletionDrafts) || !listinghttp.IsPreparationRoute(descriptor.Method, descriptor.Path)) && (!optional.PrivateDraftTrial || !listinghttp.IsPrivateDraftReadRoute(descriptor.Method, descriptor.Path)) && (!optional.ControlledLocalDraft || !listinghttp.IsControlledLocalDraftRoute(descriptor.Method, descriptor.Path, optional.ControlledLocalWrites)) {
				return errors.New("supply chain feature not admitted")
			}
			if e := validateListingDescriptor(descriptor, optional.ShopifyMediaTrial); e != nil {
				return e
			}
		}
		if descriptor.Path == acquisitionPlanBase || strings.HasPrefix(descriptor.Path, acquisitionPlanBase+"/") || descriptor.Path == acquisitionRuleBase {
			if !optional.AcquisitionPlans {
				return errors.New("acquisition plans not admitted")
			}
			if e := validateAcquisitionPlanDescriptor(descriptor); e != nil {
				return e
			}
		}
		if strings.HasPrefix(descriptor.Path, kernelhttp.ReadBase) || strings.HasPrefix(descriptor.Path, kernelhttp.WriteBase) {
			if !optional.BrowserKernel {
				return errors.New("browser kernel not admitted")
			}
			validate := kernelhttp.ValidateDescriptor
			if optional.BrowserInventory {
				validate = kernelhttp.ValidateInventoryDescriptor
			}
			if err := validate(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, "/api/v1/notifications/") || strings.HasPrefix(descriptor.Path, "/api/v1/workbench/notifications") || strings.HasPrefix(descriptor.Path, "/api/v1/platform/notifications/") {
			if !optional.NotificationCenter {
				return errors.New("notification center not admitted")
			}
			if err := notificationhttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if optional.LocalTrial && isIssue36TrialRoute(descriptor.Method, descriptor.Path) {
			if !validIssue36TrialDescriptor(descriptor) {
				return errors.New("#36 local trial route loses admitted permission or deadline")
			}
		}
		if strings.HasPrefix(descriptor.Path, skillhttp.Base+"/") {
			if !optional.AgentConfiguration {
				return errors.New("skills not admitted")
			}
			if e := skillhttp.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if descriptor.Path == modelRouteBase || strings.HasPrefix(descriptor.Path, modelRouteBase+"/") {
			if !optional.ModelRoutePricing {
				return errors.New("model route pricing not admitted")
			}
			if err := validateModelRouteDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, confighttp.Base+"/") {
			if !optional.AgentConfiguration {
				return errors.New("agent configuration not admitted")
			}
			if e := confighttp.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if strings.HasPrefix(descriptor.Path, "/api/v1/workbench/knowledge-") {
			if !optional.Knowledge {
				return errors.New("knowledge feature not admitted")
			}
			if err := validateKnowledgeDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, officialhttp.Base) {
			if !optional.OfficialKnowledge {
				return errors.New("official knowledge not admitted")
			}
			if err := officialhttp.ValidateDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, acquisitionImageBase) && (descriptor.Module != "acquisition-main-image" || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.RequestTimeout != 30*time.Second || descriptor.Permission != map[bool]string{true: authz.PermissionImageAgentRead, false: authz.PermissionImageAgentWrite}[descriptor.Method == http.MethodGet]) {
			return errors.New("current acquisition image route loses live permission boundary")
		}
		if strings.HasPrefix(descriptor.Path, artworkAgentBase) {
			if !optional.FullImageSet {
				return errors.New("POD artwork application not admitted")
			}
			admitted := false
			for _, route := range (fullImageModule{}).artworkRoutes() {
				if descriptor.Method == route.Method && descriptor.Path == route.Path {
					admitted = descriptor.Module == route.Module && descriptor.AuthPolicy == route.AuthPolicy && descriptor.OrganizationAccessPolicy == route.OrganizationAccessPolicy && descriptor.Permission == route.Permission && descriptor.RequestTimeout == route.RequestTimeout && descriptor.OrganizationTargetResolver == nil
				}
			}
			if !admitted {
				return errors.New("POD artwork route loses exact live permission boundary")
			}
		}
		if strings.HasPrefix(descriptor.Path, acquisitionImageSetBase) || strings.HasPrefix(descriptor.Path, listingImageSetBase) || strings.HasPrefix(descriptor.Path, ownProductImageSetBase) {
			if !optional.FullImageSet && !standalonePreview {
				return errors.New("full image application not admitted")
			}
			readPermission := descriptor.Method == http.MethodGet || descriptor.Method == http.MethodPost && (descriptor.Path == acquisitionImageSetBase+"/requirements" || descriptor.Path == listingImageSetBase+"/requirements" || descriptor.Path == ownProductImageSetBase+"/requirements")
			if descriptor.Module != "product-image-set" || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.RequestTimeout != 30*time.Second || descriptor.Permission != map[bool]string{true: authz.PermissionImageAgentRead, false: authz.PermissionImageAgentWrite}[readPermission] {
				return errors.New("full image route loses live permission boundary")
			}
		}
		for _, candidate := range currentCommercialBillingApplicationRoutes {
			if descriptor.Method == candidate.Method && descriptor.Path == candidate.Path {
				includeCommercialBilling = true
				break
			}
		}
	}
	if includeCommercialBilling || optional.StorageCapacity {
		if optional.StorageCapacity {
			for _, path := range []string{billinghttp.StorageSummaryPath, billinghttp.StorageOffersPath, billinghttp.PublicStorageOffersPath} {
				expected[currentApplicationRoute{Method: http.MethodGet, Path: path}] = struct{}{}
			}
		}
		for _, route := range currentCommercialBillingApplicationRoutes {
			expected[route] = struct{}{}
		}
		for _, descriptor := range routes {
			if strings.HasPrefix(descriptor.Path, dataRowPriceBase) {
				for _, r := range (dataRowPricingModule{}).routes() {
					expected[currentApplicationRoute{Method: r.Method, Path: r.Path}] = struct{}{}
				}
				break
			}
		}
		for _, descriptor := range routes {
			if (descriptor.Path == billinghttp.PublicResourceOfferPath || descriptor.Path == billinghttp.PublicStorageOffersPath) && !billinghttp.ValidatePublicPriceDescriptor(descriptor) {
				return errors.New("public retail catalog loses its price-only read boundary")
			}
			if strings.HasPrefix(descriptor.Path, dataRowPriceBase) && !validateDataRowPricingDescriptor(descriptor) {
				return errors.New("data price administration loses platform permission boundary")
			}
		}
	}
	referralRoutes := map[currentApplicationRoute]httproute.Descriptor{}
	if includeReferrals {
		for _, descriptor := range (referralHTTPModule{}).routes() {
			key := currentApplicationRoute{Method: descriptor.Method, Path: descriptor.Path}
			expected[key] = struct{}{}
			referralRoutes[key] = descriptor
		}
	}
	if len(routes) != len(expected) {
		return fmt.Errorf("current application route contract mismatch: got %d routes, want %d", len(routes), len(expected))
	}
	seen := make(map[currentApplicationRoute]struct{}, len(routes))
	for _, descriptor := range routes {
		if strings.HasPrefix(descriptor.Path, skillhttp.Base+"/") {
			if !optional.AgentConfiguration {
				return errors.New("skills not admitted")
			}
			if e := skillhttp.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if descriptor.Path == modelRouteBase || strings.HasPrefix(descriptor.Path, modelRouteBase+"/") {
			if !optional.ModelRoutePricing {
				return errors.New("model route pricing not admitted")
			}
			if err := validateModelRouteDescriptor(descriptor); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, confighttp.Base+"/") {
			if !optional.AgentConfiguration {
				return errors.New("agent configuration not admitted")
			}
			if e := confighttp.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if descriptor.Path == memberResourcesBase || strings.HasPrefix(descriptor.Path, memberResourcesBase+"/") {
			permission := authz.PermissionWorkbenchOrganizationMemberRead
			if descriptor.Method != http.MethodGet {
				permission = authz.PermissionWorkbenchOrganizationMemberManage
			}
			if !optional.MemberResources || descriptor.Module != memberResourcesModuleName || descriptor.AuthPolicy != httproute.AuthPolicyCurrentIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.OrganizationTargetResolver == nil || !descriptor.RejectUnreadRequestBody || descriptor.RequestTimeout != 15*time.Second || descriptor.Permission != permission || descriptor.Handler == nil {
				return errors.New("member resources route loses live permission boundary")
			}
		}
		if strings.HasPrefix(descriptor.Path, fulfillmentmodule.BasePath) {
			if err := validateFulfillmentDescriptor(descriptor, fulfillmentRoutes); err != nil {
				return err
			}
		}
		if strings.HasPrefix(descriptor.Path, observationhttp.BasePath) {
			if !optional.StoreObservations {
				return errors.New("Store observation feature not admitted")
			}
			if err := validateCurrentObservationDescriptor(descriptor, optional.ObservationHistory); err != nil {
				return err
			}
		}
		if descriptor.Path == storehttp.ShopifyStartedInstallationPath {
			if !optional.ShopifyInstall || descriptor.Method != http.MethodPost || descriptor.Module != storehttp.ModuleName ||
				descriptor.AuthPolicy != httproute.AuthPolicyPublic || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone ||
				descriptor.Permission != "" || descriptor.OrganizationTargetResolver != nil || descriptor.RequestTimeout != storehttp.ShopifyStartedInstallationTimeout ||
				descriptor.RejectUnreadRequestBody || descriptor.Handler == nil {
				return errors.New("Shopify-started installation loses signed public route boundary")
			}
		}
		if descriptor.Path == storehttp.ShopifyUninstalledPath || descriptor.Path == storehttp.ShopifyScopesUpdatedPath {
			if !optional.ShopifyLifecycle || descriptor.Method != http.MethodPost || descriptor.Module != storehttp.ModuleName ||
				descriptor.AuthPolicy != httproute.AuthPolicyPublic || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone ||
				descriptor.Permission != "" || descriptor.OrganizationTargetResolver != nil || descriptor.RequestTimeout != storehttp.ShopifyLifecycleTimeout ||
				descriptor.RejectUnreadRequestBody || descriptor.Handler == nil {
				return errors.New("Shopify notification loses signature or request bounds")
			}
		}
		if descriptor.Path == storehttp.ShopifyShopRedactPath {
			if !optional.ShopifyMediaTrial || descriptor.Method != http.MethodPost || descriptor.Module != storehttp.ModuleName ||
				descriptor.AuthPolicy != httproute.AuthPolicyPublic || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyNone ||
				descriptor.Permission != "" || descriptor.OrganizationTargetResolver != nil || descriptor.RequestTimeout != storehttp.ShopifyLifecycleTimeout ||
				descriptor.RejectUnreadRequestBody || descriptor.Handler == nil {
				return errors.New("isolated Shopify shop-redact receipt loses signed public route boundary")
			}
		}
		if storehttp.IsAmazonAuthorizationPath(descriptor.Path) {
			if !optional.AmazonStoreAuthorization {
				return errors.New("Amazon authorization feature not admitted")
			}
			if err := validateCurrentStoreDescriptor(descriptor); err != nil {
				return err
			}
		}
		if descriptor.Path == "/api/v1/workbench/stores" || strings.HasPrefix(descriptor.Path, "/api/v1/workbench/stores/") || descriptor.Path == "/api/v1/workbench/store-catalog" || descriptor.Path == "/api/v1/workbench/store-groups" || descriptor.Path == "/api/v1/workbench/store-metadata" || strings.HasPrefix(descriptor.Path, "/api/v1/workbench/store-metadata/") {
			if !optional.StoreCenter {
				return errors.New("store center feature not admitted")
			}
			if err := validateCurrentStoreDescriptor(descriptor); err != nil {
				return err
			}
		}
		if (descriptor.Path == commercialResourcesPath || descriptor.Path == commercialResourceEventsPath || descriptor.Path == commercialResourceObjectPath || descriptor.Path == commercialOwnedModelUsagePath) && (descriptor.Module != commercialResourcesModuleName || descriptor.Method != http.MethodGet || descriptor.AuthPolicy != httproute.AuthPolicyCurrentIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.OrganizationTargetResolver != nil || descriptor.Permission != authz.PermissionWorkbenchCommercialRead || descriptor.RequestTimeout != 15*time.Second || !descriptor.RejectUnreadRequestBody || descriptor.Handler == nil) {
			return errors.New("commercial resources route loses live read boundary")
		}
		if (strings.HasPrefix(descriptor.Path, productAgentBase) || strings.HasPrefix(descriptor.Path, productContentAgentBase) || strings.HasPrefix(descriptor.Path, ownContentAgentBase)) && (descriptor.Module != "product-agent" || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.Permission != authz.PermissionLocalAgentWrite || descriptor.RequestTimeout != 2*time.Minute) {
			return errors.New("product agent loses fresh permission boundary")
		}
		if strings.HasPrefix(descriptor.Path, rh.Base) {
			if !optional.MarketResearch {
				return errors.New("market research not admitted")
			}
			if descriptor.Path == rh.SupplierReviewPath && !optional.SupplierReview {
				return errors.New("research supplier review route not admitted")
			}
			if descriptor.Path == researchFixturePath || descriptor.Path == researchPaginationFixturePath {
				if !optional.ResearchFixture || descriptor.Path == researchPaginationFixturePath && !optional.ResearchPaginationFixture || !validMarketResearchFixtureDescriptor(descriptor) {
					return errors.New("local research fixture route not admitted")
				}
			} else if descriptor.Module == amazonFirstPageModule {
				if !optional.AmazonFirstPage {
					return errors.New("Amazon first-page trial route not admitted")
				}
				if err := validateAmazonFirstPageDescriptor(descriptor); err != nil {
					return err
				}
			} else if descriptor.Module == sheinTrialModule {
				if !optional.SHEINTrial {
					return errors.New("SHEIN trial route not admitted")
				}
				if e := validateMarketResearchSHEINTrialDescriptor(descriptor); e != nil {
					return e
				}
			} else if descriptor.Module == "market-research-agent" {
				if e := validateMarketResearchAnalysisDescriptor(descriptor); e != nil {
					return e
				}
			} else if e := rh.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if strings.HasPrefix(descriptor.Path, ph.Base) {
			if !optional.ProjectCenter {
				return errors.New("project center not admitted")
			}
			if e := ph.ValidateDescriptor(descriptor); e != nil {
				return e
			}
		}
		if strings.HasPrefix(descriptor.Path, workbenchChatBase) || strings.HasPrefix(descriptor.Path, workbenchSubjectBase+"/") || strings.HasPrefix(descriptor.Path, workbenchTaskBase) {
			if !optional.AIWorkbench || descriptor.Module != "ai-workbench" || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.Handler == nil {
				return errors.New("AI Workbench loses scoped permission boundary")
			}
			var matched bool
			for _, expectedRoute := range workbenchDescriptors {
				if expectedRoute.Method == descriptor.Method && expectedRoute.Path == descriptor.Path {
					matched = true
					if descriptor.Permission != expectedRoute.Permission || descriptor.RequestTimeout != expectedRoute.RequestTimeout || descriptor.OrganizationTargetResolver != nil {
						return errors.New("AI Workbench route changes permission or deadline")
					}
					break
				}
			}
			if !matched {
				return errors.New("AI Workbench route not admitted")
			}
		}
		if strings.HasPrefix(descriptor.Path, memberPointLimitBase) {
			permission := authz.PermissionWorkbenchOrganizationMemberRead
			if descriptor.Method == http.MethodPut {
				permission = authz.PermissionWorkbenchOrganizationMemberManage
			}
			if descriptor.Module != memberPointLimitModuleName || descriptor.AuthPolicy != httproute.AuthPolicyCurrentIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.OrganizationTargetResolver == nil || !descriptor.RejectUnreadRequestBody || descriptor.RequestTimeout != 15*time.Second || descriptor.Permission != permission || descriptor.Handler == nil {
				return errors.New("member AI point limit route loses live permission boundary")
			}
		}
		if (descriptor.Path == accountAuditPath || descriptor.Path == accountAuditPath+"/summary") && (descriptor.Method != http.MethodGet || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.Permission != authz.PermissionWorkbenchSourceAccountRead || descriptor.OrganizationTargetResolver == nil || !descriptor.RejectUnreadRequestBody || descriptor.RequestTimeout != 10*time.Second) {
			return errors.New("current account audit descriptor does not preserve fresh read authorization")
		}
		route := currentApplicationRoute{Method: descriptor.Method, Path: descriptor.Path}
		if want, ok := referralRoutes[route]; ok && (descriptor.AuthPolicy != want.AuthPolicy || descriptor.OrganizationAccessPolicy != want.OrganizationAccessPolicy || route.Path != accountReferralWithdrawalReviewPath && route.Path != accountReferralWithdrawalReviewQueuePath && descriptor.Permission != "" || descriptor.OrganizationTargetResolver != nil || descriptor.RequestTimeout != want.RequestTimeout || descriptor.RejectUnreadRequestBody != want.RejectUnreadRequestBody) {
			return errors.New("referrals descriptor does not preserve its authority boundary")
		}
		if strings.HasPrefix(descriptor.Path, ownIntakeBase+"/") && (descriptor.Module != ownIntakeModuleName || descriptor.AuthPolicy != httproute.AuthPolicyVerifiedIdentity || descriptor.OrganizationAccessPolicy != httproute.OrganizationAccessPolicyLiveWrite || descriptor.Permission != authz.PermissionWorkbenchAgentUse || descriptor.RequestTimeout != 2*time.Minute || descriptor.OrganizationTargetResolver != nil || descriptor.Handler == nil) {
			return errors.New("own product intake loses live permission boundary")
		}
		if _, ok := expected[route]; !ok {
			return fmt.Errorf("current application route contract contains unadmitted route %s %s", descriptor.Method, descriptor.Path)
		}
		if _, duplicate := seen[route]; duplicate {
			return fmt.Errorf("current application route contract contains duplicate route %s %s", descriptor.Method, descriptor.Path)
		}
		seen[route] = struct{}{}
	}
	return nil
}

func buildReferralHTTPModule(ctx context.Context, db *gorm.DB, cfg *config.Config, personalKYC personalKYCReader) (modulecontract.Module, error) {
	r := cfg.Referrals
	secrets := r.Prepared
	if db == nil || secrets == nil || secrets.HTTPClient == nil || r.Issuer != cfg.ListingKit.Zitadel.IssuerURL {
		return nil, errors.New("referrals prepared dependencies unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 3*time.Second {
		return nil, context.DeadlineExceeded
	}
	repository, err := referralstore.New(db)
	if err != nil {
		return nil, err
	}
	check, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var indexes int64
	err = db.WithContext(check).Raw(`SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace
	WHERE n.nspname='public' AND i.indisvalid AND i.indisready AND
	((c.relname='registration_intents_payload_expiry_idx' AND i.indrelid='public.registration_intents'::regclass AND pg_get_indexdef(i.indexrelid,1,true)='completion_expires_at' AND pg_get_expr(i.indpred,i.indrelid)='(ciphertext IS NOT NULL)') OR
	(c.relname='registration_admission_buckets_expiry_idx' AND i.indrelid='public.registration_admission_buckets'::regclass AND pg_get_indexdef(i.indexrelid,1,true)='window_start' AND i.indpred IS NULL))`).Scan(&indexes).Error
	if err != nil || indexes != 2 {
		return nil, errors.New("referrals schema verification failed")
	}
	// Verify the installer's durable identity keys, not merely table access.
	// Serving must never admit a schema where first binding can duplicate.
	var keys int64
	err = db.WithContext(check).Raw(`WITH required(table_name,kind,columns) AS (VALUES
	('referral_codes','p','issuer,subject'),('referral_codes','u','code'),
	('registration_intents','p','id'),('registration_intents','u','issuer,subject'),
	('registration_intents','u','issuer,key_hash'),('registration_intents','u','issuer,email_hash'),
	('referral_relations','p','issuer,subject'),('referral_receipts','p','intent_id'),
	('referral_receipts','u','issuer,subject'),('registration_admission_buckets','p','kind,key,window_start'))
	SELECT count(*) FROM required r WHERE EXISTS(SELECT 1 FROM pg_constraint c
	JOIN pg_class t ON t.oid=c.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace
	JOIN pg_index i ON i.indexrelid=c.conindid
	WHERE n.nspname='public' AND t.relname=r.table_name AND c.contype::text=r.kind
	AND c.convalidated AND NOT c.condeferrable AND i.indisvalid AND i.indisready
	AND (SELECT string_agg(a.attname,',' ORDER BY k.ordinality) FROM unnest(c.conkey) WITH ORDINALITY k(attnum,ordinality)
	JOIN pg_attribute a ON a.attrelid=t.oid AND a.attnum=k.attnum)=r.columns)`).Scan(&keys).Error
	if err != nil || keys != 10 {
		return nil, errors.New("referrals durable key verification failed")
	}
	payoutMethods, err := moneystore.New(db)
	if err != nil {
		return nil, err
	}
	provider, err := zitadelregistration.New(zitadelregistration.Config{Origin: r.ProviderOrigin, LoginOrigin: r.OfficialLoginOrigin, Organization: r.SignupOrganizationID, HTTPClient: secrets.HTTPClient, Token: func(context.Context) (string, error) { return secrets.ProviderToken, nil }})
	if err != nil {
		return nil, err
	}
	service := &registration.Service{Store: repository, Provider: provider, Issuer: r.Issuer, Instance: r.InstanceID, Organization: r.SignupOrganizationID, Now: time.Now, Keys: registration.Keys{Active: r.KeyID, Lookup: secrets.Lookup, Proof: secrets.Proof, Encryption: secrets.Encryption}}
	payoutEncryptionKeys := make(map[string][]byte, len(secrets.Encryption))
	for keyID, key := range secrets.Encryption {
		payoutEncryptionKeys[keyID] = append([]byte(nil), key...)
	}
	// Personal KYC admission is mandatory for new withdrawals. The rules projection
	// intentionally remains v1 until a dual-schema UI is deployed and confirmed.
	return referralHTTPModule{commands: service, economics: repository, ledgerReader: repository, withdrawals: repository, payoutMethods: payoutMethods, payoutMethodWriter: payoutMethods, payoutEncryptionKeys: payoutEncryptionKeys, payoutEncryptionKeyID: r.KeyID, profileReader: zitadelruntime.NewUserInfoClient(r.Issuer, secrets.HTTPClient), withdrawalReplay: repository, personalKYC: personalKYC, settlements: payoutMethods, serviceCredential: secrets.ServiceCredential}, nil
}

func buildCurrentApplicationHTTPServer(routes []httproute.Descriptor, dependencies routeAuthDependencies) *http.Server {
	server := buildHTTPServerFromRoutesAtWithAuthDependencies("127.0.0.1", 0, routes, dependencies)
	server.ReadTimeout = 32 * time.Second
	server.WriteTimeout = 32 * time.Second
	server.IdleTimeout = 60 * time.Second
	inner := server.Handler
	server.Handler = http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost && isAmazonFirstPageHTTPPath(request.URL.Path) {
			if err := http.NewResponseController(writer).SetWriteDeadline(time.Now().Add(amazonFirstPageHTTPTimeout + 5*time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				http.Error(writer, "response deadline unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		projectPlanGeneration := request.Method == http.MethodPost && isProjectPlanGenerationHTTPPath(request.URL.Path)
		if projectPlanGeneration || isProductAgentHTTPPath(request.URL.Path) || request.Method == http.MethodPost && (isResearchAnalysisRunHTTPPath(request.URL.Path) || isImageAnalysisConfirmHTTPPath(request.URL.Path) || isListingMaterialsHTTPPath(request.URL.Path) || isContextAgentRunHTTPPath(request.URL.Path, productSelectionBase) || isContextAgentRunHTTPPath(request.URL.Path, shopDiagnosisBase) || strings.HasPrefix(request.URL.Path, ownIntakeBase+"/")) {
			// Bounded synchronous model and materials commit paths need a longer response.
			// Header/body read timeouts and all other route deadlines stay intact.
			if err := http.NewResponseController(writer).SetWriteDeadline(time.Now().Add(125 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				http.Error(writer, "response deadline unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		inner.ServeHTTP(writer, request)
	})
	return server
}
