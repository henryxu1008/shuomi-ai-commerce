package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

func StoppedPlanListingMessageID(scope aiworkbench.Scope, member, plan string, revision int64) string {
	return collection.StableID("chat-stopped-shopify-listing", scope.OrganizationID, scope.ActorID, member, plan, strconv.FormatInt(revision, 10))
}

// OpenStoppedPlanListing appends an explicit user action without starting the
// chat planner. The original reference and plan remain available as history.
func (s *Store) OpenStoppedPlanListing(ctx context.Context, scope aiworkbench.Scope, conversation, member string, expected ListingReferenceVersion, selection aiworkbench.MessageListingSelection) (aiworkbench.MessageListingBinding, error) {
	var out aiworkbench.MessageListingBinding
	if !validScope(scope) || !validKey(conversation) || member == "" || len(member) > 128 ||
		!selection.Valid() || selection.StoppedPlanID == "" || selection.StoppedPlanID != expected.Reference.PlanID ||
		selection.ItemID != expected.Reference.ItemID || selection.StoreID != expected.Reference.StoreID ||
		selection.SourceID != expected.Reference.SourceID || expected.Reference.Release != nil {
		return out, aiworkbench.ErrInvalid
	}
	id := StoppedPlanListingMessageID(scope, member, selection.StoppedPlanID, selection.StoppedPlanRevision)
	key := collection.StableID("chat-stopped-shopify-listing-binding", id)
	raw, err := json.Marshal(selection)
	if err != nil {
		return out, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, err := s.lockOwnIntakeConversation(tx, scope, conversation)
		if err != nil {
			return err
		}
		if row.BusinessScope == nil || row.BusinessScope.Kind != "general" {
			return aiworkbench.ErrNotFound
		}
		reference, err := loadListingReference(tx, scope, conversation, member, false)
		if err != nil {
			return err
		}
		if reference != expected {
			return aiworkbench.ErrRevisionMismatch
		}
		prior, err := readMessageListing(tx, scope, conversation, id, member)
		if err == nil {
			if prior.Selection != selection || prior.RequestKey != key {
				return aiworkbench.ErrIdempotencyConflict
			}
			out = prior
			return nil
		}
		if !errors.Is(err, aiworkbench.ErrNotFound) {
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		entry := messageRow{ID: id, OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID, ConversationID: conversation,
			Sequence: row.NextSequence, AuthorKind: string(aiworkbench.AuthorUser), Kind: "TEXT", Content: "按新版商品资料重新核对 Shopify 刊登", CreatedAt: now}
		insert := tx.Exec(`INSERT INTO ai_workbench.messages (id,organization_id,owner_user_id,conversation_id,sequence,author_kind,message_kind,content,created_at)
             VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, entry.ID, entry.OrganizationID, entry.OwnerUserID, entry.ConversationID, entry.Sequence, entry.AuthorKind, entry.Kind, entry.Content, entry.CreatedAt)
		if insert.Error != nil {
			return unavailable(insert.Error)
		}
		if insert.RowsAffected != 1 {
			return aiworkbench.ErrIdempotencyConflict
		}
		binding := tx.Exec(`INSERT INTO ai_workbench.message_listing_bindings (message_id,organization_id,owner_user_id,conversation_id,member_id,request_key,selection)
            VALUES (?,?,?,?,?,?,?::jsonb) ON CONFLICT DO NOTHING`, id, scope.OrganizationID, scope.ActorID, conversation, member, key, string(raw))
		if binding.Error != nil {
			return unavailable(binding.Error)
		}
		if binding.RowsAffected != 1 {
			return aiworkbench.ErrIdempotencyConflict
		}
		if err := tx.Model(&conversationRow{}).Where("id=? AND organization_id=? AND owner_user_id=?", conversation, scope.OrganizationID, scope.ActorID).
			Updates(map[string]any{"next_sequence": row.NextSequence + 1, "updated_at": now}).Error; err != nil {
			return err
		}
		out = aiworkbench.MessageListingBinding{MessageID: id, RequestKey: key, Selection: selection}
		return nil
	})
	return out, err
}
