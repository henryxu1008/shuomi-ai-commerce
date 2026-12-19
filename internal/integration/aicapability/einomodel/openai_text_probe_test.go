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
			obs := SendApprovedOpenAITextProbe(t.Context(), w, id, "synthetic-only", time.Now().Add(time.Hour), func(context.Context) bool { return false }, transport)
			require.False(t, obs.Sent)
			require.Zero(t, calls)
			obs = SendApprovedOpenAITextProbe(t.Context(), w, id, "synthetic-only", time.Now().Add(time.Hour), func(context.Context) bool { return true }, transport)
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
		got := SendApprovedOpenAITextProbe(t.Context(), w, id, "synthetic-only", quoteExpires, func(context.Context) bool {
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

func TestOpenAIPlainChatVerifierUsesExactWireAndDoesNotTrustWrongReply(t *testing.T) {
	const model = "synthetic-plain-selected"
	w, ok := NewOpenAIPlainChatVerificationWire(model, 32)
	require.True(t, ok)
	other, ok := NewOpenAITextProbeWire(model, 32)
	require.True(t, ok)
	require.NotEqual(t, other.Digest(), w.Digest())
	good := `{"id":"synthetic","object":"chat.completion","model":"synthetic-plain-selected","service_tier":"default","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`
	for _, tc := range []struct {
		name, body   string
		valid, known bool
	}{
		{"plain", good, true, true},
		{"wrong model", strings.Replace(good, model, "synthetic-neighbor", 1), false, false},
		{"wrong tier", strings.Replace(good, `"default"`, `"priority"`, 1), false, false},
		{"no usage", strings.Replace(good, `,"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}`, "", 1), false, false},
		{"fake body with usage", strings.Replace(good, `"chat.completion"`, `"response"`, 1), false, true},
		{"wrong plain text", strings.Replace(good, `"OK"`, `"refused"`, 1), false, true},
		{"tool call is not a plain reply", strings.Replace(good, `"content":"OK"`, `"content":"OK","tool_calls":[{}]`, 1), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			trans := openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, credential.OfficialOpenAIBaseURL+"/chat/completions", r.URL.String())
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.JSONEq(t, `{"model":"synthetic-plain-selected","messages":[{"role":"system","content":"Reply with plain text. Do not use tools."},{"role":"user","content":"Reply only with OK."}],"max_completion_tokens":32,"store":false}`, string(body))
				require.Nil(t, r.GetBody)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			id := aicapability.OpenAITextProbeInvocationID("synthetic-plain")
			out := SendOpenAITextProbe(t.Context(), w, id, "fixture-only", func(context.Context) bool { return false }, trans)
			require.False(t, out.Sent)
			require.Zero(t, calls)
			out = SendOpenAITextProbe(t.Context(), w, id, "fixture-only", func(context.Context) bool { return true }, trans)
			require.Equal(t, tc.valid, out.Passed)
			require.Equal(t, tc.known, out.Usage.Known)
			require.Equal(t, 1, calls)
		})
	}
}

func TestFixedMiniResponsesCannotReuseOtherSendersOrReceipts(t *testing.T) {
	const model = aicapability.OpenAIFixedMiniDiagnosticModel
	id := aicapability.OpenAIFixedMiniInvocationID("synthetic-account")
	v2, ok := NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniResponsesVersion)
	require.True(t, ok)
	v1, ok := NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniDiagnosticVersion)
	require.True(t, ok)
	generic, ok := NewOpenAITextProbeWire(model, 32)
	require.True(t, ok)
	require.NotEqual(t, generic.Digest(), v2.Digest(), "the two purposes have independent wires")
	require.NotEqual(t, v1.Digest(), v2.Digest())
	deadline := time.Now().Add(time.Minute)
	gate := func(context.Context) bool { return true }
	never := openAIProbeTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("wrong sender or expired approval")
		return nil, nil
	})
	require.False(t, SendApprovedOpenAITextProbe(t.Context(), v2, id, "fake", deadline, gate, never).Sent)
	require.False(t, SendApprovedOpenAIMiniDiagnostic(t.Context(), generic, id, "fake", deadline, gate, never).Sent)
	require.False(t, SendApprovedOpenAIMiniDiagnostic(t.Context(), v2, id, "fake", time.Now().Add(-time.Second), gate, never).Sent)
	good := `{"id":"resp_fake","object":"response","model":"gpt-5.4-mini-2026-03-17","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":24,"output_tokens":2,"total_tokens":26}}`
	for _, tc := range []struct {
		name, raw     string
		passed, usage bool
		mime          []string
	}{
		{"valid", good, true, true, []string{"application/json; charset=UTF-8"}},
		{"another model", strings.Replace(good, model, "gpt-other", 1), false, false, []string{"application/json"}},
		{"another tier", strings.Replace(good, "default", "priority", 1), false, false, []string{"application/json"}},
		{"bad usage", strings.Replace(good, `"total_tokens":26`, `"total_tokens":99`, 1), false, false, []string{"application/json"}},
		{"tool", strings.Replace(good, `"type":"message"`, `"type":"function_call"`, 1), false, false, []string{"application/json"}},
		{"refusal", strings.Replace(good, "output_text", "refusal", 1), false, true, []string{"application/json"}},
		{"old response", `{"object":"chat.completion","model":"gpt-5.4-mini-2026-03-17","service_tier":"default","choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`, false, false, []string{"application/json"}},
		{"valid with explicit null error", strings.Replace(good, `"id":"resp_fake"`, `"id":"resp_fake","error":null`, 1), true, true, []string{"application/json"}},
		{"error with plausible usage", strings.Replace(good, `"id":"resp_fake"`, `"id":"resp_fake","error":{"code":"fixture"}`, 1), false, false, []string{"application/json"}},
		{"missing object", strings.Replace(good, `"object":"response",`, "", 1), false, false, []string{"application/json"}},
		{"wrong object with plausible response", strings.Replace(good, `"object":"response"`, `"object":"chat.completion"`, 1), false, false, []string{"application/json"}},
		{"non-json content type", good, false, false, []string{"text/plain"}},
		{"missing content type", good, false, false, nil},
		{"ambiguous content type", good, false, false, []string{"application/json", "text/html"}},
		{"non UTF-8 JSON", good, false, false, []string{"application/json; charset=iso-8859-1"}},
		{"malformed JSON", good + "garbage", false, false, []string{"application/json"}},
		{"invalid UTF8 bytes", strings.Replace(good, "resp_fake", "resp_\xff", 1), false, false, []string{"application/json"}},
		{"duplicate object", strings.Replace(good, `"object":"response"`, `"object":"response","object":"response"`, 1), false, false, []string{"application/json"}},
		{"lost", "", false, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sends := 0
			obs := SendApprovedOpenAIMiniDiagnostic(t.Context(), v2, id, "fake", deadline, gate, openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
				sends++
				require.Equal(t, "https://api.openai.com/v1/responses", req.URL.String())
				raw, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.Equal(t, v2.body, raw)
				require.Nil(t, req.GetBody)
				require.JSONEq(t, `{"model":"gpt-5.4-mini-2026-03-17","instructions":"Reply with plain text. Do not use tools.","input":"Reply only with OK.","max_output_tokens":32,"store":false,"background":false,"service_tier":"default"}`, string(raw))
				if tc.raw == "" {
					return nil, errors.New("fixture timeout")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": tc.mime}, Body: io.NopCloser(strings.NewReader(tc.raw))}, nil
			}))
			require.Equal(t, 1, sends)
			require.True(t, obs.Sent)
			require.Equal(t, tc.passed, obs.Passed)
			require.Equal(t, tc.usage, obs.Usage.Known)
		})
	}
}
