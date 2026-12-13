package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

// ProposalsForAssistantMessages resolves only unambiguous assistant IDs on
// the current page. The count includes every proposal for each scoped ID.
func (s *Store) ProposalsForAssistantMessages(ctx context.Context, scope aiworkbench.Scope, conversation string, ids []string) ([]aiworkbench.ExecutionProposal, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(conversation) || len(ids) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	const inConversation = "organization_id = ? AND owner_user_id = ? AND conversation_id = ?"
	db := s.db.WithContext(ctx)
	unique := db.Model(&proposalRow{}).Select("assistant_message_id").
		Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("assistant_message_id IN ?", ids).Group("assistant_message_id").Having("COUNT(*) = 1")
	var rows []proposalRow
	if err := db.Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("assistant_message_id IN (?)", unique).Find(&rows).Error; err != nil {
		return nil, unavailable(err)
	}
	proposals := make([]aiworkbench.ExecutionProposal, 0, len(rows))
	for _, row := range rows {
		if row.Digest != proposalDigest(row) {
			return nil, aiworkbench.ErrUnavailable
		}
		proposals = append(proposals, proposal(row))
	}
	return proposals, nil
}

// TasksForChatProposals is the page-bounded form of LookupProposalTask. A
// duplicate scoped task cannot provide a positive association.
func (s *Store) TasksForChatProposals(ctx context.Context, scope aiworkbench.Scope, conversation string, ids []string) (map[string]aiworkbench.BusinessTask, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(conversation) || len(ids) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	const inConversation = "organization_id = ? AND owner_user_id = ? AND conversation_id = ?"
	db := s.db.WithContext(ctx)
	unique := db.Model(&taskRow{}).Select("proposal_id").
		Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("proposal_id IN ?", ids).Group("proposal_id").Having("COUNT(*) = 1")
	var rows []taskRow
	if err := db.Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("proposal_id IN (?)", unique).Find(&rows).Error; err != nil {
		return nil, unavailable(err)
	}
	tasks := make(map[string]aiworkbench.BusinessTask, len(rows))
	for _, row := range rows {
		item, err := task(row)
		if err != nil {
			return nil, err
		}
		tasks[item.ProposalID] = item
	}
	return tasks, nil
}
