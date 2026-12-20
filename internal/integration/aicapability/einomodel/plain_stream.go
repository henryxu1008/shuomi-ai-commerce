package einomodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	sigjson "sigs.k8s.io/json"
)

type plainPreviewKey struct{}
type plainPreview func(context.Context, string)

// WithPlainReplyPreview carries a bounded observer for the single approved
// plain-text call. The normal frozen SDK request and all dispatch/usage gates
// still run. This hook is not consulted by any other purpose or adapter.
func WithPlainReplyPreview(ctx context.Context, reveal func(context.Context, string)) context.Context {
	return context.WithValue(ctx, plainPreviewKey{}, plainPreview(reveal))
}

func plainReplyPreview(ctx context.Context) plainPreview {
	observer, _ := ctx.Value(plainPreviewKey{}).(plainPreview)
	return observer
}

// The original request is validated before adding the two closed transport
// options. Model, history, schema, sampling, and token bounds stay identical.
func plainStreamWire(original []byte, limit int64) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(original, &fields); err != nil || len(fields) == 0 || fields["stream_options"] != nil {
		return nil, ErrNotDispatched
	}
	fields["stream"] = json.RawMessage("true")
	fields["stream_options"] = json.RawMessage(`{"include_usage":true}`)
	wire, err := json.Marshal(fields)
	if err != nil || int64(len(wire)) > limit {
		return nil, ErrNotDispatched
	}
	return wire, nil
}

type plainChunk struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Choices []struct {
		Index *int `json:"index"`
		Delta struct {
			Role    string  `json:"role"`
			Content *string `json:"content"`
			Refusal *string `json:"refusal"`
		} `json:"delta"`
		Finish   *string         `json:"finish_reason"`
		Logprobs json.RawMessage `json:"logprobs"`
	} `json:"choices"`
	Usage             json.RawMessage `json:"usage"`
	ServiceTier       string          `json:"service_tier"`
	SystemFingerprint string          `json:"system_fingerprint"`
	Obfuscation       string          `json:"obfuscation"`
}

const plainProviderStreamLimit = 512 * 1024
const plainProviderMaxEventBytes = 24 * 1024
const plainBrowserPreviewBytes = 8192
const plainProviderStreamInvalidFinish = "length"

func readPlainProviderStream(ctx context.Context, src io.Reader, model string, resultLimit int64, preview plainPreview) ([]byte, error) {
	input := &io.LimitedReader{R: src, N: plainProviderStreamLimit + 1}
	lines := bufio.NewScanner(input)
	lines.Buffer(make([]byte, 4096), plainProviderMaxEventBytes)
	var raw, refusal strings.Builder
	var id, finish, shown string
	var created int64
	var usage json.RawMessage
	var frame []byte
	var frames int
	role := false
	outputInvalid := false
	for lines.Scan() {
		if ctx.Err() != nil || input.N <= 0 {
			return nil, ErrOutcomeUnknown
		}
		line := lines.Bytes()
		if !utf8.Valid(line) || bytes.IndexByte(line, 0) != -1 {
			return nil, ErrOutcomeUnknown
		}
		if len(line) != 0 {
			if bytes.HasPrefix(line, []byte(":")) && frame == nil {
				continue
			}
			if !bytes.HasPrefix(line, []byte("data:")) || frame != nil {
				return nil, ErrOutcomeUnknown
			}
			frame = bytes.Clone(bytes.TrimSpace(line[5:]))
			continue
		}
		if frame == nil {
			continue
		}
		frames++
		if frames > 2048 {
			return nil, ErrOutcomeUnknown
		}
		if bytes.Equal(frame, []byte("[DONE]")) {
			if len(usage) == 0 || finish == "" || id == "" {
				return nil, ErrOutcomeUnknown
			}
			// Preserve the provider's observed counters. The ordinary parser,
			// validator and ledger then classify success vs observed failure.
			// Bad content never becomes successful just because it had usage.
			if outputInvalid || !role || refusal.Len() != 0 {
				finish = plainProviderStreamInvalidFinish
			}
			result := map[string]any{"id": id, "object": "chat.completion", "created": created, "model": model, "usage": usage,
				"choices": []any{map[string]any{"index": 0, "message": map[string]string{"role": "assistant", "content": raw.String()}, "finish_reason": finish}}}
			wire, err := json.Marshal(result)
			if err != nil || int64(len(wire)) > resultLimit {
				return nil, ErrOutcomeUnknown
			}
			return wire, nil
		}
		var chunk plainChunk
		violations, err := sigjson.UnmarshalStrict(frame, &chunk)
		frame = nil
		if err != nil || len(violations) != 0 || chunk.Object != "chat.completion.chunk" || chunk.Model != model ||
			!plainCompletionID(chunk.ID) || chunk.Created < 1 || chunk.Choices == nil ||
			id != "" && (id != chunk.ID || created != chunk.Created) || len(usage) != 0 {
			return nil, ErrOutcomeUnknown
		}
		id, created = chunk.ID, chunk.Created
		usageInFrame := len(chunk.Usage) > 0 && !bytes.Equal(chunk.Usage, []byte("null"))
		if len(chunk.Choices) == 0 {
			if !usageInFrame || finish == "" {
				return nil, ErrOutcomeUnknown
			}
			usage = chunk.Usage
			continue
		}
		if finish != "" || len(chunk.Choices) != 1 || usageInFrame {
			return nil, ErrOutcomeUnknown
		}
		c := chunk.Choices[0]
		if c.Index == nil || *c.Index != 0 || len(c.Logprobs) != 0 && !bytes.Equal(c.Logprobs, []byte("null")) {
			return nil, ErrOutcomeUnknown
		}
		if c.Delta.Role != "" {
			if c.Delta.Role != "assistant" || role {
				return nil, ErrOutcomeUnknown
			}
			role = true
		}
		if c.Delta.Refusal != nil && *c.Delta.Refusal != "" {
			refusal.WriteString("yes")
		}
		if c.Delta.Content != nil && *c.Delta.Content != "" {
			before := raw.Len()
			if int64(before+len(*c.Delta.Content)) > resultLimit || !role {
				outputInvalid = true
			} else if !outputInvalid {
				raw.WriteString(*c.Delta.Content)
			}
			// The preview is a bounded prefix. Keep the rest of the structured
			// reply for normal terminal validation, including its usage.
			if preview != nil && !outputInvalid && refusal.Len() == 0 && before < plainBrowserPreviewBytes {
				prefix := raw.String()[:min(raw.Len(), plainBrowserPreviewBytes)]
				next := plainStreamAnswerPrefix([]byte(prefix))
				if len(next) > len(shown) && strings.HasPrefix(next, shown) {
					preview(ctx, next[len(shown):])
					shown = next
				}
			}
		}
		if c.Finish != nil {
			switch *c.Finish {
			case "stop", "length", "content_filter":
				finish = *c.Finish
			default:
				return nil, ErrOutcomeUnknown
			}
		}
	}
	return nil, ErrOutcomeUnknown
}

func plainCompletionID(id string) bool {
	if len(id) < 10 || len(id) > 128 || !strings.HasPrefix(id, "chatcmpl-") {
		return false
	}
	for _, c := range id {
		if c != '-' && c != '_' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}

func plainStreamAnswerPrefix(raw []byte) string {
	// The current approved ordered JSON schema places answer first. A field
	// arriving later still participates in the final normal validator but is
	// simply not shown progressively. Never emit keys, hints or a JSON suffix.
	trim := func(v []byte) []byte { return bytes.TrimLeft(v, " \t\r\n") }
	raw = trim(raw)
	if !bytes.HasPrefix(raw, []byte("{")) {
		return ""
	}
	raw = trim(raw[1:])
	if !bytes.HasPrefix(raw, []byte(`"answer"`)) {
		return ""
	}
	raw = trim(raw[len(`"answer"`):])
	if !bytes.HasPrefix(raw, []byte(":")) {
		return ""
	}
	raw = trim(raw[1:])
	if !bytes.HasPrefix(raw, []byte(`"`)) {
		return ""
	}
	raw = raw[1:]
	var out strings.Builder
	for len(raw) > 0 {
		if raw[0] == '"' {
			break
		}
		if raw[0] != '\\' {
			r, n := utf8.DecodeRune(raw)
			if r == utf8.RuneError && n == 1 || r < 32 || (r >= 0x7f && r <= 0x9f) {
				break
			}
			out.WriteRune(r)
			raw = raw[n:]
			continue
		}
		if len(raw) < 2 {
			break
		}
		n := 2
		if raw[1] == 'u' {
			if len(raw) < 6 {
				break
			}
			v, err := strconv.ParseUint(string(raw[2:6]), 16, 16)
			if err != nil {
				break
			}
			n = 6
			if v >= 0xD800 && v <= 0xDBFF {
				if len(raw) < 12 || !bytes.HasPrefix(raw[6:], []byte(`\u`)) {
					break
				}
				v, err = strconv.ParseUint(string(raw[8:12]), 16, 16)
				if err != nil || v < 0xDC00 || v > 0xDFFF {
					break
				}
				n = 12
			} else if v >= 0xDC00 && v <= 0xDFFF {
				break
			}
		}
		quoted := append(append([]byte{'"'}, raw[:n]...), '"')
		var token string
		if json.Unmarshal(quoted, &token) != nil {
			break
		}
		r, _ := utf8.DecodeRuneInString(token)
		if r < 32 && r != '\n' && r != '\t' || (r >= 0x7f && r <= 0x9f) {
			break
		}
		out.WriteString(token)
		raw = raw[n:]
	}
	return out.String()
}

func plainStreamResponse(response *http.Response, wire []byte) {
	response.Header.Set("Content-Type", "application/json")
	response.Header.Del("Content-Encoding")
	response.Header.Del("Transfer-Encoding")
	response.Header.Set("Content-Length", strconv.Itoa(len(wire)))
	response.TransferEncoding = nil
	response.ContentLength = int64(len(wire))
	response.Body = io.NopCloser(bytes.NewReader(wire))
}
