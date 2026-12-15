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

func TestPlannedOwnTitleUserRevisions(t *testing.T) {
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini mini budget allocation", nil, nil,
		&productContentHTTPFixture{ownTitleWire: make(chan []byte, 16)})
}

func exerciseOwnTitleRevisions(t *testing.T, f *acquisitionHTTPFixture, server *httptest.Server, title aiworkbench.TaskSelection, wire chan []byte, calls, plans *atomic.Int32) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	require.Equal(t, "own_product", title.Subject.Kind)
	const latest = miniAllocationFixtureGoal + ". Keep the earlier style. Remove the hiking theme."
	for i, voice := range []string{"Use a neutral voice.", "Use a playful voice."} {
		early := miniAllocationFixtureGoal + ". " + voice + " Use a hiking theme."
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		path := workbenchChatBase + "/" + opened.Conversation.ID
		var proposal, reply string
		for j, text := range []string{early, latest} {
			body, err := json.Marshal(workbenchMessageBody{Content: text, TaskSelection: &title, BudgetVersion: aicapability.AuthorizedTextBudgetVersion, StoreChoice: &aiworkbench.StoreChoiceInput{Kind: "none"}})
			require.NoError(t, err)
			key := uuid.NewString()
			send := func() []byte {
				return dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, string(body), 200)
			}
			raw := send()
			require.JSONEq(t, string(raw), string(send()))
			var result struct{ ProposalID, AssistantMessageID string }
			require.NoError(t, json.Unmarshal(raw, &result))
			require.NotEmpty(t, result.ProposalID, string(raw))
			proposal, reply = result.ProposalID, result.AssistantMessageID
			require.NotEmpty(t, reply)
			require.Len(t, wire, 1)
			request := string(<-wire)
			require.Equal(t, 1, strings.Count(request, early))
			require.Equal(t, j, strings.Count(request, latest))
		}
		if i == 0 {
			// An edited READY reply must not be accepted on the next confirmation.
			setReply := func(text string) {
				require.NoError(t, f.owner.Table("ai_workbench.messages").Where("id=?", reply).Update("content", text).Error)
			}
			setReply("changed after the original plan")
			status, _, err := acquisitionHTTPRequest(server, "POST", path+"/proposals/"+proposal+"/confirm", "admin", "B", uuid.NewString(), "")
			require.NoError(t, err)
			require.GreaterOrEqual(t, status, 400)
			require.Zero(t, calls.Load())
			setReply("Review the planned content")
		}
		key := uuid.NewString()
		confirm := func() []byte {
			return dualTitleHTTP(t, server, owner, "POST", path+"/proposals/"+proposal+"/confirm", key, "", 200)
		}
		var out struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(confirm(), &out))
		require.True(t, out.Task.CanReview, out.Task.Reason)
		require.Contains(t, string(confirm()), out.Task.ID)
		require.EqualValues(t, 2*(i+1), plans.Load())
		require.EqualValues(t, 2*(i+1), calls.Load())
		require.Len(t, wire, 2)
		for len(wire) > 0 {
			raw := <-wire
			var req struct {
				Messages []struct{ Role, Content string }
			}
			require.NoError(t, json.Unmarshal(raw, &req))
			var requirements []string
			for _, m := range req.Messages {
				if m.Role != "user" {
					continue
				}
				var user struct {
					WorkContext aiworkbench.ProductTaskContext
				}
				require.NoError(t, json.Unmarshal([]byte(m.Content), &user))
				requirements = append(requirements, user.WorkContext.UserRequirements...)
			}
			require.Equal(t, []string{early, latest}, requirements)
			require.Equal(t, 1, strings.Count(string(raw), latest))
		}
		var review struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchTaskBase+"/"+out.Task.ID+"/review", uuid.NewString(), "", 200), &review))
		require.NotEmpty(t, review.Task.ReviewID)
		var page struct{ ContentReviewLinks []chatContentReviewLink }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", path, "", "", 200), &page))
		require.Equal(t, []chatContentReviewLink{{AssistantMessageID: reply, ProposalID: proposal, TaskID: out.Task.ID, ReviewID: review.Task.ReviewID}}, page.ContentReviewLinks)
		t.Logf("case %d: both generated requests preserve both turns; original review link and replay verified", i+1)
	}
}
