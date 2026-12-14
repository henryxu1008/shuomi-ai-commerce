package storecenter

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	tiktok "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/tiktokshop"
)

type ProductExecutionSubject struct {
	OrganizationID, ActorID, MemberID string
	Purpose                           string
}

const (
	ProductPurposeRules             = "product_rules"
	ProductPurposePublish           = "product_publish"
	ProductPurposeImage             = "supply_image_transform"
	ProductPurposeStatus            = "product_status"
	ProductPurposeShelfOn           = "product_shelf_on"
	ProductPurposeShopifyDelivery   = "shopify_delivery_check"
	ProductPurposeShopifyRepair     = "shopify_delivery_repair"
	ProductPurposeShopifyChannel    = "shopify_channel_publish"
	ProductPurposeListingTarget     = "listing_target"
	ProductPurposePlannedUpload     = "listing_planned_upload"
	ProductPurposeShopifyDraftWrite = "shopify_draft_write"
	ProductPurposeShopifyDraftRead  = "shopify_draft_read"
)

type ProductExecutionAuthorization struct {
	Access  StoreMemberAccess
	Allowed bool
}

// The application verifies current original membership and the exact purpose;
// this port does not manufacture a request identity for a durable command.
type ProductExecutionAuthorizer interface {
	AuthorizeProductExecution(context.Context, ProductExecutionSubject) (ProductExecutionAuthorization, error)
}
type ProductExecutionMaterial struct {
	StoreVersion     int64
	Platform         Platform
	ServiceExpiresAt time.Time
	Connection       OfficialConnectionView
	Attempt          OfficialConnectionAttempt       `json:"-"`
	TikTok           *TikTokProductExecutionMaterial `json:"-"`
	Walmart          *WalmartGrant                   `json:"-"`
	Shopify          *ShopifyBinding                 `json:"-"`
}

type TikTokProductExecutionMaterial struct {
	Grant   tiktok.GrantSnapshot
	Binding TikTokShopBinding
}

type TikTokMerchantBinding struct {
	GrantID         string `json:"grant_id"`
	ShopID          string `json:"shop_id"`
	GrantGeneration int64  `json:"grant_generation"`
	GrantRevision   int64  `json:"grant_revision"`
	BindingRevision int64  `json:"binding_revision"`
}

// ProductMerchantBinding is a public reference to current Store authority. It
// contains no credential and never grants durable execution on its own.
type ProductMerchantBinding struct {
	Shopify               ShopifyMerchantBinding    `json:"shopify,omitempty,omitzero"`
	AmazonOrderGeneration int64                     `json:"amazon_order_generation,omitempty"`
	AmazonBeta            bool                      `json:"amazon_beta,omitempty"`
	Walmart               WalmartMerchantBinding    `json:"walmart,omitempty,omitzero"`
	TikTok                TikTokMerchantBinding     `json:"tiktok,omitempty,omitzero"`
	Platform              Platform                  `json:"platform,omitempty"`
	IdentityPartition     OfficialIdentityPartition `json:"identity_partition,omitempty"`
	MerchantMode          OfficialMerchantMode      `json:"merchant_mode,omitempty"`
	RegionID              int64                     `json:"region_id,omitempty"`
	CredentialExpiresAt   time.Time                 `json:"credential_expires_at,omitempty,omitzero"`
	VerificationRevision  string                    `json:"verification_revision,omitempty"`
	ScopesHash            string                    `json:"scopes_hash,omitempty"`
	OrganizationID        string                    `json:"organization_id"`
	StoreID               string                    `json:"store_id"`
	Site                  string                    `json:"site"`
	StoreVersion          int64                     `json:"store_version"`
	ConnectionRevision    int64                     `json:"connection_revision"`
	ApplicationRevision   string                    `json:"application_revision"`
	ApplicationID         string                    `json:"application_id"`
	ApplicationType       OfficialApplicationType   `json:"application_type"`
	SupplierIdentityHash  string                    `json:"supplier_identity_hash"`
	ServiceExpiresAt      time.Time                 `json:"service_expires_at"`
}

type ShopifyMerchantBinding struct {
	ShopKey         string `json:"shopKey"`
	Currency        string `json:"currency"`
	OrderGeneration int64  `json:"orderGeneration,omitempty"`
}

func (b ProductMerchantBinding) ValidShopifyApplication() bool {
	return b.Shopify.OrderGeneration == 0 && b.validShopifyIdentity()
}

func (b ProductMerchantBinding) ValidShopifyOrderApplication() bool {
	return b.Shopify.OrderGeneration > 0 && b.validShopifyIdentity()
}

func (b ProductMerchantBinding) validShopifyIdentity() bool {
	return b.AmazonOrderGeneration == 0 && b.Platform == PlatformShopify && b.Site == "shopify" && shopifyAppID.MatchString(b.ApplicationID) &&
		b.ApplicationRevision == "shopify-admin-2026-10" && uuid.Validate(b.Shopify.ShopKey) == nil && shopifyCurrencyCode.MatchString(b.Shopify.Currency) && !b.AmazonBeta &&
		b.ConnectionRevision > 0 && b.StoreVersion > 0 && shopifyDigest.MatchString(b.SupplierIdentityHash) && b.TikTok == (TikTokMerchantBinding{}) &&
		b.Walmart == (WalmartMerchantBinding{}) && b.IdentityPartition == "" && b.ApplicationType == "" && b.MerchantMode == "" && b.RegionID == 0 &&
		b.CredentialExpiresAt.IsZero() && b.VerificationRevision == "" && b.ScopesHash == ""
}

func (b ProductMerchantBinding) ValidApplication() bool {
	if b.Platform == PlatformShopify {
		return b.ValidShopifyApplication()
	}
	if b.Platform == PlatformAmazon {
		return b.ValidAmazonApplication()
	}
	if b.Shopify != (ShopifyMerchantBinding{}) || b.AmazonBeta || b.AmazonOrderGeneration != 0 {
		return false
	}
	if b.Platform == PlatformWalmart {
		return b.ValidWalmartApplication()
	}
	if b.Walmart != (WalmartMerchantBinding{}) {
		return false
	}
	if b.Platform == PlatformTikTokShop {
		return b.ValidTikTokApplication()
	}
	if b.TikTok != (TikTokMerchantBinding{}) {
		return false
	}
	if b.Platform == PlatformTemu {
		return b.ValidTemuApplication()
	}
	return b.ApplicationType.Valid() && authidentity.IsBoundedIdentifier(b.ApplicationID) && authidentity.IsBoundedIdentifier(b.ApplicationRevision) && strings.HasSuffix(b.ApplicationRevision, ":"+string(b.ApplicationType))
}

// Amazon Target is keyed by the local Store and grant generation. Seller
// identifiers and their derived hashes are excluded from the immutable record.
func (b ProductMerchantBinding) ValidAmazonApplication() bool {
	return b.AmazonOrderGeneration == 0 && b.validAmazonIdentity()
}

func (b ProductMerchantBinding) ValidAmazonOrderApplication() bool {
	return b.AmazonBeta && b.AmazonOrderGeneration > 0 && b.validAmazonIdentity()
}

func (b ProductMerchantBinding) validAmazonIdentity() bool {
	return b.Platform == PlatformAmazon && b.Site == "amazon-us" && b.Shopify == (ShopifyMerchantBinding{}) && uuid.Validate(b.StoreID) == nil &&
		b.StoreVersion > 0 && b.ConnectionRevision > 0 && b.SupplierIdentityHash == "" && b.ApplicationType == "" &&
		b.IdentityPartition == "" && b.MerchantMode == "" && b.RegionID == 0 && b.VerificationRevision == "" && b.ScopesHash == "" &&
		b.TikTok == (TikTokMerchantBinding{}) && b.Walmart == (WalmartMerchantBinding{}) &&
		authidentity.IsBoundedIdentifier(b.ApplicationID) && authidentity.IsBoundedIdentifier(b.ApplicationRevision) &&
		b.ServiceExpiresAt.IsZero() && !b.CredentialExpiresAt.IsZero()
}

func (b ProductMerchantBinding) ValidTikTokApplication() bool {
	if b.Walmart != (WalmartMerchantBinding{}) || b.Shopify != (ShopifyMerchantBinding{}) {
		return false
	}
	return b.Platform == PlatformTikTokShop && b.Site == "tiktokshop-us" && b.IdentityPartition == "" && b.ApplicationType == "" && b.MerchantMode == "" && b.RegionID == 0 && authidentity.IsBoundedIdentifier(b.ApplicationID) && authidentity.IsBoundedIdentifier(b.ApplicationRevision) && len(b.SupplierIdentityHash) == 64 && len(b.ScopesHash) == 64 && !b.CredentialExpiresAt.IsZero() && uuid.Validate(b.TikTok.GrantID) == nil && authidentity.IsBoundedIdentifier(b.TikTok.ShopID) && b.TikTok.GrantGeneration > 0 && b.TikTok.GrantRevision >= b.TikTok.GrantGeneration && b.TikTok.BindingRevision > 0
}

func (b ProductMerchantBinding) ValidTemuApplication() bool {
	if b.Walmart != (WalmartMerchantBinding{}) || b.Shopify != (ShopifyMerchantBinding{}) {
		return false
	}
	if b.TikTok != (TikTokMerchantBinding{}) {
		return false
	}
	modes := ModesLocal
	if b.IdentityPartition == PartitionCN {
		if b.MerchantMode != MerchantFullyManaged && b.MerchantMode != MerchantSemiManaged || b.RegionID != 0 || b.Site != "temu-supplier" {
			return false
		}
		modes = ModesFullyManaged | ModesSemiManaged
	} else if b.IdentityPartition != PartitionUS && b.IdentityPartition != PartitionEU && b.IdentityPartition != PartitionGlobal || b.MerchantMode != MerchantLocal || b.RegionID < 1 || b.Site != "temu-local" {
		return false
	}
	suffix := ":temu:" + string(b.IdentityPartition) + ":manual_token:" + strconv.Itoa(int(modes)) + ":r1"
	return b.Platform == PlatformTemu && b.ApplicationType == "" && authidentity.IsBoundedIdentifier(b.ApplicationID) && authidentity.IsBoundedIdentifier(b.ApplicationRevision) && strings.HasSuffix(b.ApplicationRevision, suffix) && authidentity.IsBoundedIdentifier(b.VerificationRevision) && len(b.ScopesHash) == 64 && len(b.SupplierIdentityHash) == 64 && !b.CredentialExpiresAt.IsZero()
}

type ProductExecutionReader interface {
	ReadProductExecution(context.Context, ProductExecutionSubject, string, ProductExecutionAuthorizer, time.Time) (ProductExecutionMaterial, error)
}

type shopifyPreviewProductReader struct{ stores *MemberScopedStoreRepository }

func (r *MemberScopedStoreRepository) ShopifyPreviewReader() ProductExecutionReader {
	return shopifyPreviewProductReader{stores: r}
}

func (r shopifyPreviewProductReader) ReadProductExecution(ctx context.Context, subject ProductExecutionSubject, storeID string, authorization ProductExecutionAuthorizer, now time.Time) (ProductExecutionMaterial, error) {
	if isNilDependency(authorization) || (subject.Purpose != ProductPurposeRules && subject.Purpose != ProductPurposeStatus && subject.Purpose != ProductPurposeListingTarget) {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	access := StoreMemberAccess{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID}
	return r.stores.readOfficialMaterialFor(ctx, access, storeID, now, func(ctx context.Context) (ProductExecutionAuthorization, error) {
		return authorization.AuthorizeProductExecution(ctx, subject)
	}, true, "", false)
}

func (r *MemberScopedStoreRepository) ReadProductExecution(ctx context.Context, subject ProductExecutionSubject, storeID string, authorization ProductExecutionAuthorizer, now time.Time) (ProductExecutionMaterial, error) {
	if isNilDependency(authorization) {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	switch subject.Purpose {
	case ProductPurposeRules, ProductPurposePublish, ProductPurposeImage, ProductPurposeStatus, ProductPurposeShelfOn,
		ProductPurposeShopifyChannel, ProductPurposeListingTarget, ProductPurposePlannedUpload, ProductPurposeShopifyDraftWrite, ProductPurposeShopifyDraftRead:
	default:
		return ProductExecutionMaterial{}, ErrNotFound
	}
	material, err := r.readOfficialMaterialFor(ctx, StoreMemberAccess{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID}, storeID, now, func(ctx context.Context) (ProductExecutionAuthorization, error) {
		return authorization.AuthorizeProductExecution(ctx, subject)
	}, false, subject.Purpose, false)
	if err != nil {
		return ProductExecutionMaterial{}, err
	}
	if material.Platform == PlatformTemu && (len(material.Connection.MerchantIdentityHash) != 64 || material.Connection.CredentialExpiresAt == nil || !now.Before(*material.Connection.CredentialExpiresAt)) {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	return material, nil
}

// Borrow the same current Store transaction and material checks for each
// explicitly admitted purpose. The callback is live, never a durable proof.
func (r *MemberScopedStoreRepository) readOfficialMaterial(ctx context.Context, subject StoreMemberAccess, storeID string, now time.Time, authorize func(context.Context) (ProductExecutionAuthorization, error)) (ProductExecutionMaterial, error) {
	return r.readOfficialMaterialFor(ctx, subject, storeID, now, authorize, false, "", false)
}

func (r *MemberScopedStoreRepository) readOfficialMaterialFor(ctx context.Context, subject StoreMemberAccess, storeID string, now time.Time, authorize func(context.Context) (ProductExecutionAuthorization, error), shopifyPreview bool, purpose string, inventory bool) (ProductExecutionMaterial, error) {
	if ctx != nil && ctx.Err() != nil {
		return ProductExecutionMaterial{}, ErrDependencyUnavailable
	}
	if ctx == nil || r == nil || r.db == nil || authorize == nil || now.IsZero() {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	if _, ok := ctx.Deadline(); !ok {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	if _, err := canonicalUUID(storeID); err != nil {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	for _, value := range []string{subject.OrganizationID, subject.ActorID, subject.MemberID} {
		if _, err := validateOpaqueIdentity("execution scope", value, MaxSubjectBytes); err != nil {
			return ProductExecutionMaterial{}, ErrNotFound
		}
	}
	approved, err := authorize(ctx)
	if err != nil {
		return ProductExecutionMaterial{}, productExecutionReadError(err)
	}
	if ctx.Err() != nil {
		return ProductExecutionMaterial{}, ErrDependencyUnavailable
	}
	if !approved.Allowed || approved.Access.OrganizationID != subject.OrganizationID || approved.Access.ActorID != subject.ActorID || approved.Access.MemberID != subject.MemberID {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	var material ProductExecutionMaterial
	var options *sql.TxOptions
	if shopifyPreview {
		options = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		store := tx.Where("organization_id = ? AND id = ? AND deleted_at IS NULL", subject.OrganizationID, storeID)
		if shopifyPreview {
			store = store.Where("platform = ?", PlatformShopify)
			if err := lockActiveMemberGrant(tx, approved.Access, storeID, ""); err != nil {
				return err
			}
		} else {
			if err := lockMemberStore(tx, subject.OrganizationID, storeID); err != nil {
				return err
			}
			if err := requireMemberGrant(tx, approved.Access, storeID); err != nil {
				return err
			}
		}
		var stored workbenchStoreRecord
		if err := store.Take(&stored).Error; err != nil {
			return err
		}
		if stored.Platform != "shein" && stored.Platform != "temu" && stored.Platform != "tiktokshop" && stored.Platform != "walmart" && stored.Platform != "shopify" || stored.RecordStatus != "active" || stored.ConnectionRef == "" ||
			!productServiceAllows(stored, purpose, now) {
			return ErrNotFound
		}
		if inventory && stored.Platform != string(PlatformShopify) {
			return ErrNotFound
		}
		if stored.Platform == "shopify" {
			var shop shopifyShopRow
			if err := tx.Where("organization_id=? AND store_id=? AND shop_key=?", subject.OrganizationID, storeID, stored.ConnectionRef).Take(&shop).Error; err != nil {
				return ErrNotFound
			}
			binding, err := r.currentShopifyBinding(tx, shop, ShopifyPairingKey{OrganizationID: subject.OrganizationID, StoreID: storeID})
			if err != nil {
				return err
			}
			if inventory && !confirmedInventoryPurpose(tx, binding, purpose) {
				return ErrNotFound
			}
			material = ProductExecutionMaterial{StoreVersion: stored.Version, Platform: PlatformShopify, Shopify: &binding}
			if stored.ServiceExpiresAt != nil {
				material.ServiceExpiresAt = stored.ServiceExpiresAt.UTC()
			}
			return ctx.Err()
		}
		var connection officialConnectionRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND store_id = ? AND attempt_id = ?", subject.OrganizationID, storeID, stored.ConnectionRef).Take(&connection).Error; err != nil {
			return err
		}
		if connection.Status != "connected" {
			return ErrNotFound
		}
		if stored.Platform == "walmart" {
			var attempt WalmartConnectionAttempt
			if err := tx.Where("organization_id=? AND store_id=? AND attempt_id=? AND connection_version=? AND state='bound'", subject.OrganizationID, storeID, connection.AttemptID, connection.Version).Take(&attempt).Error; err != nil {
				return ErrNotFound
			}
			var grant WalmartGrant
			if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("organization_id=? AND store_id=? AND id=?", subject.OrganizationID, storeID, attempt.GrantID).Take(&grant).Error; err != nil {
				return ErrNotFound
			}
			if stored.Region != "US" || grant.AppID != attempt.AppID || grant.AppRevision != attempt.AppRevision || grant.Environment != attempt.Environment || !grant.CanRead(now) {
				return ErrNotFound
			}
			material = ProductExecutionMaterial{StoreVersion: stored.Version, Platform: PlatformWalmart, ServiceExpiresAt: stored.ServiceExpiresAt.UTC(), Connection: walmartConnectionView(connection, attempt, grant, now), Walmart: &grant}
			return ctx.Err()
		}
		if stored.Platform == "tiktokshop" {
			var attempt tiktokAttemptRow
			if err := tx.Where("organization_id=? AND store_id=? AND attempt_id=? AND connection_version=? AND state='bound'", subject.OrganizationID, storeID, connection.AttemptID, connection.Version).Take(&attempt).Error; err != nil {
				return ErrNotFound
			}
			var binding tiktokBindingRow
			if err := tx.Where("organization_id=? AND store_id=? AND status='active'", subject.OrganizationID, storeID).Take(&binding).Error; err != nil {
				return ErrNotFound
			}
			if stored.Region != "US" || binding.ShopCode != stored.ExternalStoreID || binding.AppKey != attempt.AppKey {
				return ErrNotFound
			}
			var row tiktokGrantRow
			if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("organization_id=? AND id=? AND app_key=?", subject.OrganizationID, binding.GrantID, binding.AppKey).Take(&row).Error; err != nil {
				return ErrNotFound
			}
			grant, err := tiktok.RestoreGrant(tiktokGrantValue(row))
			if err != nil || !grant.CanSend(now) {
				return ErrNotFound
			}
			material = ProductExecutionMaterial{StoreVersion: stored.Version, Platform: PlatformTikTokShop, ServiceExpiresAt: stored.ServiceExpiresAt.UTC(), Connection: tiktokConnectionView(connection, attempt, grant.Snapshot(), binding, now), TikTok: &TikTokProductExecutionMaterial{Grant: grant.Snapshot(), Binding: tiktokBindingValue(binding)}}
			return ctx.Err()
		}
		var attempt officialAttemptRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND store_id = ? AND attempt_id = ? AND connection_version = ?", subject.OrganizationID, storeID, connection.AttemptID, connection.Version).Take(&attempt).Error; err != nil {
			return err
		}
		if attempt.State != "verified" || attempt.KeyID == "" || attempt.Ciphertext == "" {
			return ErrNotFound
		}
		material = ProductExecutionMaterial{StoreVersion: stored.Version, Platform: Platform(stored.Platform), ServiceExpiresAt: stored.ServiceExpiresAt.UTC(), Connection: connectionView(connection, attempt), Attempt: attemptValue(attempt)}
		return ctx.Err()
	}, options)
	if err != nil {
		return ProductExecutionMaterial{}, productExecutionReadError(err)
	}
	return material, nil
}

func productServiceAllows(stored workbenchStoreRecord, purpose string, now time.Time) bool {
	if stored.ServiceStatus == nil {
		return false
	}
	switch purpose {
	case ProductPurposeShopifyDraftWrite, ProductPurposeShopifyDraftRead:
		if stored.Platform != string(PlatformShopify) {
			return false
		}
		fallthrough
	case ProductPurposeListingTarget, ProductPurposePlannedUpload:
		if stored.Platform == string(PlatformShopify) {
			switch ServiceStatus(*stored.ServiceStatus) {
			case ServiceStatusPendingActivation, ServiceStatusActive, ServiceStatusExpired:
				return true
			default:
				return false
			}
		}
	}
	return *stored.ServiceStatus == "active" && stored.ServiceStartedAt != nil && stored.ServiceExpiresAt != nil &&
		!now.Before(*stored.ServiceStartedAt) && now.Before(*stored.ServiceExpiresAt)
}

func productExecutionReadError(err error) error {
	if errors.Is(err, ErrNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return ErrDependencyUnavailable
}

// A regional consumer-order proof never grants product execution authority.
func (b ProductMerchantBinding) ValidTemuOrderApplication() bool {
	return b.Platform == PlatformTemu && b.Shopify == (ShopifyMerchantBinding{}) && (b.IdentityPartition == PartitionUS || b.IdentityPartition == PartitionGlobal) && (b.MerchantMode == MerchantLocal || b.MerchantMode == MerchantSemiManaged) && b.RegionID == 211 && b.Site == "temu-order-us" && b.ApplicationType == "" && b.Walmart == (WalmartMerchantBinding{}) && b.TikTok == (TikTokMerchantBinding{}) && authidentity.IsBoundedIdentifier(b.ApplicationID) && authidentity.IsBoundedIdentifier(b.ApplicationRevision) && strings.HasSuffix(b.ApplicationRevision, ":temu:"+string(b.IdentityPartition)+":manual_token:3:r2") && b.VerificationRevision == "temu-regional-order-identity-v2" && len(b.ScopesHash) == 64 && len(b.SupplierIdentityHash) == 64 && !b.CredentialExpiresAt.IsZero()
}

func (r *MemberScopedStoreRepository) ReadShopifyInventoryExecution(ctx context.Context, subject ProductExecutionSubject, storeID string, authorization ProductExecutionAuthorizer, now time.Time) (ProductExecutionMaterial, error) {
	if isNilDependency(authorization) {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	switch subject.Purpose {
	case ProductPurposeListingTarget, ProductPurposePlannedUpload, ProductPurposeShopifyDraftWrite, ProductPurposeShopifyDraftRead, ProductPurposeShopifyChannel, ProductPurposeShopifyDelivery, ProductPurposeShopifyRepair:
	default:
		return ProductExecutionMaterial{}, ErrNotFound
	}
	access := StoreMemberAccess{OrganizationID: subject.OrganizationID, ActorID: subject.ActorID, MemberID: subject.MemberID}
	return r.readOfficialMaterialFor(ctx, access, storeID, now, func(ctx context.Context) (ProductExecutionAuthorization, error) {
		return authorization.AuthorizeProductExecution(ctx, subject)
	}, false, subject.Purpose, true)
}

func confirmedInventoryPurpose(tx *gorm.DB, b ShopifyBinding, purpose string) bool {
	var pairs []ShopifyPairing
	err := tx.Select("state_digest").Where("organization_id=? AND store_id=? AND shop_key=? AND app_id=? AND generation=? AND state='confirmed'", b.OrganizationID, b.StoreID, b.ShopKey, b.AppID, b.Generation).Limit(2).Find(&pairs).Error
	if err != nil || len(pairs) != 1 || !pairs[0].InventoryConsent() {
		return false
	}
	switch purpose {
	case ProductPurposeShopifyDelivery, ProductPurposeShopifyRepair:
		return pairs[0].DeliveryConsent()
	case ProductPurposeShopifyChannel:
		return pairs[0].ChannelConsent()
	}
	return true
}
