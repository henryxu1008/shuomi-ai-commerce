//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlainReplyClosedAnswer(t *testing.T) {
	var format struct {
		JSONSchema struct {
			Schema struct {
				Properties map[string]struct{ Enum []string }
			}
		} `json:"json_schema"`
	}
	require.NoError(t, json.Unmarshal([]byte(aicapability.PlainReplyFormat), &format))
	hints := format.JSONSchema.Schema.Properties["revisionHint"].Enum
	require.ElementsMatch(t, append(aiworkbench.PlainRevisionHints(), "none"), hints)
	for _, hint := range []string{"previous", "continue", "previous-point-1", "previous-point-10", "previous-title", "previous-description", "previous-sellingPoints"} {
		require.Contains(t, hints, hint)
	}
	for _, hint := range hints {
		terminal, err := parsePlainAnswer(`{"answer":"ok","listingRequest":false,"revisionHint":"` + hint + `"}`)
		require.NoError(t, err, hint)
		if hint == "none" {
			require.Empty(t, terminal.RevisionHint)
		} else {
			require.Equal(t, hint, terminal.RevisionHint)
		}
	}
	for _, bad := range []string{`"previous-point-0"`, `"previous-point-11"`, `"undo"`, `"point-0"`, `"point-11"`, `"taskId"`, `"none","revisionHint":"point-1"`, `"point-2","action":"publish"`, `""`, `null`, `2`} {
		_, err := parsePlainAnswer(`{"answer":"ok","listingRequest":false,"revisionHint":` + bad + `}`)
		require.Error(t, err, bad)
	}
	for _, bad := range []string{
		`{"answer":"ok","listingRequest":false}`, `{"answer":"ok","listingRequest":true,"revisionHint":"title"}`, `{"answer":"missing"}`, `{"answer":"","listingRequest":true}`, `{"answer":"ok","listingRequest":"true"}`, `{"answer":"ok","listingRequest":null}`,
		`{"answer":"ok","listingRequest":true,"listingRequest":false}`, `{"answer":"ok","listingRequest":true,"action":"publish"}`,
	} {
		_, err := parsePlainAnswer(bad)
		require.Error(t, err)
	}
}
func TestPlainReplyHTTP(t *testing.T) {
	exercisePlainReplyHTTP(t, nil)
}

func TestPlainReplySixTurnIdentity(t *testing.T) {
	turns := plainIdentityTurns()
	type wire struct {
		Messages []aicapability.PlainReplyMessage
		Format   json.RawMessage `json:"response_format"`
		Tools    json.RawMessage
	}
	sent := make(chan wire, len(turns))
	startIsolatedChatPostgres(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true,
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
				i := int(calls.Add(1)) - 1
				if i >= len(turns) || req.URL.Path != "/v1/chat/completions" {
					return nil, fmt.Errorf("unexpected dispatch %d to %s", i+1, req.URL.Path)
				}
				var body wire
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					return nil, err
				}
				sent <- body
				content, err := json.Marshal(map[string]any{"answer": turns[i].Assistant, "listingRequest": false, "revisionHint": "none"})
				if err != nil {
					return nil, err
				}
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				_, err = fmt.Fprintf(res, `{"id":"fixture","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, aicapability.SingleImageMiniModel, content)
				return res.Result(), err
			})
		},
		exercise: func(t *testing.T, ctx context.Context, _ *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			call := func(method, path, key, body string) []byte {
				code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, code, string(raw))
				return raw
			}
			var created struct{ Conversation aiworkbench.Conversation }
			create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create), &created))
			path := workbenchChatBase + "/" + created.Conversation.ID
			want := []aicapability.PlainReplyMessage{{Role: "system", Content: plainReplySystem}}
			for i, turn := range turns {
				key := uuid.NewString()
				body, err := json.Marshal(map[string]string{"plainReply": aiworkbench.PlainReplyVersion, "content": turn.User})
				require.NoError(t, err)
				receipt := call("POST", path+"/messages", key, string(body))
				require.Contains(t, string(receipt), `"state":"COMPLETE"`)
				require.JSONEq(t, string(receipt), string(call("POST", path+"/messages", key, string(body))))
				require.EqualValues(t, i+1, calls.Load())
				require.Len(t, sent, 1)
				got := <-sent
				want = append(want, aicapability.PlainReplyMessage{Role: "user", Content: turn.User})
				require.Equal(t, want, got.Messages)
				require.Contains(t, got.Messages[0].Content, "硕米智能引擎")
				require.NotContains(t, got.Messages[0].Content, "OpenAI")
				require.Empty(t, got.Tools)
				require.JSONEq(t, aicapability.PlainReplyFormat, string(got.Format))
				cmd, err := app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
				require.NoError(t, err)
				usage, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", cmd.PlannerInvocationID)
				require.NoError(t, err)
				raw, err := json.Marshal(got.Messages)
				require.NoError(t, err)
				hash := sha256.Sum256(raw)
				require.Equal(t, hex.EncodeToString(hash[:]), usage.PromptHash)
				require.Equal(t, aicapability.PlainReplyPrompt, usage.PromptVersion)
				require.Equal(t, cmd.InputHash, usage.InputHash)
				require.Empty(t, usage.BusinessTaskID)
				want = append(want, aicapability.PlainReplyMessage{Role: "assistant", Content: turn.Assistant})
			}
			var view struct {
				Messages  []aiworkbench.Message
				Proposals []json.RawMessage
			}
			require.NoError(t, json.Unmarshal(call("GET", path, "", ""), &view))
			require.Len(t, view.Messages, len(turns)*2)
			require.Empty(t, view.Proposals)
			require.Zero(t, plans.Load())
		},
	})
}

func exercisePlainReplyHTTP(t *testing.T, platform *governed.OrganizationRouteResolver) {
	exercisePlainProvider(t, platform, "", nil)
}
func exercisePlainProvider(t *testing.T, platform *governed.OrganizationRouteResolver, paidModel string, afterReply func(*gorm.DB, aicapability.InvocationRecord)) {
	startIsolatedChatPostgres(t)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true,
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
				n := calls.Add(1)
				if paidModel == "future-openai" {
					require.Equal(t, "/v1/responses", req.URL.Path)
					var body struct {
						Model string
						Store bool
						Input json.RawMessage
					}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					require.Equal(t, paidModel, body.Model)
					require.False(t, body.Store)
					require.Contains(t, string(body.Input), "hello")
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					res.WriteString(`{"id":"resp_fixture","object":"response","model":"future-openai-2026-10-02","status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Hello there!"}]}],"usage":{"input_tokens":20,"input_tokens_details":{"cached_tokens":12},"output_tokens":10,"output_tokens_details":{"reasoning_tokens":4},"total_tokens":30}}`)
					return res.Result(), nil
				}
				var body struct {
					Messages []struct{ Role, Content string }
					Format   json.RawMessage `json:"response_format"`
					Tools    json.RawMessage
				}
				require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
				require.Len(t, body.Messages, int(2*n))
				require.Equal(t, "system", body.Messages[0].Role)
				if paidModel != "" {
					require.Equal(t, registeredPlainReplySystem, body.Messages[0].Content)
					require.Empty(t, body.Format)
					require.Equal(t, "/compatible-mode/v1/chat/completions", req.URL.Path)
					require.Equal(t, "hello", body.Messages[1].Content)
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					require.NoError(t, json.NewEncoder(res).Encode(map[string]any{"object": "chat.completion", "id": "fixture", "model": paidModel,
						"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "Hello there!"}}},
						"usage":   map[string]int{"prompt_tokens": 20, "completion_tokens": 10, "total_tokens": 30}}))
					return res.Result(), nil
				}
				require.Equal(t, plainReplySystem, body.Messages[0].Content)
				require.Equal(t, "user", body.Messages[1].Role)
				require.JSONEq(t, aicapability.PlainReplyFormat, string(body.Format))
				require.Contains(t, string(body.Format), "revisionHint")
				if n >= 3 {
					require.Equal(t, "第二条写得更自然一点", body.Messages[5].Content)
					if n == 4 {
						require.Equal(t, "请先核对修改范围", body.Messages[6].Content)
						require.Equal(t, "把第一条换回来", body.Messages[7].Content)
					}
				}
				require.Equal(t, "hello", body.Messages[1].Content)
				if n == 2 {
					require.Equal(t, "assistant", body.Messages[2].Role)
					require.Equal(t, "Hello there!", body.Messages[2].Content)
					require.Equal(t, "user", body.Messages[3].Role)
					require.Equal(t, "List my product now", body.Messages[3].Content)
				}
				require.Empty(t, body.Tools)
				res := httptest.NewRecorder()
				res.Header().Set("Content-Type", "application/json")
				out := `{"id":"fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"index":0,"message":{"role":"assistant","content":"{\"answer\":\"Hello there!\",\"listingRequest\":false,\"revisionHint\":\"none\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`
				if n == 2 {
					out = strings.ReplaceAll(out, "false", "true")
				}
				if n == 3 {
					out = strings.ReplaceAll(strings.ReplaceAll(out, "Hello there!", "请先核对修改范围"), "none", "point-2")
				}
				if n == 4 {
					out = strings.ReplaceAll(out, "none", "previous-point-1")
				}
				res.WriteString(out)
				return res.Result(), nil
			})
		},
		exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			if platform != nil {
				app.plan.routes = platform
				app.plan.text.Resolve = platform.Resolve
				limits := &app.plan.agent.config.Limits
				limits.Currency, limits.CostMicros, limits.Tokens = "USD", 61440, 40960
			}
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
			const text = `{"plainReply":"chat-plain-reply-v2","content":"hello"}`
			call("POST", path+"/messages", uuid.NewString(), `{"plainReply":"chat-plain-reply-v2","content":"hello","storeChoice":null}`, 400)
			require.Zero(t, calls.Load())
			key := uuid.NewString()
			require.JSONEq(t, `{"code":"NOT_FOUND"}`, string(call("GET", path+"/plain-replies/"+key, "", "", 404)))
			require.Zero(t, calls.Load(), "lookup must not send the missing message")
			if platform != nil {
				// The owned-account fixture deliberately has no points. No platform call
				// may leave the server until both the organization and member can pay.
				require.Contains(t, string(call("POST", path+"/messages", uuid.NewString(), text, 409)), "POINTS_INSUFFICIENT")
				require.Zero(t, calls.Load())
				require.NoError(t, f.owner.Exec("UPDATE saas_organization_resource_buckets SET available=10000000 WHERE organization_id='B' AND resource_type='ai_point'").Error)
				require.Contains(t, string(call("POST", path+"/messages", uuid.NewString(), text, 409)), "POINTS_INSUFFICIENT")
				require.Zero(t, calls.Load())
				require.NoError(t, f.owner.Exec("UPDATE saas_member_ai_point_months SET consumed=0 WHERE organization_id='B'").Error)
			}
			receipt := call("POST", path+"/messages", key, text, 200)
			require.Contains(t, string(receipt), `"state":"COMPLETE"`)
			require.JSONEq(t, string(receipt), string(call("GET", path+"/plain-replies/"+key, "", "", 200)))
			require.JSONEq(t, string(receipt), string(call("POST", path+"/messages", key, text, 200)))
			call("POST", path+"/messages", key, `{"plainReply":"chat-plain-reply-v2","content":"changed"}`, 409)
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
			if platform != nil {
				require.Equal(t, aicapability.ModelPlatformPoints, usage.BillingMode)
				require.Equal(t, "USD", usage.Currency)
				require.True(t, usage.UsageKnown)
				require.Positive(t, usage.EstimatedCostMicros)
				var balance struct{ Reserved, Consumed int64 }
				require.NoError(t, f.owner.Table("saas_organization_resource_buckets").Where("organization_id='B' AND resource_type='ai_point'").Take(&balance).Error)
				require.Zero(t, balance.Reserved)
				require.NotNil(t, usage.BillableUsage)
				charged, e := usage.OfficialTariff.SettlementMicropoints(*usage.BillableUsage)
				require.NoError(t, e)
				require.Positive(t, charged)
				require.Equal(t, charged, balance.Consumed)
				profile, err := app.plan.routes.PlainReplyProfile(ctx, plainReplyRoute("B"))
				require.NoError(t, err)
				require.Equal(t, aicapability.ModelPlatformPoints, profile.BillingMode)
				require.False(t, app.plainReplyPreviewRoute("B", profile))
			} else {
				require.Equal(t, aicapability.ModelUsageOnly, usage.BillingMode)
			}
			require.EqualValues(t, 30, usage.TotalTokens)
			require.Equal(t, cmd.InputHash, usage.InputHash)
			if paidModel != "" {
				require.Equal(t, paidModel, usage.ModelID)
				if paidModel == "future-openai" {
					require.Equal(t, "USD", usage.OfficialTariff.Currency)
					require.EqualValues(t, 12, usage.BillableUsage.CachedInputText)
				} else {
					require.Equal(t, "CNY", usage.OfficialTariff.Currency)
				}
				require.EqualValues(t, 20, usage.BillableUsage.InputText)
				require.EqualValues(t, 10, usage.BillableUsage.OutputText)
				if afterReply != nil {
					afterReply(f.owner, usage)
				}
				return
			}
			snapshot, err := aicapability.DecodeTextProfileSnapshot(cmd.ModelProfile)
			require.NoError(t, err)
			window := []aiworkbench.Message{
				{ConversationID: cmd.ConversationID, Sequence: 1, Author: aiworkbench.AuthorUser, Content: strings.Repeat("x", snapshot.Profile.MaximumInputBytes)},
				{ConversationID: cmd.ConversationID, Sequence: 2, Author: aiworkbench.AuthorAssistant, Content: "old"},
				{ConversationID: cmd.ConversationID, Sequence: 3, Author: aiworkbench.AuthorUser, Content: "keep"},
				{ConversationID: cmd.ConversationID, Sequence: 4, Author: aiworkbench.AuthorAssistant, Content: "me"},
				{ConversationID: cmd.ConversationID, Sequence: 5, Author: aiworkbench.AuthorUser, Content: "question"},
			}
			first, q, err := quotePlainWindow(cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, window, snapshot)
			require.NoError(t, err)
			require.EqualValues(t, 3, first)
			_, expected, err := preparePlainReply(cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, window[2:], snapshot)
			require.NoError(t, err)
			require.Equal(t, expected.InputHash, q.InputHash)
			window[3].ConversationID = uuid.NewString()
			_, _, err = quotePlainWindow(cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, window, snapshot)
			require.ErrorIs(t, err, aiworkbench.ErrInvalid)

			call("GET", workbenchChatBase+"/"+uuid.NewString()+"/plain-replies/"+key, "", "", 404)
			originalOrg := app.plainReplyOrganizationID
			app.plainReplyOrganizationID = "A"
			require.Contains(t, string(call("GET", path, "", "", 200)), `"plainReplyAvailable":false`)
			require.JSONEq(t, `{"code":"PLAIN_REPLY_UNAVAILABLE","messageAccepted":false}`, string(call("POST", path+"/messages", uuid.NewString(), text, 409)))
			app.plainReplyOrganizationID = originalOrg
			require.EqualValues(t, 1, calls.Load())
			call("POST", path+"/messages", uuid.NewString(), `{"plainReply":"chat-plain-reply-v1","content":"old client"}`, 400)
			second := uuid.NewString()
			follow := `{"plainReply":"chat-plain-reply-v2","content":"List my product now"}`
			response := call("POST", path+"/messages", second, follow, 200)
			require.Contains(t, string(response), `"state":"COMPLETE"`)
			require.JSONEq(t, string(response), string(call("GET", path+"/plain-replies/"+second, "", "", 200)))
			require.JSONEq(t, string(response), string(call("POST", path+"/messages", second, follow, 200)))
			require.EqualValues(t, 2, calls.Load())
			require.Zero(t, plans.Load())
			require.NotContains(t, string(call("GET", path, "", "", 200)), "listingSuggested")
			// Enable only the local read projection. No platform is attached.
			app.messageListings = &messageListingDependencies{}
			var hints struct {
				MessageListingAvailable bool
				Messages                []struct {
					ListingSuggested bool
					Content          string
				}
			}
			require.NoError(t, json.Unmarshal(call("GET", path, "", "", 200), &hints))
			require.True(t, hints.MessageListingAvailable)
			require.Len(t, hints.Messages, 4)
			for i, m := range hints.Messages {
				require.Equal(t, i == 2, m.ListingSuggested)
			}
			app.messageListings = nil
			third := uuid.NewString()
			const revise = `{"plainReply":"chat-plain-reply-v2","content":"第二条写得更自然一点"}`
			result := call("POST", path+"/messages", third, revise, 200)
			require.Contains(t, string(result), `"state":"COMPLETE"`)
			require.JSONEq(t, string(result), string(call("GET", path+"/plain-replies/"+third, "", "", 200)))
			require.JSONEq(t, string(result), string(call("POST", path+"/messages", third, revise, 200)))
			require.EqualValues(t, 3, calls.Load())
			var page struct {
				Messages []struct {
					RevisionHint, Content, Author string
					OrdinaryReply                 bool
				}
				Proposals []json.RawMessage
			}
			require.NoError(t, json.Unmarshal(call("GET", path, "", "", 200), &page))
			require.Empty(t, page.Proposals)
			require.Len(t, page.Messages, 6)
			for i, m := range page.Messages {
				require.Equal(t, i%2 == 1, m.OrdinaryReply)
				if i == 4 {
					require.Equal(t, "USER", m.Author)
					require.Equal(t, "第二条写得更自然一点", m.Content)
					require.Equal(t, "point-2", m.RevisionHint)
				} else {
					require.Empty(t, m.RevisionHint)
				}
			}
			require.Contains(t, string(call("POST", path+"/messages", uuid.NewString(), `{"plainReply":"chat-plain-reply-v2","content":"把第一条换回来"}`, 200)), `"state":"COMPLETE"`)
			require.Contains(t, string(call("GET", path, "", "", 200)), `"revisionHint":"previous-point-1"`)
			require.EqualValues(t, 4, calls.Load())
			require.Zero(t, plans.Load())

		},
	})
}
