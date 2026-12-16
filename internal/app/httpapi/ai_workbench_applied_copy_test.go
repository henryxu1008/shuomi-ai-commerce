package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

const afterApplyText = "CURRENT_COPY_ONLY. Shorten the saved wording."

// Read the public task, reselect the published product, and send a new
// instruction through the ordinary Chat handlers, just as a user would.
func exerciseAppliedCopy(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, chat, taskPath string, original aiworkbench.TaskSelection, route string, count int, grants ...*titleGrants) aiworkbench.Subject {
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
		missing, err := json.Marshal(request)
		require.NoError(t, err)
		dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(missing), 400)
		request["revisionTaskId"] = uuid.NewString()
		wrong, err := json.Marshal(request)
		require.NoError(t, err)
		dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(wrong), 409)
		request["revisionTaskId"] = strings.TrimPrefix(taskPath, workbenchTaskBase+"/")
		other := next
		other.Parameters.TargetLanguage = "fr-FR"
		request["taskSelection"] = other
		foreign, err := json.Marshal(request)
		require.NoError(t, err)
		dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(foreign), 409)
		request["taskSelection"] = next
		request["requestedSellingPointPosition"] = nil
		nullPosition, _ := json.Marshal(request)
		dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(nullPosition), 400)
		request["requestedSellingPointPosition"] = 2
		create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
		var second struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create), &second))
		different, _ := json.Marshal(request)
		dualTitleHTTP(t, server, owner, "POST", workbenchChatBase+"/"+second.Conversation.ID+"/messages", uuid.NewString(), string(different), 409)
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
	if strings.HasSuffix(t.Name(), "/history") || strings.HasSuffix(t.Name(), "/history-apply") {
		exerciseCopyHistory(t, server, owner, chat, applied, candidate, body)
		return fresh.Subject
	}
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
		var page struct {
			ContentReviewLinks []struct {
				ReviewID, AssistantMessageID string
				Summary                      struct {
					VersionChange *struct{ Before, After aiworkbench.Subject }
				}
			}
		}
		require.NoError(t, json.Unmarshal(call("GET", chat+"?limit=50", "", ""), &page))
		changes := map[string][2]aiworkbench.Subject{}
		var assistant string
		for _, link := range page.ContentReviewLinks {
			if v := link.Summary.VersionChange; v != nil {
				changes[link.ReviewID] = [2]aiworkbench.Subject{v.Before, v.After}
				if link.ReviewID == submitted.Task.ReviewID {
					assistant = link.AssistantMessageID
				}
			}
		}
		expected := projection.Subject
		expected.CatalogVersion = strconv.FormatUint(result.Receipt.ProductVersion, 10)
		expected.PublicationID = result.Receipt.PublicationID
		require.Equal(t, [2]aiworkbench.Subject{original.Subject, projection.Subject}, changes[task.ReviewID])
		require.Equal(t, [2]aiworkbench.Subject{projection.Subject, expected}, changes[submitted.Task.ReviewID])
		if len(grants) == 1 {
			exerciseRestoredPoint(t, server, owner, chat, assistant, submitted.Task.ID, result, grants[0])
		}
	}
	if route == "direct" && next.Parameters.Title && (next.Parameters.TargetLanguage == "ja-JP" || !next.Parameters.SellingPoints && next.Parameters.Description) {
		exerciseRestoredCopy(t, server, owner, chat, submitted.Task.ID, candidate)
	}
	if route == "direct" && original.Parameters.TargetLanguage == "de-DE" && original.Parameters.Title && original.Parameters.Description {
		narrow := next
		narrow.Parameters.SellingPoints = false
		narrow.Parameters.Description = false
		revision := workbenchMessageBody{RevisionTaskID: strings.TrimPrefix(taskPath, workbenchTaskBase+"/"), TaskSelection: &narrow, Content: afterApplyText, PrepareProductContent: true, StoreChoice: body.StoreChoice, BudgetVersion: body.BudgetVersion}
		update, err := json.Marshal(revision)
		require.NoError(t, err)
		var second struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), string(update)), &second))
		require.NotEmpty(t, second.ProposalID)
		var nextTask struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", chat+"/proposals/"+second.ProposalID+"/confirm", uuid.NewString(), ""), &nextTask))
		require.True(t, nextTask.Task.CanReview, nextTask.Task.Reason)
		path := workbenchTaskBase + "/" + nextTask.Task.ID
		var nextReview struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", path+"/review", uuid.NewString(), ""), &nextReview))
		p := titleCall(t, server, "GET", titleBasePath+"/"+nextReview.Task.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Len(t, p.Content.After, 1)
		require.Equal(t, applied.Content.After[:1], p.Content.Before)
		require.Equal(t, "title", p.Content.After[0].Field)
		accepted := titleDecision(t, server, p, "accept", owner.ActorID, "", 200)
		got := titleApply(t, server, accepted, uuid.NewString(), 200)
		require.NotNil(t, got.Receipt)
		var last struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", path, "", ""), &last))
		require.NotNil(t, last.Task.ChatOrigin)
		require.NotNil(t, last.Task.ChatOrigin.AppliedContent)
		require.Equal(t, got.Receipt.PublicationID, last.Task.ChatOrigin.AppliedContent.Subject.PublicationID)
		// Start a real third turn with the newly applied title. Prior direct
		// copy requests must not be replayed as the new user's instruction.
		revision.RevisionTaskID = nextTask.Task.ID
		narrow.Subject = last.Task.ChatOrigin.AppliedContent.Subject
		revision.Content = afterApplyText + " THIRD_TITLE"
		thirdRaw, err := json.Marshal(revision)
		require.NoError(t, err)
		var third struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), string(thirdRaw)), &third))
		require.NotEmpty(t, third.ProposalID)
		var thirdTask struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", chat+"/proposals/"+third.ProposalID+"/confirm", uuid.NewString(), ""), &thirdTask))
		require.True(t, thirdTask.Task.CanReview, thirdTask.Task.Reason)
		var proposed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+thirdTask.Task.ID+"/review", uuid.NewString(), ""), &proposed))
		thirdView := titleCall(t, server, "GET", titleBasePath+"/"+proposed.Task.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, got.Content.After, thirdView.Content.Before)
		require.Equal(t, "600-ml-Edelstahlflasche", thirdView.Content.After[0].Value)
		require.Nil(t, thirdView.Receipt)
	}
	return fresh.Subject
}
