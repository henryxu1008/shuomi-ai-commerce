package einomodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const (
	openAITextProbeInstruction = "This is a connectivity check. Reply exactly as requested."
	openAITextProbeInput       = "Reply only with OK."
	openAITextProbeReply       = "OK"
)

type OpenAITextProbeWire struct {
	body   []byte
	model  string
	output int
	digest string
}

func NewOpenAITextProbeWire(model string, output int) (OpenAITextProbeWire, bool) {
	if !aicapability.ValidRegisteredPlatformTextModel(model) || output < 16 || output > aicapability.OpenAITextProbeMaximumOutput {
		return OpenAITextProbeWire{}, false
	}
	p := responsesTextRequest(ComponentConfig{ModelID: model, Adapter: AdapterOpenAIResponses,
		AdapterPolicyVersion: OpenAIRegisteredResponsesPolicy, MaximumOutputTokens: output}, openAITextProbeInstruction, openAITextProbeInput)
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > 1024 {
		return OpenAITextProbeWire{}, false
	}
	digest := sha256.Sum256(raw)
	return OpenAITextProbeWire{body: raw, model: model, output: output, digest: hex.EncodeToString(digest[:])}, true
}

func (w OpenAITextProbeWire) Digest() string { return w.digest }

type OpenAITextProbeObservation struct {
	Sent        bool
	Passed      bool
	Status      string
	RequestHash string
	Usage       ObservedUsage
}

func openAITextProbeContext(ctx context.Context, now, quoteExpires time.Time) (context.Context, context.CancelFunc) {
	deadline := now.Add(8 * time.Second)
	if quoteExpires.Before(deadline) {
		deadline = quoteExpires
	}
	return context.WithDeadline(ctx, deadline) // A shorter parent deadline still wins.
}

// SendOpenAITextProbe sends one already-frozen SDK wire body. Outbound
// RoundTrip is deliberately single, with no SDK automatic retry or redirect.
// Its normal transport does public TLS DNS and host verification. The test
// composition may provide a local synthetic round tripper instead.
func SendOpenAITextProbe(ctx context.Context, w OpenAITextProbeWire, id, key string, quoteExpires time.Time, gate func(context.Context) bool, transport http.RoundTripper) OpenAITextProbeObservation {
	if ctx == nil || w.digest == "" || key == "" || transport == nil || gate == nil || !aicapability.IsScopedCommandID("oaip-", id) {
		return OpenAITextProbeObservation{}
	}
	ctx, cancel := openAITextProbeContext(ctx, time.Now(), quoteExpires)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credential.OfficialOpenAIBaseURL+"/responses", bytes.NewReader(w.body))
	if err != nil {
		return OpenAITextProbeObservation{}
	}
	req.GetBody = nil
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-Client-Request-Id", id)
	if ctx.Err() != nil || !gate(ctx) || ctx.Err() != nil {
		return OpenAITextProbeObservation{}
	}
	out := OpenAITextProbeObservation{Sent: true, Status: "probe_unknown"}
	resp, err := transport.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return out
	}
	defer resp.Body.Close()
	if v := resp.Header.Get("X-Request-Id"); len(v) > 0 && len(v) <= 128 {
		hash := sha256.Sum256([]byte(v))
		out.RequestHash = hex.EncodeToString(hash[:])
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		out.Status = "probe_authentication"
		return out
	case http.StatusForbidden:
		out.Status = "probe_permission"
		return out
	case http.StatusNotFound:
		out.Status = "probe_model_not_accessible"
		return out
	case http.StatusTooManyRequests:
		out.Status = "probe_rate_limit"
		return out
	case http.StatusOK:
	default:
		return out
	}
	const maxReply = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(raw) > maxReply {
		return out
	}
	u, _ := observeResponsesTextUsage(raw, GuardConfig{ModelID: w.model, Adapter: AdapterOpenAIResponses,
		AdapterPolicyVersion: OpenAIRegisteredResponsesPolicy, MaximumOutputTokens: w.output, platformProbeMetering: true})
	if !u.Known || u.BillableUsage == nil || u.PromptTokens <= 0 {
		out.Status = "probe_usage_unverified"
		return out
	}
	out.Usage = u
	out.Status = "probe_reply_unverified"
	if validOpenAITextProbeReply(raw, w.model) && u.CompletionTokens > 0 {
		out.Passed = true
		out.Status = ""
	}
	return out
}

func validOpenAITextProbeReply(raw []byte, model string) bool {
	var v struct {
		Model       string          `json:"model"`
		Status      string          `json:"status"`
		ServiceTier string          `json:"service_tier"`
		Error       json.RawMessage `json:"error"`
		Incomplete  json.RawMessage `json:"incomplete_details"`
		Output      []struct {
			Type    string `json:"type"`
			Role    string `json:"role"`
			Status  string `json:"status"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	isNull := func(b []byte) bool { return len(b) == 0 || bytes.Equal(b, []byte("null")) }
	if !decodeOfficialUsage(raw, &v) || v.Model != model || v.Status != "completed" || v.ServiceTier != "default" ||
		!isNull(v.Error) || !isNull(v.Incomplete) || len(v.Output) < 1 || len(v.Output) > 4 {
		return false
	}
	count := 0
	for _, item := range v.Output {
		if item.Type == "reasoning" {
			continue
		}
		if item.Type != "message" || item.Role != "assistant" || item.Status != "completed" ||
			len(item.Content) != 1 || item.Content[0].Type != "output_text" || item.Content[0].Text != openAITextProbeReply {
			return false
		}
		count++
	}
	return count == 1
}
