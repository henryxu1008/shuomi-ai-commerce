package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"google.golang.org/genai"
)

const (
	AdapterGRSaiGenerateContent AdapterKind = "grsai-generate-content"
	GRSaiProductVisionPolicy                = "grsai-gemini-product-vision-trial-v1"
	GRSaiProductVisionModel                 = "gemini-3.8-flash"
	grsaiProductVisionEndpoint              = "https://grsaiapi.com"
)

type grsaiObservationVocabulary struct {
	SourceIDs []string            `json:"sourceIds"`
	Fields    map[string][]string `json:"fields"`
}

func grsaiVisionVocabulary(request *chatImageRequest) (grsaiObservationVocabulary, bool) {
	var value grsaiObservationVocabulary
	if request == nil || request.Operation != aicapability.OperationProductImagePlanning ||
		!aicapability.ValidGRSaiProductVisionImages(request.Images) ||
		request.System == "" || !decodeClosedImageJSON([]byte(request.Prompt), &value, 8<<10) ||
		len(value.SourceIDs) != len(request.Images) || len(value.Fields) < 1 || len(value.Fields) > 8 {
		return value, false
	}
	found := make(map[string]bool)
	for _, source := range value.SourceIDs {
		if !validGeminiModelID(source) || found[source] {
			return value, false
		}
		found[source] = true
	}
	for field, tokens := range value.Fields {
		if !validGeminiModelID(field) || len(tokens) < 1 || len(tokens) > 12 {
			return value, false
		}
		for _, token := range tokens {
			if !validGeminiModelID(token) || token == "unknown" {
				return value, false
			}
		}
	}
	return value, true
}

func (v grsaiObservationVocabulary) responseSchema() any {
	observed := make(map[string]any, len(v.Fields))
	keys := make([]string, 0, len(v.Fields))
	for field, allowed := range v.Fields {
		keys = append(keys, field)
		observed[field] = map[string]any{"type": "string", "enum": append([]string{"unknown"}, allowed...)}
	}
	slices.Sort(keys)
	item := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"sourceId", "observed"},
		"properties": map[string]any{
			"sourceId": map[string]any{"type": "string", "enum": v.SourceIDs},
			"observed": map[string]any{"type": "object", "additionalProperties": false, "required": keys, "properties": observed},
		}}
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"observations"},
		"properties": map[string]any{"observations": map[string]any{"type": "array", "minItems": len(v.SourceIDs),
			"maxItems": len(v.SourceIDs), "items": item}}}
}

type grsaiVisionContractShape struct {
	sources []string
	schema  any
}

func grsaiVisionContract(request *chatImageRequest, policy string) (grsaiVisionContractShape, bool) {
	empty := grsaiVisionContractShape{}
	if policy != aicapability.GRSaiPublicProductImageAdapterPolicy {
		v, ok := grsaiVisionVocabulary(request)
		if !ok {
			return empty, false
		}
		return grsaiVisionContractShape{sources: v.SourceIDs, schema: v.responseSchema()}, true
	}
	if request == nil || request.Operation != aicapability.OperationProductImagePlanning ||
		request.System == "" || !aicapability.ValidGRSaiProductVisionImages(request.Images) {
		return empty, false
	}
	var prompt struct {
		Basis struct {
			Originals []struct{ ID string } `json:"originals"`
			Goals     []struct {
				ID                  string
				VisibleRequirements map[string]struct{ Allowed []string } `json:"visibleRequirements"`
			} `json:"goals"`
		} `json:"basis"`
	}
	if err := json.Unmarshal([]byte(request.Prompt), &prompt); err != nil ||
		len(prompt.Basis.Originals) != len(request.Images) || len(prompt.Basis.Goals) == 0 {
		return empty, false
	}
	sources := make([]string, 0, len(prompt.Basis.Originals))
	for _, original := range prompt.Basis.Originals {
		if original.ID == "" || slices.Contains(sources, original.ID) {
			return empty, false
		}
		sources = append(sources, original.ID)
	}
	goals := make([]string, 0, len(prompt.Basis.Goals))
	observedValues := make(map[string][]string)
	for _, goal := range prompt.Basis.Goals {
		if goal.ID == "" || slices.Contains(goals, goal.ID) {
			return empty, false
		}
		goals = append(goals, goal.ID)
		for name, requirement := range goal.VisibleRequirements {
			values := append(observedValues[name], "unknown")
			values = append(values, requirement.Allowed...)
			slices.Sort(values)
			observedValues[name] = slices.Compact(values)
		}
	}
	observed := make(map[string]any, len(observedValues))
	for name, values := range observedValues {
		observed[name] = grsaiStringSchema(values...)
	}
	source := grsaiStringSchema(sources...)
	fields := map[string]any{"sourceId": source, "fit": grsaiStringSchema("reuse", "pad", "unsuitable")}
	if len(observed) != 0 {
		fields["observed"] = grsaiObjectSchema(observed)
	}
	coverage := grsaiObjectSchema(fields, "sourceId", "fit")
	slot := grsaiObjectSchema(map[string]any{
		"goalId": grsaiStringSchema(goals...), "action": grsaiStringSchema("reuse", "pad", "check", "generate"),
		"group": grsaiStringSchema("carousel", "detail"), "purpose": grsaiStringSchema(),
		"sourceId": source, "references": map[string]any{"type": "array", "items": source},
		"coverage":    map[string]any{"type": "array", "items": coverage},
		"composition": grsaiStringSchema(), "reason": grsaiStringSchema(),
	}, "goalId", "action")
	return grsaiVisionContractShape{sources: sources, schema: grsaiObjectSchema(map[string]any{
		"version": grsaiStringSchema(aicapability.ProductImageEvidenceSchemaVersion),
		"slots":   map[string]any{"type": "array", "items": slot, "minItems": len(goals), "maxItems": len(goals)},
	}, "version", "slots")}, true
}

func grsaiStringSchema(values ...string) map[string]any {
	schema := map[string]any{"type": "string"}
	if len(values) != 0 {
		schema["enum"] = values
	}
	return schema
}

func grsaiObjectSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	if len(required) != 0 {
		schema["required"] = required
	}
	return schema
}

func validGRSaiProductVisionWire(raw []byte, cfg GuardConfig) bool {
	contract, ok := grsaiVisionContract(cfg.chatImages, cfg.AdapterPolicyVersion)
	if !ok {
		return false
	}
	var body struct {
		Contents []geminiInputContent `json:"contents"`
		Config   struct {
			Max    int             `json:"maxOutputTokens"`
			MIME   string          `json:"responseMimeType"`
			Schema json.RawMessage `json:"responseJsonSchema"`
		} `json:"generationConfig"`
	}
	if !decodeClosedImageJSON(raw, &body, aicapability.MaximumChatImageWire) ||
		body.Config.Max != cfg.MaximumOutputTokens || body.Config.MIME != "application/json" ||
		len(body.Contents) != 1 || body.Contents[0].Role != "user" {
		return false
	}
	var actual any
	if !decodeClosedImageJSON(body.Config.Schema, &actual, 16<<10) {
		return false
	}
	provided, err := json.Marshal(actual)
	expected, _ := json.Marshal(contract.schema)
	if err != nil || !bytes.Equal(provided, expected) {
		return false
	}
	parts := body.Contents[0].Parts
	if len(parts) != 1+2*len(contract.sources) || parts[0].Text != cfg.chatImages.System+"\n"+cfg.chatImages.Prompt || parts[0].InlineData != nil {
		return false
	}
	for i, source := range cfg.chatImages.Images {
		label, image := parts[1+2*i], parts[2+2*i]
		prefix := "data:" + source.MediaType + ";base64,"
		if label.Text != contract.sources[i] || label.InlineData != nil || image.Text != "" ||
			image.InlineData == nil || image.InlineData.MIME != source.MediaType || !strings.HasPrefix(image.InlineData.Data, prefix) ||
			!validBoundBase64(strings.TrimPrefix(image.InlineData.Data, prefix), source) {
			return false
		}
	}
	return true
}

type grsaiProductVisionComponent struct {
	config ComponentConfig
	guard  *GuardedClient
}

type grsaiVisionBearer struct {
	guard *GuardedClient
	key   string
}

// Replace the default SDK header before the actual request is checked.
func (t grsaiVisionBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	request := req.Clone(req.Context())
	request.Header.Del("x-goog-api-key")
	request.Header.Set("Authorization", "Bearer "+t.key)
	return t.guard.RoundTrip(request)
}

func (g *grsaiProductVisionComponent) Generate(ctx context.Context, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	bound := g.guard.cfg.chatImages
	contract, ok := grsaiVisionContract(bound, g.guard.cfg.AdapterPolicyVersion)
	if !ok || len(options) != 0 || len(messages) != 2 || messages[0] == nil || messages[1] == nil ||
		messages[0].Role != schema.System || messages[0].Content != bound.System || messages[1].Role != schema.User {
		return nil, ErrInvalid
	}
	input := messages[1].UserInputMultiContent
	if len(input) != 1+len(contract.sources) || input[0].Type != schema.ChatMessagePartTypeText || input[0].Text != bound.Prompt {
		return nil, ErrInvalid
	}
	wireParts := []any{map[string]any{"text": bound.System + "\n" + bound.Prompt}}
	for i, source := range bound.Images {
		image := input[1+i]
		if image.Type != schema.ChatMessagePartTypeImageURL || image.Image == nil ||
			image.Image.Base64Data == nil || image.Image.MIMEType != source.MediaType {
			return nil, ErrInvalid
		}
		wireParts = append(wireParts, map[string]any{"text": contract.sources[i]},
			map[string]any{"inlineData": map[string]any{"mimeType": source.MediaType,
				"data": "data:" + source.MediaType + ";base64," + *image.Image.Base64Data}})
	}
	attempts := int32(1)
	httpClient := *g.guard.Client
	httpClient.Transport = grsaiVisionBearer{guard: g.guard, key: g.config.APIKey}
	// Avoid SDK credential discovery. The placeholder is replaced before egress.
	client, err := genai.NewClient(ctx, &genai.ClientConfig{Backend: genai.BackendGeminiAPI, APIKey: "local-adapter-placeholder",
		HTTPClient: &httpClient, HTTPOptions: genai.HTTPOptions{BaseURL: g.config.Endpoint, APIVersion: "v1beta",
			RetryOptions: &genai.HTTPRetryOptions{Attempts: &attempts}}})
	if err != nil {
		return nil, ErrInvalid
	}
	response, err := client.Models.GenerateContent(ctx, g.config.ModelID, genai.Text(bound.System), &genai.GenerateContentConfig{
		MaxOutputTokens: int32(g.config.MaximumOutputTokens), ResponseMIMEType: "application/json", ResponseJsonSchema: contract.schema,
		HTTPOptions: &genai.HTTPOptions{ExtrasRequestProvider: func(body map[string]any) map[string]any {
			body["contents"] = []any{map[string]any{"role": "user", "parts": wireParts}}
			return body
		}},
	})
	if err != nil {
		return nil, ErrOutcomeUnknown
	}
	if response == nil || len(response.Candidates) != 1 || response.Candidates[0] == nil {
		return nil, ErrInvalid
	}
	usage := g.guard.Usage()
	return &schema.Message{Role: schema.Assistant, Content: response.Text(), ResponseMeta: &schema.ResponseMeta{
		FinishReason: string(response.Candidates[0].FinishReason), Usage: &schema.TokenUsage{
			PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens}}}, nil
}

func (*grsaiProductVisionComponent) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, ErrInvalid
}
