package einomodel

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestManualProbeTerminalResponse(t *testing.T) {
	const model = "future-model"
	const base = "https://api.openai.com/v1"
	const done = `{"object":"response","status":"completed","model":"future-model","output":[]}`
	const failed = `{"error":{"type":"server_error","message":"failed"},"status":"failed"}`
	const reject = `{"error":{"code":"invalid_request_error","message":"invalid"}}`
	const vision = `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"RED"}}]}`
	text, ok := NewPlatformTestWire("openai", base, model, "", 32)
	require.True(t, ok)
	see, ok := NewAbilityProbe("bailian", probeBeijing, model, "", "vision")
	require.True(t, ok)
	draw, ok := NewAbilityProbe("bailian", probeBeijing, model, "", "generation")
	require.True(t, ok)
	edit, ok := NewAbilityProbe("openai", base, model, "future-v1", "editing")
	require.True(t, ok)
	grs, ok := NewPresetImageProbe(ai.PresetImage{Provider: "grsai", Model: "gpt-image-2.6-flare", Ability: "generation", Variant: "grsai-gpt-v1", Rates: ai.OfficialModelRates{OutputImagePerItem: 130000}, Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}}, "https://grsaiapi.com/v1")
	require.True(t, ok)
	for _, tc := range []struct {
		name     string
		wire     PlatformTestWire
		code     int
		body     string
		terminal bool
	}{
		{"openai", text, 200, done, true},
		{"vision", see, 200, vision, true},
		{"editing", edit, 200, `{"data":[{"b64_json":"invalid"}]}`, true},
		{"generation", draw, 200, `{"output":{"choices":[{"finish_reason":"stop"}]}}`, true},
		{"refused", text, 400, reject, true},
		{"id-only", text, 200, `{"id":"resp_queued"}`, false},
		{"empty-auth", text, 401, "", true},
		{"empty-image", grs, 403, "", true},
		{"numeric-status", see, 429, `{"status":429,"error":"rejected"}`, true},
		{"error-status", grs, 422, `{"status":"error","message":"invalid"}`, true},
		{"accepted-error", grs, 422, `{"status":"running"}`, false},
		{"read-error-image", grs, 404, reject, false},
		{"task-id-only", draw, 403, `{"output":{"task_id":"unknown"}}`, false},
		{"conflicting-usage", text, 429, `{"status":"completed","usage":{"input_tokens":999999}}`, false},
		{"multi-image-part", grs, 200, `{"status":"succeeded","results":[{},{}]}`, false},
		{"unauthorized", see, 401, reject, true},
		{"forbidden", draw, 403, reject, true},
		{"missing", edit, 404, reject, true},
		{"invalid", text, 422, reject, true},
		{"rate", grs, 429, reject, true},
		{"server", see, 500, failed, true},
		{"upstream", grs, 503, `{"status":"failed","error":"model unavailable"}`, true},
		{"grs-failed", grs, 200, `{"status":"failed","id":"abc"}`, true},
		{"grs-running", grs, 200, `{"status":"running","id":"abc"}`, false},
		{"grs-queued", grs, 200, `{"status":"queued","id":"abc"}`, false},
		{"grs-id-only", grs, 200, `{"id":"abc"}`, false},
		{"pending", draw, 200, `{"output":{"task_status":"PENDING","choices":[{"finish_reason":"stop"}]}}`, false},
		{"multiple", draw, 200, `{"output":{"choices":[{"finish_reason":"stop"}]},"usage":{"image_count":2}}`, false},
		{"multi-edit", edit, 200, `{"data":[{},{}]}`, false},
		{"accepted", text, 202, done, false},
		{"running", text, 200, `{"object":"response","status":"in_progress","output":[]}`, false},
		{"duplicate", text, 200, `{"status":"running","status":"completed","object":"response"}`, false},
		{"invalid-body", text, 200, `{"x":`, false},
		{"oversize", text, 200, done + strings.Repeat(" ", 64<<10), false},
		{"timeout", draw, 504, failed, false},
		{"gateway", grs, 502, failed, false},
		{"proxy", text, 503, `{"error":"bad gateway"}`, false},
		{"empty", text, 500, "", false},
		{"lost", text, 0, "", false},
		{"read-error", text, 401, reject, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			tr := openAIProbeTransport(func(*http.Request) (*http.Response, error) {
				calls++
				if tc.code == 0 {
					return nil, context.DeadlineExceeded
				}
				h := http.Header{"Content-Type": {"application/json"}}
				var body io.Reader = strings.NewReader(tc.body)
				if tc.body == "" {
					return &http.Response{StatusCode: tc.code, Body: http.NoBody}, nil
				}
				if strings.HasPrefix(tc.name, "read-error") {
					body = io.MultiReader(body, brokenProbeReader{})
				}
				if !tc.terminal {
					h.Set("X-Request-Id", "req-fixture")
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(body), Header: h}, nil
			})
			out := SendPlatformTest(t.Context(), tc.wire, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return true }, tr)
			require.Equal(t, 1, calls)
			require.True(t, out.Sent)
			require.False(t, out.Usage.Known)
			require.False(t, out.Passed)
			if tc.terminal {
				require.Equal(t, tc.code, out.ResponseStatus)
				require.Empty(t, out.RequestHash)
			} else {
				require.Zero(t, out.ResponseStatus)
				if tc.code == 200 {
					require.Equal(t, "probe_unknown", out.Status)
				}
			}
		})
	}
}

type brokenProbeReader struct{}

func (brokenProbeReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
