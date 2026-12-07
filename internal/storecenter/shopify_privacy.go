package storecenter

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const shopifyPrivacyReceiptsTable = "public.workbench_store_shopify_privacy_receipts"
const shopifyPrivacyDeadline = 30 * 24 * time.Hour

// InstallIsolatedShopifyPrivacySchemaTx is reserved for the product-only synthetic
// trial. The current Store installer does not provision this table or grant access.
func InstallIsolatedShopifyPrivacySchemaTx(ctx context.Context, tx *sql.Tx) error {
	if tx == nil {
		return errors.New("Shopify privacy receipts require an isolated Store owner transaction")
	}
	_, err := tx.ExecContext(ctx, `CREATE TABLE public.workbench_store_shopify_privacy_receipts (
 app_id VARCHAR(128) NOT NULL, topic VARCHAR(32) NOT NULL, event_digest CHAR(64) NOT NULL,
 shop_id VARCHAR(128), status VARCHAR(24) NOT NULL, received_at TIMESTAMPTZ NOT NULL,
 uninstalled_at TIMESTAMPTZ, uninstall_shop_key UUID, uninstall_generation BIGINT, uninstall_evidence_digest CHAR(64),
 PRIMARY KEY (app_id,topic,event_digest),
 CHECK (
   (topic IN ('customers/data_request','customers/redact') AND status='no_customer_data' AND shop_id IS NULL AND uninstalled_at IS NULL)
   OR (topic='shop/redact' AND status='pending_verification' AND shop_id IS NOT NULL)
 ),
 CHECK (
   (uninstalled_at IS NULL AND uninstall_shop_key IS NULL AND uninstall_generation IS NULL AND uninstall_evidence_digest IS NULL)
   OR (uninstalled_at IS NOT NULL AND uninstalled_at<=received_at AND uninstall_shop_key IS NOT NULL
       AND uninstall_generation IS NOT NULL AND uninstall_generation>0 AND uninstall_evidence_digest IS NOT NULL)
 )
)`)
	return err
}

// ReceiveIsolatedShopifyPrivacy persists only receipt state. A shop notification
// cannot identify an installation generation and therefore authorizes no cleanup.
func (r *MemberScopedStoreRepository) ReceiveIsolatedShopifyPrivacy(ctx context.Context, app, topic, eventID, shop string, received time.Time) error {
	if r == nil || !shopifyAppID.MatchString(app) || !shopifyNoticeID.MatchString(eventID) || received.IsZero() {
		return ErrNotFound
	}
	received = received.UTC().Truncate(time.Microsecond)
	status := "no_customer_data"
	switch topic {
	case "customers/data_request", "customers/redact":
		if shop != "" {
			return ErrNotFound
		}
	case "shop/redact":
		if !shopifyShopID.MatchString(shop) {
			return ErrNotFound
		}
		status = "pending_verification"
	default:
		return ErrNotFound
	}
	event := shopifyPrivacyDigest(app, topic, eventID)
	err := r.shopifyPrivacyDB(ctx).Transaction(func(tx *gorm.DB) error {
		insert := tx.Exec(`INSERT INTO public.workbench_store_shopify_privacy_receipts
			(app_id,topic,event_digest,shop_id,status,received_at,uninstalled_at)
			VALUES (?,?,?,NULLIF(?,''),?,?,NULL) ON CONFLICT (app_id,topic,event_digest) DO NOTHING`,
			app, topic, event, shop, status, received)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected > 0 || shop == "" {
			return nil
		}
		var prior string
		if err := tx.Raw(`SELECT shop_id FROM public.workbench_store_shopify_privacy_receipts
			WHERE app_id=? AND topic=? AND event_digest=?`, app, topic, event).Row().Scan(&prior); err != nil {
			return err
		}
		if prior != shop {
			return ErrVersionConflict
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrVersionConflict) {
		return ErrOfficialConnectionUnavailable
	}
	return err
}

// ShopifyPrivacyReceiptKey identifies one signed shop/redact receipt.
type ShopifyPrivacyReceiptKey struct {
	AppID, ShopID, EventID string
}

func (k ShopifyPrivacyReceiptKey) valid() bool {
	return shopifyAppID.MatchString(k.AppID) && shopifyShopID.MatchString(k.ShopID) && shopifyNoticeID.MatchString(k.EventID)
}

func (k ShopifyPrivacyReceiptKey) query(db *gorm.DB) *gorm.DB {
	return db.Table(shopifyPrivacyReceiptsTable).Where("app_id=? AND topic='shop/redact' AND event_digest=? AND shop_id=?",
		k.AppID, shopifyPrivacyDigest(k.AppID, "shop/redact", k.EventID), k.ShopID)
}

// IsolatedShopifyUninstallEvidence is supplied only by a synthetic trusted
// fixture. No webhook or runtime input can submit uninstall evidence here.
type IsolatedShopifyUninstallEvidence struct {
	ShopifyPrivacyReceiptKey
	InstallationID, SourceDigest string
	UninstalledAt                time.Time
}

// RecordIsolatedShopifyUninstallEvidence fixes the deadline input on the original
// receipt. It does not resolve the privacy request or change any authorization.
func (r *MemberScopedStoreRepository) RecordIsolatedShopifyUninstallEvidence(ctx context.Context, proof IsolatedShopifyUninstallEvidence) error {
	key := proof.ShopifyPrivacyReceiptKey
	if r == nil || !key.valid() || !shopifyInstallID.MatchString(proof.InstallationID) ||
		!shopifyDigest.MatchString(proof.SourceDigest) || proof.UninstalledAt.IsZero() {
		return ErrNotFound
	}
	uninstalled := proof.UninstalledAt.UTC().Truncate(time.Microsecond)
	fingerprint := shopifyPrivacyDigest(key.AppID, key.ShopID, key.EventID, proof.InstallationID, proof.SourceDigest, uninstalled.Format(time.RFC3339Nano))
	return r.shopifyPrivacyDB(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockShopifyLifecycle(tx, key.AppID, key.ShopID); err != nil {
			return err
		}
		shop, err := findShopifyShop(tx, key.AppID, key.ShopID)
		if err != nil {
			return err
		}
		var receipt shopifyPrivacyReceipt
		err = key.query(tx).Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("received_at, uninstalled_at, uninstall_evidence_digest").Take(&receipt).Error
		if err != nil {
			return shopifyPrivacyReadError(err)
		}
		if receipt.UninstallEvidenceDigest != nil {
			if *receipt.UninstallEvidenceDigest == fingerprint {
				return nil
			}
			return ErrVersionConflict
		}
		if shop.ShopKey == "" || uninstalled.After(receipt.ReceivedAt) {
			return ErrVersionConflict
		}
		// Include active generations so a local reauthorization cannot make an
		// older, revoked row look like the only match for this installation.
		var history []shopifyAuthorizationRow
		if err := tx.Where("organization_id=? AND shop_key=? AND installation_id=?", shop.OrganizationID, shop.ShopKey, proof.InstallationID).
			Limit(2).Find(&history).Error; err != nil {
			return ErrOfficialConnectionUnavailable
		}
		if len(history) != 1 || history[0].RevokedAt == nil || uninstalled.Before(history[0].ApprovedAt) {
			return ErrVersionConflict
		}
		update := key.query(tx).Updates(map[string]any{
			"uninstalled_at": uninstalled, "uninstall_shop_key": shop.ShopKey,
			"uninstall_generation": history[0].Generation, "uninstall_evidence_digest": fingerprint,
		})
		if update.Error != nil || update.RowsAffected != 1 {
			return ErrOfficialConnectionUnavailable
		}
		return nil
	})
}

type ShopifyPrivacyDeadlineState string

const (
	ShopifyPrivacyDeadlineNeedsVerification ShopifyPrivacyDeadlineState = "needs_verification"
	ShopifyPrivacyDeadlineUpcoming          ShopifyPrivacyDeadlineState = "upcoming"
	ShopifyPrivacyDeadlineOverdue           ShopifyPrivacyDeadlineState = "overdue"
)

type IsolatedShopifyPrivacyDeadline struct {
	ReceivedAt time.Time
	DueAt      *time.Time
	State      ShopifyPrivacyDeadlineState
}

// ReadIsolatedShopifyPrivacyDeadline reports timing only, without resolving the
// receipt or authorizing cleanup.
func (r *MemberScopedStoreRepository) ReadIsolatedShopifyPrivacyDeadline(ctx context.Context, key ShopifyPrivacyReceiptKey, now time.Time) (IsolatedShopifyPrivacyDeadline, error) {
	if r == nil || !key.valid() || now.IsZero() {
		return IsolatedShopifyPrivacyDeadline{}, ErrNotFound
	}
	var receipt shopifyPrivacyReceipt
	err := key.query(r.shopifyPrivacyDB(ctx)).Select("received_at, uninstalled_at").Take(&receipt).Error
	if err != nil {
		return IsolatedShopifyPrivacyDeadline{}, shopifyPrivacyReadError(err)
	}
	result := IsolatedShopifyPrivacyDeadline{ReceivedAt: receipt.ReceivedAt.UTC(), State: ShopifyPrivacyDeadlineNeedsVerification}
	if receipt.UninstalledAt != nil {
		due := receipt.UninstalledAt.UTC().Add(shopifyPrivacyDeadline)
		result.DueAt, result.State = &due, ShopifyPrivacyDeadlineUpcoming
		if !now.Before(due) {
			result.State = ShopifyPrivacyDeadlineOverdue
		}
	}
	return result, nil
}

type shopifyPrivacyReceipt struct {
	ReceivedAt              time.Time
	UninstalledAt           *time.Time
	UninstallEvidenceDigest *string
}

func (r *MemberScopedStoreRepository) shopifyPrivacyDB(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func shopifyPrivacyReadError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return ErrOfficialConnectionUnavailable
}

func shopifyPrivacyDigest(parts ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(digest[:])
}
