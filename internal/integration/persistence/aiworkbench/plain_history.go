package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// Only exact, completed ordinary turns can contribute text. Sequence adjacency
// is not a pairing rule: two requests can finish in the opposite order.
type plainPair struct {
	Receipt       commandRow `gorm:"embedded"`
	UserText      string
	ReplyText     string
	ReplySequence uint64
}

func plainPairs(tx *gorm.DB, owner aiworkbench.Scope, conversation, member string) *gorm.DB {
	return tx.Table("ai_workbench.commands AS c").
		Select("c.*, u.content AS user_text, a.content AS reply_text, a.sequence AS reply_sequence").
		Joins("JOIN ai_workbench.messages u ON u.id=c.user_message_id AND u.sequence=c.source_sequence AND u.organization_id=c.organization_id AND u.owner_user_id=c.actor_id AND u.conversation_id=c.conversation_id AND u.author_kind='USER' AND u.message_kind='TEXT'").
		Joins("JOIN ai_workbench.messages a ON a.id=c.assistant_message_id AND a.sequence>u.sequence AND a.organization_id=c.organization_id AND a.owner_user_id=c.actor_id AND a.conversation_id=c.conversation_id AND a.author_kind='ASSISTANT' AND a.message_kind='TEXT'").
		Where("c.organization_id=? AND c.actor_id=? AND c.conversation_id=? AND c.member_id=? AND c.operation=?", owner.OrganizationID, owner.ActorID, conversation, member, messageOperation).
		Where("c.state=? AND c.mode=? AND c.proposal_id IS NULL AND c.work_scope->>'plain_reply' IN ?", aiworkbench.PlanningComplete, aiworkbench.PlanClarify, []string{aiworkbench.OriginalPlainReplyVersion, aiworkbench.PlainReplyVersion})
}

type PlainHint struct {
	Listing  bool
	Revision string
}

func (p plainPair) verified() (aiworkbench.PlanningCommand, PlainHint, error) {
	c := command(p.Receipt)
	in := aiworkbench.MessageInput{PlainReply: c.WorkScope.PlainReply, Content: p.UserText}
	if !c.PlainReplyCommand() || messageFingerprint(c.ConversationID, in) != c.RequestFingerprint {
		return c, PlainHint{}, aiworkbench.ErrUnavailable
	}
	// Omitted hints keep both the original and v2 receipts unchanged.
	terminal := aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: p.ReplyText}
	if c.TerminalDigest == digest(terminal) {
		return c, PlainHint{}, nil
	}
	if c.WorkScope.PlainReply == aiworkbench.PlainReplyVersion {
		terminal.ListingSuggested = true
		if c.TerminalDigest == digest(terminal) {
			return c, PlainHint{Listing: true}, nil
		}
		terminal.ListingSuggested = false
		for _, hint := range aiworkbench.PlainRevisionHints() {
			terminal.RevisionHint = hint
			if c.TerminalDigest == digest(terminal) {
				return c, PlainHint{Revision: hint}, nil
			}
		}
	}
	return c, PlainHint{}, aiworkbench.ErrUnavailable
}

func priorPlainHistory(tx *gorm.DB, owner aiworkbench.Scope, conversation, member string, first, before uint64, modelProfile []byte) ([]aiworkbench.Message, error) {
	if first == before {
		return nil, nil
	}
	var pairs []plainPair
	err := plainPairs(tx, owner, conversation, member).
		Where("c.source_sequence>=? AND a.sequence<?", first, before).
		Order("c.source_sequence DESC").Limit(aiworkbench.PlainReplyPairs).Scan(&pairs).Error
	if err != nil {
		return nil, err
	}
	profile, _ := aicapability.DecodeTextProfileSnapshot(modelProfile)
	// Only a contiguous tail of the selected local account/model may be sent.
	// Encountering a different route or a malformed captured profile ends the tail.
	for index, p := range pairs {
		prior, decodeErr := aicapability.DecodeTextProfileSnapshot(command(p.Receipt).ModelProfile)
		if decodeErr != nil || !profile.Profile.AcceptsPlainReplyHistory(prior.Profile) {
			pairs = pairs[:index]
			break
		}
	}
	history := make([]aiworkbench.Message, 0, 2*len(pairs))
	for i := len(pairs) - 1; i >= 0; i-- {
		p := pairs[i]
		c, _, err := p.verified()
		if err != nil {
			return nil, err
		}
		history = append(history,
			aiworkbench.Message{ID: c.UserMessageID, ConversationID: conversation, Sequence: c.SourceSequence, Author: aiworkbench.AuthorUser, Content: p.UserText},
			aiworkbench.Message{ID: c.AssistantMessageID, ConversationID: conversation, Sequence: p.ReplySequence, Author: aiworkbench.AuthorAssistant, Content: p.ReplyText})
	}
	return history, nil
}

// PlainSuggestions projects hints for this page, even when the reply is on
// another page. A missing or unverifiable hint never hides a bound receipt.
func (s *Store) PlainSuggestions(ctx context.Context, owner aiworkbench.Scope, conversation, member string, ids []string) (map[string]PlainHint, error) {
	return plainSuggestions(s.db.WithContext(ctx), owner, conversation, member, ids)
}
func plainSuggestions(tx *gorm.DB, owner aiworkbench.Scope, conversation, member string, ids []string) (map[string]PlainHint, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var pairs []plainPair
	if err := plainPairs(tx, owner, conversation, member).
		Where("c.user_message_id IN ? AND c.work_scope->>'plain_reply'=?", ids, aiworkbench.PlainReplyVersion).Scan(&pairs).Error; err != nil {
		return nil, err
	}
	hints := make(map[string]PlainHint)
	for _, p := range pairs {
		if c, hint, err := p.verified(); err == nil && hint != (PlainHint{}) {
			hints[c.UserMessageID] = hint
		}
	}
	return hints, nil
}
