package productsourcing

import (
	"context"
	"errors"
	"time"

	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/platform/database"
	"gorm.io/gorm"
)

// EnableAdoptedSheinDrafts extends only an explicitly confirmed Product owner
// database and preserves the declared current capabilities.
func EnableAdoptedSheinDrafts(ctx context.Context, manifest, confirmedDatabase string) error {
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
		capability := acquisitionstore.RuntimeCapabilities{Collections: true, AdoptedSheinDrafts: true, OfflineRecords: cfg.OfflineRecords,
			CompletionDrafts: cfg.CompletionDrafts, AcquisitionPlans: cfg.AcquisitionPlans, SupplyChain: cfg.SupplyChain,
			SupplyMarket: cfg.SupplyMarket, POD: cfg.POD, ImageSets: cfg.ImageSets, GoogleMerchant: cfg.GoogleMerchant, ShopifyChannelTrial: cfg.ShopifyChannelTrial}
		const table = "listing_adopted_shein_drafts"
		var present bool
		if tx.Raw("SELECT to_regclass('public.listing_adopted_shein_drafts') IS NOT NULL").Scan(&present).Error != nil {
			return refused
		}
		if !present {
			previous := capability
			previous.AdoptedSheinDrafts = false
			if acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, previous) != nil || recordstore.InstallAdoptedSheinDraftSchema(tx) != nil ||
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
