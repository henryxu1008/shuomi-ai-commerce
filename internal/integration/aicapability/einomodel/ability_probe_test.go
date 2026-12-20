package einomodel

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const probeBeijing = "https://llm-example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

func TestAbilityProbesUseIndependentWires(t *testing.T) {
	id := ai.TextTestInvocationID("1380aaf2-03a1-4c59-a206-386673be7724")
	const img = `{"output":{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":[{"image":"https://dashscope-result-sh.oss-cn-shanghai.aliyuncs.com/a.png?Expires=123"}]}}]},"usage":{"image_count":1,"width":1024,"height":1024},"request_id":"fixture"}`
	const vision = `{"object":"chat.completion","model":"future-v1","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"RED"}}],"usage":{"prompt_tokens":91,"completion_tokens":2,"total_tokens":93}}`
	for _, tc := range []struct {
		kind, reply string
		pass, known bool
	}{
		{"generation", strings.Replace(img, `"choices"`, `"task_status":"PENDING","choices"`, 1), false, true},
		{"editing", strings.Replace(img, `"image":`, `"type":"text","image":`, 1), false, true},
		{"generation", img, true, true}, {"editing", img, true, true}, {"generation", strings.Replace(img, "https://dashscope-result-sh.oss-cn-shanghai.aliyuncs.com", "http://localhost", 1), false, true}, {"editing", strings.Replace(img, "image_count\":1", "image_count\":2", 1), false, false},
		{"vision", vision, true, true}, {"vision", strings.Replace(vision, "RED", "OK", 1), false, true},
	} {
		w, ok := NewAbilityProbe("bailian", probeBeijing, "future-v1", "", tc.kind)
		require.True(t, ok)
		sends := 0
		tr := openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
			sends++
			b, _ := io.ReadAll(r.Body)
			require.Equal(t, "llm-example.cn-beijing.maas.aliyuncs.com", r.URL.Host)
			require.Equal(t, tc.kind != "generation", strings.Contains(string(b), "data:image/png;base64,"))
			if tc.kind == "vision" {
				require.Equal(t, "/compatible-mode/v1/chat/completions", r.URL.Path)
			} else {
				require.Equal(t, "/api/v1/services/aigc/multimodal-generation/generation", r.URL.Path)
				require.Contains(t, string(b), `"n":1`)
			}
			return &http.Response{Header: http.Header{"Content-Type": {"application/json"}}, StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
		})
		for _, pass := range []bool{false, true} {
			o := SendPlatformTest(context.Background(), w, id, "fake", time.Now().Add(time.Minute), func(context.Context) bool { return pass }, tr)
			require.Equal(t, pass, o.Sent)
			require.Equal(t, pass && tc.pass, o.Passed, tc.kind)
			require.Equal(t, pass && tc.known, o.Usage.Known, tc.kind)
		}
		require.Equal(t, 1, sends)
	}
	_, ok := NewAbilityProbe("bailian", "https://other.example/compatible-mode/v1", "m", "", "generation")
	require.False(t, ok)
}

func TestAbilityOpenAIVisionBoundsOnlyTheImageRequest(t *testing.T) {
	const model = "gpt-5.4-mini"
	const snapshot = "gpt-5.4-mini-2026-03-17"
	const answer = `{"id":"resp_fake","object":"response","model":"gpt-5.4-mini-2026-03-17","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"RED"}]}],"usage":{"input_tokens":500,"output_tokens":2,"total_tokens":502}}`
	w, ok := NewAbilityProbe("openai", "https://api.openai.com/v1", model, snapshot, "vision")
	require.True(t, ok)
	gate := func(context.Context) bool { return true }
	count := "4097"
	tr := openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(req.Body)
		require.Contains(t, string(b), "data:image/png;base64,")
		require.Equal(t, "api.openai.com", req.URL.Host)
		data := answer
		if req.URL.Path == "/v1/responses/input_tokens" {
			require.NotContains(t, string(b), "max_output_tokens")
			data = `{"object":"response.input_tokens","input_tokens":` + count + "}"
		} else {
			require.Equal(t, "/v1/responses", req.URL.Path)
			require.Contains(t, string(b), `"store":false`)
		}
		return &http.Response{Header: http.Header{"Content-Type": {"application/json"}}, StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	n, why := CountPlatformTestInput(t.Context(), w, "fake", gate, tr)
	require.Zero(t, n)
	require.Equal(t, "input-count-exceeded", why)
	count = "500"
	n, why = CountPlatformTestInput(t.Context(), w, "fake", gate, tr)
	require.Empty(t, why)
	require.EqualValues(t, 500, n)
	o := SendPlatformTest(t.Context(), w, ai.TextTestInvocationID("1380aaf2-03a1-4c59-a206-386673be7724"), "fake", time.Now().Add(time.Minute), gate, tr)
	require.True(t, o.Passed, "%+v", o)
	echo := observePlatformTest(w.wire, []byte(strings.Replace(answer, snapshot, model, 1)), OpenAITextProbeObservation{})
	require.True(t, echo.Usage.Known)
	require.False(t, echo.Passed, "an alias echo does not identify the quoted snapshot")
}
