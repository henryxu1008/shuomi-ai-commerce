package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// SSE repeats response metadata and carries per-delta framing. Bound the
// transport independently from output tokens, while retaining at most one
// frame and the terminal response (never the accumulated reasoning/deltas).
const countedResponsesStreamLimit = 4 << 20
const longCommerceStreamLimit = 64 << 20

func readCountedResponsesStream(ctx context.Context, src io.Reader, cfg GuardConfig) ([]byte, error) {
	total, envelope := int64(countedResponsesStreamLimit), int64(maximumResponsesEnvelopeBytes)
	maxEvents := 32768
	if cfg.longCommerceRoute() {
		total, envelope, maxEvents = longCommerceStreamLimit, 1<<20, 1<<20
	}
	if ctx.Err() != nil || cfg.MaximumResponseBytes <= 0 || cfg.MaximumResponseBytes > envelope {
		return nil, ErrOutcomeUnknown
	}
	state := countedResponsesStream{cfg: cfg, seq: -1, maxEvents: maxEvents, seen: map[string]bool{}}
	// The full terminal envelope itself is a single event payload.
	// Allow bounded SSE/event JSON framing in addition to that envelope.
	return readResponsesEventStream(ctx, src, total, int(cfg.MaximumResponseBytes)+4096, state.consume)
}

type countedStreamItem struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

type countedStreamItemState struct {
	countedStreamItem
	done bool
}

type countedStreamResponse struct {
	ID         string              `json:"id"`
	Model      string              `json:"model"`
	Object     string              `json:"object"`
	Status     string              `json:"status"`
	Tier       json.RawMessage     `json:"service_tier"`
	Error      json.RawMessage     `json:"error"`
	Incomplete json.RawMessage     `json:"incomplete_details"`
	Background bool                `json:"background"`
	Previous   string              `json:"previous_response_id"`
	Tools      []json.RawMessage   `json:"tools"`
	Output     []countedStreamItem `json:"output"`
}

type countedStreamEvent struct {
	Type     string             `json:"type"`
	Sequence *int               `json:"sequence_number"`
	Response json.RawMessage    `json:"response"`
	Output   *int               `json:"output_index"`
	ItemID   string             `json:"item_id"`
	Item     *countedStreamItem `json:"item"`
	Content  *int               `json:"content_index"`
	Summary  *int               `json:"summary_index"`
	Delta    *string            `json:"delta"`
	Text     *string            `json:"text"`
	Refusal  *string            `json:"refusal"`
	Part     json.RawMessage    `json:"part"`
}

type countedResponsesStream struct {
	cfg        GuardConfig
	seq        int
	maxEvents  int
	responseID string
	progress   bool
	items      []countedStreamItemState
	seen       map[string]bool
}

func (s *countedResponsesStream) response(raw []byte) (countedStreamResponse, bool) {
	var r countedStreamResponse
	ok := decodeOfficialUsage(raw, &r) && credential.ValidID(r.ID) && r.Model == s.cfg.ModelID && r.Object == "response" &&
		!r.Background && r.Previous == "" && len(r.Tools) == 0 && (len(r.Error) == 0 || bytes.Equal(r.Error, []byte("null"))) &&
		(s.responseID == "" || r.ID == s.responseID)
	return r, ok
}

// Intermediate content is not an answer, an action, or a billing authority.
// Correlate the response and its item lifecycle, then pass the original terminal
// JSON to the existing Responses SDK, raw usage observer and action validator.
func (s *countedResponsesStream) consume(name string, raw []byte) ([]byte, bool) {
	var e countedStreamEvent
	if !decodeOfficialUsage(raw, &e) || e.Sequence == nil || *e.Sequence < 0 || *e.Sequence > s.maxEvents ||
		(s.seq < 0 && *e.Sequence > 1) || (s.seq >= 0 && *e.Sequence != s.seq+1) || (name != "" && name != e.Type) {
		return nil, false
	}
	s.seq = *e.Sequence
	switch e.Type {
	case "response.created", "response.in_progress":
		if e.Type == "response.created" && s.responseID != "" || e.Type == "response.in_progress" && (s.responseID == "" || s.progress || len(s.items) != 0) {
			return nil, false
		}
		r, ok := s.response(e.Response)
		if !ok || r.Status != "in_progress" || len(r.Output) != 0 || !miniResponsesStartOK(r.Tier, r.Error, r.Incomplete) {
			return nil, false
		}
		s.responseID = r.ID
		s.progress = e.Type == "response.in_progress"
	case "response.output_item.added":
		if s.responseID == "" || e.Output == nil || *e.Output != len(s.items) || e.Item == nil || !credential.ValidID(e.Item.ID) ||
			e.Item.Type != "message" && e.Item.Type != "reasoning" || e.Item.Type == "message" && e.Item.Role != "assistant" {
			return nil, false
		}
		if s.seen[e.Item.ID] || e.Item.Type == "message" && e.Item.Status != "in_progress" || e.Item.Type == "reasoning" && e.Item.Role != "" {
			return nil, false
		}
		s.seen[e.Item.ID] = true
		s.items = append(s.items, countedStreamItemState{countedStreamItem: *e.Item})
	case "response.output_item.done":
		if e.Item == nil {
			return nil, false
		}
		item := s.item(e.Output, e.Item.ID)
		if item == nil || item.done || item.Type != e.Item.Type || item.Role != e.Item.Role || e.Item.Type == "message" && e.Item.Status != "completed" && e.Item.Status != "incomplete" {
			return nil, false
		}
		item.done = true
		item.Status = e.Item.Status
	case "response.content_part.added", "response.content_part.done", "response.output_text.delta", "response.output_text.done", "response.refusal.delta", "response.refusal.done":
		item := s.item(e.Output, e.ItemID)
		if item == nil || item.done || item.Type != "message" || e.Content == nil || *e.Content < 0 || !countedStreamPartShape(e) {
			return nil, false
		}
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done", "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done", "response.reasoning_text.delta", "response.reasoning_text.done":
		item := s.item(e.Output, e.ItemID)
		if item == nil || item.done || item.Type != "reasoning" || !countedStreamReasoningShape(e) {
			return nil, false
		}
	case "response.completed", "response.incomplete":
		r, ok := s.response(e.Response)
		if !ok || s.responseID == "" || r.Status != e.Type[len("response."):] || !bytes.Equal(r.Tier, []byte(`"default"`)) ||
			int64(len(e.Response)) > s.cfg.MaximumResponseBytes || len(r.Output) != len(s.items) {
			return nil, false
		}
		for index, item := range r.Output {
			observed := s.items[index]
			if item.ID != observed.ID || item.Type != observed.Type || item.Role != observed.Role || r.Status == "completed" && (!observed.done || item.Type == "message" && item.Status != observed.Status) {
				return nil, false
			}
		}
		return e.Response, true
	default:
		// No provider tools, background jobs, queued operations, errors,
		// unknown event families or attempts to resume another response.
		return nil, false
	}
	return nil, true
}

func (s *countedResponsesStream) item(index *int, id string) *countedStreamItemState {
	if index == nil || *index < 0 || *index >= len(s.items) || s.items[*index].ID != id {
		return nil
	}
	return &s.items[*index]
}

// Validate each known event's required type/index/content presence without
// retaining or reconstructing its private intermediate text.
func countedStreamPartShape(e countedStreamEvent) bool {
	switch e.Type {
	case "response.content_part.added", "response.content_part.done":
		var part struct {
			Type string `json:"type"`
		}
		return decodeOfficialUsage(e.Part, &part) && (part.Type == "output_text" || part.Type == "refusal")
	case "response.output_text.delta", "response.refusal.delta", "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		return e.Delta != nil
	case "response.output_text.done", "response.reasoning_summary_text.done", "response.reasoning_text.done":
		return e.Text != nil
	case "response.refusal.done":
		return e.Refusal != nil
	case "response.reasoning_summary_part.added", "response.reasoning_summary_part.done":
		var part struct {
			Type string `json:"type"`
		}
		return decodeOfficialUsage(e.Part, &part) && part.Type == "summary_text"
	}
	return false
}

func countedStreamReasoningShape(e countedStreamEvent) bool {
	index := e.Summary
	if e.Type == "response.reasoning_text.delta" || e.Type == "response.reasoning_text.done" {
		index = e.Content
	}
	return index != nil && *index >= 0 && countedStreamPartShape(e)
}
