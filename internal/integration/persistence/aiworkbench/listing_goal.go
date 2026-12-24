package aiworkbenchpersistence

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// This is an immutable target choice, not a plan or an authority to execute.
type ListingGoal struct {
	MessageID  string
	ItemID     string
	StoreID    string
	RequestKey string
}

func (s *Store) WithListingGoalGuard(prepare func(context.Context, aiworkbench.Scope, string, string, string) error) *Store {
	copy := *s
	copy.prepareGoalGap = prepare
	return &copy
}

const goalTable = "ai_workbench.message_listing_goal_selections"

func goalRows(tx *gorm.DB, scope aiworkbench.Scope, conversation, member string) *gorm.DB {
	return tx.Table(goalTable).Where(messageListingScope, scope.OrganizationID, scope.ActorID, conversation, member)
}

func readGoal(tx *gorm.DB, scope aiworkbench.Scope, conversation, message, member string) (ListingGoal, bool, error) {
	var g ListingGoal
	err := goalRows(tx, scope, conversation, member).Where("message_id=?", message).Take(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ListingGoal{}, false, nil
	}
	if err != nil {
		return ListingGoal{}, false, unavailable(err)
	}
	return g, true, nil
}

// Old installations do not need the optional goal relation. If installed,
// failures (including permissions) must never downgrade a goal to a manual bind.
func optionalGoal(tx *gorm.DB, scope aiworkbench.Scope, conversation, message, member string) (ListingGoal, bool, error) {
	var table struct{ Installed, Readable bool }
	if err := tx.Raw(`SELECT oid IS NOT NULL AS installed, coalesce(has_table_privilege(current_user,oid,'SELECT'),false) AS readable FROM (SELECT to_regclass(?) AS oid) t`, goalTable).Scan(&table).Error; err != nil {
		return ListingGoal{}, false, unavailable(err)
	}
	if !table.Installed {
		return ListingGoal{}, false, nil
	}
	if !table.Readable {
		// Legacy runtime on a migrated DB: only an exact structured plain
		// USER source could have a goal. Keep unrelated old binds working;
		// never downgrade a possible goal because its optional table is hidden.
		var candidates []struct{ MemberID string }
		err := tx.Model(&commandRow{}).Select("member_id").Where("organization_id=? AND actor_id=? AND conversation_id=? AND user_message_id=? AND operation=? AND work_scope->>'plain_reply'=?",
			scope.OrganizationID, scope.ActorID, conversation, message, messageOperation, aiworkbench.PlainReplyVersion).Limit(2).Find(&candidates).Error
		if err != nil {
			return ListingGoal{}, false, unavailable(err)
		}
		if len(candidates) == 0 {
			return ListingGoal{}, false, nil
		}
		if len(candidates) == 1 && candidates[0].MemberID == member {
			var pairs []plainPair
			if err := plainPairs(tx, scope, conversation, member).Where("c.user_message_id=?", message).Limit(1).Scan(&pairs).Error; err != nil {
				return ListingGoal{}, false, unavailable(err)
			}
			if len(pairs) == 1 {
				if _, h, err := pairs[0].verified(); err == nil && !h.Listing && pairs[0].ReplyText != aiworkbench.CommerceGoalContent {
					return ListingGoal{}, false, nil
				}
			}
		}
		return ListingGoal{}, false, aiworkbench.ErrUnavailable
	}
	// A member replacement must not reinterpret another member's goal as
	// an ordinary manual listing. Do not return the other member's targets.
	var row struct {
		ListingGoal `gorm:"embedded"`
		MemberID    string
	}
	err := tx.Table(goalTable).Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=?", scope.OrganizationID, scope.ActorID, conversation, message).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ListingGoal{}, false, nil
	}
	if err != nil {
		return ListingGoal{}, false, unavailable(err)
	}
	if row.MemberID != member {
		return ListingGoal{}, false, aiworkbench.ErrNotFound
	}
	return row.ListingGoal, true, nil
}
func (s *Store) OptionalListingGoal(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) (ListingGoal, bool, error) {
	return optionalGoal(s.db.WithContext(ctx), scope, conversation, message, member)
}

func (s *Store) ListingGoal(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) (ListingGoal, bool, error) {
	return readGoal(s.db.WithContext(ctx), scope, conversation, message, member)
}
func (s *Store) ListingGoalPage(ctx context.Context, scope aiworkbench.Scope, conversation, member string, ids []string) (map[string]bool, error) {
	out := make(map[string]bool)
	if len(ids) == 0 {
		return out, nil
	}
	if len(ids) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	var selected []string
	if err := goalRows(s.db.WithContext(ctx), scope, conversation, member).Where("message_id IN ?", ids).Pluck("message_id", &selected).Error; err != nil {
		return nil, unavailable(err)
	}
	for _, id := range selected {
		out[id] = true
	}
	return out, nil
}
func (s *Store) ListingGoalChildren(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) ([]string, error) {
	ids := make([]string, 0)
	err := s.db.WithContext(ctx).Model(&commandRow{}).Where("organization_id=? AND actor_id=? AND conversation_id=? AND member_id=? AND operation=? AND work_scope->>'listing_goal_message_id'=? AND user_message_id IS NOT NULL",
		scope.OrganizationID, scope.ActorID, conversation, member, messageOperation, message).Order("source_sequence DESC").Limit(50).Pluck("user_message_id", &ids).Error
	return ids, err
}

func (s *Store) SelectListingGoal(ctx context.Context, scope aiworkbench.Scope, conversation, member string, in ListingGoal) error {
	return s.selectListingGoal(ctx, scope, conversation, member, in, "", nil)
}

// The fresh owner check is performed inside the same serialized decision that
// verifies the original pair and freezes the target choice.
func (s *Store) SelectResearchListingGoal(ctx context.Context, scope aiworkbench.Scope, conversation, member string, in ListingGoal, assistant string, recheck func() error) error {
	if !validKey(assistant) || recheck == nil {
		return aiworkbench.ErrInvalid
	}
	return s.selectListingGoal(ctx, scope, conversation, member, in, assistant, recheck)
}

func (s *Store) selectListingGoal(ctx context.Context, scope aiworkbench.Scope, conversation, member string, in ListingGoal, assistant string, recheck func() error) error {
	if !validScope(scope) || !validKey(conversation) || !validName(member) || !validKey(in.MessageID) || !validKey(in.ItemID) || !validKey(in.StoreID) || !validKey(in.RequestKey) {
		return aiworkbench.ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Also serializes with all legacy final binds (and new child commands).
		row, err := s.lookupConversation(tx, scope, conversation, true)
		if err != nil {
			return err
		}
		if row.Lifecycle != "ACTIVE" || row.BusinessScope == nil || row.BusinessScope.Kind != "general" || row.BusinessScope.TrialQuoteOnly {
			return aiworkbench.ErrNotFound
		}
		actual, candidate, err := researchListingOrigin(tx, scope, conversation, in.MessageID, member)
		if err != nil {
			return err
		}
		if candidate != (assistant != "") || candidate && actual != assistant {
			return aiworkbench.ErrNotFound
		}
		if candidate {
			if err := recheck(); err != nil {
				return err
			}
		}
		prior, found, err := readGoal(tx, scope, conversation, in.MessageID, member)
		if err != nil {
			return err
		}
		if found {
			if prior != in {
				return aiworkbench.ErrIdempotencyConflict
			}
			return nil
		}
		hints, err := plainSuggestions(tx, scope, conversation, member, []string{in.MessageID})
		if err != nil {
			return unavailable(err)
		}
		if assistant == "" && !hints[in.MessageID].Listing {
			return aiworkbench.ErrNotFound
		}
		var bound bool
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM ai_workbench.message_listing_bindings WHERE organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=?)`, scope.OrganizationID, scope.ActorID, conversation, in.MessageID).Scan(&bound).Error; err != nil {
			return unavailable(err)
		}
		if bound {
			return aiworkbench.ErrIdempotencyConflict
		}
		res := tx.Exec("INSERT INTO "+goalTable+" (message_id,organization_id,owner_user_id,conversation_id,member_id,item_id,store_id,request_key) VALUES (?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING",
			in.MessageID, scope.OrganizationID, scope.ActorID, conversation, member, in.ItemID, in.StoreID, in.RequestKey)
		if res.Error != nil {
			return unavailable(res.Error)
		}
		if res.RowsAffected != 1 {
			return aiworkbench.ErrIdempotencyConflict
		}
		return nil
	})
}
func requireUnboundGoal(tx *gorm.DB, scope aiworkbench.Scope, conversation, message, member, item string) error {
	goal, ok, err := readGoal(tx, scope, conversation, message, member)
	if err != nil {
		return err
	}
	if !ok || goal.ItemID != item {
		return aiworkbench.ErrNotFound
	}
	_, err = readMessageListing(tx, scope, conversation, message, member)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return aiworkbench.ErrProposalStale
}
