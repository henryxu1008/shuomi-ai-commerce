package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const editedNativeDescription = "A stainless-steel tumbler with a 600 mL capacity and manual flip lid."
const nativeDescriptionFixtureCopy = "This 600 mL stainless-steel tumbler has a manual flip lid."

func TestNativeDescriptionUsesWorkbenchAndDirectLedger(t *testing.T) {
	for _, scenario := range []string{"send", "prepare", "missing", "unknown", "bad-shape", "revoked", "zero-balance"} {
		t.Run(scenario, func(t *testing.T) {
			if scenario == "prepare" {
				testProductAgentOwnersWithFixtures(t, "own content chat qwen daily", nil, nil, &productContentHTTPFixture{
					descriptionStarted: make(chan struct{}), descriptionRelease: make(chan struct{}),
				})
				return
			}
			testProductAgentOwners(t, "own content chat qwen daily")
		})
	}
}

func nativeDescriptionFixtureTransport(t *testing.T, calls *atomic.Int32, fixture *productContentHTTPFixture) http.RoundTripper {
	t.Helper()
	return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		require.Contains(t, r.URL.Host, ".cn-beijing.maas.aliyuncs.com")
		require.Equal(t, "/compatible-mode/v1/responses", r.URL.Path)
		var wire map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.JSONEq(t, `"qwen4-max"`, string(wire["model"]))
		require.JSONEq(t, `{"effort":"none"}`, string(wire["reasoning"]))
		require.JSONEq(t, `false`, string(wire["store"]))
		require.JSONEq(t, `false`, string(wire["background"]))
		require.NotContains(t, wire, "tools")
		require.NotContains(t, wire, "text")
		require.Contains(t, string(wire["instructions"]), "plain-text product description")
		var rawInput string
		require.NoError(t, json.Unmarshal(wire["input"], &rawInput))
		var input struct {
			WorkContext struct {
				Language string `json:"language"`
			}
			Canonical canonicalinspect.Output
		}
		require.NoError(t, json.Unmarshal([]byte(rawInput), &input))
		require.Equal(t, "en-US", input.WorkContext.Language)
		require.Len(t, input.Canonical.Snapshot.Sources, 1)
		require.Contains(t, input.Canonical.Snapshot.Title, "600 mL")
		if strings.Contains(rawInput, afterApplyText) {
			require.EqualValues(t, 2, calls.Add(1))
			require.Equal(t, editedNativeDescription, input.Canonical.Snapshot.Description)
			require.NotContains(t, rawInput, "from the saved tumbler facts")
		} else {
			require.EqualValues(t, 1, calls.Add(1))
		}
		if fixture != nil && fixture.descriptionStarted != nil && calls.Load() == 1 {
			close(fixture.descriptionStarted)
			select {
			case <-fixture.descriptionRelease:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		answer := fmt.Sprintf(`{"description":%q}`, nativeDescriptionFixtureCopy)
		usage := `,"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}`
		switch t.Name()[strings.LastIndex(t.Name(), "/")+1:] {
		case "missing":
			answer = `{"missing":"What information is available about the lid?"}`
		case "unknown":
			usage = ""
		case "bad-shape":
			answer = `{"description":"Duplicate reply","description":"An invalid reply"}`
		}
		payload := fmt.Sprintf(`{"id":"native-description-fixture","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]%s}`, answer, usage)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})
}

func checkNativeDescriptionChat(t *testing.T, ctx context.Context, db *gorm.DB, grants *titleGrants, app *aiWorkbenchApplication,
	server *httptest.Server, binding agent.Binding, calls, planningCalls *atomic.Int32, fixture *productContentHTTPFixture,
) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	scenario := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
	baseline := snapshotOwnedChannelPointLedger(t, db)
	balance := func() int64 {
		var available int64
		require.NoError(t, db.Raw("SELECT COALESCE(SUM(available), 0) FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Scan(&available).Error)
		return available
	}
	initialBalance := balance()
	call := func(method, path, key, body string, want int) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path, owner.ActorID, owner.OrganizationID, key, body)
		require.NoError(t, err)
		require.Equal(t, want, code, string(raw))
		return raw
	}
	create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
	chat := func() string {
		t.Helper()
		var created struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &created))
		return workbenchChatBase + "/" + created.Conversation.ID
	}
	chatPath := chat()
	require.Contains(t, string(call("GET", chatPath, "", "", 200)), `"nativeDescriptionAvailable":true`)
	message, err := json.Marshal(workbenchMessageBody{
		Content: "Write an English description from the saved tumbler facts.",
		TaskSelection: &aiworkbench.TaskSelection{
			Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
		},
		BudgetVersion: aicapability.AuthorizedTextBudgetVersion, PrepareProductContent: scenario == "prepare",
	})
	require.NoError(t, err)
	if scenario == "send" {
		// A recent-history confirmation from a planning route may be stale.
		// It must never force an ordinary native send onto the planner.
		var recent workbenchMessageBody
		require.NoError(t, json.Unmarshal(message, &recent))
		recent.RecentProductHistory = &aiworkbench.ProductHistoryRange{Start: 3, End: 5}
		body, err := json.Marshal(recent)
		require.NoError(t, err)
		key := uuid.NewString()
		call("POST", chatPath+"/messages", key, string(body), 409)
		_, err = app.store.GetCommand(ctx, owner, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.Zero(t, planningCalls.Load())
		require.Zero(t, calls.Load())
	}
	if scenario == "send" || scenario == "prepare" {
		policy := app.agent.config.nativeDescription.sendPolicy
		app.agent.config.nativeDescription.sendPolicy = nil
		key := uuid.NewString()
		call("POST", chat()+"/messages", key, string(message), 503)
		app.agent.config.nativeDescription.sendPolicy = policy
		_, err := app.store.GetCommand(ctx, owner, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	}

	key := uuid.NewString()
	var plan struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(call("POST", chatPath+"/messages", key, string(message), 200), &plan))
	require.NotEmpty(t, plan.ProposalID)
	require.Empty(t, plan.Proposal.EstimatedMicropoints)
	require.Empty(t, plan.Proposal.MaximumMicropoints)
	require.True(t, plan.Proposal.ExecutionAuthorized)
	command, err := app.store.GetCommand(ctx, owner, key)
	require.NoError(t, err)
	require.True(t, command.DirectContentAccepted())
	proposal, err := app.store.GetProposal(ctx, owner, plan.ProposalID)
	require.NoError(t, err)
	require.True(t, proposal.UsesNativeDescriptionExecution())
	require.Equal(t, baseline, snapshotOwnedChannelPointLedger(t, db))
	require.Zero(t, calls.Load())
	require.Zero(t, planningCalls.Load())

	confirm := chatPath + "/proposals/" + plan.ProposalID + "/confirm"
	confirmKey := uuid.NewString()
	if scenario == "revoked" || scenario == "zero-balance" {
		if scenario == "revoked" {
			grants.revoked.Store(true)
			call("POST", confirm, confirmKey, "", 403)
			grants.revoked.Store(false)
		} else {
			require.NoError(t, db.Exec("UPDATE saas_organization_resource_buckets SET available=0 WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Error)
			baseline = snapshotOwnedChannelPointLedger(t, db)
			require.Contains(t, string(call("POST", confirm, confirmKey, "", 409)), "CONTENT_POINTS_INSUFFICIENT")
		}
		_, found, err := app.store.LookupTask(ctx, owner, proposal.ConversationID, plan.ProposalID, confirmKey)
		require.NoError(t, err)
		require.False(t, found)
		require.Equal(t, baseline, snapshotOwnedChannelPointLedger(t, db))
		require.Zero(t, calls.Load())
		require.Zero(t, planningCalls.Load())
		return
	}

	var confirmed struct{ Task workbenchTaskView }
	if fixture != nil && fixture.descriptionStarted != nil {
		type response struct {
			code int
			raw  []byte
			err  error
		}
		done := make(chan response, 1)
		go func() {
			code, raw, err := acquisitionHTTPRequest(server, "POST", confirm, owner.ActorID, owner.OrganizationID, confirmKey, "")
			done <- response{code, raw, err}
		}()
		var running string
		func() {
			defer close(fixture.descriptionRelease)
			select {
			case <-fixture.descriptionStarted:
			case <-time.After(30 * time.Second):
				t.Fatal("description did not reach the fixture")
			}
			var page struct {
				ContentProgressLinks []struct {
					chatContentReviewLink
					Summary struct {
						State       aiworkbench.TaskState
						Description string
					}
				}
				ContentReviewLinks, ContentSubmissionLinks []chatContentReviewLink
			}
			require.NoError(t, json.Unmarshal(call("GET", chatPath, "", "", 200), &page))
			require.Empty(t, page.ContentReviewLinks)
			require.Empty(t, page.ContentSubmissionLinks)
			require.Len(t, page.ContentProgressLinks, 1)
			progress := page.ContentProgressLinks[0]
			require.Equal(t, aiworkbench.TaskRunning, progress.Summary.State)
			require.Empty(t, progress.Summary.Description)
			require.Equal(t, proposal.AssistantMessageID, progress.AssistantMessageID)
			running = progress.TaskID
		}()
		result := <-done
		require.NoError(t, result.err)
		require.Equal(t, 200, result.code)
		require.NoError(t, json.Unmarshal(result.raw, &confirmed))
		require.Equal(t, running, confirmed.Task.ID)
	} else {
		require.NoError(t, json.Unmarshal(call("POST", confirm, confirmKey, "", 200), &confirmed))
	}
	taskPath := workbenchTaskBase + "/" + confirmed.Task.ID
	var current struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("GET", taskPath, "", "", 200), &current))
	require.EqualValues(t, 1, calls.Load(), "task: %+v", current.Task)
	require.Zero(t, planningCalls.Load())
	require.Len(t, current.Task.UsageReceipts, 1)
	stored, err := app.store.GetTask(ctx, owner, current.Task.ID)
	require.NoError(t, err)
	var request agent.Request
	require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
	require.Equal(t, agent.RuntimeADKNativeContentV1, request.RuntimeVersion)
	require.Equal(t, agentconfig.NativeDescriptionPromptVersion, request.PromptVersion)
	require.Empty(t, request.BudgetVersion)
	fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, current.Task.UsageReceipts[0].InvocationID)
	require.NoError(t, err)
	require.Equal(t, stored.ID, fact.BusinessTaskID)
	require.Equal(t, current.Task.AgentRunID, fact.AgentRunID)
	require.Equal(t, aicapability.InvocationDirectSettlementV1, fact.SettlementVersion)
	require.Empty(t, fact.TextEstimate)
	require.Empty(t, request.EstimatedTextApproval)

	var pointOps []string
	require.NoError(t, db.Table("saas_organization_resource_operations").Where("organization_id=? AND operation_type LIKE 'model_point_%'", owner.OrganizationID).
		Pluck("operation_type", &pointOps).Error)
	var holds int64
	require.NoError(t, db.Table("saas_model_text_risk_holds").Where("organization_id=?", owner.OrganizationID).Count(&holds).Error)
	require.Zero(t, holds)
	settled := snapshotOwnedChannelPointLedger(t, db)
	require.Equal(t, "[]", settled["saas_organization_resource_reservations"])
	if scenario == "unknown" {
		require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", current.Task.Reason)
		require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
		require.False(t, current.Task.CanResume)
		require.False(t, current.Task.CanReview)
		require.Empty(t, pointOps)
		require.Equal(t, baseline, settled)
	} else {
		require.Equal(t, []string{"model_point_actual_finalize"}, pointOps)
		require.EqualValues(t, 30, fact.TotalTokens)
		require.True(t, current.Task.UsageReceipts[0].SettlementConfirmed)
		require.NotNil(t, fact.BillableUsage)
		charged, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
		require.NoError(t, err)
		require.Positive(t, charged)
		require.Equal(t, charged, initialBalance-balance())
		t.Logf("trusted synthetic usage %d tokens, %d micropoints", fact.TotalTokens, charged)
		require.NotEqual(t, baseline, settled)
	}
	checkLinks := func(expected ...chatContentReviewLink) {
		t.Helper()
		var page struct{ ContentReviewLinks []chatContentReviewLink }
		require.NoError(t, json.Unmarshal(call("GET", chatPath, "", "", 200), &page))
		require.Equal(t, expected, page.ContentReviewLinks)
	}
	checkLinks()
	if scenario == "unknown" || scenario == "missing" || scenario == "bad-shape" {
		var page struct {
			ContentProgressLinks []struct {
				chatContentReviewLink
				Summary struct {
					State                            aiworkbench.TaskState
					Reason, Description, ReviewState string
				}
			}
			ContentSubmissionLinks []chatContentReviewLink
		}
		require.NoError(t, json.Unmarshal(call("GET", chatPath, "", "", 200), &page))
		require.Empty(t, page.ContentSubmissionLinks)
		require.Len(t, page.ContentProgressLinks, 1)
		progress := page.ContentProgressLinks[0]
		require.Equal(t, current.Task.ID, progress.TaskID)
		require.Equal(t, proposal.AssistantMessageID, progress.AssistantMessageID)
		require.Equal(t, current.Task.State, progress.Summary.State)
		require.Equal(t, current.Task.Reason, progress.Summary.Reason)
		require.Empty(t, progress.Summary.Description+progress.Summary.ReviewState+progress.ReviewID)
	}
	switch scenario {
	case "send", "prepare":
		checkInlineReviewLinks(t, call("GET", chatPath, "", "", 200), proposal, current.Task.ID, "")
		checkNativeDescriptionReview(t, ctx, server, app, owner, binding, taskPath, current.Task, call)
		var readBack struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", taskPath, "", "", 200), &readBack))
		require.NotEmpty(t, readBack.Task.ReviewID)
		checkLinks(chatContentReviewLink{AssistantMessageID: proposal.AssistantMessageID, ProposalID: proposal.ID, TaskID: current.Task.ID, ReviewID: readBack.Task.ReviewID})
	case "missing":
		require.Equal(t, "CONTENT_EVIDENCE_MISSING", current.Task.Reason)
		require.Equal(t, []string{"What information is available about the lid?"}, current.Task.MissingContentEvidence)
		require.False(t, current.Task.CanReview)
		require.False(t, current.Task.CanResume)
		payload, err := json.Marshal(map[string]string{"revision": current.Task.AgentRevision, "feedback": "Generate anyway."})
		require.NoError(t, err)
		call("POST", taskPath+"/resume", uuid.NewString(), string(payload), 503)
	case "bad-shape":
		require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
		require.False(t, current.Task.CanReview)
	}
	require.Contains(t, string(call("POST", confirm, confirmKey, "", 200)), stored.ID)
	require.EqualValues(t, 1, calls.Load())
	require.Zero(t, planningCalls.Load())
	require.Equal(t, settled, snapshotOwnedChannelPointLedger(t, db))
	if scenario == "send" || scenario == "prepare" {
		var original workbenchMessageBody
		require.NoError(t, json.Unmarshal(message, &original))
		grants.revoked.Store(true)
		call("GET", taskPath, "", "", 403)
		grants.revoked.Store(false)
		exerciseAppliedCopy(t, server, owner, chatPath, taskPath, *original.TaskSelection, "native", 0)
		require.EqualValues(t, 2, calls.Load())
		require.Zero(t, planningCalls.Load())
	}
}

func checkNativeDescriptionReview(t *testing.T, ctx context.Context, server *httptest.Server, app *aiWorkbenchApplication, owner aiworkbench.Scope, binding agent.Binding, taskPath string,
	view workbenchTaskView, call func(string, string, string, string, int) []byte,
) {
	t.Helper()
	require.True(t, view.CanReview)
	var submitted struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", taskPath+"/review", uuid.NewString(), "", 200), &submitted))
	checkSummary := func(state, description string) {
		t.Helper()
		var page struct {
			ContentReviewLinks []struct {
				Summary struct{ ReviewState, Description string }
			}
		}
		require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/"+view.ConversationID, "", "", 200), &page))
		require.Len(t, page.ContentReviewLinks, 1)
		require.Equal(t, state, page.ContentReviewLinks[0].Summary.ReviewState)
		require.Equal(t, description, page.ContentReviewLinks[0].Summary.Description)
	}
	checkSummary("pending", nativeDescriptionFixtureCopy)
	path := titleBasePath + "/" + submitted.Task.ReviewID
	candidate := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, "pending", candidate.State)
	require.Nil(t, candidate.Receipt)
	require.NotNil(t, candidate.Content)
	require.Len(t, candidate.Content.After, 1)
	require.Equal(t, "description", candidate.Content.After[0].Field)
	require.Equal(t, nativeDescriptionFixtureCopy, candidate.Content.After[0].Value)
	require.Len(t, candidate.Evidence, 1)
	titleApply(t, server, candidate, uuid.NewString(), 409)
	const editedCopy = editedNativeDescription
	edit, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: candidate.Revision,
		Content: []review.ContentValue{{Field: "description", Value: editedCopy}}})
	require.NoError(t, err)
	edited := titleCall(t, server, "POST", path+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(edit), 200)
	checkSummary("pending", editedCopy)
	accepted := titleDecision(t, server, edited, "accept", owner.ActorID, "", 200)
	checkSummary("accepted", editedCopy)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	checkSummary("applied", editedCopy)
	oldVersion, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
	require.NoError(t, err)
	require.Greater(t, applied.Receipt.ProductVersion, oldVersion)
	reopened := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, applied.Receipt, reopened.Receipt)
	require.Equal(t, editedCopy, reopened.Content.After[0].Value)
	var subject struct{ Subject aiworkbench.Subject }
	require.NoError(t, json.Unmarshal(call("GET", workbenchSubjectBase+"/own_product/"+binding.ContextID, "", "", 200), &subject))
	require.Equal(t, strconv.FormatUint(applied.Receipt.ProductVersion, 10), subject.Subject.CatalogVersion)
	effective, err := app.agent.snapshots.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: binding.ProductKey})
	require.NoError(t, err)
	require.Equal(t, applied.Receipt.ProductVersion, effective.Version)
	require.Equal(t, editedCopy, effective.Snapshot.Description)
}
