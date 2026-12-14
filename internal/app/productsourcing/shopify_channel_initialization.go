package productsourcing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/platform/database"
	"gorm.io/gorm"
)

// PrepareShopifyChannelTrial prepares only the protection for an already
// installed Product/Listing database. A verified existing group is read-only.
func PrepareShopifyChannelTrial(ctx context.Context, manifest, confirmedDatabase string) (bool, error) {
	return prepareShopifyTrial(ctx, manifest, confirmedDatabase, false)
}
func PrepareShopifyDeliveryTrial(ctx context.Context, manifest, confirmedDatabase string) (bool, error) {
	return prepareShopifyTrial(ctx, manifest, confirmedDatabase, true)
}
func prepareShopifyTrial(ctx context.Context, manifest, confirmedDatabase string, delivery bool) (bool, error) {
	refused := errors.New("Shopify channel preparation refused")
	if ctx == nil {
		return false, refused
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cfg, err := readAcquisitionInitManifest(manifest, confirmedDatabase, refused)
	if err != nil || !cfg.Collections || !cfg.CompletionDrafts || !cfg.SupplyChain || !cfg.ShopifyChannelTrial {
		return false, fmt.Errorf("%w: require the exact existing Product target and a private owner manifest for installed Listing", refused)
	}
	d := cfg.Database
	db, err := platformdatabase.OpenExistingWritableContext(ctx, &platformdatabase.Config{
		Host: d.Host, Port: d.Port, User: d.User, Password: d.Password, Database: d.Database,
		MaxConnections: 2, MaxIdleConnections: 2, ConnectionMaxLifetime: time.Minute,
	})
	if err != nil {
		return false, fmt.Errorf("%w: Product owner connection unavailable", refused)
	}
	defer platformdatabase.Close(db)
	var installed bool
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil ||
			tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':source-acquisition-init',0))").Error != nil {
			return fmt.Errorf("%w: Product maintenance lock unavailable", refused)
		}
		if err := verifyShopifyPreparationOwner(tx, d.Database, d.User); err != nil {
			return fmt.Errorf("%w: target or Product/Listing ownership mismatch", refused)
		}
		if delivery && tx.Exec("LOCK TABLE public.listing_submission_official_intents,public.listing_submission_official_receipts,public.listing_submission_execution_attempts,public.listing_shopify_dispatches IN ACCESS EXCLUSIVE MODE NOWAIT").Error != nil {
			return refused
		}
		ready, err := shopifyguard.ChannelSchemaReady(ctx, tx)
		if err != nil {
			return fmt.Errorf("%w: Shopify protection layout is partial or has drifted", refused)
		}
		if err := acquisitionstore.VerifyShopifyChannelGrantBoundary(ctx, tx); err != nil {
			return fmt.Errorf("%w: Shopify protection has unexpected grants or defaults", refused)
		}
		capabilities := acquisitionstore.RuntimeCapabilities{
			Collections: true, CompletionDrafts: true, SupplyChain: true, ShopifyChannelTrial: ready,
			AcquisitionPlans: cfg.AcquisitionPlans, SupplyMarket: cfg.SupplyMarket, ImageSets: cfg.ImageSets,
			AdoptedSheinDrafts: cfg.AdoptedSheinDrafts, OfflineRecords: cfg.OfflineRecords,
			POD: cfg.POD, GoogleMerchant: cfg.GoogleMerchant,
		}
		if err := acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capabilities); err != nil ||
			cfg.DataServices && acquisitionstore.VerifyDataServicesOwnerPermissions(ctx, tx, false) != nil ||
			cfg.SupplierReview && researchstore.VerifySchema(ctx, tx) != nil {
			return fmt.Errorf("%w: existing Product/Listing schema or runtime permissions do not match", refused)
		}
		if delivery {
			if !ready {
				return refused
			}
			applied, err := shopifyguard.DeliveryInstalled(tx)
			if err != nil || applied {
				return err
			}
			for _, table := range []string{"listing_submission_official_intents", "listing_submission_official_receipts"} {
				if tx.Exec("ALTER TABLE public."+table+" DROP CONSTRAINT "+table+"_kind_check, ADD CONSTRAINT "+table+"_kind_check CHECK(kind IN ('publish','image','global_create','shelf_on','shopify_release','shopify_request','shopify_activate','shopify_channel','shopify_repair'))").Error != nil {
					return fmt.Errorf("%w: unexpected official layout", refused)
				}
			}
			if submissionstore.InstallDeliveryConstraint(tx) != nil || tx.Exec("ALTER TABLE public.listing_shopify_dispatches ADD COLUMN delivery_response_v1 jsonb").Error != nil || tx.Exec("GRANT UPDATE(delivery_response_v1) ON public.listing_shopify_dispatches TO source_acquisition_runtime").Error != nil {
				return fmt.Errorf("%w: could not prepare delivery response", refused)
			}
			if acquisitionstore.VerifyShopifyChannelGrantBoundary(ctx, tx) != nil || acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capabilities) != nil {
				return fmt.Errorf("%w: delivery layout verification failed", refused)
			}
			installed = true
			return nil
		}
		if ready {
			return nil
		}
		if err := shopifyguard.CheckRetainedChannelHistory(tx); err != nil {
			return fmt.Errorf("%w: existing Shopify history, ambiguous history, or active Listing writes", refused)
		}
		if err := shopifyguard.InstallChannelSchema(tx); err != nil {
			return fmt.Errorf("%w: could not install Shopify protection", refused)
		}
		if err := acquisitionstore.GrantShopifyChannelPermissions(ctx, tx); err != nil {
			return fmt.Errorf("%w: could not grant bounded Shopify protection permissions", refused)
		}
		capabilities.ShopifyChannelTrial = true
		// The effective role verifier also invokes the same exact Shopify
		// schema verifier that normal Listing assembly uses.
		if err := acquisitionstore.VerifyShopifyChannelGrantBoundary(ctx, tx); err != nil ||
			acquisitionstore.VerifyOwnerRuntimePermissions(ctx, tx, capabilities) != nil {
			return fmt.Errorf("%w: installed Shopify protection did not verify", refused)
		}
		installed = true
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		if errors.Is(err, refused) {
			return false, err
		}
		return false, fmt.Errorf("%w: transaction outcome unconfirmed; inspect the exact Product target before retrying", refused)
	}
	return installed, nil
}

func verifyShopifyPreparationOwner(tx *gorm.DB, database, user string) error {
	var exact bool
	if err := tx.Raw(`SELECT current_database()=? AND session_user=current_user AND current_user=? AND
		EXISTS (SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba
			WHERE d.datname=current_database() AND r.rolname=current_user AND NOT r.rolsuper
			AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls)`,
		database, user).Scan(&exact).Error; err != nil || !exact {
		return shopifyguard.ErrUnavailable
	}
	for _, tables := range [][]string{listingFeatureBaseTables, listingFeatureReviewTables, listingFeatureNewTables()} {
		if err := verifyListingTableOwner(tx, tables); err != nil {
			return err
		}
	}
	return nil
}
