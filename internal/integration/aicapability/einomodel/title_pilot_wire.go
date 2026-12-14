package einomodel

import (
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

const (
	TitlePilotOpenAIAdapterPolicy  = "openai-title-pilot-v1"
	TitlePilotOpenAIEndpoint       = aicapability.OfficialOpenAITextEndpoint
	TitlePilotPromptTokens         = 16_384
	TitlePilotCompletionTokens     = 2_048
	OpenAIMiniTextAdapterPolicy    = aicapability.OpenAIMiniTextPolicy
	RegisteredCompatibleMiniPolicy = "registered-compatible-mini-v1"
)

func validTitlePilotWire(raw []byte, modelID string) bool {
	return validBoundedOpenAITextWire(raw, modelID, TitlePilotCompletionTokens, false)
}

type boundedOpenAITextControls struct {
	Model               string `json:"model"`
	MaxCompletionTokens int    `json:"max_completion_tokens"`
	ReasoningEffort     string `json:"reasoning_effort"`
	ServiceTier         string `json:"service_tier"`
	N                   int    `json:"n"`
	Store               *bool  `json:"store"`
	Stream              *bool  `json:"stream"`
}

func (body boundedOpenAITextControls) valid(modelID string, maximumOutputTokens int) bool {
	return body.Model == modelID && body.MaxCompletionTokens == maximumOutputTokens && maximumOutputTokens > 0 &&
		body.ReasoningEffort == "none" && body.ServiceTier == "default" && body.N == 1 &&
		body.Store != nil && !*body.Store && (body.Stream == nil || !*body.Stream)
}

func validBoundedOpenAITextWire(raw []byte, modelID string, maximumOutputTokens int, requireJSON bool) bool {
	var body struct {
		ResponseFormat json.RawMessage `json:"response_format"`
		boundedOpenAITextControls
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if !decodeClosedSingleImageJSON(raw, &body) || !body.valid(modelID, maximumOutputTokens) {
		return false
	}
	if requireJSON {
		var format struct {
			Type string `json:"type"`
		}
		if !decodeClosedSingleImageJSON(body.ResponseFormat, &format) || format.Type != "json_object" {
			return false
		}
	} else if body.ResponseFormat != nil {
		return false
	}
	return len(body.Messages) == 2 && body.Messages[0].Role == "system" && body.Messages[0].Content != "" &&
		body.Messages[1].Role == "user" && body.Messages[1].Content != ""
}
