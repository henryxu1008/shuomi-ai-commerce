package einomodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
)

const (
	GRSaiResponsesPolicy               = "grsai-responses-medium-v1"
	OpenAIResponsesPolicy              = "openai-responses-medium-v1"
	OpenAIRegisteredResponsesPolicy    = aicapability.OpenAIRegisteredResponsesPolicy
	BailianResponsesPolicy             = aicapability.BailianMediumResponsesPolicy
	BailianShortBusinessPolicy         = "bailian-responses-no-thinking-business-v1"
	BailianShortTaskVerificationPolicy = "bailian-responses-no-thinking-verification-v1"
	BailianDescriptionPilotPolicy      = "bailian-responses-no-thinking-description-v1"
	BailianProjectPlanPilotPolicy      = aicapability.BailianProjectPlanStructuredPolicy
	BailianContentVerificationPolicy   = "bailian-responses-no-thinking-content-verification-v1"
	BailianBuyerCopyVerificationPolicy = aicapability.BailianBuyerCopyVerificationPolicy
	ResponsesTextMaximumOutputTokens   = 4096

	BailianDescriptionPlanningInputCap = 2700
	BailianDescriptionContentInputCap  = 6500
	BailianDescriptionOutputCap        = 300
	BailianProjectPlanInputCap         = 4096
	BailianProjectPlanOutputCap        = 1024
)

type responsesTextComponent struct {
	service responses.ResponseService
	config  ComponentConfig
	guard   *GuardedClient
}

func newResponsesTextComponent(cfg ComponentConfig, guard *GuardedClient) *responsesTextComponent {
	// Construct the service directly: NewClient reads OpenAI credentials, org,
	// project and custom HTTP headers from the environment.
	service := responses.NewResponseService(option.WithBaseURL(cfg.Endpoint), option.WithAPIKey(cfg.APIKey),
		option.WithMaxRetries(0), option.WithHTTPClient(guard.Client))
	return &responsesTextComponent{service: service, config: cfg, guard: guard}
}

func (c *responsesTextComponent) Generate(ctx context.Context, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	response, err := c.generateResponse(ctx, messages, options)
	if err != nil {
		return nil, err
	}
	return c.responseMessage(ctx, response), nil
}

func (c *responsesTextComponent) generateResponse(ctx context.Context, messages []*schema.Message, options []model.Option) (*responses.Response, error) {
	if c.config.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy && c.guard.cfg.plainMessages != nil {
		if len(options) != 0 || !matchPlainMessages(messages, c.guard.cfg.plainMessages) {
			return nil, ErrInvalid
		}
		wire, err := marshalPlainResponsesWire(c.guard.cfg)
		if err != nil {
			return nil, err
		}
		response, err := c.service.New(ctx, responses.ResponseNewParams{}, option.WithRequestBody("application/json", wire))
		if err != nil || response == nil {
			return nil, ErrOutcomeUnknown
		}
		return response, nil
	}
	if len(options) != 0 || len(messages) != 2 || messages[0] == nil || messages[1] == nil ||
		messages[0].Role != schema.System || messages[1].Role != schema.User {
		return nil, ErrInvalid
	}
	for _, message := range messages {
		if message.Content == "" || len(message.MultiContent) != 0 || len(message.UserInputMultiContent) != 0 ||
			len(message.AssistantGenMultiContent) != 0 || len(message.ToolCalls) != 0 || message.ToolCallID != "" ||
			message.ReasoningContent != "" || len(message.Extra) != 0 {
			return nil, ErrInvalid
		}
	}
	return c.respond(ctx, messages[0].Content, messages[1].Content)
}

func (c *responsesTextComponent) responseMessage(ctx context.Context, response *responses.Response) *schema.Message {
	usage := c.guard.Usage()
	finish, content, failure := "invalid", "", ""
	switch {
	case response.Status == responses.ResponseStatusIncomplete && response.IncompleteDetails.Reason == "max_output_tokens":
		failure = "output_token_limit"
	case response.Status != responses.ResponseStatusCompleted:
		failure = "response_not_completed"
	case bailianNonThinkingPolicy(c.config.AdapterPolicyVersion) && hasResponsesReasoning(response):
		failure = "non_thinking_has_reasoning"
	default:
		content = completedResponsesText(response)
		if content != "" {
			finish = "stop"
		} else {
			failure = "invalid_completed_output"
		}
	}
	if usage.Known && (c.config.ProductPlanning || c.config.ProjectSellingPoints != "" ||
		IsBailianContentVerificationPolicy(c.config.AdapterPolicyVersion) || c.config.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy ||
		aicapability.BailianProductTextFeedbackPolicy(c.config.AdapterPolicyVersion)) {
		c.guard.textFailureCode = responsesTextFailureCode(failure, hasResponseOutputText(response))
	}
	if c.config.Adapter == AdapterBailianResponses {
		if diagnostic, ok := ctx.Value(textDiagnosticKey{}).(*textDiagnostics); ok {
			diagnostic.setBailianResponse(response, usage, c.config.MaximumOutputTokens, failure, hasResponseOutputText(response))
		}
	}
	if diagnostic, ok := ctx.Value(textDiagnosticKey{}).(*textDiagnostics); ok {
		if failure != "" {
			planning, _ := aicapability.LookupBailianPlanningPolicy(c.config.AdapterPolicyVersion)
			switch planning.Scope {
			case aicapability.BailianPlanningProjectStep:
				diagnostic.set("project_step_output", failure)
			case aicapability.BailianPlanningGeneralProduct:
				diagnostic.set("general_product_output", failure)
			}
		}
	}
	// Returning the observed usage independently of the output lets the
	// existing executor record and settle a completed upstream attempt.
	return &schema.Message{Role: schema.Assistant, Content: content, ResponseMeta: &schema.ResponseMeta{
		FinishReason: finish, Usage: &schema.TokenUsage{PromptTokens: usage.PromptTokens,
			CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens}}}
}

// IsBailianPilotPolicy identifies non-thinking business routes that require a trial grant.
func IsBailianPilotPolicy(policy string) bool {
	return policy == BailianDescriptionPilotPolicy || policy == BailianProjectPlanPilotPolicy || IsBailianContentVerificationPolicy(policy)
}

func IsBailianContentVerificationPolicy(policy string) bool {
	return policy == BailianContentVerificationPolicy || policy == BailianBuyerCopyVerificationPolicy
}

func IsBailianBusinessResponsesPolicy(policy string) bool {
	return policy == BailianResponsesPolicy || policy == BailianShortBusinessPolicy || aicapability.IsBailianOrdinaryProjectPlanPolicy(policy)
}

func BailianShortBusinessPurpose(operation aicapability.Operation) bool {
	return operation == aicapability.OperationAIWorkbenchChatPlan || operation == aicapability.OperationAIWorkbenchSkillAuthoring
}

func bailianNonThinkingPolicy(policy string) bool {
	_, structured := aicapability.LookupBailianPlanningPolicy(policy)
	return policy == BailianShortTaskVerificationPolicy || policy == BailianShortBusinessPolicy ||
		policy == aicapability.BailianSkillAuthoringJSONPolicy || structured || IsBailianPilotPolicy(policy) ||
		policy == aicapability.BailianConfirmedChatSellingPointsPolicy ||
		aicapability.IsBailianOrdinaryProjectPlanPolicy(policy) ||
		aicapability.IsBailianNonThinkingSellingPointsPolicy(policy)
}

func fixedResponsesTextFormat(policy string) string {
	if format := aicapability.BailianProjectPlanFormat(policy); format != "" {
		return format
	}
	if format := aicapability.BailianSellingPointsFormat(policy); format != "" {
		return format
	}
	switch policy {
	case aicapability.PlatformOpenAITextPolicy:
		return platformOpenAIFormat
	case aicapability.BailianSkillAuthoringJSONPolicy:
		return aicapability.BailianSkillAuthoringJSONFormat
	default:
		planning, _ := aicapability.LookupBailianPlanningPolicy(policy)
		return planning.TextFormat
	}
}

func responsesTextFormat(policy string, productPlanning bool, sellingPoints aicapability.Operation) string {
	if format := aicapability.ProjectSellingPointsFormat(sellingPoints); format != "" {
		return format
	}
	if productPlanning {
		return aicapability.ProductPlanningTextFormat
	}
	return fixedResponsesTextFormat(policy)
}

// OfficialOpenAIResponsesPolicy identifies the two frozen usage/price
// policies; only the classic one imposes a provider reasoning option.
func OfficialOpenAIResponsesPolicy(policy string) bool {
	return policy == OpenAIResponsesPolicy || policy == OpenAIRegisteredResponsesPolicy
}

func responsesReasoningEffort(policy string) shared.ReasoningEffort {
	if policy == OpenAIRegisteredResponsesPolicy || policy == aicapability.PlatformOpenAITextPolicy {
		return ""
	}

	if bailianNonThinkingPolicy(policy) {
		return shared.ReasoningEffortNone
	}
	return shared.ReasoningEffortMedium
}

func responsesTextRequest(cfg ComponentConfig, system, prompt string) responses.ResponseNewParams {
	request := responses.ResponseNewParams{
		Model: cfg.ModelID, Instructions: openai.String(system),
		Input:           responses.ResponseNewParamsInputUnion{OfString: openai.String(prompt)},
		MaxOutputTokens: openai.Int(int64(cfg.MaximumOutputTokens)),
		Store:           openai.Bool(false), Background: openai.Bool(false),
	}
	if effort := responsesReasoningEffort(cfg.AdapterPolicyVersion); effort != "" {
		request.Reasoning = shared.ReasoningParam{Effort: effort}
	}
	if cfg.explicitNoCache {
		request.PromptCacheOptions = responses.ResponseNewParamsPromptCacheOptions{Mode: "explicit"}
	}
	if cfg.Adapter == AdapterOpenAIResponses {
		request.ServiceTier = responses.ResponseNewParamsServiceTierDefault
	}
	format := responsesTextFormat(cfg.AdapterPolicyVersion, cfg.ProductPlanning, cfg.ProjectSellingPoints)
	if cfg.decisionResponsesFormat != "" {
		format = cfg.decisionResponsesFormat
	}
	if cfg.commerceDecision {
		protocol, _ := aicapability.CommerceProtocolForSchema(cfg.commerceSchema)
		format = protocol.Format
	}
	if format != "" || cfg.countedCommerceStream {
		extra := map[string]any{}
		if format != "" {
			extra["text"] = json.RawMessage(format)
		}
		if cfg.countedCommerceStream {
			extra["stream"] = true
		}
		request.SetExtraFields(extra)
	}
	return request
}

// CheckDynamicResponsesWire projects the very same pinned SDK params used by
// the send. The guarded transport still checks the actual bytes independently.
func CheckDynamicResponsesWire(input aicapability.TextInputIdentity, quote aicapability.TextQuote) error {
	_, err := dynamicResponsesWire(input, quote)
	return err
}

// DynamicResponsesWireDigest seals the bytes marshaled by the same SDK
// request builder used at dispatch.
func DynamicResponsesWireDigest(input aicapability.TextInputIdentity, quote aicapability.TextQuote) (string, error) {
	wire, err := dynamicResponsesWire(input, quote)
	if err != nil || len(wire) == 0 {
		return "", err
	}
	return responseWireDigest(wire), nil
}

func explicitCommerceNoCache(p aicapability.ModelProfile) bool {
	return p.CommerceExecutionVersion == aicapability.CommerceExecutionExplicitCacheV3 && p.CountedCommerceAction()
}

func countedCommerceStream(p aicapability.ModelProfile) bool {
	return p.CountedCommerceAction() && p.AdaptiveCommerceExecution() && !p.BoundedCommerceAction()
}

func commerceWireSchema(input aicapability.TextInputIdentity) string {
	if input.Operation == aicapability.OperationCommerceGoalDecision {
		return input.Profile.OutputSchemaVersion
	}
	return ""
}

func dynamicResponsesWire(input aicapability.TextInputIdentity, quote aicapability.TextQuote) ([]byte, error) {
	if input.Profile.BoundedCommerceAction() || input.Profile.OwnedEnterpriseText() && input.Profile.AdapterPolicyVersion != aicapability.PlatformOpenAITextPolicy {
		return nil, nil
	}
	platformOpenAI := input.Profile.PlatformOpenAIText() || input.Profile.OwnedEnterpriseText()
	if platformOpenAI && input.UsesPlainMessages() {
		return marshalPlainResponsesWire(GuardConfig{ModelID: input.Profile.ModelID, plainMessages: input.PlainMessages(),
			MaximumOutputTokens: int(quote.EffectiveBudget.OutputTokens), MaximumRequestBytes: quote.EffectiveBudget.WireBytes})
	}
	if quote.EffectiveBudget.OutputTokens == 0 || !platformOpenAI && input.Budget.AllocationVersion == aicapability.MiniTextAllocationV1 ||
		aicapability.MultiImageAllocation(input.Budget.AllocationVersion) || input.Budget.AllocationVersion == aicapability.ImageAnalysisAllocationV1 {
		return nil, nil
	}
	profile := input.Profile
	model := profile.ModelID
	if profile.CountedCommerceAction() {
		// Keep the registration alias on the billing identity. Both provider
		// requests must target the exact snapshot qualified by the strict test.
		model = profile.OwnedCommerceAction.Capacity.Snapshot
	}
	contract, _ := matchDecision(input.Operation, input.DecisionFormat)
	request := responsesTextRequest(ComponentConfig{
		decisionResponsesFormat: contract.responsesFormat,
		commerceDecision:        input.Operation == aicapability.OperationCommerceGoalDecision,
		explicitNoCache:         explicitCommerceNoCache(profile),
		countedCommerceStream:   countedCommerceStream(profile),
		commerceSchema:          commerceWireSchema(input),
		Adapter:                 AdapterKind(profile.AdapterKind), ModelID: model, AdapterPolicyVersion: profile.AdapterPolicyVersion,
		ProductPlanning: profile.UsesProductPlanning(), ProjectSellingPoints: profile.ProjectSellingPointsOperation(),
		MaximumOutputTokens: int(quote.EffectiveBudget.OutputTokens),
	}, wireSystem(input), input.Prompt)
	wire, err := request.MarshalJSON()
	if err != nil || int64(len(wire)) > quote.EffectiveBudget.WireBytes {
		return nil, aicapability.ErrTextInputLimit
	}
	return wire, nil
}

func responseWireDigest(wire []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(wire))
}

func (c *responsesTextComponent) respond(ctx context.Context, system, prompt string) (*responses.Response, error) {
	request := responsesTextRequest(c.config, system, prompt)
	response, err := c.service.New(ctx, request)
	if err != nil || response == nil {
		return nil, ErrOutcomeUnknown
	}
	return response, nil
}

func responsesTextFailureCode(failure string, textPresent bool) string {
	switch {
	case failure == "output_token_limit":
		return aicapability.TextOutputLimitCode
	case failure == "non_thinking_has_reasoning":
		return aicapability.TextUnexpectedReasoningCode
	case !textPresent && (failure == "" || failure == "invalid_completed_output"):
		return aicapability.TextOutputEmptyCode
	default:
		return ""
	}
}

func hasResponsesReasoning(response *responses.Response) bool {
	if response.Usage.OutputTokensDetails.ReasoningTokens > 0 {
		return true
	}
	for _, item := range response.Output {
		if item.Type == "reasoning" {
			return true
		}
	}
	return false
}

func completedResponsesText(response *responses.Response) string {
	text := ""
	for _, item := range response.Output {
		if item.Type == "reasoning" {
			continue
		}
		if item.Type != "message" || item.Role != "assistant" || item.Status != "completed" || text != "" ||
			len(item.Content) != 1 || item.Content[0].Type != "output_text" || item.Content[0].Text == "" {
			return ""
		}
		text = item.Content[0].Text
	}
	return text
}

func (*responsesTextComponent) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, ErrInvalid
}

func matchesCountedStreamFlag(raw json.RawMessage, expected bool) bool {
	if expected {
		return bytes.Equal(raw, []byte("true"))
	}
	return len(raw) == 0
}

func matchesCommerceCache(raw json.RawMessage, cfg GuardConfig) bool {
	if !cfg.explicitNoCache {
		return raw == nil
	}
	return cfg.longCommerceRoute() && bytes.Equal(raw, []byte(`{"mode":"explicit"}`))
}

func validResponsesTextWire(raw []byte, cfg GuardConfig) bool {
	var request struct {
		Model        string          `json:"model"`
		Input        string          `json:"input"`
		Instructions string          `json:"instructions"`
		Max          int             `json:"max_output_tokens"`
		Store        *bool           `json:"store"`
		Background   *bool           `json:"background"`
		ServiceTier  json.RawMessage `json:"service_tier"`
		Text         json.RawMessage `json:"text"`
		Reasoning    json.RawMessage `json:"reasoning"`
		Stream       json.RawMessage `json:"stream"`
		Cache        json.RawMessage `json:"prompt_cache_options"`
	}
	if !decodeClosedSingleImageJSON(raw, &request) || !matchesCommerceCache(request.Cache, cfg) || !matchesCountedStreamFlag(request.Stream, cfg.countedCommerceStream) {
		return false
	}
	if input := cfg.responsesInput; input != nil && (request.Input != input.Prompt || request.Instructions != input.System) {
		return false
	}
	if cfg.Adapter == AdapterOpenAIResponses {
		var tier string
		if json.Unmarshal(request.ServiceTier, &tier) != nil || tier != "default" {
			return false
		}
	} else if len(request.ServiceTier) != 0 {
		return false
	}
	if cfg.AdapterPolicyVersion == aicapability.BailianSkillAuthoringJSONPolicy &&
		!strings.Contains(strings.ToLower(request.Instructions), "json") {
		return false
	}
	expected := responsesTextFormat(cfg.AdapterPolicyVersion, cfg.ProductPlanning, cfg.ProjectSellingPoints)
	if cfg.decisionFormat != "" {
		contract, ok := matchDecision(cfg.operation, cfg.decisionFormat)
		if !ok || cfg.AdapterPolicyVersion != aicapability.PlatformOpenAITextPolicy || !cfg.validSharedDecision() {
			return false
		}
		expected = contract.responsesFormat
	}
	if cfg.operation == aicapability.OperationCommerceGoalDecision {
		protocol, ok := aicapability.CommerceProtocolForSchema(cfg.commerceSchema)
		if !ok {
			return false
		}
		expected = protocol.Format
	}
	if expected != "" {
		var format bytes.Buffer
		if json.Compact(&format, request.Text) != nil || format.String() != expected {
			return false
		}
	} else if len(request.Text) != 0 {
		return false
	}
	effort := responsesReasoningEffort(cfg.AdapterPolicyVersion)
	if effort == "" {
		if len(request.Reasoning) != 0 {
			return false
		}
	} else {
		var reasoning struct {
			Effort string `json:"effort"`
		}
		if !decodeClosedSingleImageJSON(request.Reasoning, &reasoning) || reasoning.Effort != string(effort) {
			return false
		}
	}
	return request.Model == cfg.ModelID && request.Input != "" &&
		request.Instructions != "" && request.Max == cfg.MaximumOutputTokens && request.Store != nil && !*request.Store &&
		request.Background != nil && !*request.Background
}

// responsesUsageRejection is a closed, non-billing diagnostic vocabulary.
// It contains no raw provider values or decoder error strings.
type responsesUsageRejection string

const (
	responsesUsageMissing                 responsesUsageRejection = "usage_missing"
	responsesUsageSchemaInvalid           responsesUsageRejection = "usage_schema_invalid"
	responsesUsageCacheDetailsInvalid     responsesUsageRejection = "cache_details_invalid"
	responsesUsageCacheWriteUnpriced      responsesUsageRejection = "cache_write_unpriced"
	responsesUsageEnvelopeInvalid         responsesUsageRejection = "response_envelope_invalid"
	responsesUsageIdentityInvalid         responsesUsageRejection = "response_identity_invalid"
	responsesUsageScopeInvalid            responsesUsageRejection = "response_scope_invalid"
	responsesUsageTierInvalid             responsesUsageRejection = "service_tier_invalid"
	responsesUsageIncompleteInvalid       responsesUsageRejection = "incomplete_reason_invalid"
	responsesUsageOutputKindInvalid       responsesUsageRejection = "output_kind_invalid"
	responsesUsagePlatformCountersInvalid responsesUsageRejection = "platform_counters_invalid"
	responsesUsageCountersInvalid         responsesUsageRejection = "token_counters_invalid"
	responsesUsageTotalMismatch           responsesUsageRejection = "token_total_mismatch"
)

func responseCachedInput(raw json.RawMessage, platform bool) (*int64, responsesUsageRejection) {
	if !platform {
		var reads struct {
			Cached *int64 `json:"cached_tokens"`
		}
		if !decodeOfficialUsage(raw, &reads) {
			return nil, responsesUsageCacheDetailsInvalid
		}
		return reads.Cached, ""
	}

	// The platform tariff prices reads only. Some Responses receipts also
	// report zero writes. Explicit null is not evidence of zero writes.
	var details struct {
		Cached    *int64          `json:"cached_tokens"`
		Writes    json.RawMessage `json:"cache_write_tokens"`
		Retention json.RawMessage `json:"cache_write_tokens_details"`
	}
	if !decodeClosedSingleImageJSON(raw, &details) {
		return nil, responsesUsageCacheDetailsInvalid
	}
	if details.Writes == nil {
		if details.Retention != nil {
			return nil, responsesUsageCacheDetailsInvalid
		}
		return details.Cached, ""
	}
	zero := []byte("0")
	if !bytes.Equal(details.Writes, zero) {
		var writes *int64
		if json.Unmarshal(details.Writes, &writes) == nil && writes != nil && *writes > 0 {
			return nil, responsesUsageCacheWriteUnpriced
		}
		return nil, responsesUsageCacheDetailsInvalid
	}
	if details.Retention != nil {
		var ttl struct {
			ThirtyMinutes json.RawMessage `json:"ttl_30m_tokens"`
			TwelveHours   json.RawMessage `json:"ttl_12h_tokens"`
		}
		if !decodeClosedSingleImageJSON(details.Retention, &ttl) || !bytes.Equal(ttl.ThirtyMinutes, zero) || !bytes.Equal(ttl.TwelveHours, zero) {
			return nil, responsesUsageCacheDetailsInvalid
		}
	}
	return details.Cached, ""
}

func observeResponsesTextUsage(raw []byte, cfg GuardConfig) (ObservedUsage, string) {
	usage, id, _ := observeResponsesTextUsageWithReason(raw, cfg)
	return usage, id
}

// observeResponsesTextUsageWithReason preserves the billing observer's
// fail-closed policy. Its additional result is a local diagnostic only.
func observeResponsesTextUsageWithReason(raw []byte, cfg GuardConfig) (ObservedUsage, string, responsesUsageRejection) {
	var response struct {
		ID                 string          `json:"id"`
		Model              string          `json:"model"`
		Status             string          `json:"status"`
		ServiceTier        json.RawMessage `json:"service_tier"`
		IncompleteDetails  json.RawMessage `json:"incomplete_details"`
		Background         bool            `json:"background"`
		PreviousResponseID string          `json:"previous_response_id"`
		Tools              []struct{}      `json:"tools"`
		Output             []struct {
			Type string `json:"type"`
		} `json:"output"`
		Usage json.RawMessage `json:"usage"`
	}
	var u *struct {
		Input        *int64          `json:"input_tokens"`
		Output       *int64          `json:"output_tokens"`
		Total        *int64          `json:"total_tokens"`
		InputDetails json.RawMessage `json:"input_tokens_details"`
		Details      *struct {
			Reasoning *int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
	if !decodeOfficialUsage(raw, &response) {
		return ObservedUsage{}, "", responsesUsageEnvelopeInvalid
	}
	if !matchesResponseModel(response.Model, cfg) || response.ID == "" {
		return ObservedUsage{}, "", responsesUsageIdentityInvalid
	}
	// An additional billing dimension has no price on the platform text
	// tariff. Preserve the existing observation contract for all other routes.
	platform := cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy
	if platform && !decodeClosedSingleImageJSON(response.Usage, &u) ||
		!platform && response.Usage != nil && !decodeOfficialUsage(response.Usage, &u) {
		if len(response.Usage) == 0 {
			return ObservedUsage{}, "", responsesUsageMissing
		}
		return ObservedUsage{}, "", responsesUsageSchemaInvalid
	}
	var cached *int64
	if u != nil && u.InputDetails != nil {
		var rejection responsesUsageRejection
		cached, rejection = responseCachedInput(u.InputDetails, platform)
		if rejection != "" {
			return ObservedUsage{}, "", rejection
		}
		if cfg.explicitNoCache && cached != nil && *cached != 0 {
			return ObservedUsage{}, "", responsesUsageCacheDetailsInvalid
		}
	}
	nativeContent := cfg.nativeBailianContentDigest != nil
	if nativeContent && !agent.ValidID(response.ID) {
		return ObservedUsage{}, "", responsesUsageIdentityInvalid
	}
	if response.Status != "completed" && response.Status != "incomplete" ||
		response.Background || response.PreviousResponseID != "" || !nativeContent && len(response.Tools) != 0 {
		return ObservedUsage{}, response.ID, responsesUsageScopeInvalid
	}
	if standardResponsesAdapter(cfg.Adapter) {
		var serviceTier string
		if json.Unmarshal(response.ServiceTier, &serviceTier) != nil || serviceTier != "default" {
			return ObservedUsage{}, response.ID, responsesUsageTierInvalid
		}
		if response.Status == "incomplete" {
			var details struct {
				Reason string `json:"reason"`
			}
			if !decodeOfficialUsage(response.IncompleteDetails, &details) || details.Reason != "max_output_tokens" {
				return ObservedUsage{}, response.ID, responsesUsageIncompleteInvalid
			}
		}
	}
	if !nativeContent {
		for _, item := range response.Output {
			if item.Type != "message" && item.Type != "reasoning" {
				// A conventional function-call proposal is invalid for this format,
				// but is not an executed hosted tool or extra billing dimension.
				// Preserve trusted token usage so the failed round still settles.
				if cfg.operation != aicapability.OperationCommerceGoalDecision || item.Type != "function_call" {
					return ObservedUsage{}, response.ID, responsesUsageOutputKindInvalid
				}
			}
		}
	}
	if platform {
		if !fixedMiniResponseEnvelope(raw) {
			return ObservedUsage{}, response.ID, responsesUsageEnvelopeInvalid
		}
		if u == nil {
			return ObservedUsage{}, response.ID, responsesUsageMissing
		}
		if u.Input == nil || *u.Input <= 0 || !observedCounter(cached, *u.Input) ||
			!cfg.platformProbeMetering && !cfg.ownedText && *cached > 0 && !cfg.platformCachedPrice {
			return ObservedUsage{}, response.ID, responsesUsagePlatformCountersInvalid
		}
	}
	outputLimit, totalLimit := int64(cfg.MaximumOutputTokens), int64(2<<30)
	if cfg.estimatedSettlement || cfg.platformProbeMetering || nativeContent || cfg.operation == aicapability.OperationCommerceGoalDecision {
		// A trusted counter larger than the requested output limit is an
		// execution anomaly. Preserve it for settlement and circuit breaking.
		outputLimit, totalLimit = 1<<30, 1<<31-1
	}
	if u == nil {
		return ObservedUsage{}, response.ID, responsesUsageMissing
	}
	if !observedCounter(u.Input, 1<<30) || !observedCounter(u.Output, outputLimit) ||
		!observedCounter(u.Total, totalLimit) ||
		u.Details != nil && u.Details.Reasoning != nil && !observedCounter(u.Details.Reasoning, *u.Output) ||
		nativeContent && cached != nil && !observedCounter(cached, *u.Input) {
		return ObservedUsage{}, response.ID, responsesUsageCountersInvalid
	}
	if *u.Input+*u.Output != *u.Total {
		return ObservedUsage{}, response.ID, responsesUsageTotalMismatch
	}
	billable := &aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceTextTotalsV1, Complete: true, InputText: *u.Input, OutputText: *u.Output}
	if platform && !cfg.platformProbeMetering {
		billable.MappingVersion = "openai-text-v1"
		billable.CachedInputText = *cached
	}
	return ObservedUsage{PromptTokens: int(*u.Input), CompletionTokens: int(*u.Output), TotalTokens: int(*u.Total), Known: true,
		BillableUsage: billable}, response.ID, ""
}
