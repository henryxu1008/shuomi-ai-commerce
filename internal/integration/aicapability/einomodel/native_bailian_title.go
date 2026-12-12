package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/openai/openai-go/v3/responses"
)

func generateBailianNativeTitleRound(ctx context.Context, cfg ComponentConfig, limits GuardConfig, transport http.RoundTripper,
	messages []*schema.Message, source *schema.ToolInfo, gate func(context.Context, string) error,
) (*schema.Message, ObservedUsage, string, error) {
	if len(messages) != 2 || messages[0] == nil || messages[1] == nil ||
		messages[0].Role != schema.System || messages[1].Role != schema.User {
		return nil, ObservedUsage{}, "", ErrNotDispatched
	}
	for _, message := range messages {
		if strings.TrimSpace(message.Content) == "" || len(message.ToolCalls) != 0 || message.ToolCallID != "" ||
			len(message.MultiContent) != 0 || len(message.UserInputMultiContent) != 0 || len(message.AssistantGenMultiContent) != 0 ||
			message.ReasoningContent != "" || len(message.Extra) != 0 {
			return nil, ObservedUsage{}, "", ErrNotDispatched
		}
	}
	request := responsesTextRequest(cfg, messages[0].Content, messages[1].Content)
	wire, err := json.Marshal(request)
	if err != nil {
		return nil, ObservedUsage{}, "", errors.Join(ErrNotDispatched, err)
	}
	if int64(len(wire)) > limits.MaximumRequestBytes {
		return nil, ObservedUsage{}, "", errors.Join(ErrNotDispatched, aicapability.ErrTextInputLimit)
	}
	digest := responseWireDigest(wire)
	limits.nativeBailianTitleDigest = &digest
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
	if err != nil || response == nil || response.Status != responses.ResponseStatusCompleted || hasResponsesReasoning(response) {
		return nil, usage, providerID, ErrInvalid
	}
	content := completedResponsesText(response)
	if strings.TrimSpace(content) == "" {
		return nil, usage, providerID, ErrInvalid
	}
	message := schema.AssistantMessage(content, nil)
	message.ResponseMeta = &schema.ResponseMeta{FinishReason: "stop", Usage: &schema.TokenUsage{
		PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens,
	}}
	return message, usage, providerID, nil
}
