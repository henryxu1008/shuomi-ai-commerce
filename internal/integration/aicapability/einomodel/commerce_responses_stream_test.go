package einomodel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A terminal contains the authoritative action and usage; the separately
// framed reasoning is neither retained nor returned as a browser preview.
func TestCountedResponsesStreamTerminal(t *testing.T) {
	const model = "fixture-snapshot"
	action, _ := json.Marshal(`{"action":{"kind":"interrupt","reason":"need evidence"}}`)
	response := `{"id":"resp_fixture","object":"response","model":"fixture-snapshot","status":"completed","service_tier":"default","output":[{"id":"rs_fixture","type":"reasoning","summary":[{"type":"summary_text","text":"fixture summary"}]},{"id":"msg_fixture","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"action\":{\"kind\":\"interrupt\",\"reason\":\"need evidence\"}}"}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":0},"output_tokens":600,"output_tokens_details":{"reasoning_tokens":500},"total_tokens":624}}`
	// Include a realistic finite echo of schema/metadata, large enough for an
	// event to exceed the old plain stream's 24 KiB frame without expanding the action.
	response = strings.Replace(response, `"usage":`, `"metadata":{"fixture":"`+strings.Repeat("m", 32<<10)+`"},"usage":`, 1)
	cfg := GuardConfig{ModelID: model, MaximumResponseBytes: maximumResponsesEnvelopeBytes}
	build := func(terminal string) string {
		var s strings.Builder
		seq := 0
		emit := func(name, fields string) {
			fmt.Fprintf(&s, "event: %s\ndata: {\"type\":%q,\"sequence_number\":%d,%s}\n\n", name, name, seq, fields)
			seq++
		}
		start := `"response":{"id":"resp_fixture","object":"response","model":"fixture-snapshot","status":"in_progress","output":[],"service_tier":"default"}`
		emit("response.created", start)
		emit("response.in_progress", start)
		emit("response.output_item.added", `"output_index":0,"item":{"id":"rs_fixture","type":"reasoning","summary":[]}`)
		emit("response.reasoning_summary_part.added", `"output_index":0,"item_id":"rs_fixture","summary_index":0,"part":{"type":"summary_text","text":""}`)
		emit("response.reasoning_summary_text.delta", `"output_index":0,"item_id":"rs_fixture","summary_index":0,"delta":"fixture summary"`)
		emit("response.reasoning_summary_text.done", `"output_index":0,"item_id":"rs_fixture","summary_index":0,"text":"fixture summary"`)
		emit("response.reasoning_summary_part.done", `"output_index":0,"item_id":"rs_fixture","summary_index":0,"part":{"type":"summary_text","text":"fixture summary"}`)
		emit("response.output_item.done", `"output_index":0,"item":{"id":"rs_fixture","type":"reasoning","summary":[{"type":"summary_text","text":"fixture summary"}]}`)
		emit("response.output_item.added", `"output_index":1,"item":{"id":"msg_fixture","type":"message","role":"assistant","status":"in_progress","content":[]}`)
		emit("response.content_part.added", `"output_index":1,"item_id":"msg_fixture","content_index":0,"part":{"type":"output_text","text":""}`)
		emit("response.output_text.delta", `"output_index":1,"item_id":"msg_fixture","content_index":0,"delta":`+string(action))
		emit("response.output_text.done", `"output_index":1,"item_id":"msg_fixture","content_index":0,"text":`+string(action))
		emit("response.content_part.done", `"output_index":1,"item_id":"msg_fixture","content_index":0,"part":{"type":"output_text","text":`+string(action)+`}`)
		emit("response.output_item.done", `"output_index":1,"item":{"id":"msg_fixture","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":`+string(action)+`}]}`)
		emit("response.completed", `"response":`+terminal)
		return s.String()
	}
	require.True(t, json.Valid([]byte(response)))
	clean := build(response)
	actual, err := readCountedResponsesStream(t.Context(), strings.NewReader(clean), cfg)
	require.NoError(t, err)
	require.Equal(t, response, string(actual), "only the provider's terminal JSON is returned")
	require.Greater(t, len(actual), plainProviderMaxEventBytes)
	// Distinguish the 64 KiB terminal cap from the larger SSE event frame cap.
	atBound := strings.Replace(response, strings.Repeat("m", 32<<10), strings.Repeat("m", (32<<10)+maximumResponsesEnvelopeBytes-len(response)), 1)
	require.Len(t, atBound, maximumResponsesEnvelopeBytes)
	rawAtBound, err := readCountedResponsesStream(t.Context(), strings.NewReader(build(atBound)), cfg)
	require.NoError(t, err)
	require.Equal(t, atBound, string(rawAtBound))
	overBound := strings.Replace(atBound, `"metadata":{"fixture":"`, `"metadata":{"fixture":"x`, 1)
	require.Len(t, overBound, maximumResponsesEnvelopeBytes+1)

	terminal := strings.Index(clean, "event: response.completed")
	mutations := map[string]string{
		"missing-terminal":     clean[:terminal],
		"invalid-step":         strings.Replace(clean, `"sequence_number":4`, `"sequence_number":8`, 1),
		"duplicate-step":       strings.Replace(clean, `"sequence_number":4`, `"sequence_number":4,"sequence_number":4`, 1),
		"wrong-terminal-id":    clean[:terminal] + strings.ReplaceAll(clean[terminal:], "resp_fixture", "resp_different"),
		"wrong-terminal-model": clean[:terminal] + strings.ReplaceAll(clean[terminal:], model, "different-model"),
		"wrong-item":           strings.Replace(clean, `"item_id":"rs_fixture"`, `"item_id":"rs_wrong"`, 1),
		"remote-tool":          strings.ReplaceAll(clean, "response.reasoning_summary_text.delta", "response.function_call_arguments.delta"),
		"wrong-event-name":     strings.Replace(clean, "event: response.created", "event: response.in_progress", 1),
		"duplicate-terminal":   clean + clean[terminal:],
		"trailing-partial":     clean + "event: response.completed\n",
		"oversize-terminal":    build(overBound),
		"missing-delta":        strings.Replace(clean, `"delta":"fixture summary"`, `"unknown":"fixture summary"`, 1),
		"oversize-frame":       build(strings.Replace(response, `"metadata":`, `"extra":"`+strings.Repeat("x", 64<<10)+`","metadata":`, 1)),
		"oversize-total":       strings.Repeat(": heartbeat\n", countedResponsesStreamLimit/12+2) + clean,
	}
	for name, stream := range mutations {
		t.Run(name, func(t *testing.T) {
			raw, err := readCountedResponsesStream(t.Context(), strings.NewReader(stream), cfg)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Nil(t, raw)
		})
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	raw, err := readCountedResponsesStream(canceled, strings.NewReader(clean), cfg)
	require.ErrorIs(t, err, ErrOutcomeUnknown)
	require.Nil(t, raw)
}
