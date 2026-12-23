package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// GoalImageAction freezes the original caller's key and canonical input.
// It is not an execution, permission, billing record or an image result.
type GoalImageAction struct {
	Stage      string
	RequestKey string
	Input      string
}

const goalImageActionName = "message_listing_goal_image_actions"
const goalImageActionTable = "ai_workbench." + goalImageActionName

func validGoalImageAddress(scope aiworkbench.Scope, conversation, message, member string, version uint64, stage string) bool {
	return validScope(scope) && validKey(conversation) && validKey(message) && validName(member) && version > 0 && version <= math.MaxInt64 && (stage == "prepare" || stage == "confirm" || stage == "approve")
}

func readGoalImageAction(tx *gorm.DB, scope aiworkbench.Scope, conversation, message, member string, version uint64, stage string) (GoalImageAction, bool, error) {
	var a GoalImageAction
	err := tx.Table(goalImageActionTable+" AS a").Select("a.stage,a.request_key,a.input").
		Joins("JOIN "+goalTable+" AS g ON g.message_id=a.message_id").
		Where("g.organization_id=? AND g.owner_user_id=? AND g.conversation_id=? AND g.member_id=? AND g.message_id=? AND a.item_version=? AND a.stage=?", scope.OrganizationID, scope.ActorID, conversation, member, message, version, stage).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return GoalImageAction{}, false, nil
	}
	if err != nil {
		return GoalImageAction{}, false, unavailable(err)
	}
	return a, true, nil
}

// Old installations need no image-action extension to continue ordinary goals.
func (s *Store) GoalImageAction(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, version uint64, stage string) (GoalImageAction, bool, error) {
	if !validGoalImageAddress(scope, conversation, message, member, version, stage) {
		return GoalImageAction{}, false, aiworkbench.ErrInvalid
	}
	tx := s.db.WithContext(ctx)
	var installed bool
	if err := tx.Raw("SELECT to_regclass(?) IS NOT NULL", goalImageActionTable).Row().Scan(&installed); err != nil {
		return GoalImageAction{}, false, unavailable(err)
	}
	if !installed {
		return GoalImageAction{}, false, nil
	}
	return readGoalImageAction(tx, scope, conversation, message, member, version, stage)
}

// The conversation row lock is shared with BindMessageListingForGoal, so a
// claim cannot slip past a concurrently committed final binding.
func (s *Store) ClaimGoalImageAction(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, version uint64, in GoalImageAction) (bool, error) {
	if !validGoalImageAddress(scope, conversation, message, member, version, in.Stage) || !validKey(in.RequestKey) || len(in.Input) < 2 || len(in.Input) > 16384 || !utf8.ValidString(in.Input) || !strings.HasPrefix(strings.TrimSpace(in.Input), "{") || !json.Valid([]byte(in.Input)) {
		return false, aiworkbench.ErrInvalid
	}
	var created bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockMessageListingConversation(tx, scope, conversation); err != nil {
			return err
		}
		if _, ok, err := readGoal(tx, scope, conversation, message, member); err != nil {
			return err
		} else if !ok {
			return aiworkbench.ErrNotFound
		}
		var bound bool
		if err := tx.Raw("SELECT EXISTS(SELECT FROM ai_workbench.message_listing_bindings WHERE message_id=?)", message).Row().Scan(&bound); err != nil {
			return unavailable(err)
		}
		if bound {
			return aiworkbench.ErrProposalStale
		}

		insert := tx.Exec("INSERT INTO "+goalImageActionTable+" (message_id,item_version,stage,request_key,input) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING", message, version, in.Stage, in.RequestKey, in.Input)
		if insert.Error != nil {
			return unavailable(insert.Error)
		}
		if insert.RowsAffected == 1 {
			created = true
			return nil
		}
		prior, ok, err := readGoalImageAction(tx, scope, conversation, message, member, version, in.Stage)
		if err != nil {
			return err
		}
		if !ok || prior != in {
			return aiworkbench.ErrIdempotencyConflict
		}
		return nil
	})
	return created && err == nil, err
}
