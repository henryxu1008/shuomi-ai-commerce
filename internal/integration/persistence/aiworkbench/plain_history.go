package aiworkbenchpersistence

import (
	"context"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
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

// VerifiedPlainReply reads one committed turn for the original Chat owner.
// A completed agent run alone does not prove that CompletePlan succeeded.
func (s *Store) VerifiedPlainReply(ctx context.Context, owner aiworkbench.Scope, conversation, user, member string) (aiworkbench.PlanningCommand, string, aiworkbench.PlanTerminal, error) {
	var pair plainPair
	if err := plainPairs(s.db.WithContext(ctx), owner, conversation, member).Where("c.user_message_id=?", user).Take(&pair).Error; err == nil {
		cmd, terminal, err := pair.verifiedTerminal()
		if err == nil && cmd.UserMessageID == user && cmd.AssistantMessageID != "" && cmd.CommittedAt != nil && !cmd.CommittedAt.IsZero() {
			return cmd, pair.UserText, terminal, nil
		}
	}
	return aiworkbench.PlanningCommand{}, "", aiworkbench.PlanTerminal{}, aiworkbench.ErrUnavailable
}

// CommerceGoalOrigin verifies that this exact assistant placeholder was committed
// for this member and a matching original USER command, not merely that the
// text looks like a reference. This lookup does not open or run an agent.
func (s *Store) CommerceGoalOrigin(ctx context.Context, owner aiworkbench.Scope, conversation, assistant, member string) (aiworkbench.PlanningCommand, string, bool) {
	return s.commerceReferenceOrigin(ctx, owner, conversation, assistant, member, aiworkbench.CommerceGoalContent)
}

// The original research/preparation owner never treats a long natural reply
// as a source. Only the ordinary Chat readback uses this exact receipt.
func (s *Store) CommerceLongReplyOrigin(ctx context.Context, owner aiworkbench.Scope, conversation, assistant, member string) (aiworkbench.PlanningCommand, string, bool) {
	return s.commerceReferenceOrigin(ctx, owner, conversation, assistant, member, aiworkbench.CommerceLongReplyContent)
}

func (s *Store) commerceReferenceOrigin(ctx context.Context, owner aiworkbench.Scope, conversation, assistant, member, placeholder string) (aiworkbench.PlanningCommand, string, bool) {
	var pair plainPair
	if err := plainPairs(s.db.WithContext(ctx), owner, conversation, member).Where("c.assistant_message_id=?", assistant).Take(&pair).Error; err != nil {
		return aiworkbench.PlanningCommand{}, "", false
	}
	return pair.commerceReference(assistant, placeholder)
}

func (pair plainPair) commerceGoal(assistant string) (aiworkbench.PlanningCommand, string, bool) {
	return pair.commerceReference(assistant, aiworkbench.CommerceGoalContent)
}

func (pair plainPair) commerceReference(assistant, placeholder string) (aiworkbench.PlanningCommand, string, bool) {
	c, _, err := pair.verified()
	if err != nil || c.AssistantMessageID != assistant || pair.ReplyText != placeholder || c.TerminalDigest != digest(aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: placeholder, CommerceGoalRef: true}) {
		return aiworkbench.PlanningCommand{}, "", false
	}
	profile, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile)
	return c, pair.UserText, ok && profile.ValidReferenceContent(placeholder)
}

type PlainHint struct {
	Listing  bool
	Revision string
}

func (p plainPair) verified() (aiworkbench.PlanningCommand, PlainHint, error) {
	c, t, err := p.verifiedTerminal()
	return c, PlainHint{Listing: t.ListingSuggested, Revision: t.RevisionHint}, err
}

func (p plainPair) verifiedTerminal() (aiworkbench.PlanningCommand, aiworkbench.PlanTerminal, error) {
	c := command(p.Receipt)
	in := aiworkbench.MessageInput{CommerceGoalApproval: c.WorkScope.CommerceGoalApproval, CommerceGoalRouteRevision: c.WorkScope.CommerceGoalRouteRevision, PlainReply: c.WorkScope.PlainReply, Content: p.UserText}
	if !c.PlainReplyCommand() || messageFingerprint(c.ConversationID, in) != c.RequestFingerprint {
		return c, aiworkbench.PlanTerminal{}, aiworkbench.ErrUnavailable
	}
	// Recover the exact typed terminal. Identical displayed text can be a
	// reference, an interruption, or an ordinary answer. Only its digest tells.
	terminal := aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: p.ReplyText}
	matches := func() bool { return c.TerminalDigest == digest(terminal) }
	if matches() {
		return c, terminal, nil
	}
	if p.ReplyText == aiworkbench.CommerceGoalContent || p.ReplyText == aiworkbench.CommerceLongReplyContent {
		if profile, ok := aiworkbench.DecodeCommerceGoalProfile(c.ModelProfile); ok && profile.ValidReferenceContent(p.ReplyText) {
			terminal.CommerceGoalRef = true
			if matches() {
				return c, terminal, nil
			}
			terminal.CommerceGoalRef = false
		}
	}
	if c.WorkScope.PlainReply == aiworkbench.PlainReplyVersion {
		checkHints := func() bool {
			terminal.ListingSuggested = true
			if matches() {
				return true
			}
			terminal.ListingSuggested = false
			for _, hint := range aiworkbench.PlainRevisionHints() {
				terminal.RevisionHint = hint
				if matches() {
					return true
				}
			}
			terminal.RevisionHint = ""
			return false
		}
		terminal.DirectReplyBinding = c.DirectReplyBinding()
		if terminal.DirectReplyBinding != "" && (matches() || checkHints()) {
			return c, terminal, nil
		}
		terminal.DirectReplyBinding = ""
		if checkHints() {
			return c, terminal, nil
		}
	}
	return c, aiworkbench.PlanTerminal{}, aiworkbench.ErrUnavailable
}

func priorPlainHistory(tx *gorm.DB, owner aiworkbench.Scope, conversation, member string, first, before uint64, modelProfile []byte, work aiworkbench.WorkScope) ([]aiworkbench.Message, error) {
	if first >= before {
		return nil, nil
	}
	goal, haveGoal := aiworkbench.DecodeCommerceGoalProfile(modelProfile)
	shared := haveGoal && goal.Qualified()
	if shared {
		id := agent.ExecutionIdentity{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID, MemberID: member}
		if !goal.AllowsOrdinaryHistory(work, id, conversation) {
			return nil, nil
		}
		// A gap cannot be crossed, even if it belongs to a different member,
		// an uncommitted turn or an unrelated command omitted by plainPairs.
		if before > 2*aiworkbench.PlainReplyPairs {
			first = max(first, before-2*aiworkbench.PlainReplyPairs)
		}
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
	history := make([]aiworkbench.Message, 0, 2*len(pairs))
	for _, p := range pairs {
		previous := command(p.Receipt).ModelProfile
		if haveGoal {
			prior, ok := aiworkbench.DecodeCommerceGoalProfile(previous)
			if !ok || prior != goal {
				break
			}
		} else {
			prior, err := aicapability.DecodeTextProfileSnapshot(previous)
			if err != nil || !profile.Profile.AcceptsPlainReplyHistory(prior.Profile) {
				break
			}
		}
		c, terminal, err := p.verifiedTerminal()
		if shared {
			if err != nil || terminal.DirectReplyBinding == "" || c.CommittedAt == nil || c.CommittedAt.IsZero() ||
				c.SourceSequence+1 != p.ReplySequence || p.ReplySequence+1 != before ||
				c.WorkScope.CommerceGoalRouteRevision != work.CommerceGoalRouteRevision {
				break
			}
			before = c.SourceSequence
		} else if err != nil {
			return nil, err
		}
		history = append(history,
			aiworkbench.Message{ID: c.AssistantMessageID, ConversationID: conversation, Sequence: p.ReplySequence, Author: aiworkbench.AuthorAssistant, Content: p.ReplyText},
			aiworkbench.Message{ID: c.UserMessageID, ConversationID: conversation, Sequence: c.SourceSequence, Author: aiworkbench.AuthorUser, Content: p.UserText})
	}
	slices.Reverse(history)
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

// ResearchListingOrigin returns the original, verified assistant message for
// an exact original USER command. No adjacency, text interpretation or new
// task is involved. candidate also identifies a protected but unverifiable
// origin: callers must never downgrade it to an ordinary manual listing.
func (s *Store) ResearchListingOrigin(ctx context.Context, owner aiworkbench.Scope, conversation, user, member string) (assistant string, candidate bool, err error) {
	return researchListingOrigin(s.db.WithContext(ctx), owner, conversation, user, member)
}

func researchListingOrigin(tx *gorm.DB, owner aiworkbench.Scope, conversation, user, member string) (string, bool, error) {
	protected, err := protectedResearchOrigins(tx, owner, conversation, []string{user})
	if err != nil || !protected[user] {
		return "", false, err
	}
	var pair plainPair
	err = plainPairs(tx, owner, conversation, member).Where("c.user_message_id=?", user).Take(&pair).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", true, nil
	}
	if err != nil {
		return "", true, unavailable(err)
	}
	if pair.Receipt.AssistantMessageID == nil {
		return "", true, nil
	}
	c, _, ok := pair.commerceGoal(*pair.Receipt.AssistantMessageID)
	if !ok || c.UserMessageID != user {
		return "", true, nil
	}
	return c.AssistantMessageID, true, nil
}

// Block manual listing on a commerce reference even if the exact signed pair
// is unavailable to the current member. Legacy plain listing hints stay intact.
func protectedResearchOrigins(tx *gorm.DB, owner aiworkbench.Scope, conversation string, ids []string) (map[string]bool, error) {
	out := make(map[string]bool)
	if len(ids) == 0 {
		return out, nil
	}
	var users []string
	err := tx.Table("ai_workbench.commands AS c").
		Joins("JOIN ai_workbench.messages a ON a.id=c.assistant_message_id AND a.organization_id=c.organization_id AND a.owner_user_id=c.actor_id AND a.conversation_id=c.conversation_id AND a.author_kind='ASSISTANT'").
		Where("c.organization_id=? AND c.actor_id=? AND c.conversation_id=? AND c.operation=? AND c.user_message_id IN ? AND c.planner_model_profile->>'kind'=? AND a.content=?", owner.OrganizationID, owner.ActorID, conversation, messageOperation, ids, aiworkbench.CommerceGoalProfileKind, aiworkbench.CommerceGoalContent).
		Pluck("c.user_message_id", &users).Error
	if err != nil {
		return nil, unavailable(err)
	}
	for _, user := range users {
		out[user] = true
	}
	return out, nil
}
