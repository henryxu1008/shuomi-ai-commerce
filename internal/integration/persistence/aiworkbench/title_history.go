package aiworkbenchpersistence

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

type directHistoryTarget struct {
	aiworkbench.ExecutionProposal
	nativePoints bool
}

// directHistory is called under the conversation lock before append, and on the
// exact frozen interval on read. Each eligible predecessor already committed its
// start, so an incomplete query cannot turn a suffix into a new first turn.
func directHistory(db *gorm.DB, target aiworkbench.ExecutionProposal, member string, history []aiworkbench.Message, frozen, nativePoints bool) ([]aiworkbench.Message, error) {
	return fieldHistoryWindow(db, target.Scope, target.ConversationID, member, target.Selection(), &directHistoryTarget{target, nativePoints}, history, frozen)
}

// Direct requests already have a proposed field set at admission. Planned
// requests only have the authorized selection until planning completes.
func fieldHistoryWindow(db *gorm.DB, scope aiworkbench.Scope, chat, member string, selected *aiworkbench.TaskSelection, direct *directHistoryTarget, history []aiworkbench.Message, frozen bool) ([]aiworkbench.Message, error) {
	end := len(history) - 1
	if selected == nil || end < 0 || history[end].Author != aiworkbench.AuthorUser {
		return nil, aiworkbench.ErrUnavailable
	}
	if !frozen && history[end].Sequence > 1 && (end == 0 || history[end-1].Sequence+1 != history[end].Sequence) {
		// An intake is intentionally absent from historyPrefix. A missing row is not a boundary.
		var count int64
		err := db.Model(&messageRow{}).Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND sequence=? AND message_kind=?",
			scope.OrganizationID, scope.ActorID, chat, history[end].Sequence-1, aiworkbench.OwnIntakeMessageKind).Count(&count).Error
		if err != nil || count != 1 {
			return nil, aiworkbench.ErrUnavailable
		}
		return history[end:], nil
	}
	if end == 0 {
		return history[end:], nil
	}
	if previous := history[end-1]; previous.Author == aiworkbench.AuthorUser {
		// An in-flight ordinary turn can legitimately have no reply yet. Do
		// not accept a mislabelled field reply as such a boundary.
		var pending []commandRow
		if frozen || db.Model(&commandRow{}).Where(
			"organization_id=? AND actor_id=? AND conversation_id=? AND user_message_id=? AND source_sequence=? AND assistant_message_id IS NULL",
			scope.OrganizationID, scope.ActorID, chat, previous.ID, previous.Sequence).Limit(2).Find(&pending).Error != nil || len(pending) != 1 {
			return nil, aiworkbench.ErrUnavailable
		}
		if prior := command(pending[0]); direct == nil && prior.WorkScope.TaskSelection != nil && *prior.WorkScope.TaskSelection == *selected && prior.State != aiworkbench.PlanningFailedBeforeDispatch {
			return nil, aiworkbench.ErrUnavailable
		}
		return history[end:], nil
	}

	byReply, byID, err := fieldHistoryReceipts(db, scope, chat, history[:end])
	if err != nil {
		return nil, err
	}

	start := end
	var first uint64
	description := direct == nil && selected.Parameters.DescriptionOnly()
	if description && frozen {
		// The current command may have confirmed a shorter interval than its
		// predecessor. Verify the persisted window without expanding it.
		first = history[0].Sequence
	}
	for start > 0 {
		answer := history[start-1]
		if answer.Author != aiworkbench.AuthorAssistant || answer.Sequence+1 != history[start].Sequence {
			return nil, aiworkbench.ErrUnavailable
		}
		r, ok := byReply[answer.ID]
		if !ok || r.Operation != messageOperation && r.Operation != routeOperation && r.Operation != explicitOverviewOperation {
			return nil, aiworkbench.ErrUnavailable
		}
		if r.Operation != messageOperation {
			break
		}
		c, err := checkedMessageCommand(r)
		if err != nil {
			return nil, err
		}
		if direct != nil {
			copyHistory := selected.Subject.Kind == "own_product"
			if copyHistory && !c.HasDirectCopyHistory() || !copyHistory && c.WorkScope.DirectContentVersion != aiworkbench.DirectTitleVersion {
				break
			}
			row, ok := byID[c.ProposalID]
			if !ok || !validDigest(row.Digest) || proposalDigest(row) != row.Digest {
				return nil, aiworkbench.ErrUnavailable
			}
			p := proposal(row)
			if !c.MatchesDirectContentProposal(p) || c.SourceSequence+1 != answer.Sequence ||
				!copyHistory && !p.UsesNativeTitleExecution() || copyHistory && !validDirectCopyReply(c, p, answer) {
				return nil, aiworkbench.ErrUnavailable
			}
			if c.MemberID != member || *c.WorkScope.TaskSelection != *selected || p.ContentSelection != direct.ContentSelection ||
				copyHistory && p.UsesNativeSellingPointsExecution() != direct.nativePoints {
				break
			}
			if p.ProductKey != direct.ProductKey || p.TargetPlatform != direct.TargetPlatform {
				return nil, aiworkbench.ErrUnavailable
			}
		} else if (c.WorkScope.ProductTaskContext || c.FrozenScope != nil) && c.ScopeRef().Absent() {
			return nil, aiworkbench.ErrUnavailable
		} else if !c.FrozenScope.HasOwnFieldHistory() {
			break
		} else if !validOwnFieldReply(db, c, answer, byID) {
			return nil, aiworkbench.ErrUnavailable
		} else if c.SourceSequence+1 != answer.Sequence || c.MemberID != member || *c.WorkScope.TaskSelection != *selected {
			// A genuine interleaved reply can be reopened, but is not a
			// consecutive pair for a later planning request.
			break
		}
		if first == 0 {
			first = c.WorkScope.HistoryStartSequence
		}
		// Earlier description turns may have started before a subsequent
		// explicit reduction, but cannot have started after it.
		if c.WorkScope.HistoryStartSequence > first || !description && c.WorkScope.HistoryStartSequence != first {
			return nil, aiworkbench.ErrUnavailable
		}
		if first < history[0].Sequence {
			if description {
				// Admission reads enough to fit the previous sealed interval.
				// A gap in it is not a request to offer recent history.
				return nil, aiworkbench.ErrUnavailable
			}
			// Report a size limit only for a complete range that the prefix
			// query could not fit. A missing record is a broken reference.
			var count int64
			err := db.Model(&messageRow{}).Where(
				"organization_id=? AND owner_user_id=? AND conversation_id=? AND sequence>=? AND sequence<? AND message_kind=?",
				scope.OrganizationID, scope.ActorID, chat, first, history[end].Sequence, "TEXT").Count(&count).Error
			if err != nil || uint64(count) != history[end].Sequence-first {
				return nil, aiworkbench.ErrUnavailable
			}
			return nil, agent.ErrContentInputLimit
		}
		if start < 2 {
			return nil, aiworkbench.ErrUnavailable
		}
		user := history[start-2]
		if user.ID != c.UserMessageID || user.Author != aiworkbench.AuthorUser || user.Sequence != c.SourceSequence {
			return nil, aiworkbench.ErrUnavailable
		}
		start -= 2
		if user.Sequence == first {
			break
		}
	}
	if first != 0 && history[start].Sequence != first || frozen && start != 0 {
		return nil, aiworkbench.ErrUnavailable
	}
	if first != 0 && !frozen {
		// The last receipt seals all previous user turns and intervening replies.
		prior := command(byReply[history[end-1].ID])
		if _, err := prior.ProductTaskContext(history[start : end-1]); err != nil {
			return nil, err
		}
	}
	return history[start:], nil
}

// A direct proposal and its reply are committed in one transaction. Verify
// both before treating a changed selection as the start of another segment.
func validDirectCopyReply(c aiworkbench.PlanningCommand, p aiworkbench.ExecutionProposal, reply aiworkbench.Message) bool {
	terminal := aiworkbench.PlanTerminal{Mode: aiworkbench.PlanReady, GoalSummary: p.GoalSummary, AssistantText: reply.Content, Proposal: &p}
	return c.AssistantMessageID == reply.ID && c.SourceSequence+1 == reply.Sequence && reply.Author == aiworkbench.AuthorAssistant &&
		c.TerminalDigest == ownFieldTerminalDigest(c, terminal)
}

// The history digest ends at the user message. Seal the reply against its
// selection too, including clarifications which have no proposal. A proposal
// acquires row metadata and its profile becomes JSONB after completion.
func ownFieldTerminalDigest(c aiworkbench.PlanningCommand, terminal aiworkbench.PlanTerminal) string {
	if terminal.Proposal != nil {
		p := *terminal.Proposal
		p.ID, p.Digest, p.ConversationID, p.SourceUserMessageID, p.AssistantMessageID = "", "", "", "", ""
		p.SourceSequence, p.CreatedAt = 0, time.Time{}
		decoder := json.NewDecoder(bytes.NewReader(p.ExecutionModelProfile))
		decoder.UseNumber()
		var profile any
		if decoder.Decode(&profile) != nil {
			return ""
		}
		p.ExecutionModelProfile, _ = json.Marshal(profile)
		terminal.Proposal = &p
	}
	return digest(struct {
		ScopeDigest string
		Work        aiworkbench.WorkScope
		Terminal    aiworkbench.PlanTerminal
	}{c.ScopeDigest, c.WorkScope, terminal})
}

func validOwnFieldReply(db *gorm.DB, c aiworkbench.PlanningCommand, reply aiworkbench.Message, proposals map[string]proposalRow) bool {
	if !c.PlannedOwnField() || c.State != aiworkbench.PlanningComplete || c.CommittedAt == nil ||
		c.AssistantMessageID != reply.ID || c.SourceSequence >= reply.Sequence || !validDigest(c.TerminalDigest) {
		return false
	}
	if reply.Sequence != c.SourceSequence+1 {
		// Concurrent plans commit in completion order. The reply and its
		// receipt share one commit timestamp. Sequence is unique per chat,
		// so count the original user row and all intervening positions
		// without reading their contents into this command.
		var count int64
		if !reply.CreatedAt.Equal(*c.CommittedAt) || db.Model(&messageRow{}).
			Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND sequence>=? AND sequence<?",
				c.Scope.OrganizationID, c.Scope.ActorID, c.ConversationID, c.SourceSequence, reply.Sequence).
			Where("sequence > ? OR (id=? AND author_kind=? AND message_kind=?)", c.SourceSequence, c.UserMessageID, aiworkbench.AuthorUser, "TEXT").
			Count(&count).Error != nil || uint64(count) != reply.Sequence-c.SourceSequence {
			return false
		}
	}
	terminal := aiworkbench.PlanTerminal{Mode: c.Mode, AssistantText: reply.Content}
	if c.Mode == aiworkbench.PlanClarify {
		return c.ProposalID == "" && c.TerminalDigest == ownFieldTerminalDigest(c, terminal)
	}
	row, ok := proposals[c.ProposalID]
	if c.Mode != aiworkbench.PlanReady || !ok || !validDigest(row.Digest) || proposalDigest(row) != row.Digest {
		return false
	}
	p := proposal(row)
	terminal.Proposal, terminal.GoalSummary = &p, p.GoalSummary
	return matchesOwnFieldProposal(c, p) && c.TerminalDigest == ownFieldTerminalDigest(c, terminal)
}

func matchesOwnFieldProposal(c aiworkbench.PlanningCommand, p aiworkbench.ExecutionProposal) bool {
	s := p.Selection()
	return c.ProposalID == p.ID && p.ValidCapability() && p.WorkbenchContextRef == c.ScopeRef() && p.Scope == c.Scope &&
		p.ConversationID == c.ConversationID && p.SourceUserMessageID == c.UserMessageID &&
		p.AssistantMessageID == c.AssistantMessageID && p.SourceSequence == c.SourceSequence &&
		s != nil && *s == *c.WorkScope.TaskSelection
}

// Read candidate pairs in two bounded queries using the original command and
// proposal owner filters. Only the contiguous matching tail is eligible.
func fieldHistoryReceipts(db *gorm.DB, scope aiworkbench.Scope, chat string, history []aiworkbench.Message) (map[string]commandRow, map[string]proposalRow, error) {
	var ids []string
	for _, m := range history {
		if m.Author == aiworkbench.AuthorAssistant {
			ids = append(ids, m.ID)
		}
	}
	var rows []commandRow
	if err := db.Where("organization_id=? AND actor_id=? AND conversation_id=? AND assistant_message_id IN ?",
		scope.OrganizationID, scope.ActorID, chat, ids).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	byReply, err := commandsByAssistant(rows)
	if err != nil {
		return nil, nil, err
	}
	var proposals []string
	for _, r := range rows {
		if r.Operation == messageOperation && r.ProposalID != nil {
			proposals = append(proposals, *r.ProposalID)
		}
	}
	if len(proposals) == 0 {
		return byReply, nil, nil
	}
	var records []proposalRow
	if err := db.Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND id IN ?",
		scope.OrganizationID, scope.ActorID, chat, proposals).Find(&records).Error; err != nil {
		return nil, nil, err
	}
	byID := make(map[string]proposalRow, len(records))
	for _, p := range records {
		byID[p.ID] = p
	}
	return byReply, byID, nil
}
