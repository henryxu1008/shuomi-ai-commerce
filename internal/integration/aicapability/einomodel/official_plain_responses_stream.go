package einomodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// The registered plain text route has one assistant message, one output_text part
// and no tools. Events can preview answer only; they are never authoritative
// input to the ledger or chat history. Only the correlated completed Response
// itself is returned to the existing validator. There is no retry or fallback.
func readOfficialPlainResponsesStream(ctx context.Context, src io.Reader, cfg GuardConfig, preview plainPreview) ([]byte, error) {
	if ctx.Err() != nil || cfg.MaximumResponseBytes <= 0 {
		return nil, ErrOutcomeUnknown
	}
	state := miniResponsesStream{cfg: cfg, seq: -1}
	return readResponsesEventStream(ctx, src, plainProviderStreamLimit, plainProviderMaxEventBytes, func(name string, data []byte) ([]byte, bool) {
		ok := state.consume(ctx, name, data, preview)
		return state.terminal, ok
	})
}

// Shared Responses SSE framing. Only a consumer that validates a correlated
// terminal response may return it. A truncated stream has no terminal receipt.
func readResponsesEventStream(ctx context.Context, src io.Reader, totalLimit int64, frameLimit int, consume func(string, []byte) ([]byte, bool)) ([]byte, error) {
	// SSE repeats content in the lifecycle frames. Bound both total wire bytes
	// and the response returned to the caller, just as for the old stream reader.
	input := &io.LimitedReader{R: src, N: totalLimit + 1}
	lines := bufio.NewScanner(input)
	lines.Buffer(make([]byte, 4096), frameLimit)
	var terminal []byte
	var name string
	var data []byte
	var done bool
	// The underlying HTTP request carries the guarded context/client timeout,
	// which interrupts a blocked network read; no detached reader is started.
	for lines.Scan() {
		line := lines.Bytes()
		if ctx.Err() != nil || input.N <= 0 || !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
			return nil, ErrOutcomeUnknown
		}
		if len(line) > 0 {
			key, val, colon := bytes.Cut(line, []byte(":"))
			if !colon {
				return nil, ErrOutcomeUnknown
			}
			val = bytes.TrimPrefix(val, []byte(" "))
			switch string(key) {
			case "":
				continue // SSE keep-alive comment, no data.
			case "event":
				if name != "" || len(val) == 0 || len(val) > 128 {
					return nil, ErrOutcomeUnknown
				}
				name = string(val)
			case "data":
				if len(data)+len(val)+1 > frameLimit {
					return nil, ErrOutcomeUnknown
				}
				if data != nil {
					data = append(data, '\n')
				}
				data = append(data, val...)
			default:
				return nil, ErrOutcomeUnknown
			}
			continue
		}
		if data == nil && name == "" {
			continue
		}
		if terminal != nil {
			if done || name != "" || !bytes.Equal(data, []byte("[DONE]")) {
				return nil, ErrOutcomeUnknown
			}
			done = true
		} else {
			var ok bool
			terminal, ok = consume(name, data)
			if !ok {
				return nil, ErrOutcomeUnknown
			}
		}
		name = ""
		data = nil
	}
	if ctx.Err() != nil || lines.Err() != nil || input.N <= 0 || name != "" || data != nil || terminal == nil {
		return nil, ErrOutcomeUnknown
	}
	return terminal, nil
}

func miniResponsesStartOK(tier, apiError, incompleteDetails json.RawMessage) bool {
	// The default tier may be omitted before completion, but an explicit
	// different tier or failure marker cannot authorize an answer preview.
	return (len(tier) == 0 || bytes.Equal(tier, []byte(`"default"`))) &&
		(len(apiError) == 0 || bytes.Equal(apiError, []byte("null"))) &&
		(len(incompleteDetails) == 0 || bytes.Equal(incompleteDetails, []byte("null")))
}

type miniResponsesStream struct {
	cfg                                                                   GuardConfig
	seq                                                                   int
	created, progress, itemAdded, partAdded, textDone, partDone, itemDone bool
	responseID, itemID, shown                                             string
	text                                                                  strings.Builder
	terminal                                                              []byte
}

type miniStreamPart struct {
	Type        string            `json:"type"`
	Text        *string           `json:"text"`
	Refusal     string            `json:"refusal"`
	Annotations []json.RawMessage `json:"annotations"`
}

func (p miniStreamPart) matches(text string) bool {
	return p.Type == "output_text" && p.Text != nil && *p.Text == text && p.Refusal == "" && len(p.Annotations) == 0
}

type miniStreamItem struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Role    string           `json:"role"`
	Status  string           `json:"status"`
	Phase   string           `json:"phase"`
	Content []miniStreamPart `json:"content"`
}

func (i miniStreamItem) isMessage(status string) bool {
	return credential.ValidID(i.ID) && i.Type == "message" && i.Role == "assistant" && i.Status == status && (i.Phase == "" || i.Phase == "final_answer")
}

type miniStreamEvent struct {
	Type     string          `json:"type"`
	Sequence *int            `json:"sequence_number"`
	Response json.RawMessage `json:"response"`
	Item     *miniStreamItem `json:"item"`
	Part     *miniStreamPart `json:"part"`
	Output   *int            `json:"output_index"`
	Content  *int            `json:"content_index"`
	ItemID   string          `json:"item_id"`
	Delta    *string         `json:"delta"`
	Text     *string         `json:"text"`
}

func (s *miniResponsesStream) consume(ctx context.Context, name string, data []byte, preview plainPreview) bool {
	var e miniStreamEvent
	if !decodeOfficialUsage(data, &e) || e.Sequence == nil || *e.Sequence < 0 || *e.Sequence > 2048 || (s.seq < 0 && *e.Sequence > 1) || (s.seq >= 0 && *e.Sequence != s.seq+1) || (name != "" && name != e.Type) {
		return false
	}
	s.seq = *e.Sequence
	atItem := e.Output != nil && *e.Output == 0
	atPart := atItem && e.Content != nil && *e.Content == 0 && e.ItemID == s.itemID
	switch e.Type {
	case "response.created", "response.in_progress":
		if e.Type == "response.created" && s.created || e.Type == "response.in_progress" && (!s.created || s.progress || s.itemAdded) {
			return false
		}
		var r struct {
			officialPlainResult
			Tier json.RawMessage `json:"service_tier"`
		}
		if !decodeOfficialUsage(e.Response, &r) || !credential.ValidID(r.ID) || r.Model != s.cfg.ModelID || r.Object != "response" || r.Status != "in_progress" || !miniResponsesStartOK(r.Tier, r.Error, r.Incomplete) || r.Background || r.Previous != "" || len(r.Tools) != 0 || len(r.Output) != 0 || s.created && r.ID != s.responseID {
			return false
		}
		s.created = true
		s.progress = e.Type == "response.in_progress"
		s.responseID = r.ID
	case "response.output_item.added":
		if !s.created || s.itemAdded || !atItem || e.Item == nil || !e.Item.isMessage("in_progress") || len(e.Item.Content) != 0 {
			return false
		}
		s.itemAdded = true
		s.itemID = e.Item.ID
	case "response.content_part.added":
		if !s.itemAdded || s.partAdded || !atPart || e.Part == nil || !e.Part.matches("") {
			return false
		}
		s.partAdded = true
	case "response.output_text.delta":
		if !s.partAdded || s.textDone || !atPart || e.Delta == nil || s.text.Len()+len(*e.Delta) > plainBrowserPreviewBytes {
			return false
		}
		s.text.WriteString(*e.Delta)
		if preview != nil {
			next := s.text.String()
			if strings.ContainsRune(next, 0) {
				return false
			}
			if len(next) > len(s.shown) && strings.HasPrefix(next, s.shown) {
				preview(ctx, next[len(s.shown):])
				s.shown = next
			}
		}
	case "response.output_text.done":
		if !s.partAdded || s.textDone || !atPart || e.Text == nil || s.text.Len() == 0 || *e.Text != s.text.String() {
			return false
		}
		s.textDone = true
	case "response.content_part.done":
		if !s.textDone || s.partDone || !atPart || e.Part == nil || !e.Part.matches(s.text.String()) {
			return false
		}
		s.partDone = true
	case "response.output_item.done":
		if !s.partDone || s.itemDone || !atItem || e.Item == nil || e.Item.ID != s.itemID || !e.Item.isMessage("completed") || len(e.Item.Content) != 1 || !e.Item.Content[0].matches(s.text.String()) {
			return false
		}
		s.itemDone = true
	case "response.completed":
		if !s.itemDone || int64(len(e.Response)) > s.cfg.MaximumResponseBytes {
			return false
		}
		out, usage, id := observeOfficialPlainResponses(e.Response, s.cfg)
		if id != s.responseID || !usage.Known || usage.PromptTokens <= 0 || usage.CompletionTokens <= 0 || out != s.text.String() {
			return false
		}
		var r struct {
			Output []miniStreamItem `json:"output"`
		}
		if !decodeOfficialUsage(e.Response, &r) || len(r.Output) != 1 || r.Output[0].ID != s.itemID || !r.Output[0].isMessage("completed") || len(r.Output[0].Content) != 1 || !r.Output[0].Content[0].matches(out) {
			return false
		}
		s.terminal = e.Response
	default:
		// Includes errors, incomplete, refusals, reasoning and tool events.
		return false
	}
	return true
}
