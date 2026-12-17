package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type openAIProbeTransport func(*http.Request) (*http.Response, error)

func (f openAIProbeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAITextProbeNoRetryAndSettledEvidence(t *testing.T) {
	const name = "synthetic-exact-version"
	w, ok := NewOpenAITextProbeWire(name, 32)
	require.True(t, ok)
	id := aicapability.OpenAITextProbeInvocationID("test-reference")
	body := func(model, tier, phase, item, text string, in, out int, includeUsage bool) string {
		r := map[string]any{"id": "resp_fixture", "model": model, "status": phase, "service_tier": tier,
			"output": []any{map[string]any{"type": "message", "role": "assistant", "status": "completed",
				"content": []any{map[string]any{"type": item, "text": text}}}}}
		if phase == "incomplete" {
			r["incomplete_details"] = map[string]any{"reason": "max_output_tokens"}
		}
		if includeUsage {
			r["usage"] = map[string]int{"input_tokens": in, "output_tokens": out, "total_tokens": in + out}
		}
		p, _ := json.Marshal(r)
		return string(p)
	}
	content := body(name, "default", "completed", "output_text", "OK", 22, 3, true)
	for _, tc := range []struct {
		label, data, reason string
		code                int
		usage, pass         bool
	}{
		{"auth", "do not copy token", "probe_authentication", 401, false, false},
		{"permission", "do not copy token", "probe_permission", 403, false, false},
		{"missing model", "", "probe_model_not_accessible", 404, false, false},
		{"limit", "", "probe_rate_limit", 429, false, false},
		{"redirect forbidden", "", "probe_unknown", 302, false, false},
		{"timeout or lost reply", "", "probe_unknown", 0, false, false},
		{"valid", content, "", 200, true, true},
		{"wrong model", body("other", "default", "completed", "output_text", "OK", 22, 3, true), "probe_usage_unverified", 200, false, false},
		{"wrong tier", body(name, "priority", "completed", "output_text", "OK", 22, 3, true), "probe_usage_unverified", 200, false, false},
		{"no meter", body(name, "default", "completed", "output_text", "OK", 22, 3, false), "probe_usage_unverified", 200, false, false},
		{"refusal settles but is not verification", body(name, "default", "completed", "refusal", "OK", 22, 3, true), "probe_reply_unverified", 200, true, false},
		{"truncation settles but is not verification", body(name, "default", "incomplete", "output_text", "OK", 22, 32, true), "probe_reply_unverified", 200, true, false},
		{"token anomaly still observed", body(name, "default", "completed", "output_text", "OK", 222, 33, true), "", 200, true, true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			calls := 0
			transport := openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, credential.OfficialOpenAIBaseURL+"/responses", r.URL.String())
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, id, r.Header.Get("X-Client-Request-Id"))
				require.Equal(t, "Bearer synthetic-only", r.Header.Get("Authorization"))
				require.Nil(t, r.GetBody)
				if tc.code == 0 {
					return nil, errors.New("synthetic network failure")
				}
				return &http.Response{StatusCode: tc.code, Header: http.Header{"X-Request-Id": {"private-fixture-id"}, "Location": {"https://never-follow.invalid"}},
					Body: io.NopCloser(strings.NewReader(tc.data))}, nil
			})
			obs := SendOpenAITextProbe(t.Context(), w, id, "synthetic-only", time.Now().Add(time.Hour), func(context.Context) bool { return false }, transport)
			require.False(t, obs.Sent)
			require.Zero(t, calls)
			obs = SendOpenAITextProbe(t.Context(), w, id, "synthetic-only", time.Now().Add(time.Hour), func(context.Context) bool { return true }, transport)
			require.True(t, obs.Sent)
			require.Equal(t, tc.reason, obs.Status)
			require.Equal(t, tc.usage, obs.Usage.Known)
			require.Equal(t, tc.pass, obs.Passed)
			require.Equal(t, 1, calls)
			if tc.code != 0 {
				require.Len(t, obs.RequestHash, 64)
				require.NotContains(t, obs.RequestHash, "private-fixture-id")
			}
		})
	}
}

func TestOpenAITextProbeContextUsesFirstDeadline(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		label               string
		parent, quote, want time.Duration
	}{
		{"quote", 20 * time.Second, 3 * time.Second, 3 * time.Second},
		{"parent", 2 * time.Second, 20 * time.Second, 2 * time.Second},
		{"adapter timeout", 20 * time.Second, 20 * time.Second, 8 * time.Second},
		{"same cutoff", 8 * time.Second, 8 * time.Second, 8 * time.Second},
	} {
		t.Run(tc.label, func(t *testing.T) {
			parent, endParent := context.WithDeadline(t.Context(), now.Add(tc.parent))
			defer endParent()
			ctx, end := openAITextProbeContext(parent, now, now.Add(tc.quote))
			defer end()
			deadline, ok := ctx.Deadline()
			require.True(t, ok)
			require.Equal(t, now.Add(tc.want), deadline)
		})
	}
}

func TestOpenAITextProbeExpiredQuoteIsNotSent(t *testing.T) {
	w, ok := NewOpenAITextProbeWire("synthetic-exact-version", 32)
	require.True(t, ok)
	id := aicapability.OpenAITextProbeInvocationID("expired-local-test")
	for _, quoteExpires := range []time.Time{time.Now().Add(-time.Hour), {}} {
		got := SendOpenAITextProbe(t.Context(), w, id, "synthetic-only", quoteExpires, func(context.Context) bool {
			t.Fatal("expired quote must not enter the send gate")
			return false
		}, openAIProbeTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("expired quote must not invoke RoundTrip")
			return nil, nil
		}))
		require.False(t, got.Sent)
		require.Empty(t, got.Status)
		require.False(t, got.Usage.Known)
	}
}
