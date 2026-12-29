package einomodel

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
)

// All vision protocols pass through the same guarded Eino handoff.
// No retries, remote images, tools, streams or history.
type sharedVisionComponent struct {
	cfg   ComponentConfig
	guard *GuardedClient
}

func (c GuardConfig) visionRequest() *chatImageRequest {
	if c.AdapterPolicyVersion == ai.SharedProductVisionPolicy {
		r := c.SingleImage
		if c.chatImages != nil || c.UsageOnly || r == nil || c.operation != ai.OperationProductImageAnalysis && c.operation != ai.OperationOwnProductIntake {
			return nil
		}
		return &chatImageRequest{Operation: c.operation, Images: []ai.SingleImageInput{r.Image}, System: r.System, Prompt: r.Prompt}
	}
	if c.SingleImage != nil || c.operation != ai.OperationAIWorkbenchChatImages {
		return nil
	}
	return c.chatImages
}

func (c GuardConfig) presetVision() bool {
	return ai.SharedVisionPolicy(c.AdapterPolicyVersion) && c.ProviderID != "openai" && c.ProviderID != "bailian"
}

func validSharedVisionConfig(c GuardConfig) bool {
	r := c.visionRequest()
	if r == nil || r.Operation != c.operation || r.proposalSchema != "" || r.System == "" || r.Prompt == "" ||
		len(r.Images) != 1 || !r.Images[0].Valid() || c.visionText != nil || c.responsesInput != nil || c.decisionFormat != "" ||
		c.plainMessages != nil || c.directSettlement || c.estimatedSettlement || c.ProductPlanning || c.ProjectSellingPoints != "" || c.platformProbeMetering ||
		c.MaximumOutputTokens < 16 || c.MaximumOutputTokens > 4096 || c.visionDigest == "" {
		return false
	}
	if c.presetVision() {
		desc, ok := providerpreset.PlatformTextService(c.ProviderID)
		return ok && desc.SupportsVision() && validPresetAdapter(c.Adapter, c.ProviderID, c.ModelID) && c.Endpoint == desc.BaseURL() && c.ResponseModelID == "" && c.BillingUsageVersion == ai.ReferenceTextTotalsV1
	}
	if c.ProviderID == "openai" {
		return c.Endpoint == cred.OfficialOpenAIBaseURL && ai.ValidRegisteredPlatformTextModel(c.ResponseModelID) && c.BillingUsageVersion == "openai-text-v1"
	}
	return c.ProviderID == "bailian" && c.Endpoint != "" && cred.BailianResponsesBaseURL(c.Endpoint) == c.Endpoint &&
		c.MaximumOutputTokens >= 16+ai.BailianPlainChatVerificationOutputTolerance && c.BillingUsageVersion == ai.ReferenceTextTotalsV1
}

func sharedVisionWire(c GuardConfig, data string) []byte {
	r := c.visionRequest()
	if r == nil || len(r.Images) != 1 || data == "" {
		return nil
	}
	if c.presetVision() {
		desc, ok := providerpreset.PlatformTextService(c.ProviderID)
		if !ok {
			return nil
		}
		return presetVisionBody(desc, c.ModelID, c.MaximumOutputTokens, r.System, r.Prompt, r.Images[0].MediaType, data)
	}
	url := "data:" + r.Images[0].MediaType + ";base64," + data
	body := map[string]any{"model": c.ModelID}
	if c.ProviderID == "openai" {
		parts := []any{map[string]string{"type": "input_image", "image_url": url, "detail": "low"}, map[string]string{"type": "input_text", "text": r.Prompt}}
		body["input"] = []any{map[string]string{"role": "system", "content": r.System}, map[string]any{"role": "user", "content": parts}}
		body["store"], body["service_tier"], body["max_output_tokens"] = false, "default", c.MaximumOutputTokens
	} else {
		parts := []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": url}, "max_pixels": 1 << 20}, map[string]string{"type": "text", "text": r.Prompt}}
		body["messages"] = []any{map[string]string{"role": "system", "content": r.System}, map[string]any{"role": "user", "content": parts}}
		body["max_tokens"], body["enable_thinking"] = c.MaximumOutputTokens-ai.BailianPlainChatVerificationOutputTolerance, false
	}
	raw, _ := json.Marshal(body)
	return raw
}

func (c *sharedVisionComponent) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	g := c.guard
	r := g.cfg.visionRequest()
	if r == nil || len(r.Images) != 1 || len(opts) != 0 || len(msgs) != 2 || msgs[0] == nil || msgs[1] == nil || msgs[0].Role != schema.System || msgs[0].Content != r.System || msgs[1].Role != schema.User {
		return nil, ErrNotDispatched
	}
	parts := msgs[1].UserInputMultiContent
	if len(parts) != 2 || parts[0].Type != schema.ChatMessagePartTypeText || parts[0].Text != r.Prompt || parts[1].Type != schema.ChatMessagePartTypeImageURL ||
		parts[1].Image == nil || parts[1].Image.Base64Data == nil || parts[1].Image.MIMEType != r.Images[0].MediaType {
		return nil, ErrNotDispatched
	}
	body := sharedVisionWire(g.cfg, *parts[1].Image.Base64Data)
	if len(body) == 0 || wireSHA(body) != g.cfg.visionDigest {
		return nil, ErrNotDispatched
	}
	var raw []byte
	var err error
	if g.cfg.presetVision() {
		raw, err = c.presetReply(ctx, body)
	} else {
		options := []option.RequestOption{option.WithBaseURL(c.cfg.Endpoint), option.WithAPIKey(c.cfg.APIKey), option.WithMaxRetries(0), option.WithHTTPClient(g.Client)}
		if g.cfg.ProviderID == "openai" {
			s := responses.NewResponseService(options...)
			_, err = s.New(ctx, responses.ResponseNewParams{}, option.WithRequestBody("application/json", body), option.WithResponseBodyInto(&raw))
		} else {
			s := openai.NewChatCompletionService(options...)
			_, err = s.New(ctx, openai.ChatCompletionNewParams{}, option.WithRequestBody("application/json", body), option.WithResponseBodyInto(&raw))
		}
	}
	if err != nil {
		return nil, err
	}
	u := g.Usage()
	if !u.Known {
		return nil, ErrUsageUnknown
	}
	var text string
	accept := func(s string) bool { text = s; return strings.TrimSpace(s) != "" }
	var ok bool
	if g.cfg.presetVision() {
		ok, _ = presetReplyValid(raw, g.cfg, accept)
	} else if g.cfg.ProviderID == "openai" {
		ok = checkResponsesReply(raw, g.cfg.ResponseModelID, accept)
	} else {
		ok = validBailianTextReply(raw, accept)
	}
	if !ok || u.CompletionTokens <= 0 {
		return nil, ErrInvalid
	}
	msg := &schema.Message{Role: schema.Assistant, Content: text, ResponseMeta: &schema.ResponseMeta{FinishReason: "stop", Usage: &schema.TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: u.TotalTokens}}}
	if g.cfg.Adapter == AdapterGoogleGenerateContent {
		msg.AssistantGenMultiContent = []schema.MessageOutputPart{{Type: schema.ChatMessagePartTypeText, Text: text}}
	}
	return msg, nil
}

func (*sharedVisionComponent) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, ErrNotDispatched
}

func observeSharedVision(raw []byte, c GuardConfig) (ObservedUsage, string) {
	if c.ProviderID == "openai" {
		// Reuse the closed Standard Responses counter contract with exact
		// snapshot matching, including the cached subset.
		c.Adapter, c.AdapterPolicyVersion = AdapterOpenAIResponses, ai.PlatformOpenAITextPolicy
		c.ModelID, c.ownedText = c.ResponseModelID, c.UsageOnly
		return observeResponsesTextUsage(raw, c)
	}
	if c.presetVision() {
		u, _, _ := observePreset(raw, c, func(string) bool { return true })
		return u, ""
	}
	if !registeredPlainResponseModel(raw, c.ModelID) || !plainChatVerificationDefaultTier(raw) || !bailianNonThinkingUsage(raw) {
		return ObservedUsage{}, ""
	}
	u := observeReferenceTextUsage(raw)
	if u.PromptTokens < 1 {
		return ObservedUsage{}, ""
	}
	return u, ""
}
