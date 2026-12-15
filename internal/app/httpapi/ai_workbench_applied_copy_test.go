package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

const afterApplyText = "CURRENT_COPY_ONLY. Shorten the saved wording."

// Read the public task, reselect the published product, and send a new
// instruction through the ordinary Chat handlers, just as a user would.
func exerciseAppliedCopy(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, chat, taskPath string, original aiworkbench.TaskSelection, route string, count int) aiworkbench.Subject {
	t.Helper()
	call := func(method, path, key, body string) []byte {
		t.Helper()
		return dualTitleHTTP(t, server, owner, method, path, key, body, 200)
	}
	var opened struct {
		Task struct {
			ReviewID      string
			TaskSelection aiworkbench.TaskSelection
			ChatOrigin    struct {
				ResumeOwnTitle bool
				AppliedContent *struct {
					Subject            aiworkbench.Subject
					Route              string
					SellingPointsCount int
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal(call("GET", taskPath, "", ""), &opened))
	task := opened.Task
	require.Equal(t, original, task.TaskSelection)
	require.False(t, task.ChatOrigin.ResumeOwnTitle)
	projection := task.ChatOrigin.AppliedContent
	require.NotNil(t, projection, "missing applied %s selection", route)
	require.Equal(t, route, projection.Route)
	require.Equal(t, count, projection.SellingPointsCount)
	applied := titleCall(t, server, "GET", titleBasePath+"/"+task.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.NotNil(t, applied.Receipt)
	require.NotNil(t, applied.Content)
	var fresh struct{ Subject aiworkbench.Subject }
	require.NoError(t, json.Unmarshal(call("GET", workbenchSubjectBase+"/own_product/"+original.Subject.ID, "", ""), &fresh))
	require.Equal(t, fresh.Subject, projection.Subject)
	require.Equal(t, strconv.FormatUint(applied.Receipt.ProductVersion, 10), projection.Subject.CatalogVersion)
	require.Equal(t, applied.Receipt.PublicationID, projection.Subject.PublicationID)
	next := task.TaskSelection
	next.Subject = projection.Subject
	body := workbenchMessageBody{TaskSelection: &next, Content: afterApplyText, StoreChoice: &aiworkbench.StoreChoiceInput{Kind: "none"}, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
	if count > 0 {
		body.RequestedSellingPointsCount = &projection.SellingPointsCount
	} else if route == "direct" {
		body.PrepareProductContent = true
	} else if route == "planned" {
		body.Content = miniDescriptionGoal + ". " + afterApplyText
	}
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	targeted := count == 2 && next.Parameters.SellingPointsOnly()
	var request map[string]any
	if targeted {
		require.NoError(t, json.Unmarshal(raw, &request))
		request["requestedSellingPointPosition"] = 2
		raw, err = json.Marshal(request)
		require.NoError(t, err)
	}
	messageKey := uuid.NewString()
	var plan struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", messageKey, string(raw)), &plan))
	if targeted {
		require.Contains(t, string(call("POST", chat+"/messages", messageKey, string(raw))), plan.ProposalID)
		request["requestedSellingPointPosition"] = 1
		other, err := json.Marshal(request)
		require.NoError(t, err)
		dualTitleHTTP(t, server, owner, "POST", chat+"/messages", messageKey, string(other), 409)
	}
	require.NotEmpty(t, plan.ProposalID)
	var sent struct{ Task workbenchTaskView }
	key := uuid.NewString()
	confirm := func() []byte { return call("POST", chat+"/proposals/"+plan.ProposalID+"/confirm", key, "") }
	require.NoError(t, json.Unmarshal(confirm(), &sent))
	require.True(t, sent.Task.CanReview, sent.Task.Reason)
	require.Contains(t, string(confirm()), sent.Task.ID)
	var submitted struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+sent.Task.ID+"/review", uuid.NewString(), ""), &submitted))
	require.NotEmpty(t, submitted.Task.ReviewID)
	require.NotEqual(t, task.ReviewID, submitted.Task.ReviewID)
	candidate := titleCall(t, server, "GET", titleBasePath+"/"+submitted.Task.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, applied.Receipt.ProductVersion, candidate.Input.BaseVersion)
	require.NotNil(t, candidate.Content)
	require.Equal(t, applied.Content.Selection, candidate.Content.Selection)
	require.Equal(t, applied.Content.After, candidate.Content.Before)
	require.Nil(t, candidate.Receipt)
	if targeted {
		var before, after []string
		require.NoError(t, json.Unmarshal([]byte(candidate.Content.Before[0].Value), &before))
		require.NoError(t, json.Unmarshal([]byte(candidate.Content.After[0].Value), &after))
		require.Equal(t, []string{before[0], "Made with stainless steel."}, after)
		edit, err := json.Marshal(map[string]any{"action": "edit", "expected_revision": candidate.Revision,
			"content": []map[string]string{{"field": "selling_points", "value": `["Changed first","Made with stainless steel."]`}}})
		require.NoError(t, err)
		path := titleBasePath + "/" + submitted.Task.ReviewID
		titleCall(t, server, "POST", path+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(edit), 400)
		accepted := titleDecision(t, server, candidate, "accept", owner.ActorID, "", 200)
		result := titleApply(t, server, accepted, uuid.NewString(), 200)
		require.NotNil(t, result.Receipt)
		require.Equal(t, candidate.Content.After, result.Content.After)
		var latest struct {
			ContentReviewLinks []struct {
				ReviewID string
				Summary  *chatContentSummary
			}
		}
		require.NoError(t, json.Unmarshal(call("GET", chat+"?limit=50", "", ""), &latest))
		var summary *chatContentSummary
		for _, link := range latest.ContentReviewLinks {
			if link.ReviewID == submitted.Task.ReviewID {
				summary = link.Summary
			}
		}
		require.NotNil(t, summary)
		require.Equal(t, 2, summary.SellingPointPosition)
		require.Empty(t, summary.FirstSellingPoint)
		require.Equal(t, after[1], summary.RevisedSellingPoint)
	}
	return fresh.Subject
}
