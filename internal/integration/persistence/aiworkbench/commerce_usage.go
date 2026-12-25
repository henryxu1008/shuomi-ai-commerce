package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

// CommerceUsageOrigins only identifies already-visible original user messages.
// A failed or still-pending task has no assistant reply; the same receipt
// identifies its owner without resurrecting it or looking up another member.
func (s *Store) CommerceUsageOrigins(ctx context.Context, scope aiworkbench.Scope, chat, member string, users map[string]aiworkbench.Message) (map[string]aiworkbench.PlanningCommand, error) {
	if s == nil || s.db == nil || !validScope(scope) || !validKey(chat) || !validName(member) || len(users) > 256 {
		return nil, aiworkbench.ErrInvalid
	}
	out := map[string]aiworkbench.PlanningCommand{}
	if len(users) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(users))
	for id, m := range users {
		if !validKey(id) || m.ConversationID != chat || m.ID != id || m.Author != aiworkbench.AuthorUser {
			return nil, aiworkbench.ErrInvalid
		}
		ids = append(ids, id)
	}
	var rows []commandRow
	e := s.db.WithContext(ctx).Where("organization_id=? AND actor_id=? AND member_id=? AND conversation_id=? AND operation=? AND user_message_id IN ? AND (work_scope->>'commerce_goal_approval' IS NOT NULL OR work_scope->>'commerce_goal_route_revision' IS NOT NULL)", scope.OrganizationID, scope.ActorID, member, chat, messageOperation, ids).Limit(len(ids) + 1).Find(&rows).Error
	if e != nil {
		return nil, unavailable(e)
	}
	for _, r := range rows {
		c := command(r)
		m, ok := users[c.UserMessageID]
		p, goal := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
		if !ok || !goal || !p.Qualified() || !c.PlainReplyCommand() || c.SourceSequence != m.Sequence || !p.MatchesMessageRoute(c.WorkScope, agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}, chat) || messageFingerprint(chat, aiworkbench.MessageInput{PlainReply: c.WorkScope.PlainReply, CommerceGoalApproval: c.WorkScope.CommerceGoalApproval, CommerceGoalRouteRevision: c.WorkScope.CommerceGoalRouteRevision, Content: m.Content}) != c.RequestFingerprint {
			return nil, aiworkbench.ErrUnavailable
		}
		if _, dup := out[m.ID]; dup {
			return nil, aiworkbench.ErrUnavailable
		}
		out[m.ID] = c
	}
	return out, nil
}
