package productsourcing

import (
	"context"
	"errors"
	"time"

	copydraftstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/copydraft"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/platform/database"
	"gorm.io/gorm"
)

// EnableWalmartReuseDrafts is an explicit maintenance operation on a
// designated Product DB; the application never performs DDL or changes ACLs.
func EnableWalmartReuseDrafts(ctx context.Context, manifest, confirmedDatabase string) error {
	refused := errors.New("Walmart draft storage initialization refused; require the exact current Product owner manifest and database confirmation")
	if ctx == nil {
		return refused
	}
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, refused)
	if err != nil || !cfg.Collections || !cfg.SupplyChain || !cfg.WalmartReuseDrafts {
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
	cap := acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true, WalmartReuseDrafts: true,
		AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, CompletionDrafts: cfg.CompletionDrafts, AcquisitionPlans: cfg.AcquisitionPlans,
		OfflineRecords: cfg.OfflineRecords, SupplyMarket: cfg.SupplyMarket, POD: cfg.POD, ImageSets: cfg.ImageSets, GoogleMerchant: cfg.GoogleMerchant, ShopifyChannelTrial: cfg.ShopifyChannelTrial}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil ||
			verifyListingTableOwner(tx, []string{"product_collection_batches", "product_collection_items", "product_snapshot_versions",
				"product_snapshot_heads", "listing_preparation_sources", "listing_target_records", "listing_submission_official_intents", "listing_submission_official_receipts"}) != nil {
			return refused
		}
		var present bool
		if tx.Raw("SELECT to_regclass('public.listing_target_copy_draft_revisions') IS NOT NULL").Scan(&present).Error != nil {
			return refused
		}
		if present {
			if verifyListingTableOwner(tx, []string{copydraftstore.Table}) != nil || copydraftstore.VerifySchema(ctx, tx) != nil {
				return refused
			}
			if acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, cap) == nil {
				return nil
			}
		}
		base := cap
		base.WalmartReuseDrafts = false
		if acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, base) != nil {
			return refused
		}
		if !present && copydraftstore.InstallSchema(tx) != nil {
			return refused
		}
		if verifyListingTableOwner(tx, []string{copydraftstore.Table}) != nil ||
			tx.Exec("GRANT SELECT,INSERT ON public.listing_target_copy_draft_revisions TO source_acquisition_runtime").Error != nil ||
			acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, cap) != nil {
			return refused
		}
		return nil
	})
}
