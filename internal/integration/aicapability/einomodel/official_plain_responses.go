package einomodel

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
)

type officialPlainResponsesModel struct {
	guard   *GuardedClient
	service responses.ResponseService
}

func officialPlainResponsesPolicy(policy string) bool {
	return policy == aicapability.RegisteredPlainResponsesPolicy
}

func newOfficialPlainResponsesModel(cfg ComponentConfig, guard *GuardedClient) *officialPlainResponsesModel {
	// The existing executor constructed the guarded HTTP client and already checked
	// route identity and current credentials. The official SDK must neither consult
	// ambient credentials nor retry, stream on its own, or parse the metering authority.
	return &officialPlainResponsesModel{guard: guard, service: responses.NewResponseService(
		option.WithBaseURL(credential.OfficialOpenAIBaseURL), option.WithAPIKey(cfg.APIKey),
		option.WithMaxRetries(0), option.WithHTTPClient(guard.Client))}
}

func officialPlainResponsesWire(cfg GuardConfig) ([]byte, error) {
	msgs := cfg.plainMessages
	if !officialPlainResponsesPolicy(cfg.AdapterPolicyVersion) ||
		cfg.operation != aicapability.OperationAIWorkbenchChatPlan ||
		cfg.Adapter != AdapterOpenAICompatible || !cfg.UsageOnly || cfg.Endpoint != credential.OfficialOpenAIBaseURL ||
		cfg.ProviderID != "openai" || !aicapability.ValidRegisteredPlainChatModel(cfg.ModelID) ||
		cfg.MaximumOutputTokens < 16 || cfg.MaximumOutputTokens > aicapability.RegisteredPlainChatOutputCap ||
		cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1 || cfg.decisionFormat != "" ||
		!aicapability.ValidRegisteredResponsesReasoning(cfg.registeredResponsesReasoning) ||
		cfg.SingleImage != nil || cfg.chatImages != nil || cfg.visionText != nil || cfg.ProductPlanning || cfg.ProjectSellingPoints != "" ||
		!validOfficialPlainMessages(msgs) {
		return nil, ErrInvalid
	}
	return marshalPlainResponsesWire(cfg)
}

func validOfficialPlainMessages(msgs []aicapability.PlainReplyMessage) bool {
	if len(msgs) < 2 || len(msgs) > 2*aicapability.PlainReplyHistoryLimit+2 || len(msgs)%2 != 0 {
		return false
	}
	for i, m := range msgs {
		role := "user"
		if i == 0 {
			role = "system"
		} else if i%2 == 0 {
			role = "assistant"
		}
		if role != m.Role || m.Content == "" || !utf8.ValidString(m.Content) {
			return false
		}
	}
	return true
}

func marshalPlainResponsesWire(cfg GuardConfig) ([]byte, error) {
	var reasoning map[string]string
	if cfg.registeredResponsesReasoning == aicapability.RegisteredResponsesReasoningNone {
		reasoning = map[string]string{"effort": "none"}
	}
	body, err := json.Marshal(struct {
		Model      string                           `json:"model"`
		Input      []aicapability.PlainReplyMessage `json:"input"`
		Max        int                              `json:"max_output_tokens"`
		Store      bool                             `json:"store"`
		Background bool                             `json:"background"`
		Tier       string                           `json:"service_tier"`
		Reasoning  map[string]string                `json:"reasoning,omitempty"`
	}{cfg.ModelID, cfg.plainMessages, cfg.MaximumOutputTokens, false, false, "default", reasoning})
	if err != nil || int64(len(body)) > cfg.MaximumRequestBytes {
		return nil, ErrInvalid
	}
	return body, nil
}

func matchPlainMessages(msgs []*schema.Message, expected []aicapability.PlainReplyMessage) bool {
	if len(msgs) != len(expected) {
		return false
	}
	for i, m := range expected {
		if !reflect.DeepEqual(msgs[i], &schema.Message{Role: schema.RoleType(m.Role), Content: m.Content}) {
			return false
		}
	}
	return true
}

func (c *officialPlainResponsesModel) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if len(opts) > 0 || !matchPlainMessages(msgs, c.guard.cfg.plainMessages) {
		return nil, ErrNotDispatched
	}
	wire, err := officialPlainResponsesWire(c.guard.cfg)
	if err != nil {
		return nil, err
	}
	var raw []byte
	// Keep the frozen request byte-identical. In the streaming variant the
	// guarded client adds stream:true, receives the SSE once, and returns its
	// verified terminal JSON to this same SDK call.
	_, err = c.service.New(ctx, responses.ResponseNewParams{},
		option.WithRequestBody("application/json", wire), option.WithResponseBodyInto(&raw))
	if err != nil {
		return nil, err
	}
	out, _, _ := observeOfficialPlainResponses(raw, c.guard.cfg)
	usage := c.guard.Usage()
	if !usage.Known {
		return nil, ErrUsageUnknown
	}
	finish := "invalid"
	if out != "" {
		finish = "stop"
	}
	return &schema.Message{Role: schema.Assistant, Content: out, ResponseMeta: &schema.ResponseMeta{FinishReason: finish, Usage: &schema.TokenUsage{PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens}}}, nil
}

// Workbench streaming uses Generate + its authorized per-chunk callback so only
// answer text is previewed; a raw Eino stream would expose unverified business fields.
func (*officialPlainResponsesModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, ErrNotDispatched
}

func officialPlainResponsesPath(r *http.Request) bool {
	return r.URL.EscapedPath() == "/v1/responses" && !r.URL.ForceQuery && r.URL.User == nil && (r.Host == "" || strings.EqualFold(r.Host, r.URL.Host)) &&
		len(r.Header.Values("Authorization")) == 1 && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") && len(r.Header.Get("Authorization")) > 7
}

// Output validity and observed usage are independent: a rejected answer with
// known terminal usage is still recorded by the original usage-only ledger.
func observeOfficialPlainResponses(raw []byte, cfg GuardConfig) (string, ObservedUsage, string) {
	var result officialPlainResult
	if !utf8.Valid(raw) || !decodeOfficialUsage(raw, &result) || result.Object != "response" || !credential.ValidID(result.ID) ||
		(len(result.Error) > 0 && string(result.Error) != "null") || result.Model != cfg.ModelID || result.Tier != "default" || result.Previous != "" || result.Background || len(result.Tools) != 0 ||
		(result.Status != "completed" && result.Status != "incomplete") {
		return "", ObservedUsage{}, ""
	}
	var u struct {
		Input        *int64 `json:"input_tokens"`
		Output       *int64 `json:"output_tokens"`
		Total        *int64 `json:"total_tokens"`
		InputDetails *struct {
			Cached *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		OutputDetails *struct {
			Reasoning *int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
	if !decodeClosedSingleImageJSON(result.Usage, &u) || !observedCounter(u.Input, 1<<30) || !observedCounter(u.Output, int64(cfg.MaximumOutputTokens)) ||
		!observedCounter(u.Total, 2<<30) || *u.Input == 0 || *u.Total != *u.Input+*u.Output ||
		(u.OutputDetails != nil && u.OutputDetails.Reasoning != nil && !observedCounter(u.OutputDetails.Reasoning, *u.Output)) {
		return "", ObservedUsage{}, result.ID
	}
	m := &aicapability.BillableModelUsage{MappingVersion: cfg.BillingUsageVersion, Complete: true, InputText: *u.Input, OutputText: *u.Output}
	usage := ObservedUsage{Known: true, PromptTokens: int(*u.Input), CompletionTokens: int(*u.Output), TotalTokens: int(*u.Total), BillableUsage: m}
	if result.Status == "completed" && *u.Output == 0 {
		return "", ObservedUsage{}, result.ID
	}
	if result.Status != "completed" || len(result.Incomplete) > 0 && string(result.Incomplete) != "null" || len(result.Output) != 1 {
		return "", usage, result.ID
	}
	item := result.Output[0]
	if item.Type != "message" || item.Role != "assistant" || item.Status != "completed" || len(item.Content) != 1 ||
		item.Content[0].Type != "output_text" || item.Content[0].Text == "" || strings.ContainsRune(item.Content[0].Text, 0) || item.Content[0].Refusal != "" {
		return "", usage, result.ID
	}
	return item.Content[0].Text, usage, result.ID
}

type officialPlainResult struct {
	ID         string            `json:"id"`
	Model      string            `json:"model"`
	Object     string            `json:"object"`
	Status     string            `json:"status"`
	Tier       string            `json:"service_tier"`
	Error      json.RawMessage   `json:"error"`
	Incomplete json.RawMessage   `json:"incomplete_details"`
	Background bool              `json:"background"`
	Previous   string            `json:"previous_response_id"`
	Tools      []json.RawMessage `json:"tools"`
	Usage      json.RawMessage   `json:"usage"`
	Output     []struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Status  string `json:"status"`
		Content []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Refusal string `json:"refusal"`
		} `json:"content"`
	} `json:"output"`
}
