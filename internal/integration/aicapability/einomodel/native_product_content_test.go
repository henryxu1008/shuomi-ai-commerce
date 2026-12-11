package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestProductContentToolRoundBindsActualProviderBody(t *testing.T) {
	profile := aicapability.SingleImageMiniModel
	cfg := ComponentConfig{
		Adapter: AdapterOpenAICompatible, ProviderID: "openai", AdapterPolicyVersion: OpenAIMiniTextAdapterPolicy,
		Endpoint: TitlePilotOpenAIEndpoint, APIKey: "synthetic-only", ModelID: profile, MaximumOutputTokens: 128,
	}
	limits := GuardConfig{
		Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, AdapterPolicyVersion: cfg.AdapterPolicyVersion,
		Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, MaximumOutputTokens: cfg.MaximumOutputTokens,
		MaximumRequestBytes: 16 << 10, MaximumResponseBytes: 16 << 10, Timeout: 5 * time.Second,
		BillingUsageVersion: "openai-text-v1",
	}
	source, err := (nativeCallingFixtureTool{}).Info(t.Context())
	require.NoError(t, err)
	messages := []*schema.Message{schema.SystemMessage("Use bound product evidence."), schema.UserMessage("Draft an English title from the saved facts.")}
	for _, tc := range []struct {
		name           string
		deny           bool
		withToolResult bool
		imageInput     bool
		zeroUsage      bool
		missingUsage   bool
	}{
		{name: "trusted_usage_and_native_call"},
		{name: "exact_assistant_call_and_tool_result", withToolResult: true},
		{name: "no_handoff_when_final_gate_denies", deny: true},
		{name: "multimedia_is_rejected_before_gate", imageInput: true},
		{name: "explicit_zero_is_observed", zeroUsage: true},
		{name: "absent_usage_stays_unknown", missingUsage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := append([]*schema.Message(nil), messages...)
			if tc.withToolResult {
				current = append(current, schema.AssistantMessage("", []schema.ToolCall{{ID: "call_source", Type: "function", Function: schema.FunctionCall{Name: nativeFixtureToolName, Arguments: "{}"}}}),
					schema.ToolMessage(nativeFixtureEvidence, "call_source", schema.WithToolName(nativeFixtureToolName)))
			}
			if tc.imageInput {
				encoded := "c3ludGhldGlj"
				current[1] = &schema.Message{Role: schema.User, UserInputMultiContent: []schema.MessageInputPart{
					{Type: schema.ChatMessagePartTypeText, Text: "Draft title"},
					{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{MessagePartCommon: schema.MessagePartCommon{Base64Data: &encoded, MIMEType: "image/png"}}},
				}}
			}
			var digest string
			var gates, sends int
			transport := nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
				sends++
				body, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				var wire nativeCallingFixtureRequest
				if err := json.Unmarshal(body, &wire); err != nil {
					return nil, err
				}
				if r.URL.Host != "api.openai.com" || r.URL.Path != "/v1/chat/completions" || len(wire.Tools) != 1 ||
					wire.Tools[0].Function.Name != nativeFixtureToolName || len(wire.Messages) != len(current) || digest != responseWireDigest(body) {
					return nil, errors.New("expected bound native body at original guarded transport")
				}
				if tc.withToolResult {
					call, result := wire.Messages[2], wire.Messages[3]
					if call.Role != "assistant" || len(call.ToolCalls) != 1 || call.ToolCalls[0].ID != "call_source" ||
						result.Role != "tool" || result.ToolCallID != "call_source" || result.Content != nativeFixtureEvidence {
						return nil, errors.New("bound tool call and tool result must reach the same provider body")
					}
				}
				payload := fmt.Sprintf(`{"id":"synthetic-tool-response","object":"chat.completion","created":1,"model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_source","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0},"completion_tokens_details":{"reasoning_tokens":0}}}`, profile)
				if tc.zeroUsage {
					payload = strings.Replace(payload, `"prompt_tokens":10,"completion_tokens":5,"total_tokens":15`,
						`"prompt_tokens":0,"completion_tokens":0,"total_tokens":0`, 1)
				}
				if tc.missingUsage {
					var object map[string]json.RawMessage
					if err := json.Unmarshal([]byte(payload), &object); err != nil {
						return nil, err
					}
					delete(object, "usage")
					raw, err := json.Marshal(object)
					if err != nil {
						return nil, err
					}
					payload = string(raw)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(payload)),
					Request:    r,
				}, nil
			})
			message, usage, err := GenerateProductContentToolRound(t.Context(), cfg, limits, transport, current, source, func(_ context.Context, hash string) error {
				gates++
				digest = hash
				if tc.deny {
					return errors.New("synthetic permission revoked")
				}
				return nil
			})
			if tc.imageInput {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, gates)
				require.Zero(t, sends)
				return
			}
			require.Equal(t, 1, gates)
			require.Len(t, digest, 64)
			if tc.deny {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.False(t, usage.Known)
				return
			}
			require.Equal(t, 1, sends)
			if tc.missingUsage {
				require.ErrorIs(t, err, ErrUsageUnknown)
				require.False(t, usage.Known)
				return
			}
			require.NoError(t, err)
			require.True(t, usage.Known)
			if tc.zeroUsage {
				require.Zero(t, usage.TotalTokens)
			} else {
				require.Equal(t, 15, usage.TotalTokens)
			}
			require.NotNil(t, usage.BillableUsage)
			require.Len(t, message.ToolCalls, 1)
			require.Equal(t, nativeFixtureToolName, message.ToolCalls[0].Function.Name)
		})
	}
}
