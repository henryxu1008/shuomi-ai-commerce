package currentapplication

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	capacitystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupplyManifestRejectsIncompleteOwnerAssembly(t *testing.T) {
	for _, feature := range []string{
		`{}`, `{ "assetDatabase": {"host":"127.0.0.1","port":5432,"user":"supply_asset_runtime","password":"fixture","database":"assets","maxConnections":2}, "temporalAddress":"127.0.0.1:7233", "temporalNamespace":"default" }`,
	} {
		cfg := acquisitionRuntimeConfig()
		encoded, err := json.Marshal(cfg)
		require.NoError(t, err)
		var manifest map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(encoded, &manifest))
		manifest["supplyChain"] = json.RawMessage(feature)
		encoded, err = json.Marshal(manifest)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(encoded, cfg))
		require.Error(t, cfg.validate(), "supply cannot serve without collections, Store applications and live membership credentials")
	}
}

func TestWalmartReuseDraftManifestDoesNotEnableWithAnUnrelatedStore(t *testing.T) {
	c := supplyRuntimeConfig(t)
	require.NoError(t, c.validate(), "standard serving remains unchanged when the draft feature is absent")
	c.WalmartReuseDrafts = true
	require.ErrorContains(t, c.validate(), "Walmart reuse drafts require normal Supply Chain")
}

func TestSupplyManifestAdmitsShopifyWithoutUnrelatedStoreApps(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.StoreCenter.OfficialApplications = nil
	require.ErrorContains(t, c.validateListing(), "official Store applications")
	root := t.TempDir()
	c.StoreCenter.Shopify = &ShopifyConfig{
		ApplicationGID: "gid://shopify/App/123", ClientID: "fixture-app",
		InstallURL: "https://apps.shopify.com/fixture-app", CallbackURL: "https://localhost/api/shopify/callback",
		ClientSecret: filepath.Join(root, "client"), PairingKey: filepath.Join(root, "pairing"),
		SigningKey: filepath.Join(root, "signing"), PairingKeyID: "pairing-1", SigningKeyID: "signing-1",
	}
	require.NoError(t, c.validateListing())
	require.NoError(t, c.validateStoreCenter())
}

func TestShopifyPreviewManifestHasNoExecutionConfiguration(t *testing.T) {
	c := supplyRuntimeConfig(t)
	root := t.TempDir()
	c.StoreCenter.OfficialApplications = nil
	c.StoreCenter.Shopify = &ShopifyConfig{
		ApplicationGID: "gid://shopify/App/123", ClientID: "fixture-app",
		InstallURL: "https://apps.shopify.com/fixture-app", CallbackURL: "https://localhost/api/shopify/callback",
		ClientSecret: filepath.Join(root, "client"), PairingKey: filepath.Join(root, "pairing"),
		SigningKey: filepath.Join(root, "signing"), PairingKeyID: "pairing-1", SigningKeyID: "signing-1",
	}
	c.SupplyChain.TemporalAddress = ""
	c.SupplyChain.TemporalNamespace = ""
	data, err := json.Marshal(c)
	require.NoError(t, err)
	var manifest map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &manifest))
	var supply map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(manifest["supplyChain"], &supply))
	supply["shopifyPreviewArtifacts"] = json.RawMessage(`{"enabled":true,"provider":"s3","publicBase":"https://localhost:19444/image-agent-assets/preview","isolatedTrialGeneratedURLs":true,"s3":{"region":"us-east-1","endpoint":"http://127.0.0.1:9104","bucket":"preview","accessKeyID":"fixture","secretAccessKey":"fixture","usePathStyle":true,"artifactMode":"aws"}}`)
	manifest["supplyChain"], err = json.Marshal(supply)
	require.NoError(t, err)
	data, err = json.Marshal(manifest)
	require.NoError(t, err)
	preview, err := DecodeConfigDocument(data)
	require.NoError(t, err)
	require.NoError(t, preview.validate())
	for _, mutate := range []func(*Config){
		func(c *Config) { c.SupplyChain.TemporalAddress = "127.0.0.1:7233" },
		func(c *Config) { c.ImageAgent = &ImageAgentConfig{} },
		func(c *Config) { c.StoreCenter.Shopify.StartedInstallation = true },
		func(c *Config) { c.Listen.Host = "0.0.0.0" },
	} {
		preview, err := DecodeConfigDocument(data)
		require.NoError(t, err)
		mutate(preview)
		require.Error(t, preview.validateListing())
	}
}

func TestShopifyPairingTrialManifestExcludesNonPairingCapabilities(t *testing.T) {
	root := t.TempDir()
	base := supplyRuntimeConfig(t)
	store := StoreCenterConfig{Enabled: true, Database: base.StoreCenter.Database, Shopify: &ShopifyConfig{
		ApplicationGID: "gid://shopify/App/123", ClientID: "fixture-app",
		InstallURL: "https://admin.shopify.com/store/test/apps/fixture-app", CallbackURL: "https://127.0.0.1:19444/api/shopify/callback",
		ClientSecret: filepath.Join(root, "secret"), PairingKey: filepath.Join(root, "pairing"), SigningKey: filepath.Join(root, "signing"),
		PairingKeyID: "pairing-1", SigningKeyID: "signing-1",
	}}
	cfg := Config{
		ShopifyPairingTrial: true, SchemaVersion: base.SchemaVersion, Listen: base.Listen, Identity: base.Identity,
		SourceAccountDatabase: base.SourceAccountDatabase, CommercialOwnerDatabase: base.CommercialOwnerDatabase, StoreCenter: &store,
	}
	require.NoError(t, cfg.validateShopifyPairingTrial())
	denied := cfg
	denied.SupplyChain = base.SupplyChain
	require.Error(t, denied.validateShopifyPairingTrial())
	store.Shopify.LifecycleNotifications = true
	require.Error(t, cfg.validateShopifyPairingTrial())
	store.Shopify.LifecycleNotifications = false
	store.Shopify.CallbackURL = "https://localhost:19444/api/shopify/callback"
	require.Error(t, cfg.validateShopifyPairingTrial())
}

func shopifyMediaTrialManifestFixture(t *testing.T) Config {
	t.Helper()
	root := t.TempDir()
	base := supplyRuntimeConfig(t)
	store := StoreCenterConfig{Enabled: true, Database: DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "store_center_runtime", Password: "fixture", Database: "store_center_shopify_media_1639", MaxConnections: 2}, Shopify: &ShopifyConfig{
		ApplicationGID: "gid://shopify/App/451916529665", ClientID: "fixture-app",
		InstallURL: "https://admin.shopify.com/store/test/apps/fixture-app", CallbackURL: "https://127.0.0.1:36528/api/shopify/callback",
		ClientSecret: filepath.Join(root, "secret"), PairingKey: filepath.Join(root, "pairing"), SigningKey: filepath.Join(root, "signing"),
		PairingKeyID: "pairing-1", SigningKeyID: "signing-1", LifecycleNotifications: true,
	}}
	productInit := DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "acquisition_owner", Password: "fixture", Database: "product_shopify_media_1639", MaxConnections: 2}
	trial := &ShopifyMediaTrialConfig{
		ProductInitializer:    productInit,
		ProductServing:        DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "source_acquisition_runtime", Password: "fixture", Database: "product_shopify_media_1639", MaxConnections: 4},
		ProductMediaServing:   DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "shopify_media_runtime", Password: "fixture", Database: "product_shopify_media_1639", MaxConnections: 4},
		AssetDatabase:         DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "supply_asset_runtime", Password: "fixture", Database: "product_assets_shopify_media_1639", MaxConnections: 4},
		RolePolicyDatabase:    DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "organization_membership_runtime", Password: "fixture", Database: "membership_image_trial_1630", MaxConnections: 2},
		OwnedSourcePublicBase: "https://localhost:36520/source-media-assets/source-media-trial",
		OrganizationID:        "org-test", ActorID: "actor-test", MemberID: "member-test", SourceID: "source-test", ProductKey: "own-test", SourceVersion: 1,
		ApprovedDigest: strings.Repeat("a", 64), StoreID: "e3bd1986-21bf-4188-b293-43c7fa1d52df", ShopKey: "e2f2482d-4630-4da3-919a-f972be37ca7d", Generation: 1,
		ApplicationGID: store.Shopify.ApplicationGID, ShopGID: "gid://shopify/Shop/85113995426", InstallationGID: "gid://shopify/AppInstallation/783089041570",
		Domain: "shuomi-upload-test-1613.myshopify.com", DraftProductGID: "gid://shopify/Product/10427342880930",
		GalleryDigest: strings.Repeat("b", 64), AppendDigest: strings.Repeat("c", 64),
		ServiceStartsAt: time.Now().UTC(), ServiceExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	cfg := Config{SchemaVersion: base.SchemaVersion, Listen: ListenConfig{Host: "127.0.0.1", Port: 36529}, Identity: base.Identity,
		ListingKitAuthorization: base.ListingKitAuthorization, ProductCollections: true, ProductAcquisitionDatabase: &trial.ProductServing,
		SourceAccountDatabase: base.SourceAccountDatabase, CommercialOwnerDatabase: base.CommercialOwnerDatabase,
		StoreCenter: &store, ShopifyMediaTrial: trial}
	return cfg
}

func TestShopifyMediaTrialManifestPinsFixtureAndRejectsUnsafeComposition(t *testing.T) {
	cfg := shopifyMediaTrialManifestFixture(t)
	trial := cfg.ShopifyMediaTrial
	require.NoError(t, cfg.validateShopifyMediaTrial())

	for name, mutate := range map[string]func(*Config){
		"normal modules excluded":   func(c *Config) { c.SupplyChain = &SupplyChainConfig{} },
		"pairing mode excluded":     func(c *Config) { c.ShopifyPairingTrial = true },
		"media pool role is fixed":  func(c *Config) { c.ShopifyMediaTrial.ProductMediaServing.User = "source_acquisition_runtime" },
		"policy authority is fixed": func(c *Config) { c.ShopifyMediaTrial.RolePolicyDatabase.Database = "membership" },
		"policy pool role is fixed": func(c *Config) { c.ShopifyMediaTrial.RolePolicyDatabase.User = "membership_owner" },
		"source copy rejected":      func(c *Config) { c.ShopifyMediaTrial.SourceID = "" },
		"different development draft": func(c *Config) {
			c.ShopifyMediaTrial.DraftProductGID = "gid://shopify/Product/10419475480738"
		},
		"retained Store database": func(c *Config) {
			c.StoreCenter.Database.Database = "store_center"
		},
		"different installation generation": func(c *Config) {
			c.ShopifyMediaTrial.Generation++
		},
		"original coat rejected": func(c *Config) { c.ShopifyMediaTrial.DraftProductGID = "gid://shopify/Product/10419372589218" },
		"database collision":     func(c *Config) { c.ShopifyMediaTrial.AssetDatabase.Database = c.StoreCenter.Database.Database },
		"expired fixture":        func(c *Config) { c.ShopifyMediaTrial.ServiceExpiresAt = c.ShopifyMediaTrial.ServiceStartsAt },
		"long fixture": func(c *Config) {
			c.ShopifyMediaTrial.ServiceExpiresAt = c.ShopifyMediaTrial.ServiceStartsAt.Add(25 * time.Hour)
		},
		"bad digest": func(c *Config) { c.ShopifyMediaTrial.GalleryDigest = "not-a-digest" },
		"unscoped source image storage": func(c *Config) {
			c.ShopifyMediaTrial.OwnedSourcePublicBase = "https://assets.example.test/source-media-assets/source-products"
		},
	} {
		t.Run(name, func(t *testing.T) {
			copy := cfg
			trialCopy := *trial
			copy.ShopifyMediaTrial = &trialCopy
			storeCopy := *cfg.StoreCenter
			shopifyCopy := *cfg.StoreCenter.Shopify
			storeCopy.Shopify = &shopifyCopy
			copy.StoreCenter = &storeCopy
			mutate(&copy)
			require.Error(t, copy.validateShopifyMediaTrial())
		})
	}
}

func TestShopifyMediaTrialManifestUsesExactPublishedSourceBase(t *testing.T) {
	fixture := shopifyMediaTrialManifestFixture(t)
	data, err := json.Marshal(fixture)
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(data, &document))
	trial := document["shopifyMediaTrial"].(map[string]any)
	delete(trial, "imageArtifacts")
	trial["ownedSourcePublicBase"] = "https://localhost:36520/source-media-assets/source-media-trial"
	accept := func() error {
		raw, err := json.Marshal(document)
		require.NoError(t, err)
		cfg, err := DecodeConfigDocument(raw)
		if err != nil {
			return err
		}
		return cfg.validateShopifyMediaTrial()
	}
	require.NoError(t, accept())
	trial["imageArtifacts"] = map[string]any{}
	require.Error(t, accept())
	delete(trial, "imageArtifacts")
	trial["ownedSourceImages"] = map[string]any{}
	require.Error(t, accept())
	delete(trial, "ownedSourceImages")
	trial["ownedSourcePublicBase"] = "https://localhost:36521/source-media-assets/source-media-trial"
	require.Error(t, accept())
}

func TestShopifyMediaTrialRequiresExistingRolePolicyOwner(t *testing.T) {
	cfg := shopifyMediaTrialManifestFixture(t)
	cfg.ShopifyMediaTrial.RolePolicyDatabase = DatabaseConfig{}
	require.Error(t, cfg.validateShopifyMediaTrial())
}

func TestShopifyMediaTrialPreservesConfiguredStorageCapacity(t *testing.T) {
	cfg := shopifyMediaTrialManifestFixture(t)
	money := &DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "money_owner_runtime", Password: "fixture", Database: "money", MaxConnections: 2}
	cfg.MoneyOwnerDatabase = money
	require.Error(t, cfg.validateShopifyMediaTrial(), "money is not admitted without storage capacity")
	cfg.StorageCapacity = true
	require.NoError(t, cfg.validate())
	money.Host = "shared.example.test"
	require.Error(t, cfg.validateShopifyMediaTrial(), "the new money pool is loopback only")
	money.Host = "127.0.0.1"
	cfg.SourceMedia = &coreconfig.ImageAgentArtifactStoreConfig{Enabled: true}
	require.Error(t, cfg.validateShopifyMediaTrial(), "the media sender must not mount a source upload provider")
}

func writeShopifyMediaTrialTestKeys(t *testing.T, shopify *ShopifyConfig) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	for file, data := range map[string][]byte{
		shopify.ClientSecret: []byte("synthetic-shopify-client-secret"),
		shopify.PairingKey:   []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))),
		shopify.SigningKey:   pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}),
	} {
		require.NoError(t, os.WriteFile(file, data, 0600))
		privatizeSyntheticTestFile(t, file)
	}
}

func TestShopifyMediaTrialVerifiesCapacityBeforeOpeningProduct(t *testing.T) {
	cfg := shopifyMediaTrialManifestFixture(t)
	writeShopifyMediaTrialTestKeys(t, cfg.StoreCenter.Shopify)
	owner := emptyStorageCommercialOwner(t)
	repository, err := capacitystore.New(owner)
	require.NoError(t, err)
	require.NoError(t, repository.EnsureNamespace(context.Background(), storagecapacity.Digest("retained-source-media"), "product-source/", func(context.Context) error { return nil }))
	productOpen := errors.New("product open reached")
	for _, enabled := range []bool{false, true} {
		t.Run(map[bool]string{false: "reject incompatible capacity state", true: "verify retained capacity state"}[enabled], func(t *testing.T) {
			trial := cfg
			trial.StorageCapacity = enabled
			if enabled {
				trial.MoneyOwnerDatabase = &DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "money_owner_runtime", Password: "fixture", Database: "money", MaxConnections: 2}
			}
			result := Run(context.Background(), &trial, logrus.New(), Dependencies{
				IdentityPreflight:      func(context.Context, IdentityConfig) error { return nil },
				OpenSourceAccount:      func(context.Context, DatabaseConfig) (*gorm.DB, error) { return &gorm.DB{}, nil },
				OpenCommercialOwner:    func(context.Context, DatabaseConfig) (*gorm.DB, error) { return owner, nil },
				OpenMoneyOwner:         func(context.Context, DatabaseConfig) (*gorm.DB, error) { return &gorm.DB{}, nil },
				OpenProductAcquisition: func(context.Context, DatabaseConfig) (*gorm.DB, error) { return nil, productOpen },
				OpenStoreCenter: func(context.Context, DatabaseConfig) (*gorm.DB, error) {
					t.Fatal("Store opened before Product")
					return nil, nil
				},
				NewApplicationWithFeatures: func(context.Context, *gorm.DB, ApplicationFeatures, *coreconfig.Config, *logrus.Logger) (*http.Server, error) {
					t.Fatal("application constructed before Product")
					return nil, nil
				},
				CloseDatabase: func(*gorm.DB) error { return nil },
			})
			if enabled {
				require.ErrorIs(t, result, productOpen)
			} else {
				require.ErrorContains(t, result, "enterprise storage cannot be disabled after capacity admission")
			}
		})
	}
}

func TestShopifyMediaTrialStorePreflightStopsBeforeProductInitializer(t *testing.T) {
	cfg := shopifyMediaTrialManifestFixture(t)
	writeShopifyMediaTrialTestKeys(t, cfg.StoreCenter.Shopify)
	cfg.ShopifyMediaTrial.ServiceStartsAt = time.Now().Add(-time.Minute)
	newPool := func() (*gorm.DB, sqlmock.Sqlmock) {
		pool, mock, err := sqlmock.New()
		require.NoError(t, err)
		t.Cleanup(func() { _ = pool.Close() })
		db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{DisableAutomaticPing: true})
		require.NoError(t, err)
		return db, mock
	}
	inspection, inspectionMock := newPool()
	inspectionMock.ExpectQuery(`(?s)SELECT.*FROM pg_catalog\.pg_class`).
		WillReturnRows(sqlmock.NewRows([]string{"base", "frozen", "restricted", "dispatches", "plans", "steps"}).
			AddRow(true, false, false, false, false, false))
	store, storeMock := newPool()
	storeMock.ExpectBegin()
	storeMock.ExpectQuery(`SELECT .*FROM "workbench_stores"`).
		WillReturnRows(sqlmock.NewRows([]string{"record_status", "service_status", "connection_ref"}).
			AddRow("active", "pending_activation", "foreign-shop-key"))
	storeMock.ExpectRollback()
	prohibited := func(context.Context, DatabaseConfig) (*gorm.DB, error) {
		t.Fatal("Product media write pool or initializer opened despite a Store mismatch")
		return nil, nil
	}
	dependencies := Dependencies{
		IdentityPreflight:           func(context.Context, IdentityConfig) error { return nil },
		OpenSourceAccount:           func(context.Context, DatabaseConfig) (*gorm.DB, error) { return &gorm.DB{}, nil },
		OpenCommercialOwner:         func(context.Context, DatabaseConfig) (*gorm.DB, error) { return emptyStorageCommercialOwner(t), nil },
		OpenProductAcquisition:      func(context.Context, DatabaseConfig) (*gorm.DB, error) { return &gorm.DB{}, nil },
		OpenMembership:              func(context.Context, DatabaseConfig) (*gorm.DB, error) { return &gorm.DB{}, nil },
		OpenStoreCenter:             func(context.Context, DatabaseConfig) (*gorm.DB, error) { return store, nil },
		OpenShopifyMediaServingRO:   func(context.Context, DatabaseConfig) (*gorm.DB, error) { return inspection, nil },
		OpenShopifyMediaServing:     prohibited,
		OpenShopifyMediaInitializer: prohibited,
		NewApplicationWithFeatures: func(context.Context, *gorm.DB, ApplicationFeatures, *coreconfig.Config, *logrus.Logger) (*http.Server, error) {
			t.Fatal("application constructed despite a Store mismatch")
			return nil, nil
		},
		CloseDatabase: func(*gorm.DB) error { return nil },
	}
	roleFailure := dependencies
	roleFailure.OpenMembership = func(_ context.Context, db DatabaseConfig) (*gorm.DB, error) {
		require.Equal(t, cfg.ShopifyMediaTrial.RolePolicyDatabase, db)
		return nil, errors.New("existing roles unavailable")
	}
	roleFailure.OpenStoreCenter = prohibited
	require.ErrorContains(t, Run(context.Background(), &cfg, logrus.New(), roleFailure), "isolated Shopify organization role policy unavailable")
	result := Run(context.Background(), &cfg, logrus.New(), dependencies)
	require.ErrorContains(t, result, "verify isolated Shopify Store service window before Product initialization")
	require.NoError(t, inspectionMock.ExpectationsWereMet())
	require.NoError(t, storeMock.ExpectationsWereMet())
}

func TestSupplyRuntimePassesCanonicalPoolsAndClosesWorkflowOnConstructionFailure(t *testing.T) {
	c := supplyRuntimeConfig(t)
	c.Identity.IssuerURL = "https://localhost:18080"
	c.Identity.AuthorizationAPIURL = "https://localhost:18080"
	c.SupplyCompletionDrafts = true
	c.ControlledLocalDraft = localDraftConfig().ControlledLocalDraft
	c.ControlledLocalDraft.AssetDatabase = c.SupplyChain.AssetDatabase
	c.SourceMedia = &coreconfig.ImageAgentArtifactStoreConfig{Enabled: true, Provider: "s3", PublicBase: "https://files.example.org/products", S3: coreconfig.ImageAgentArtifactStoreS3Config{Bucket: "products", Region: "us-east-1", AccessKeyID: "synthetic", SecretAccessKey: "synthetic", ArtifactMode: "aws"}}
	app := c.StoreCenter.OfficialApplications[0]
	require.NoError(t, os.WriteFile(app.AppSecretFile, []byte(strings.Repeat("synthetic", 4)), 0600))
	require.NoError(t, os.WriteFile(app.CredentialKeyFile, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0600))
	privatizeSyntheticTestFile(t, app.AppSecretFile)
	privatizeSyntheticTestFile(t, app.CredentialKeyFile)
	source, product, owner, store, assets := &gorm.DB{}, &gorm.DB{}, emptyStorageCommercialOwner(t), &gorm.DB{}, &gorm.DB{}
	workflow := &mocks.Client{}
	closed := false
	assetOpens := 0
	var pools []*gorm.DB
	err := Run(context.Background(), c, logrus.New(), Dependencies{
		IdentityPreflight:      func(context.Context, IdentityConfig) error { return nil },
		OpenSourceAccount:      func(context.Context, DatabaseConfig) (*gorm.DB, error) { return source, nil },
		OpenProductAcquisition: func(context.Context, DatabaseConfig) (*gorm.DB, error) { return product, nil },
		OpenCommercialOwner:    func(context.Context, DatabaseConfig) (*gorm.DB, error) { return owner, nil },
		OpenStoreCenter:        func(context.Context, DatabaseConfig) (*gorm.DB, error) { return store, nil },
		OpenApprovedAssets: func(_ context.Context, db DatabaseConfig) (*gorm.DB, error) {
			assetOpens++
			require.Equal(t, c.SupplyChain.AssetDatabase, db)
			return assets, nil
		},
		DialProductWorkflow: func(context.Context, string, string) (client.Client, func() error, error) {
			return workflow, func() error { closed = true; return nil }, nil
		},
		CloseDatabase: func(db *gorm.DB) error { pools = append(pools, db); return nil },
		NewApplicationWithFeatures: func(_ context.Context, _ *gorm.DB, f ApplicationFeatures, _ *coreconfig.Config, _ *logrus.Logger) (*http.Server, error) {
			require.NotNil(t, f.ControlledLocalDraft)
			require.Same(t, assets, f.ApprovedAssetDB)
			require.Same(t, workflow, f.ListingWorkflow)
			require.NotNil(t, f.ListingWorker)
			require.NotNil(t, f.SourceMediaStorage)
			require.Contains(t, f.SourceMediaStorage.PublicURL("fixture"), "https://files.example.org/products/")
			return nil, errors.New("fixture assembly failure")
		},
	})
	require.ErrorContains(t, err, "fixture assembly failure")
	require.True(t, closed)
	require.Equal(t, 1, assetOpens)
	count := 0
	for _, p := range pools {
		if p == assets {
			count++
		}
	}
	require.Equal(t, 1, count)
}

func supplyRuntimeConfig(t *testing.T) *Config {
	c := acquisitionRuntimeConfig()
	c.ProductCollections = true
	c.Identity.TenantDirectoryToken = "fixture-token"
	root := t.TempDir()
	c.StoreCenter = &StoreCenterConfig{Enabled: true, Database: DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "store_center_runtime", Password: "fixture", Database: "stores", MaxConnections: 2}, OfficialApplications: []OfficialStoreConnectionConfig{{Type: storecenter.ApplicationSelfOperated, AppID: "fixture-app", Version: "v1", APIOrigin: "https://openapi.sheincorp.com", CallbackURL: "https://localhost/callback", AppSecretFile: filepath.Join(root, "secret"), CredentialKeyFile: filepath.Join(root, "key"), CredentialKeyID: "fixture-key"}}}
	c.SupplyChain = &SupplyChainConfig{AssetDatabase: DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "supply_asset_runtime", Password: "fixture", Database: "assets", MaxConnections: 2}, TemporalAddress: "127.0.0.1:7233", TemporalNamespace: "default"}
	return c
}

func ecoservicesSupplyRuntimeConfig(t *testing.T) *Config {
	c := supplyRuntimeConfig(t)
	eco := ecoservicesTestConfig()
	c.Ecoservices = eco.Ecoservices
	c.Ecoservices.Database.Host = c.SourceAccountDatabase.Host
	c.Ecoservices.Database.Port = c.SourceAccountDatabase.Port
	c.MoneyOwnerDatabase = eco.MoneyOwnerDatabase
	return c
}

func TestSupplyAndEcoservicesCannotDeclareTheSameDatabase(t *testing.T) {
	c := ecoservicesSupplyRuntimeConfig(t)
	require.NoError(t, c.validate())
	c.SupplyChain.AssetDatabase.Database = c.Ecoservices.Database.Database
	require.ErrorContains(t, c.validate(), "supply assets require their independently owned database")
}

func TestSupplyAndEcoservicesRuntimePoolsStayIndependent(t *testing.T) {
	for _, alias := range []bool{false, true} {
		t.Run(map[bool]string{false: "both features", true: "shared injected pool"}[alias], func(t *testing.T) {
			c := ecoservicesSupplyRuntimeConfig(t)
			app := c.StoreCenter.OfficialApplications[0]
			require.NoError(t, os.WriteFile(app.AppSecretFile, []byte(strings.Repeat("synthetic", 4)), 0600))
			require.NoError(t, os.WriteFile(app.CredentialKeyFile, []byte(base64.StdEncoding.EncodeToString(make([]byte, 32))), 0600))
			privatizeSyntheticTestFile(t, app.AppSecretFile)
			privatizeSyntheticTestFile(t, app.CredentialKeyFile)
			source, product, commercial, money, store, assets, eco := &gorm.DB{}, &gorm.DB{}, emptyStorageCommercialOwner(t), &gorm.DB{}, &gorm.DB{}, &gorm.DB{}, &gorm.DB{}
			if alias {
				eco = assets
			}
			workflow := &mocks.Client{}
			constructed, assembled := 0, 0
			closed := map[*gorm.DB]int{}
			stop := errors.New("bounded combination construction stop")
			err := Run(context.Background(), c, logrus.New(), Dependencies{
				IdentityPreflight:      func(context.Context, IdentityConfig) error { return nil },
				OpenSourceAccount:      func(context.Context, DatabaseConfig) (*gorm.DB, error) { return source, nil },
				OpenProductAcquisition: func(context.Context, DatabaseConfig) (*gorm.DB, error) { return product, nil },
				OpenCommercialOwner:    func(context.Context, DatabaseConfig) (*gorm.DB, error) { return commercial, nil },
				OpenMoneyOwner:         func(context.Context, DatabaseConfig) (*gorm.DB, error) { return money, nil },
				OpenStoreCenter:        func(context.Context, DatabaseConfig) (*gorm.DB, error) { return store, nil },
				OpenApprovedAssets:     func(context.Context, DatabaseConfig) (*gorm.DB, error) { return assets, nil },
				DialProductWorkflow: func(context.Context, string, string) (client.Client, func() error, error) {
					return workflow, func() error { return nil }, nil
				},
				OpenEcoservices: func(context.Context, DatabaseConfig) (*gorm.DB, error) { return eco, nil },
				NewEcoservices: func(context.Context, *gorm.DB, *EcoservicesConfig) (*EcoservicesRuntime, error) {
					constructed++
					return &EcoservicesRuntime{DB: eco}, nil
				},
				NewApplicationWithFeatures: func(_ context.Context, _ *gorm.DB, f ApplicationFeatures, _ *coreconfig.Config, _ *logrus.Logger) (*http.Server, error) {
					assembled++
					require.Same(t, eco, f.Ecoservices.DB)
					require.Same(t, assets, f.ApprovedAssetDB)
					require.NotNil(t, f.OfficialStoreApplications)
					require.True(t, f.ProductCollections)
					return nil, stop
				},
				Listen:        func(string, string) (net.Listener, error) { return nil, stop },
				CloseDatabase: func(db *gorm.DB) error { closed[db]++; return nil },
			})
			if alias {
				require.ErrorContains(t, err, "ecoservices requires an independent owner pool")
				require.Zero(t, constructed)
				require.Zero(t, assembled)
			} else {
				require.ErrorIs(t, err, stop)
				require.Equal(t, 1, constructed)
				require.Equal(t, 1, assembled)
			}
			for _, db := range []*gorm.DB{source, product, commercial, money, store, assets, eco} {
				require.Equal(t, 1, closed[db], "each original owner pool must close once")
			}
		})
	}
}
func TestSupplyManifestPinsExistingAssetOwnerAndDedicatedRole(t *testing.T) {
	c := supplyRuntimeConfig(t)
	require.NoError(t, c.validate())
	for name, mutate := range map[string]func(*Config){
		"missing membership":   func(c *Config) { c.Identity.TenantDirectoryToken = "" },
		"missing collections":  func(c *Config) { c.ProductCollections = false },
		"missing applications": func(c *Config) { c.StoreCenter.OfficialApplications = nil },
		"wrong role":           func(c *Config) { c.SupplyChain.AssetDatabase.User = "product_agent_runtime" },
		"shared Product":       func(c *Config) { c.SupplyChain.AssetDatabase.Database = "product" },
		"split Asset fact": func(c *Config) {
			c.ImageAgent = &ImageAgentConfig{Database: DatabaseConfig{Host: "127.0.0.1", Port: 5432, Database: "another_asset"}}
		},
		"unbounded workflow endpoint": func(c *Config) { c.SupplyChain.TemporalAddress = "external.example:7233" },
	} {
		t.Run(name, func(t *testing.T) { c := supplyRuntimeConfig(t); mutate(c); require.Error(t, c.validate()) })
	}
}
