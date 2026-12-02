package currentapplication

import (
	"errors"
	"net"
	"reflect"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ShopifyMediaTrialPreparationConfig enables authoring in the existing #1639
// test databases before the separate media sender has any installation access.
type ShopifyMediaTrialPreparationConfig struct {
	OrganizationID     string         `json:"organizationId"`
	ActorID            string         `json:"actorId"`
	MemberID           string         `json:"memberId"`
	SaveKey            string         `json:"saveKey"`
	AssetDatabase      DatabaseConfig `json:"assetDatabase"`
	RolePolicyDatabase DatabaseConfig `json:"rolePolicyDatabase"`
}

func (p ShopifyMediaTrialPreparationConfig) Scope() collection.Scope {
	return collection.Scope{OrganizationID: p.OrganizationID, ActorID: p.ActorID, MemberID: p.MemberID}
}

func (cfg *Config) validateShopifyMediaTrialPreparation() error {
	p := cfg.ShopifyMediaTrialPreparation
	if p == nil {
		return nil
	}
	rejected := errors.New("Shopify media trial preparation requires the dedicated loopback Product and Asset databases and a fixed operator")
	product := cfg.ProductAcquisitionDatabase
	if !net.ParseIP(cfg.Listen.Host).IsLoopback() || cfg.Identity.TenantDirectoryToken == "" ||
		p.Scope().Validate() != nil || !collection.ValidID(p.SaveKey) ||
		product == nil || product.Database != "product_shopify_media_1639" || product.User != "source_acquisition_runtime" ||
		p.AssetDatabase.Database != "product_assets_shopify_media_1639" || p.AssetDatabase.User != "supply_asset_runtime" ||
		p.RolePolicyDatabase.User != "organization_membership_runtime" || cfg.CommercialOwnerDatabase == nil || cfg.MoneyOwnerDatabase == nil {
		return rejected
	}
	owners := []DatabaseConfig{*product, p.AssetDatabase, p.RolePolicyDatabase, cfg.SourceAccountDatabase, *cfg.CommercialOwnerDatabase, *cfg.MoneyOwnerDatabase}
	for i, db := range owners {
		if db.validate("shopifyMediaTrialPreparation.database") != nil || !net.ParseIP(db.Host).IsLoopback() {
			return rejected
		}
		for _, other := range owners[:i] {
			if sameDatabaseTarget(db, other) {
				return rejected
			}
		}
	}
	allowed := Config{
		SchemaVersion: cfg.SchemaVersion, Listen: cfg.Listen, Identity: cfg.Identity,
		ListingKitAuthorization: cfg.ListingKitAuthorization, SourceAccountDatabase: cfg.SourceAccountDatabase,
		CommercialOwnerDatabase: cfg.CommercialOwnerDatabase, MoneyOwnerDatabase: cfg.MoneyOwnerDatabase,
		ProductCollections: true, ProductAcquisitionDatabase: product, StorageCapacity: true,
		ShopifyMediaTrialPreparation: p,
	}
	if !reflect.DeepEqual(*cfg, allowed) {
		return rejected
	}
	return nil
}
