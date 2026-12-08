package aiworkbench

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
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
