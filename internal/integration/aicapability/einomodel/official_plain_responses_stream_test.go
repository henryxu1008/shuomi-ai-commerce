package einomodel

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

const officialPlainFixtureBody = `{"id":"resp_fixture","object":"response","model":"gpt-5.4-mini-2026-03-17","service_tier":"default","status":"completed","output":[{"id":"msg_fixture","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"hello"}]}],"usage":{"input_tokens":30,"input_tokens_details":{"cached_tokens":3},"output_tokens":8,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":38}}`

func TestOfficialPlainResponsesStream(t *testing.T) {
	cfg := GuardConfig{ModelID: "gpt-5.4-mini-2026-03-17", MaximumResponseBytes: 16384, MaximumOutputTokens: 32, BillingUsageVersion: aicapability.ReferenceTextTotalsV1}
	var frames bytes.Buffer
	require.NoError(t, responsewire.WriteMiniPlainFixtureStream(&frames, []byte(officialPlainFixtureBody)))
	stream := frames.String()
	receive := func(ctx context.Context, s string) (string, string, error) {
		var preview strings.Builder
		raw, err := readOfficialPlainResponsesStream(ctx, strings.NewReader(s), cfg, func(_ context.Context, delta string) { preview.WriteString(delta) })
		return string(raw), preview.String(), err
	}
	for _, s := range []string{stream, strings.ReplaceAll(": ping\n\n"+stream+"data: [DONE]\n\n", "\n", "\r\n")} {
		raw, seen, err := receive(t.Context(), s)
		require.NoError(t, err)
		require.Equal(t, "hello", seen)
		out, u, _ := observeOfficialPlainResponses([]byte(raw), cfg)
		require.Equal(t, out, "hello")
		require.True(t, u.Known)
		require.Equal(t, 38, u.TotalTokens)
	}
	finished := strings.Index(stream, "event: response.completed")
	cases := map[string]string{
		"text done only":        stream[:strings.Index(stream, "event: response.content_part.done")],
		"truncated terminal":    strings.TrimSuffix(stream, "\n\n"),
		"failed":                strings.ReplaceAll(stream, "response.completed", "response.failed"),
		"early sentinel":        stream[:finished] + "data: [DONE]\n\n",
		"missing usage":         stream[:finished] + strings.Replace(stream[finished:], "\"usage\":", "\"no_usage\":", 1),
		"wrong model":           strings.Replace(stream, cfg.ModelID, "wrong-model", 1),
		"mismatched response":   stream[:finished] + strings.Replace(stream[finished:], "resp_fixture", "resp_other", 1),
		"mismatched item":       stream[:finished] + strings.Replace(stream[finished:], "msg_fixture", "msg_other", 1),
		"mismatched text":       stream[:finished] + strings.Replace(stream[finished:], "hello", "other", 1),
		"nonzero content index": strings.Replace(stream, "\"content_index\":0", "\"content_index\":1", 1),
		"bad sequence":          strings.Replace(stream, "\"sequence_number\":2", "\"sequence_number\":4", 1),
		"split identity":        strings.Replace(stream, "\"item_id\":\"msg_fixture\"", "\"item_id\":\"msg_other\"", 1),
		"mismatched event":      strings.Replace(stream, "event: response.output_text.delta", "event: response.output_text.done", 1),
		"tool call":             strings.ReplaceAll(stream, "response.output_text.delta", "response.function_call_arguments.delta"),
		"tool item":             strings.Replace(stream, "\"type\":\"message\"", "\"type\":\"function_call\"", 1),
		"duplicate terminal":    stream + stream[finished:],
		"large body":            strings.Repeat(": heartbeat\n", plainProviderStreamLimit/12+2) + stream,
		"long frame":            strings.Repeat("x", plainProviderMaxEventBytes+1) + "\n" + stream,
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			raw, seen, err := receive(t.Context(), s)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Empty(t, raw)
			require.True(t, strings.HasPrefix("hello", seen))
		})
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	raw, seen, err := receive(canceled, stream)
	require.ErrorIs(t, err, ErrOutcomeUnknown)
	require.Empty(t, raw)
	require.Empty(t, seen)
}

func TestOfficialPlainResponsesStreamStageAdmission(t *testing.T) {
	cfg := GuardConfig{ModelID: "gpt-5.4-mini-2026-03-17", MaximumResponseBytes: 16384, MaximumOutputTokens: 32, BillingUsageVersion: aicapability.ReferenceTextTotalsV1}
	var frames bytes.Buffer
	require.NoError(t, responsewire.WriteMiniPlainFixtureStream(&frames, []byte(officialPlainFixtureBody)))
	stream := frames.String()
	inProgress := strings.Index(stream, "event: response.in_progress")
	completed := strings.Index(stream, "event: response.completed")
	require.Greater(t, inProgress, 0)
	require.Greater(t, completed, inProgress)

	for _, which := range []struct {
		name   string
		at     int
		before string
		after  string
	}{
		{"created wrong tier", 0, `"service_tier":"default"`, `"service_tier":"flex"`},
		{"created null tier", 0, `"service_tier":"default"`, `"service_tier":null`},
		{"created error", 0, `"object":"response"`, `"object":"response","error":{"code":"server_error"}`},
		{"in-progress wrong tier", inProgress, `"service_tier":"default"`, `"service_tier":"priority"`},
		{"in-progress error", inProgress, `"object":"response"`, `"object":"response","error":{"code":"server_error"}`},
		{"in-progress incomplete", inProgress, `"object":"response"`, `"object":"response","incomplete_details":{"reason":"max_output_tokens"}`},
		{"completed wrong tier", completed, `"service_tier":"default"`, `"service_tier":"flex"`},
		{"completed error", completed, `"object":"response"`, `"object":"response","error":{"code":"server_error"}`},
		{"completed refusal", completed, `"type":"output_text"`, `"type":"refusal","refusal":"no"`},
		{"completed zero usage", completed, `"usage":{"input_tokens":30,"input_tokens_details":{"cached_tokens":3},"output_tokens":8,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":38}`, `"usage":{"input_tokens":0,"input_tokens_details":{"cached_tokens":0},"output_tokens":0,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":0}`},
	} {
		t.Run(which.name, func(t *testing.T) {
			require.Contains(t, stream[which.at:], which.before)
			mutated := stream[:which.at] + strings.Replace(stream[which.at:], which.before, which.after, 1)
			var text strings.Builder
			raw, err := readOfficialPlainResponsesStream(t.Context(), strings.NewReader(mutated), cfg, func(_ context.Context, s string) { text.WriteString(s) })
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Empty(t, raw)
			if which.at < completed {
				require.Empty(t, text.String())
			} else {
				require.Equal(t, "hello", text.String()) // preview is provisional, never success
			}
		})
	}

	omittedStartTier := strings.ReplaceAll(stream[:completed], `"service_tier":"default",`, "") + stream[completed:]
	raw, err := readOfficialPlainResponsesStream(t.Context(), strings.NewReader(omittedStartTier), cfg, nil)
	require.NoError(t, err)
	require.NotEmpty(t, raw)
}
