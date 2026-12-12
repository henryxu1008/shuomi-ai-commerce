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

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/adk/middlewares/reduction"
	"github.com/cloudwego/eino/components/tool"
	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"
)

// SDK-only proof: a redundant historical diagnostic can be cleared from the
// actual provider request without removing a protected fact or the recent
// tool round. The threshold here is a synthetic context size, not a fee limit.
// Never configure default clearing of real product facts based on this test.
func TestPinnedEinoNativeReductionReachesWire(t *testing.T) {
	const (
		optionalTool = "inspect_redundant_diagnostic"
		optionalID   = "call_old_diagnostic"
		requiredID   = "call_required_source"
		recentID     = "call_recent_source"
		requiredFact = "required_verified_SKU_material_paper"
		recentFact   = "recent_verified_SKU_color_white"
		userGoal     = "Generate an English title preserving required product facts."
	)
	redundant := strings.Repeat("synthetic redundant diagnostic;", 220)
	type wireResult struct {
		bytes int
		optional string
		required string
		recent string
		goal bool
	}
	run := func(t *testing.T, threshold int64) wireResult {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		var sends, reads atomic.Int32
		result := make(chan wireResult, 1)
		transport := nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPost || r.URL.Host != "synthetic.invalid" || r.URL.Path != "/v1/chat/completions" || sends.Add(1) != 1 {
				return nil, fmt.Errorf("unexpected native reduction fixture request")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			var request nativeCallingFixtureRequest
			if err := json.Unmarshal(body, &request); err != nil {
				return nil, err
			}
			seen := wireResult{bytes: len(body)}
			for _, msg := range request.Messages {
				if msg.Role == "user" && msg.Content == userGoal {
					seen.goal = true
				}
				if msg.Role == "tool" {
					switch msg.ToolCallID {
					case optionalID:
						seen.optional = msg.Content
					case requiredID:
						seen.required = msg.Content
					case recentID:
						seen.recent = msg.Content
					}
				}
			}
			result <- seen
			return &http.Response{
				StatusCode: http.StatusOK,
				Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"id":"chatcmpl-reduction","object":"chat.completion","created":1,"model":"synthetic-openai","choices":[{"index":0,"message":{"role":"assistant","content":"synthetic title"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)),
				Request: r,
			}, nil
		})
		maxTokens := 128
		cm, err := openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
			APIKey: "synthetic-only", BaseURL: "https://synthetic.invalid/v1",
			Model: "synthetic-openai", MaxTokens: &maxTokens,
			HTTPClient: &http.Client{Transport: transport, Timeout: 5*time.Second},
		})
		require.NoError(t, err)
		middleware, err := reduction.New(ctx, &reduction.Config{
			SkipTruncation: true,
			MaxTokensForClear: threshold,
			ClearRetentionSuffixLimit: 1,
			ClearExcludeTools: []string{nativeFixtureToolName},
			TokenCounter: func(_ context.Context, msgs []*schema.Message, _ []*schema.ToolInfo) (int64, error) {
				b, err := json.Marshal(msgs)
				return int64(len(b)), err // fixture-only size proxy
			},
		})
		require.NoError(t, err)
		var tools adk.ToolsConfig
		tools.ToolsNodeConfig.Tools = []tool.BaseTool{nativeCallingFixtureTool{calls: &reads}}
		child, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
			Name: "native_context_fixture",
			Description: "Use authorized product facts.",
			Model: cm, ToolsConfig: tools, MaxIterations: 2,
			Handlers: []adk.ChatModelAgentMiddleware{middleware},
		})
		require.NoError(t, err)
		call := func(id, name string) *schema.Message {
			return schema.AssistantMessage("", []schema.ToolCall{{
				ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: "{}"},
			}})
		}
		// Historical observations are fixture data; no tool is invoked to
		// reconstruct them. Only the optional diagnostic may be cleared.
		history := []*schema.Message{
			schema.UserMessage("Compare previously inspected facts."),
			call(optionalID, optionalTool),
			schema.ToolMessage(redundant, optionalID, schema.WithToolName(optionalTool)),
			call(requiredID, nativeFixtureToolName),
			schema.ToolMessage(requiredFact, requiredID, schema.WithToolName(nativeFixtureToolName)),
			call(recentID, nativeFixtureToolName),
			schema.ToolMessage(recentFact, recentID, schema.WithToolName(nativeFixtureToolName)),
			schema.UserMessage(userGoal),
		}
		runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: child})
		iter := runner.Run(ctx, history)
		for event, ok := iter.Next(); ok; event, ok = iter.Next() {
			require.NoError(t, event.Err)
		}
		require.EqualValues(t, 1, sends.Load())
		require.Zero(t, reads.Load())
		select {
		case got := <-result:
			require.True(t, got.goal, "user goal must remain in actual wire")
			require.Equal(t, requiredFact, got.required)
			require.Equal(t, recentFact, got.recent)
			return got
		default:
			t.Fatal("no provider wire observed")
			return wireResult{}
		}
	}
	full := run(t, 1<<20)
	require.Equal(t, redundant, full.optional)
	reduced := run(t, 512)
	require.NotEmpty(t, reduced.optional, "retain tool-call/result association")
	require.NotEqual(t, redundant, reduced.optional)
	require.Less(t, reduced.bytes, full.bytes)
	t.Logf("synthetic provider request bytes: full=%d reduced=%d", full.bytes, reduced.bytes)
}
