package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	fulfillmentmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/app/httpapi/fulfillment"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	dataservicesruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/dataservices"
	fulfillmentruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/fulfillment"
	listingoperation "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/listingoperation"
	podruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/pod"
	observationruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/storeobservations"
	scheduledruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/workbenchschedules"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/sirupsen/logrus"
	"go.temporal.io/sdk/client"
	"gorm.io/gorm"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/httpapi"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	appruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	imageworker "github.com/henryxu1008/shuomi-ai-commerce/internal/app/worker/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	memberstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/organization/membership"
	submission "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Non-nil only in the separately built, isolated maintenance artifact.
var isolatedOriginalFXEntry func([]string) error

func execute() error {
	if isolatedOriginalFXEntry != nil {
		return isolatedOriginalFXEntry(os.Args[1:])
	}
	if len(os.Args) > 1 && os.Args[1] == "inspect-platform-chat-verification" {
		return inspectPlatformChatVerification(os.Args[2:], os.Stdout)
	}
	manifestPath := flag.String("config", "", "absolute path to the private current-application JSON manifest")
	inspectModules := flag.Bool("inspect-modules", false, "read-only native module schema and runtime privilege inspection; never starts workers")
	shutdownFile := flag.String("shutdown-file", "", "optional absolute path to a private graceful-shutdown trigger")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	if *manifestPath == "" {
		return fmt.Errorf("-config is required")
	}
	cfg, err := currentapplication.LoadConfig(*manifestPath)
	if err != nil {
		return err
	}
	if *inspectModules {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return json.NewEncoder(os.Stdout).Encode(currentapplication.InspectModules(ctx, cfg, nil))
	}
	openRuntimeDB := platformdatabase.OpenExistingWritableContext
	openStoreDB := platformdatabase.OpenExistingWritableContext
	shopifyPairingTrial := cfg.ShopifyPairingTrial
	var previewImages imageapp.GeneratedMaterialByteReader
	var previewOwnedImages listingapp.ShopifyOwnedSourceReader
	var mediaRolePolicies authz.RolePolicyReader
	if shopifyPairingTrial || cfg.ShopifyMediaTrialPreparation != nil {
		openRuntimeDB = platformdatabase.OpenExistingReadOnlyContext
	}
	if cfg.ShopifyPreviewOnly() {
		openRuntimeDB = platformdatabase.OpenExistingReadOnlyContext
		openStoreDB = platformdatabase.OpenExistingReadOnlyContext
		artifactConfig := &coreconfig.Config{}
		artifactConfig.ImageAgent.ArtifactStore = *cfg.SupplyChain.ShopifyPreviewArtifacts
		reader, err := imageworker.NewImageSetMaterialReader(artifactConfig)
		if err != nil {
			return fmt.Errorf("open Shopify preview image reader: %w", err)
		}
		previewImages = reader.Read
	}
	if trial := cfg.ShopifyMediaTrial; trial != nil {
		openRuntimeDB = platformdatabase.OpenExistingReadOnlyContext
		previewOwnedImages, err = httpapi.NewShopifyTrialOwnedSourceReader(trial.OwnedSourcePublicBase)
		if err != nil {
			return fmt.Errorf("open Shopify media trial source reader: %w", err)
		}
	}
	logger := logrus.New()
	logger.SetFormatter(&logrus.JSONFormatter{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *shutdownFile != "" {
		var cancel context.CancelFunc
		ctx, cancel, err = currentapplication.ContextWithShutdownFile(ctx, *shutdownFile)
		if err != nil {
			return err
		}
		defer cancel()
	}
	return currentapplication.Run(ctx, cfg, logger, currentapplication.Dependencies{
		OpenChannelCredentialWriter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenChannelSecretReader: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingReadOnlyContext(ctx, databaseConfig(cfg))
		},
		OpenModelRouteWriter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenDataServices: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		DialDataServicesWorkflow: func(ctx context.Context, address, namespace string) (client.Client, func() error, error) {
			c, err := client.DialContext(ctx, client.Options{HostPort: address, Namespace: namespace})
			if err != nil {
				return nil, nil, err
			}
			return c, func() error { c.Close(); return nil }, nil
		},
		NewMarketStorage: prepareSupplyMarket,
		PreparePOD: func(ctx context.Context, p *currentapplication.PODConfig) (sds.CredentialSource, error) {
			return currentapplication.PreparePODCredentials(ctx, p.CredentialFile, &http.Client{Timeout: 15 * time.Second})
		},
		IdentityPreflight: currentapplication.VerifyIdentityProvider,
		OpenReportCenter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenToolMarket: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		NewKnowledge:   prepareKnowledge,
		NewEcoservices: prepareEcoservices,
		OpenEcoservices: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenKnowledge: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenStoreCenter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return openStoreDB(ctx, databaseConfig(cfg))
		},
		OpenLocalTrial: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},

		OpenSourceAccount: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return openRuntimeDB(ctx, databaseConfig(cfg))
		},

		OpenCommercialOwner: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return openRuntimeDB(ctx, databaseConfig(cfg))
		},
		OpenMoneyOwner: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return openRuntimeDB(ctx, databaseConfig(cfg))
		},
		OpenProductAcquisition: func(ctx context.Context, db currentapplication.DatabaseConfig) (*gorm.DB, error) {
			if cfg.ShopifyMediaTrialPreparation != nil {
				return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(db))
			}
			return openRuntimeDB(ctx, databaseConfig(db))
		},
		OpenShopifyMediaInitializer: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenShopifyMediaServing: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenShopifyMediaServingRO: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingReadOnlyContext(ctx, databaseConfig(cfg))
		},
		OpenImageAgent: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenImageSetWorker: openImageSetWorker,
		DialImageSetWorkflow: func(ctx context.Context, address, namespace string) (client.Client, func() error, error) {
			current, err := client.DialContext(ctx, client.Options{HostPort: address, Namespace: namespace})
			if err != nil {
				return nil, nil, err
			}
			return current, func() error { current.Close(); return nil }, nil
		},
		OpenApprovedAssets: func(ctx context.Context, db currentapplication.DatabaseConfig) (*gorm.DB, error) {
			if cfg.ShopifyMediaTrialPreparation != nil {
				return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(db))
			}
			return openRuntimeDB(ctx, databaseConfig(db))
		},
		DialProductWorkflow:           dialCurrentWorkflow,
		DialStoreObservationsWorkflow: dialCurrentWorkflow,
		OpenAccountAuditUsage: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingReadOnlyContext(ctx, databaseConfig(cfg))
		},
		OpenProductAgent: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenMarketResearch: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenProjectCenter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenAIWorkbench: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenBrowserKernel: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenNotificationCenter: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenAgentCustomization: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		DialImageAgentWorkflow: func(ctx context.Context, address, namespace string) (imageagent.WorkflowClient, func() error, error) {
			return appruntime.DialOrganizationImageAgentTemporalWorkflowClient(ctx, address, namespace)
		},
		OpenReferrals: func(ctx context.Context, cfg currentapplication.DatabaseConfig) (*gorm.DB, error) {
			return platformdatabase.OpenExistingWritableContext(ctx, databaseConfig(cfg))
		},
		OpenMembership: func(ctx context.Context, config currentapplication.DatabaseConfig) (*gorm.DB, error) {
			db, err := openRuntimeDB(ctx, databaseConfig(config))
			if err != nil || cfg.ShopifyMediaTrial == nil {
				return db, err
			}
			if err := memberstore.VerifyRuntimePermissions(ctx, db); err != nil {
				_ = platformdatabase.Close(db)
				return nil, err
			}
			mediaRolePolicies, err = memberstore.NewRepository(ctx, db, cfg.Identity.ProjectID)
			if err != nil {
				_ = platformdatabase.Close(db)
				return nil, err
			}
			return db, nil
		},
		NewApplicationWithFeatures: func(ctx context.Context, source *gorm.DB, features currentapplication.ApplicationFeatures, cfg *coreconfig.Config, logger *logrus.Logger) (*http.Server, error) {
			if preparation := features.ShopifyMediaTrialPreparation; preparation != nil {
				return httpapi.NewShopifyMediaTrialPreparation(ctx, cfg, logger, features.ProductAcquisitionDB, features.ApprovedAssetDB, features.MembershipDB, preparation.Scope(), preparation.SaveKey)
			}
			options := make([]httpapi.CurrentApplicationOption, 0, 6)
			var isolatedShopifyBinding *storecenter.ShopifyBinding
			if t := features.ShopifyMediaTrial; t != nil {
				applications, bindErr := storeapp.WithIsolatedShopifyTrialLifecycle(ctx, features.OfficialStoreApplications,
					features.StoreCenterDB, features.ShopifyMediaFreezeDB, features.ShopifyMediaLiveIsolation,
					t.OrganizationID, t.StoreID, t.ShopKey, t.ApplicationGID, t.ShopGID, t.InstallationGID, t.Domain,
					t.Generation, features.ShopifyMediaRestartReadOnly || features.ShopifyMediaUnusedRecovery != nil)
				if bindErr != nil {
					return nil, fmt.Errorf("bind isolated Shopify uninstall freeze: %w", bindErr)
				}
				features.OfficialStoreApplications = applications
				isolatedShopifyBinding = applications.IsolatedShopifyTrialBinding()
				if isolatedShopifyBinding == nil {
					return nil, fmt.Errorf("isolated Shopify binding unavailable")
				}
			}
			if features.SharedModels != nil {
				pricing := httpapi.ModelRoutePricingDependencies{Search: features.Search, Shared: features.SharedModels, Prices: features.OfficialModelPrices, Credentials: features.ChannelCredentialManagement}
				if features.Search != nil && features.AIWorkbench != nil {
					pricing.SearchOrganizations = append([]string(nil), features.AIWorkbench.AllowedOrganizationIDs...)
				}
				if features.ChannelModelQuery != nil {
					pricing.ModelQuery = features.ChannelModelQuery
				}
				if features.AutomaticFX != nil {
					pricing.AutomaticFX = features.AutomaticFX
				}
				if features.PlatformChannels != nil {
					pricing.PlatformChannels = &httpapi.PlatformModelChannels{Service: features.PlatformChannels, MaintainerOrganization: features.PlatformChannels.MaintainerOrganization, ProjectID: features.PlatformChannels.ProjectID}
				}
				options = append(options, httpapi.WithModelRoutePricing(pricing))
			}
			if features.AgentCustomizationDB != nil {
				options = append(options, httpapi.WithAgentCustomization(features.AgentCustomizationDB))
			}
			if features.MarketResearchDB != nil {
				options = append(options, httpapi.WithMarketResearch(features.MarketResearchDB))
				if features.MarketResearchSupplierReview {
					options = append(options, httpapi.WithMarketResearchSupplierReview())
				}
			}
			if f := features.ResearchManualOriginal; f != nil {
				options = append(options, httpapi.WithResearchManualOriginal(f.Binding))
			}
			if f := features.ResearchFixture; f != nil {
				options = append(options, httpapi.WithResearchFixture(httpapi.ResearchFixtureBinding{
					Scope: collection.Scope{OrganizationID: f.OrganizationID, ActorID: f.ActorID, MemberID: f.MemberID}, Project: f.ProjectID,
					PaginationEnabled: f.PaginationEnabled,
				}))
			}
			if trial := features.SHEINUSTrial; trial != nil {
				option, err := httpapi.WithSHEINUSTrial(httpapi.SHEINUSTrialInputs{
					Approval: trial.Approval, Reconciler: trial.Reconciler, Access: trial.Access, Budget: trial.Budget,
					ReadKey: trial.ReadKey, ReadUsage: trial.ReadUsage,
				})
				if err != nil {
					return nil, err
				}
				options = append(options, option)
			}
			if trial := features.AmazonFirstPage; trial != nil {
				option, err := httpapi.WithAmazonFirstPageTrial(trial.Approval, trial.ReadKey)
				if err != nil {
					return nil, err
				}
				options = append(options, option)
			}
			if features.ProjectCenterDB != nil {
				options = append(options, httpapi.WithProjectCenter(features.ProjectCenterDB))
			}
			if features.ReportCenterDB != nil {
				options = append(options, httpapi.WithReportCenter(features.ReportCenterDB))
			}
			if features.SheinOfflineRecords {
				options = append(options, httpapi.WithSheinOfflineRecords(features.ApprovedAssetDB))
			}
			if features.SheinTargetReportSources {
				options = append(options, httpapi.WithSheinTargetReportSources())
			}
			if features.Ecoservices != nil {
				e := features.Ecoservices
				options = append(options, httpapi.WithEcoservices(httpapi.EcoservicesDependencies{Capacity: e.Capacity, NonPaymentOnly: e.NonPaymentOnly, DB: e.DB, Objects: e.Objects, Channel: e.Channel, Protection: e.Protection, MerchantProtection: e.MerchantProtection}))
			}
			if features.NotificationCenterDB != nil {
				options = append(options, httpapi.WithNotificationCenter(features.NotificationCenterDB))
			}
			if features.BrowserKernel != nil {
				if features.BrowserKernel.InventoryOnly() {
					options = append(options, httpapi.WithBrowserKernelInventory(features.BrowserKernelDB))
				} else {
					options = append(options, httpapi.WithBrowserKernelCatalog(features.BrowserKernelDB, features.BrowserKernel.ArtifactOrigins))
				}
			}
			if features.Knowledge != nil {
				options = append(options, httpapi.WithKnowledge(features.Knowledge))
			}
			if features.ProductAgent != nil && !features.ProductAgent.Enabled {
				options = append(options, httpapi.WithAgentConfiguration(features.ProductAgentDB))
			}
			if features.ProductAgent != nil && features.ProductAgent.Enabled {
				p := features.ProductAgent
				ledger, err := aistore.NewStartupInvocationRecorder(ctx, features.ProductAgentDB)
				if err != nil {
					return nil, err
				}
				var operator *httpapi.TitlePilotOperator
				if t := features.TitlePilot; t != nil {
					operator = &httpapi.TitlePilotOperator{Host: t.Address(), BatchID: t.BatchID, OrganizationID: t.OrganizationID,
						ActorID: t.ActorID, MemberID: t.MemberID, SamplesDigest: t.SamplesDigest, ProfileDigest: t.ProfileDigest,
						CredentialRevision: t.CredentialRevision, PriceVersion: t.PriceVersion, FXVersion: t.FXVersion,
						ExecutionApprovalID: t.ExecutionApprovalID, NotBefore: t.NotBefore, NotAfter: t.NotAfter, Register: features.RegisterTitlePilotOperator,
						VerifyIsolation: features.VerifyTitlePilotIsolation}
				}
				var imageTrialPolicy governed.RoutePolicy
				if p.ImagePlanningTrialPolicy != nil {
					imageTrialPolicy = *p.ImagePlanningTrialPolicy
				}
				titleAssets := features.ProductAgentAssetDB
				if p.OwnedTitleOptimization {
					titleAssets = features.ApprovedAssetDB
				}
				options = append(options, httpapi.WithProductAgent(httpapi.ProductAgentDependencies{ProductVisionOrganization: p.ProductVisionOrganization, BailianAcquisitionTitle: p.BailianAcquisitionTitle, ConfirmedSellingPointScope: p.ConfirmedSellingPointScope, ImagePlanningTrial: p.ImagePlanningTrial, ImagePlanningTrialPolicy: imageTrialPolicy, PlatformChannels: features.PlatformChannels, ScriptSandbox: p.ScriptSandbox, ScriptTrialIdentity: p.ScriptTrialIdentity, TitlePilotOperator: operator, ChannelCredentials: features.ChannelCredentials, CurrentTextPolicies: features.CurrentTextPolicies, RunDB: features.ProductAgentDB, ReviewDB: features.ProductReviewDB, AssetDB: titleAssets, Ledger: ledger, TextPolicies: p.TextPolicies, ContentTextPolicies: p.ContentTextPolicies, MaterialsTextPolicies: p.MaterialsTextPolicies, SelectionTextPolicies: p.SelectionTextPolicies, ResearchTextPolicies: p.ResearchTextPolicies, DiagnosisTextPolicies: p.DiagnosisTextPolicies, ImageAnalysisPolicies: p.ImageAnalysisPolicies, Enabled: true, ContentTitleOnly: p.ContentTitleOnly, ContentOnly: p.ContentOnly, ContentConfigurationOnly: p.ContentConfigurationOnly, ContentImageConfigurationOnly: p.ContentImageConfigurationOnly, OwnedTitleOptimization: p.OwnedTitleOptimization, OwnedResearchSelection: p.OwnedResearchSelection, AllowedOrganizationIDs: p.AllowedOrganizationIDs, Limits: p.Limits()}))
			}
			if features.AIWorkbench != nil && features.AIWorkbench.Enabled {
				chat := httpapi.AIWorkbenchDependencies{CommerceDecision: features.AIWorkbench.CommerceDecision, Search: features.Search, PlainReplyOrganizationID: features.AIWorkbench.PlainReplyOrganizationID, ChatTurnsEnabled: features.AIWorkbench.ChatTurnsEnabled, DB: features.AIWorkbenchDB, PlanningTextPolicies: features.AIWorkbench.PlanningTextPolicies, StoreRouteTextPolicies: features.AIWorkbench.StoreRouteTextPolicies, ChatIntentTextPolicies: features.AIWorkbench.ChatIntentTextPolicies, ConversationOnly: features.AIWorkbench.ConversationOnly, ContentTasks: features.AIWorkbench.ContentTasks, AllowedOrganizationIDs: features.AIWorkbench.AllowedOrganizationIDs}
				if features.AIWorkbench.DynamicCommerceGoal && !features.AIWorkbench.ConversationOnly {
					chat.RetainedFullDynamicCommerceGoal = true
				}
				if features.AIWorkbench.DynamicCommerceGoal && features.AIWorkbench.ConversationOnly {
					ledger, err := aistore.NewStartupInvocationRecorder(ctx, features.ProductAgentDB)
					if err != nil || !ledger.SharedPlatformDispatchPrepared(ctx) {
						return nil, errors.New("dynamic commerce invocation owner unavailable")
					}
					chat.DynamicCommerceGoal = &httpapi.DynamicCommerceGoalDependencies{RunDB: features.ProductAgentDB, Ledger: ledger,
						ChannelCredentials: features.ChannelCredentials, CurrentTextPolicies: features.CurrentTextPolicies}
				}
				chat.ShopTitleReceipts = features.AIWorkbench.ShopTitleReceipts
				chat.StoreRouteChoice = features.AIWorkbench.StoreRouteChoice
				if chat.StoreRouteChoice != nil && features.ProductAgent != nil && !features.ProductAgent.Enabled {
					ledger, err := aistore.NewStartupInvocationRecorder(ctx, features.ProductAgentDB)
					if err != nil {
						return nil, err
					}
					chat.StoreRouteChoiceRuntime = &httpapi.StoreRouteChoiceRuntimeDependencies{
						Ledger: ledger, PlatformChannels: features.PlatformChannels,
					}
				}
				if storage := features.ChatImageStorage; storage != nil {
					chat.ChatImages = &httpapi.ChatImageStorage{Objects: storage.Objects, Capacity: storage.Capacity, Namespace: storage.Namespace}
				}
				if features.AIWorkbenchScheduleClient != nil {
					chat.StoreDailyReports = features.AIWorkbench.Schedules != nil && features.AIWorkbench.Schedules.StoreDailyReports
					chat.Schedules = &scheduledruntime.Backend{Client: features.AIWorkbenchScheduleClient}
					chat.ScheduleStop = features.AIWorkbenchScheduleStop
				}
				chat.OwnProductIntakeEnabled = features.AIWorkbench.OwnProductIntakeEnabled
				chat.OwnProductAnalysis = features.AIWorkbench.OwnProductAnalysis
				options = append(options, httpapi.WithAIWorkbench(chat))
			}
			if features.RuntimeContext != nil {
				options = append(options, httpapi.WithRuntimeContext(features.RuntimeContext))
			}
			options = append(options, httpapi.WithResourceConsumerRecoveryStop(features.ResourceConsumerRecoveryStop))
			if features.CommercialOwnerDB != nil {
				options = append(options, httpapi.WithCommercialOwnerDatabase(features.CommercialOwnerDB))
			}
			if features.StoreCenterDB != nil {
				options = append(options, httpapi.WithStoreCenter(features.StoreCenterDB))
				if features.OfficialStoreApplications != nil {
					options = append(options, httpapi.WithStoreOfficialApplications(features.OfficialStoreApplications))
				}
			}
			if shopifyPairingTrial {
				options = append(options, httpapi.WithShopifyPairingTrial())
			}
			if features.Fulfillment != nil {
				options = append(options, httpapi.WithFulfillment(fulfillmentmodule.Dependencies{Configuration: features.Fulfillment, Starter: fulfillmentruntime.Starter{Client: features.FulfillmentWorkflow}, NewWorker: fulfillmentruntime.WorkerFactory(features.FulfillmentWorkflow, features.FulfillmentLifecycle), Lifecycle: features.FulfillmentLifecycle}))
			}
			if features.OperationsCockpit {
				options = append(options, httpapi.WithOperationsCockpit())
			}
			if features.StoreObservationsHistoryOnly {
				options = append(options, httpapi.WithStoreObservations(httpapi.StoreObservationsDependencies{HistoryOnly: true}))
			} else if features.StoreObservationsWorkflow != nil {
				options = append(options, httpapi.WithStoreObservations(httpapi.StoreObservationsDependencies{PreparationOnly: features.StoreObservationsPreparationOnly, Starter: observationruntime.Starter{Client: features.StoreObservationsWorkflow}, Lifecycle: features.StoreObservationsLifecycle, NewWorker: observationruntime.WorkerFactory(features.StoreObservationsWorkflow, features.StoreObservationsLifecycle)}))
			}
			if features.LocalTrialDB != nil {
				options = append(options, httpapi.WithIssue36Trial(features.LocalTrialDB))
			}
			if features.MoneyOwnerDB != nil {
				options = append(options, httpapi.WithMoneyOwnerDatabase(features.MoneyOwnerDB), httpapi.WithCommercialBillingRecoveryStop(features.CommercialBillingRecoveryStop))
			}
			if features.ProductAcquisitionDB != nil {
				options = append(options, httpapi.WithProductAcquisition(features.ProductAcquisitionDB))
				options = append(options, httpapi.WithBrowserCapture())
			}
			if features.ToolMarketDB != nil && features.ToolMarket != nil {
				options = append(options, httpapi.WithToolMarket(httpapi.ToolMarketDependencies{DB: features.ToolMarketDB, Package: features.ToolMarket.PackageConfig()}))
			}
			if features.DataServices != nil {
				d := features.DataServices
				dataDependencies := httpapi.DataServicesDependencies{ExecutionEnabled: d.ExecutionEnabled, ProductDB: features.DataServicesDB, TrustedProxyCIDRs: d.TrustedProxyCIDRs}
				if d.ExecutionEnabled {
					dataDependencies.Provider, dataDependencies.Worker = features.DataServicesProvider, features.DataServicesWorker
					dataDependencies.Starter = dataservicesruntime.TemporalStarter{Client: features.DataServicesWorkflow}
					dataDependencies.NewWorker = func(runner dataservicesruntime.JobRunner) (dataservicesruntime.Worker, error) {
						return dataservicesruntime.NewWorker(features.DataServicesWorkflow, runner)
					}
				}
				options = append(options, httpapi.WithDataServices(dataDependencies))
			}
			if features.WalmartReuseDrafts {
				options = append(options, httpapi.WithWalmartReuseDrafts())
			}
			if features.AdoptedSheinDrafts {
				options = append(options, httpapi.WithAdoptedSheinDrafts())
			}
			if features.ProductCollections {
				if features.ProductAcquisitionDB != nil {
					options = append(options, httpapi.WithAmazonBrowserCapture())
				}
				options = append(options, httpapi.WithProductCollections())
			}
			if features.SourceMaterials {
				options = append(options, httpapi.WithSourceMaterials(features.ApprovedAssetDB))
			}
			if features.AcquisitionPlans {
				options = append(options, httpapi.WithAcquisitionPlans())
			}
			if features.SupplyCompletionDrafts {
				options = append(options, httpapi.WithListingCompletionDrafts())
			}
			if features.SourceMediaStorage != nil {
				options = append(options, httpapi.WithCollectionSourceMedia(features.SourceMediaStorage))
			}
			if t := features.PrivateDraftTrial; t != nil {
				options = append(options, httpapi.WithPrivateDraftTrial(httpapi.PrivateDraftTrialDependencies{Scope: collection.Scope{OrganizationID: t.OrganizationID, ActorID: t.ActorID, MemberID: t.MemberID}, StoreID: t.StoreID}))
			}
			if t := features.ControlledLocalDraft; t != nil {
				options = append(options, httpapi.WithControlledLocalDraft(httpapi.ControlledLocalDraftDependencies{Policy: t.Policy(), AssetDB: features.ApprovedAssetDB}))
			}
			if t := features.ShopifyMediaTrial; t != nil {
				productID := t.DraftProductGID[strings.LastIndex(t.DraftProductGID, "/")+1:]
				confirmation := &listingapp.ShopifyMediaConfirmation{
					Organization: t.OrganizationID, SourceID: t.SourceID, StoreID: t.StoreID,
					Domain: t.Domain, Product: productID, ShopKey: t.ShopKey, Generation: t.Generation,
					PairedInstallation: isolatedShopifyBinding,
					Fixture: listingapp.ShopifyMediaTrialFixture{
						ActorID: t.ActorID, MemberID: t.MemberID, ProductKey: t.ProductKey, SourceVersion: uint64(t.SourceVersion),
						ApprovalHash: t.ApprovedDigest, GalleryHash: t.GalleryDigest, AppendHash: t.AppendDigest,
						StartsAt: t.ServiceStartsAt, ExpiresAt: t.ServiceExpiresAt,
					},
				}
				if features.ShopifyMediaRestartReadOnly {
					confirmation.ReadOnly = true
					confirmation.ReadStatus = func(ctx context.Context, op submission.ShopifyMediaOperation) (submission.ShopifyMediaPlan, submission.ShopifyMediaStatus, bool, error) {
						return submissionstore.ReadOnlyShopifyMediaStatus(ctx, features.ShopifyMediaLedgerDB, op)
					}
				} else if features.ShopifyMediaUnusedRecovery != nil {
					target := submission.ShopifyMediaOperation{
						Owner:   collection.Scope{OrganizationID: t.OrganizationID, ActorID: t.ActorID, MemberID: t.MemberID},
						ShopKey: t.ShopKey, Generation: t.Generation, ProductID: t.DraftProductGID, SourceKey: t.ProductKey,
					}
					journal, journalErr := submissionstore.NewRecoveredIsolatedShopifyMediaJournal(ctx, features.ShopifyMediaLedgerDB, features.ShopifyMediaUnusedRecovery, target)
					if journalErr != nil {
						return nil, fmt.Errorf("open recovered Shopify media journal: %w", journalErr)
					}
					confirmation.Sync.Journal = journal
				} else {
					journal, journalErr := submissionstore.NewIsolatedShopifyMediaJournal(ctx, features.ShopifyMediaLedgerDB, features.ShopifyMediaLiveIsolation)
					if journalErr != nil {
						return nil, fmt.Errorf("open isolated Shopify media journal: %w", journalErr)
					}
					confirmation.Sync.Journal = journal
				}
				options = append(options, httpapi.WithShopifyMediaTrial(features.ApprovedAssetDB, previewOwnedImages, confirmation, t.StoreWindow(), mediaRolePolicies))
			} else if previewImages != nil {
				options = append(options, httpapi.WithShopifyDraftPreview(features.ApprovedAssetDB, previewImages))
			} else if features.ListingWorkflow != nil {
				options = append(options, httpapi.WithListing(httpapi.ListingDependencies{AssetDB: features.ApprovedAssetDB, ShopifyChannelWindow: currentapplication.ReadShopifyChannelWindowFile(features.ShopifyChannelWindowFile), Starter: listingoperation.TemporalOperationStarter{Client: features.ListingWorkflow}, NewWorker: listingoperation.WorkerFactory(features.ListingWorkflow), Worker: features.ListingWorker}))
			}
			if features.MarketStorage != nil {
				options = append(options, httpapi.WithSupplyMarket(httpapi.SupplyMarketDependencies{Storage: features.MarketStorage, CatalogProtection: features.PODCatalogProtection, CatalogTransport: currentapplication.PODCatalogTransport(features.PODCatalogProtection != nil)}))
			}
			if features.POD != nil {
				p := features.POD
				options = append(options, httpapi.WithPOD(httpapi.PODDependencies{AssetDB: features.PODAssetDB, Credentials: features.PODCredentials, HTTP: &http.Client{Timeout: 15 * time.Second}, OSSHosts: p.OSSHosts, Starter: podruntime.TemporalStarter{Client: features.PODWorkflow}, NewWorker: func(p *podapp.Processor) (podapp.Worker, error) { return podruntime.NewWorker(features.PODWorkflow, p) }, Worker: features.PODWorker}))
			}
			if features.ImageAgentDB != nil {
				if features.FullImageSet {
					options = append(options, httpapi.WithFullImageSet(features.ImageAgentDB, features.ImageAgentWorkflow, httpapi.FullImageSetDependencies{ChannelCredentials: features.ChannelCredentials, CurrentImagePolicies: features.CurrentImagePolicies, AssetDB: features.ImageSetAssetDB, WorkerDB: features.ImageSetWorkerDB, WorkerConfig: features.ImageSetWorkerConfig, Client: features.ImageSetTemporal, Worker: features.ImageSetWorker}))
				} else {
					options = append(options, httpapi.WithAcquisitionImageAgent(features.ImageAgentDB, features.ImageAgentWorkflow))
				}
			}
			if features.AccountAuditImageDB != nil || features.AccountAuditProductDB != nil {
				options = append(options, httpapi.WithAccountAuditUsageSources(features.AccountAuditImageDB, features.AccountAuditProductDB))
			}
			if features.ReferralDB != nil {
				options = append(options, httpapi.WithReferrals(features.ReferralDB), httpapi.WithReferralMaturityStop(features.ReferralMaturityStop))
			}
			if features.MembershipDB != nil && features.ShopifyMediaTrial == nil {
				if features.Membership == nil {
					return nil, fmt.Errorf("membership configuration unavailable")
				}
				options = append(options, httpapi.WithMembership(httpapi.MembershipDependencies{ReceiptDB: features.MembershipDB, ProviderOrigin: features.Membership.ProviderOrigin, ReadToken: features.Membership.ReadToken, WriteToken: features.Membership.WriteToken, InvitationMail: features.Membership.InvitationMail}))
			}
			server, buildErr := httpapi.NewCurrentApplicationWithOptions(ctx, source, cfg, logger, options...)
			return server, buildErr
		},
		NewApplication: func(ctx context.Context, source *gorm.DB, cfg *coreconfig.Config, logger *logrus.Logger) (*http.Server, error) {
			return httpapi.NewCurrentApplication(ctx, source, cfg, logger)
		},
		NewReferralsApplication: func(ctx context.Context, source, referrals *gorm.DB, maturityStop *func(), cfg *coreconfig.Config, logger *logrus.Logger) (*http.Server, error) {
			return httpapi.NewCurrentApplicationWithOptions(ctx, source, cfg, logger, httpapi.WithReferrals(referrals), httpapi.WithReferralMaturityStop(maturityStop))
		},
		CloseDatabase: platformdatabase.Close,
	})
}

func databaseConfig(cfg currentapplication.DatabaseConfig) *platformdatabase.Config {
	return &platformdatabase.Config{
		Host: cfg.Host, Port: cfg.Port, User: cfg.User, Password: cfg.Password, Database: cfg.Database,
		MaxConnections: cfg.MaxConnections, MaxIdleConnections: cfg.MaxConnections, ConnectionMaxLifetime: time.Hour,
	}
}

func dialCurrentWorkflow(ctx context.Context, address, namespace string) (client.Client, func() error, error) {
	current, err := client.DialContext(ctx, client.Options{HostPort: address, Namespace: namespace})
	if err != nil {
		return nil, nil, err
	}
	return current, func() error { current.Close(); return nil }, nil
}
