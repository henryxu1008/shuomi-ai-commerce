package einomodel

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const probeBeijing = "https://llm-example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

func TestOpenAIImageProbeUsesOnlyFrozenImagesEndpoint(t *testing.T) {
	const base, model, snapshot = "https://api.openai.com/v1", "image-future", "image-future-2026-12-01"
	id := ai.TextTestInvocationID("1380aaf2-03a1-4c59-a206-386673be7724")
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 1024, 1024))
	for i := range img.Pix {
		img.Pix[i] = byte(i * i >> 16)
	}
	require.NoError(t, png.Encode(&b, img))
	require.Greater(t, b.Len(), 64<<10)
	encoded := base64.StdEncoding.EncodeToString(b.Bytes())
	for _, tc := range []struct {
		kind, path string
		image      int
	}{
		{"generation", "/images/generations", 0},
		{"generation", "/images/generations", 40},
		{"editing", "/images/edits", 321},
	} {
		w, ok := NewAbilityProbe("openai", base, model, snapshot, tc.kind)
		require.True(t, ok)
		_, ok = NewAbilityProbe("openai", base, model, "", tc.kind)
		require.False(t, ok)
		_, ok = NewAbilityProbe("openai", "https://other.example/v1", model, snapshot, tc.kind)
		require.False(t, ok)
		sends := 0
		code := 200
		body := fmt.Sprintf(`{"model":%q,"quality":"low","size":"1024x1024","data":[{"b64_json":%q}],"usage":{"input_tokens":%d,"output_tokens":824,"total_tokens":%d,"input_tokens_details":{"text_tokens":12,"image_tokens":%d}}}`, snapshot, encoded, 12+tc.image, 836+tc.image, tc.image)
		tr := openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
			sends++
			require.Equal(t, base+tc.path, r.URL.String())
			require.Equal(t, "POST", r.Method)
			require.Nil(t, r.GetBody)
			require.Equal(t, "application/json", r.Header.Get("Content-Type"))
			require.Equal(t, "Bearer fake", r.Header.Get("Authorization"))
			data, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			var req map[string]any
			require.NoError(t, json.Unmarshal(data, &req))
			require.Equal(t, snapshot, req["model"])
			require.Equal(t, "1024x1024", req["size"])
			require.Equal(t, "low", req["quality"])
			require.EqualValues(t, 1, req["n"])
			require.NotContains(t, req, "stream")
			if tc.kind == "editing" {
				require.Equal(t, false, req["store"])
				require.Equal(t, []any{map[string]any{"image_url": probeSquare()}}, req["images"])
			} else {
				require.NotContains(t, req, "store")
				require.NotContains(t, req, "images")
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		allow := func(context.Context) bool { return true }
		_, why := CountPlatformTestInput(t.Context(), w, "fake", allow, tr)
		require.NotEmpty(t, why)
		run := func(pass bool) OpenAITextProbeObservation {
			return SendPlatformTest(t.Context(), w, id, "fake", time.Now().Add(time.Minute), func(context.Context) bool { return pass }, tr)
		}
		require.False(t, run(false).Sent)
		require.Zero(t, sends)
		o := run(true)
		require.True(t, o.Passed, "%+v", o)
		require.Equal(t, snapshot, o.ResponseModel)
		require.Equal(t, 1, sends)
		require.Equal(t, ObservedUsage{Known: true, PromptTokens: 12 + tc.image, CompletionTokens: 824, TotalTokens: 836 + tc.image,
			BillableUsage: &ai.BillableModelUsage{MappingVersion: ai.OpenAIImageTokensV1, Complete: true, InputText: 12, InputImage: int64(tc.image), OutputImage: 824}}, o.Usage)
		code = 500
		failed := run(true)
		require.False(t, failed.Passed)
		require.True(t, failed.Usage.Known)
		code = 200
		body = strings.Replace(body, encoded, "bad", 1)
		o = run(true)
		require.False(t, o.Passed)
		require.True(t, o.Usage.Known)
		require.Equal(t, "probe_reply_unverified", o.Status)
		body = strings.Replace(body, `"text_tokens":12,`, "", 1)
		o = run(true)
		require.True(t, o.Sent)
		require.False(t, o.Passed)
		require.False(t, o.Usage.Known)
		require.Equal(t, "probe_usage_unverified", o.Status)
		require.Equal(t, 4, sends)
	}
}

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
