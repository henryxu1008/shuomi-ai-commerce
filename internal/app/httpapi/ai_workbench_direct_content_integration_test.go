package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUnifiedSavedProductContentHTTP(t *testing.T) {
	t.Run("fixed", func(t *testing.T) {
		for _, number := range []int{0, 1, 2, 5} {
			t.Run(strconv.Itoa(number), func(t *testing.T) {
				testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
			})
		}
	})
}

func checkUnifiedSavedProductContentHTTP(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	projectChat string, selected aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32) {
	t.Helper()
	number, err := strconv.Atoi(t.Name()[strings.LastIndex(t.Name(), "/")+1:])
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	var ordinary struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(raw, &ordinary))
	require.NotEmpty(t, ordinary.Conversation.ID)

	selected.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: number == 0, SellingPoints: number != 0}
	message := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, PrepareProductContent: number == 0}
	if number != 0 {
		message.RequestedSellingPointsCount = &number
	}
	body, err := json.Marshal(message)
	require.NoError(t, err)

	for _, route := range []struct{ name, conversation string }{{"ordinary", ordinary.Conversation.ID}, {"project", projectChat}} {
		t.Run(route.name, func(t *testing.T) {
			path := workbenchChatBase + "/" + route.conversation
			get := func(method, path, key, body string, status int) []byte {
				t.Helper()
				code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, status, code, string(raw))
				return raw
			}
			var page struct{ DirectProductContentAvailable bool }
			require.NoError(t, json.Unmarshal(get("GET", path, "", "", http.StatusOK), &page))
			require.True(t, page.DirectProductContentAvailable)
			before, planningBefore := calls.Load(), planningCalls.Load()
			ledgerBefore := snapshotOwnedChannelPointLedger(t, db)
			messageKey := uuid.NewString()
			var plan struct {
				ProposalID string
				Proposal   workbenchProposalCard
			}
			received := get("POST", path+"/messages", messageKey, string(body), http.StatusOK)
			require.NoError(t, json.Unmarshal(received, &plan))
			require.NotEmpty(t, plan.ProposalID)
			require.True(t, plan.Proposal.ExecutionAuthorized, plan.Proposal.ModeUnavailableReason)
			require.Equal(t, number, plan.Proposal.SellingPointsCount)
			require.Equal(t, before, calls.Load())
			require.Equal(t, planningBefore, planningCalls.Load())
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
			require.JSONEq(t, string(received), string(get("POST", path+"/messages", messageKey, string(body), http.StatusOK)))
			command, err := app.store.GetCommand(ctx, scope, messageKey)
			require.NoError(t, err)
			require.True(t, command.DirectContentAccepted())

			confirmPath, confirmKey := path+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString()
			type outcome struct {
				code int
				body []byte
				err  error
			}
			confirmations := make(chan outcome, 2)
			for range 2 {
				go func() {
					code, raw, err := acquisitionHTTPRequest(server, "POST", confirmPath, "admin", "B", confirmKey, "")
					confirmations <- outcome{code: code, body: raw, err: err}
				}()
			}
			var taskID string
			for range 2 {
				confirmed := <-confirmations
				require.NoError(t, confirmed.err)
				require.Equal(t, http.StatusOK, confirmed.code, string(confirmed.body))
				var reply struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(confirmed.body, &reply))
				require.NotEmpty(t, reply.Task.ID)
				if taskID == "" {
					taskID = reply.Task.ID
				}
				require.Equal(t, taskID, reply.Task.ID)
			}
			stored, err := app.store.GetTask(ctx, scope, taskID)
			require.NoError(t, err)
			var request agent.Request
			require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
			require.True(t, request.ManualReviewOnly)
			run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request.Binding, confirmKey)
			require.NoError(t, err)
			require.True(t, found)
			require.NotEmpty(t, request.RuntimeVersion)
			require.Len(t, run.State.Candidate.Changes, 1)
			change := run.State.Candidate.Changes[0]
			require.NotEmpty(t, change.EvidenceIDs)
			if number == 0 {
				require.Equal(t, "title", change.Field)
			} else {
				require.Equal(t, "selling_points", change.Field)
				var points []string
				require.NoError(t, json.Unmarshal([]byte(change.Value), &points))
				require.Len(t, points, number)
			}
			taskPath := workbenchTaskBase + "/" + taskID
			var reviewed struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(get("POST", taskPath+"/review", uuid.NewString(), "", http.StatusOK), &reviewed))
			require.NotEmpty(t, reviewed.Task.ReviewID)
			require.Equal(t, "pending", reviewed.Task.ReviewState)
			identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			require.True(t, ok)
			binding, err := app.agent.workbenchSelectionBinding(ctx, identity, message.input().WorkScope())
			require.NoError(t, err)
			require.Equal(t, request.Binding, binding, "manual review does not adopt a new version")
			require.Equal(t, before+1, calls.Load())
			require.Equal(t, planningBefore, planningCalls.Load())
			readReservations := func(snapshot map[string]string) int {
				t.Helper()
				var rows []json.RawMessage
				require.NoError(t, json.Unmarshal([]byte(snapshot["saas_organization_resource_reservations"]), &rows))
				return len(rows)
			}
			require.Equal(t, readReservations(ledgerBefore)+1, readReservations(snapshotOwnedChannelPointLedger(t, db)))
		})
	}
}
