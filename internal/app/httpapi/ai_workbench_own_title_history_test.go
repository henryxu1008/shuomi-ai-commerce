package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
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
	var planned, confirmed int
	for _, tc := range []struct {
		voice       string
		reviewFirst bool
		tamper      bool
	}{
		{voice: "Use a neutral voice.", tamper: true},
		{voice: "Use a playful voice."},
		{voice: "Use a neutral voice.", reviewFirst: true},
	} {
		early := miniAllocationFixtureGoal + ". " + tc.voice + " Use a hiking theme."
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		path := workbenchChatBase + "/" + opened.Conversation.ID
		var links []chatContentReviewLink
		turns := []string{early, latest}
		for j, text := range turns {
			body, err := json.Marshal(workbenchMessageBody{Content: text, TaskSelection: &title, BudgetVersion: aicapability.AuthorizedTextBudgetVersion, StoreChoice: &aiworkbench.StoreChoiceInput{Kind: "none"}})
			require.NoError(t, err)
			key := uuid.NewString()
			send := func() []byte {
				return dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, string(body), 200)
			}
			raw := send()
			planned++
			require.JSONEq(t, string(raw), string(send()))
			require.EqualValues(t, planned, plans.Load())
			var result struct{ ProposalID, AssistantMessageID string }
			require.NoError(t, json.Unmarshal(raw, &result))
			require.NotEmpty(t, result.ProposalID, string(raw))
			proposal, reply := result.ProposalID, result.AssistantMessageID
			require.NotEmpty(t, reply)
			require.Len(t, wire, 1)
			request := string(<-wire)
			require.Equal(t, 1, strings.Count(request, early))
			require.Equal(t, j, strings.Count(request, latest))
			if j == 0 && !tc.reviewFirst {
				continue
			}
			if tc.tamper {
				// An edited READY reply must not be accepted on the next confirmation.
				setReply := func(text string) {
					require.NoError(t, f.owner.Table("ai_workbench.messages").Where("id=?", reply).Update("content", text).Error)
				}
				setReply("changed after the original plan")
				status, _, err := acquisitionHTTPRequest(server, "POST", path+"/proposals/"+proposal+"/confirm", "admin", "B", uuid.NewString(), "")
				require.NoError(t, err)
				require.GreaterOrEqual(t, status, 400)
				require.EqualValues(t, 2*confirmed, calls.Load())
				setReply("Review the planned content")
			}
			link := confirmOwnTitleReview(t, server, owner, path, proposal, reply, turns[:j+1], wire, 2*(j+1), "")
			if tc.tamper {
				// Removing title continuity must not remove read-only access to the user's source.
				require.NoError(t, f.owner.Table("ai_workbench.messages").Where("id=?", reply).Update("content", "different result").Error)
				var read struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchTaskBase+"/"+link.TaskID, "", "", 200), &read))
				require.NotNil(t, read.Task.ChatOrigin)
				require.False(t, read.Task.ChatOrigin.ResumeOwnTitle)
				require.NoError(t, f.owner.Table("ai_workbench.messages").Where("id=?", reply).Update("content", "Review the planned content").Error)
			}
			confirmed++
			require.EqualValues(t, 2*confirmed, calls.Load())
			if len(links) > 0 {
				// The fixture replies are identical. Each review must stay with its own turn.
				require.NotEqual(t, links[0].AssistantMessageID, link.AssistantMessageID)
				require.NotEqual(t, links[0].ProposalID, link.ProposalID)
				require.NotEqual(t, links[0].TaskID, link.TaskID)
				require.NotEqual(t, links[0].ReviewID, link.ReviewID)
			}
			links = append(links, link)
			var page struct{ ContentReviewLinks []chatContentReviewLink }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", path, "", "", 200), &page))
			require.ElementsMatch(t, links, page.ContentReviewLinks)
		}
		if tc.reviewFirst {
			exerciseAppliedTitleReturn(t, server, owner, path, title, links, wire)
			planned++
			confirmed++
		}
		t.Logf("voice=%q reviewed turns=%d; original review links and replay verified", tc.voice, len(links))
	}
	require.EqualValues(t, planned, plans.Load())
	require.EqualValues(t, 2*confirmed, calls.Load())
}

func confirmOwnTitleReview(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, path, proposal, reply string, want []string, wire <-chan []byte, before int, savedTitle string) chatContentReviewLink {
	t.Helper()
	key := uuid.NewString()
	confirm := func() []byte {
		return dualTitleHTTP(t, server, owner, "POST", path+"/proposals/"+proposal+"/confirm", key, "", 200)
	}
	var out struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(confirm(), &out))
	require.True(t, out.Task.CanReview, out.Task.Reason)
	require.NotEmpty(t, out.Task.ID)
	checkOrigin := func() {
		var read struct {
			Task struct {
				ID, ConversationID, ProposalID string
				ChatOrigin                     struct {
					MessageID      string
					Before         uint64
					ResumeOwnTitle bool
				}
			}
		}
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchTaskBase+"/"+out.Task.ID, "", "", 200), &read))
		require.Equal(t, out.Task.ID, read.Task.ID)
		require.Equal(t, path, workbenchChatBase+"/"+read.Task.ConversationID)
		require.Equal(t, proposal, read.Task.ProposalID)
		require.NotEmpty(t, read.Task.ChatOrigin.MessageID)
		require.EqualValues(t, before, read.Task.ChatOrigin.Before)
		require.True(t, read.Task.ChatOrigin.ResumeOwnTitle)
	}
	checkOrigin()
	var replay struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(confirm(), &replay))
	require.Equal(t, out.Task.ID, replay.Task.ID)
	require.Len(t, wire, 2)
	for len(wire) > 0 {
		raw := <-wire
		if savedTitle != "" && len(wire) == 0 {
			require.Contains(t, string(raw), savedTitle, "model must receive the adopted title from the product tool")
		}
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
		require.Equal(t, want, requirements)
		require.Equal(t, 1, strings.Count(string(raw), want[len(want)-1]))
	}
	var review struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchTaskBase+"/"+out.Task.ID+"/review", uuid.NewString(), "", 200), &review))
	require.Equal(t, out.Task.ID, review.Task.ID)
	require.NotEmpty(t, review.Task.ReviewID)
	checkOrigin()
	return chatContentReviewLink{AssistantMessageID: reply, ProposalID: proposal, TaskID: out.Task.ID, ReviewID: review.Task.ReviewID}
}

func exerciseAppliedTitleReturn(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, path string, title aiworkbench.TaskSelection, links []chatContentReviewLink, wire <-chan []byte) {
	t.Helper()
	link := links[len(links)-1]
	read := func() *aiworkbench.Subject {
		t.Helper()
		var result struct {
			Task struct {
				ReviewID      string
				TaskSelection aiworkbench.TaskSelection
				ChatOrigin    struct {
					MessageID      string
					ResumeOwnTitle bool
					AppliedContent *appliedContentChoice
				}
			}
		}
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchTaskBase+"/"+link.TaskID, "", "", 200), &result))
		require.Equal(t, link.ReviewID, result.Task.ReviewID)
		require.Equal(t, title, result.Task.TaskSelection)
		require.NotEmpty(t, result.Task.ChatOrigin.MessageID)
		require.False(t, result.Task.ChatOrigin.ResumeOwnTitle)
		v := result.Task.ChatOrigin.AppliedContent
		if v == nil {
			return nil
		}
		require.Equal(t, "planned", v.Route)
		require.Zero(t, v.SellingPointsCount)
		return &v.Subject
	}
	review := titleCall(t, server, "GET", titleBasePath+"/"+link.ReviewID, "admin", "B", "", "", 200)
	accepted := titleDecision(t, server, review, "accept", "admin", "", 200)
	require.Nil(t, read(), "acceptance alone is not publication")
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	newSubject := read()
	require.NotNil(t, newSubject, "the applied title must be resumable against the current product")
	want := title.Subject
	want.CatalogVersion = strconv.FormatUint(applied.Receipt.ProductVersion, 10)
	want.PublicationID = applied.Receipt.PublicationID
	require.NotEqual(t, title.Subject.CatalogVersion, want.CatalogVersion)
	require.Equal(t, want, *newSubject)
	var fresh struct{ Subject aiworkbench.Subject }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchSubjectBase+"/own_product/"+title.Subject.ID, "", "", 200), &fresh))
	require.Equal(t, fresh.Subject, *newSubject)
	next := title
	next.Subject = *newSubject
	const text = miniAllocationFixtureGoal + ". CURRENT_ONLY. Shorten the saved title."
	body, err := json.Marshal(workbenchMessageBody{Content: text, TaskSelection: &next, BudgetVersion: aicapability.AuthorizedTextBudgetVersion, StoreChoice: &aiworkbench.StoreChoiceInput{Kind: "none"}})
	require.NoError(t, err)
	var response struct{ ProposalID, AssistantMessageID string }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", path+"/messages", uuid.NewString(), string(body), 200), &response))
	require.Len(t, wire, 1)
	plan := string(<-wire)
	require.Contains(t, plan, "CURRENT_ONLY")
	require.NotContains(t, plan, "hiking")
	require.NotContains(t, plan, "Keep the earlier style")
	require.NotNil(t, applied.Content)
	require.Len(t, applied.Content.After, 1)
	require.NotEmpty(t, applied.Content.After[0].Value)
	last := confirmOwnTitleReview(t, server, owner, path, response.ProposalID, response.AssistantMessageID, []string{text}, wire, 6, applied.Content.After[0].Value)
	candidate := titleCall(t, server, "GET", titleBasePath+"/"+last.ReviewID, "admin", "B", "", "", 200)
	require.Equal(t, applied.Receipt.ProductVersion, candidate.Input.BaseVersion)
	require.NotNil(t, candidate.Content)
	require.Equal(t, applied.Content.After, candidate.Content.Before)
	var page struct{ ContentReviewLinks []chatContentReviewLink }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", path, "", "", 200), &page))
	require.ElementsMatch(t, append(links, last), page.ContentReviewLinks)
	nextApplied := titleApply(t, server, titleDecision(t, server, candidate, "accept", "admin", "", 200), uuid.NewString(), 200)
	require.NotNil(t, nextApplied.Receipt)
	require.NotEqual(t, applied.Receipt.ProductVersion, nextApplied.Receipt.ProductVersion)
	require.Nil(t, read(), "a subsequent application makes the older receipt stale")
}
