package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
)

const nativeTitleSourceName = "inspect_product_source"

type bailianNativeContentModel struct {
	bound bool
	round func(context.Context, []*schema.Message, bool) (*schema.Message, error)
}

func (m bailianNativeContentModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if len(tools) != 1 || tools[0] == nil || tools[0].Name != nativeTitleSourceName || tools[0].ParamsOneOf == nil {
		return nil, ErrNotDispatched
	}
	params, err := tools[0].ParamsOneOf.ToJSONSchema()
	if err != nil || !closedNativeSourceParameters(params) {
		return nil, ErrNotDispatched
	}
	m.bound = true
	return m, nil
}

func (m bailianNativeContentModel) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if len(opts) != 0 {
		return nil, ErrNotDispatched
	}
	return m.round(ctx, messages, m.bound)
}

func (bailianNativeContentModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, ErrNotDispatched
}

func generateBailianNativeContentRound(ctx context.Context, cfg ComponentConfig, limits GuardConfig, transport http.RoundTripper,
	messages []*schema.Message, source *schema.ToolInfo, gate func(context.Context, string) error,
) (*schema.Message, ObservedUsage, string, error) {
	var usage ObservedUsage
	var id string
	var adapter model.ToolCallingChatModel = bailianNativeContentModel{round: func(ctx context.Context, messages []*schema.Message, bound bool) (*schema.Message, error) {
		reply, observed, providerID, err := sendBailianNativeContentRound(ctx, cfg, limits, transport, messages, bound, gate)
		usage, id = observed, providerID
		return reply, err
	}}
	if source != nil {
		bound, err := adapter.WithTools([]*schema.ToolInfo{source})
		if err != nil {
			return nil, usage, id, err
		}
		adapter = bound
	}
	reply, err := adapter.Generate(ctx, messages)
	return reply, usage, id, err
}

func bailianNativeContentRequest(cfg ComponentConfig, messages []*schema.Message, tools bool) (responses.ResponseNewParams, error) {
	var request responses.ResponseNewParams
	if len(messages) < 2 || !plainNativeContentMessage(messages[0], schema.System) || !plainNativeContentMessage(messages[1], schema.User) {
		return request, ErrNotDispatched
	}
	request = responsesTextRequest(cfg, messages[0].Content, messages[1].Content)
	if len(messages) > 2 {
		if tools {
			return request, ErrNotDispatched
		}
		input := responses.ResponseInputParam{
			responses.ResponseInputItemParamOfMessage(messages[1].Content, responses.EasyInputMessageRoleUser),
		}
		history := messages[2:]
		if history[0] != nil && len(history[0].ToolCalls) > 0 {
			if len(history) < 2 {
				return request, ErrNotDispatched
			}
			item, output, err := bailianNativeTitleFunctionPair(history[0], history[1])
			if err != nil {
				return request, err
			}
			input = append(input, item, output)
			history = history[2:]
		}
		// An explicit feedback action resumes the original checkpoint. Replay
		// its context in the new request without re-exposing the source tool.
		for len(history) > 0 {
			if len(history) < 2 || !plainNativeContentMessage(history[0], schema.Assistant) ||
				!json.Valid([]byte(history[0].Content)) || !plainNativeContentMessage(history[1], schema.User) {
				return request, ErrNotDispatched
			}
			input = append(input,
				responses.ResponseInputItemParamOfMessage(history[0].Content, responses.EasyInputMessageRoleAssistant),
				responses.ResponseInputItemParamOfMessage(history[1].Content, responses.EasyInputMessageRoleUser))
			history = history[2:]
		}
		request.Input = responses.ResponseNewParamsInputUnion{OfInputItemList: input}
	} else if tools {
		request.Tools = []responses.ToolUnionParam{responses.ToolParamOfFunction(nativeTitleSourceName,
			map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, true)}
		request.Tools[0].OfFunction.Description = openai.String("Check saved product source lineage and missing-fact diagnostics.")
		request.ParallelToolCalls = openai.Bool(false)
	}
	return request, nil
}

func plainNativeContentMessage(message *schema.Message, role schema.RoleType) bool {
	// A restored assistant message carries Eino checkpoint metadata in
	// Extra. Only its role and already validated text are serialized.
	return message != nil && message.Role == role && strings.TrimSpace(message.Content) != "" &&
		len(message.ToolCalls) == 0 && message.ToolCallID == "" && len(message.MultiContent) == 0 &&
		len(message.UserInputMultiContent) == 0 && len(message.AssistantGenMultiContent) == 0 &&
		message.ReasoningContent == "" && (role == schema.Assistant || len(message.Extra) == 0)
}

func bailianNativeTitleFunctionPair(reply, result *schema.Message) (item, output responses.ResponseInputItemUnionParam, err error) {
	if reply.Role != schema.Assistant || strings.TrimSpace(reply.Content) != "" || len(reply.ToolCalls) != 1 ||
		result == nil || result.Role != schema.Tool || !json.Valid([]byte(result.Content)) {
		return item, output, ErrNotDispatched
	}
	call := reply.ToolCalls[0]
	if !validBailianTitleCall(call) || result.ToolCallID != call.ID {
		return item, output, ErrNotDispatched
	}
	item = responses.ResponseInputItemParamOfFunctionCall(call.Function.Arguments, call.ID, call.Function.Name)
	if id, ok := call.Extra["responses_item_id"].(string); ok {
		item.OfFunctionCall.ID = openai.String(id)
	}
	if status, ok := call.Extra["responses_item_status"].(string); ok {
		item.OfFunctionCall.Status = responses.ResponseFunctionToolCallStatus(status)
	}
	output = responses.ResponseInputItemParamOfFunctionCallOutput(result.Content)
	output.OfFunctionCallOutput.CallID = openai.String(call.ID)
	return item, output, nil
}

func validBailianTitleCall(call schema.ToolCall) bool {
	var args map[string]json.RawMessage
	return call.Type == "function" && agent.ValidID(call.ID) && call.Function.Name == nativeTitleSourceName &&
		json.Unmarshal([]byte(call.Function.Arguments), &args) == nil && args != nil && len(args) == 0
}

func sendBailianNativeContentRound(ctx context.Context, cfg ComponentConfig, limits GuardConfig, transport http.RoundTripper,
	messages []*schema.Message, tools bool, gate func(context.Context, string) error,
) (*schema.Message, ObservedUsage, string, error) {
	request, err := bailianNativeContentRequest(cfg, messages, tools)
	if err != nil {
		return nil, ObservedUsage{}, "", err
	}
	wire, err := json.Marshal(request)
	if err != nil {
		return nil, ObservedUsage{}, "", errors.Join(ErrNotDispatched, err)
	}
	if int64(len(wire)) > limits.MaximumRequestBytes {
		return nil, ObservedUsage{}, "", errors.Join(ErrNotDispatched, aicapability.ErrTextInputLimit)
	}
	digest := responseWireDigest(wire)
	limits.nativeBailianContentDigest = &digest
	guard, err := NewGuardedClient(limits, transport, func(ctx context.Context) error { return gate(ctx, digest) })
	if err != nil {
		return nil, ObservedUsage{}, "", errors.Join(ErrNotDispatched, err)
	}
	component := newResponsesTextComponent(cfg, guard)
	response, err := component.service.New(ctx, request)
	usage, providerID := guard.Usage(), guard.ProviderRequestID()
	if guard.NetworkSends() == 0 {
		return nil, usage, providerID, errors.Join(ErrNotDispatched, err)
	}
	if !usage.Known || usage.BillableUsage == nil {
		return nil, usage, providerID, errors.Join(ErrOutcomeUnknown, err)
	}
	if err != nil || response == nil || response.Status != responses.ResponseStatusCompleted ||
		usage.CompletionTokens > cfg.MaximumOutputTokens || hasResponsesReasoning(response) {
		return nil, usage, providerID, ErrInvalid
	}
	var message *schema.Message
	finish := "stop"
	if tools && len(response.Output) == 1 && response.Output[0].Type == "function_call" {
		item := response.Output[0].AsFunctionCall()
		call := schema.ToolCall{ID: item.CallID, Type: "function",
			Function: schema.FunctionCall{Name: item.Name, Arguments: item.Arguments}, Extra: map[string]any{}}
		if !validBailianTitleCall(call) || item.Async || item.Namespace != "" ||
			(item.ID != "" && !agent.ValidID(item.ID)) || (item.Status != "" && item.Status != responses.ResponseFunctionToolCallStatusCompleted) {
			return nil, usage, providerID, ErrInvalid
		}
		if item.ID != "" {
			call.Extra["responses_item_id"] = item.ID
		}
		if item.Status != "" {
			call.Extra["responses_item_status"] = string(item.Status)
		}
		message, finish = schema.AssistantMessage("", []schema.ToolCall{call}), "tool_calls"
	} else {
		content := completedResponsesText(response)
		if strings.TrimSpace(content) == "" {
			return nil, usage, providerID, ErrInvalid
		}
		message = schema.AssistantMessage(content, nil)
	}
	message.ResponseMeta = &schema.ResponseMeta{FinishReason: finish, Usage: &schema.TokenUsage{
		PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens,
	}}
	return message, usage, providerID, nil
}
