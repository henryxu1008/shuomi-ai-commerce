package assetpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const chatGalleryTable = "product_chat_gallery_deliveries"
const galleryPayloadMax = 24 << 10

type chatGalleryRow struct {
	TenantID       string             `gorm:"type:varchar(128);primaryKey;uniqueIndex:ux_chat_gallery_revision,priority:1"`
	ActionID       string             `gorm:"type:varchar(36);primaryKey"`
	ActorID        string             `gorm:"type:varchar(128);not null;uniqueIndex:ux_chat_gallery_revision,priority:2"`
	MemberID       string             `gorm:"type:varchar(128);not null;uniqueIndex:ux_chat_gallery_revision,priority:3"`
	ConversationID string             `gorm:"type:varchar(36);not null;uniqueIndex:ux_chat_gallery_revision,priority:4"`
	MessageID      string             `gorm:"type:varchar(36);not null;uniqueIndex:ux_chat_gallery_revision,priority:5"`
	Revision       int64              `gorm:"not null;uniqueIndex:ux_chat_gallery_revision,priority:6;check:chat_gallery_revision_positive,revision>0"`
	Fingerprint    string             `gorm:"type:char(64);not null"`
	State          asset.GalleryState `gorm:"type:varchar(24);not null;check:chat_gallery_state_valid,state IN ('pending','ready','quota_rejected','source_changed','closed') AND (state = 'pending' OR claimed)"`
	Claimed        bool               `gorm:"not null;default:false"`
	PayloadJSON    string             `gorm:"type:text;not null;check:chat_gallery_payload_limit,octet_length(payload_json)<=24576"`
}

func (chatGalleryRow) TableName() string { return chatGalleryTable }

type ChatGalleryRepository struct{ db *gorm.DB }

// This initializer is called explicitly by the Asset owner, never by startup.
func InstallChatGallerySchema(ctx context.Context, db *gorm.DB) error {
	if VerifySourceApprovalSchema(ctx, db) != nil {
		return asset.ErrRepositoryUnavailable
	}
	return db.WithContext(ctx).AutoMigrate(&chatGalleryRow{})
}
func NewChatGalleryRepository(ctx context.Context, db *gorm.DB) (*ChatGalleryRepository, error) {
	if VerifyChatGallerySchema(ctx, db) != nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	return &ChatGalleryRepository{db: db}, nil
}

func VerifyChatGallerySchema(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return asset.ErrRepositoryUnavailable
	}
	for _, c := range []string{"tenant_id", "action_id", "actor_id", "member_id", "conversation_id", "message_id", "revision", "fingerprint", "state", "claimed", "payload_json"} {
		if !db.WithContext(ctx).Migrator().HasColumn(chatGalleryTable, c) {
			return asset.ErrRepositoryUnavailable
		}
	}
	var ok bool
	const q = `SELECT EXISTS(SELECT 1 FROM pg_constraint c WHERE c.conrelid=to_regclass('public.product_chat_gallery_deliveries')
 AND c.contype='p' AND c.convalidated AND NOT c.condeferrable AND
 ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(number,position)
 JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=k.number ORDER BY k.position)=ARRAY['tenant_id','action_id'])
 AND (SELECT count(*)=3 FROM (VALUES
 ('chat_gallery_revision_positive','CHECK(revision>0)'),
 ('chat_gallery_payload_limit','CHECK(octet_length(payload_json)<=24576)'),
 ('chat_gallery_state_valid','CHECK((state::text=ANY(ARRAY[''pending''::charactervarying,''ready''::charactervarying,''quota_rejected''::charactervarying,''source_changed''::charactervarying,''closed''::charactervarying]::text[]))AND(state::text=''pending''::textORclaimed))')) e(name,definition)
 JOIN pg_constraint c ON c.conname=e.name
 WHERE c.conrelid=to_regclass('public.product_chat_gallery_deliveries') AND c.convalidated AND c.contype='c'
 AND regexp_replace(pg_get_constraintdef(c.oid,true),'[[:space:]]','','g')=e.definition)
 AND EXISTS(SELECT 1 FROM pg_index i WHERE i.indrelid=to_regclass('public.product_chat_gallery_deliveries')
 AND i.indexrelid=to_regclass('public.ux_chat_gallery_revision')
 AND i.indisunique AND i.indisready AND i.indisvalid AND i.indimmediate AND i.indpred IS NULL AND i.indexprs IS NULL AND i.indnkeyatts=6
 AND ARRAY(SELECT a.attname::text FROM unnest(i.indkey::smallint[]) WITH ORDINALITY k(number,position)
 JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=k.number WHERE k.position<=i.indnkeyatts ORDER BY k.position)
 =ARRAY['tenant_id','actor_id','member_id','conversation_id','message_id','revision'])`
	if db.WithContext(ctx).Raw(q).Scan(&ok).Error != nil || !ok {
		return asset.ErrRepositoryUnavailable
	}
	return nil
}
func chatGalleryQuery(db *gorm.DB, s asset.GalleryScope) *gorm.DB {
	return db.Model(&chatGalleryRow{}).Where("tenant_id=? AND actor_id=? AND member_id=? AND conversation_id=? AND message_id=?", s.TenantID, s.ActorID, s.MemberID, s.ConversationID, s.MessageID)
}
func decodeChatGallery(result error, row chatGalleryRow) (asset.GalleryRecord, error) {
	if errors.Is(result, gorm.ErrRecordNotFound) {
		return asset.GalleryRecord{}, asset.ErrGalleryNotFound
	}
	if result != nil {
		return asset.GalleryRecord{}, asset.ErrRepositoryUnavailable
	}
	var g asset.GalleryRecord
	if len(row.PayloadJSON) > galleryPayloadMax || json.Unmarshal([]byte(row.PayloadJSON), &g) != nil || !g.Valid() ||
		g.State != asset.GalleryPending || g.Claimed || g.Fingerprint != row.Fingerprint || g.ActionID != row.ActionID || g.Revision != row.Revision ||
		g.Source.Scope != (asset.GalleryScope{TenantID: row.TenantID, ActorID: row.ActorID, MemberID: row.MemberID, ConversationID: row.ConversationID, MessageID: row.MessageID}) {
		return asset.GalleryRecord{}, asset.ErrRepositoryUnavailable
	}
	g.State, g.Claimed = row.State, row.Claimed
	if !g.Valid() {
		return asset.GalleryRecord{}, asset.ErrRepositoryUnavailable
	}
	return g, nil
}
func (r *ChatGalleryRepository) ReadGalleryAction(ctx context.Context, scope asset.GalleryScope, action string) (asset.GalleryRecord, error) {
	var row chatGalleryRow
	err := chatGalleryQuery(r.db.WithContext(ctx), scope).Where("action_id=?", action).Take(&row).Error
	return decodeChatGallery(err, row)
}
func (r *ChatGalleryRepository) ReadGalleryHead(ctx context.Context, scope asset.GalleryScope) (asset.GalleryRecord, error) {
	var row chatGalleryRow
	err := chatGalleryQuery(r.db.WithContext(ctx), scope).Order("revision DESC").Take(&row).Error
	return decodeChatGallery(err, row)
}
func (r *ChatGalleryRepository) BeginGallery(ctx context.Context, g asset.GalleryRecord, expected int64) (asset.GalleryRecord, error) {
	if !g.Valid() || g.Claimed || g.State != asset.GalleryPending || expected < 0 {
		return asset.GalleryRecord{}, asset.ErrGalleryInput
	}
	payload, err := json.Marshal(g)
	if err != nil || len(payload) > galleryPayloadMax {
		return asset.GalleryRecord{}, asset.ErrGalleryInput
	}
	scope := g.Source.Scope
	row := chatGalleryRow{scope.TenantID, g.ActionID, scope.ActorID, scope.MemberID, scope.ConversationID, scope.MessageID, g.Revision, g.Fingerprint, g.State, false, string(payload)}
	var saved asset.GalleryRecord
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lockKey := strings.Join([]string{"product-chat-gallery-v1", scope.TenantID, scope.ActorID, scope.MemberID, scope.ConversationID, scope.MessageID}, "\x1f")
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", lockKey).Error; err != nil {
			return asset.ErrRepositoryUnavailable
		}
		scoped := &ChatGalleryRepository{db: tx}
		previous, err := scoped.ReadGalleryAction(ctx, scope, g.ActionID)
		if err == nil {
			if previous.Fingerprint != g.Fingerprint {
				return asset.ErrGalleryChanged
			}
			saved = previous
			return nil
		}
		if !errors.Is(err, asset.ErrGalleryNotFound) {
			return err
		}
		head, err := scoped.ReadGalleryHead(ctx, scope)
		if err != nil && !errors.Is(err, asset.ErrGalleryNotFound) {
			return err
		}
		parent := head.ActionID
		if head.State == asset.GalleryQuotaRejected || head.State == asset.GallerySourceChanged || head.State == asset.GalleryClosed {
			parent = head.ParentActionID
		}
		if head.Revision != expected || head.State == asset.GalleryPending || g.ParentActionID != parent || g.Revision != expected+1 {
			return asset.ErrGalleryChanged
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if result.Error != nil {
			return asset.ErrRepositoryUnavailable
		}
		if result.RowsAffected != 1 {
			return asset.ErrGalleryChanged
		}
		saved = g
		return nil
	})
	if err != nil {
		return asset.GalleryRecord{}, err
	}
	return saved, nil
}
func (r *ChatGalleryRepository) ClaimGallery(ctx context.Context, g asset.GalleryRecord) (bool, error) {
	if !g.Valid() || g.Claimed || g.State != asset.GalleryPending {
		return false, asset.ErrGalleryInput
	}
	result := chatGalleryQuery(r.db.WithContext(ctx), g.Source.Scope).Where("action_id=? AND fingerprint=? AND state=? AND NOT claimed", g.ActionID, g.Fingerprint, asset.GalleryPending).UpdateColumn("claimed", true)
	if result.Error != nil {
		return false, asset.ErrRepositoryUnavailable
	}
	return result.RowsAffected == 1, nil
}
func (r *ChatGalleryRepository) ChangeGalleryState(ctx context.Context, g asset.GalleryRecord, want asset.GalleryState) (asset.GalleryRecord, error) {
	if !g.Valid() || !g.Claimed || g.State != asset.GalleryPending || want != asset.GalleryReady && want != asset.GalleryQuotaRejected && want != asset.GallerySourceChanged && want != asset.GalleryClosed {
		return asset.GalleryRecord{}, asset.ErrGalleryInput
	}
	if result := chatGalleryQuery(r.db.WithContext(ctx), g.Source.Scope).Where("action_id=? AND fingerprint=? AND state=? AND claimed", g.ActionID, g.Fingerprint, asset.GalleryPending).UpdateColumn("state", want); result.Error != nil {
		return asset.GalleryRecord{}, asset.ErrRepositoryUnavailable
	}
	current, err := r.ReadGalleryAction(ctx, g.Source.Scope, g.ActionID)
	if err != nil {
		return asset.GalleryRecord{}, err
	}
	if current.Fingerprint != g.Fingerprint || current.State != want {
		return asset.GalleryRecord{}, asset.ErrGalleryChanged
	}
	return current, nil
}
