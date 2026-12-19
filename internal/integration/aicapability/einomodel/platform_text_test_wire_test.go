package einomodel

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPlatformTextTestAdapters(t *testing.T) {
	id := aicapability.TextTestInvocationID("1380aaf2-03a1-4c59-a206-386673be7724")
	allow := func(context.Context) bool { return true }
	for _, provider := range []string{"openai", "bailian"} {
		model := "future-text-2027"
		url := "https://api.openai.com/v1"
		out := 192
		if provider == "bailian" {
			url = "https://example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
			out = 32
		}
		wire, ok := NewPlatformTestWire(provider, url, model, "", out)
		require.True(t, ok)
		calls := 0
		transport := miniCountStub(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Nil(t, r.GetBody)
			require.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
			raw, _ := io.ReadAll(r.Body)
			require.Contains(t, string(raw), model)
			require.Contains(t, string(raw), "Reply only with OK.")
			var body string
			if provider == "openai" && calls == 1 {
				require.Equal(t, url+"/responses/input_tokens", r.URL.String())
				require.NotContains(t, string(raw), "max_output_tokens")
				body = `{"object":"response.input_tokens","input_tokens":11}`
			} else if provider == "openai" {
				require.Equal(t, url+"/responses", r.URL.String())
				require.Contains(t, string(raw), `"max_output_tokens":192`)
				body = `{"id":"resp_1","object":"response","status":"completed","service_tier":"default","model":"future-text-2027","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK."}]}],"usage":{"input_tokens":11,"output_tokens":2,"total_tokens":13,"input_tokens_details":{"cached_tokens":0}}}`
			} else {
				require.Equal(t, url+"/chat/completions", r.URL.String())
				require.Contains(t, string(raw), `"enable_thinking":false`)
				body = `{"object":"chat.completion","model":"future-text-2027","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":11,"completion_tokens":2,"total_tokens":13}}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		if provider == "openai" {
			n, reason := CountPlatformTestInput(t.Context(), wire, "fixture", allow, transport)
			require.Empty(t, reason)
			require.EqualValues(t, 11, n)
		}
		observed := SendPlatformTest(t.Context(), wire, id, "fixture", time.Now().Add(time.Minute), allow, transport)
		require.True(t, observed.Passed, "%+v", observed)
		require.Equal(t, provider == "bailian", observed.ReplyOK)
		require.Equal(t, 13, observed.Usage.TotalTokens)
		require.Equal(t, map[string]int{"openai": 2, "bailian": 1}[provider], calls)
		require.False(t, SendPlatformTest(t.Context(), wire, id, "fixture", time.Now().Add(time.Minute), func(context.Context) bool { return false }, transport).Sent)
	}
	_, ok := NewPlatformTestWire("openai", "https://untrusted.example/v1", "future", "", 32)
	require.False(t, ok)
	_, ok = NewPlatformTestWire("bailian", "https://untrusted.example/v1", "future", "", 32)
	require.False(t, ok)
}
