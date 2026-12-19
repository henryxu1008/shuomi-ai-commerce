//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

func TestRegisteredOfficialResponsesSwitchesTwoConfiguredTextModels(t *testing.T) {
	startIsolatedChatPostgres(t)
	const token = "fixture-not-a-secret"
	modelA, modelB := "gpt-5.4-mini-2026-03-17", "gpt-5.4-2026-03-05"
	const modelWithOnlyLegacyReady = "fixture-old-2026-03-01"
	type seen struct {
		Route      string                           `json:"-"`
		Model      string                           `json:"model"`
		Input      []aicapability.PlainReplyMessage `json:"input"`
		Store      *bool                            `json:"store"`
		Background *bool                            `json:"background"`
		Stream     bool                             `json:"stream"`
		MaxTokens  int                              `json:"max_output_tokens"`
		Tools      json.RawMessage                  `json:"tools"`
		Prior      json.RawMessage                  `json:"previous_response_id"`
		Reasoning  json.RawMessage                  `json:"reasoning"`
		Text       json.RawMessage                  `json:"text"`
	}
	sent := make(chan seen, 12)
	var cut atomic.Bool
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true, registeredChat: true, transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				require.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
				if r.URL.String() == "https://api.openai.com/v1/chat/completions" {
					var old struct {
						Model    string
						Messages []aicapability.PlainReplyMessage
					}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&old))
					require.Contains(t, []string{modelB, modelWithOnlyLegacyReady}, old.Model)
					sent <- seen{Route: r.URL.Path, Model: old.Model, Input: old.Messages}
					resp := httptest.NewRecorder()
					resp.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(resp, `{"id":"legacy-fallback-fixture","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":"Explicit legacy fallback"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}}`, old.Model)
					return resp.Result(), nil
				}
				require.Equal(t, "https://api.openai.com/v1/responses", r.URL.String())
				require.Equal(t, "application/json", r.Header.Get("Content-Type"))
				var req seen
				require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
				require.NotNil(t, req.Store)
				require.False(t, *req.Store)
				require.NotNil(t, req.Background)
				require.False(t, *req.Background)
				require.Empty(t, req.Tools)
				require.Empty(t, req.Prior)
				if req.Model == modelA {
					require.JSONEq(t, `{"effort":"none"}`, string(req.Reasoning))
				} else {
					require.Empty(t, req.Reasoning)
				}
				require.Empty(t, req.Text)
				require.Contains(t, []string{modelA, modelB}, req.Model)
				require.Positive(t, req.MaxTokens)
				require.Equal(t, req.Stream, r.Header.Get("Accept") == "text/event-stream")
				req.Route = r.URL.Path
				sent <- req
				text, _ := json.Marshal("Registered reply via " + req.Model)
				body := []byte(fmt.Sprintf(`{"id":"resp_fixture_reg","object":"response","model":%q,"service_tier":"default","status":"completed","output":[{"id":"msg_fixture_reg","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`, req.Model, text))
				res := httptest.NewRecorder()
				if !req.Stream {
					res.Header().Set("Content-Type", "application/json")
					_, _ = res.Write(body)
				} else {
					res.Header().Set("Content-Type", "text/event-stream")
					var frames strings.Builder
					require.NoError(t, responsewire.WriteMiniPlainFixtureStream(&frames, body))
					out := frames.String()
					if cut.Load() {
						pos := strings.Index(out, "event: response.completed")
						require.Positive(t, pos)
						out = out[:pos]
					}
					_, _ = res.WriteString(out)
				}
				return res.Result(), nil
			})
		},
		exercise: func(t *testing.T, ctx context.Context, _ *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			reader := app.agent.config.CurrentTextPolicies.(qualified.SharedTextReader)
			settings := reader.Service.(*d.SharedModelService).RegisteredChat
			require.NotNil(t, settings)
			settings.OfficialResponsesModels = []d.RegisteredOfficialResponsesModel{
				{Model: modelA, TextOnly: true, Streaming: true, Reasoning: aicapability.RegisteredResponsesReasoningNone, EvidenceRevision: "synthetic-mini-v1"},
				{Model: modelB, TextOnly: true, Streaming: true, ChatCompletions: true, Reasoning: aicapability.RegisteredResponsesReasoningOmit, EvidenceRevision: "synthetic-standard-v1"},
			}
			createAccount := func(name, template, endpoint string) credential.ManagedConnection {
				c, err := settings.Management.CreateRegistration(ctx, "B", "admin", uuid.NewString(), credential.RegistrationInput{Name: name, Template: template, BaseURL: endpoint, APIKey: token})
				require.NoError(t, err)
				return c.Connection
			}
			official := createAccount("OpenAI text fixture", credential.OfficialMiniTemplate, "")
			compatible := createAccount("Compatible provider fixture", credential.CompatibleMiniTemplate, "https://compat.example.test/v1")
			path := modelRouteBase + "/enterprise/registered-chat"
			own := func(method, path, key, raw string, status int) []byte {
				code, data, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, raw)
				require.NoError(t, err)
				require.Equal(t, status, code, string(data))
				return data
			}
			current := func() d.RegisteredChatView {
				var payload struct{ View d.RegisteredChatView }
				require.NoError(t, json.Unmarshal(own("GET", path, "", "", 200), &payload))
				return payload.View
			}
			if os.Getenv("SHUOMI_REGISTERED_OFFICIAL_RESPONSES_EDGE") == "1" {
				// Simulate a restart with a withdrawn capability and keep both
				// versioned receipts. All settings are configured before Edge starts.
				settings.OfficialResponsesModels = append(settings.OfficialResponsesModels, d.RegisteredOfficialResponsesModel{
					Model: modelWithOnlyLegacyReady, TextOnly: true, Streaming: true, ChatCompletions: true, Reasoning: aicapability.RegisteredResponsesReasoningOmit, EvidenceRevision: "synthetic-withdrawn",
				})
				for _, protocol := range []string{d.PlainChatCompletions, d.PlainChatResponses} {
					dat, err := json.Marshal(map[string]any{"connectionId": official.ConnectionID, "model": modelWithOnlyLegacyReady, "protocol": protocol,
						"expectedRevision": current().Revision, "expectedCredentialRevision": fmt.Sprint(official.Revision), "expectedMemberId": "member-B-admin"})
					require.NoError(t, err)
					own("POST", path+"/select", uuid.NewString(), string(dat), 200)
				}
				settings.OfficialResponsesModels = settings.OfficialResponsesModels[:2]
				require.False(t, current().Current.Ready)
				require.True(t, current().Current.SavedLegacyReady)
				require.Len(t, current().Models, 1)
				runModelSettingsBrowserFixture(t, server.URL, "registered-chat.fixture.config.ts", "REGISTERED_CHAT", "REGISTERED_OFFICIAL_RESPONSES_EDGE=1")
				require.EqualValues(t, 4, calls.Load())
				fallback, first, next, pivot := <-sent, <-sent, <-sent, <-sent
				require.Equal(t, modelWithOnlyLegacyReady, fallback.Model)
				require.Equal(t, "/v1/chat/completions", fallback.Route)
				require.Equal(t, modelA, first.Model)
				require.Equal(t, modelA, next.Model)
				require.Equal(t, modelB, pivot.Model)
				require.Len(t, first.Input, 2)
				require.Len(t, next.Input, 4)
				require.Len(t, pivot.Input, 2)
				require.Equal(t, "First official Edge question", next.Input[1].Content)
				require.Equal(t, "Registered reply via "+modelA, next.Input[2].Content)
				require.False(t, first.Stream)
				require.True(t, next.Stream)
				require.Zero(t, plans.Load())
				return
			}
			initial := current()
			support := map[string]bool{}
			for _, c := range initial.Channels {
				support[c.ConnectionID] = len(c.ResponsesModels) > 0
			}
			require.True(t, support[official.ConnectionID])
			require.NotContains(t, support, compatible.ConnectionID)
			choose := func(c credential.ManagedConnection, model, protocol string, expected int) string {
				before := current()
				in, err := json.Marshal(map[string]any{"connectionId": c.ConnectionID, "model": model, "protocol": protocol,
					"expectedRevision": before.Revision, "expectedCredentialRevision": fmt.Sprint(c.Revision), "expectedMemberId": "member-B-admin"})
				require.NoError(t, err)
				key := uuid.NewString()
				result := own("POST", path+"/select", key, string(in), expected)
				if expected == 200 {
					require.JSONEq(t, string(result), string(own("GET", path+"/receipts/"+key, "", "", 200)))
					require.Equal(t, model, current().Current.Model)
					require.Equal(t, protocol, current().Current.Protocol)
				}
				return key
			}
			choose(compatible, modelA, d.PlainChatResponses, 409)
			choose(compatible, modelA, d.PlainChatCompletions, 409)
			choose(official, "gpt-image-2-2026-04-15", d.PlainChatResponses, 409)
			choose(official, "unverified-text-2026-03-05", d.PlainChatResponses, 409)
			choose(official, "unverified-text-2026-03-05", d.PlainChatCompletions, 409)
			choose(official, modelA, d.PlainChatCompletions, 409) // proof covers Responses only
			require.Zero(t, calls.Load())
			legacyKey := choose(official, modelB, d.PlainChatCompletions, 200)
			legacyReceipt := own("GET", path+"/receipts/"+legacyKey, "", "", 200)
			choose(official, modelA, d.PlainChatResponses, 200)
			require.Zero(t, calls.Load())
			var created struct{ Conversation aiworkbench.Conversation }
			payload := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(own("POST", workbenchChatBase, uuid.NewString(), payload, 200), &created))
			chat := workbenchChatBase + "/" + created.Conversation.ID
			send := func(id, content string, stream bool) string {
				body, _ := json.Marshal(map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": content})
				if !stream {
					return string(own("POST", chat+"/messages", id, string(body), 200))
				}
				rq, err := http.NewRequestWithContext(ctx, "POST", server.URL+chat+"/messages", strings.NewReader(string(body)))
				require.NoError(t, err)
				rq.Header.Set("Authorization", "Bearer admin")
				rq.Header.Set("X-Requested-Organization-ID", "B")
				rq.Header.Set("Content-Type", "application/json")
				rq.Header.Set("Accept", "text/event-stream")
				rq.Header.Set("Idempotency-Key", id)
				resp, err := server.Client().Do(rq)
				require.NoError(t, err)
				defer resp.Body.Close()
				data, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Equal(t, 200, resp.StatusCode, string(data))
				return string(data)
			}
			first := uuid.NewString()
			require.Contains(t, send(first, "First official question", false), `"state":"COMPLETE"`)
			firstSent := <-sent
			require.Len(t, firstSent.Input, 2)
			require.Equal(t, modelA, firstSent.Model)
			follow := send(uuid.NewString(), "Follow-up on the first question", true)
			require.Contains(t, follow, "event: answer_delta")
			require.Contains(t, follow, "event: committed")
			next := <-sent
			require.Equal(t, modelA, next.Model)
			require.Equal(t, []aicapability.PlainReplyMessage{
				{Role: "system", Content: registeredPlainReplySystem}, {Role: "user", Content: "First official question"},
				{Role: "assistant", Content: "Registered reply via " + modelA}, {Role: "user", Content: "Follow-up on the first question"},
			}, next.Input)
			require.EqualValues(t, 2, calls.Load())
			choose(official, modelB, d.PlainChatResponses, 200)
			pivot := uuid.NewString()
			require.Contains(t, send(pivot, "First question with the second model", false), `"state":"COMPLETE"`)
			switched := <-sent
			require.Equal(t, modelB, switched.Model)
			require.Len(t, switched.Input, 2, "a changed model cannot use previous model history")
			for key, model := range map[string]string{first: modelA, pivot: modelB} {
				cmd, err := app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
				require.NoError(t, err)
				usage, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", cmd.PlannerInvocationID)
				require.NoError(t, err)
				require.Equal(t, model, usage.ModelID)
				require.Equal(t, aicapability.ModelUsageOnly, usage.BillingMode)
				require.EqualValues(t, 30, usage.TotalTokens)
			}
			cut.Store(true)
			unknown := uuid.NewString()
			broken := send(unknown, "Will disconnect after text done", true)
			require.Contains(t, broken, "event: outcome")
			require.NotContains(t, broken, "event: committed")
			require.Contains(t, string(own("GET", chat+"/plain-replies/"+unknown, "", "", 200)), "UNKNOWN")
			require.Contains(t, send(unknown, "Will disconnect after text done", false), "UNKNOWN")
			require.Equal(t, modelB, (<-sent).Model)
			require.EqualValues(t, 4, calls.Load(), "interruption is recorded; no duplicate or Chat Completions fallback")
			require.Zero(t, plans.Load())
			settings.OfficialResponsesModels = nil
			revoked := current()
			require.False(t, revoked.Current.Ready)
			require.True(t, revoked.Current.SavedLegacyReady)
			require.Equal(t, d.PlainChatResponses, revoked.Current.Protocol)
			require.Len(t, revoked.Models, 2, "one row for the model with both saved protocols")
			previewless, _ := json.Marshal(map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": "Never sent after evidence change"})
			own("POST", chat+"/messages", uuid.NewString(), string(previewless), 409)
			require.EqualValues(t, 4, calls.Load())
			require.False(t, slices.ContainsFunc(revoked.Channels, func(c d.RegisteredChatChannel) bool { return c.ManualLegacyWhenResponsesDisabled }))
			choose(official, "unlisted-official", d.PlainChatCompletions, 409)
			settings.AllowManualChatCompletions = true
			settings.OfficialResponsesModels = []d.RegisteredOfficialResponsesModel{{Model: "invalid"}}
			choose(official, "unlisted-official", d.PlainChatCompletions, 409)
			choose(compatible, modelA, d.PlainChatResponses, 409)
			settings.OfficialResponsesModels = nil
			require.True(t, slices.ContainsFunc(current().Channels, func(c d.RegisteredChatChannel) bool {
				return c.ConnectionID == official.ConnectionID && c.ManualLegacyWhenResponsesDisabled
			}))
			const independent = "local-existing-manual-text-2026-03-05"
			choose(official, independent, d.PlainChatResponses, 409)
			choose(official, independent, d.PlainChatCompletions, 200) // local manual behavior with no Responses declaration
			require.EqualValues(t, 4, calls.Load(), "registering an existing interface does not send")
			choose(official, modelA, d.PlainChatCompletions, 409) // no legacy binding for this exact stale model
			choose(official, modelB, d.PlainChatCompletions, 200)
			require.EqualValues(t, 4, calls.Load(), "explicit setting alone never dispatches")
			require.Contains(t, send(uuid.NewString(), "Explicitly restored legacy route", false), `"state":"COMPLETE"`)
			require.Equal(t, "/v1/chat/completions", (<-sent).Route)
			require.EqualValues(t, 5, calls.Load())
			require.Len(t, current().Models, 3)
			require.JSONEq(t, string(legacyReceipt), string(own("GET", path+"/receipts/"+legacyKey, "", "", 200)))
			require.Contains(t, string(own("GET", chat+"/plain-replies/"+unknown, "", "", 200)), "UNKNOWN")
			rotated, err := settings.Management.Publish(ctx, "B", "admin", official.ConnectionID, uuid.NewString(), credential.ManagementInput{
				Action: "set-key", ExpectedRevision: official.Revision, APIKey: "new-synthetic-key",
			})
			require.NoError(t, err)
			choose(rotated.Connection, modelB, d.PlainChatCompletions, 409)
			require.EqualValues(t, 5, calls.Load(), "an old key cannot authorize direct fallback after rotation")
		},
	})
}
