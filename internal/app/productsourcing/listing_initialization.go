package productsourcing

import (
	"context"
	"errors"
	"time"

	offlinestore "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listingrecordstore"

	keystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/dataservice"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	jobstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/dataacquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	marketstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/supplymarket"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"gorm.io/gorm"
)

var listingFeatureBaseTables = []string{
	"product_acquisition_operations", "product_acquisition_charge_intents", "product_source_publications", "product_source_publication_receipts", "product_snapshot_versions", "product_snapshot_heads",
	"product_collection_batches", "product_collection_items", "product_collection_operations", "listing_preparations", "listing_preparation_sources",
	"listing_completion_draft_records", "listing_completion_draft_heads", "listing_completion_draft_commands",
}

var listingFeatureReviewTables = []string{"product_title_proposals", "product_title_operations"}

func listingFeatureNewTables() []string {
	tables := append([]string{}, recordstore.Tables...)
	tables = append(tables, prepstore.OperationTables...)
	tables = append(tables, prepstore.UploadPlanTables...)
	tables = append(tables, submissionstore.AttemptTable, submissionstore.TargetFenceTable)
	tables = append(tables, officialstore.OfficialTables...)
	return tables
}

// EnableListing is an explicit owner operation on the confirmed nonempty
// collections/completion installation. It never migrates or repairs that base.
func EnableListing(ctx context.Context, manifest, confirmedDatabase string, featureOnly ...bool) error {
	refused := errors.New("supply chain initialization refused; require a private current owner manifest and exact nonempty Product database confirmation")
	if len(featureOnly) > 2 || len(featureOnly) == 2 && featureOnly[0] && featureOnly[1] {
		return refused
	}
	if len(featureOnly) > 0 && featureOnly[0] {
		return enableAdoptedSheinDrafts(ctx, manifest, confirmedDatabase)
	}
	walmartOnly := len(featureOnly) == 2 && featureOnly[1]
	if ctx == nil {
		return refused
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, refused)
	if err != nil || !cfg.Collections || !cfg.SupplyChain ||
		walmartOnly && !cfg.WalmartReuseDrafts ||
		!walmartOnly && (cfg.OfflineRecords || !cfg.CompletionDrafts || cfg.POD) {
		return refused
	}
	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return refused
	}
	defer platformdatabase.Close(db)
	if walmartOnly {
		return enableWalmartReuseDrafts(ctx, db, cfg, refused)
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil || verifyListingTableOwner(tx, listingFeatureBaseTables) != nil || prepstore.VerifySourcePageIndex(ctx, tx) != nil {
			return refused
		}
		capabilities := acquisitionstore.RuntimeCapabilities{Collections: true, AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, WalmartReuseDrafts: cfg.WalmartReuseDrafts, CompletionDrafts: true, AcquisitionPlans: cfg.AcquisitionPlans, SupplyMarket: cfg.SupplyMarket, PODCatalog: cfg.PODCatalog, ImageSets: cfg.ImageSets}
		tables := listingFeatureNewTables()
		var present int64
		if tx.Raw("SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ?", tables).Scan(&present).Error != nil {
			return refused
		}
		var reviewPresent int64
		if tx.Raw("SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ?", listingFeatureReviewTables).Scan(&reviewPresent).Error != nil {
			return refused
		}
		switch reviewPresent {
		case 0:
			// Missing Review is valid only for a first Supply installation.
			if present != 0 {
				return refused
			}
		case int64(len(listingFeatureReviewTables)):
			if verifyListingTableOwner(tx, listingFeatureReviewTables) != nil || reviewstore.VerifySchema(ctx, tx) != nil {
				return refused
			}
		default:
			return refused
		}
		// Validate the retained footprint before any DDL or new grants. Declared
		// features must already exist; this entry never installs them. The basic
		// path retains its existing optional Review SELECT admission at commit.
		capabilities.SupplyChain = present == int64(len(tables))
		if (capabilities.SupplyChain || cfg.AcquisitionPlans || cfg.SupplyMarket || cfg.ImageSets) && acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capabilities) != nil {
			return refused
		}
		var retainedTables []string
		if cfg.AcquisitionPlans {
			retainedTables = append(retainedTables, "product_acquisition_plans", "product_acquisition_plan_items", "product_acquisition_rule_templates", "product_acquisition_rule_commands")
		}
		if cfg.SupplyMarket {
			retainedTables = append(retainedTables, marketstore.Tables...)
		}
		if cfg.DataServices {
			retainedTables = append(retainedTables, keystore.Tables...)
			retainedTables = append(retainedTables, keystore.CustomTables...)
			retainedTables = append(retainedTables, jobstore.Tables...)
		}
		if cfg.SupplierReview {
			retainedTables = append(retainedTables, researchstore.Tables...)
			retainedTables = append(retainedTables, "research_supplier_reviews")
		}
		if len(retainedTables) > 0 && verifyListingTableOwner(tx, retainedTables) != nil {
			return refused
		}
		if cfg.DataServices && acquisitionstore.VerifyDataServicesOwnerPermissions(ctx, tx, false) != nil {
			return refused
		}
		if cfg.SupplierReview && researchstore.VerifySchema(ctx, tx) != nil {
			return refused
		}
		switch present {
		case 0:
			if reviewPresent == 0 && reviewstore.InstallSchema(tx) != nil {
				return refused
			}
			if installListingExecutionSchema(tx) != nil || verifyListingTableOwner(tx, tables) != nil || verifyListingTableOwner(tx, listingFeatureReviewTables) != nil || acquisitionstore.GrantListingPermissions(ctx, tx) != nil {
				return refused
			}
		case int64(len(tables)):
			if verifyListingTableOwner(tx, tables) != nil {
				return refused
			}
		default:
			return refused
		}
		if cfg.GoogleMerchant {
			var installed bool
			if err := tx.Raw("SELECT to_regclass('public.workbench_listing_google_upload_plans') IS NOT NULL").Scan(&installed).Error; err != nil {
				return refused
			}
			if !installed {
				if submissionstore.InstallGooglePlanSchema(ctx, tx) != nil || acquisitionstore.GrantGooglePlanPermissions(ctx, tx) != nil {
					return refused
				}
			}
			if verifyListingTableOwner(tx, []string{submissionstore.GooglePlanTable}) != nil ||
				acquisitionstore.VerifyGooglePlanPermissions(ctx, tx) != nil {
				return refused
			}
		}
		// Check the complete unchanged allow/deny contract before commit. This
		// also admits an existing Review SELECT without revoking/regranting it;
		// any old or new schema/permission drift rolls back all installation.
		capabilities.SupplyChain = true
		if reviewstore.VerifySchema(ctx, tx) != nil || acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capabilities) != nil || cfg.DataServices && acquisitionstore.VerifyDataServicesOwnerPermissions(ctx, tx, false) != nil {
			return refused
		}
		return nil
	})
	if err != nil {
		return refused
	}
	return nil
}

func verifyListingTableOwner(db *gorm.DB, tables []string) error {
	var owned int64
	err := db.Raw(`SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname='public' AND c.relname IN ? AND c.relkind='r' AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity
 AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user)`, tables).Scan(&owned).Error
	if err != nil || owned != int64(len(tables)) {
		return errors.New("supply installation requires unchanged current owner tables")
	}
	return nil
}

// enableAdoptedSheinDrafts extends only an explicitly confirmed Product owner
// database and preserves the declared current capabilities.
func enableAdoptedSheinDrafts(ctx context.Context, manifest, confirmedDatabase string) error {
	refused := errors.New("adopted SHEIN local draft initialization refused; require a private Product owner manifest and exact database confirmation")
	if ctx == nil {
		return refused
	}
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, refused)
	if err != nil || !cfg.AdoptedSheinDrafts || !cfg.Collections {
		return refused
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if err != nil {
		return refused
	}
	defer platformdatabase.Close(db)
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil ||
			verifyListingTableOwner(tx, []string{"product_collection_batches", "product_collection_items", "product_snapshot_versions"}) != nil {
			return refused
		}
		capability := acquisitionstore.RuntimeCapabilities{Collections: true, AdoptedSheinDrafts: true, WalmartReuseDrafts: cfg.WalmartReuseDrafts, OfflineRecords: cfg.OfflineRecords,
			CompletionDrafts: cfg.CompletionDrafts, AcquisitionPlans: cfg.AcquisitionPlans, SupplyChain: cfg.SupplyChain,
			SupplyMarket: cfg.SupplyMarket, PODCatalog: cfg.PODCatalog, POD: cfg.POD, ImageSets: cfg.ImageSets, GoogleMerchant: cfg.GoogleMerchant, ShopifyChannelTrial: cfg.ShopifyChannelTrial}
		const table = "listing_adopted_shein_drafts"
		var present bool
		if tx.Raw("SELECT to_regclass('public.listing_adopted_shein_drafts') IS NOT NULL").Scan(&present).Error != nil {
			return refused
		}
		if !present {
			previous := capability
			previous.AdoptedSheinDrafts = false
			if acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, previous) != nil || offlinestore.InstallAdoptedSheinDraftSchema(tx) != nil ||
				tx.Exec("GRANT SELECT,INSERT ON public.listing_adopted_shein_drafts TO source_acquisition_runtime").Error != nil {
				return refused
			}
		}
		if verifyListingTableOwner(tx, []string{table}) != nil || acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capability) != nil {
			return refused
		}
		return nil
	})
}
