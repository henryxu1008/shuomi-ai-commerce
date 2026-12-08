package aiworkbenchpersistence

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

type ListingReferenceVersion struct {
	Reference aiworkbench.ListingReference `json:"reference"`
	Revision  int64                        `json:"revision"`
}

type ownedListingReference struct {
	ListingReferenceVersion
	MemberID string `json:"memberId"`
}

func VerifyListingReference(ctx context.Context, db *gorm.DB) error {
	var exists bool
	err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT FROM pg_attribute a
		WHERE a.attrelid='ai_workbench.conversations'::regclass AND a.attname='listing_reference'
		AND a.atttypid='jsonb'::regtype AND NOT a.attisdropped
		AND has_column_privilege(current_user,a.attrelid,a.attnum,'UPDATE'))`).Scan(&exists).Error
	if err != nil || !exists {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func (s *Store) ReadListingReference(ctx context.Context, owner aiworkbench.Scope, conversation, member string) (ListingReferenceVersion, error) {
	return loadListingReference(s.db.WithContext(ctx), owner, conversation, member, false)
}

func (s *Store) SaveListingReference(ctx context.Context, owner aiworkbench.Scope, conversation, member string, expected int64, next aiworkbench.ListingReference) (ListingReferenceVersion, error) {
	var result ListingReferenceVersion
	if expected < 0 || expected >= 1<<31 || !next.Valid() {
		return result, aiworkbench.ErrInvalid
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		prior, err := loadListingReference(tx, owner, conversation, member, true)
		if err != nil {
			return err
		}
		if prior.Revision != expected {
			return aiworkbench.ErrRevisionMismatch
		}
		result = ListingReferenceVersion{Reference: next, Revision: expected + 1}
		raw, err := json.Marshal(ownedListingReference{ListingReferenceVersion: result, MemberID: member})
		if err != nil {
			return aiworkbench.ErrInvalid
		}
		return tx.Model(&conversationRow{}).Where("id=? AND organization_id=? AND owner_user_id=?", conversation, owner.OrganizationID, owner.ActorID).
			UpdateColumn("listing_reference", gorm.Expr("?::jsonb", string(raw))).Error
	})
	return result, err
}

func loadListingReference(db *gorm.DB, owner aiworkbench.Scope, conversation, member string, lock bool) (ListingReferenceVersion, error) {
	var empty ListingReferenceVersion
	row, err := (&Store{db: db}).lookupConversation(db, owner, conversation, lock)
	if err != nil {
		return empty, err
	}
	if lock && row.Lifecycle != "ACTIVE" {
		return empty, aiworkbench.ErrConversationArchived
	}
	var value struct{ Data json.RawMessage }
	err = db.Model(&conversationRow{}).Select("listing_reference AS data").
		Where("id=? AND organization_id=? AND owner_user_id=?", conversation, owner.OrganizationID, owner.ActorID).Take(&value).Error
	if err != nil {
		return empty, aiworkbench.ErrUnavailable
	}
	if len(value.Data) == 0 {
		return empty, nil
	}
	var owned ownedListingReference
	if json.Unmarshal(value.Data, &owned) != nil || !owned.Reference.Valid() || owned.Revision <= 0 {
		return empty, aiworkbench.ErrUnavailable
	}
	if member == "" || member != owned.MemberID {
		return empty, aiworkbench.ErrNotFound
	}
	return owned.ListingReferenceVersion, nil
}
