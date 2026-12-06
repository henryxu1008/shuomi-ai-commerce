package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

// PlanningFailureForMessage reads the exact failed command attached to a
// visible USER message. It does not resume the original command.
func (s *Store) PlanningFailureForMessage(ctx context.Context, scope aiworkbench.Scope, message aiworkbench.Message, member string) (aiworkbench.PlanningCommand, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(message.ConversationID) ||
		!validKey(message.ID) || message.Sequence == 0 || message.Author != aiworkbench.AuthorUser || !validName(member) {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrInvalid
	}
	states := []aiworkbench.PlanningState{aiworkbench.PlanningFailedBeforeDispatch, aiworkbench.PlanningInvalidOutput, aiworkbench.PlanningUnknown}
	var rows []commandRow
	if err := s.db.WithContext(ctx).Where(
		"organization_id=? AND actor_id=? AND conversation_id=? AND member_id=? AND user_message_id=? AND source_sequence=? AND operation=? AND state IN ?",
		scope.OrganizationID, scope.ActorID, message.ConversationID, member, message.ID, message.Sequence, messageOperation, states).
		Limit(2).Find(&rows).Error; err != nil {
		return aiworkbench.PlanningCommand{}, unavailable(err)
	}
	if len(rows) != 1 {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrNotFound
	}
	return command(rows[0]), nil
}
