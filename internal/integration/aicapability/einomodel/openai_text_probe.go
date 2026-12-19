package einomodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const (
	openAITextProbeInstruction = "This is a connectivity check. Reply exactly as requested."
	openAITextProbeInput       = "Reply only with OK."
	openAITextProbeReply       = "OK"
)

type OpenAITextProbeWire struct {
	body         []byte
	model        string
	output       int
	digest       string
	fixedVersion string
}

func NewOpenAITextProbeWire(model string, output int) (OpenAITextProbeWire, bool) {
	if !aicapability.ValidRegisteredPlatformTextModel(model) || output < 16 || output > aicapability.OpenAITextProbeMaximumOutput {
		return OpenAITextProbeWire{}, false
	}
	return newResponsesProbeWire(model, output, openAITextProbeInstruction, "")
}
func newResponsesProbeWire(model string, output int, instruction, version string) (OpenAITextProbeWire, bool) {
	p := responsesTextRequest(ComponentConfig{ModelID: model, Adapter: AdapterOpenAIResponses,
		AdapterPolicyVersion: OpenAIRegisteredResponsesPolicy, MaximumOutputTokens: output}, instruction, openAITextProbeInput)
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > 1024 {
		return OpenAITextProbeWire{}, false
	}
	digest := sha256.Sum256(raw)
	return OpenAITextProbeWire{body: raw, model: model, output: output, digest: hex.EncodeToString(digest[:]), fixedVersion: version}, true
}

func NewFixedMiniTextProbeWire(version string) (OpenAITextProbeWire, bool) {
	const instruction = "Reply with plain text. Do not use tools."
	const model = aicapability.OpenAIFixedMiniDiagnosticModel
	const output = aicapability.OpenAITextProbeMaximumOutput
	switch version {
	case aicapability.OpenAIFixedMiniResponsesVersion:
		return newResponsesProbeWire(model, output, instruction, version)
	case aicapability.OpenAIFixedMiniDiagnosticVersion:
		// Preserve the exact field order and bytes of the approved v1 wire.
		body := struct {
			Model    string                           `json:"model"`
			Messages []aicapability.PlainReplyMessage `json:"messages"`
			Output   int                              `json:"max_completion_tokens"`
			Store    bool                             `json:"store"`
			Tier     string                           `json:"service_tier"`
		}{model, []aicapability.PlainReplyMessage{{Role: "system", Content: instruction}, {Role: "user", Content: openAITextProbeInput}}, output, false, "default"}
		raw, err := json.Marshal(body)
		if err != nil || len(raw) > 1024 {
			return OpenAITextProbeWire{}, false
		}
		h := sha256.Sum256(raw)
		return OpenAITextProbeWire{body: raw, model: model, output: output, digest: hex.EncodeToString(h[:]), fixedVersion: version}, true
	default:
		return OpenAITextProbeWire{}, false
	}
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
	if w.fixedVersion != "" {
		return OpenAITextProbeObservation{}
	}
	return sendApprovedPlatformProbe(ctx, w, id, key, quoteExpires, gate, transport)
}

func SendApprovedOpenAIMiniDiagnostic(ctx context.Context, w OpenAITextProbeWire, id, key string, expires time.Time, gate func(context.Context) bool, transport http.RoundTripper) OpenAITextProbeObservation {
	if (w.fixedVersion != aicapability.OpenAIFixedMiniResponsesVersion && w.fixedVersion != aicapability.OpenAIFixedMiniDiagnosticVersion) ||
		w.model != aicapability.OpenAIFixedMiniDiagnosticModel || w.output != aicapability.OpenAITextProbeMaximumOutput || expires.IsZero() {
		return OpenAITextProbeObservation{}
	}
	return sendApprovedPlatformProbe(ctx, w, id, key, expires, gate, transport)
}

func sendApprovedPlatformProbe(ctx context.Context, w OpenAITextProbeWire, id, key string, quoteExpires time.Time, gate func(context.Context) bool, transport http.RoundTripper) OpenAITextProbeObservation {
	if ctx == nil || w.digest == "" || key == "" || transport == nil || gate == nil || !aicapability.IsScopedCommandID("oaip-", id) {
		return OpenAITextProbeObservation{}
	}
	ctx, cancel := openAITextProbeContext(ctx, time.Now(), quoteExpires)
	defer cancel()
	path := "/responses"
	if w.fixedVersion == aicapability.OpenAIFixedMiniDiagnosticVersion {
		path = "/chat/completions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, credential.OfficialOpenAIBaseURL+path, bytes.NewReader(w.body))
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
	if w.fixedVersion == aicapability.OpenAIFixedMiniResponsesVersion && !fixedMiniResponseJSON(resp.Header) {
		out.Status = "probe_usage_unverified"
		return out
	}
	const maxReply = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil || len(raw) > maxReply {
		return out
	}
	var u ObservedUsage
	var valid bool
	if w.fixedVersion == aicapability.OpenAIFixedMiniDiagnosticVersion {
		var identity struct {
			Model string `json:"model"`
			Tier  string `json:"service_tier"`
		}
		if decodeOfficialUsage(raw, &identity) && identity.Model == w.model && identity.Tier == "default" {
			u = observeReferenceTextUsage(raw)
			valid = validPlainChatVerificationReply(raw)
		}
	} else {
		if w.fixedVersion == aicapability.OpenAIFixedMiniResponsesVersion && !fixedMiniResponseEnvelope(raw) {
			out.Status = "probe_usage_unverified"
			return out
		}
		u, _ = observeResponsesTextUsage(raw, GuardConfig{ModelID: w.model, Adapter: AdapterOpenAIResponses,
			AdapterPolicyVersion: OpenAIRegisteredResponsesPolicy, MaximumOutputTokens: w.output, platformProbeMetering: true})
		valid = validOpenAITextProbeReply(raw, w.model)
	}
	if !u.Known || u.BillableUsage == nil || u.PromptTokens <= 0 {
		out.Status = "probe_usage_unverified"
		return out
	}
	out.Usage = u
	out.Status = "probe_reply_unverified"
	if valid && u.CompletionTokens > 0 {
		out.Passed = true
		out.Status = ""
	}
	return out
}

func fixedMiniResponseJSON(header http.Header) bool {
	values := header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	media, params, err := mime.ParseMediaType(values[0])
	return err == nil && media == "application/json" &&
		(params["charset"] == "" || strings.EqualFold(params["charset"], "utf-8"))
}

func fixedMiniResponseEnvelope(raw []byte) bool {
	var envelope struct {
		Object string          `json:"object"`
		Error  json.RawMessage `json:"error"`
	}
	return utf8.Valid(raw) && decodeOfficialUsage(raw, &envelope) && envelope.Object == "response" &&
		(len(envelope.Error) == 0 || bytes.Equal(envelope.Error, []byte("null")))
}

func validPlainChatVerificationReply(raw []byte) bool {
	var reply struct {
		Object      string          `json:"object"`
		ServiceTier string          `json:"service_tier"`
		Error       json.RawMessage `json:"error"`
		Choices     []struct {
			Index   *int   `json:"index"`
			Finish  string `json:"finish_reason"`
			Message struct {
				Role    string            `json:"role"`
				Content string            `json:"content"`
				Refusal json.RawMessage   `json:"refusal"`
				Tools   []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	null := func(b []byte) bool { return len(b) == 0 || bytes.Equal(b, []byte("null")) }
	if !decodeOfficialUsage(raw, &reply) || reply.Object != "chat.completion" ||
		(reply.ServiceTier != "" && reply.ServiceTier != "default") || !null(reply.Error) || len(reply.Choices) != 1 {
		return false
	}
	c := reply.Choices[0]
	return c.Index != nil && *c.Index == 0 && c.Finish == "stop" && c.Message.Role == "assistant" &&
		c.Message.Content == openAITextProbeReply && null(c.Message.Refusal) && len(c.Message.Tools) == 0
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
