package storecenter

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ShopifyMediaTrialWindow carries the existing isolated media trial's time
// limit. It does not change or persist the Store's paid service status.
type ShopifyMediaTrialWindow struct {
	Subject   ProductExecutionSubject
	Binding   ShopifyBinding
	StartsAt  time.Time
	ExpiresAt time.Time
}

func (w ShopifyMediaTrialWindow) active(now time.Time) bool {
	return w.Subject.OrganizationID == w.Binding.OrganizationID && w.Subject.Purpose == ProductPurposePublish &&
		!w.StartsAt.IsZero() && !now.Before(w.StartsAt) && now.Before(w.ExpiresAt) &&
		w.ExpiresAt.Sub(w.StartsAt) <= 24*time.Hour
}

// VerifyShopifyMediaTrialStartup verifies one stable snapshot before the
// caller opens the Product initializer. Pairing evidence is not live access.
func VerifyShopifyMediaTrialStartup(ctx context.Context, db *gorm.DB, window ShopifyMediaTrialWindow, now time.Time) error {
	if ctx == nil || db == nil || !window.active(now) {
		return ErrNotFound
	}
	store := &MemberScopedStoreRepository{db: db, shopifyLifecycle: true}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := store.readShopifyMediaTrialMaterial(tx, window, nil); err != nil {
			return err
		}
		binding := window.Binding
		var confirmed int64
		if err := tx.Model(&ShopifyPairing{}).
			Where("organization_id=? AND store_id=? AND shop_key=? AND generation=? AND app_id=? AND actor_id=? AND member_id=? AND state=?",
				binding.OrganizationID, binding.StoreID, binding.ShopKey, binding.Generation, binding.AppID,
				window.Subject.ActorID, window.Subject.MemberID, "confirmed").Count(&confirmed).Error; err != nil {
			return err
		}
		if confirmed == 0 {
			return ErrNotFound
		}
		return ctx.Err()
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

type shopifyMediaTrialReader struct {
	stores *MemberScopedStoreRepository
	window ShopifyMediaTrialWindow
}

// ShopifyMediaTrialReader is injected only into the fixed media routes. Other
// consumers continue to use the regular paid-service material reader.
func (r *MemberScopedStoreRepository) ShopifyMediaTrialReader(window ShopifyMediaTrialWindow) ProductExecutionReader {
	return shopifyMediaTrialReader{stores: r, window: window}
}

func (r shopifyMediaTrialReader) ReadProductExecution(ctx context.Context, subject ProductExecutionSubject, storeID string, authorization ProductExecutionAuthorizer, now time.Time) (ProductExecutionMaterial, error) {
	w := r.window
	if ctx == nil || r.stores == nil || !r.stores.shopifyLifecycle || isNilDependency(authorization) ||
		subject != w.Subject || storeID != w.Binding.StoreID || !w.active(now) {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	approved, err := authorization.AuthorizeProductExecution(ctx, subject)
	if err != nil {
		return ProductExecutionMaterial{}, productExecutionReadError(err)
	}
	access := approved.Access
	if !approved.Allowed || !access.CanWrite || access.OrganizationID != subject.OrganizationID ||
		access.ActorID != subject.ActorID || access.MemberID != subject.MemberID {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	var material ProductExecutionMaterial
	err = r.stores.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var readErr error
		material, readErr = r.stores.readShopifyMediaTrialMaterial(tx, w, &access)
		return readErr
	})
	if err != nil {
		return ProductExecutionMaterial{}, productExecutionReadError(err)
	}
	return material, nil
}

func (r *MemberScopedStoreRepository) readShopifyMediaTrialMaterial(tx *gorm.DB, window ShopifyMediaTrialWindow, liveAccess *StoreMemberAccess) (ProductExecutionMaterial, error) {
	expected := window.Binding
	query := tx.Where("organization_id=? AND id=? AND platform=? AND deleted_at IS NULL", expected.OrganizationID, expected.StoreID, PlatformShopify)
	if liveAccess != nil {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var stored workbenchStoreRecord
	if err := query.Take(&stored).Error; err != nil {
		return ProductExecutionMaterial{}, err
	}
	if stored.RecordStatus != string(RecordStatusActive) || stored.ServiceStatus == nil ||
		*stored.ServiceStatus != string(ServiceStatusPendingActivation) || stored.ServiceStartedAt != nil ||
		stored.ServiceExpiresAt != nil || stored.ConnectionRef != expected.ShopKey {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	if liveAccess != nil {
		if err := requireMemberGrant(tx, *liveAccess, expected.StoreID); err != nil {
			return ProductExecutionMaterial{}, err
		}
	}
	var charges int64
	if err := tx.Model(&storeServiceChargeRow{}).Where("organization_id=? AND store_id=? AND state IN ?", expected.OrganizationID, expected.StoreID,
		[]string{"admitted", "bound", "succeeded"}).Count(&charges).Error; err != nil {
		return ProductExecutionMaterial{}, err
	}
	if charges != 0 {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	actual, err := r.readShopifyBinding(tx, expected.OrganizationID, expected.StoreID, expected.ShopKey)
	if err != nil {
		return ProductExecutionMaterial{}, err
	}
	// The current installation's currency belongs to Store, not the manifest.
	expected.Currency = actual.Currency
	if actual != expected || !actual.ShopifyInstallation.valid() {
		return ProductExecutionMaterial{}, ErrNotFound
	}
	return ProductExecutionMaterial{StoreVersion: stored.Version, Platform: PlatformShopify, ServiceExpiresAt: window.ExpiresAt.UTC(), Shopify: &actual}, nil
}
