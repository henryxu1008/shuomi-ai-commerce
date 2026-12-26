//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/credentialprotection"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

type nativeMarketStorage struct{}

func (nativeMarketStorage) PutImmutable(context.Context, supplymarket.PrivateFile, []byte) error {
	return nil
}
func (nativeMarketStorage) Inspect(context.Context, supplymarket.PrivateFile) (supplymarket.PrivateObject, error) {
	return supplymarket.PrivateObject{}, nil
}
func (nativeMarketStorage) ReadBounded(context.Context, supplymarket.PrivateFile) ([]byte, error) {
	return nil, nil
}

type nativePODCredentials struct{}

func (nativePODCredentials) Current(context.Context) (sds.Credentials, error) {
	return sds.Credentials{}, nil
}

type nativePODStarter struct{}

func (nativePODStarter) Ensure(context.Context, podapp.Execution) error { return nil }

type nativePODWorker struct{}

func (nativePODWorker) Start() error { return nil }
func (nativePODWorker) Stop()        {}

func TestSupplyMarketNativeCompositionPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	container, e := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("native_product"), tcpostgres.WithUsername("native_owner"), tcpostgres.WithPassword("isolated-owner"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	dsn, e := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, e)
	u, e := url.Parse(dsn)
	require.NoError(t, e)
	open := func(v *url.URL) *gorm.DB {
		db, e := gorm.Open(postgres.Open(v.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(4)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	owner := open(u)
	require.NoError(t, owner.Exec("CREATE ROLE source_acquisition_runtime LOGIN PASSWORD 'isolated-runtime'").Error)
	require.NoError(t, owner.Exec("CREATE ROLE supply_asset_runtime LOGIN PASSWORD 'isolated-runtime'").Error)
	port, e := strconv.Atoi(u.Port())
	require.NoError(t, e)
	raw, e := json.Marshal(map[string]any{"schemaVersion": 1, "collections": true, "supplyMarket": true, "pod": true, "database": map[string]any{"host": "127.0.0.1", "port": port, "user": "native_owner", "password": "isolated-owner", "database": "native_product"}})
	require.NoError(t, e)
	path := filepath.Join(t.TempDir(), "fresh-product.json")
	require.NoError(t, os.WriteFile(path, raw, 0600))
	require.NoError(t, productsourcing.InitializeAcquisitionDatabase(ctx, path, "native_product"))
	require.Error(t, productsourcing.InitializeAcquisitionDatabase(ctx, path, "native_product"), "existing data/schema is never repaired by startup or initializer")
	runtimeURL := *u
	runtimeURL.User = url.UserPassword(acquisitionstore.RuntimeRole, "isolated-runtime")
	product := open(&runtimeURL)
	cap := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyMarket: true, POD: true}
	require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, product, cap))
	require.Error(t, acquisitionstore.VerifyRuntimePermissions(ctx, product, acquisitionstore.RuntimeCapabilities{Collections: true}))
	require.NoError(t, product.Exec("SELECT operation_id FROM product_pod_fences FOR UPDATE").Error, "the fence needs its row-lock privilege")
	require.NoError(t, owner.Exec("CREATE DATABASE native_assets OWNER native_owner").Error)
	assetURL := *u
	assetURL.Path = "/native_assets"
	assetOwner := open(&assetURL)
	require.NoError(t, assetstore.InstallSourceApprovalSchema(assetOwner))
	require.NoError(t, assetstore.GrantSourceRuntimePermissions(ctx, assetOwner))
	assetURL.User = url.UserPassword(assetstore.SourceRuntimeRole, "isolated-runtime")
	assets := open(&assetURL)
	cfg := &coreconfig.Config{}
	cfg.ListingKit.Zitadel.TenantDirectoryToken = "fixture"
	cfg.ListingKit.Zitadel.ProjectID = "fixture"
	cfg.ListingKit.Zitadel.AuthorizationAPIURL = "http://127.0.0.1:1"
	var worker podapp.Worker
	pod := &PODDependencies{AssetDB: assets, Credentials: nativePODCredentials{}, HTTP: &http.Client{Timeout: time.Second}, OSSHosts: []string{"fixture.oss-cn-hangzhou.aliyuncs.com"}, Starter: nativePODStarter{}, Worker: &worker, NewWorker: func(p *podapp.Processor) (podapp.Worker, error) {
		require.NotNil(t, p.Repository)
		require.NotNil(t, p.Kernel)
		return nativePODWorker{}, nil
	}}
	productCapabilities := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyMarket: true, POD: true}
	module, e := buildSupplyMarketModule(ctx, product, SupplyMarketDependencies{Storage: nativeMarketStorage{}}, pod, routeAuthDependencies{organizationResolver: &workbenchcontext.Resolver{}}, authz.DefaultListingKitAuthorizer(), cfg, productCapabilities)
	require.NoError(t, e)
	require.Len(t, module.routes, 35)
	require.NotNil(t, module.worker)
	for _, r := range module.routes {
		require.NoError(t, validateMarketPODDescriptor(r))
	}
	var maintenance map[string]any
	require.NoError(t, json.Unmarshal(raw, &maintenance))
	maintenance["adoptedSheinLocalDrafts"] = true
	adopted, err := json.Marshal(maintenance)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, adopted, 0600))
	require.NoError(t, productsourcing.EnableListing(ctx, path, "native_product", true))
	productCapabilities.AdoptedSheinDrafts = true
	module, e = buildSupplyMarketModule(ctx, product, SupplyMarketDependencies{Storage: nativeMarketStorage{}}, pod, routeAuthDependencies{organizationResolver: &workbenchcontext.Resolver{}}, authz.DefaultListingKitAuthorizer(), cfg, productCapabilities)
	require.NoError(t, e)
	require.Len(t, module.routes, 35)
	require.NotNil(t, module.worker)
	t.Run("Walmart capability passes through restricted Product assembly", func(t *testing.T) {
		const walmartDatabase = "native_walmart_product"
		require.NoError(t, owner.Exec("CREATE DATABASE "+walmartDatabase+" OWNER native_owner").Error)
		walmartOwnerURL := *u
		walmartOwnerURL.Path = "/" + walmartDatabase
		manifest, err := json.Marshal(map[string]any{
			"schemaVersion": 1, "collections": true, "supplyChain": true, "supplyMarket": true, "walmartReuseDrafts": true,
			"database": map[string]any{"host": "127.0.0.1", "port": port, "user": "native_owner", "password": "isolated-owner", "database": walmartDatabase},
		})
		require.NoError(t, err)
		v := filepath.Join(t.TempDir(), "walmart-owner.json")
		require.NoError(t, os.WriteFile(v, manifest, 0600))
		require.NoError(t, productsourcing.InitializeAcquisitionDatabase(ctx, v, walmartDatabase))
		walmartRuntimeURL := walmartOwnerURL
		walmartRuntimeURL.User = url.UserPassword(acquisitionstore.RuntimeRole, "isolated-runtime")
		walmartProduct := open(&walmartRuntimeURL)
		deps := routeAuthDependencies{organizationResolver: &workbenchcontext.Resolver{}}
		auth := authz.DefaultListingKitAuthorizer()
		market := SupplyMarketDependencies{Storage: nativeMarketStorage{}}
		capability := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true, SupplyMarket: true, WalmartReuseDrafts: true}

		collections, err := buildProductCollectionModuleWithSourceMedia(ctx, walmartProduct, deps, auth, nil, nil, nil, capability)
		require.NoError(t, err)
		require.NotNil(t, collections)
		_, err = buildNativeDraftReadCore(ctx, walmartProduct, deps, auth, nil, capability)
		require.NoError(t, err, "normal Listing startup uses the same Collection admission")
		built, err := buildSupplyMarketModule(ctx, walmartProduct, market, nil, deps, auth, cfg, capability)
		require.NoError(t, err)
		require.NotEmpty(t, built.routes)

		diff := capability
		diff.WalmartReuseDrafts = false
		_, err = buildSupplyMarketModule(ctx, walmartProduct, market, nil, deps, auth, cfg, diff)
		require.Error(t, err, "undeclared Walmart grants must be rejected")
		diff = capability
		diff.OfflineRecords = true
		_, err = buildProductCollectionModuleWithSourceMedia(ctx, walmartProduct, deps, auth, nil, nil, nil, diff)
		require.Error(t, err, "missing Offline grants must be rejected")
		diff = capability
		diff.POD = true
		_, err = buildSupplyMarketModule(ctx, walmartProduct, market, nil, deps, auth, cfg, diff)
		require.ErrorIs(t, err, supplymarket.ErrUnavailable, "POD requires its own dependencies")
	})

	t.Run("catalog capability can be prepared on existing Product/Market without SDS or workflow", func(t *testing.T) {
		const catalogDB = "native_catalog_product"
		require.NoError(t, owner.Exec("CREATE DATABASE "+catalogDB+" OWNER native_owner").Error)
		init := map[string]any{"schemaVersion": 1, "collections": true, "supplyMarket": true, "database": map[string]any{"host": "127.0.0.1", "port": port, "user": "native_owner", "password": "isolated-owner", "database": catalogDB}}
		body, err := json.Marshal(init)
		require.NoError(t, err)
		manifest := filepath.Join(t.TempDir(), "catalog-product.json")
		require.NoError(t, os.WriteFile(manifest, body, 0600))
		require.NoError(t, productsourcing.InitializeAcquisitionDatabase(ctx, manifest, catalogDB))
		init["podCatalog"] = true
		body, err = json.Marshal(init)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(manifest, body, 0600))
		require.NoError(t, productsourcing.EnablePODCatalog(ctx, manifest, catalogDB))
		require.NoError(t, productsourcing.EnablePODCatalog(ctx, manifest, catalogDB))
		rt := *u
		rt.Path = "/" + catalogDB
		rt.User = url.UserPassword(acquisitionstore.RuntimeRole, "isolated-runtime")
		catalogProduct := open(&rt)
		cap := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyMarket: true, PODCatalog: true}
		require.NoError(t, acquisitionstore.VerifyRuntimePermissions(ctx, catalogProduct, cap))
		cap.PODCatalog = false
		require.Error(t, acquisitionstore.VerifyRuntimePermissions(ctx, catalogProduct, cap))
		protection, err := credentialprotection.NewAESGCM("fixture-catalog-key", make([]byte, 32))
		require.NoError(t, err)
		deps := routeAuthDependencies{organizationResolver: &workbenchcontext.Resolver{}}
		var transport catalogNoDispatchTransport
		cap = currentApplicationOptions{productCollections: 1, supplyMarkets: 1, supplyMarket: &SupplyMarketDependencies{CatalogProtection: protection}}.acquisitionCapabilities()
		module, err := buildSupplyMarketModule(ctx, catalogProduct, SupplyMarketDependencies{Storage: nativeMarketStorage{}, CatalogProtection: protection, CatalogTransport: &transport}, nil, deps, authz.DefaultListingKitAuthorizer(), cfg, cap)
		require.NoError(t, err)
		require.Nil(t, module.worker)
		require.Zero(t, transport.calls)
		for _, r := range module.routes {
			require.NoError(t, validateMarketPODDescriptor(r))
		}
		require.Equal(t, 6, countCatalogRoutes(module.routes))
		require.Error(t, catalogProduct.Exec("DELETE FROM product_pod_supplier_connections").Error)
	})
	cap.AdoptedSheinDrafts = true
	require.NoError(t, owner.Exec("GRANT DELETE ON supply_market_records TO source_acquisition_runtime").Error)
	require.Error(t, acquisitionstore.VerifyRuntimePermissions(ctx, product, cap), "extra destructive permission refuses startup")
}

type catalogNoDispatchTransport struct{ calls int }

func (t *catalogNoDispatchTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t.calls++
	panic("startup must not contact a supplier")
}
func countCatalogRoutes(routes []httproute.Descriptor) int {
	n := 0
	for _, r := range routes {
		if supplierCatalogRoute(r.Path) {
			n++
		}
	}
	return n
}
