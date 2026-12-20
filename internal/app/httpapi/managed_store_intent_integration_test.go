//go:build integration

package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
)

func TestManagedStoreIntentThroughChat(t *testing.T) {
	startIsolatedChatPostgres(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
				data, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, "/v1/chat/completions", req.URL.Path)
				require.Contains(t, string(data), "Classify the user's current question only")
				require.Contains(t, string(data), "unknown request")
				require.NotContains(t, string(data), `"tools"`)
				calls.Add(1)
				rec := httptest.NewRecorder()
				rec.Header().Set("Content-Type", "application/json")
				rec.WriteString(`{"id":"store-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"index":0,"message":{"role":"assistant","content":"{\"kind\":\"CLARIFY\",\"status\":\"\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`)
				return rec.Result(), nil
			})
		},
		managedChatProduct: func(t *testing.T, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ agent.Binding, calls, plans *atomic.Int32) {
			call := func(method, path, key, body string, want int) []byte {
				status, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, want, status, string(raw))
				return raw
			}
			require.Equal(t, "AVAILABLE", (aiWorkbenchModule{application: app}).StoreRouteReadiness(t.Context(), "B"))
			create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			var opened struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
			chat := workbenchChatBase + "/" + opened.Conversation.ID
			require.Contains(t, string(call("GET", chat, "", "", 200)), `"plainReplyAvailable":true`)
			require.Zero(t, calls.Load())
			before := snapshotOwnedChannelPointLedger(t, f.owner)
			key := uuid.NewString()
			body := `{"content":"unknown request"}`
			reply := call("POST", chat+"/intent", key, body, 200)
			require.Contains(t, string(reply), `"state":"COMPLETE"`)
			require.JSONEq(t, string(reply), string(call("POST", chat+"/intent", key, body, 200)))
			call("POST", chat+"/intent", key, `{"content":"changed"}`, 409)
			cmd, found, err := app.store.ReplayStoreRoute(t.Context(), aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, opened.Conversation.ID, key, "member-B-admin", "unknown request")
			require.NoError(t, err)
			require.True(t, found)
			fact, err := app.agent.config.Ledger.ReadModelInvocation(t.Context(), "B", cmd.InvocationID)
			require.NoError(t, err)
			require.Equal(t, ai.OperationAIWorkbenchStoreRoute, fact.Operation)
			require.Equal(t, ai.InvocationSucceeded, fact.Outcome)
			require.Equal(t, ai.ModelUsageOnly, fact.BillingMode)
			require.EqualValues(t, 30, fact.TotalTokens)
			require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
			require.EqualValues(t, 1, calls.Load())
			require.Zero(t, plans.Load())
		},
	})
}
