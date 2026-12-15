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
	var plan struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), string(raw)), &plan))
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
	return fresh.Subject
}
