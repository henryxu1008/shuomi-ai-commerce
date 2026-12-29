package einomodel

import (
	"bytes"
	"encoding/json"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

const (
	platformOpenAIInstruction = "Return only a JSON object. Do not use tools."
	platformOpenAIInput       = `Reply with this JSON object: {"reply":"OK"}.`
	platformOpenAIFormat      = `{"format":{"type":"json_object"}}`
)

// NewPlatformOpenAITextTestWire binds the official endpoint and one exact
// request model. Only a qualified snapshot may also be returned.
func NewPlatformOpenAITextTestWire(base, model, snapshot string, output int) (PlatformTestWire, bool) {
	if base != credential.OfficialOpenAIBaseURL || !ai.ValidRegisteredPlatformTextModel(model) || output < 16 || output > 192 ||
		snapshot != "" && (!ai.ValidRegisteredPlatformTextModel(snapshot) || ai.TextTestLimit("openai", model) != ai.TextTestLimit("openai", snapshot)) ||
		ai.TextTestLimit("openai", model) == ai.TextTestLimit("openai", ai.OpenAIFixedMiniDiagnosticModel) && output > 32 {
		return PlatformTestWire{}, false
	}
	p := responsesTextRequest(ComponentConfig{Adapter: AdapterOpenAIResponses, ModelID: model, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, MaximumOutputTokens: output}, platformOpenAIInstruction, platformOpenAIInput)
	raw, err := p.MarshalJSON()
	if err != nil || len(raw) > 1024 {
		return PlatformTestWire{}, false
	}
	return PlatformTestWire{wire: OpenAITextProbeWire{body: raw, model: model, responseModel: snapshot, output: output, digest: wireSHA(raw), openaiJSON: true, fixedVersion: ai.TextTestVersion}}, true
}

func projectPlatformOpenAICount(w OpenAITextProbeWire) (OpenAISolCountWire, error) {
	expected, ok := NewPlatformOpenAITextTestWire(credential.OfficialOpenAIBaseURL, w.model, w.responseModel, w.output)
	if !ok || expected.Digest() != w.digest || !bytes.Equal(w.body, expected.wire.body) {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	// Validate the exact create schema before projecting all input-bearing fields.
	cfg := GuardConfig{Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, ModelID: w.model, MaximumOutputTokens: w.output,
		responsesInput: &boundVisionText{System: platformOpenAIInstruction, Prompt: platformOpenAIInput}}
	if !validResponsesTextWire(w.body, cfg) {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	format := shared.NewResponseFormatJSONObjectParam()
	count := responses.InputTokenCountParams{Model: openai.String(w.model), Instructions: openai.String(platformOpenAIInstruction),
		Input: responses.InputTokenCountParamsInputUnion{OfString: openai.String(platformOpenAIInput)},
		Text:  responses.InputTokenCountParamsText{Format: responses.ResponseFormatTextConfigUnionParam{OfJSONObject: &format}}}
	body, err := json.Marshal(count)
	if err != nil || len(body) > 1024 {
		return OpenAISolCountWire{}, ErrOpenAISolCountWire
	}
	return OpenAISolCountWire{Endpoint: OpenAISolCountEndpoint, Body: body, CountSHA: wireSHA(body), CreateSHA: w.digest}, nil
}

func (c GuardConfig) countedCommerceRoute() bool {
	owned := c.ownedText && c.UsageOnly && !c.directSettlement
	platform := !c.ownedText && !c.UsageOnly && c.directSettlement && c.commerceSchema == ai.CommerceDecisionSchemaV2
	return c.countedCommerceStream && (owned || platform) && c.operation == ai.OperationCommerceGoalDecision &&
		c.Adapter == AdapterOpenAIResponses && c.AdapterPolicyVersion == ai.PlatformOpenAITextPolicy && c.Endpoint == credential.OfficialOpenAIBaseURL && c.ModelID == c.ResponseModelID
}

func (c GuardConfig) longCommerceRoute() bool {
	return c.longCommerceReply && c.countedCommerceRoute()
}

func validPlatformOpenAIConfig(c GuardConfig) bool {
	if c.UsageOnly != c.ownedText || c.BillingUsageVersion != "openai-text-v1" || c.registeredResponsesReasoning != "" || c.MaximumOutputTokens < 16 || c.MaximumOutputTokens > 4096 && !c.longCommerceRoute() ||
		c.ProductPlanning || c.ProjectSellingPoints != "" || c.SingleImage != nil || c.visionText != nil || c.chatImages != nil || c.estimatedSettlement || c.directSettlement != (c.operation == ai.OperationCommerceGoalDecision && !c.UsageOnly) ||
		c.platformProbeMetering || c.nativeProductContentDigest != nil || c.nativeBailianContentDigest != nil || c.Endpoint != credential.OfficialOpenAIBaseURL ||
		!ai.ValidRegisteredPlatformTextModel(c.ResponseModelID) || ai.TextTestLimit("openai", c.ResponseModelID) != ai.TextTestLimit("openai", c.ModelID) {
		return false
	}
	if c.decisionFormat != "" {
		return c.validSharedDecision()
	}
	if c.operation == ai.OperationCommerceGoalDecision {
		return c.plainMessages == nil && c.responsesInput != nil && c.responsesInput.System != "" && c.responsesInput.Prompt != ""
	}
	if c.plainMessages != nil {
		return c.operation == ai.OperationAIWorkbenchChatPlan && c.responsesInput == nil && validOfficialPlainMessages(c.plainMessages)
	}
	return (c.operation == ai.OperationAIWorkbenchChatPlan || c.operation == ai.OperationProductContentDecision || c.operation == ai.OperationProductAgentDecision || c.operation == ai.OperationAIWorkbenchStoreRoute) &&
		c.responsesInput != nil && c.responsesInput.Prompt != "" && strings.HasSuffix(c.responsesInput.System, ai.PlatformTextJSONInstruction)
}

func validPlatformOpenAIReply(raw []byte, cfg GuardConfig) bool {
	var result struct {
		Model string `json:"model"`
	}
	return decodeOfficialUsage(raw, &result) && matchesResponseModel(result.Model, cfg) && checkResponsesReply(raw, result.Model, func(text string) bool {
		if cfg.plainMessages != nil {
			return strings.TrimSpace(text) != ""
		}
		var obj map[string]any
		return decodeOfficialUsage([]byte(text), &obj) && obj != nil
	})
}
