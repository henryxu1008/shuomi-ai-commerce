package productsourcing

import (
	"context"
	"errors"
	"time"

	acq "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	marketstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/supplymarket"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"gorm.io/gorm"
)

// EnablePODCatalog is an explicit additive Product-owner maintenance entry.
// It never reads or copies credentials, changes existing rows, or grants any
// permission other than the new table's bounded SELECT/INSERT/UPDATE.
func EnablePODCatalog(ctx context.Context, manifest, confirmedDatabase string) error {
	refused := errors.New("POD catalog initialization refused; require exact private Product owner manifest and current grants")
	if ctx == nil {
		return refused
	}
	cfg, e := readAcquisitionInitManifest(manifest, confirmedDatabase, refused)
	if e != nil || !cfg.PODCatalog || !cfg.Collections || !cfg.SupplyMarket {
		return refused
	}
	d := cfg.Database
	db, e := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database, MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute})
	if e != nil {
		return refused
	}
	defer platformdatabase.Close(db)
	if e = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return enablePODCatalog(ctx, tx, cfg, refused)
	}); e != nil {
		return refused
	}
	return nil
}
func enablePODCatalog(ctx context.Context, tx *gorm.DB, cfg acquisitionInitManifest, refused error) error {
	caps := acq.RuntimeCapabilities{Collections: cfg.Collections, SupplyChain: cfg.SupplyChain, SupplyMarket: cfg.SupplyMarket, POD: cfg.POD, PODCatalog: true, AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, WalmartReuseDrafts: cfg.WalmartReuseDrafts, OfflineRecords: cfg.OfflineRecords, CompletionDrafts: cfg.CompletionDrafts, AcquisitionPlans: cfg.AcquisitionPlans, ImageSets: cfg.ImageSets, GoogleMerchant: cfg.GoogleMerchant, ShopifyChannelTrial: cfg.ShopifyChannelTrial}
	if tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil ||
		verifyListingTableOwner(tx, []string{"product_collection_batches", "product_collection_items", "product_snapshot_versions", "supply_market_records"}) != nil ||
		marketstore.VerifySchema(ctx, tx) != nil {
		return refused
	}
	var present bool
	if tx.Raw("SELECT to_regclass('public.product_pod_supplier_connections') IS NOT NULL").Scan(&present).Error != nil {
		return refused
	}
	if present {
		if verifyListingTableOwner(tx, []string{podstore.SupplierBindingTable}) != nil || podstore.VerifySupplierBindingSchema(ctx, tx) != nil {
			return refused
		}
		if acq.VerifyOwnerRuntimePermissions(ctx, tx, caps) == nil {
			return nil
		}
		// A pre-existing table with data or mismatched grants is not an empty
		// install target. Never repair/assume it belongs to this feature.
		return refused
	}
	previous := caps
	previous.PODCatalog = false
	if acq.VerifyOwnerRuntimePermissions(ctx, tx, previous) != nil || podstore.InstallSupplierBindingSchema(tx) != nil ||
		verifyListingTableOwner(tx, []string{podstore.SupplierBindingTable}) != nil ||
		tx.Exec("GRANT SELECT,INSERT,UPDATE ON public.product_pod_supplier_connections TO source_acquisition_runtime").Error != nil ||
		podstore.VerifySupplierBindingSchema(ctx, tx) != nil || acq.VerifyOwnerRuntimePermissions(ctx, tx, caps) != nil {
		return refused
	}
	return nil
}
