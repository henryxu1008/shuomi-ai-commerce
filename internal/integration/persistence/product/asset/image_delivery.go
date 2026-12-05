package assetpersistence

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const deliveryTable = "product_image_deliveries"

type deliveryRow struct {
	TenantID    string              `gorm:"type:varchar(128);primaryKey"`
	ActionID    string              `gorm:"type:varchar(36);primaryKey"`
	ActorID     string              `gorm:"type:varchar(128);not null"`
	MemberID    string              `gorm:"type:varchar(128);not null"`
	ProductKey  string              `gorm:"type:varchar(128);not null"`
	RequestHash string              `gorm:"type:char(64);not null"`
	Fingerprint string              `gorm:"type:char(64);not null"`
	State       asset.DeliveryState `gorm:"type:varchar(24);not null;check:product_image_deliveries_state,state IN ('pending','ready','quota_rejected','closing','closed')"`
	PayloadJSON string              `gorm:"type:text;not null;check:product_image_deliveries_payload,octet_length(payload_json)<=24576"`
}

func (deliveryRow) TableName() string { return deliveryTable }

type ImageDeliveryRepository struct{ db *gorm.DB }

func NewImageDeliveryRepository(ctx context.Context, db *gorm.DB) (*ImageDeliveryRepository, error) {
	if VerifyImageDeliverySchema(ctx, db) != nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	return &ImageDeliveryRepository{db}, nil
}

func InstallImageDeliverySchema(ctx context.Context, db *gorm.DB) error {
	if VerifySourceApprovalSchema(ctx, db) != nil {
		return asset.ErrRepositoryUnavailable
	}
	return db.WithContext(ctx).AutoMigrate(&deliveryRow{})
}

func VerifyImageDeliverySchema(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return asset.ErrRepositoryUnavailable
	}
	var valid bool
	const query = `SELECT EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conrelid=to_regclass('public.product_image_deliveries')
 AND c.contype='p' AND c.convalidated AND NOT c.condeferrable AND
 ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(number,position)
 JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.number ORDER BY k.position)=ARRAY['tenant_id','action_id'])
 AND (SELECT count(*)=2 FROM pg_constraint WHERE conrelid=to_regclass('public.product_image_deliveries')
 AND convalidated AND contype='c' AND conname IN ('product_image_deliveries_state','product_image_deliveries_payload'))`
	if db.WithContext(ctx).Raw(query).Scan(&valid).Error != nil || !valid {
		return asset.ErrRepositoryUnavailable
	}
	for _, column := range []string{"tenant_id", "action_id", "actor_id", "member_id", "product_key", "request_hash", "fingerprint", "state", "payload_json"} {
		if !db.WithContext(ctx).Migrator().HasColumn(deliveryTable, column) {
			return asset.ErrRepositoryUnavailable
		}
	}
	return nil
}

func (r *ImageDeliveryRepository) ReadDelivery(ctx context.Context, tenant, action string) (asset.DeliveryRecord, error) {
	var row deliveryRow
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND action_id = ?", tenant, action).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return asset.DeliveryRecord{}, asset.ErrDeliveryNotFound
	}
	if err != nil {
		return asset.DeliveryRecord{}, asset.ErrRepositoryUnavailable
	}
	var payload asset.DeliveryPayload
	if len(row.PayloadJSON) > asset.ImageDeliveryPayloadLimit || json.Unmarshal([]byte(row.PayloadJSON), &payload) != nil || !payload.Valid() {
		return asset.DeliveryRecord{}, asset.ErrRepositoryUnavailable
	}
	return asset.DeliveryRecord{
		TenantID: row.TenantID, ActionID: row.ActionID, ActorID: row.ActorID, MemberID: row.MemberID,
		ProductKey: row.ProductKey, RequestHash: row.RequestHash, Fingerprint: row.Fingerprint, State: row.State,
		Selection: payload.Selection, Manifest: payload.Manifest,
	}, nil
}

func (r *ImageDeliveryRepository) BeginDelivery(ctx context.Context, record asset.DeliveryRecord) (asset.DeliveryRecord, error) {
	if record.State != asset.DeliveryPending {
		return asset.DeliveryRecord{}, asset.ErrDeliveryInput
	}
	payload := asset.DeliveryPayload{Selection: record.Selection, Manifest: record.Manifest}
	if !payload.Valid() {
		return asset.DeliveryRecord{}, asset.ErrDeliveryInput
	}
	data, err := json.Marshal(payload)
	if err != nil || len(data) > asset.ImageDeliveryPayloadLimit {
		return asset.DeliveryRecord{}, asset.ErrDeliveryInput
	}
	row := deliveryRow{record.TenantID, record.ActionID, record.ActorID, record.MemberID, record.ProductKey, record.RequestHash, record.Fingerprint, record.State, string(data)}
	err = r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "action_id"}}, DoNothing: true}).Create(&row).Error
	if err != nil {
		return asset.DeliveryRecord{}, asset.ErrRepositoryUnavailable
	}
	return r.ReadDelivery(ctx, record.TenantID, record.ActionID)
}

func (r *ImageDeliveryRepository) ChangeDeliveryState(ctx context.Context, record asset.DeliveryRecord, to asset.DeliveryState) (asset.DeliveryRecord, error) {
	var from []asset.DeliveryState
	switch to {
	case asset.DeliveryPending:
		from = []asset.DeliveryState{asset.DeliveryClosing}
	case asset.DeliveryClosing, asset.DeliveryQuotaRejected:
		from = []asset.DeliveryState{asset.DeliveryPending}
	case asset.DeliveryClosed:
		from = []asset.DeliveryState{asset.DeliveryClosing}
	case asset.DeliveryReady:
		from = []asset.DeliveryState{asset.DeliveryPending, asset.DeliveryClosing}
	default:
		return asset.DeliveryRecord{}, asset.ErrDeliveryInput
	}
	err := r.db.WithContext(ctx).Model(&deliveryRow{}).Where("tenant_id = ? AND action_id = ? AND fingerprint = ? AND state IN ?", record.TenantID, record.ActionID, record.Fingerprint, from).Update("state", to).Error
	if err != nil {
		return asset.DeliveryRecord{}, asset.ErrRepositoryUnavailable
	}
	current, err := r.ReadDelivery(ctx, record.TenantID, record.ActionID)
	if err == nil && current.Fingerprint != record.Fingerprint {
		return asset.DeliveryRecord{}, asset.ErrApprovalConflict
	}
	return current, err
}
