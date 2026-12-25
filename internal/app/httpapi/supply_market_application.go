package httpapi

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	podhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	marketapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/supplymarket"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	marketstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/supplymarket"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	markethttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"gorm.io/gorm"
	"net/http"
	"strings"
	"time"
)

type SupplyMarketDependencies struct {
	Storage           supplymarket.PrivateFileStorage
	Merchants         supplymarket.VerifiedMerchantReader
	CatalogProtection podapp.CatalogCredentialProtection
	CatalogTransport  http.RoundTripper
}
type PODDependencies struct {
	GeneratedArtworkBytes func(context.Context, collection.Scope, pod.ArtworkReference, asset.ApprovedAsset, int64) ([]byte, bool, error)
	ArtworkOriginGuard    podapp.ArtworkOriginAuthorizer
	SourceApprovalGuard   asset.SourceApprovalCommitGuard
	AssetDB               *gorm.DB
	Credentials           sds.CredentialSource
	HTTP                  *http.Client
	OSSHosts              []string
	Starter               podapp.Starter
	NewWorker             podapp.WorkerFactory
	Worker                *podapp.Worker
}

func WithSupplyMarket(d SupplyMarketDependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.supplyMarkets++; o.supplyMarket = &d }
}
func WithPOD(d PODDependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.pods++; o.pod = &d }
}

type supplyMarketModule struct {
	routes []httproute.Descriptor
	worker podapp.Worker
}

func (s supplyMarketModule) Name() string                  { return "supply-market" }
func (s supplyMarketModule) Enabled(c *config.Config) bool { return c != nil && c.Workbench.Enabled }
func (s supplyMarketModule) Register(r *modulecontract.Registry) error {
	r.AddRoutes(s.routes...)
	return nil
}

// Collection, Supply Market and POD are supplied by this composition; all
// other caller positions keep their declaration in collectionAcquisitionOptions.
func supplyMarketCollectionFeatures(listing []bool, pod bool) ([]bool, error) {
	if len(listing) > collectionAcquisitionCapabilityCount-3 {
		return nil, supplymarket.ErrUnavailable
	}
	features := []bool{len(listing) > 0 && listing[0], true, pod}
	if len(listing) > 1 {
		features = append(features, listing[1:]...)
	}
	return features, nil
}

func buildSupplyMarketModule(ctx context.Context, db *gorm.DB, d SupplyMarketDependencies, p *PODDependencies, deps routeAuthDependencies, a *authz.ListingKitAuthorizer, cfg *config.Config, listing ...bool) (supplyMarketModule, error) {
	var empty supplyMarketModule
	resolver, ok := deps.organizationResolver.(*workbenchcontext.Resolver)
	if !ok || resolver == nil || db == nil || d.Storage == nil || a == nil || cfg == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "" {
		return empty, supplymarket.ErrUnavailable
	}
	features, e := supplyMarketCollectionFeatures(listing, p != nil)
	if e != nil {
		return empty, e
	}
	collections, e := buildProductCollectionService(ctx, db, deps, a, features...)
	if e != nil {
		return empty, e
	}
	auth, e := supplymarket.NewContextAuthorizer(&productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now}, a)
	if e != nil {
		return empty, e
	}
	original := listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(cfg.ListingKit.Zitadel.AuthorizationAPIURL, &http.Client{Timeout: 5 * time.Second}), ServiceToken: func(context.Context) (string, error) { return cfg.ListingKit.Zitadel.TenantDirectoryToken, nil }, ProjectID: cfg.ListingKit.Zitadel.ProjectID, Permissions: a, OrganizationStatus: resolver.BusinessStatusChecker()}
	app, e := marketapp.NewApplication(ctx, marketapp.Dependencies{ProductDB: db, Authorization: auth, OriginalAuthorization: original, Collections: collections, PrivateStorage: d.Storage, Merchants: d.Merchants, Receiver: func(tx *gorm.DB) (marketstore.Receiver, error) { return productsourcing.NewMarketReceiver(tx, auth) }})
	if e != nil {
		return empty, e
	}
	binder := productReviewCapabilityBinder{now: time.Now}
	result := supplyMarketModule{routes: markethttp.Routes(app.Market, app.Files, binder.Bind)}
	if (d.CatalogProtection == nil) != (d.CatalogTransport == nil) {
		return empty, supplymarket.ErrUnavailable
	}
	if d.CatalogProtection != nil {
		repo, e := podstore.NewSupplierBindingRepository(ctx, db)
		if e != nil {
			return empty, e
		}
		catalog, e := podapp.NewSupplierBindings(auth, repo, d.CatalogProtection, d.CatalogTransport, time.Now)
		if e != nil {
			return empty, e
		}
		result.routes = append(result.routes, podhttp.SupplierCatalogRoutes(catalog, binder.Bind)...)
	}
	if p != nil {
		if e = assetstore.VerifySourceRuntimePermissions(ctx, p.AssetDB); e != nil {
			return empty, e
		}
		pod, e := podapp.NewApplication(ctx, podapp.Dependencies{GeneratedArtworkBytes: p.GeneratedArtworkBytes, ArtworkOriginGuard: p.ArtworkOriginGuard, SourceApprovalGuard: p.SourceApprovalGuard, ProductDB: db, AssetDB: p.AssetDB, Authorization: auth, OriginalAuthorization: original, DesignAuthorization: original, Collections: collections, Credentials: p.Credentials, HTTP: p.HTTP, OSSHosts: p.OSSHosts, Starter: p.Starter, ReceiveProduct: productsourcing.ReceivePOD})
		if e != nil {
			return empty, e
		}
		result.worker, e = p.NewWorker(pod.Processor)
		if e != nil || result.worker == nil {
			return empty, supplymarket.ErrUnavailable
		}
		result.routes = append(result.routes, podhttp.Routes(pod.Service, binder.Bind)...)
	}
	return result, nil
}

func marketPODRoute(path string) bool {
	return path == markethttp.BasePath || strings.HasPrefix(path, markethttp.BasePath+"/") || path == markethttp.AdminPath || strings.HasPrefix(path, markethttp.AdminPath+"/") || path == podhttp.BasePath || strings.HasPrefix(path, podhttp.BasePath+"/")
}
func supplierCatalogRoute(path string) bool {
	for _, r := range podhttp.SupplierCatalogRoutes(nil, nil) {
		if r.Path == path {
			return true
		}
	}
	return false
}
func validateMarketPODDescriptor(r httproute.Descriptor) error {
	expected := append(markethttp.Routes(nil, nil, nil), podhttp.Routes(nil, nil)...)
	expected = append(expected, podhttp.SupplierCatalogRoutes(nil, nil)...)
	for _, e := range expected {
		if r.Method == e.Method && r.Path == e.Path {
			if r.Module != e.Module || r.Permission != e.Permission || r.AuthPolicy != e.AuthPolicy || r.OrganizationAccessPolicy != e.OrganizationAccessPolicy || r.OrganizationTargetResolver != nil || r.RequestTimeout != e.RequestTimeout || r.RejectUnreadRequestBody != e.RejectUnreadRequestBody || r.Handler == nil {
				return errors.New("market/POD route loses admitted authorization boundary")
			}
			return nil
		}
	}
	return errors.New("market/POD route not admitted")
}

// Generated artwork enters Source only through the admitted Supply Market/POD composition.
func buildArtworkOriginGuard(productDB, imageDB, configurationDB *gorm.DB) (*productsourcing.ArtworkOriginGuard, error) {
	snapshots, err := catalogstore.NewBoundedSnapshotReader(productDB, 2<<20)
	if err != nil {
		return nil, err
	}
	configuration, err := configstore.New(configurationDB)
	if err != nil {
		return nil, err
	}
	images := imagestore.NewOrganizationRepository(imageDB)
	facts, ok := images.(imageagent.GenerationFactRepository)
	if !ok {
		return nil, imageagent.ErrCommandBlocked
	}
	return &productsourcing.ArtworkOriginGuard{Snapshots: snapshots, Images: images, Facts: facts, Configuration: configuration}, nil
}

func buildPODArtworkPublisher(ctx context.Context, productDB *gorm.DB, images imageagent.Repository, urls imageagent.DurableAssetPublicURLResolver, configuration agentconfig.ArtworkConfigurationRepository, authorization collection.Authorizer, trial *imageagent.IsolatedTrialGeneratedURLPolicy) (imageagent.ArtworkPublisher, error) {
	repository, err := collectionstore.NewRepository(ctx, productDB, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, authorization)
	})
	if err != nil {
		return nil, err
	}
	facts, ok := images.(imageagent.GenerationFactRepository)
	if !ok {
		return nil, imageagent.ErrCommandBlocked
	}
	artifacts, ok := images.(imageagent.SlotExternalEffectV3Repository)
	if !ok {
		return nil, imageagent.ErrCommandBlocked
	}
	return &productsourcing.ArtworkReceiver{Images: images, Facts: facts, Artifacts: artifacts, URLs: urls, TrialURLs: trial, Configuration: configuration, Collections: repository, Authorize: authorization}, nil
}
