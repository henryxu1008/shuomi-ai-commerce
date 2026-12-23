package aiworkbenchpersistence

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

type ChatReviewSource struct {
	Proposal            aiworkbench.ExecutionProposal
	Task                aiworkbench.BusinessTask
	DirectDescription   bool
	SelectedDescription bool
	SplitPlan           bool
}

// Resolve the entire scoped proposal set before filtering by task or review
// visibility. Only the isolated plan can prove two proposals for one reply.
func (s *Store) ChatReviewSources(ctx context.Context, scope aiworkbench.Scope, member, conversation string, ids []string) ([]ChatReviewSource, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || member == "" || !validKey(conversation) || len(ids) > 50 {
		return nil, aiworkbench.ErrInvalid
	}
	const inConversation = "organization_id = ? AND owner_user_id = ? AND conversation_id = ?"
	db := s.db.WithContext(ctx)
	maxProposals := 1
	if s.isolatedListingCopy {
		maxProposals = 2
	}
	candidates := db.Model(&proposalRow{}).Select("assistant_message_id").
		Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("assistant_message_id IN ?", ids).Group("assistant_message_id").Having("COUNT(*) <= ?", maxProposals)
	var rows []proposalRow
	if err := db.Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("assistant_message_id IN (?)", candidates).Find(&rows).Error; err != nil {
		return nil, unavailable(err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	groups := make(map[string][]proposalRow)
	proposalIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Digest != proposalDigest(row) {
			return nil, aiworkbench.ErrUnavailable
		}
		groups[row.AssistantMessageID] = append(groups[row.AssistantMessageID], row)
		proposalIDs = append(proposalIDs, row.ID)
	}
	var tasks []taskRow
	if err := db.Where(inConversation, scope.OrganizationID, scope.ActorID, conversation).
		Where("proposal_id IN ?", proposalIDs).Limit(len(rows) + 1).Find(&tasks).Error; err != nil {
		return nil, unavailable(err)
	}
	if len(tasks) > len(rows) {
		return nil, aiworkbench.ErrUnavailable
	}
	byProposal := make(map[string][]taskRow)
	for _, r := range tasks {
		byProposal[r.ProposalID] = append(byProposal[r.ProposalID], r)
	}
	// A freshly constructed ordinary reader must not reinterpret an existing
	// isolated, single-description plan as an ordinary command after restart.
	// Installed schema is authoritative for exclusion, never for enabling it.
	checkPlans := s.isolatedListingCopy
	if !checkPlans {
		for _, row := range rows {
			if row.ContentSelection != nil && row.ContentSelection.Description {
				if err := db.Raw("SELECT to_regclass('ai_workbench.isolated_listing_copy_plans') IS NOT NULL").Scan(&checkPlans).Error; err != nil {
					return nil, unavailable(err)
				}
				break
			}
		}
	}
	var result []ChatReviewSource
	for _, group := range groups {
		sources, ok := s.replyReviewSources(ctx, scope, member, group, byProposal, checkPlans)
		if ok {
			result = append(result, sources...)
		}
	}
	return result, nil
}

func (s *Store) replyReviewSources(ctx context.Context, scope aiworkbench.Scope, member string, rows []proposalRow, tasks map[string][]taskRow, checkPlans bool) ([]ChatReviewSource, bool) {
	first := proposal(rows[0])
	var plan listingCopyPlanRow
	if checkPlans && !first.WorkbenchContextRef.Absent() {
		var err error
		plan, err = readListingCopyPlan(s.db.WithContext(ctx), scope, first.ConversationID, first.WorkbenchContextRef.CommandKey)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false
		}
	}
	directDescription, selectedDescription := false, false
	if plan.CommandKey == "" && len(rows) != 1 {
		return nil, false
	}
	if plan.CommandKey != "" {
		if !s.isolatedListingCopy || !s.orderListingCopyProposals(ctx, scope, member, plan, rows) {
			return nil, false
		}
	} else if first.ContentSelection.Description {
		parent, err := s.GetCommand(ctx, scope, first.WorkbenchContextRef.CommandKey)
		if err != nil || parent.MemberID != member {
			return nil, false
		}
		// Historical review links can also exist for controlled pilots. They
		// are not the result of an ordinary, explicit own-product selection.
		selected := first.Selection()
		selectedDescription = selected != nil && selected.Subject.Kind == "own_product" && selected.Parameters.DescriptionOnly() &&
			!parent.WorkScope.ShortDescriptionPilot && parent.WorkScope.TaskSelection != nil && *parent.WorkScope.TaskSelection == *selected
		if first.UsesNativeDescriptionExecution() || parent.DirectContentAccepted() {
			if !parent.MatchesDirectContentProposal(first) || !first.ContentSelection.DescriptionOnly() && !parent.HasDirectCopyHistory() {
				return nil, false
			}
			directDescription = true
		} else if !first.ContentSelection.DescriptionOnly() || parent.PlannerInvocationID == "" || parent.State != aiworkbench.PlanningComplete || parent.Mode != aiworkbench.PlanReady ||
			parent.ScopeRef() != first.WorkbenchContextRef || parent.ProposalID != first.ID || parent.SourceSequence != first.SourceSequence ||
			parent.UserMessageID != first.SourceUserMessageID || parent.AssistantMessageID != first.AssistantMessageID {
			// The enterprise planner produces a single description with its own command and task budget.
			return nil, false
		}
	}
	var sources []ChatReviewSource
	for _, row := range rows {
		matches := tasks[row.ID]
		if len(matches) == 0 {
			continue
		}
		if len(matches) != 1 {
			return nil, false
		}
		t, err := task(matches[0])
		if err != nil {
			return nil, false
		}
		p := proposal(row)
		if plan.CommandKey != "" || p.ContentSelection.Description {
			if t.ProposalDigest != p.Digest || t.SourceMessageID != p.SourceUserMessageID || t.WorkbenchContextRef != p.WorkbenchContextRef ||
				t.ConfirmationFingerprint != confirmFingerprint(p.ConversationID, p.ID, t.ExecutionRequestKey) {
				return nil, false
			}
			if _, _, err := validatePreparedTask(aiworkbench.PreparedTask{ProposalDigest: t.ProposalDigest, ConfigurationSnapshotRef: t.ConfigurationSnapshotRef,
				ContextSnapshotRef: t.ContextSnapshotRef, ExecutionRequest: t.ExecutionRequest}, row, t.ExecutionRequestKey); err != nil {
				return nil, false
			}
			if plan.CommandKey != "" {
				claimed, err := s.ClaimedListingCopyProposal(ctx, scope, p.WorkbenchContextRef, p.ID, p.Digest, t.ExecutionRequestKey)
				if err != nil || claimed == nil {
					return nil, false
				}
			}
		}
		sources = append(sources, ChatReviewSource{Proposal: p, Task: t, DirectDescription: directDescription, SelectedDescription: selectedDescription, SplitPlan: plan.CommandKey != ""})
	}
	return sources, true
}

// Return the original field order. A reference has no new proposal or task.
func (s *Store) orderListingCopyProposals(ctx context.Context, scope aiworkbench.Scope, member string, plan listingCopyPlanRow, rows []proposalRow) bool {
	parent, err := s.GetCommand(ctx, scope, plan.CommandKey)
	if err != nil || !parent.DirectContentAccepted() || parent.MemberID != member || parent.FrozenScope.Scope.Kind != "general" ||
		parent.FrozenScope.Scope.TrialQuoteOnly || parent.FrozenScope.StoreChoice != nil && parent.FrozenScope.StoreChoice.Kind != "none" {
		return false
	}
	if len(rows) == 2 && rows[1].ID == parent.ProposalID {
		rows[0], rows[1] = rows[1], rows[0]
	}
	anchor := rows[0]
	if !parent.MatchesDirectContentProposal(proposal(anchor)) || plan.Subject.Kind != "own_product" {
		return false
	}
	next := 0
	for i, field := range plan.Fields {
		if field.Name != listingCopyFields[i] {
			return false
		}
		if field.Reference != "" {
			if field.ProposalID != "" || field.ProposalDigest != "" || field.ExecutionKey != "" {
				return false
			}
			continue
		}
		if i == 0 || next >= len(rows) || !validKey(field.ExecutionKey) {
			return false
		}
		row := rows[next]
		p := proposal(row)
		if row.ID != field.ProposalID || row.Digest != field.ProposalDigest || p.WorkbenchContextRef != parent.ScopeRef() ||
			row.SourceUserMessageID != parent.UserMessageID || row.AssistantMessageID != parent.AssistantMessageID ||
			row.SourceSequence != parent.SourceSequence || row.TargetPlatform != anchor.TargetPlatform || !validListingCopyProposal(p, anchor, i, plan) {
			return false
		}
		next++
	}
	return next == len(rows)
}
