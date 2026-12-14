//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestPlainReplyHTTP(t *testing.T) {
	startIsolatedChatPostgres(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true,
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				var body struct {
					Messages []struct{ Role, Content string }
					Tools    json.RawMessage
				}
				require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
				require.Len(t, body.Messages, 2)
				require.Equal(t, "system", body.Messages[0].Role)
				require.Equal(t, plainReplySystem, body.Messages[0].Content)
				require.Equal(t, "user", body.Messages[1].Role)
				require.Equal(t, "hello", body.Messages[1].Content)
				require.Empty(t, body.Tools)
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				res.WriteString(`{"id":"fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"index":0,"message":{"role":"assistant","content":"Hello there!"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`)
				return res.Result(), nil
			})
		},
		exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			call := func(method, path, key, body string, status int) []byte {
				code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, status, code, string(raw))
				return raw
			}
			var created struct{ Conversation aiworkbench.Conversation }
			create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &created))
			path := workbenchChatBase + "/" + created.Conversation.ID
			require.Contains(t, string(call("GET", path, "", "", 200)), `"plainReplyAvailable":true`)
			const text = `{"plainReply":"chat-plain-reply-v1","content":"hello"}`
			call("POST", path+"/messages", uuid.NewString(), `{"plainReply":"chat-plain-reply-v1","content":"hello","storeChoice":null}`, 400)
			require.Zero(t, calls.Load())
			key := uuid.NewString()
			receipt := call("POST", path+"/messages", key, text, 200)
			require.Contains(t, string(receipt), `"state":"COMPLETE"`)
			require.JSONEq(t, string(receipt), string(call("GET", path+"/plain-replies/"+key, "", "", 200)))
			require.JSONEq(t, string(receipt), string(call("POST", path+"/messages", key, text, 200)))
			call("POST", path+"/messages", key, `{"plainReply":"chat-plain-reply-v1","content":"changed"}`, 409)
			detail := call("GET", path, "", "", 200)
			var view struct {
				Messages  []aiworkbench.Message
				Proposals []json.RawMessage
			}
			require.NoError(t, json.Unmarshal(detail, &view))
			require.Len(t, view.Messages, 2)
			require.Empty(t, view.Proposals)
			require.Equal(t, "hello", view.Messages[0].Content)
			require.Equal(t, "Hello there!", view.Messages[1].Content)
			require.EqualValues(t, 1, calls.Load())
			require.Zero(t, plans.Load())
			cmd, err := app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
			require.NoError(t, err)
			require.Equal(t, cmd.AssistantMessageID, view.Messages[1].ID)
			usage, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", cmd.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, aicapability.ModelUsageOnly, usage.BillingMode)
			require.EqualValues(t, 30, usage.TotalTokens)
			require.Equal(t, cmd.InputHash, usage.InputHash)
			call("GET", workbenchChatBase+"/"+uuid.NewString()+"/plain-replies/"+key, "", "", 404)
			originalOrg := app.plainReplyOrganizationID
			app.plainReplyOrganizationID = "A"
			require.Contains(t, string(call("GET", path, "", "", 200)), `"plainReplyAvailable":false`)
			require.JSONEq(t, `{"code":"PLAIN_REPLY_UNAVAILABLE","messageAccepted":false}`, string(call("POST", path+"/messages", uuid.NewString(), text, 409)))
			app.plainReplyOrganizationID = originalOrg
			require.EqualValues(t, 1, calls.Load())
		},
	})
}
