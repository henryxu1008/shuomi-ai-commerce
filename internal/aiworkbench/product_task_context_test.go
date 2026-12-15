package aiworkbench

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestProductTaskContextUsesOriginalUserRequirements(t *testing.T) {
	scope := Scope{OrganizationID: "org-1", ActorID: "actor-1"}
	frozen := &FrozenScope{Owner: scope, MemberID: "member-1", ConversationID: "chat-1",
		Scope: BusinessScope{Version: BusinessScopeVersion, Kind: "general"}}
	command := PlanningCommand{
		Scope: scope, MemberID: frozen.MemberID, ConversationID: frozen.ConversationID, IdempotencyKey: "command-1",
		FrozenScope: frozen, ScopeDigest: frozen.Digest(), UserMessageID: "m3", SourceSequence: 3,
		WorkScope: WorkScope{ProductTaskContext: true},
	}
	requirements := "为 600mL 保温杯写一条英文卖点，单句约 110–140 字符。" +
		strings.Repeat("仅使用已核实的容量与材质。", 16)
	require.Greater(t, len(requirements), 512)
	history := []Message{
		{ID: "m1", ConversationID: frozen.ConversationID, Sequence: 1, Author: AuthorUser, Content: "不要宣称防漏。"},
		{ID: "m2", ConversationID: frozen.ConversationID, Sequence: 2, Author: AuthorAssistant, Content: "为你准备文案。"},
		{ID: "m3", ConversationID: frozen.ConversationID, Sequence: 3, Author: AuthorUser, Content: requirements},
	}
	require.Equal(t, agent.WorkbenchProductTaskContextContract, command.ScopeRef().Contract)
	context, err := command.ProductTaskContext(history)
	require.NoError(t, err)
	require.Equal(t, []string{history[0].Content, history[2].Content}, context.UserRequirements)

	for _, invalid := range [][]Message{history[1:], {history[0], history[2]}, history[:2]} {
		_, err := command.ProductTaskContext(invalid)
		require.ErrorIs(t, err, ErrUnavailable)
	}

	command.WorkScope.ProductTaskContext = false
	require.Equal(t, agent.WorkbenchContextContract, command.ScopeRef().Contract)
	_, err = command.ProductTaskContext(history)
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestDirectTitleHistoryIsBoundToSelectionAndOriginalTurns(t *testing.T) {
	frozen := &FrozenScope{Owner: Scope{OrganizationID: "org", ActorID: "actor"}, MemberID: "member", ConversationID: "chat",
		Scope: BusinessScope{Version: BusinessScopeVersion, Kind: "general"}}
	selection := &TaskSelection{
		Subject:    Subject{Kind: "acquisition", ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "publication-1"},
		Capability: ContentTaskKind, Parameters: reviewproposal.ContentSelection{Title: true, TargetLanguage: "en-US"},
	}
	now := time.Now()
	c := PlanningCommand{
		Scope: frozen.Owner, MemberID: frozen.MemberID, ConversationID: frozen.ConversationID, IdempotencyKey: uuid.NewString(),
		Operation: "chat_message_plan", State: PlanningComplete, Mode: PlanReady, CommittedAt: &now,
		UserMessageID: "u2", AssistantMessageID: "a2", SourceSequence: 3, ProposalID: "proposal",
		RequestFingerprint: strings.Repeat("1", 64), TerminalDigest: strings.Repeat("2", 64),
		FrozenScope: frozen, ScopeDigest: frozen.Digest(),
		WorkScope: WorkScope{ProductTaskContext: true, TaskSelection: selection, DirectContentVersion: DirectContentVersion, HistoryStartSequence: 3},
	}
	history := []Message{
		{ID: "u1", ConversationID: "chat", Sequence: 1, Author: AuthorUser, Content: "Use only verified specifications."},
		{ID: "a1", ConversationID: "chat", Sequence: 2, Author: AuthorAssistant, Content: "Review this proposal."},
		{ID: "u2", ConversationID: "chat", Sequence: 3, Author: AuthorUser, Content: "Keep the product name."},
	}
	require.True(t, c.DirectContentAccepted())
	old, err := c.ProductTaskContext(history[2:])
	require.NoError(t, err)
	require.Equal(t, []string{history[2].Content}, old.UserRequirements)
	c.WorkScope.HistoryStartSequence = 1
	require.False(t, c.DirectContentAccepted(), "v1 cannot be extended")
	c.WorkScope.DirectContentVersion = DirectTitleVersion
	require.False(t, c.DirectContentAccepted(), "v2 requires its own digest")
	frozen.TitleHistoryDigest = TitleHistoryDigest(selection, history)
	c.ScopeDigest = frozen.Digest()
	require.True(t, c.DirectContentAccepted())
	current, err := c.ProductTaskContext(history)
	require.NoError(t, err)
	require.Equal(t, []string{history[0].Content, history[2].Content}, current.UserRequirements)
	history[1].Author = AuthorUser
	_, err = c.ProductTaskContext(history)
	require.ErrorIs(t, err, ErrUnavailable)
	history[1].Author = AuthorAssistant
	selection.Subject.PublicationID = "publication-2"
	_, err = c.ProductTaskContext(history)
	require.ErrorIs(t, err, ErrUnavailable)
	selection.Subject.PublicationID = "publication-1"
	selection.Parameters.TargetLanguage = "de-DE"
	require.False(t, c.DirectContentAccepted())
	selection.Parameters.TargetLanguage = "en-US"
	c.MemberID = "other"
	require.False(t, c.DirectContentAccepted())
}
