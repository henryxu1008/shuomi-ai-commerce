package einomodel

import (
	"encoding/json"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// projectCommerceActionCount is local only. The SDK's frozen create bytes
// already passed the same closed schema/role/format guard used at handoff.
// Project every input-bearing field, rejecting any unrecognized modifier.
func projectCommerceActionCount(raw []byte, cfg GuardConfig) (OpenAISolCountWire, error) {
	if cfg.operation != ai.OperationCommerceGoalDecision || cfg.Adapter != AdapterOpenAIResponses ||
		cfg.ModelID != cfg.ResponseModelID || !validResponsesTextWire(raw, cfg) {
		return OpenAISolCountWire{}, ErrInvalid
	}
	var create struct {
		Model        string          `json:"model"`
		Instructions string          `json:"instructions"`
		Input        string          `json:"input"`
		Text         json.RawMessage `json:"text"`
		Store        *bool           `json:"store"`
		Background   *bool           `json:"background"`
		MaxOutput    int             `json:"max_output_tokens"`
		ServiceTier  string          `json:"service_tier"`
		Stream       json.RawMessage `json:"stream"`
		Cache        json.RawMessage `json:"prompt_cache_options"`
	}
	if !decodeClosedSingleImageJSON(raw, &create) || !matchesCommerceCache(create.Cache, cfg) || create.Model != cfg.ModelID ||
		create.Store == nil || *create.Store || create.Background == nil || *create.Background ||
		create.MaxOutput != cfg.MaximumOutputTokens || create.ServiceTier != "default" || !matchesCountedStreamFlag(create.Stream, cfg.countedCommerceStream) {
		return OpenAISolCountWire{}, ErrInvalid
	}
	body, err := json.Marshal(struct {
		Model        string          `json:"model"`
		Instructions string          `json:"instructions"`
		Input        string          `json:"input"`
		Text         json.RawMessage `json:"text"`
	}{create.Model, create.Instructions, create.Input, create.Text})
	if err != nil || int64(len(body)) > cfg.MaximumRequestBytes {
		return OpenAISolCountWire{}, ErrInvalid
	}
	return OpenAISolCountWire{Endpoint: OpenAISolCountEndpoint, Body: body, CountSHA: wireSHA(body), CreateSHA: wireSHA(raw)}, nil
}
