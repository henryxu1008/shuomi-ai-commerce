package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

type messageListingRow struct {
	MessageID  string
	RequestKey string
	Selection  json.RawMessage
}

func (r messageListingRow) binding() (aiworkbench.MessageListingBinding, error) {
	result := aiworkbench.MessageListingBinding{MessageID: r.MessageID, RequestKey: r.RequestKey}
	if err := json.Unmarshal(r.Selection, &result.Selection); err != nil || !result.Selection.Valid() {
		return aiworkbench.MessageListingBinding{}, aiworkbench.ErrUnavailable
	}
	return result, nil
}

const messageListingScope = "organization_id=? AND owner_user_id=? AND conversation_id=? AND member_id=?"

func VerifyMessageListings(ctx context.Context, db *gorm.DB) error {
	var ready bool
	err := db.WithContext(ctx).Raw(`SELECT count(*)=2 AND COALESCE(bool_and(
		has_table_privilege(current_user,oid,'SELECT') AND has_table_privilege(current_user,oid,'INSERT') AND
		NOT has_any_column_privilege(current_user,oid,'UPDATE') AND
		NOT has_table_privilege(current_user,oid,'DELETE,TRUNCATE,REFERENCES,TRIGGER')),false)
		FROM pg_class WHERE relnamespace='ai_workbench'::regnamespace AND relkind='r' AND
		relname IN ('message_listing_bindings','message_listing_stages')`).Scan(&ready).Error
	if err != nil || !ready {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func (s *Store) BindMessageListing(ctx context.Context, scope aiworkbench.Scope, conversation, message, member, key string, selection aiworkbench.MessageListingSelection) (aiworkbench.MessageListingBinding, bool, error) {
	return s.BindMessageListingForGoal(ctx, scope, conversation, message, member, key, selection, nil)
}

type ListingGoalBindingGuard struct {
	Subject           aiworkbench.Subject
	Sources           []ProductGapSource
	ResearchAssistant string
	RecheckResearch   func() error
}

func (s *Store) BindMessageListingForGoal(ctx context.Context, scope aiworkbench.Scope, conversation, message, member, key string, selection aiworkbench.MessageListingSelection, guard *ListingGoalBindingGuard) (aiworkbench.MessageListingBinding, bool, error) {
	var result aiworkbench.MessageListingBinding
	if !validScope(scope) || !validKey(conversation) || !validKey(message) || !validKey(key) || member == "" || len(member) > 128 || !selection.Valid() {
		return result, false, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(selection)
	if err != nil {
		return result, false, unavailable(err)
	}
	created := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockMessageListingConversation(tx, scope, conversation); err != nil {
			return err
		}
		goal, found, err := optionalGoal(tx, scope, conversation, message, member)
		if err != nil {
			return err
		}
		if found != (guard != nil) || found && (goal.ItemID != selection.ItemID || goal.StoreID != selection.StoreID || guard.Subject.ID != selection.ItemID || guard.Subject.CatalogVersion != strconv.FormatUint(selection.ItemVersion, 10) || selection.SourceID != "" || selection.DraftReceiptID != "" || selection.TaskID != "") {
			return aiworkbench.ErrProposalStale
		}
		if found {
			assistant, candidate, err := researchListingOrigin(tx, scope, conversation, message, member)
			if err != nil {
				return err
			}
			if candidate {
				if assistant == "" || assistant != guard.ResearchAssistant || guard.RecheckResearch == nil {
					return aiworkbench.ErrNotFound
				}
				if err := guard.RecheckResearch(); err != nil {
					return err
				}
			} else if guard.ResearchAssistant != "" || guard.RecheckResearch != nil {
				return aiworkbench.ErrProposalStale
			}
			if err := s.matchProductGapSources(tx, scope, conversation, guard.Subject, guard.Sources); err != nil {
				return err
			}
		}
		var author struct{ AuthorKind string }
		err = tx.Table("ai_workbench.messages").Select("author_kind").
			Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND id=?", scope.OrganizationID, scope.ActorID, conversation, message).
			Take(&author).Error
		if err != nil {
			return missing(err)
		}
		if author.AuthorKind != string(aiworkbench.AuthorUser) {
			return aiworkbench.ErrNotFound
		}
		write := tx.Exec(`INSERT INTO ai_workbench.message_listing_bindings
			(message_id, organization_id, owner_user_id, conversation_id, member_id, request_key, selection)
			VALUES (?,?,?,?,?,?,?::jsonb) ON CONFLICT DO NOTHING`, message, scope.OrganizationID, scope.ActorID, conversation, member, key, string(raw))
		if write.Error != nil {
			return unavailable(write.Error)
		}
		if write.RowsAffected == 1 {
			// Only a new binding is subject to the origin rule. An existing
			// receipt remains replayable; denial rolls back this transaction.
			if selection.TaskID == "" {
				if err := checkManualListingOrigin(tx, scope, conversation, message); err != nil {
					return err
				}
			}
			if !found {
				blocked, err := protectedResearchOrigins(tx, scope, conversation, []string{message})
				if err != nil {
					return err
				}
				if blocked[message] {
					return aiworkbench.ErrProposalStale
				}
			}
			created = true
			result = aiworkbench.MessageListingBinding{MessageID: message, RequestKey: key, Selection: selection}
			return nil
		}
		prior, err := readMessageListing(tx, scope, conversation, message, member)
		if errors.Is(err, aiworkbench.ErrNotFound) {
			return aiworkbench.ErrIdempotencyConflict
		}
		if err != nil {
			return err
		}
		if prior.RequestKey != key || prior.Selection != selection {
			return aiworkbench.ErrIdempotencyConflict
		}
		result = prior
		return nil
	})
	return result, created && err == nil, err
}

// A new manual binding cannot reinterpret a stale or unapplied own-product
// title/description proposal as ordinary chat. Other fields, including
// Catalog-only selling points, do not grant or require listing provenance.
func checkManualListingOrigin(tx *gorm.DB, scope aiworkbench.Scope, conversation, message string) error {
	blocked, err := protectedListingOrigins(tx, scope, conversation, []string{message})
	if err != nil {
		return err
	}
	if blocked[message] {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

// The conversation page and transaction use the same exact source rule.
// Absence of a *visible* adopted result is not permission to bind manually.
func (s *Store) ProtectedListingOrigins(ctx context.Context, scope aiworkbench.Scope, conversation string, messages []string) (map[string]bool, error) {
	if !validScope(scope) || !validKey(conversation) || len(messages) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	tx := s.db.WithContext(ctx)
	blocked, err := protectedListingOrigins(tx, scope, conversation, messages)
	if err != nil {
		return nil, err
	}
	research, err := protectedResearchOrigins(tx, scope, conversation, messages)
	if err != nil {
		return nil, err
	}
	for id := range research {
		blocked[id] = true
	}
	return blocked, nil
}

func protectedListingOrigins(tx *gorm.DB, scope aiworkbench.Scope, conversation string, messages []string) (map[string]bool, error) {
	blocked := make(map[string]bool)
	if len(messages) == 0 {
		return blocked, nil
	}
	var parents []proposalRow
	err := tx.Table("ai_workbench.execution_proposals").Select("source_user_message_id,content_selection").
		Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND source_user_message_id IN ? AND kind=? AND context_kind='own_product'",
			scope.OrganizationID, scope.ActorID, conversation, messages, aiworkbench.ContentTaskKind).
		Find(&parents).Error
	if err != nil {
		return nil, unavailable(err)
	}
	for _, parent := range parents {
		fields := parent.ContentSelection
		if fields != nil && (fields.TitleOnly() || fields.DescriptionOnly()) {
			blocked[parent.SourceUserMessageID] = true
		}
	}
	return blocked, nil
}

func (s *Store) FreezeMessageListingStage(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, stage aiworkbench.MessageListingStage) (aiworkbench.MessageListingStage, bool, error) {
	if !validScope(scope) || !validKey(conversation) || !validKey(message) || member == "" || !stage.Valid() {
		return aiworkbench.MessageListingStage{}, false, aiworkbench.ErrInvalid
	}
	won := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockMessageListingConversation(tx, scope, conversation); err != nil {
			return err
		}
		if _, err := readMessageListing(tx, scope, conversation, message, member); err != nil {
			return err
		}
		if stage.Kind == aiworkbench.MessageListingDelivery {
			if ready, err := hasDeliveryStage(tx); err != nil || !ready {
				return aiworkbench.ErrUnavailable
			}
			var published bool
			if err := tx.Raw("SELECT EXISTS(SELECT FROM ai_workbench.message_listing_stages WHERE message_id=? AND kind='publish')", message).Row().Scan(&published); err != nil || published {
				return aiworkbench.ErrProposalStale
			}
		}
		write := tx.Exec(`INSERT INTO ai_workbench.message_listing_stages
			(message_id, organization_id, owner_user_id, kind, request_key, fingerprint, input)
			VALUES (?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`,
			message, scope.OrganizationID, scope.ActorID, stage.Kind, stage.Key, stage.Fingerprint, stage.Input)
		if write.Error != nil {
			return unavailable(write.Error)
		}
		if write.RowsAffected == 1 {
			won = true
			return nil
		}
		var frozen aiworkbench.MessageListingStage
		err := tx.Table("ai_workbench.message_listing_stages").Select("kind, request_key AS key, fingerprint, input").
			Where("message_id=? AND organization_id=? AND owner_user_id=? AND kind=?", message, scope.OrganizationID, scope.ActorID, stage.Kind).
			Take(&frozen).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return unavailable(err)
		}
		if frozen != stage {
			return aiworkbench.ErrIdempotencyConflict
		}
		return nil
	})
	if err != nil {
		return aiworkbench.MessageListingStage{}, false, err
	}
	return stage, won, nil
}

func (s *Store) MessageListingsPage(ctx context.Context, scope aiworkbench.Scope, conversation, member string, messages []string) (map[string]aiworkbench.MessageListingBinding, error) {
	result := make(map[string]aiworkbench.MessageListingBinding, len(messages))
	if !validScope(scope) || !validKey(conversation) || member == "" || len(messages) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	if len(messages) == 0 {
		return result, nil
	}
	for _, message := range messages {
		if !validKey(message) {
			return nil, aiworkbench.ErrInvalid
		}
	}
	db := s.db.WithContext(ctx)
	var rows []messageListingRow
	if err := db.Table("ai_workbench.message_listing_bindings").Select("message_id, request_key, selection").
		Where(messageListingScope, scope.OrganizationID, scope.ActorID, conversation, member).
		Where("message_id IN ?", messages).Find(&rows).Error; err != nil {
		return nil, unavailable(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		binding, err := row.binding()
		if err != nil {
			return nil, err
		}
		ids = append(ids, binding.MessageID)
		result[binding.MessageID] = binding
	}
	if len(ids) == 0 {
		return result, nil
	}
	var stages []struct {
		MessageID string
		aiworkbench.MessageListingStage
	}
	if err := db.Table("ai_workbench.message_listing_stages").Select("message_id, kind, request_key AS key, fingerprint, input").
		Where("organization_id=? AND owner_user_id=? AND message_id IN ?", scope.OrganizationID, scope.ActorID, ids).
		Order("kind").Find(&stages).Error; err != nil {
		return nil, unavailable(err)
	}
	for _, row := range stages {
		if !row.MessageListingStage.Valid() {
			return nil, aiworkbench.ErrUnavailable
		}
		binding := result[row.MessageID]
		binding.Stages = append(binding.Stages, row.MessageListingStage)
		result[row.MessageID] = binding
	}
	return result, nil
}

func (s *Store) lockMessageListingConversation(db *gorm.DB, scope aiworkbench.Scope, conversation string) error {
	row, err := s.lookupConversation(db, scope, conversation, true)
	if err != nil {
		return err
	}
	if row.Lifecycle != "ACTIVE" {
		return aiworkbench.ErrConversationArchived
	}
	return nil
}

func readMessageListing(db *gorm.DB, scope aiworkbench.Scope, conversation, message, member string) (aiworkbench.MessageListingBinding, error) {
	var row messageListingRow
	err := db.Table("ai_workbench.message_listing_bindings").Select("message_id, request_key, selection").
		Where(messageListingScope, scope.OrganizationID, scope.ActorID, conversation, member).
		Where("message_id=?", message).Take(&row).Error
	if err != nil {
		return aiworkbench.MessageListingBinding{}, missing(err)
	}
	return row.binding()
}

// MessageListingProposals reads proposals for the exact user messages shown.
func (s *Store) MessageListingProposals(ctx context.Context, scope aiworkbench.Scope, conversation string, messages []string) ([]aiworkbench.ExecutionProposal, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	if !validScope(scope) || !validKey(conversation) || len(messages) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	// At most one candidate PER original message, before filtering fields,
	// visibility or task state. A large unrelated group cannot hide a later row.
	var rows []proposalRow
	if err := s.db.WithContext(ctx).Raw(`WITH unique_source AS (
		SELECT source_user_message_id FROM ai_workbench.execution_proposals
		WHERE organization_id=? AND owner_user_id=? AND conversation_id=? AND source_user_message_id IN ?
		GROUP BY source_user_message_id HAVING COUNT(*)=1
	)
	SELECT p.* FROM ai_workbench.execution_proposals p
	JOIN unique_source u USING (source_user_message_id)
	JOIN ai_workbench.messages m ON m.id=p.source_user_message_id AND m.author_kind='USER' AND m.sequence=p.source_sequence
	JOIN ai_workbench.messages r ON r.id=p.assistant_message_id AND r.author_kind='ASSISTANT' AND r.sequence>m.sequence
	WHERE p.organization_id=? AND p.owner_user_id=? AND p.conversation_id=?`,
		scope.OrganizationID, scope.ActorID, conversation, messages, scope.OrganizationID, scope.ActorID, conversation).Find(&rows).Error; err != nil {
		return nil, unavailable(err)
	}
	result := make([]aiworkbench.ExecutionProposal, 0, len(rows))
	for _, row := range rows {
		if row.Digest != proposalDigest(row) {
			return nil, aiworkbench.ErrUnavailable
		}
		result = append(result, proposal(row))
	}
	return result, nil
}

func (s *Store) MessageDeliveryEnabled(ctx context.Context) bool {
	ok, err := hasDeliveryStage(s.db.WithContext(ctx))
	return err == nil && ok
}
