package einomodel

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
)

func bailianPlanningFormat(request *chatImageRequest) ([]string, json.RawMessage, bool) {
	if request == nil || request.Operation != aicapability.OperationProductImagePlanning ||
		request.System == "" || !aicapability.ValidMultiImageInput(request.Operation, request.Images) {
		return nil, nil, false
	}
	return aicapability.BailianProductVisionOutputFormat(request.Prompt, len(request.Images))
}

func validBailianPlanningWire(raw []byte, cfg GuardConfig) bool {
	sources, format, ok := bailianPlanningFormat(cfg.chatImages)
	if !ok {
		return false
	}
	var wire struct {
		Model    string          `json:"model"`
		Max      int             `json:"max_tokens"`
		Thinking *bool           `json:"enable_thinking"`
		Stream   bool            `json:"stream"`
		Format   json.RawMessage `json:"response_format"`
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				ImageURL *struct {
					URL string `json:"url"`
				} `json:"image_url"`
			} `json:"content"`
		} `json:"messages"`
	}
	if !decodeClosedImageJSON(raw, &wire, aicapability.MaximumChatImageWire) ||
		wire.Model != cfg.ModelID || wire.Max != cfg.MaximumOutputTokens || wire.Thinking == nil || *wire.Thinking ||
		wire.Stream || len(wire.Messages) != 1 || wire.Messages[0].Role != "user" || !bytes.Equal(wire.Format, format) {
		return false
	}
	parts := wire.Messages[0].Content
	if len(parts) != 1+2*len(sources) || parts[0].Type != "text" ||
		parts[0].Text != cfg.chatImages.System+"\n"+cfg.chatImages.Prompt || parts[0].ImageURL != nil {
		return false
	}
	for i, image := range cfg.chatImages.Images {
		label, part := parts[1+2*i], parts[2+2*i]
		if label.Type != "text" || label.Text != sources[i] || label.ImageURL != nil ||
			part.Type != "image_url" || part.Text != "" || part.ImageURL == nil {
			return false
		}
		data, ok := strings.CutPrefix(part.ImageURL.URL, "data:"+image.MediaType+";base64,")
		if !ok || !validBoundBase64(data, image) {
			return false
		}
	}
	return true
}

func bailianPlanningImageParts(parts []schema.MessageInputPart, sources []string, system string) []schema.MessageInputPart {
	parts[0].Text = system + "\n" + parts[0].Text
	ordered := make([]schema.MessageInputPart, 1, 1+2*len(sources))
	ordered[0] = parts[0]
	for i, source := range sources {
		part := parts[i+1]
		part.Image.Detail = ""
		ordered = append(ordered, schema.MessageInputPart{Type: schema.ChatMessagePartTypeText, Text: source}, part)
	}
	return ordered
}

func observeBailianPlanningUsage(raw []byte) (ObservedUsage, string) {
	var response struct {
		ID      string            `json:"id"`
		Model   string            `json:"model"`
		Choices []json.RawMessage `json:"choices"`
		Usage   json.RawMessage   `json:"usage"`
	}
	var usage struct {
		Input        *int64 `json:"prompt_tokens"`
		Output       *int64 `json:"completion_tokens"`
		Total        *int64 `json:"total_tokens"`
		InputDetails struct {
			Cached *int64 `json:"cached_tokens"`
			Image  *int64 `json:"image_tokens"`
			Text   *int64 `json:"text_tokens"`
		} `json:"prompt_tokens_details"`
		OutputDetails struct {
			Text      *int64 `json:"text_tokens"`
			Reasoning *int64 `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	}
	if !decodeOfficialUsage(raw, &response) || response.Model != aicapability.BailianProductVisionModel ||
		len(response.Choices) != 1 || !decodeClosedSingleImageJSON(response.Usage, &usage) {
		return ObservedUsage{}, ""
	}
	id := googleinteractions.SafeRequestID(response.ID)
	if id == "" || !observedCounter(usage.Input, 1<<30) || !observedCounter(usage.Output, 1<<30) ||
		!observedCounter(usage.Total, 2<<30) || *usage.Input+*usage.Output != *usage.Total ||
		!observedCounter(usage.InputDetails.Cached, *usage.Input) || !observedCounter(usage.InputDetails.Image, *usage.Input) ||
		!observedCounter(usage.InputDetails.Text, *usage.Input) || *usage.InputDetails.Image+*usage.InputDetails.Text != *usage.Input ||
		!observedCounter(usage.OutputDetails.Text, *usage.Output) || *usage.OutputDetails.Text != *usage.Output ||
		usage.OutputDetails.Reasoning != nil && *usage.OutputDetails.Reasoning != 0 {
		return ObservedUsage{}, ""
	}
	billable := aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true,
		InputText: *usage.Input, CachedInputText: *usage.InputDetails.Cached, OutputText: *usage.Output}
	return ObservedUsage{Known: true, PromptTokens: int(*usage.Input), CompletionTokens: int(*usage.Output),
		TotalTokens: int(*usage.Total), BillableUsage: &billable}, id
}
