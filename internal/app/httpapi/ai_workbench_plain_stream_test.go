//go:build integration

package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
)

func writeMiniReplyChunk(w http.ResponseWriter, model, choices, usage string) {
	_, _ = fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-plain-fixture\",\"created\":1,\"object\":\"chat.completion.chunk\",\"model\":%q,\"choices\":%s,\"usage\":%s}\n\n", model, choices, usage)
	w.(http.Flusher).Flush()
}

func TestPlainReplyStreamTLSPostgres(t *testing.T) {
	startIsolatedChatPostgres(t)
	release := make(chan struct{}, 1)
	aborted := make(chan struct{}, 1)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true,
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			upstream := httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
				mode := calls.Add(1)
				if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Accept") != "text/event-stream" {
					t.Errorf("expected exact negotiated provider request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var in struct {
					Model    string                           `json:"model"`
					Stream   bool                             `json:"stream"`
					Options  map[string]bool                  `json:"stream_options"`
					Format   json.RawMessage                  `json:"response_format"`
					Messages []struct{ Role, Content string } `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.Stream || len(in.Options) != 1 || !in.Options["include_usage"] ||
					in.Model != aicapability.SingleImageMiniModel || string(in.Format) != aicapability.PlainReplyFormat ||
					len(in.Messages) < 2 || in.Messages[0].Content != plainReplySystem {
					t.Errorf("unexpected frozen model envelope: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if mode == 2 && (len(in.Messages) != 4 || in.Messages[2].Role != "assistant" || in.Messages[2].Content != "早安 😃") {
					t.Error("follow-up must have exactly the previous committed answer")
				}
				write := func(choices, usage string) {
					writeMiniReplyChunk(w, in.Model, choices, usage)
				}
				write(`[{"index":0,"delta":{"role":"assistant","content":"{\"answer\":\"早"},"finish_reason":null}]`, "null")
				switch mode {
				case 1:
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				case 2:
					<-r.Context().Done()
					aborted <- struct{}{}
					return
				}
				rest := `[{"index":0,"delta":{"content":"安 😃\",\"listingRequest\":false,\"revisionHint\":\"none\"}"},"finish_reason":"stop"}]`
				if mode == 3 {
					rest = `[{"index":0,"delta":{"content":"安\",\"listingRequest\":false,\"revisionHint\":\"not-admitted\"}"},"finish_reason":"stop"}]`
				}
				write(rest, "null")
				write("[]", `{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}`)
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			t.Cleanup(upstream.Close)
			dest, err := url.Parse(upstream.URL)
			require.NoError(t, err)
			return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
				// Only the fixture's transport changes where bytes are sent.
				// The real guard first sees and verifies the official route.
				local := r.Clone(r.Context())
				local.URL.Scheme, local.URL.Host, local.Host = dest.Scheme, dest.Host, dest.Host
				return upstream.Client().Transport.RoundTrip(local)
			})
		},
		exercise: func(t *testing.T, ctx context.Context, _ *acquisitionHTTPFixture, app *aiWorkbenchApplication,
			server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			call := func(method, path, key, body string, status int) []byte {
				got, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, status, got, string(raw))
				return raw
			}
			var created struct{ Conversation aiworkbench.Conversation }
			create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &created))
			path := workbenchChatBase + "/" + created.Conversation.ID
			require.Contains(t, string(call("GET", path, "", "", 200)), `"plainReplyStreamingAvailable":true`)
			const text = `{"plainReply":"chat-plain-reply-v2","content":"你好"}`
			open := func(attempt context.Context, org, key string) *http.Response {
				r, err := http.NewRequestWithContext(attempt, "POST", server.URL+path+"/messages", strings.NewReader(text))
				require.NoError(t, err)
				r.Header.Set("Authorization", "Bearer admin")
				r.Header.Set("X-Requested-Organization-ID", org)
				r.Header.Set("Idempotency-Key", key)
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Accept", "text/event-stream")
				response, err := server.Client().Do(r)
				require.NoError(t, err)
				return response
			}
			attempt, stop := context.WithTimeout(ctx, 8*time.Second)
			defer stop()
			key := uuid.NewString()
			first := open(attempt, "B", key)
			defer first.Body.Close()
			require.Equal(t, 200, first.StatusCode)
			require.Equal(t, "text/event-stream; charset=utf-8", first.Header.Get("Content-Type"))
			reader := bufio.NewReader(first.Body)
			line, err := reader.ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "event: answer_delta\n", line)
			line, err = reader.ReadString('\n')
			require.NoError(t, err)
			require.Contains(t, line, `"text":"早"`)
			require.NotContains(t, line, "listingRequest")
			require.Zero(t, plans.Load())
			require.Contains(t, string(call("GET", path+"/plain-replies/"+key, "", "", 200)), "READY_TO_DISPATCH")
			detail := string(call("GET", path, "", "", 200))
			require.NotContains(t, detail, "早安")
			foreign := open(attempt, "A", uuid.NewString())
			foreignBody, err := io.ReadAll(foreign.Body)
			foreign.Body.Close()
			require.NoError(t, err)
			require.GreaterOrEqual(t, foreign.StatusCode, 400, string(foreignBody))
			require.NotContains(t, foreign.Header.Get("Content-Type"), "text/event-stream")
			require.NotContains(t, string(foreignBody), "早")
			require.EqualValues(t, 1, calls.Load())
			release <- struct{}{}
			final, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.Contains(t, string(final), `"text":"安 😃"`)
			require.Contains(t, string(final), "event: committed")
			require.NotContains(t, string(final), "revisionHint")
			require.NotContains(t, string(final), "usage")
			saved := call("GET", path+"/plain-replies/"+key, "", "", 200)
			require.Contains(t, string(saved), "COMPLETE")
			require.Contains(t, string(call("GET", path, "", "", 200)), "早安 😃")
			require.JSONEq(t, string(saved), string(call("POST", path+"/messages", key, text, 200)))
			cmd, err := app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
			require.NoError(t, err)
			result, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", cmd.PlannerInvocationID)
			require.NoError(t, err)
			require.EqualValues(t, 30, result.TotalTokens)
			require.Equal(t, aicapability.ModelUsageOnly, result.BillingMode)
			require.True(t, result.UsageKnown)

			canceled, cancel := context.WithCancel(attempt)
			dropKey := uuid.NewString()
			drop := open(canceled, "B", dropKey)
			require.Contains(t, drop.Header.Get("Content-Type"), "text/event-stream")
			line, err = bufio.NewReader(drop.Body).ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "event: answer_delta\n", line)
			cancel()
			drop.Body.Close()
			select {
			case <-aborted:
			case <-attempt.Done():
				t.Fatal("provider was not canceled with observer")
			}
			dropped := call("GET", path+"/plain-replies/"+dropKey, "", "", 200)
			require.NotContains(t, string(dropped), "COMPLETE")
			call("POST", path+"/messages", dropKey, text, 200)
			require.EqualValues(t, 2, calls.Load(), "disconnect recovery must never create another call")

			badKey := uuid.NewString()
			bad := open(attempt, "B", badKey)
			raw, err := io.ReadAll(bad.Body)
			bad.Body.Close()
			require.NoError(t, err)
			require.Contains(t, string(raw), "event: outcome")
			require.NotContains(t, string(raw), "not-admitted")
			require.Contains(t, string(call("GET", path+"/plain-replies/"+badKey, "", "", 200)), "PLANNER_INVALID_OUTPUT")
			badCommand, err := app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, badKey)
			require.NoError(t, err)
			badUsage, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", badCommand.PlannerInvocationID)
			require.NoError(t, err)
			require.True(t, badUsage.UsageKnown)
			require.Equal(t, aicapability.InvocationUsageObservedFailed, badUsage.Outcome)
			require.EqualValues(t, 3, calls.Load())
		},
	})
}
