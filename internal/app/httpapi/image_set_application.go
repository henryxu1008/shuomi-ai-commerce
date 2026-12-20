package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	appruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime"
	imageworker "github.com/henryxu1008/shuomi-ai-commerce/internal/app/worker/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/assetpublication"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillimage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
	skillcap "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"math"
	"net/http"
	"reflect"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

type imageRunHistory interface {
	Get(context.Context, string) (imageagent.RunProjection, error)
	GetPreparedImageSet(context.Context, imageagent.ImageSourceContextKind, string, string) (imageagent.RunProjection, error)
	GetPreparedArtwork(context.Context, string) (imageagent.PreparedArtwork, error)
	GetPreparedArtworkByKey(context.Context, string, string) (imageagent.PreparedArtwork, error)
}

type fullImageApplication struct {
	verifyChatGallery        func(context.Context, imageagent.ExecutionIdentity, *imageagent.GalleryStage, imageagent.ImageSourceBinding) *savedScene
	previewContentImage      func(context.Context, collection.Scope, asset.SourceSelectionRequest, func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)) (asset.ContentMainImagePreview, error)
	confirmContentImage      func(context.Context, collection.Scope, string, string, asset.SourceSelectionRequest, func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)) (asset.ApprovalReceipt, error)
	restrictedOrganization   string
	artworkOrganization      string
	artworkModels            *d.SharedModelService
	autonomous               *autonomousImageRuntime
	deliveryTaskStartEnabled bool
	imageTasks               *aiWorkbenchApplication
	delivery                 *asset.ImageDeliveryService
	capacity                 imageagent.ImageConfigurationCapacity
	history                  imageRunHistory
	executionDisabled        bool
	platformDefaultEnabled   bool
	skills                   *skillstore.Store
	artwork                  imageagent.ArtworkPublisher
	service                  *imageagent.Service
	readSources              imageapp.ImageSetSourceReader
	contexts                 *imageapp.ImageSetContextReader
	quotes                   imageagent.ImageSetQuoteReader
	selections               *asset.ImageSetService
	inventories              asset.ImageSetInventoryReader
	approvals                asset.ApprovalCommitReader
	publicURLs               imageagent.DurableAssetPublicURLResolver
	trial                    *imageagent.IsolatedTrialGeneratedURLPolicy
	configuration            *configstore.Store
	memberConfiguration      imageMemberConfigurationReader
	memberSettingsAccess     func(context.Context, collection.Scope) error
	recent                   imageagent.ImageSetRunReader
	generationFacts          imageGenerationFactReader
	gate                     imageagent.TenantAllowlistStartGate
	rules                    listingapp.ImageSetTargetRules
	manualAvailable          bool
}

type productImagePolicies struct {
	d.SharedCategoryReader
	d.ProductImageDefaultReader
	d.PlatformGRSaiProductImageReader
	autoFill d.PlatformGRSaiAutoFillReader
}

func (p productImagePolicies) ReadPlatformGRSaiAutoFill(ctx context.Context, org string) (d.ModelQualification, string, error) {
	if p.autoFill == nil {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	return p.autoFill.ReadPlatformGRSaiAutoFill(ctx, org)
}

func (p productImagePolicies) PresetImageTransport(owned bool, provider string) http.RoundTripper {
	reader, ok := p.SharedCategoryReader.(d.ImageTransportReader)
	if !ok {
		return nil
	}
	return reader.PresetImageTransport(owned, provider)
}

func (p productImagePolicies) ReadImageDispatch(ctx context.Context, org, binding string) (d.AbilityImageOption, error) {
	reader, ok := p.SharedCategoryReader.(d.ImageDispatchReader)
	if !ok {
		return d.AbilityImageOption{}, d.ErrUnavailable
	}
	return reader.ReadImageDispatch(ctx, org, binding)
}

func (p productImagePolicies) ReadAbilityImages(ctx context.Context, org string) ([]d.AbilityImageOption, error) {
	reader, ok := p.SharedCategoryReader.(d.AbilityImageReader)
	if !ok {
		return nil, nil
	}
	return reader.ReadAbilityImages(ctx, org)
}
func (p productImagePolicies) ReadOwnedProductImages(ctx context.Context, org string) ([]d.OwnedProductImageOption, error) {
	reader, ok := p.SharedCategoryReader.(d.OwnedProductImageReader)
	if !ok {
		return nil, nil
	}
	return reader.ReadOwnedProductImages(ctx, org)
}

func (a *fullImageApplication) runs() imageRunHistory {
	if a.history != nil {
		return a.history
	}
	if a.service != nil {
		return a.service
	}
	return nil
}

type FullImageSetDependencies = appruntime.FullImageSetDependencies

type imageMediaScopeAuthority struct {
	current listingapp.OrganizationExecutionAuthorizer
}

func (a imageMediaScopeAuthority) Authorize(ctx context.Context, permission string) (collection.Scope, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || id.EffectiveOrganizationID != id.TenantID {
		return collection.Scope{}, collection.ErrForbidden
	}
	scope := collection.Scope{OrganizationID: id.TenantID, ActorID: id.UserID, MemberID: id.EffectiveMemberID}
	if permission != collection.PermissionManage || scope.Validate() != nil {
		return collection.Scope{}, collection.ErrForbidden
	}
	if err := a.current.AuthorizeExecution(ctx, scope, permission); err != nil {
		return collection.Scope{}, err
	}
	return scope, nil
}

func WithFullImageSet(db *gorm.DB, workflows imageagent.WorkflowClient, d FullImageSetDependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) {
		o.imageAgents++
		o.imageAgentDB = db
		o.imageAgentWorkflows = workflows
		copy := d
		o.fullImages = &copy
	}
}

// Source evidence uses its own live permission. Image write is separately
// checked by the route and by the generation worker before every dispatch.
type imageSourceScopeAuthority struct {
	current listingapp.OrganizationExecutionAuthorizer
}

func (a imageSourceScopeAuthority) AuthorizeImageExecution(ctx context.Context, scope collection.Scope) error {
	return a.current.AuthorizeImageSource(ctx, scope)
}

// The caller owns the API/worker, configuration, source, resource and Asset
// pools. This assembly installs no schema and starts no provider or worker.
func buildFullImageApplication(ctx context.Context, productDB, imageDB, workerDB, configurationDB, resourceDB, assetDB *gorm.DB, workflows imageagent.WorkflowClient, products imageapp.EffectiveImageProductReader, live listingapp.OrganizationExecutionAuthorizer, supply *listingModule, preparationSources *preparation.SourceSelector, current, workerConfig *config.Config, collections *collection.Service, logger *logrus.Logger, currentPolicies d.SharedCategoryReader, channelCredentials credential.SecretReader, confirmedCopy imageagent.ImageTextReviewReader, sourceMedia *collectionSourceMediaDependencies) (*fullImageApplication, appruntime.ImageAgentTemporalDependencies, error) {
	var empty appruntime.ImageAgentTemporalDependencies
	var manual asset.ManualImageReader
	var managed *imageapp.ManagedOriginals
	if ctx == nil || productDB == nil || imageDB == nil || configurationDB == nil || resourceDB == nil || assetDB == nil || assetDB == imageDB || assetDB == workerDB || products.Snapshots == nil || products.Applied == nil || live.Permissions == nil || current == nil {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	executing := current.ImageAgent.Generation.Enabled
	if executing && (workerDB == nil || workerDB == imageDB || workflows == nil || workerConfig == nil || !current.ImageAgent.Generation.Configured() || workerConfig.ImageAgent.Generation != current.ImageAgent.Generation || !reflect.DeepEqual(workerConfig.ImageAgent.Admission, current.ImageAgent.Admission) || workerConfig.ImageAgent.ArtifactStore.PublicBase != current.ImageAgent.ArtifactStore.PublicBase || workerConfig.ImageAgent.ArtifactStore.S3.Bucket != current.ImageAgent.ArtifactStore.S3.Bucket) {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	if executing && current.ImageAgent.Generation.MaximumMicropoints > math.MaxInt64/32 {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := imagestore.VerifyOrganizationRuntimePermissions(startup, imageDB); err != nil {
		return nil, empty, err
	}
	if executing {
		if err := imagestore.VerifyOrganizationWorkerRuntimePermissions(startup, workerDB); err != nil {
			return nil, empty, err
		}
	}
	if err := assetstore.VerifySourceRuntimePermissions(startup, assetDB); err != nil {
		return nil, empty, err
	}
	if err := configstore.VerifySchema(startup, configurationDB); err != nil {
		return nil, empty, err
	}
	configuration, err := configstore.New(configurationDB)
	if err != nil {
		return nil, empty, err
	}
	if sourceMedia != nil && current.ProductCollectionSourceMedia.Enabled {
		manual = newImageSetManualMedia(sourceMedia, imageMediaScopeAuthority{current: live})
		if executing && sourceMedia.Storage != nil {
			publications, err := newOwnProductHistoryReader(productDB)
			if err != nil {
				return nil, empty, err
			}
			managed = &imageapp.ManagedOriginals{Publications: publications, IdentifyOriginals: listingapp.SourceImages,
				OwnedReference: sourceMedia.classifyPublishedReference, OwnedSource: sourceMedia.readAuthorizedPublished}
		}
	}
	sourceLive := imageSourceScopeAuthority{current: live}
	restricted := current.ImageAgent.RestrictedOrganization
	imageAuth := newFullImageWorkerAuthorizer(live, restricted)
	skills, err := skillstore.New(configurationDB)
	if err != nil {
		return nil, empty, err
	}
	methods, err := skillimage.New(skills, imageAuth)
	if err != nil {
		return nil, empty, err
	}
	configuration = configuration.WithImageSkillCheck(func(ctx context.Context, tx *gorm.DB, cmd agentconfig.ImageStartCommand) error {
		principal := skillcap.Principal{OrganizationID: cmd.Scope.OrganizationID, UserID: cmd.Scope.ActorID, MemberID: cmd.MemberID, UseOrganization: true}
		return skills.CheckImageUseInTransaction(ctx, tx, principal, *cmd.ImageSkillRef)
	})
	sourceAuth := imageapp.ScopedImageAuthorizer{Live: sourceLive}
	receipts, err := newImageSetAcquisitionReceipts(startup, productDB, imageapp.ImagePublicationScopeAuthorizer{Live: sourceLive})
	if err != nil {
		return nil, empty, err
	}
	sources := imageapp.ImageSetSourceRouter{Acquisition: imageapp.AcquisitionImageSetSources{Receipts: receipts, Authorization: sourceAuth, Products: products}}
	var genericSource *preparation.SourceSelector
	if preparationSources != nil {
		// WithExecution configures its receiver; keep the browser owner untouched.
		copy := *preparationSources
		genericSource, err = copy.WithExecution(live, collection.ExecutionOwnerAuthority{Authorization: live})
		if err != nil {
			return nil, empty, err
		}
		sources.Supply = listingapp.ImageSetSources{ExecutionSources: genericSource, ExecutionAuthorization: live, Products: imagePreparationProductReader{products}, Managed: managed}
	}
	if supply != nil {
		if supply.app == nil {
			return nil, empty, imageagent.ErrCommandBlocked
		}
		sources.Supply = listingapp.ImageSetSources{ExecutionSources: supply.app.Sources, ExecutionAuthorization: live, Products: supply.app.Products, Managed: managed}
	}
	if collections != nil {
		sources.OwnProduct = listingapp.OwnProductImageSources{Items: collections, Authorization: live, Products: products, Managed: managed, Write: true}
	}
	readSources := sources
	if own, ok := readSources.OwnProduct.(listingapp.OwnProductImageSources); ok {
		own.Write = false
		readSources.OwnProduct = own
	}
	if genericSource != nil {
		readSources.Supply = listingapp.ImageSetSources{Permission: preparation.PermissionRead, ExecutionSources: genericSource, ExecutionAuthorization: live, Products: imagePreparationProductReader{products}, Managed: managed}
	}
	sourceSelections := imageapp.ImageSetSourceSelectionReader{Sources: sources}
	rules := listingapp.ImageSetTargetRules{}
	if supply != nil {
		readSources.Supply = listingapp.ImageSetSources{Permission: preparation.PermissionRead, ExecutionSources: supply.app.Sources, ExecutionAuthorization: live, Products: supply.app.Products, Managed: managed}
		rules = listingapp.ImageSetTargetRules{Records: supply.app.Records, Sources: sourceSelections, Rules: supply.app.Rules}
	}
	contexts, err := imageapp.NewImageSetContextReader(sources, rules, newImageSetSourceByteReader(), productimage.MaxInlineArtifactBytes)
	if err != nil {
		return nil, empty, err
	}
	contexts.Managed = managed
	publicURLs := imageAgentDurableAssetPublicURLResolver(current)
	if publicURLs == nil {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	var trial *imageagent.IsolatedTrialGeneratedURLPolicy
	if current.ImageAgent.ArtifactStore.IsolatedTrialGeneratedURLs {
		trial, err = imageagent.NewIsolatedTrialGeneratedURLPolicy(current.ImageAgent.ArtifactStore.PublicBase, current.ImageAgent.ArtifactStore.S3.Bucket)
		if err != nil {
			return nil, empty, err
		}
	}
	apiRepository := imagestore.NewOrganizationRepository(imageDB)
	recent, ok := apiRepository.(imageagent.ImageSetRunReader)
	if !ok {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	generationFacts, ok := apiRepository.(imageGenerationFactReader)
	if !ok {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	assetRepository, err := assetstore.NewRepository(assetDB)
	if err != nil {
		return nil, empty, err
	}
	inventories, ok := assetRepository.(asset.ImageSetInventoryReader)
	if !ok {
		return nil, empty, asset.ErrRepositoryUnavailable
	}
	approvals, err := assetstore.NewBoundedApprovalCommitReader(assetDB, 2<<20)
	if err != nil {
		return nil, empty, err
	}
	history, err := imageagent.NewRunReader(apiRepository)
	if err != nil {
		return nil, empty, err
	}
	delivery, deliveryErr := buildImageDelivery(startup, current, productDB, resourceDB, assetDB,
		imageapp.ImageSetSourceSelectionReader{Sources: readSources}, approvals, imageDeliveryAdmission(configuration, live), sourceMedia)
	if deliveryErr != nil && logger != nil {
		logger.Warn("Product image file delivery is unavailable")
	}
	if !executing {
		var artwork imageagent.ArtworkPublisher
		if restricted == "" && artworkConfigurationReady(startup, configurationDB, productDB, collections != nil) {
			artwork, err = buildPODArtworkPublisher(startup, productDB, apiRepository, publicURLs, configuration, imageMediaScopeAuthority{current: live}, trial)
			if err != nil {
				return nil, empty, err
			}
		}
		return &fullImageApplication{restrictedOrganization: restricted, delivery: delivery, history: history, executionDisabled: true, skills: skills, artwork: artwork, readSources: readSources, contexts: contexts, inventories: inventories, approvals: approvals, publicURLs: publicURLs, trial: trial, configuration: configuration, memberConfiguration: configuration, memberSettingsAccess: live.AuthorizeImageMemberSettings, recent: recent, generationFacts: generationFacts, rules: rules, manualAvailable: manual != nil}, empty, nil
	}
	configPool, err := configurationDB.DB()
	if err != nil {
		return nil, empty, err
	}
	capacity, maxActivities := imageapp.NewConfigurationCapacity(configPool.Stats().MaxOpenConnections)
	workerRepository := imagestore.NewOrganizationRepository(workerDB)
	platformStop, _ := apiRepository.(imageagent.PlatformProductImageStopReader)
	quotes, err := imageworker.NewImageGenerationQuoteReader(current.ImageAgent.Generation, currentPolicies, platformStop)
	if err != nil {
		return nil, empty, err
	}
	generatedMaterials, err := imageworker.NewImageSetMaterialReader(workerConfig)
	if err != nil {
		return nil, empty, err
	}
	newSelections := func(repository imageagent.Repository, api bool) (*asset.ImageSetService, error) {
		facts, ok := repository.(imageagent.GenerationFactRepository)
		if !ok {
			return nil, imageagent.ErrCommandBlocked
		}
		materializations, ok := repository.(assetpublication.ImageMaterializationReader)
		if !ok {
			return nil, imageagent.ErrCommandBlocked
		}
		candidates, err := assetpublication.NewImageSetCandidateReader(repository, facts, materializations, publicURLs, trial)
		if err != nil {
			return nil, err
		}
		candidates.WithImageMethods(methods)
		if api && delivery != nil {
			materials := delivery.Materials.(imageapp.DeliveryMaterials)
			writeSources := imageapp.ImageSetSourceRouter{OwnProduct: sources.OwnProduct}
			if listing, ok := sources.Supply.(listingapp.ImageSetSources); ok {
				writeSources.Supply = listing.ForDeliveryWrite()
			}
			materials.WriteSources = imageapp.ImageSetSourceSelectionReader{Sources: writeSources}
			materials.Candidates, materials.MethodUse = candidates, candidates
			materials.RunAdmission = imageSelectionModeAdmission(repository, configuration)
			materials.Generated = generatedMaterials.Read
			materials.Inventory = inventories
			delivery.Materials = materials
		}
		images := listingapp.NewPublicImageProbe()
		targets := imageapp.ImageSetMaterialTargetResolver{ReadBytes: newImageSetSourceByteReader(), ReadGeneratedBytes: generatedMaterials.Read, Official: listingapp.ImageSetAssetTargetResolver{Rules: rules, Images: images, ReadGeneratedBytes: generatedMaterials.Read}}
		if manual != nil {
			targets.ReadOwnedSource = sourceMedia.readAuthorizedPublished
		}
		service, err := asset.NewImageSetService(sourceSelections, assetRepository, inventories, approvals, candidates, targets)
		if err != nil {
			return nil, err
		}
		if manual != nil {
			service.WithManualImages(manual)
		}
		service.WithExecutionPolicy(imageSelectionModeAdmission(repository, configuration))
		return service, nil
	}
	selections, err := newSelections(apiRepository, true)
	if err != nil {
		return nil, empty, err
	}
	selections.WithPreviewCapacity(func(ctx context.Context) (func(), error) {
		return capacity.Acquire(ctx, 1)
	})
	workerSelections, err := newSelections(workerRepository, false)
	if err != nil {
		return nil, empty, err
	}
	publisher, err := assetpublication.NewImageSetPublisher(workerRepository, workerSelections)
	if err != nil {
		return nil, empty, err
	}
	gate := imageagent.TenantAllowlistStartGate{Enabled: current.ImageAgent.Admission.Enabled && channelCredentials != nil, AllowedTenantIDs: append([]string(nil), current.ImageAgent.Admission.AllowedTenantIDs...)}
	var artwork imageagent.ArtworkPublisher
	var artworkConfiguration agentconfig.ArtworkConfigurationRepository
	approvedArtwork := current.ImageAgent.ArtworkOrganization
	if (restricted == "" || approvedArtwork == restricted) && artworkConfigurationReady(startup, configurationDB, productDB, collections != nil) {
		artwork, err = buildPODArtworkPublisher(startup, productDB, workerRepository, publicURLs, configuration, imageMediaScopeAuthority{current: live}, trial)
		if err != nil {
			return nil, empty, err
		}
		artworkConfiguration = artworkAdmissionConfiguration{ArtworkConfigurationRepository: configuration, authorize: live.AuthorizeExecution}
	}
	autonomous := &autonomousImageRuntime{authorizePlanningWorker: live.AuthorizeImageExecution}
	if approvedArtwork != "" && (restricted != approvedArtwork || artwork == nil) {
		return nil, empty, imageagent.ErrCommandBlocked
	}
	modeContexts := modeBoundImageContexts{ImageSetContextReader: contexts, autonomous: autonomous, ImageSetInventoryReader: inventories, source: contexts, configuration: configuration, artworkConfiguration: artworkConfiguration}
	options := []imageagent.ServiceOption{imageagent.WithOrganizationScope(), imageagent.WithRestrictedOrganization(restricted), imageagent.WithTenantStartGate(gate), imageagent.WithImageSetDependencies(imageagent.ImageSetDependencies{PlatformDefaultEnabled: current.ImageAgent.Generation.PlatformDefaultProductImage, ConfigurationCapacity: capacity, ConfirmedCopy: confirmedCopy, Configuration: configuration, Contexts: modeContexts, Quotes: quotes, ColorReworkInventory: inventories, ColorReworkApprovals: approvals, HardLimits: imageRunCeiling(current.ImageAgent.Generation, 32)})}
	options = append(options, imageagent.WithImageMethodContext(methods))
	if artworkConfiguration != nil {
		options = append(options, imageagent.WithArtworkDependencies(imageagent.ArtworkDependencies{Configuration: artworkConfiguration, Quotes: quotes, HardLimits: imageRunCeiling(current.ImageAgent.Generation, 1)}))
	}
	service, err := imageagent.NewService(apiRepository, workflows, closedImageSetCatalog{}, options...)
	if err != nil {
		return nil, empty, err
	}
	dependencies, err := imageworker.NewManagedImageSetTemporalDependencies(workerConfig, workerDB, resourceDB, imageAuth, modeContexts, publisher, approvals, logger, currentPolicies, channelCredentials, methods)
	if err != nil {
		return nil, empty, err
	}
	dependencies.ImageSetPolicyAdopter = imageSetPolicyAdopter{repository: workerRepository, configuration: configuration, selections: workerSelections, inventories: inventories}
	dependencies.ConfigurationCapacity = capacity
	dependencies.MaxConcurrentActivities = maxActivities
	if artwork != nil {
		dependencies.ArtworkPublisher = artwork
	}
	app := &fullImageApplication{restrictedOrganization: restricted, artworkOrganization: approvedArtwork, autonomous: autonomous, platformDefaultEnabled: current.ImageAgent.Generation.PlatformDefaultProductImage, delivery: delivery, history: history, capacity: capacity, skills: skills, artwork: artwork, service: service, readSources: readSources, contexts: contexts, quotes: quotes, selections: selections, inventories: inventories, approvals: approvals, publicURLs: publicURLs, trial: trial, configuration: configuration, memberConfiguration: configuration, memberSettingsAccess: live.AuthorizeImageMemberSettings, recent: recent, generationFacts: generationFacts, gate: gate, rules: rules, manualAvailable: manual != nil}
	admitContentImage := imageLocalWriteAdmission(configuration, live, "product.image.selected_main.confirm")
	contentImageAccess := func(scope collection.Scope, target asset.SourceSelectionRequest, current func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)) asset.ContentImageReuseAccess {
		return asset.ContentImageReuseAccess{
			Authorize: func(ctx context.Context, source asset.SourceSelection) error {
				if (restricted != "" && source.TenantID != restricted) || source.TenantID != scope.OrganizationID ||
					source.ActorID != scope.ActorID || source.MemberID != scope.MemberID {
					return asset.ErrSourceApprovalForbidden
				}
				return admitContentImage(ctx, source)
			},
			Current: func(ctx context.Context) (asset.ContentImageReuseSource, error) { return current(ctx, target) },
			VerifyObject: func(ctx context.Context, source asset.SourceSelection, image asset.ApprovedAsset) error {
				_, err := generatedMaterials.Read(ctx, source, image, productimage.MaxInlineArtifactBytes)
				return err
			},
		}
	}
	app.previewContentImage = func(ctx context.Context, scope collection.Scope, target asset.SourceSelectionRequest, current func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)) (asset.ContentMainImagePreview, error) {
		return selections.PreviewContentMainImage(ctx, target, contentImageAccess(scope, target, current))
	}
	app.confirmContentImage = func(ctx context.Context, scope collection.Scope, key, digest string, target asset.SourceSelectionRequest, current func(context.Context, asset.SourceSelectionRequest) (asset.ContentImageReuseSource, error)) (asset.ApprovalReceipt, error) {
		return selections.ConfirmContentMainImage(ctx, key, digest, target, contentImageAccess(scope, target, current))
	}
	autonomous.app = app
	if manual != nil && delivery != nil {
		autonomous.readExistingFill = sourceMedia.readImageTaskFill(imageMediaScopeAuthority{current: live})
		materials := delivery.Materials.(imageapp.DeliveryMaterials)
		materials.TaskExisting = autonomous.readTaskExistingImage
		delivery.Materials = materials
	}
	return app, dependencies, nil
}

type imagePreparationProductReader struct {
	products imageapp.EffectiveImageProductReader
}

func (r imagePreparationProductReader) ReadEffectiveTargetProduct(ctx context.Context, selected preparation.AuthorizedSource, version uint64, applyID string) (catalog.PublishedSnapshot, error) {
	scope, _, original, err := selected.Read(ctx)
	if err != nil {
		return catalog.PublishedSnapshot{}, err
	}
	return r.products.ReadEffectiveImageProduct(ctx, imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: scope.OrganizationID, UserID: scope.ActorID, MemberID: scope.MemberID}, original, version, applyID)
}

// Both entry points accept provider usage without a platform budget.
// An explicit platform ceiling also admits metered quotes within that limit.
func imageRunCeiling(price config.ImageAgentGenerationConfig, images int) agentconfig.ImageRunLimits {
	unit := price.UnitVersion
	if price.AbilityMaximumMicropoints > 0 {
		unit = "ai-micropoint-v1"
	}
	maximum := max(price.MaximumMicropoints, price.AbilityMaximumMicropoints)
	return agentconfig.ImageRunLimits{UnitVersion: unit, Images: images, Points: int64(images) * maximum, ElapsedSeconds: 3600}
}

func artworkConfigurationReady(ctx context.Context, configurationDB, productDB *gorm.DB, collectionsEnabled bool) bool {
	return collectionsEnabled && collectionstore.VerifySchema(ctx, productDB) == nil && configstore.VerifyArtworkConfigurationSchema(ctx, configurationDB) == nil
}

// Generic Acquisition consumes the existing Product/Review and live IAM ports
// directly; official Store and Supply execution are separate optional consumers.
func buildFullImageProducts(db *gorm.DB, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, cfg *config.Config) (imageapp.EffectiveImageProductReader, listingapp.OrganizationExecutionAuthorizer, error) {
	var products imageapp.EffectiveImageProductReader
	var authorization listingapp.OrganizationExecutionAuthorizer
	resolver, ok := deps.organizationResolver.(*workbenchcontext.Resolver)
	if !ok || resolver == nil || permissions == nil || cfg == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "" {
		return products, authorization, imageagent.ErrCommandBlocked
	}
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, 2<<20)
	if err != nil {
		return products, authorization, err
	}
	applied, err := newProductAppliedPublicationReader(db)
	if err != nil {
		return products, authorization, err
	}
	products = imageapp.EffectiveImageProductReader{Snapshots: snapshots, Applied: applied}
	authorization = listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(cfg.ListingKit.Zitadel.AuthorizationAPIURL, &http.Client{Timeout: 5 * time.Second}), ServiceToken: func(context.Context) (string, error) { return cfg.ListingKit.Zitadel.TenantDirectoryToken, nil }, ProjectID: cfg.ListingKit.Zitadel.ProjectID, Permissions: permissions, OrganizationStatus: resolver.BusinessStatusChecker()}
	return products, authorization, nil
}

func newFullImageWorkerAuthorizer(live listingapp.OrganizationExecutionAuthorizer, restricted string) imageagent.ExecutionAuthorizer {
	// Activities validate the persisted Run subject before live authorization,
	// then restore its context. They never inherit a browser request identity.
	return imageworker.OrganizationExecutionAuthorizer{RestrictedOrganization: restricted,
		Client: live.Client, ServiceToken: live.ServiceToken, ProjectID: live.ProjectID,
		Authorizer: live.Permissions, OrganizationStatus: live.OrganizationStatus,
	}
}

type closedImageSetCatalog struct{}

func (closedImageSetCatalog) Resolve(context.Context, imageagent.AssetCatalogScope) (imageagent.AssetCatalog, error) {
	return imageagent.AssetCatalog{}, imageagent.ErrCommandBlocked
}
