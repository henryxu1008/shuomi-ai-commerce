package einomodel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/stretchr/testify/require"
)

// This isolated SDK proof intentionally has no Commerce Tool, billing, or
// production route authority. A transport fixture cannot contact a provider.
type nativeCallingFixtureTransport func(*http.Request) (*http.Response, error)

func (f nativeCallingFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

const (
	nativeFixtureToolName = "inspect_product_source"
	nativeFixtureCallID   = "call_synthetic_source"
	nativeFixtureEvidence = "synthetic_source_material_paper"
)

type nativeCallingFixtureTool struct {
	calls *atomic.Int32
}

func (t nativeCallingFixtureTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name:        nativeFixtureToolName,
		Desc:        "Read synthetic evidence for the already bound product only when needed.",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Type: "object", AdditionalProperties: jsonschema.FalseSchema}),
	}, nil
}

func (t nativeCallingFixtureTool) InvokableRun(_ context.Context, arguments string, _ ...tool.Option) (string, error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal([]byte(arguments), &args); err != nil || args == nil || len(args) != 0 {
		return "", fmt.Errorf("unexpected fixture tool arguments: %q", arguments)
	}
	if t.calls.Add(1) != 1 {
		return "", fmt.Errorf("duplicate fixture tool invocation")
	}
	return nativeFixtureEvidence, nil
}

type nativeCallingFixtureRequest struct {
	Tools []struct {
		Type     string `json:"type"`
		Function struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
	Messages []struct {
		Role       string `json:"role"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
		ToolCalls  []struct {
			ID       string `json:"id"`
			Function struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			} `json:"function"`
		} `json:"tool_calls"`
	} `json:"messages"`
}

// This fixture hook validates the complete tool batch before SDK dispatch.
type singleSourceCallProbe struct {
	adk.BaseChatModelAgentMiddleware
}

func (singleSourceCallProbe) AfterModelRewriteState(ctx context.Context, state *adk.ChatModelAgentState, _ *adk.ModelContext) (context.Context, *adk.ChatModelAgentState, error) {
	if len(state.Messages[len(state.Messages)-1].ToolCalls) > 1 {
		return ctx, nil, fmt.Errorf("fixture rejects entire assistant tool batch")
	}
	return ctx, state, nil
}

func TestPinnedEinoNativeToolCallingWire(t *testing.T) {
	for _, tc := range []struct {
		name          string
		needsRead     bool
		wantSends     int32
		wantReads     int32
		multipleCalls bool
	}{
		{name: "sufficient_facts", wantSends: 1},
		{name: "optional_source_read", needsRead: true, wantSends: 2, wantReads: 1},
		{name: "reject_multiple_calls", needsRead: true, wantSends: 1, multipleCalls: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var sends, reads atomic.Int32
			transport := nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.Host != "synthetic.invalid" || r.URL.Path != "/v1/chat/completions" {
					return nil, fmt.Errorf("unexpected fixture request: %s %s", r.Method, r.URL)
				}
				var request nativeCallingFixtureRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					return nil, err
				}
				if len(request.Tools) != 1 || request.Tools[0].Type != "function" ||
					request.Tools[0].Function.Name != nativeFixtureToolName || request.Tools[0].Function.Description == "" {
					return nil, fmt.Errorf("native tool definition missing from wire")
				}
				var allowedExtra struct {
					Type                 string `json:"type"`
					AdditionalProperties *bool  `json:"additionalProperties"`
				}
				if err := json.Unmarshal(request.Tools[0].Function.Parameters, &allowedExtra); err != nil || allowedExtra.Type != "object" || allowedExtra.AdditionalProperties == nil || *allowedExtra.AdditionalProperties {
					return nil, fmt.Errorf("expected a closed object schema on the wire: %s", request.Tools[0].Function.Parameters)
				}
				send := sends.Add(1)
				var response string
				switch {
				case send == 1 && tc.multipleCalls:
					response = `{"id":"chatcmpl-multi","object":"chat.completion","created":1,"model":"synthetic-openai","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_first","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}},{"id":"call_second","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
				case send == 1 && tc.needsRead:
					response = `{"id":"chatcmpl-source","object":"chat.completion","created":1,"model":"synthetic-openai","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_synthetic_source","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
				case send == 1 && !tc.needsRead:
					response = `{"id":"chatcmpl-direct","object":"chat.completion","created":1,"model":"synthetic-openai","choices":[{"index":0,"message":{"role":"assistant","content":"synthetic title"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
				case send == 2 && tc.needsRead:
					var assistantCall, toolResult bool
					for _, message := range request.Messages {
						if message.Role == "assistant" {
							for _, call := range message.ToolCalls {
								if call.ID == nativeFixtureCallID && call.Function.Name == nativeFixtureToolName && call.Function.Arguments == "{}" {
									assistantCall = true
								}
							}
						}
						if message.Role == "tool" && message.ToolCallID == nativeFixtureCallID && message.Content == nativeFixtureEvidence {
							toolResult = true
						}
					}
					if !assistantCall || !toolResult || reads.Load() != 1 {
						return nil, fmt.Errorf("assistant call or real tool result missing from next wire request")
					}
					response = `{"id":"chatcmpl-final","object":"chat.completion","created":1,"model":"synthetic-openai","choices":[{"index":0,"message":{"role":"assistant","content":"synthetic title"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}`
				default:
					return nil, fmt.Errorf("unexpected model invocation %d", send)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(response)),
					Request:    r,
				}, nil
			})
			maxTokens := 128
			model, err := openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
				APIKey:     "synthetic-only",
				BaseURL:    "https://synthetic.invalid/v1",
				Model:      "synthetic-openai",
				MaxTokens:  &maxTokens,
				HTTPClient: &http.Client{Transport: transport, Timeout: 5 * time.Second},
			})
			require.NoError(t, err)
			var tools adk.ToolsConfig
			tools.ToolsNodeConfig.Tools = []tool.BaseTool{nativeCallingFixtureTool{calls: &reads}}
			child, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
				Name:          "native_tool_fixture",
				Description:   "Read optional synthetic product evidence and return a title.",
				Model:         model,
				ToolsConfig:   tools,
				MaxIterations: 3,
				Handlers:      []adk.ChatModelAgentMiddleware{&singleSourceCallProbe{}},
			})
			require.NoError(t, err)
			runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: child})
			query := "Use the sufficient synthetic product facts and return a title."
			if tc.needsRead {
				query = "A material fact is missing; read the bound source before returning a title."
			}
			iter := runner.Query(ctx, query)
			var final string
			var rejected bool
			for event, ok := iter.Next(); ok; event, ok = iter.Next() {
				if tc.multipleCalls && event.Err != nil {
					require.ErrorContains(t, event.Err, "fixture rejects entire assistant tool batch")
					rejected = true
					continue
				}
				require.NoError(t, event.Err)
				if event.Output == nil || event.Output.MessageOutput == nil {
					continue
				}
				msg, err := event.Output.MessageOutput.GetMessage()
				require.NoError(t, err)
				if msg != nil && msg.Role == schema.Assistant && len(msg.ToolCalls) == 0 && msg.Content != "" {
					final = msg.Content
				}
			}
			require.Equal(t, tc.multipleCalls, rejected)
			if !tc.multipleCalls {
				require.Equal(t, "synthetic title", final)
			}
			require.Equal(t, tc.wantSends, sends.Load())
			require.Equal(t, tc.wantReads, reads.Load())
		})
	}
}
