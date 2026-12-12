package einomodel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestBailianNativeTitleToolRoundPreservesProviderFunctionItem(t *testing.T) {
	const endpoint = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	cfg := ComponentConfig{Adapter: AdapterBailianResponses, ProviderID: credential.BailianResponsesProvider, Endpoint: endpoint,
		APIKey: "synthetic-only", ModelID: credential.BailianResponsesModel, AdapterPolicyVersion: BailianShortBusinessPolicy, MaximumOutputTokens: 128}
	limits := GuardConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, Endpoint: endpoint, ModelID: cfg.ModelID,
		AdapterPolicyVersion: cfg.AdapterPolicyVersion, BillingUsageVersion: aicapability.ReferenceTextTotalsV1, MaximumOutputTokens: cfg.MaximumOutputTokens,
		MaximumRequestBytes: 8192, MaximumResponseBytes: 8192, Timeout: time.Second}
	tool, err := (nativeCallingFixtureTool{}).Info(t.Context())
	require.NoError(t, err)
	messages := []*schema.Message{schema.SystemMessage("Use saved facts."), schema.UserMessage("Diagnose missing facts.")}
	const funcItem = `{"type":"function_call","id":"fc_native","status":"completed","call_id":"call_native","name":"inspect_product_source","arguments":"{}"}`
	const result = `{"missing":["material"]}`
	const output = `{"Unresolved":["The source does not establish the material."]}`
	sends := 0
	var hash string
	transport := nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
		sends++
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, responseWireDigest(raw), hash)
		var wire map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &wire))
		var body string
		switch sends {
		case 1:
			require.Contains(t, string(wire["tools"]), tool.Name)
			require.NotContains(t, wire, "text")
			body = `{"id":"resp_first","model":"qwen4-max","status":"completed","service_tier":"default","output":[` + funcItem + `],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`
		case 2:
			require.NotContains(t, wire, "tools")
			var items []json.RawMessage
			require.NoError(t, json.Unmarshal(wire["input"], &items))
			require.Len(t, items, 3)
			require.JSONEq(t, funcItem, string(items[1]))
			require.JSONEq(t, `{"type":"function_call_output","call_id":"call_native","output":"{\"missing\":[\"material\"]}"}`, string(items[2]))
			answer, err := json.Marshal(output)
			require.NoError(t, err)
			body = `{"id":"resp_second","model":"qwen4-max","status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":` + string(answer) + `}]}],"usage":{"input_tokens":31,"output_tokens":8,"total_tokens":39}}`
		default:
			t.Fatal("unexpected third attempt")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	gate := func(_ context.Context, digest string) error { hash = digest; return nil }
	msg, usage, _, err := generateBailianNativeContentRound(t.Context(), cfg, limits, transport, messages, tool, gate)
	require.NoError(t, err)
	require.Equal(t, 30, usage.TotalTokens)
	require.Len(t, msg.ToolCalls, 1)
	require.Equal(t, "call_native", msg.ToolCalls[0].ID)
	messages = append(messages, msg, schema.ToolMessage(result, "call_native"))
	msg, usage, _, err = generateBailianNativeContentRound(t.Context(), cfg, limits, transport, messages, nil, gate)
	require.NoError(t, err)
	require.Equal(t, 39, usage.TotalTokens)
	require.Equal(t, output, msg.Content)
	require.Equal(t, 2, sends)
}

func TestBailianNativeTitleSerializesConfirmedFeedbackWithoutSourceCall(t *testing.T) {
	cfg := ComponentConfig{Adapter: AdapterBailianResponses, ModelID: credential.BailianResponsesModel,
		AdapterPolicyVersion: BailianShortBusinessPolicy, MaximumOutputTokens: 128}
	messages := []*schema.Message{
		schema.SystemMessage("Use saved facts."),
		schema.UserMessage("Draft a title."),
		schema.AssistantMessage(`{"Unresolved":["Confirm the size."]}`, nil),
		schema.UserMessage("Use the size already recorded."),
	}
	request, err := bailianNativeContentRequest(cfg, messages, false)
	require.NoError(t, err)
	wire, err := json.Marshal(request)
	require.NoError(t, err)
	var payload struct {
		Tools []json.RawMessage
		Input []struct{ Role, Content string }
	}
	require.NoError(t, json.Unmarshal(wire, &payload))
	require.Empty(t, payload.Tools)
	require.Len(t, payload.Input, 3)
	require.Equal(t, "assistant", payload.Input[1].Role)
	require.Equal(t, messages[2].Content, payload.Input[1].Content)
	require.Equal(t, "user", payload.Input[2].Role)
	require.Equal(t, messages[3].Content, payload.Input[2].Content)
	_, err = bailianNativeContentRequest(cfg, messages, true)
	require.ErrorIs(t, err, ErrNotDispatched)
}

func TestBailianNativeTitleObservesOnlyExplicitConsistentUsage(t *testing.T) {
	digest := "fixture"
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: credential.BailianResponsesModel,
		MaximumOutputTokens: 128, nativeBailianContentDigest: &digest}
	const envelope = `{"id":"resp_usage","model":"qwen4-max","status":"completed","service_tier":"default","output":[]`
	for _, tc := range []struct {
		name, usage string
		known       bool
	}{
		{name: "explicit zero", usage: `,"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}`, known: true},
		{name: "absent totals", usage: `,"usage":{"input_tokens":0,"output_tokens":0}`},
		{name: "contradictory cache", usage: `,"usage":{"input_tokens":1,"output_tokens":0,"total_tokens":1,"input_tokens_details":{"cached_tokens":2}}`},
		{name: "contradictory reasoning", usage: `,"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"output_tokens_details":{"reasoning_tokens":2}}`},
		{name: "duplicate totals", usage: `,"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"total_tokens":2}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage, id := observeResponsesTextUsage([]byte(envelope+tc.usage+"}"), cfg)
			require.Equal(t, tc.known, usage.Known)
			if tc.known {
				require.Zero(t, usage.TotalTokens)
				require.Equal(t, "resp_usage", id)
				require.True(t, usage.BillableUsage.Complete)
			}
		})
	}
}
