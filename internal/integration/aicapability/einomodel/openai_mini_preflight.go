package einomodel

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

const miniInstruction = "Reply with plain text. Do not use tools."

// CountFixedMiniInput projects the exact SDK request used by the fixed
// Responses sender. It cannot accept an endpoint or a caller-supplied prompt.
func CountFixedMiniInput(ctx context.Context, w OpenAITextProbeWire, key string, gate func(context.Context) bool, transport http.RoundTripper) (int64, string) {
	const failed = "input-count-failed"
	expected, ok := NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniResponsesVersion)
	if !ok || w.fixedVersion != expected.fixedVersion || w.Digest() != expected.Digest() || key == "" || transport == nil || gate == nil {
		return 0, failed
	}
	count, err := projectFixedResponseCount(w.body, expected.Digest(), aicapability.OpenAIFixedMiniDiagnosticModel, miniInstruction)
	if err != nil {
		return 0, failed
	}
	return countResponseInput(ctx, count, key, gate, transport)
}

func countResponseInput(ctx context.Context, count OpenAISolCountWire, key string, gate func(context.Context) bool, transport http.RoundTripper) (int64, string) {
	return countBoundedInput(ctx, count, key, gate, transport, aicapability.OpenAITextProbeMaximumInput)
}

// Connectivity probes have a short budget of their own. A real conversation
// shares its original deadline across counting and generation instead.
func countBoundedInput(ctx context.Context, count OpenAISolCountWire, key string, gate func(context.Context) bool, transport http.RoundTripper, maximum int64) (int64, string) {
	requestCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return sendInputCount(requestCtx, count, key, gate, transport, maximum, nil)
}

func sendInputCount(requestCtx context.Context, count OpenAISolCountWire, key string, gate func(context.Context) bool, transport http.RoundTripper, maximum int64, attempted func()) (int64, string) {
	const failed = "input-count-failed"
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, count.Endpoint, bytes.NewReader(count.Body))
	if err != nil {
		return 0, failed
	}
	req.GetBody = nil
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if requestCtx.Err() != nil || !gate(requestCtx) || requestCtx.Err() != nil {
		return 0, failed
	}
	if attempted != nil {
		attempted()
	}
	res, err := transport.RoundTrip(req)
	if err != nil || res == nil || res.Body == nil {
		return 0, "input-count-unknown"
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case 401:
		return 0, "input-count-authentication"
	case 403:
		return 0, "input-count-permission"
	case 404:
		return 0, "input-count-model-unavailable"
	case 429:
		return 0, "input-count-rate-limit"
	default:
		return 0, "input-count-rejected"
	}
	if !fixedMiniResponseJSON(res.Header) {
		return 0, failed
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1025))
	if err != nil {
		return 0, "input-count-unknown"
	}
	n, err := readBoundedResponseCount(raw, maximum)
	if err == ErrOpenAISolCountLimit {
		return 0, "input-count-exceeded"
	}
	if err != nil {
		return 0, failed
	}
	return n, ""
}
