package productsourcing

import (
	"context"
	"errors"
	offlinestore "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listingrecordstore"
	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	keystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	completionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/completiondraft"
	preparationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	planstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisitionplan"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	jobstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	marketstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/supplymarket"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"gorm.io/gorm"
	sigjson "sigs.k8s.io/json"
)

var acquisitionInitName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

type acquisitionInitManifest struct {
	WalmartReuseDrafts  bool `json:"walmartReuseDrafts,omitempty"`
	AdoptedSheinDrafts  bool `json:"adoptedSheinLocalDrafts,omitempty"`
	ShopifyChannelTrial bool `json:"shopifyChannelTrial,omitempty"`
	OfflineRecords      bool `json:"sheinOfflineRecords,omitempty"`
	SchemaVersion       int  `json:"schemaVersion"`
	Collections         bool `json:"collections,omitempty"`
	AcquisitionPlans    bool `json:"acquisitionPlans,omitempty"`
	CompletionDrafts    bool `json:"supplyCompletionDrafts,omitempty"`
	SupplyChain         bool `json:"supplyChain,omitempty"`
	GoogleMerchant      bool `json:"googleMerchant,omitempty"`
	ImageSets           bool `json:"imageSets,omitempty"`
	SupplyMarket        bool `json:"supplyMarket,omitempty"`
	POD                 bool `json:"pod,omitempty"`
	PODCatalog          bool `json:"podCatalog,omitempty"`
	SupplierReview      bool `json:"researchSupplierReview,omitempty"`
	DataServices        bool `json:"dataServices,omitempty"`
	Database            struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		Database string `json:"database"`
	} `json:"database"`
}

// InitializeAcquisitionDatabase is explicit maintenance, never ordinary startup.
func InitializeAcquisitionDatabase(ctx context.Context, manifest, confirmedDatabase string) error {
	unavailable := errors.New("acquisition initialization refused; require a private manifest, confirmed empty dedicated database and pre-provisioned runtime role")
	if ctx == nil {
		return unavailable
	}
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, unavailable)
	if err != nil {
		return err
	}
	d := cfg.Database
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return unavailable
	}
	defer platformdatabase.Close(db)
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error; err != nil {
			return err
		}
		var empty bool
		if err := tx.Raw(`SELECT current_database()=? AND current_schema()='public' AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND c.relkind IN ('r','p','v','m','f','S'))`, confirmedDatabase).Scan(&empty).Error; err != nil || !empty {
			return unavailable
		}
		if err := InstallAcquisitionSchema(tx); err != nil {
			return err
		}
		if cfg.OfflineRecords {
			if err := offlinestore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.Collections {
			if err := collectionstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.AdoptedSheinDrafts {
			if err := offlinestore.InstallAdoptedSheinDraftSchema(tx); err != nil {
				return err
			}
		}
		if cfg.SupplyChain {
			if err := InstallListingSchema(tx); err != nil {
				return err
			}
		}
		if cfg.WalmartReuseDrafts {
			if err := copydraftstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.ShopifyChannelTrial {
			if _, err := shopifyguard.InstallIsolated(ctx, tx); err != nil {
				return err
			}
			if err := officialstore.VerifyShopifyChannelSchema(ctx, tx); err != nil {
				return err
			}
		}
		if cfg.GoogleMerchant {
			if err := submissionstore.InstallGooglePlanSchema(ctx, tx); err != nil {
				return err
			}
		}
		if cfg.AcquisitionPlans {
			if err := planstore.InstallSchema(tx); err != nil {
				return err
			}
			if !cfg.SupplyChain {
				if err := preparationstore.InstallSchema(tx); err != nil {
					return err
				}
			}
		}
		if cfg.CompletionDrafts {
			if !cfg.SupplyChain && !cfg.AcquisitionPlans {
				if err := preparationstore.InstallSchema(tx); err != nil {
					return err
				}
			}
			if err := completionstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.ImageSets && !cfg.SupplyChain && !cfg.SupplyMarket {
			if err := reviewstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.SupplyMarket {
			if !cfg.SupplyChain {
				if err := reviewstore.InstallSchema(tx); err != nil {
					return err
				}
			}
			if err := marketstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.PODCatalog {
			if err := podstore.InstallSupplierBindingSchema(tx); err != nil {
				return err
			}
		}
		if cfg.POD {
			if err := submissionstore.InstallSchema(tx); err != nil {
				return err
			}
			if err := podstore.InstallSchema(tx); err != nil {
				return err
			}
		}
		if cfg.DataServices {
			for _, install := range []func(*gorm.DB) error{keystore.InstallSchema, jobstore.InstallSchema, keystore.InstallCustomSchema} {
				if err := install(tx); err != nil {
					return err
				}
			}
			if err := acquisitionstore.GrantDataServicesRuntimePermissions(ctx, tx); err != nil {
				return err
			}
		}
		if cfg.SupplierReview {
			for _, install := range []func(*gorm.DB) error{researchstore.InstallSchema, researchstore.GrantRuntime, researchstore.InstallSupplierReviewSchema, researchstore.InstallAssessmentSchema} {
				if err := install(tx); err != nil {
					return err
				}
			}
			// Product's restricted database revokes PUBLIC CONNECT. The Research
			// serving role gets connection access only on this fresh installation.
			database := "\"" + confirmedDatabase + "\""
			if err := tx.Exec("REVOKE ALL PRIVILEGES ON DATABASE " + database + " FROM " + researchstore.RuntimeRole).Error; err != nil {
				return err
			}
			if err := tx.Exec("GRANT CONNECT ON DATABASE " + database + " TO " + researchstore.RuntimeRole).Error; err != nil {
				return err
			}
		}
		return acquisitionstore.GrantRuntimePermissions(ctx, tx, acquisitionstore.RuntimeCapabilities{AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, WalmartReuseDrafts: cfg.WalmartReuseDrafts, OfflineRecords: cfg.OfflineRecords, Collections: cfg.Collections, AcquisitionPlans: cfg.AcquisitionPlans, CompletionDrafts: cfg.CompletionDrafts, SupplyChain: cfg.SupplyChain, SupplyMarket: cfg.SupplyMarket, POD: cfg.POD, PODCatalog: cfg.PODCatalog, ImageSets: cfg.ImageSets, GoogleMerchant: cfg.GoogleMerchant, ShopifyChannelTrial: cfg.ShopifyChannelTrial})
	})
	if err != nil {
		return unavailable
	}
	return nil
}

func InstallListingSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return errors.New("supply requires existing Product PostgreSQL owner")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := preparationstore.InstallSchema(tx); err != nil {
			return err
		}
		if err := installListingExecutionSchema(tx); err != nil {
			return err
		}
		return reviewstore.InstallSchema(tx)
	})
}

// Existing Preparation facts are verified, never installed again, by the
// nonempty feature entry. Both entries reuse exactly these owner installers;
// shared Review readiness/installation is handled separately by each caller.
func installListingExecutionSchema(db *gorm.DB) error {
	for _, install := range []func(*gorm.DB) error{recordstore.InstallSchema, preparationstore.InstallOperationSchema, preparationstore.InstallUploadPlanSchema, submissionstore.InstallSchema, officialstore.InstallOfficialSchema} {
		if err := install(db); err != nil {
			return err
		}
	}
	return nil
}

func readAcquisitionInitManifest(manifest, confirmedDatabase string, unavailable error) (acquisitionInitManifest, error) {
	if !filepath.IsAbs(manifest) {
		return acquisitionInitManifest{}, unavailable
	}
	info, err := os.Lstat(manifest)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return acquisitionInitManifest{}, unavailable
	}
	file, err := os.Open(manifest)
	if err != nil {
		return acquisitionInitManifest{}, unavailable
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 8193))
	if err != nil || len(raw) > 8192 {
		return acquisitionInitManifest{}, unavailable
	}
	var cfg acquisitionInitManifest
	strict, err := sigjson.UnmarshalStrict(raw, &cfg, sigjson.DisallowUnknownFields, sigjson.DisallowDuplicateFields)
	d := cfg.Database
	if (cfg.GoogleMerchant || cfg.ShopifyChannelTrial || cfg.WalmartReuseDrafts) && !cfg.SupplyChain || cfg.SupplierReview && (!cfg.Collections || !cfg.DataServices) || (cfg.AdoptedSheinDrafts || cfg.OfflineRecords || cfg.SupplyChain || cfg.SupplyMarket || cfg.POD || cfg.DataServices || cfg.AcquisitionPlans || cfg.CompletionDrafts) && !cfg.Collections || (cfg.POD || cfg.PODCatalog) && !cfg.SupplyMarket {
		return acquisitionInitManifest{}, unavailable
	}
	if err != nil || len(strict) > 0 || cfg.SchemaVersion != 1 || d.Host != "127.0.0.1" || d.Port < 1 || d.Port > 65535 || !acquisitionInitName.MatchString(d.User) || !acquisitionInitName.MatchString(d.Database) || confirmedDatabase != d.Database || d.User == acquisitionstore.RuntimeRole || d.Database == "postgres" || d.Database == "template0" || d.Database == "template1" || len(d.Password) < 1 || len(d.Password) > 1024 || strings.ContainsAny(d.Password, " ='\\\t\r\n\v\f\x00") {
		return acquisitionInitManifest{}, unavailable
	}
	return cfg, nil
}

// EnableAcquisitionPlans adds only empty current feature tables and their narrow
// grants. It neither migrates old facts nor reinitializes the Product database.
func EnableAcquisitionPlans(ctx context.Context, manifest, confirmedDatabase string) error {
	unavailable := errors.New("acquisition plans initialization refused; require private owner manifest and exact dedicated database confirmation")
	if ctx == nil {
		return unavailable
	}
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, unavailable)
	if err != nil || cfg.OfflineRecords || !cfg.Collections || !cfg.AcquisitionPlans {
		return unavailable
	}
	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return unavailable
	}
	defer platformdatabase.Close(db)
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil {
			return unavailable
		}
		if collectionstore.VerifySchema(ctx, tx) != nil {
			return unavailable
		}
		if planstore.InstallSchema(tx) != nil || preparationstore.InstallSchema(tx) != nil {
			return unavailable
		}
		return acquisitionstore.GrantAcquisitionPlanPermissions(ctx, tx)
	})
	if err != nil {
		return unavailable
	}
	return nil
}

// EnableCompletionDrafts adds only current preparation/candidate tables and
// minimum grants. The private owner manifest and exact retained DB are required.
func EnableCompletionDrafts(ctx context.Context, manifest, confirmedDatabase string) error {
	unavailable := errors.New("completion draft initialization refused; require private owner manifest and exact dedicated Product database confirmation")
	if ctx == nil {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, unavailable)
	if err != nil || cfg.OfflineRecords || !cfg.Collections || !cfg.CompletionDrafts {
		return unavailable
	}
	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return unavailable
	}
	defer platformdatabase.Close(db)
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil {
			return unavailable
		}
		if collectionstore.VerifySchema(ctx, tx) != nil {
			return unavailable
		}
		if preparationstore.InstallSchema(tx) != nil || completionstore.InstallSchema(tx) != nil {
			return unavailable
		}
		return acquisitionstore.GrantCompletionDraftPermissions(ctx, tx)
	})
	if err != nil {
		return unavailable
	}
	return nil
}
