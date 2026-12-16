package aiworkbenchpersistence

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxOwnIntakeBytes = 2359296

type OwnIntakeRecord struct {
	Key       string
	InputHash string
	Input     string
}

func (s *Store) OpenOwnIntake(ctx context.Context, scope aiworkbench.Scope, conversation, message string) error {
	if !validScope(scope) || !validKey(conversation) || !validKey(message) {
		return aiworkbench.ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := s.lockOwnIntakeConversation(tx, scope, conversation)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		entry := messageRow{ID: message, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
			ConversationID: conversation, Sequence: row.NextSequence, AuthorKind: string(aiworkbench.AuthorUser),
			Kind: aiworkbench.OwnIntakeMessageKind, Content: aiworkbench.OwnIntakeMessageContent, CreatedAt: now}
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&entry)
		if insert.Error != nil {
			return unavailable(insert.Error)
		}
		if insert.RowsAffected == 0 {
			if err := verifyOwnIntakeMessage(tx, scope, conversation, message); errors.Is(err, aiworkbench.ErrNotFound) {
				return aiworkbench.ErrIdempotencyConflict
			} else {
				return err
			}
		}
		return tx.Model(&conversationRow{}).
			Where("id=? AND organization_id=? AND owner_user_id=?", conversation, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"next_sequence": row.NextSequence + 1, "updated_at": now}).Error
	})
}

func (s *Store) lockOwnIntakeConversation(tx *gorm.DB, scope aiworkbench.Scope, conversation string) (conversationRow, error) {
	row, err := s.lookupConversation(tx, scope, conversation, true)
	if err != nil {
		return row, err
	}
	if row.BusinessScope != nil && row.BusinessScope.Kind != "general" {
		return row, aiworkbench.ErrNotFound
	}
	if row.Lifecycle != "ACTIVE" {
		return row, aiworkbench.ErrConversationArchived
	}
	return row, nil
}

func verifyOwnIntakeMessage(db *gorm.DB, scope aiworkbench.Scope, conversation, message string) error {
	var row messageRow
	err := db.Select("id").Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND id=? AND message_kind=?",
		scope.OrganizationID, scope.ActorID, conversation, message, aiworkbench.OwnIntakeMessageKind).Take(&row).Error
	if err != nil {
		return missing(err)
	}
	return nil
}

func (s *Store) IsOwnIntakeMessage(ctx context.Context, scope aiworkbench.Scope, conversation, message string) (bool, error) {
	err := verifyOwnIntakeMessage(s.db.WithContext(ctx), scope, conversation, message)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) ReadOwnIntake(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) (*OwnIntakeRecord, error) {
	if !validScope(scope) || !validKey(conversation) || !validKey(message) || member == "" || len(member) > 128 {
		return nil, aiworkbench.ErrInvalid
	}
	db := s.db.WithContext(ctx)
	if err := verifyOwnIntakeMessage(db, scope, conversation, message); err != nil {
		return nil, err
	}
	return readOwnIntakeRecord(db, scope, conversation, message, member)
}

func readOwnIntakeRecord(db *gorm.DB, scope aiworkbench.Scope, conversation, message, member string) (*OwnIntakeRecord, error) {
	var row struct {
		OwnIntakeRecord
		MemberID string
	}
	loaded := db.Raw(`SELECT request_key AS key,input_hash,input,member_id FROM ai_workbench.message_own_product_intakes
		WHERE organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=?`,
		scope.OrganizationID, scope.ActorID, conversation, message).Scan(&row)
	if loaded.Error != nil {
		return nil, unavailable(loaded.Error)
	}
	if loaded.RowsAffected == 0 {
		return nil, nil
	}
	if row.MemberID != member {
		return nil, aiworkbench.ErrNotFound
	}
	return &row.OwnIntakeRecord, nil
}

func (s *Store) FreezeOwnIntake(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, next OwnIntakeRecord) (OwnIntakeRecord, bool, error) {
	return s.FreezeOwnIntakeRevision(ctx, scope, conversation, message, member, next, 0)
}

func (s *Store) FreezeOwnIntakeRevision(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, next OwnIntakeRecord, expected int64) (OwnIntakeRecord, bool, error) {
	hash, err := hex.DecodeString(next.InputHash)
	if !validScope(scope) || !validKey(conversation) || !validKey(message) || !validKey(next.Key) ||
		member == "" || len(member) > 128 || err != nil || len(hash) != 32 ||
		len(next.Input) < 2 || len(next.Input) > MaxOwnIntakeBytes || next.Input[0] != '{' || !json.Valid([]byte(next.Input)) {
		return OwnIntakeRecord{}, false, aiworkbench.ErrInvalid
	}
	var result OwnIntakeRecord
	var won bool
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.lockOwnIntakeConversation(tx, scope, conversation); err != nil {
			return err
		}
		if err := verifyOwnIntakeMessage(tx, scope, conversation, message); err != nil {
			return err
		}
		prior, err := readOwnIntakeRecord(tx, scope, conversation, message, member)
		if err != nil {
			return err
		}
		if prior != nil {
			if *prior != next {
				return aiworkbench.ErrIdempotencyConflict
			}
			result = *prior
			return nil
		}
		if err := checkDraftFreeze(tx, OwnDraftCard{scope, conversation, message, member}, expected, next.InputHash); err != nil {
			return err
		}
		insert := tx.Exec(`INSERT INTO ai_workbench.message_own_product_intakes
			(message_id,organization_id,owner_user_id,conversation_id,member_id,request_key,input_hash,input,created_at)
			VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, message, scope.OrganizationID, scope.ActorID,
			conversation, member, next.Key, next.InputHash, next.Input, time.Now().UTC())
		if insert.Error != nil {
			return unavailable(insert.Error)
		}
		if insert.RowsAffected == 1 {
			result, won = next, true
			return nil
		}
		return aiworkbench.ErrIdempotencyConflict
	})
	return result, won && err == nil, err
}

func installOwnIntakeTable(db *gorm.DB) error {
	raw, err := schemaFiles.ReadFile("own_intake.sql")
	if err != nil {
		return err
	}
	return db.Exec(string(raw)).Error
}

func VerifyOwnIntakes(ctx context.Context, db *gorm.DB) error {
	var ready bool
	err := db.WithContext(ctx).Raw(`SELECT COALESCE(bool_and(
		has_table_privilege(current_user,oid,'SELECT') AND has_table_privilege(current_user,oid,'INSERT') AND
		NOT has_any_column_privilege(current_user,oid,'UPDATE') AND
		NOT has_table_privilege(current_user,oid,'DELETE,TRUNCATE,REFERENCES,TRIGGER')),false)
		FROM pg_class WHERE oid=to_regclass('ai_workbench.message_own_product_intakes') AND relkind='r'`).Scan(&ready).Error
	if err != nil || !ready || !ownsIntakeMessageChecks(db.WithContext(ctx), true) {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
