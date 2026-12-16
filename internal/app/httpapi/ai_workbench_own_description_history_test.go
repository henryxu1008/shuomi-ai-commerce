package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

// Exercise the same saved product and admitted Mini route as the title fixture.
func exerciseOwnDescriptionRevisions(t *testing.T, server *httptest.Server, title aiworkbench.TaskSelection, wire <-chan []byte, calls, plans *atomic.Int32) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	description := title
	description.Parameters.Title, description.Parameters.Description = false, true
	open := func(t *testing.T) string {
		t.Helper()
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		return workbenchChatBase + "/" + opened.Conversation.ID
	}
	t.Run("description after title", func(t *testing.T) {
		path := open(t)
		planned, generated := plans.Load(), calls.Load()
		before := miniAllocationFixtureGoal + ". Keep the title playful."
		early, update := miniDescriptionGoal+". Use a warm voice.", miniDescriptionGoal+". Keep it brief."
		var result struct{ ProposalID, AssistantMessageID string }
		for i, text := range []string{before, early, update} {
			selection := &description
			if i == 0 {
				selection = &title
			}
			raw, err := json.Marshal(workbenchMessageBody{Content: text, TaskSelection: selection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
			require.NoError(t, err)
			key := uuid.NewString()
			send := func() []byte { return dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, string(raw), 200) }
			out := send()
			require.JSONEq(t, string(out), string(send()))
			require.NoError(t, json.Unmarshal(out, &result))
			require.NotEmpty(t, result.ProposalID)
			require.Len(t, wire, 1)
			request := string(<-wire)
			require.Equal(t, i == 0, strings.Contains(request, before))
			require.Equal(t, i >= 1, strings.Contains(request, early))
			require.Equal(t, i == 2, strings.Contains(request, update))
		}
		key := uuid.NewString()
		confirm := func() []byte {
			return dualTitleHTTP(t, server, owner, "POST", path+"/proposals/"+result.ProposalID+"/confirm", key, "", 200)
		}
		var out, replay struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(confirm(), &out))
		require.True(t, out.Task.CanReview, out.Task.Reason)
		require.NoError(t, json.Unmarshal(confirm(), &replay))
		require.Equal(t, out.Task.ID, replay.Task.ID)
		require.Len(t, wire, 2)
		for range 2 {
			raw := string(<-wire)
			require.NotContains(t, raw, before)
			require.Equal(t, 1, strings.Count(raw, early))
			require.Equal(t, 1, strings.Count(raw, update))
			require.Less(t, strings.Index(raw, early), strings.Index(raw, update))
		}
		var review struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchTaskBase+"/"+out.Task.ID+"/review", uuid.NewString(), "", 200), &review))
		require.NotEmpty(t, review.Task.ReviewID)
		var page struct{ ContentReviewLinks []chatContentReviewLink }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", path, "", "", 200), &page))
		require.Contains(t, page.ContentReviewLinks, chatContentReviewLink{AssistantMessageID: result.AssistantMessageID, ProposalID: result.ProposalID, TaskID: out.Task.ID, ReviewID: review.Task.ReviewID})
		require.Equal(t, planned+3, plans.Load())
		require.Equal(t, generated+2, calls.Load())
		pending := titleCall(t, server, "GET", titleBasePath+"/"+review.Task.ReviewID, "admin", "B", "", "", 200)
		applied := titleApply(t, server, titleDecision(t, server, pending, "accept", "admin", "", 200), uuid.NewString(), 200)
		require.NotNil(t, applied.Receipt)
		description.Subject = exerciseAppliedCopy(t, server, owner, path, workbenchTaskBase+"/"+out.Task.ID, description, "planned", 0)
		require.Len(t, wire, 3)
		for range 3 {
			request := string(<-wire)
			require.Contains(t, request, afterApplyText)
			require.NotContains(t, request, early)
			require.NotContains(t, request, update)
		}

	})
	t.Run("confirmed recent descriptions", func(t *testing.T) {
		path := open(t)
		initial := plans.Load()
		send := func(text, key string, recent *aiworkbench.ProductHistoryRange, status int) []byte {
			t.Helper()
			b, err := json.Marshal(workbenchMessageBody{Content: text, TaskSelection: &description, BudgetVersion: aicapability.AuthorizedTextBudgetVersion, RecentProductHistory: recent})
			require.NoError(t, err)
			return dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, string(b), status)
		}
		// On this constrained fixture, only the first instruction is long.
		// The selected suffix leaves room for one more short follow-up.
		first := miniDescriptionGoal + ". " + uuid.NewString() + " " + strings.Repeat("x", 610)
		second := miniDescriptionGoal + ". " + uuid.NewString() + " "
		third := miniDescriptionGoal + ". " + uuid.NewString() + " "
		for _, text := range []string{first, second} {
			send(text, uuid.NewString(), nil, 200)
			require.Len(t, wire, 1)
			<-wire
		}
		key := uuid.NewString()
		var offer struct {
			RecentProductHistory aiworkbench.ProductHistoryRange
		}
		require.NoError(t, json.Unmarshal(send(third, key, nil, 413), &offer))
		r := offer.RecentProductHistory
		require.Equal(t, aiworkbench.ProductHistoryRange{Start: 3, End: 5}, r)
		stale := r
		stale.End += 2
		send(third, key, &stale, 409)
		require.Empty(t, wire)
		require.Equal(t, initial+2, plans.Load())
		out := send(third, key, &r, 200)
		require.JSONEq(t, string(out), string(send(third, key, &r, 200)))
		require.Len(t, wire, 1)
		quoted := string(<-wire)
		require.NotContains(t, quoted, first)
		require.Contains(t, quoted, second)
		require.Contains(t, quoted, third)
		next := miniDescriptionGoal + ". Keep only verified facts."
		send(next, uuid.NewString(), nil, 200)
		require.Len(t, wire, 1)
		continued := string(<-wire)
		require.NotContains(t, continued, first)
		for _, text := range []string{second, third, next} {
			require.Contains(t, continued, text)
		}
		require.Equal(t, initial+4, plans.Load())
	})
}
