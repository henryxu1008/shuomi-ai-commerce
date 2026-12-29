package einomodel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	strict "sigs.k8s.io/json"
)

// This request has a different digest and success criterion from the
// diagnostic that accepts a plain text reply.
func NewPlatformBailianTextTestWire(base, model string, output int) (PlatformTestWire, bool) {
	if base == "" || credential.BailianResponsesBaseURL(base) != base || !ai.ValidRegisteredPlatformTextModel(model) || output < 16 || output > 32 {
		return PlatformTestWire{}, false
	}
	body := bailianJSONTestBody(model, output, []ai.PlainReplyMessage{{Role: "system", Content: "Return only a JSON object. Do not use tools."}, {Role: "user", Content: `Please reply with {"reply":"OK"}.`}})
	if len(body) == 0 || len(body) > 1024 {
		return PlatformTestWire{}, false
	}
	digest := sha256.Sum256(body)
	return PlatformTestWire{wire: OpenAITextProbeWire{body: body, model: model, output: output, digest: hex.EncodeToString(digest[:]), plain: true, bailianEndpoint: base, bailianJSON: true, fixedVersion: ai.TextTestVersion}}, true
}

func bailianJSONTestBody(model string, output int, messages []ai.PlainReplyMessage) []byte {
	body, _ := json.Marshal(map[string]any{
		"model": model, "max_completion_tokens": output, "enable_thinking": false, "response_format": map[string]string{"type": "json_object"},
		"messages": messages,
	})
	return body
}

func exactPlatformTestReply(text string) bool {
	var answer struct {
		Reply string `json:"reply"`
	}
	violations, err := strict.UnmarshalStrict([]byte(text), &answer)
	return err == nil && len(violations) == 0 && answer.Reply == "OK"
}

// The admitted rate is for non-thinking text. Positive reasoning cannot be
// settled at that rate, even if the aggregate token totals are consistent.
func bailianNonThinkingUsage(raw []byte) bool {
	var result struct {
		Usage struct {
			CompletionDetails struct {
				Reasoning int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
		Choices []struct {
			Message struct {
				Reasoning string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if !decodeOfficialUsage(raw, &result) || result.Usage.CompletionDetails.Reasoning != 0 {
		return false
	}
	for _, choice := range result.Choices {
		if choice.Message.Reasoning != "" {
			return false
		}
	}
	return true
}

func validBailianTextReply(raw []byte, accept func(string) bool) bool {
	var result struct {
		Choices []struct {
			Message struct {
				Function any `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
	}
	return utf8.Valid(raw) && decodeOfficialUsage(raw, &result) && len(result.Choices) == 1 && result.Choices[0].Message.Function == nil && checkChatReply(raw, accept)
}

func validBailianTextConfig(c GuardConfig) bool {
	return c.Endpoint != "" && credential.BailianResponsesBaseURL(c.Endpoint) == c.Endpoint && validBoundTextConfig(c)
}
func validBoundTextConfig(c GuardConfig) bool {
	if c.UsageOnly != c.ownedText || c.BillingUsageVersion != ai.ReferenceTextTotalsV1 || c.MaximumOutputTokens <= ai.BailianPlainChatVerificationOutputTolerance || c.MaximumOutputTokens > 4096 ||
		c.ProductPlanning || c.ProjectSellingPoints != "" || c.SingleImage != nil || c.visionText != nil || c.chatImages != nil || c.estimatedSettlement {
		return false
	}
	if c.decisionFormat != "" {
		return c.validSharedDecision()
	}
	if c.operation == ai.OperationCommerceGoalDecision {
		// GuardedClient checks the exact serialized SDK bytes and framing
		// against this reservation before the final permit.
		return c.directSettlement == !c.UsageOnly && c.commerceSchema == ai.CommerceDecisionSchemaV2 &&
			!c.countedCommerceStream && !c.longCommerceReply && !c.explicitNoCache && c.plainMessages == nil &&
			c.ResponseModelID == c.ModelID && c.MaximumRequestBytes > 0 && c.boundedCommerceInput > boundedTextFraming &&
			c.responsesInput != nil && c.responsesInput.Prompt != "" && strings.HasSuffix(c.responsesInput.System, ai.CommerceDecisionFormatV2)
	}
	if c.directSettlement || c.boundedCommerceInput != 0 || c.commerceSchema != "" {
		return false
	}
	if c.plainMessages == nil {
		return (c.operation == ai.OperationAIWorkbenchChatPlan || c.operation == ai.OperationProductContentDecision || c.operation == ai.OperationProductAgentDecision || c.operation == ai.OperationAIWorkbenchStoreRoute) &&
			c.responsesInput != nil && c.responsesInput.Prompt != "" && strings.HasSuffix(c.responsesInput.System, ai.PlatformTextJSONInstruction)
	}
	if c.responsesInput != nil || c.operation != ai.OperationAIWorkbenchChatPlan || len(c.plainMessages) < 2 || len(c.plainMessages) > 2*ai.PlainReplyHistoryLimit+2 || len(c.plainMessages)%2 != 0 {
		return false
	}
	for i, m := range c.plainMessages {
		role := "user"
		if i == 0 {
			role = "system"
		} else if i%2 == 0 {
			role = "assistant"
		}
		if m.Role != role || m.Content == "" {
			return false
		}
	}
	return true
}

func validBailianTextWire(raw []byte, c GuardConfig) bool {
	var req struct {
		Model         string                 `json:"model"`
		Messages      []ai.PlainReplyMessage `json:"messages"`
		MaxCompletion int                    `json:"max_completion_tokens"`
		Thinking      *bool                  `json:"enable_thinking"`
		Format        json.RawMessage        `json:"response_format"`
	}
	violations, err := strict.UnmarshalStrict(raw, &req)
	if err != nil || len(violations) != 0 || !validBailianTextConfig(c) || req.Model != c.ModelID || req.MaxCompletion != c.MaximumOutputTokens-ai.BailianPlainChatVerificationOutputTolerance || req.Thinking == nil || *req.Thinking {
		return false
	}
	if c.plainMessages != nil {
		return len(req.Format) == 0 && slices.Equal(c.plainMessages, req.Messages)
	}
	if c.decisionFormat != "" {
		return string(req.Format) == c.decisionFormat && slices.Equal(req.Messages, []ai.PlainReplyMessage{{Role: "system", Content: c.responsesInput.System}, {Role: "user", Content: c.responsesInput.Prompt}})
	}
	var format struct {
		Type string `json:"type"`
	}
	violations, err = strict.UnmarshalStrict(req.Format, &format)
	return err == nil && len(violations) == 0 && format.Type == "json_object" && slices.Equal(req.Messages, []ai.PlainReplyMessage{{Role: "system", Content: c.responsesInput.System}, {Role: "user", Content: c.responsesInput.Prompt}})
}

func validBailianBusinessReply(raw []byte, plain bool) bool {
	return validBailianTextReply(raw, func(s string) bool {
		if plain {
			return strings.TrimSpace(s) != ""
		}
		var obj map[string]any
		return decodeOfficialUsage([]byte(s), &obj) && obj != nil
	})
}
