package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
)

func TestConversationHistoryPagesStayReadableWithinWireLimit(t *testing.T) {
	f := newAcquisitionHTTPFixture(t)
	require.NoError(t, workstore.InstallSchema(f.owner))
	store, err := workstore.New(f.owner)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "operator"}
	const member = "member-B-operator"
	ctx := authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID,
		EffectiveMemberID: member, TokenExpiresAt: time.Now().Add(time.Hour),
	})
	general := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	conversation, _, err := store.CreateScoped(ctx, scope, uuid.NewString(), aiworkbench.CreateInput{
		Selection: &aiworkbench.ScopeSelection{Kind: "general"}, MemberID: member,
	}, &general, nil)
	require.NoError(t, err)
	// An assistant message without a command receipt is intentionally hidden.
	// Build complete ordinary turns with the store, without calling a provider.
	const turns = 17
	reply := strings.Repeat("A", 16<<10)
	for turn := range turns {
		key := uuid.NewString()
		input := aiworkbench.MessageInput{Content: "prompt " + strconv.Itoa(turn), PlainReply: aiworkbench.PlainReplyVersion}
		_, _, err := store.AppendUser(ctx, scope, conversation.ID, key, input, func(history []aiworkbench.Message, _ string) (aiworkbench.PreparedPlan, error) {
			return aiworkbench.PreparedPlan{
				MemberID: member, InputHash: strings.Repeat("a", 64), ModelProfile: []byte(`{"profile_id":"synthetic-history"}`),
				Deadline: time.Now().Add(time.Minute), HistoryStartSequence: history[0].Sequence,
				FrozenScope: &aiworkbench.FrozenScope{Owner: scope, ConversationID: conversation.ID, MemberID: member, Scope: general},
			}, nil
		})
		require.NoError(t, err)
		_, _, err = store.CompletePlan(ctx, scope, key, aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: reply})
		require.NoError(t, err)
	}

	seen := map[uint64]bool{}
	before := ""
	for pageNumber := 0; pageNumber < 2*turns; pageNumber++ {
		path := "/conversation?limit=50"
		if before != "" {
			path += "&before=" + before
		}
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Params = gin.Params{{Key: "conversation_id", Value: conversation.ID}}
		(&aiWorkbenchApplication{store: store}).getConversation(c, ctx, scope)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.LessOrEqual(t, response.Body.Len(), 256<<10)
		var page struct {
			Messages []aiworkbench.Message `json:"messages"`
			Before   string                `json:"before"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
		require.NotEmpty(t, page.Messages)
		for _, message := range page.Messages {
			require.False(t, seen[message.Sequence], "message repeated across page cursor")
			if message.Sequence%2 == 0 {
				require.Equal(t, aiworkbench.AuthorAssistant, message.Author)
				require.Equal(t, reply, message.Content)
			} else {
				require.Equal(t, aiworkbench.AuthorUser, message.Author)
				require.Equal(t, "prompt "+strconv.FormatUint(message.Sequence/2, 10), message.Content)
			}
			seen[message.Sequence] = true
		}
		if page.Before == "" {
			require.Positive(t, pageNumber, "17 full-size replies must span pages")
			break
		}
		cursor, err := strconv.ParseUint(page.Before, 10, 64)
		require.NoError(t, err)
		require.Equal(t, page.Messages[0].Sequence, cursor, "cursor must include every omitted older message")
		before = page.Before
	}
	require.Len(t, seen, 2*turns)
}

func TestConversationHistorySingleCursorReadsOriginalUserMessage(t *testing.T) {
	f := newAcquisitionHTTPFixture(t)
	require.NoError(t, workstore.InstallSchema(f.owner))
	store, err := workstore.New(f.owner)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "operator"}
	conversation, _, err := store.Create(context.Background(), scope, uuid.NewString(), aiworkbench.CreateInput{})
	require.NoError(t, err)
	original := uuid.NewString()
	for seq, id := range map[int]string{1: original, 2: uuid.NewString(), 3: uuid.NewString()} {
		require.NoError(t, f.owner.Exec(`INSERT INTO ai_workbench.messages
			(id, organization_id, owner_user_id, conversation_id, sequence, author_kind, content, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, scope.OrganizationID, scope.ActorID,
			conversation.ID, seq, "USER", "repeated instruction", time.Now().UTC()).Error)
	}
	load := func(requester aiworkbench.Scope) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/conversation?limit=1&before=2", nil)
		c.Params = gin.Params{{Key: "conversation_id", Value: conversation.ID}}
		(&aiWorkbenchApplication{store: store}).getConversation(c, context.Background(), requester)
		return rec
	}
	got := load(scope)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	var page struct{ Messages []aiworkbench.Message }
	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &page))
	require.Len(t, page.Messages, 1)
	require.Equal(t, original, page.Messages[0].ID)
	require.Equal(t, uint64(1), page.Messages[0].Sequence)
	other := load(aiworkbench.Scope{OrganizationID: "B", ActorID: "another"})
	require.Equal(t, http.StatusNotFound, other.Code, other.Body.String())
	require.NotContains(t, other.Body.String(), "repeated instruction")
}
