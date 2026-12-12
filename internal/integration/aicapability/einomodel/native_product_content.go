package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"

	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// GenerateProductContentToolRound uses the native SDK serializer and the
// existing guarded provider transport. The injected gate receives the exact
// body digest after serialization, before any network handoff.
func GenerateProductContentToolRound(ctx context.Context, cfg ComponentConfig, limits GuardConfig, transport http.RoundTripper,
	messages []*schema.Message, source *schema.ToolInfo, gate func(context.Context, string) error,
) (*schema.Message, ObservedUsage, error) {
	if !dispatchContextActive(ctx) || gate == nil || source == nil || source.Name != "inspect_product_source" ||
		cfg.Adapter != AdapterOpenAICompatible || cfg.ProviderID != "openai" || cfg.Endpoint != TitlePilotOpenAIEndpoint ||
		cfg.AdapterPolicyVersion != OpenAIMiniTextAdapterPolicy || limits.BillingUsageVersion != "openai-text-v1" ||
		limits.UsageOnly || limits.estimatedSettlement || limits.ProductPlanning || limits.ProjectSellingPoints != "" ||
		limits.SingleImage != nil || limits.chatImages != nil || limits.visionText != nil || len(messages) == 0 {
		return nil, ObservedUsage{}, ErrNotDispatched
	}
	params, err := source.ParamsOneOf.ToJSONSchema()
	if err != nil || !closedNativeSourceParameters(params) {
		return nil, ObservedUsage{}, ErrNotDispatched
	}
	var authorizedWire atomic.Pointer[string]
	limits.nativeProductContentDigest = &authorizedWire
	guard, err := NewGuardedClient(limits, transport, func(gateCtx context.Context) error {
		if !dispatchContextActive(ctx) || !dispatchContextActive(gateCtx) {
			return ErrNotDispatched
		}
		digest := authorizedWire.Load()
		if digest == nil {
			return ErrNotDispatched
		}
		return gate(gateCtx, *digest)
	})
	if err != nil {
		return nil, ObservedUsage{}, errors.Join(ErrNotDispatched, err)
	}
	component, err := NewComponent(ctx, cfg, guard)
	if err != nil {
		return nil, ObservedUsage{}, errors.Join(ErrNotDispatched, err)
	}
	toolModel, ok := component.(model.ToolCallingChatModel)
	if !ok {
		return nil, ObservedUsage{}, ErrNotDispatched
	}
	bound, err := toolModel.WithTools([]*schema.ToolInfo{source})
	if err != nil {
		return nil, ObservedUsage{}, errors.Join(ErrNotDispatched, err)
	}
	message, err := bound.Generate(ctx, messages, openaimodel.WithRequestPayloadModifier(func(_ context.Context, _ []*schema.Message, raw []byte) ([]byte, error) {
		digest := responseWireDigest(raw)
		if int64(len(raw)) > limits.MaximumRequestBytes {
			return nil, aicapability.ErrTextInputLimit
		}
		if !authorizedWire.CompareAndSwap(nil, &digest) {
			return nil, ErrNotDispatched
		}
		return raw, nil
	}))
	usage := guard.Usage()
	if err != nil {
		if guard.NetworkSends() == 0 {
			return nil, usage, errors.Join(ErrNotDispatched, err)
		}
		if usage.Known && usage.BillableUsage != nil {
			return nil, usage, errors.Join(ErrInvalid, err)
		}
		return nil, usage, errors.Join(ErrOutcomeUnknown, err)
	}
	if !usage.Known || usage.BillableUsage == nil {
		return nil, usage, ErrUsageUnknown
	}
	if message == nil || message.Role != schema.Assistant || message.ResponseMeta == nil || message.ResponseMeta.Usage == nil ||
		message.ResponseMeta.Usage.PromptTokens != usage.PromptTokens ||
		message.ResponseMeta.Usage.CompletionTokens != usage.CompletionTokens ||
		message.ResponseMeta.Usage.TotalTokens != usage.TotalTokens {
		return nil, usage, ErrInvalid
	}
	return message, usage, nil
}

func validNativeProductContentWire(raw []byte, modelID string, maximumOutputTokens int) bool {
	var body struct {
		boundedOpenAITextControls
		Messages   []nativeContentMessage `json:"messages"`
		Tools      []json.RawMessage      `json:"tools"`
		ToolChoice string                 `json:"tool_choice"`
	}
	return decodeClosedSingleImageJSON(raw, &body) && body.valid(modelID, maximumOutputTokens) &&
		len(body.Tools) == 1 && (body.ToolChoice == "" || body.ToolChoice == "auto") && validNativeContentMessages(body.Messages)
}

func closedNativeSourceParameters(params *jsonschema.Schema) bool {
	wire, err := json.Marshal(params)
	if err != nil {
		return false
	}
	var closed struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
	}
	return decodeClosedSingleImageJSON(wire, &closed) && closed.Type == "object" &&
		len(closed.Properties) == 0 && closed.AdditionalProperties != nil && !*closed.AdditionalProperties
}

type nativeContentMessage struct {
	Role       string  `json:"role"`
	Content    *string `json:"content"`
	Name       string  `json:"name"`
	ToolCallID string  `json:"tool_call_id"`
	ToolCalls  []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func validNativeContentMessages(messages []nativeContentMessage) bool {
	var pending string
	for _, msg := range messages {
		if pending != "" {
			if msg.Role != "tool" || msg.Content == nil || msg.ToolCallID != pending || len(msg.ToolCalls) != 0 {
				return false
			}
			pending = ""
			continue
		}
		if msg.ToolCallID != "" {
			return false
		}
		switch msg.Role {
		case "system", "user":
			if msg.Content == nil || len(msg.ToolCalls) != 0 {
				return false
			}
		case "assistant":
			if len(msg.ToolCalls) == 0 && msg.Content != nil {
				continue
			}
			if len(msg.ToolCalls) != 1 {
				return false
			}
			call := msg.ToolCalls[0]
			var arguments map[string]json.RawMessage
			if call.ID == "" || call.Type != "function" || call.Function.Name != "inspect_product_source" ||
				json.Unmarshal([]byte(call.Function.Arguments), &arguments) != nil || arguments == nil || len(arguments) != 0 {
				return false
			}
			pending = call.ID
		default:
			return false
		}
	}
	return len(messages) != 0 && pending == ""
}
