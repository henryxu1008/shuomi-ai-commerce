package currentapplication

import (
	"context"
	"errors"
	"fmt"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	dataservicesapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/dataservices"
	fulfillmentapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/fulfillment"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	automaticfxruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/automaticfx"
	dataservicesruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/dataservices"
	fulfillmentruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/fulfillment"
	observationruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/storeobservations"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/acquisition/amazon"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"net"
	"net/http"
	"slices"
	"time"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/websearch"
	appruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type Dependencies struct {
	OpenBrowserKernel             func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenModelRouteWriter          func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenChannelSecretReader       func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenChannelCredentialWriter   func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenDataServices              func(context.Context, DatabaseConfig) (*gorm.DB, error)
	DialDataServicesWorkflow      func(context.Context, string, string) (client.Client, func() error, error)
	OpenReportCenter              func(context.Context, DatabaseConfig) (*gorm.DB, error)
	NewMarketStorage              func(context.Context, *SupplyMarketConfig) (supplymarket.PrivateFileStorage, error)
	PreparePOD                    func(context.Context, *PODConfig) (sds.CredentialSource, error)
	OpenAgentCustomization        func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenMarketResearch            func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenProjectCenter             func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenToolMarket                func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenEcoservices               func(context.Context, DatabaseConfig) (*gorm.DB, error)
	NewEcoservices                func(context.Context, *gorm.DB, *EcoservicesConfig) (*EcoservicesRuntime, error)
	OpenNotificationCenter        func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenKnowledge                 func(context.Context, DatabaseConfig) (*gorm.DB, error)
	NewKnowledge                  func(context.Context, *gorm.DB, *KnowledgeConfig) (*knowledge.Service, *knowledge.Processor, error)
	OpenStoreCenter               func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenLocalTrial                func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenProductAgent              func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenAIWorkbench               func(context.Context, DatabaseConfig) (*gorm.DB, error)
	IdentityPreflight             func(context.Context, IdentityConfig) error
	OpenSourceAccount             func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenCommercialOwner           func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenMoneyOwner                func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenProductAcquisition        func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenShopifyMediaInitializer   func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenShopifyMediaServing       func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenShopifyMediaServingRO     func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenImageAgent                func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenImageSetWorker            func(context.Context, string, DatabaseConfig) (*coreconfig.Config, *gorm.DB, error)
	DialImageSetWorkflow          func(context.Context, string, string) (client.Client, func() error, error)
	OpenAccountAuditUsage         func(context.Context, DatabaseConfig) (*gorm.DB, error)
	DialImageAgentWorkflow        func(context.Context, string, string) (imageagent.WorkflowClient, func() error, error)
	OpenApprovedAssets            func(context.Context, DatabaseConfig) (*gorm.DB, error)
	DialProductWorkflow           func(context.Context, string, string) (client.Client, func() error, error)
	DialStoreObservationsWorkflow func(context.Context, string, string) (client.Client, func() error, error)
	OpenReferrals                 func(context.Context, DatabaseConfig) (*gorm.DB, error)
	OpenMembership                func(context.Context, DatabaseConfig) (*gorm.DB, error)
	NewApplicationWithFeatures    func(context.Context, *gorm.DB, ApplicationFeatures, *coreconfig.Config, *logrus.Logger) (*http.Server, error)
	NewReferralsApplication       func(context.Context, *gorm.DB, *gorm.DB, *func(), *coreconfig.Config, *logrus.Logger) (*http.Server, error)
	NewApplicationWithMembership  func(context.Context, *gorm.DB, *gorm.DB, *coreconfig.Config, *MembershipConfig, *logrus.Logger) (*http.Server, error)
	NewApplication                func(context.Context, *gorm.DB, *coreconfig.Config, *logrus.Logger) (*http.Server, error)
	Listen                        func(string, string) (net.Listener, error)
	CloseDatabase                 func(*gorm.DB) error
	ShutdownTimeout               time.Duration
}

// ApplicationFeatures keeps separately owned, opt-in current modules together
// only at the serving composition boundary.
type ApplicationFeatures struct {
	ShopifyChannelWindowFile                             string
	Search                                               *websearch.Service
	AIWorkbenchScheduleClient                            client.Client
	AIWorkbenchScheduleStop                              *func()
	ResearchManualOriginal                               *ResearchManualOriginalConfig
	TitlePilot                                           *TitlePilotConfig
	RegisterTitlePilotOperator                           func(http.Handler)
	VerifyTitlePilotIsolation                            func(context.Context) error
	ChannelCredentials                                   channelcredential.SecretReader
	ChannelCredentialManagement                          *channelcredential.Management
	ChannelModelQuery                                    *qualified.ModelQuery
	Fulfillment                                          *fulfillmentapp.Configuration
	FulfillmentWorkflow                                  client.Client
	FulfillmentLifecycle                                 *fulfillmentruntime.Lifecycle
	BrowserKernelDB                                      *gorm.DB
	BrowserKernel                                        *BrowserKernelConfig
	SharedModels                                         *d.SharedModelService
	PlatformChannels                                     *qualified.PlatformChannels
	OfficialModelPrices                                  *d.PlatformPricesService
	AutomaticFX                                          *automaticfxruntime.Control
	CurrentTextPolicies                                  governed.RoutePolicyReader
	CurrentImagePolicies                                 d.SharedCategoryReader
	DataServicesDB                                       *gorm.DB
	DataServices                                         *DataServicesConfig
	DataServicesProvider                                 dataservicesapp.RuntimeProvider
	DataServicesWorkflow                                 client.Client
	DataServicesWorker                                   *dataservicesruntime.Worker
	ReportCenterDB                                       *gorm.DB
	SheinTargetReportSources                             bool
	SheinOfflineRecords                                  bool
	SHEINUSTrial                                         *SHEINUSTrialFiles
	AmazonFirstPage                                      *AmazonFirstPageFiles
	MarketStorage                                        supplymarket.PrivateFileStorage
	PODCatalogProtection                                 podapp.CatalogCredentialProtection
	POD                                                  *PODConfig
	PODCredentials                                       sds.CredentialSource
	PODAssetDB                                           *gorm.DB
	PODWorkflow                                          client.Client
	PODWorker                                            *podapp.Worker
	AgentCustomizationDB                                 *gorm.DB
	MarketResearchDB                                     *gorm.DB
	ResearchFixture                                      *ResearchFixtureConfig
	MarketResearchSupplierReview                         bool
	ProjectCenterDB                                      *gorm.DB
	ToolMarketDB                                         *gorm.DB
	ToolMarket                                           *ToolMarketConfig
	Ecoservices                                          *EcoservicesRuntime
	SourceMediaStorage                                   productsourcing.SourceMediaStorage
	NotificationCenterDB                                 *gorm.DB
	Knowledge                                            *knowledge.Service
	StoreCenterDB                                        *gorm.DB
	OperationsCockpit                                    bool
	LocalTrialDB                                         *gorm.DB
	OfficialStoreApplications                            *storeapp.OfficialApplicationRegistry
	ProductAgentDB, ProductReviewDB, ProductAgentAssetDB *gorm.DB
	ProductAgent                                         *ProductAgentConfig
	AIWorkbenchDB                                        *gorm.DB
	AIWorkbench                                          *AIWorkbenchConfig
	ChatImageStorage                                     *PrivateImageStorageRuntime
	CommercialOwnerDB                                    *gorm.DB
	MoneyOwnerDB                                         *gorm.DB
	CommercialBillingRecoveryStop                        *func()
	ResourceConsumerRecoveryStop                         *func()
	ProductAcquisitionDB                                 *gorm.DB
	ShopifyMediaLedgerDB                                 *gorm.DB
	ShopifyMediaFreezeDB                                 *gorm.DB
	ShopifyMediaTrial                                    *ShopifyMediaTrialConfig
	ShopifyMediaTrialPreparation                         *ShopifyMediaTrialPreparationConfig
	ShopifyMediaLiveIsolation                            *shopifyguard.LiveIsolation
	ShopifyMediaUnusedRecovery                           *shopifyguard.UnusedMediaRecovery
	ShopifyMediaRestartReadOnly                          bool
	WalmartReuseDrafts                                   bool
	AdoptedSheinDrafts                                   bool
	ProductCollections                                   bool
	AcquisitionPlans                                     bool
	SupplyCompletionDrafts                               bool
	SourceMaterials                                      bool
	PrivateDraftTrial                                    *PrivateDraftTrialConfig
	ControlledLocalDraft                                 *ControlledLocalDraftConfig
	ApprovedAssetDB                                      *gorm.DB
	StoreObservationsWorkflow                            client.Client
	StoreObservationsLifecycle                           *observationruntime.Lifecycle
	StoreObservationsPreparationOnly                     bool
	StoreObservationsHistoryOnly                         bool
	ListingWorkflow                                      client.Client
	ListingWorker                                        *listingapp.OperationWorker
	ImageAgentDB                                         *gorm.DB
	ImageSetAssetDB                                      *gorm.DB
	ImageSetWorkerDB                                     *gorm.DB
	ImageSetWorkerConfig                                 *coreconfig.Config
	FullImageSet                                         bool
	ImageSetTemporal                                     client.Client
	ImageSetWorker                                       *appruntime.ImageAgentWorker
	AccountAuditImageDB, AccountAuditProductDB           *gorm.DB
	ImageAgentWorkflow                                   imageagent.WorkflowClient
	ReferralDB                                           *gorm.DB
	ReferralMaturityStop                                 *func()
	MembershipDB                                         *gorm.DB
	Membership                                           *MembershipConfig
	// RuntimeContext is the long-lived process context. Background recovery
	// must not inherit the bounded startup context passed to the constructor.
	RuntimeContext context.Context
}

type runtimeDependencies = Dependencies

// Run opens only existing databases, constructs the current application and
// serves until cancellation. Schema installation and environment destruction
// are deliberately outside this runtime lifecycle.
func Run(ctx context.Context, cfg *Config, logger *logrus.Logger, dependencies Dependencies) error {
	if dependencies.Listen == nil {
		dependencies.Listen = net.Listen
	}
	return run(ctx, cfg, logger, dependencies)
}

func run(ctx context.Context, cfg *Config, logger *logrus.Logger, dependencies runtimeDependencies) (resultErr error) {
	if ctx == nil || cfg == nil || logger == nil {
		return errors.New("current application runtime dependencies unavailable")
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	core := cfg.CoreConfig()
	if cfg.DataServices != nil && (dependencies.OpenDataServices == nil || cfg.DataServices.ExecutionEnabled && dependencies.DialDataServicesWorkflow == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("data services database, workflow and application lifecycle unavailable")
	}
	if cfg.SupplyMarket != nil && (dependencies.NewMarketStorage == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("supply market storage and application lifecycle unavailable")
	}
	if cfg.POD != nil && (dependencies.PreparePOD == nil || dependencies.OpenApprovedAssets == nil || dependencies.DialProductWorkflow == nil) {
		return errors.New("POD account, Asset and workflow lifecycle unavailable")
	}
	if cfg.Ecoservices != nil && cfg.Ecoservices.Enabled && (dependencies.OpenEcoservices == nil || dependencies.NewEcoservices == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("ecoservices runtime lifecycle unavailable")
	}
	var officialApplications *storeapp.OfficialApplicationRegistry
	if cfg.StoreCenter != nil && cfg.StoreCenter.Enabled {
		var err error
		officialApplications, err = prepareOfficialApplications(ctx, cfg.StoreCenter.OfficialApplications)
		if err != nil {
			return err
		}
		officialApplications, err = cfg.StoreCenter.TikTokShop.prepare(ctx, officialApplications)
		if err != nil {
			return err
		}
		officialApplications, err = cfg.StoreCenter.WalmartUS.prepare(ctx, officialApplications)
		if err != nil {
			return err
		}
		var shopifyChannelWindow storeapp.ShopifyChannelWindowReader
		if cfg.SupplyChain != nil {
			shopifyChannelWindow = ReadShopifyChannelWindowFile(cfg.SupplyChain.ShopifyChannelWindowFile)
		}
		officialApplications, err = cfg.StoreCenter.Shopify.prepare(ctx, officialApplications, cfg.ShopifyPairingTrial, shopifyChannelWindow)
		if err != nil {
			return err
		}
		officialApplications, err = cfg.StoreCenter.GoogleMerchant.prepare(ctx, officialApplications)
		if err != nil {
			return err
		}
	}
	// Bound all startup work from one origin. Keep the existing shorter
	// limit for opening dependencies, including identity and workflow clients.
	started := time.Now()
	assemblyContext, cancelAssembly := context.WithTimeout(ctx, 30*time.Second)
	defer cancelAssembly()
	startupContext, cancelStartup := context.WithTimeout(assemblyContext, 15*time.Second)
	defer cancelStartup()
	// Many openers fail closed. Retain the stage even if their public
	// error deliberately hides driver details.
	stage := "preparation"
	defer func() {
		if stage != "" && resultErr != nil {
			LogStartupStage(startupContext, logger, stage, started, resultErr)
		}
	}()
	var sheinTrial *SHEINUSTrialFiles
	if cfg.SheinUSTrialInputDir != nil {
		if dependencies.NewApplicationWithFeatures == nil {
			return errors.New("SHEIN US trial application composition is unavailable")
		}
		files, closeFiles, err := openSHEINUSTrialDirectory(*cfg.SheinUSTrialInputDir)
		if err != nil {
			return fmt.Errorf("open SHEIN US trial inputs: %w", err)
		}
		defer func() { resultErr = errors.Join(resultErr, closeFiles()) }()
		sheinTrial, err = loadSHEINUSTrialFiles(files)
		if err != nil {
			return fmt.Errorf("load SHEIN US trial approval: %w", err)
		}
	}
	var amazonFirstPage *AmazonFirstPageFiles
	if cfg.AmazonFirstPageInputDir != nil {
		if dependencies.NewApplicationWithFeatures == nil {
			return errors.New("Amazon first-page application composition is unavailable")
		}
		files, closeFiles, err := openSHEINUSTrialDirectory(*cfg.AmazonFirstPageInputDir)
		if err != nil {
			return fmt.Errorf("open Amazon first-page trial inputs: %w", err)
		}
		defer func() { resultErr = errors.Join(resultErr, closeFiles()) }()
		amazonFirstPage, err = loadAmazonFirstPageFiles(files)
		if err != nil {
			return fmt.Errorf("load Amazon first-page trial approval: %w", err)
		}
	}
	if cfg.Referrals.Enabled {
		if dependencies.OpenReferrals == nil || dependencies.NewReferralsApplication == nil {
			return errors.New("current application referrals lifecycle unavailable")
		}
		secrets, err := cfg.Referrals.Prepare(startupContext)
		if err != nil {
			return err
		}
		core.Referrals.Prepared = secrets
		defer secrets.HTTPClient.CloseIdleConnections()
	}
	if dependencies.ShutdownTimeout <= 0 {
		dependencies.ShutdownTimeout = 10 * time.Second
	}
	if dependencies.IdentityPreflight == nil || dependencies.OpenSourceAccount == nil || dependencies.CloseDatabase == nil {
		return errors.New("current application database lifecycle unavailable")
	}
	if cfg.AgentCustomizationDatabase != nil && (dependencies.OpenAgentCustomization == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("agent customization runtime lifecycle unavailable")
	}
	if cfg.ProductAcquisitionDatabase != nil && dependencies.OpenProductAcquisition == nil {
		return errors.New("current product acquisition lifecycle unavailable")
	}
	if cfg.StoreCenter != nil && cfg.StoreCenter.Enabled && (dependencies.OpenStoreCenter == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("store center runtime lifecycle unavailable")
	}
	if cfg.LocalTrial != nil && (dependencies.OpenLocalTrial == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("local trial runtime lifecycle unavailable")
	}
	if cfg.Knowledge != nil && cfg.Knowledge.Enabled && (dependencies.OpenKnowledge == nil || dependencies.NewKnowledge == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("knowledge runtime lifecycle unavailable")
	}
	if cfg.MarketResearch != nil && (dependencies.OpenMarketResearch == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("market research lifecycle unavailable")
	}
	if cfg.ProjectCenter != nil && (dependencies.OpenProjectCenter == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("project center lifecycle unavailable")
	}
	if cfg.ToolMarket != nil && (dependencies.OpenToolMarket == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("tool market lifecycle unavailable")
	}
	if cfg.ReportCenter != nil && (dependencies.OpenReportCenter == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("report center lifecycle unavailable")
	}
	if cfg.ProductAgent != nil && (dependencies.OpenProductAgent == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("product agent lifecycle unavailable")
	}
	if cfg.AIWorkbench != nil && cfg.AIWorkbench.Enabled && (dependencies.OpenAIWorkbench == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("AI Workbench lifecycle unavailable")
	}
	if cfg.AIWorkbench != nil && cfg.AIWorkbench.Schedules != nil && dependencies.DialProductWorkflow == nil {
		return errors.New("scheduled Workbench Temporal lifecycle unavailable")
	}
	if cfg.ImageAgent != nil && (dependencies.OpenImageAgent == nil || dependencies.NewApplicationWithFeatures == nil || (cfg.ImageAgent.WorkerConfigFile == "" && dependencies.DialImageAgentWorkflow == nil)) {
		return errors.New("current image agent owner and organization workflow lifecycle unavailable")
	}
	if cfg.ImageAgent != nil && cfg.ImageAgent.WorkerConfigFile != "" && (dependencies.OpenApprovedAssets == nil || cfg.ImageAgent.Generation.Enabled && (dependencies.OpenImageSetWorker == nil || dependencies.DialImageSetWorkflow == nil)) {
		return errors.New("full image set worker lifecycle unavailable")
	}
	if cfg.SupplyChain != nil && (dependencies.OpenApprovedAssets == nil || dependencies.NewApplicationWithFeatures == nil ||
		!cfg.ShopifyPreviewOnly() && dependencies.DialProductWorkflow == nil) {
		return errors.New("supply chain runtime dependencies unavailable")
	}
	if (cfg.SourceMaterials != nil || cfg.SheinOfflineRecords != nil || cfg.ControlledLocalDraft != nil) && (dependencies.OpenApprovedAssets == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("source materials Asset runtime dependencies unavailable")
	}
	if (cfg.PrivateDraftTrial != nil || cfg.SupplyCompletionDrafts) && dependencies.NewApplicationWithFeatures == nil {
		return errors.New("private draft trial composition unavailable")
	}
	if cfg.AccountAuditUsage != nil && (dependencies.OpenAccountAuditUsage == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("account audit usage read-only lifecycle unavailable")
	}
	if cfg.ShopifyMediaTrialPreparation != nil && (dependencies.OpenApprovedAssets == nil || dependencies.OpenMembership == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("Shopify media preparation lifecycle unavailable")
	}
	if cfg.CommercialOwnerDatabase != nil && dependencies.OpenCommercialOwner == nil {
		return errors.New("current commercial owner lifecycle unavailable")
	}
	if cfg.MoneyOwnerDatabase != nil && (dependencies.OpenMoneyOwner == nil || dependencies.NewApplicationWithFeatures == nil) {
		return errors.New("current money owner lifecycle unavailable")
	}
	if cfg.Referrals.Enabled && dependencies.OpenReferrals == nil {
		return errors.New("current application referrals lifecycle unavailable")
	}
	if cfg.Membership != nil && dependencies.OpenMembership == nil {
		return errors.New("membership runtime dependencies unavailable")
	}
	if dependencies.NewApplicationWithFeatures == nil {
		if cfg.CommercialOwnerDatabase != nil {
			return errors.New("current application combined commercial owner lifecycle unavailable")
		}
		if cfg.Membership != nil && (cfg.ProductAcquisitionDatabase != nil || cfg.Referrals.Enabled) {
			return errors.New("current application combined membership lifecycle unavailable")
		}
		if cfg.Membership != nil && dependencies.NewApplicationWithMembership == nil {
			return errors.New("membership runtime dependencies unavailable")
		}
		if cfg.Referrals.Enabled && cfg.ProductAcquisitionDatabase == nil && dependencies.NewReferralsApplication == nil {
			return errors.New("current application referrals lifecycle unavailable")
		}
	}
	stage = "identity"
	if err := dependencies.IdentityPreflight(startupContext, cfg.Identity); err != nil {
		return fmt.Errorf("verify identity provider readiness: %w", err)
	}
	if err := startupContext.Err(); err != nil {
		return fmt.Errorf("current application startup canceled: %w", err)
	}

	LogStartupStage(startupContext, logger, "identity", started, nil)
	stage = "dependencies"
	sourceAccountDB, err := dependencies.OpenSourceAccount(startupContext, cfg.SourceAccountDatabase)
	if err != nil {
		return fmt.Errorf("open existing source account database: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(sourceAccountDB)) }()
	if err := startupContext.Err(); err != nil {
		return fmt.Errorf("current application startup canceled: %w", err)
	}

	var commercialOwnerDB *gorm.DB
	if cfg.CommercialOwnerDatabase != nil {
		commercialOwnerDB, err = dependencies.OpenCommercialOwner(startupContext, *cfg.CommercialOwnerDatabase)
		if err != nil {
			return fmt.Errorf("open existing commercial owner database: %w", err)
		}
		if commercialOwnerDB == nil || commercialOwnerDB == sourceAccountDB {
			return errors.New("commercial owner database unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(commercialOwnerDB)) }()
		if err := startupContext.Err(); err != nil {
			return fmt.Errorf("current application startup canceled: %w", err)
		}
	}

	var moneyOwnerDB *gorm.DB
	if cfg.MoneyOwnerDatabase != nil {
		moneyOwnerDB, err = dependencies.OpenMoneyOwner(startupContext, *cfg.MoneyOwnerDatabase)
		if err != nil {
			return errors.New("open existing money owner database failed")
		}
		if moneyOwnerDB == nil || moneyOwnerDB == sourceAccountDB || moneyOwnerDB == commercialOwnerDB {
			return errors.New("money owner database unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(moneyOwnerDB)) }()
	}
	// Fixed Shopify media serving has no capacity writers. Check the retained
	// owner before the irreversible first-process journal installation.
	if cfg.ShopifyMediaTrial != nil || cfg.ShopifyMediaTrialPreparation != nil {
		if err = prepareStorageCapacity(startupContext, cfg, commercialOwnerDB, nil, nil, nil, nil); err != nil {
			return err
		}
	}
	var productDB *gorm.DB
	if cfg.ProductAcquisitionDatabase != nil {
		productDB, err = dependencies.OpenProductAcquisition(startupContext, *cfg.ProductAcquisitionDatabase)
		if err != nil {
			return fmt.Errorf("open existing product acquisition database: %w", err)
		}
		if productDB == nil || productDB == sourceAccountDB || productDB == commercialOwnerDB {
			return errors.New("current product acquisition database unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(productDB)) }()
		if err := startupContext.Err(); err != nil {
			return fmt.Errorf("current application startup canceled: %w", err)
		}
	}
	var storeDB *gorm.DB
	var shopifyMediaDB *gorm.DB
	var shopifyMediaFreezeDB *gorm.DB
	var shopifyMediaLive *shopifyguard.LiveIsolation
	var shopifyMediaRecovery *shopifyguard.UnusedMediaRecovery
	var shopifyMediaRestartReadOnly bool
	var membershipDB *gorm.DB
	if trial := cfg.ShopifyMediaTrial; trial != nil {
		if dependencies.OpenShopifyMediaServingRO == nil || dependencies.OpenShopifyMediaServing == nil || dependencies.OpenShopifyMediaInitializer == nil ||
			dependencies.OpenMembership == nil || productDB == nil || dependencies.NewApplicationWithFeatures == nil {
			return errors.New("isolated Shopify media runtime lifecycle unavailable")
		}
		membershipDB, err = dependencies.OpenMembership(startupContext, trial.RolePolicyDatabase)
		if err != nil || membershipDB == nil || membershipDB == sourceAccountDB || membershipDB == commercialOwnerDB || membershipDB == moneyOwnerDB || membershipDB == productDB {
			return errors.New("isolated Shopify organization role policy unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(membershipDB)) }()
		storeDB, err = dependencies.OpenStoreCenter(startupContext, cfg.StoreCenter.Database)
		if err != nil || storeDB == nil || storeDB == sourceAccountDB || storeDB == commercialOwnerDB || storeDB == moneyOwnerDB || storeDB == productDB || storeDB == membershipDB {
			return errors.New("isolated Shopify Store pool unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(storeDB)) }()
		inspectionDB, openErr := dependencies.OpenShopifyMediaServingRO(startupContext, trial.ProductMediaServing)
		if openErr != nil || inspectionDB == nil || inspectionDB == productDB {
			return errors.New("open Shopify media evidence reader failed")
		}
		state, inspectErr := shopifyguard.InspectMediaTrialInstall(startupContext, inspectionDB)
		if inspectErr != nil {
			_ = dependencies.CloseDatabase(inspectionDB)
			return errors.New("Shopify media journal is partial or unavailable; refusing to reinstall")
		}
		if trial.RecoverUnused && state != shopifyguard.MediaTrialInstallExisting {
			_ = dependencies.CloseDatabase(inspectionDB)
			return errors.New("unused Shopify media recovery requires the existing installed journal")
		}
		if state == shopifyguard.MediaTrialInstallExisting {
			shopifyMediaDB = inspectionDB
			shopifyMediaRestartReadOnly = true
			shopifyMediaFreezeDB, openErr = dependencies.OpenShopifyMediaServing(startupContext, trial.ProductMediaServing)
			if openErr != nil || shopifyMediaFreezeDB == nil || shopifyMediaFreezeDB == shopifyMediaDB {
				_ = dependencies.CloseDatabase(shopifyMediaDB)
				return errors.New("open Shopify uninstall freeze pool failed")
			}
			if trial.RecoverUnused {
				shopifyMediaRecovery, err = shopifyguard.InspectUnusedMediaRecovery(startupContext, shopifyMediaFreezeDB, trial.ProductMediaServing.Database)
				if err == nil && shopifyMediaRecovery != nil {
					err = storecenter.VerifyShopifyMediaTrialStartup(startupContext, storeDB, trial.StoreWindow(), time.Now())
				}
				if err != nil {
					_ = dependencies.CloseDatabase(shopifyMediaDB)
					_ = dependencies.CloseDatabase(shopifyMediaFreezeDB)
					return fmt.Errorf("verify unused isolated Shopify media recovery: %w", err)
				}
				if shopifyMediaRecovery != nil {
					if err := dependencies.CloseDatabase(shopifyMediaDB); err != nil {
						_ = dependencies.CloseDatabase(shopifyMediaFreezeDB)
						return errors.New("close Shopify media inspection pool before recovery failed")
					}
					shopifyMediaDB = shopifyMediaFreezeDB
					shopifyMediaRestartReadOnly = false
				}
			}
		} else {
			if err := dependencies.CloseDatabase(inspectionDB); err != nil {
				return errors.New("close Shopify media inspection pool failed")
			}
			if err := storecenter.VerifyShopifyMediaTrialStartup(startupContext, storeDB, trial.StoreWindow(), time.Now()); err != nil {
				return fmt.Errorf("verify isolated Shopify Store service window before Product initialization: %w", err)
			}
			shopifyMediaDB, err = dependencies.OpenShopifyMediaServing(startupContext, trial.ProductMediaServing)
			if err != nil || shopifyMediaDB == nil || shopifyMediaDB == productDB {
				return errors.New("open Shopify media serving pool failed")
			}
			shopifyMediaFreezeDB = shopifyMediaDB
			initializer, initErr := dependencies.OpenShopifyMediaInitializer(startupContext, trial.ProductInitializer)
			if initErr != nil || initializer == nil || initializer == productDB || initializer == shopifyMediaDB {
				_ = dependencies.CloseDatabase(shopifyMediaDB)
				return errors.New("open Shopify media initializer failed")
			}
			shopifyMediaLive, initErr = shopifyguard.InstallIsolated(startupContext, initializer)
			if initErr == nil {
				initErr = submissionstore.InstallIsolatedShopifyMediaSchema(startupContext, initializer, shopifyMediaLive)
			}
			if initErr == nil {
				initErr = shopifyguard.GrantIsolatedMediaServingPermissions(startupContext, initializer)
			}
			if initErr == nil {
				initErr = shopifyguard.HandoffIsolatedMediaServingPool(startupContext, initializer, shopifyMediaDB, shopifyMediaLive)
			}
			closeErr := dependencies.CloseDatabase(initializer)
			if initErr != nil || closeErr != nil {
				_ = dependencies.CloseDatabase(shopifyMediaDB)
				return errors.Join(errors.New("Shopify media pool handoff failed"), initErr, closeErr)
			}
		}
		defer func(db *gorm.DB) { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(db)) }(shopifyMediaDB)
		if shopifyMediaFreezeDB != nil && shopifyMediaFreezeDB != shopifyMediaDB {
			defer func(db *gorm.DB) { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(db)) }(shopifyMediaFreezeDB)
		}
	}
	var agentDB, agentReviewDB, agentAssetDB *gorm.DB
	if cfg.ProductAgent != nil {
		targets := []struct {
			cfg  DatabaseConfig
			dest **gorm.DB
		}{{cfg.ProductAgent.Database, &agentDB}}
		if cfg.ProductAgent.Enabled {
			targets = append(targets, struct {
				cfg  DatabaseConfig
				dest **gorm.DB
			}{cfg.ProductAgent.ReviewDatabase, &agentReviewDB})
			if !cfg.ProductAgent.ContentTitleOnly && !cfg.ProductAgent.ContentOnly {
				targets = append(targets, struct {
					cfg  DatabaseConfig
					dest **gorm.DB
				}{cfg.ProductAgent.AssetDatabase, &agentAssetDB})
			}
		}
		for _, target := range targets {
			pool, openErr := dependencies.OpenProductAgent(startupContext, target.cfg)
			if openErr != nil {
				return errors.New("open existing product agent owner database failed")
			}
			if pool == nil {
				return errors.New("product agent owner pool unavailable")
			}
			*target.dest = pool
			defer func(db *gorm.DB) { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(db)) }(pool)
		}
	}
	var titlePilotPools map[string]*gorm.DB
	if cfg.TitlePilot != nil {
		titlePilotPools = map[string]*gorm.DB{"identity": sourceAccountDB, "product": productDB, "review": agentReviewDB,
			"asset": agentAssetDB, "run": agentDB, "commercial": commercialOwnerDB}
		if err := cfg.verifyTitlePilotDatabases(startupContext, titlePilotPools); err != nil {
			return err
		}
	}
	var workbenchDB *gorm.DB
	var notificationDB *gorm.DB
	if cfg.NotificationCenterDatabase != nil {
		if dependencies.OpenNotificationCenter == nil || dependencies.NewApplicationWithFeatures == nil {
			return errors.New("notification center dependencies unavailable")
		}
		notificationDB, err = dependencies.OpenNotificationCenter(startupContext, *cfg.NotificationCenterDatabase)
		if err != nil || notificationDB == nil || notificationDB == sourceAccountDB || notificationDB == commercialOwnerDB || notificationDB == productDB || notificationDB == agentDB {
			return errors.New("notification center requires an independent existing database")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(notificationDB)) }()
	}
	if cfg.AIWorkbench != nil && cfg.AIWorkbench.Enabled {
		workbenchDB, err = dependencies.OpenAIWorkbench(startupContext, cfg.AIWorkbench.Database)
		if err != nil || workbenchDB == nil || workbenchDB == agentDB {
			return errors.New("open existing AI Workbench runtime database failed")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(workbenchDB)) }()
	}
	var imageDB *gorm.DB
	var imageWorkflow imageagent.WorkflowClient
	var imageWorkerDB *gorm.DB
	var imageWorkerConfig *coreconfig.Config
	var imageTemporal client.Client
	var imageWorker appruntime.ImageAgentWorker
	if cfg.ImageAgent != nil {
		imageDB, err = dependencies.OpenImageAgent(startupContext, cfg.ImageAgent.Database)
		if err != nil {
			return fmt.Errorf("open existing image agent owner database: %w", err)
		}
		if imageDB == nil || imageDB == sourceAccountDB || imageDB == commercialOwnerDB || imageDB == productDB {
			return errors.New("current image agent owner database unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(imageDB)) }()
		var closeWorkflow func() error
		if cfg.ImageAgent.WorkerConfigFile != "" {
			if cfg.ImageAgent.Generation.Enabled {
				imageWorkerConfig, imageWorkerDB, err = dependencies.OpenImageSetWorker(startupContext, cfg.ImageAgent.WorkerConfigFile, cfg.ImageAgent.Database)
				if err != nil || imageWorkerConfig == nil || imageWorkerDB == nil || imageWorkerDB == imageDB {
					return errors.New("open existing full image worker pool failed")
				}
				defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(imageWorkerDB)) }()
				imageTemporal, closeWorkflow, err = dependencies.DialImageSetWorkflow(startupContext, cfg.ImageAgent.TemporalAddress, cfg.ImageAgent.TemporalNamespace)
				if imageTemporal != nil {
					imageWorkflow = imagetemporal.NewOrganizationClient(imageTemporal)
				}
			}
		} else {
			imageWorkflow, closeWorkflow, err = dependencies.DialImageAgentWorkflow(startupContext, cfg.ImageAgent.TemporalAddress, cfg.ImageAgent.TemporalNamespace)
		}
		if err != nil {
			return fmt.Errorf("connect organization image agent workflow: %w", err)
		}
		if (cfg.ImageAgent.WorkerConfigFile == "" || cfg.ImageAgent.Generation.Enabled) && (imageWorkflow == nil || closeWorkflow == nil) {
			return errors.New("organization image agent workflow unavailable")
		}
		if closeWorkflow != nil {
			defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
		}
	}
	var auditImageDB, auditProductDB *gorm.DB
	if cfg.AccountAuditUsage != nil {
		for _, target := range []struct {
			cfg  DatabaseConfig
			dest **gorm.DB
		}{
			{cfg.AccountAuditUsage.Image, &auditImageDB},
			{cfg.AccountAuditUsage.Product, &auditProductDB},
		} {
			if target.cfg == (DatabaseConfig{}) {
				continue // Config validation binds this namespace to its enabled Agent.
			}
			pool, openErr := dependencies.OpenAccountAuditUsage(startupContext, target.cfg)
			if openErr != nil {
				return fmt.Errorf("open account audit %s read-only owner: %w", target.cfg.Database, openErr)
			}
			if pool == nil || pool == sourceAccountDB || pool == commercialOwnerDB || pool == productDB || pool == imageDB || pool == auditImageDB {
				return errors.New("account audit usage requires independent owner pools")
			}
			*target.dest = pool
			defer func(db *gorm.DB) { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(db)) }(pool)
		}
		for _, target := range []struct {
			namespace string
			pool      *gorm.DB
		}{{"image", auditImageDB}, {"product", auditProductDB}} {
			if target.pool == nil {
				continue
			}
			if _, err := aistore.NewGormInvocationRecorder(target.pool).ListObservedUsage(startupContext, "__account_audit_probe__", target.namespace, 1, nil); err != nil {
				return fmt.Errorf("account audit %s usage owner unreadable: %w", target.namespace, err)
			}
		}
	}
	var referralDB *gorm.DB
	var stopReferralMaturity func()
	if cfg.Referrals.Enabled {
		referralDB, err = dependencies.OpenReferrals(startupContext, cfg.Referrals.Database)
		if err != nil {
			return fmt.Errorf("open existing referral database: %w", err)
		}
		if referralDB == nil || referralDB == sourceAccountDB || referralDB == commercialOwnerDB || referralDB == productDB {
			return errors.New("current application referral database unavailable")
		}
		defer func() {
			if stopReferralMaturity != nil {
				stopReferralMaturity()
			}
			resultErr = errors.Join(resultErr, dependencies.CloseDatabase(referralDB))
		}()
		if err := startupContext.Err(); err != nil {
			return fmt.Errorf("current application startup canceled: %w", err)
		}
	}
	var membershipDatabase *DatabaseConfig
	if cfg.Membership != nil {
		membershipDatabase = &cfg.Membership.Database
	}
	if p := cfg.ShopifyMediaTrialPreparation; p != nil {
		membershipDatabase = &p.RolePolicyDatabase
	}
	if membershipDatabase != nil {
		membershipDB, err = dependencies.OpenMembership(startupContext, *membershipDatabase)
		if err != nil {
			return fmt.Errorf("open existing membership database: %w", err)
		}
		if membershipDB == nil || membershipDB == sourceAccountDB || membershipDB == commercialOwnerDB || membershipDB == productDB || membershipDB == referralDB {
			return errors.New("membership requires an independent database pool")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(membershipDB)) }()
		if err := startupContext.Err(); err != nil {
			return fmt.Errorf("membership startup canceled: %w", err)
		}
	}

	if cfg.StoreCenter != nil && cfg.StoreCenter.Enabled && storeDB == nil {
		for _, target := range []struct {
			config DatabaseConfig
			open   func(context.Context, DatabaseConfig) (*gorm.DB, error)
			dest   **gorm.DB
		}{
			{cfg.StoreCenter.Database, dependencies.OpenStoreCenter, &storeDB},
		} {
			pool, openErr := target.open(startupContext, target.config)
			if openErr != nil {
				return fmt.Errorf("open store center database: %w", openErr)
			}
			if pool == nil {
				return errors.New("store center database unavailable")
			}
			for _, existing := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, imageDB, referralDB, membershipDB, storeDB} {
				if pool == existing {
					return errors.New("store center requires independently owned pools")
				}
			}
			*target.dest = pool
			defer func(db *gorm.DB) { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(db)) }(pool)
			if err := startupContext.Err(); err != nil {
				return err
			}
		}
	}
	var approvedAssetDB *gorm.DB
	var imageAssetDB *gorm.DB
	var listingWorkflow client.Client
	var listingWorker listingapp.OperationWorker
	var assetConfig *DatabaseConfig
	if cfg.SheinOfflineRecords != nil {
		assetConfig = &cfg.SheinOfflineRecords.AssetDatabase
	}
	if cfg.SourceMaterials != nil {
		assetConfig = &cfg.SourceMaterials.AssetDatabase
	}
	if cfg.SupplyChain != nil {
		assetConfig = &cfg.SupplyChain.AssetDatabase
	}
	if cfg.ControlledLocalDraft != nil {
		assetConfig = &cfg.ControlledLocalDraft.AssetDatabase
	}
	if cfg.ShopifyMediaTrial != nil {
		assetConfig = &cfg.ShopifyMediaTrial.AssetDatabase
	}
	if p := cfg.ShopifyMediaTrialPreparation; p != nil {
		assetConfig = &p.AssetDatabase
	}
	if cfg.ImageAgent != nil && cfg.ImageAgent.WorkerConfigFile != "" {
		assetConfig = &cfg.ImageAgent.AssetDatabase
	}
	if assetConfig != nil {
		pool, openErr := dependencies.OpenApprovedAssets(startupContext, *assetConfig)
		if openErr != nil || pool == nil {
			return errors.New("open current Asset runtime owner failed")
		}
		for _, existing := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, imageWorkerDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, notificationDB} {
			if pool == existing {
				return errors.New("current Asset requires its narrow independently opened pool")
			}
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(pool)) }()
		if cfg.SupplyChain != nil || cfg.SourceMaterials != nil || cfg.SheinOfflineRecords != nil || cfg.ControlledLocalDraft != nil || cfg.ShopifyMediaTrial != nil || cfg.ShopifyMediaTrialPreparation != nil {
			approvedAssetDB = pool
		}
		if cfg.ImageAgent != nil && cfg.ImageAgent.WorkerConfigFile != "" {
			imageAssetDB = pool
		}
	}
	if s := cfg.SupplyChain; s != nil && !cfg.ShopifyPreviewOnly() {
		var closeWorkflow func() error
		listingWorkflow, closeWorkflow, err = dependencies.DialProductWorkflow(startupContext, s.TemporalAddress, s.TemporalNamespace)
		if err != nil || listingWorkflow == nil || closeWorkflow == nil {
			return errors.New("supply workflow runtime unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
	}
	var observationWorkflow client.Client
	var observationLifecycle *observationruntime.Lifecycle
	observationHistoryOnly := cfg.StoreCenter != nil && cfg.StoreCenter.Observations.HistoryOnly()
	if cfg.StoreCenter != nil && cfg.StoreCenter.Observations != nil && !observationHistoryOnly {
		observationLifecycle = &observationruntime.Lifecycle{}
		settings := cfg.StoreCenter.Observations
		if cfg.SupplyChain != nil && cfg.SupplyChain.TemporalAddress == settings.TemporalAddress && cfg.SupplyChain.TemporalNamespace == settings.TemporalNamespace {
			observationWorkflow = listingWorkflow
		} else {
			if dependencies.DialStoreObservationsWorkflow == nil {
				return errors.New("Store observation workflow dial unavailable")
			}
			var closeWorkflow func() error
			observationWorkflow, closeWorkflow, err = dependencies.DialStoreObservationsWorkflow(startupContext, settings.TemporalAddress, settings.TemporalNamespace)
			if err != nil || observationWorkflow == nil || closeWorkflow == nil {
				return errors.New("Store observation workflow unavailable")
			}
			defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
		}
	}
	var fulfillmentConfiguration *fulfillmentapp.Configuration
	var fulfillmentWorkflow client.Client
	var fulfillmentLifecycle fulfillmentruntime.Lifecycle
	if cfg.Fulfillment != nil {
		fulfillmentConfiguration, err = cfg.Fulfillment.prepare(startupContext)
		if err != nil {
			return err
		}
		settings := cfg.Fulfillment
		if observationWorkflow != nil && cfg.StoreCenter != nil && cfg.StoreCenter.Observations != nil && cfg.StoreCenter.Observations.TemporalAddress == settings.TemporalAddress && cfg.StoreCenter.Observations.TemporalNamespace == settings.TemporalNamespace {
			fulfillmentWorkflow = observationWorkflow
		} else {
			if dependencies.DialStoreObservationsWorkflow == nil {
				return errors.New("fulfillment Temporal dial unavailable")
			}
			var closeWorkflow func() error
			fulfillmentWorkflow, closeWorkflow, err = dependencies.DialStoreObservationsWorkflow(startupContext, settings.TemporalAddress, settings.TemporalNamespace)
			if err != nil || fulfillmentWorkflow == nil || closeWorkflow == nil {
				return errors.New("fulfillment Temporal runtime unavailable")
			}
			defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
		}
	}
	var trialDB *gorm.DB
	if cfg.LocalTrial != nil {
		trialDB, err = dependencies.OpenLocalTrial(startupContext, cfg.LocalTrial.Database)
		if err != nil {
			return fmt.Errorf("open isolated local trial database: %w", err)
		}
		if trialDB == nil {
			return errors.New("isolated local trial database unavailable")
		}
		for _, existing := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, imageAssetDB} {
			if trialDB == existing {
				return errors.New("local trial requires its dedicated runtime pool")
			}
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(trialDB)) }()
	}
	if dependencies.Listen == nil {
		return errors.New("current application serving lifecycle unavailable")
	}
	var knowledgeService *knowledge.Service
	var ecoservicesRuntime *EcoservicesRuntime
	if cfg.Ecoservices != nil && cfg.Ecoservices.Enabled {
		pool, openErr := dependencies.OpenEcoservices(startupContext, cfg.Ecoservices.Database)
		if openErr != nil || pool == nil {
			return errors.New("ecoservices owner database unavailable")
		}
		for _, existing := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB} {
			if pool == existing {
				return errors.New("ecoservices requires an independent owner pool")
			}
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(pool)) }()
		ecoservicesRuntime, err = dependencies.NewEcoservices(startupContext, pool, cfg.Ecoservices)
		if err != nil || ecoservicesRuntime == nil || ecoservicesRuntime.DB != pool {
			return errors.New("ecoservices runtime dependencies unavailable")
		}
	}
	var knowledgeProcessor *knowledge.Processor
	var knowledgeDB *gorm.DB
	if cfg.Knowledge != nil && cfg.Knowledge.Enabled {
		pool, openErr := dependencies.OpenKnowledge(startupContext, cfg.Knowledge.Database)
		if openErr != nil || pool == nil {
			return errors.New("knowledge database unavailable")
		}
		for _, existing := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, imageDB, referralDB, membershipDB, storeDB, imageAssetDB} {
			if existing == pool {
				return errors.New("knowledge requires an independently owned pool")
			}
		}
		if ecoservicesRuntime != nil && ecoservicesRuntime.DB == pool {
			return errors.New("knowledge and ecoservices require independent owner pools")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(pool)) }()
		knowledgeService, knowledgeProcessor, err = dependencies.NewKnowledge(startupContext, pool, cfg.Knowledge)
		knowledgeDB = pool
		if err != nil || knowledgeService == nil || knowledgeProcessor == nil {
			return errors.New("knowledge dependencies unavailable")
		}
	}
	if dependencies.NewApplicationWithFeatures == nil && commercialOwnerDB == nil && productDB == nil && referralDB == nil && membershipDB == nil && dependencies.NewApplication == nil {
		return errors.New("current application serving lifecycle unavailable")
	}
	var sourceMediaStorage productsourcing.SourceMediaStorage
	if cfg.SourceMedia != nil {
		sourceMediaStorage, err = NewSourceMediaStorage(*cfg.SourceMedia, cfg.SourceMediaIsolatedTrial)
		if err != nil {
			return errors.New("source media storage unavailable")
		}
	}
	var customizationDB *gorm.DB
	if cfg.ShopifyMediaTrial == nil && cfg.ShopifyMediaTrialPreparation == nil {
		if err = prepareStorageCapacity(startupContext, cfg, commercialOwnerDB, knowledgeService, knowledgeProcessor, imageWorkerConfig, ecoservicesRuntime); err != nil {
			return err
		}
	}
	chatImageStorage, err := prepareChatImageStorage(startupContext, cfg, commercialOwnerDB)
	if err != nil {
		return err
	}
	if cfg.AgentCustomizationDatabase != nil {
		customizationDB, err = dependencies.OpenAgentCustomization(startupContext, *cfg.AgentCustomizationDatabase)
		if err != nil || customizationDB == nil {
			return errors.New("agent customization owner database unavailable")
		}
		others := []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, imageWorkerDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB, knowledgeDB}
		if ecoservicesRuntime != nil {
			others = append(others, ecoservicesRuntime.DB)
		}
		for _, other := range others {
			if other == customizationDB {
				return errors.New("agent customization requires an independent owner pool")
			}
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(customizationDB)) }()
		if err := startupContext.Err(); err != nil {
			return fmt.Errorf("current application startup canceled: %w", err)
		}
	}
	var toolMarketDB *gorm.DB
	if cfg.ToolMarket != nil {
		toolMarketDB, err = dependencies.OpenToolMarket(startupContext, cfg.ToolMarket.Database)
		if err != nil || toolMarketDB == nil {
			return errors.New("tool market database unavailable")
		}
		for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB, customizationDB} {
			if other == toolMarketDB {
				return errors.New("tool market requires its independent owner pool")
			}
		}
		if ecoservicesRuntime != nil && ecoservicesRuntime.DB == toolMarketDB {
			return errors.New("tool market requires its independent owner pool")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(toolMarketDB)) }()
	}
	var projectDB *gorm.DB
	if cfg.ProjectCenter != nil {
		projectDB, err = dependencies.OpenProjectCenter(startupContext, cfg.ProjectCenter.Database)
		if err != nil || projectDB == nil {
			return errors.New("project center database unavailable")
		}
		for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB, toolMarketDB, customizationDB} {
			if projectDB == other {
				return errors.New("project center requires independent pool")
			}
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(projectDB)) }()
	}
	var server *http.Server
	var reportDB *gorm.DB
	if cfg.ReportCenter != nil {
		reportDB, err = dependencies.OpenReportCenter(startupContext, cfg.ReportCenter.Database)
		if reportDB != nil {
			for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, toolMarketDB, customizationDB, projectDB, knowledgeDB, imageAssetDB, imageWorkerDB} {
				if reportDB == other {
					return errors.New("report center requires its independent owner pool")
				}
			}
			if ecoservicesRuntime != nil && reportDB == ecoservicesRuntime.DB {
				return errors.New("report center requires its independent owner pool")
			}
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(reportDB)) }()
		}
		if err != nil || reportDB == nil {
			return errors.New("report center database unavailable")
		}
	}
	var marketStorage supplymarket.PrivateFileStorage
	var catalogProtection podapp.CatalogCredentialProtection
	if cfg.SupplyMarket != nil {
		marketStorage, err = dependencies.NewMarketStorage(startupContext, cfg.SupplyMarket)
		if err != nil || marketStorage == nil {
			return errors.New("private supply market storage unavailable")
		}
		if p := cfg.SupplyMarket.CatalogCredentials; p != nil {
			catalogProtection, err = p.protection()
			if err != nil {
				return err
			}
		}
	}
	var podCredentials sds.CredentialSource
	var podAssetDB *gorm.DB
	var podWorkflow client.Client
	var podWorker podapp.Worker
	if p := cfg.POD; p != nil {
		podCredentials, err = dependencies.PreparePOD(startupContext, p)
		if err != nil || podCredentials == nil {
			return errors.New("POD platform account is unavailable or unverified")
		}
		if cfg.SupplyChain != nil && sameDatabaseTarget(p.AssetDatabase, cfg.SupplyChain.AssetDatabase) {
			podAssetDB = approvedAssetDB
		} else {
			podAssetDB, err = dependencies.OpenApprovedAssets(startupContext, p.AssetDatabase)
			if err != nil || podAssetDB == nil {
				return errors.New("open current POD Asset owner failed")
			}
			for _, existing := range []*gorm.DB{sourceAccountDB, productDB, commercialOwnerDB, moneyOwnerDB, storeDB, notificationDB, agentDB, agentReviewDB, agentAssetDB, imageDB, workbenchDB, toolMarketDB, projectDB, customizationDB, reportDB} {
				if podAssetDB == existing {
					return errors.New("POD requires its narrow independent Asset pool")
				}
			}
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(podAssetDB)) }()
		}
		if cfg.SupplyChain != nil && p.TemporalAddress == cfg.SupplyChain.TemporalAddress && p.TemporalNamespace == cfg.SupplyChain.TemporalNamespace {
			podWorkflow = listingWorkflow
		} else {
			var closeWorkflow func() error
			podWorkflow, closeWorkflow, err = dependencies.DialProductWorkflow(startupContext, p.TemporalAddress, p.TemporalNamespace)
			if closeWorkflow != nil {
				defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
			}
			if err != nil || podWorkflow == nil || closeWorkflow == nil {
				return errors.New("POD workflow unavailable")
			}
		}
	}
	var dataDB *gorm.DB
	var dataWorkflow client.Client
	var dataWorker dataservicesruntime.Worker
	var dataProvider dataservicesapp.RuntimeProvider
	if d := cfg.DataServices; d != nil {
		dataDB, err = dependencies.OpenDataServices(startupContext, d.Database)
		if dataDB != nil {
			for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB, imageWorkerDB, toolMarketDB, customizationDB, projectDB, reportDB, knowledgeDB, podAssetDB} {
				if dataDB == other {
					return errors.New("data services require their bounded Product serving pool")
				}
			}
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(dataDB)) }()
		}
		if err != nil || dataDB == nil {
			return errors.New("data services Product database unavailable")
		}
		if d.ExecutionEnabled {
			dataProvider, err = amazon.New(amazon.Options{ExecutablePath: d.BrowserExecutable, DriverDirectory: d.DriverDirectory, EnabledSites: d.EnabledSites})
			if err != nil || dataProvider.Ready(startupContext) != nil {
				return errors.New("data services browser runtime is not installed or mismatches its explicit configuration")
			}
			if cfg.SupplyChain != nil && d.TemporalAddress == cfg.SupplyChain.TemporalAddress && d.TemporalNamespace == cfg.SupplyChain.TemporalNamespace {
				dataWorkflow = listingWorkflow
			} else if cfg.POD != nil && d.TemporalAddress == cfg.POD.TemporalAddress && d.TemporalNamespace == cfg.POD.TemporalNamespace {
				dataWorkflow = podWorkflow
			} else if cfg.ImageAgent != nil && imageTemporal != nil && d.TemporalAddress == cfg.ImageAgent.TemporalAddress && d.TemporalNamespace == cfg.ImageAgent.TemporalNamespace {
				dataWorkflow = imageTemporal
			} else {
				var closeWorkflow func() error
				dataWorkflow, closeWorkflow, err = dependencies.DialDataServicesWorkflow(startupContext, d.TemporalAddress, d.TemporalNamespace)
				if closeWorkflow != nil {
					defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
				}
				if err != nil || dataWorkflow == nil || closeWorkflow == nil {
					return errors.New("data services workflow unavailable")
				}
			}
		}
	}
	var researchDB *gorm.DB
	if cfg.MarketResearch != nil {
		researchDB, err = dependencies.OpenMarketResearch(startupContext, cfg.MarketResearch.Database)
		if researchDB != nil {
			for _, other := range []*gorm.DB{sourceAccountDB, productDB, projectDB, dataDB, commercialOwnerDB, moneyOwnerDB, storeDB, notificationDB, agentDB, agentReviewDB, agentAssetDB, imageDB, workbenchDB, toolMarketDB, customizationDB, reportDB, knowledgeDB, podAssetDB} {
				if researchDB == other {
					return errors.New("research requires its independent restricted pool")
				}
			}
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(researchDB)) }()
		}
		if err != nil || researchDB == nil {
			return errors.New("research database unavailable")
		}
	}
	var sharedManager *d.SharedModelService
	var credentialManager *channelcredential.Management
	var modelQuery *qualified.ModelQuery
	channelSecrets, channelSecretDB, channelErr := openChannelCredentials(startupContext, cfg, dependencies.OpenChannelSecretReader)
	if channelSecretDB != nil {
		for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, imageDB, imageWorkerDB} {
			if other != nil && channelSecretDB == other {
				channelErr = errors.New("channel secret reader requires an independent bounded pool")
				channelSecretDB = nil
				break
			}
		}
		if channelSecretDB != nil {
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(channelSecretDB)) }()
		}
	}
	if channelErr != nil {
		if cfg.needsChannelSecrets() || (cfg.ModelRoutePricing != nil && cfg.ModelRoutePricing.TextTests != nil) || cfg.hasOwnedCommerceActionTests() || cfg.hasFixedMini() || cfg.hasOpenAIPlatformTextProbe() {
			return channelErr
		}
		channelSecrets = nil
		logger.Warn("OpenAI model query unavailable: bounded credential reader admission failed")
	}
	executionChannelSecrets := channelSecrets
	if !cfg.needsChannelSecrets() {
		executionChannelSecrets = nil
	}
	if cfg.TitlePilot != nil {
		if err := cfg.TitlePilot.verifyDatabase(startupContext, channelSecretDB, cfg.ChannelCredentials.Reader, "run"); err != nil {
			return err
		}
	}
	var priceManager *d.PlatformPricesService
	var fxWorker worker.Worker
	var fxControl *automaticfxruntime.Control
	var titlePilotRouteWriter *gorm.DB
	var imageReader d.SharedCategoryReader
	var textReader governed.RoutePolicyReader
	var platformChannels *qualified.PlatformChannels
	var webSearch *websearch.Service
	if cfg.ModelRoutePricing != nil {
		if dependencies.OpenModelRouteWriter == nil || dependencies.NewApplicationWithFeatures == nil {
			return errors.New("shared model configuration lifecycle unavailable")
		}
		defs, e := cfg.modelRouteDefinitions()
		if e != nil {
			return e
		}
		writerConfig := cfg.ModelRoutePricing.Writer
		if writerConfig == nil || routestore.VerifyWriterConnections(startupContext, agentDB, cfg.ModelRoutePricing.writerConnections(*writerConfig)) != nil {
			return errors.New("shared model writer capacity unavailable")
		}
		writer, e := dependencies.OpenModelRouteWriter(startupContext, *writerConfig)
		if e != nil || writer == nil {
			return errors.New("shared model writer unavailable")
		}
		defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(writer)) }()
		if cfg.TitlePilot != nil {
			if err := cfg.TitlePilot.verifyDatabase(startupContext, writer, *writerConfig, "run"); err != nil {
				return err
			}
			titlePilotRouteWriter = writer
		}
		catalog, e := qualified.NewCatalog(defs)
		if e != nil {
			return e
		}
		read, manage, prices, e := prepareSharedModelServices(startupContext, agentDB, writer, catalog)
		if e != nil {
			return e
		}
		sharedManager, priceManager = manage, prices
		if fxConfig := cfg.ModelRoutePricing.AutomaticFX; fxConfig != nil {
			if dependencies.DialDataServicesWorkflow == nil {
				return errors.New("automatic FX Temporal lifecycle unavailable")
			}
			fxClient, closeFX, dialErr := dependencies.DialDataServicesWorkflow(startupContext, fxConfig.TemporalAddress, fxConfig.TemporalNamespace)
			if closeFX != nil {
				defer func() { resultErr = errors.Join(resultErr, closeFX()) }()
			}
			if dialErr != nil || fxClient == nil || closeFX == nil {
				return errors.New("automatic FX Temporal unavailable")
			}
			fxWorker, err = automaticfxruntime.NewOwnerWorker(fxClient, priceManager)
			fxControl = &automaticfxruntime.Control{Client: fxClient, Namespace: fxConfig.TemporalNamespace}
			if err != nil {
				return err
			}
		}
		textReader = qualified.SharedTextReader{Service: read}
		imageReader = read
		var credentialWriter *gorm.DB
		if cfg.channelManagementEnabled() {
			if dependencies.OpenChannelCredentialWriter == nil {
				return errors.New("channel management writer lifecycle unavailable")
			}
			credentialWriter, e = dependencies.OpenChannelCredentialWriter(startupContext, *cfg.ChannelCredentials.ManagementWriter)
			for _, other := range []*gorm.DB{writer, channelSecretDB, sourceAccountDB, agentDB, agentReviewDB, agentAssetDB, commercialOwnerDB, imageDB, imageWorkerDB} {
				if credentialWriter != nil && other == credentialWriter {
					return errors.New("channel management requires its own dedicated writer pool")
				}
			}
			if credentialWriter != nil {
				defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(credentialWriter)) }()
			}
			if e != nil || credentialWriter == nil {
				return errors.New("channel management writer unavailable")
			}
		}
		modelQuery, e = prepareChannelModelQuery(cfg, catalog, manage.Catalog.(*qualified.SharedCatalog).Managed, agentDB, channelSecrets)
		if e != nil {
			return e
		}
		if org := cfg.enterpriseBailianCatalogOwner(); org != "" && channelSecrets != nil && channelstore.EnterpriseBailianCatalogRegistrationEnabled(startupContext, agentDB) {
			managed := manage.Catalog.(*qualified.SharedCatalog).Managed
			secrets, ok := channelSecrets.(qualified.EnterpriseBailianDirectorySecrets)
			if !ok || managed == nil {
				return credential.ErrUnavailable
			}
			if modelQuery == nil {
				modelQuery = managed.LocalProviderCheck()
			}
			if e = modelQuery.SetEnterpriseBailianDirectory(org, secrets, nil); e != nil {
				return e
			}
		}
		credentialManager, e = prepareChannelManagement(startupContext, cfg, agentDB, credentialWriter, defs, manage.Catalog.(*qualified.SharedCatalog).Managed != nil)
		if e != nil {
			return e
		}
		if len(cfg.ModelRoutePricing.OwnedImageEvidence) != 0 {
			managed := manage.Catalog.(*qualified.SharedCatalog).Managed
			if managed == nil {
				return errors.New("configured product image models require managed channel access")
			}
			managed.OwnedImageEvidence = cfg.ModelRoutePricing.OwnedImageEvidence
		}
		sharedCatalog := manage.Catalog.(*qualified.SharedCatalog)
		sharedCatalog.CommerceDecisionEvidence = slices.Clone(cfg.ModelRoutePricing.CommerceDecisionEvidence)
		if chat := cfg.AIWorkbench; chat != nil && chat.PlainReplyOrganizationID != "" {
			settings := &d.RegisteredChatSettings{OrganizationID: chat.PlainReplyOrganizationID, Configurable: chat.RegisteredPlainChatEnabled, AllowManualChatCompletions: chat.AllowManualChatCompletions, OfficialResponsesModels: slices.Clone(chat.RegisteredOfficialResponsesModels), Reader: read.Repository, Writer: manage.Repository, Management: credentialManager}
			if managed := sharedCatalog.Managed; managed != nil {
				settings.Metadata, settings.Registrations = managed.Metadata, managed.Registrations
			}
			if settings.Configurable && !settings.Enabled(chat.PlainReplyOrganizationID) {
				return errors.New("registered ordinary Chat is missing existing managed channel access")
			}
			read.RegisteredChat, manage.RegisteredChat = settings, settings
		}
		if cfg.ProductAgent != nil && cfg.ProductAgent.Enabled {
			sharedCatalog.ContentTitleOnly = cfg.ProductAgent.ContentTitleOnly
			if cfg.ProductAgent.OwnedResearchSelection {
				sharedCatalog.DecisionLimits = cfg.ProductAgent.Limits()
			}
			if org := cfg.ProductAgent.ProductVisionOrganization; org != "" {
				sharedCatalog.ProductVisionOrganization = org
				sharedCatalog.ProductVisionLimits = cfg.ProductAgent.Limits()
			}
			if cfg.ProductAgent.ContentImageConfigurationOnly && cfg.ImageAgent != nil && cfg.ImageAgent.Generation.Enabled {
				sharedCatalog.ManualImageOrganization = cfg.ImageAgent.Generation.OwnedOpenAIOrganization
			}
			if cfg.ProductAgent.OwnedTitleOptimization {
				sharedCatalog.ExplicitTitleOrganizations = slices.Clone(cfg.ProductAgent.AllowedOrganizationIDs)
				sharedCatalog.TitleMaximumTokens = cfg.ProductAgent.Tokens
				sharedCatalog.TitleMaximumCostMicros = cfg.ProductAgent.CostMicros
				sharedCatalog.TitleCurrency = cfg.ProductAgent.Currency
			}
			sharedCatalog.PurposeEnabled = func(org string, op aicapability.Operation) bool {
				switch op {
				case aicapability.OperationCommerceGoalDecision:
					return cfg.retainedFullCommerceGoalShape() && slices.Contains(cfg.AIWorkbench.AllowedOrganizationIDs, org) || cfg.AIWorkbench != nil && cfg.AIWorkbench.CommerceDecision != nil && cfg.AIWorkbench.CommerceDecision.Task.OrganizationID == org
				case aicapability.OperationProductImageAnalysis, aicapability.OperationOwnProductIntake:
					return cfg.ProductAgent.productVisionEnabled(org, op)
				case aicapability.OperationAIWorkbenchChatImages:
					w := cfg.AIWorkbench
					return w != nil && w.Enabled && w.ChatImageStorage != nil && slices.Contains(w.AllowedOrganizationIDs, org)
				case aicapability.OperationAIWorkbenchStoreRoute:
					return cfg.AIWorkbench != nil && (cfg.AIWorkbench.StoreRouteChoice == nil || !slices.Contains(cfg.AIWorkbench.StoreRouteChoice.Organizations, org))
				case aicapability.OperationAIWorkbenchChatIntent:
					return cfg.AIWorkbench != nil && cfg.AIWorkbench.ChatTurnsEnabled
				case aicapability.OperationProductAgentDecision:
					return !cfg.ProductAgent.ContentOnly || cfg.ProductAgent.OwnedTitleOptimization && slices.Contains(cfg.ProductAgent.AllowedOrganizationIDs, org)
				}
				return true
			}
		}
		if cfg.nativeDynamicCommerceGoalShape() {
			sharedCatalog.PurposeEnabled = func(org string, op aicapability.Operation) bool {
				return op == aicapability.OperationCommerceGoalDecision && slices.Contains(cfg.AIWorkbench.AllowedOrganizationIDs, org)
			}
		}
		if org := cfg.ModelRoutePricing.PlatformMaintainerOrganization; org != "" {
			if !d.ValidFact(org, 128) || !d.ValidFact(cfg.Identity.ProjectID, 128) ||
				sharedCatalog.Managed == nil || credentialManager == nil || !credentialManager.CanRegister() {
				return errors.New("platform model channels require a trusted maintainer and the managed channel writer")
			}
			platformChannels = &qualified.PlatformChannels{
				FixedMiniPurposes:      cfg.ModelRoutePricing.FixedMiniPurposes,
				MaintainerOrganization: org, ProjectID: cfg.Identity.ProjectID,
				Reader: read.Repository, Writer: manage.Repository, Catalog: sharedCatalog, Management: credentialManager,
				StoreRouteChoiceApprovalTarget:     cfg.ModelRoutePricing.StoreRouteChoiceApprovalTarget,
				VerificationSecrets:                cfg.platformVerificationSecrets(channelSecrets),
				TextEvidence:                       cfg.ModelRoutePricing.PlatformTextEvidence,
				OpenAITextEvidence:                 cfg.ModelRoutePricing.OpenAITextEvidence,
				BailianTextEvidence:                cfg.ModelRoutePricing.BailianTextEvidence,
				ConfirmedChatVerification:          cfg.ModelRoutePricing.ConfirmedChatVerification,
				DescriptionPilot:                   cfg.ModelRoutePricing.BailianDescriptionPilot,
				ContentVerification:                cfg.ModelRoutePricing.BailianContentVerification,
				IndependentContentQuote:            cfg.ModelRoutePricing.BailianIndependentContentQuote,
				IndependentContentConfirmation:     cfg.ModelRoutePricing.BailianIndependentContentConfirmation,
				ProjectPlanPilot:                   cfg.ModelRoutePricing.BailianProjectPlanPilot,
				OpenAIResponsesRegistration:        channelstore.OpenAIResponsesRegistrationEnabled(startupContext, agentDB),
				OfficialOpenAIModelDraftConnection: cfg.ModelRoutePricing.OfficialOpenAIModelDraftConnection,
				OwnedGRSaiImageRegistration:        channelstore.GRSaiImageRegistrationEnabled(startupContext, agentDB),
				GRSaiResponsesRegistration:         channelstore.GRSaiResponsesRegistrationEnabled(startupContext, agentDB),
				PlatformGRSaiImageRegistration:     channelstore.PlatformGRSaiImageRegistrationEnabled(startupContext, agentDB),
				BailianResponsesRegistration:       channelstore.BailianResponsesRegistrationEnabled(startupContext, agentDB),
			}
			probe, err := cfg.prepareOpenAIPlatformTextProbe(startupContext, agentDB, channelSecrets)
			if err != nil {
				return err
			}
			platformChannels.OpenAITextProbe = probe
			if tests := cfg.ModelRoutePricing.TextTests; tests != nil {
				if tests.Operator.Project != cfg.Identity.ProjectID {
					return errors.New("platform test project mismatch")
				}
				ledger, e := aistore.NewStartupInvocationRecorder(startupContext, agentDB)
				if e != nil {
					return e
				}
				if !ledger.SharedPlatformDispatchPrepared(startupContext) {
					return errors.New("platform test ledger unavailable")
				}
				if imageDB != nil {
					platformChannels.OpenAIImageStop = func(ctx context.Context, owner, connection string) (bool, error) {
						stopped, err := ledger.OpenAIImageTestStopped(ctx, owner, connection)
						if stopped || err != nil {
							return stopped, err
						}
						return imagestore.OpenAIImageBusinessStopped(ctx, imageDB, owner, connection)
					}
				}
				platformChannels.TextTests, e = qualified.NewTextTests(*tests, ledger, channelSecrets, governed.NewRegisteredChannelTransport(), testrates.NewPinnedDocumentTransport(tests.OpenAIDocsIP, tests.DocumentPins, tests.MiniMaxDocumentSet))
				if e != nil {
					return e
				}
			}
			if cfg.hasOwnedCommerceActionTests() {
				// ClaimTextTest requires the original prepared platform-verification
				// constraint even for enterprise usage-only tests. The shared
				// dispatch columns alone are not evidence that it is ready.
				if check, err := aistore.ReadInvocationBillingConstraint(startupContext, agentDB); err != nil || check != aistore.InvocationPlatformVerificationBillingModeCheck {
					return errors.New("enterprise commerce action test ledger billing contract unavailable")
				}
				if platformChannels.TextTests != nil {
					if e := platformChannels.TextTests.EnableOwnedCommerceActionTests(cfg.Identity.ProjectID); e != nil {
						return e
					}
				} else {
					ledger, e := aistore.NewStartupInvocationRecorder(startupContext, agentDB)
					if e != nil {
						return e
					}
					if !ledger.SharedPlatformDispatchPrepared(startupContext) {
						return errors.New("enterprise commerce action test ledger unavailable")
					}
					platformChannels.TextTests, e = qualified.NewOwnedCommerceActionTests(cfg.Identity.ProjectID, ledger, channelSecrets, governed.NewRegisteredChannelTransport(), testrates.NewDocumentTransport(""))
					if e != nil {
						return e
					}
				}
			}
			if approval := cfg.ModelRoutePricing.fixedMini; approval != nil {
				ledger, e := aistore.NewStartupInvocationRecorder(startupContext, agentDB)
				if e != nil {
					return e
				}
				mini, e := approval.Open(startupContext, ledger, sharedCatalog.Prices, channelSecrets, governed.NewRegisteredChannelTransport())
				if e != nil {
					return e
				}
				platformChannels.OpenAIFixedMiniDiagnostic = mini
			}
			if commercialOwnerDB != nil {
				resources, err := resourceadapter.NewGormRepository(commercialOwnerDB, resourceadapter.TransactionConfig{})
				if err != nil {
					return err
				}
				platformChannels.GRSaiProductImageRiskPolicy = resources.GRSaiProductImageRiskPolicy
			}
			if platformChannels.ProjectPlanPilot != nil {
				platformChannels.ProjectPlanPilotMaximumCostMicros = cfg.modelRouteCostCeiling(string(aicapability.OperationAIWorkbenchProjectPlan))
			}
			if cfg.ImageAgent != nil {
				platformChannels.ProductImageMaximumMicropoints = cfg.ImageAgent.Generation.MaximumMicropoints
				platformChannels.AbilityMaximumMicropoints = cfg.ImageAgent.Generation.AbilityMaximumMicropoints
			}
			sharedCatalog.Platform = platformChannels
			manage.PurposeSelectionOnly = true
		}
		if cfg.webSearchEnabled() {
			if platformChannels == nil {
				return errors.New("public web search requires the platform maintainer")
			}
			webSearch, e = cfg.prepareWebSearch(startupContext, writer, agentDB, credentialWriter, channelSecrets)
			if e != nil {
				return e
			}
		}

	}
	if cfg.ImageAgent != nil && cfg.ImageAgent.Generation.OwnedGRSaiProductImage &&
		(credentialManager == nil || !credentialManager.CanRegister() || !channelstore.GRSaiImageRegistrationEnabled(startupContext, agentDB)) {
		return errors.New("enterprise GRSai product images require prepared managed-channel registration")
	}
	if cfg.ImageAgent != nil && cfg.ImageAgent.Generation.OwnedToAPIsProductImage &&
		(credentialManager == nil || !credentialManager.CanRegister() || !channelstore.ToAPIsImageRegistrationEnabled(startupContext, agentDB)) {
		return errors.New("enterprise ToAPIs product images require prepared managed-channel registration")
	}
	var operator *http.Server
	var registerOperator func(http.Handler)
	var verifyOperator func(context.Context) error
	if p := cfg.TitlePilot; p != nil {
		operator = &http.Server{Addr: p.Address(), ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout: 5 * time.Second, WriteTimeout: 66 * time.Minute, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 16 << 10}
		registerOperator = func(handler http.Handler) { operator.Handler = handler }
		verifyOperator = func(ctx context.Context) error {
			if err := cfg.verifyTitlePilotDatabases(ctx, titlePilotPools); err != nil {
				return err
			}
			if err := p.verifyDatabase(ctx, channelSecretDB, cfg.ChannelCredentials.Reader, "run"); err != nil {
				return err
			}
			return p.verifyDatabase(ctx, titlePilotRouteWriter, *cfg.ModelRoutePricing.Writer, "run")
		}
	}
	var browserKernelDB *gorm.DB
	if cfg.BrowserKernel != nil {
		if dependencies.OpenBrowserKernel == nil || dependencies.NewApplicationWithFeatures == nil {
			return errors.New("browser kernel dependencies unavailable")
		}
		browserKernelDB, err = dependencies.OpenBrowserKernel(startupContext, cfg.BrowserKernel.Database)
		// Do not double-close an aliased pool; every original owner retains its lifecycle.
		for _, other := range []*gorm.DB{sourceAccountDB, commercialOwnerDB, moneyOwnerDB, productDB, agentDB, agentReviewDB, agentAssetDB, workbenchDB, imageDB, imageWorkerDB, auditImageDB, auditProductDB, referralDB, membershipDB, storeDB, trialDB, notificationDB, approvedAssetDB, imageAssetDB, customizationDB, toolMarketDB, projectDB, reportDB, knowledgeDB, podAssetDB, dataDB} {
			if browserKernelDB != nil && browserKernelDB == other {
				return errors.New("browser kernel requires an independent owner pool")
			}
		}
		if ecoservicesRuntime != nil && browserKernelDB != nil && browserKernelDB == ecoservicesRuntime.DB {
			return errors.New("browser kernel requires an independent owner pool")
		}
		if browserKernelDB != nil {
			defer func() { resultErr = errors.Join(resultErr, dependencies.CloseDatabase(browserKernelDB)) }()
		}
		if err != nil || browserKernelDB == nil {
			return errors.New("open existing browser kernel owner failed")
		}
	}
	var dataWorkerSlot *dataservicesruntime.Worker
	var workbenchScheduleClient client.Client
	var workbenchScheduleStop func()
	if cfg.AIWorkbench != nil && cfg.AIWorkbench.Schedules != nil {
		schedule := cfg.AIWorkbench.Schedules
		var closeWorkflow func() error
		workbenchScheduleClient, closeWorkflow, err = dependencies.DialProductWorkflow(startupContext, schedule.TemporalAddress, schedule.TemporalNamespace)
		if closeWorkflow != nil {
			defer func() { resultErr = errors.Join(resultErr, closeWorkflow()) }()
		}
		if err != nil || workbenchScheduleClient == nil || closeWorkflow == nil {
			return errors.New("scheduled Workbench Temporal unavailable")
		}
		defer func() {
			if workbenchScheduleStop != nil {
				workbenchScheduleStop()
			}
		}()
	}
	if cfg.DataServices != nil && cfg.DataServices.ExecutionEnabled {
		dataWorkerSlot = &dataWorker
	}
	if err := startupContext.Err(); err != nil {
		return fmt.Errorf("current application startup canceled: %w", err)
	}
	LogStartupStage(startupContext, logger, "dependencies", started, nil)
	stage = ""
	if dependencies.NewApplicationWithFeatures != nil {
		var stopCommercialBillingRecovery, stopResourceConsumerRecovery func()
		defer func() {
			if stopResourceConsumerRecovery != nil {
				stopResourceConsumerRecovery()
			}
			if stopCommercialBillingRecovery != nil {
				stopCommercialBillingRecovery()
			}
		}()
		shopifyChannelWindowFile := ""
		if cfg.SupplyChain != nil {
			shopifyChannelWindowFile = cfg.SupplyChain.ShopifyChannelWindowFile
		}
		server, err = dependencies.NewApplicationWithFeatures(assemblyContext, sourceAccountDB, ApplicationFeatures{ShopifyChannelWindowFile: shopifyChannelWindowFile, TitlePilot: cfg.TitlePilot, RegisterTitlePilotOperator: registerOperator, VerifyTitlePilotIsolation: verifyOperator, ChannelCredentialManagement: credentialManager, ChannelModelQuery: modelQuery, ChannelCredentials: executionChannelSecrets, SHEINUSTrial: sheinTrial, AmazonFirstPage: amazonFirstPage, SheinOfflineRecords: cfg.SheinOfflineRecords != nil, BrowserKernelDB: browserKernelDB, BrowserKernel: cfg.BrowserKernel, SharedModels: sharedManager, PlatformChannels: platformChannels, Search: webSearch, OfficialModelPrices: priceManager, AutomaticFX: fxControl, CurrentTextPolicies: textReader, CurrentImagePolicies: imageReader, DataServicesDB: dataDB, DataServices: cfg.DataServices, DataServicesProvider: dataProvider, DataServicesWorkflow: dataWorkflow, DataServicesWorker: dataWorkerSlot, ReportCenterDB: reportDB, SheinTargetReportSources: cfg.ReportCenter != nil && cfg.ReportCenter.SheinTargetSourcesEnabled, MarketStorage: marketStorage, PODCatalogProtection: catalogProtection, POD: cfg.POD, PODCredentials: podCredentials, PODAssetDB: podAssetDB, PODWorkflow: podWorkflow, PODWorker: &podWorker, AgentCustomizationDB: customizationDB, ProjectCenterDB: projectDB, MarketResearchDB: researchDB, ResearchFixture: cfg.ResearchFixture, ResearchManualOriginal: cfg.ResearchManualOriginal, MarketResearchSupplierReview: cfg.MarketResearch != nil && cfg.MarketResearch.SupplierReview, OperationsCockpit: cfg.StoreCenter != nil && cfg.StoreCenter.Enabled && cfg.StoreCenter.OperationsCockpit, ToolMarketDB: toolMarketDB, ToolMarket: cfg.ToolMarket, Ecoservices: ecoservicesRuntime, NotificationCenterDB: notificationDB, Knowledge: knowledgeService, OfficialStoreApplications: officialApplications, StoreCenterDB: storeDB, LocalTrialDB: trialDB, MoneyOwnerDB: moneyOwnerDB, CommercialBillingRecoveryStop: &stopCommercialBillingRecovery, ResourceConsumerRecoveryStop: &stopResourceConsumerRecovery, ProductAgentDB: agentDB, ProductReviewDB: agentReviewDB, ProductAgentAssetDB: agentAssetDB, ProductAgent: cfg.ProductAgent, AIWorkbenchDB: workbenchDB, AIWorkbench: cfg.AIWorkbench, ChatImageStorage: chatImageStorage, AIWorkbenchScheduleClient: workbenchScheduleClient, AIWorkbenchScheduleStop: &workbenchScheduleStop, CommercialOwnerDB: commercialOwnerDB, ProductAcquisitionDB: productDB, ShopifyMediaLedgerDB: shopifyMediaDB, ShopifyMediaFreezeDB: shopifyMediaFreezeDB, ShopifyMediaTrial: cfg.ShopifyMediaTrial, ShopifyMediaTrialPreparation: cfg.ShopifyMediaTrialPreparation, ShopifyMediaLiveIsolation: shopifyMediaLive, ShopifyMediaUnusedRecovery: shopifyMediaRecovery, ShopifyMediaRestartReadOnly: shopifyMediaRestartReadOnly, AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, WalmartReuseDrafts: cfg.WalmartReuseDrafts, ProductCollections: cfg.ProductCollections, AcquisitionPlans: cfg.AcquisitionPlans, SupplyCompletionDrafts: cfg.SupplyCompletionDrafts, SourceMaterials: cfg.SourceMaterials != nil, PrivateDraftTrial: cfg.PrivateDraftTrial, ControlledLocalDraft: cfg.ControlledLocalDraft, SourceMediaStorage: sourceMediaStorage, ApprovedAssetDB: approvedAssetDB, Fulfillment: fulfillmentConfiguration, FulfillmentWorkflow: fulfillmentWorkflow, FulfillmentLifecycle: &fulfillmentLifecycle, StoreObservationsWorkflow: observationWorkflow, StoreObservationsLifecycle: observationLifecycle, StoreObservationsPreparationOnly: cfg.StoreCenter != nil && cfg.StoreCenter.Observations != nil && cfg.StoreCenter.Observations.PreparationOnly, StoreObservationsHistoryOnly: observationHistoryOnly, ListingWorkflow: listingWorkflow, ListingWorker: &listingWorker, FullImageSet: cfg.ImageAgent != nil && cfg.ImageAgent.WorkerConfigFile != "", ImageAgentDB: imageDB, ImageSetAssetDB: imageAssetDB, ImageSetWorkerDB: imageWorkerDB, ImageSetWorkerConfig: imageWorkerConfig, ImageSetTemporal: imageTemporal, ImageSetWorker: &imageWorker, AccountAuditImageDB: auditImageDB, AccountAuditProductDB: auditProductDB, ImageAgentWorkflow: imageWorkflow, ReferralDB: referralDB, ReferralMaturityStop: &stopReferralMaturity, MembershipDB: membershipDB, Membership: cfg.Membership, RuntimeContext: ctx}, core, logger)
	} else if membershipDB != nil {
		server, err = dependencies.NewApplicationWithMembership(assemblyContext, sourceAccountDB, membershipDB, core, cfg.Membership, logger)
	} else if referralDB != nil {
		server, err = dependencies.NewReferralsApplication(assemblyContext, sourceAccountDB, referralDB, &stopReferralMaturity, core, logger)
	} else {
		server, err = dependencies.NewApplication(assemblyContext, sourceAccountDB, core, logger)
	}
	if err != nil {
		LogStartupStage(assemblyContext, logger, "assembly", started, err)
		return fmt.Errorf("construct current application: %w", err)
	}
	if server == nil {
		return errors.New("current application server unavailable")
	}
	if operator != nil && operator.Handler == nil {
		return errors.New("title pilot operator was not assembled")
	}
	if knowledgeProcessor != nil {
		processingContext, stopProcessing := context.WithCancel(ctx)
		processingDone := make(chan struct{})
		go func() { defer close(processingDone); _ = knowledgeProcessor.Run(processingContext) }()
		defer func() { stopProcessing(); <-processingDone }()
	}
	if err := assemblyContext.Err(); err != nil {
		LogStartupStage(assemblyContext, logger, "assembly", started, err)
		return fmt.Errorf("current application startup canceled: %w", err)
	}
	listener, err := dependencies.Listen("tcp", cfg.ListenAddress())
	if err != nil {
		return fmt.Errorf("listen for current application: %w", err)
	}
	LogStartupStage(assemblyContext, logger, "assembly", started, nil)
	server.Addr = cfg.ListenAddress()
	var local net.Listener
	if operator != nil {
		defer listener.Close()
		local, err = dependencies.Listen("tcp4", operator.Addr)
		if err != nil {
			return errors.New("listen for title pilot operator failed")
		}
		defer local.Close()
		bound, ok := local.Addr().(*net.TCPAddr)
		if !ok || bound.String() != operator.Addr {
			return errTitlePilotIsolation
		}
	}
	if cfg.DataServices != nil && cfg.DataServices.ExecutionEnabled {
		if dataWorker == nil {
			_ = listener.Close()
			return errors.New("data services worker was not assembled")
		}
		defer dataWorker.Stop()
		if err := dataWorker.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start data services worker failed")
		}
	}
	if fxWorker != nil {
		if err := fxWorker.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start automatic FX worker failed")
		}
		defer fxWorker.Stop()
		stopRecovery := fxControl.StartSourceRecovery(ctx)
		defer stopRecovery()
	}
	if cfg.POD != nil {
		if podWorker == nil {
			_ = listener.Close()
			return errors.New("POD worker was not assembled")
		}
		defer podWorker.Stop()
		if err := podWorker.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start POD worker failed")
		}
	}
	if cfg.SupplyChain != nil && !cfg.ShopifyPreviewOnly() {
		if listingWorker == nil {
			_ = listener.Close()
			return errors.New("supply worker was not assembled")
		}
		if err := listingWorker.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start supply worker failed")
		}
		defer listingWorker.Stop()
	}
	if imageWorkerConfig != nil {
		if imageWorker == nil {
			_ = listener.Close()
			return errors.New("full image worker was not assembled")
		}
		if err = imageWorker.Start(); err != nil {
			imageWorker.Stop()
			_ = listener.Close()
			return errors.New("start full image worker failed")
		}
		defer imageWorker.Stop()
	}
	if fulfillmentWorkflow != nil {
		if err := fulfillmentLifecycle.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start fulfillment worker failed")
		}
		defer fulfillmentLifecycle.Stop()
	}
	if observationWorkflow != nil {
		if err := observationLifecycle.Start(); err != nil {
			_ = listener.Close()
			return errors.New("start Store observation worker failed")
		}
		defer observationLifecycle.Stop()
	}
	if operator != nil {
		return serveWithTitlePilot(ctx, server, operator, listener, local, dependencies.ShutdownTimeout)
	}
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve(listener) }()
	if platformChannels != nil && platformChannels.TextTests != nil {
		catalogCtx, stopCatalog := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			platformChannels.MaintainPublicCapabilities(catalogCtx, func() { logger.Warn("Public model capability refresh incomplete") })
		}()
		defer func() { stopCatalog(); <-done }()
	}
	if platformChannels != nil && platformChannels.TextTests != nil && cfg.ModelRoutePricing.TextTests != nil && cfg.ModelRoutePricing.TextTests.EnterpriseRates {
		pricingCtx, stopPricing := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			tick := time.NewTicker(6 * time.Hour)
			defer tick.Stop()
			for {
				if err := platformChannels.RefreshEnterprisePrices(pricingCtx); err != nil && pricingCtx.Err() == nil {
					logger.Warn("Automatic enterprise price refresh incomplete")
				}
				select {
				case <-pricingCtx.Done():
					return
				case <-tick.C:
				}
			}
		}()
		defer func() { stopPricing(); <-done }()
	}

	var serveErr error
	var waitForServe bool
	select {
	case serveErr = <-serveResult:
	case <-ctx.Done():
		waitForServe = true
	}

	// A listener failure can leave active requests using runtime resources.
	shutdownContext, cancel := context.WithTimeout(context.Background(), dependencies.ShutdownTimeout)
	shutdownErr := server.Shutdown(shutdownContext)
	cancel()
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}
	if waitForServe {
		serveErr = <-serveResult
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = fmt.Errorf("serve current application: %w", serveErr)
	} else {
		serveErr = nil
	}
	if shutdownErr != nil {
		return fmt.Errorf("stop current application: %w", errors.Join(shutdownErr, serveErr))
	}
	return serveErr
}
