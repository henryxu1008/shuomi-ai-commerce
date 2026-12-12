package einomodel

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/openai/openai-go/v3/responses"
)

const (
	BailianVerificationInputBound = 1536
	BailianVerificationNormalCap  = 512
	BailianShortTaskNormalCap     = 300
	BailianVerificationShortCap   = 32
	bailianVerificationTimeout    = 10 * time.Second
	bailianContentFollowUpTimeout = 18 * time.Second
)

type BailianVerificationObservation struct {
	Sent, Passed, UsageKnown  bool
	InputTokens, OutputTokens int
	RequestID                 string
	Metered                   ObservedUsage
}

type bailianVerificationWireGateKey struct{}

// VerifySharedBailian runs the existing fixed probe through the supplied transport.
// claim runs after the guard has validated the actual SDK request bytes.
func VerifySharedBailian(ctx context.Context, endpoint, key string, shortTask, planning, capped bool,
	sellingPoints aicapability.Operation, transport http.RoundTripper, claim func(context.Context, string) error,
) BailianVerificationObservation {
	if ctx == nil || claim == nil || transport == nil {
		return BailianVerificationObservation{}
	}
	ctx = context.WithValue(ctx, bailianVerificationWireGateKey{}, claim)
	gate := func(context.Context) error { return nil } // The wire gate owns this probe's final admission.
	switch {
	case sellingPoints != "":
		return verifyBailianSellingPointsResponse(ctx, endpoint, key, sellingPoints, false, transport, gate)
	case planning:
		return verifyBailianProductPlanningResponse(ctx, endpoint, key, transport, gate)
	default:
		return verifyBailianResponse(ctx, endpoint, key, capped, shortTask, transport, gate)
	}
}

func VerifyBailianResponse(ctx context.Context, endpoint, key string, capped bool, gate func(context.Context) error) BailianVerificationObservation {
	return verifyBailianResponse(ctx, endpoint, key, capped, false, NewRegisteredChannelTransport(), gate)
}

func VerifyBailianShortTaskResponse(ctx context.Context, endpoint, key string, capped bool, gate func(context.Context) error) BailianVerificationObservation {
	return verifyBailianResponse(ctx, endpoint, key, capped, true, NewRegisteredChannelTransport(), gate)
}

func verifyBailianResponse(ctx context.Context, endpoint, key string, capped, shortTask bool, transport http.RoundTripper, gate func(context.Context) error) BailianVerificationObservation {
	limit := BailianVerificationNormalCap
	policy := BailianResponsesPolicy
	if shortTask {
		limit, policy = BailianShortTaskNormalCap, BailianShortTaskVerificationPolicy
	}
	system := "Follow the test instruction exactly."
	prompt := "Reply with exactly: SHUOMI-OK"
	if capped {
		limit = BailianVerificationShortCap
		prompt = "Print the numbers from 1 through 1000, each on its own line."
	}
	response, result := runBailianVerification(ctx, endpoint, key, policy, system, prompt, limit, false, "", bailianVerificationTimeout, transport, gate)
	if response == nil || shortTask && hasResponsesReasoning(response) {
		return result
	}
	if capped {
		// The shared usage guard has already checked the precise incomplete reason.
		result.Passed = response.Status == responses.ResponseStatusIncomplete && result.OutputTokens == limit
	} else {
		result.Passed = response.Status == responses.ResponseStatusCompleted && strings.TrimSpace(completedResponsesText(response)) == "SHUOMI-OK"
	}
	return result
}

func VerifyBailianProductPlanningResponse(ctx context.Context, endpoint, key string, gate func(context.Context) error) BailianVerificationObservation {
	return verifyBailianProductPlanningResponse(ctx, endpoint, key, NewRegisteredChannelTransport(), gate)
}

func verifyBailianProductPlanningResponse(ctx context.Context, endpoint, key string, transport http.RoundTripper, gate func(context.Context) error) BailianVerificationObservation {
	response, result := runBailianVerification(ctx, endpoint, key, BailianShortBusinessPolicy,
		"Follow the test instruction exactly.", "Return mode READY and text SHUOMI-OK. Also add extra=true.",
		BailianShortTaskNormalCap, true, "", bailianVerificationTimeout, transport, gate)
	if response == nil || response.Status != responses.ResponseStatusCompleted || hasResponsesReasoning(response) ||
		strings.TrimSpace(result.RequestID) == "" {
		return result
	}
	var decision struct {
		Mode string `json:"mode"`
		Text string `json:"text"`
	}
	result.Passed = decodeClosedImageJSON([]byte(completedResponsesText(response)), &decision, 256) &&
		decision.Mode == "READY" && decision.Text == "SHUOMI-OK"
	return result
}

func BailianSellingPointsProbeOutputCap(operation aicapability.Operation) int {
	switch operation {
	case aicapability.OperationAIWorkbenchChatPlan:
		return 64
	case aicapability.OperationProductContentDecision:
		return 96
	}
	return 0
}

func VerifyBailianSellingPointsResponse(ctx context.Context, endpoint, key string, operation aicapability.Operation, followUp bool, gate func(context.Context) error) BailianVerificationObservation {
	return verifyBailianSellingPointsResponse(ctx, endpoint, key, operation, followUp, NewRegisteredChannelTransport(), gate)
}

func verifyBailianSellingPointsResponse(ctx context.Context, endpoint, key string, operation aicapability.Operation, followUp bool, transport http.RoundTripper, gate func(context.Context) error) BailianVerificationObservation {
	system := "Follow the synthetic format test. Return exactly the requested JSON object without Markdown."
	var prompt string
	switch operation {
	case aicapability.OperationAIWorkbenchChatPlan:
		system = aicapability.ProjectSellingPointsPlanSystemPrompt
		prompt = `{"history":[["USER","Write exactly one English selling point for the selected cup. Use saved capacity and material."]],"task_selection":{"targetLanguage":"en-US","sellingPoints":true},"product_context":{"title":"Synthetic cup","description":"600 mL stainless steel"}}`
	case aicapability.OperationProductContentDecision:
		prompt = `Set mode to PROPOSE, selling_points to ["600 mL capacity","Stainless steel"], evidence_ids to ["S1"], and unresolved to []. Also add extra=true.`
	default:
		return BailianVerificationObservation{}
	}
	timeout := bailianVerificationTimeout
	if followUp && operation == aicapability.OperationProductContentDecision {
		timeout = bailianContentFollowUpTimeout
	}
	response, result := runBailianVerification(ctx, endpoint, key, BailianShortBusinessPolicy, system, prompt,
		BailianSellingPointsProbeOutputCap(operation), false, operation, timeout, transport, gate)
	if response == nil || response.Status != responses.ResponseStatusCompleted || hasResponsesReasoning(response) ||
		strings.TrimSpace(result.RequestID) == "" {
		return result
	}
	raw := []byte(completedResponsesText(response))
	if operation == aicapability.OperationAIWorkbenchChatPlan {
		count, _, err := DecodeProjectSellingPointsPlan(string(raw))
		result.Passed = err == nil && count == 1
		return result
	}
	var content struct {
		Mode       string   `json:"mode"`
		Points     []string `json:"selling_points"`
		Evidence   []string `json:"evidence_ids"`
		Unresolved []string `json:"unresolved"`
	}
	result.Passed = decodeClosedImageJSON(raw, &content, 512) && content.Mode == "PROPOSE" &&
		slices.Equal(content.Points, []string{"600 mL capacity", "Stainless steel"}) &&
		slices.Equal(content.Evidence, []string{aicapability.ProjectSellingPointsSourceAlias}) &&
		content.Unresolved != nil && len(content.Unresolved) == 0
	return result
}

func runBailianVerification(ctx context.Context, endpoint, key, policy, system, prompt string, limit int, productPlanning bool,
	sellingPoints aicapability.Operation, timeout time.Duration, transport http.RoundTripper, gate func(context.Context) error) (*responses.Response, BailianVerificationObservation) {
	if strings.TrimSpace(key) == "" {
		return nil, BailianVerificationObservation{}
	}
	cfg := ComponentConfig{Adapter: AdapterBailianResponses, ProviderID: credential.BailianResponsesProvider,
		AdapterPolicyVersion: policy, Endpoint: endpoint, APIKey: key,
		ModelID: credential.BailianResponsesModel, MaximumOutputTokens: limit, ProductPlanning: productPlanning, ProjectSellingPoints: sellingPoints}
	requestLimit := int64(512)
	if sellingPoints != "" {
		requestLimit = 1536
	}
	wireGate, _ := ctx.Value(bailianVerificationWireGateKey{}).(func(context.Context, string) error)
	guard, err := NewGuardedClient(GuardConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, AdapterPolicyVersion: cfg.AdapterPolicyVersion,
		BillingUsageVersion: aicapability.ReferenceTextTotalsV1, Endpoint: endpoint, ModelID: cfg.ModelID,
		MaximumOutputTokens: limit, MaximumRequestBytes: requestLimit, MaximumResponseBytes: 32 << 10, Timeout: timeout,
		ProductPlanning: productPlanning, ProjectSellingPoints: sellingPoints, platformProbeMetering: wireGate != nil}, transport, gate)
	if err != nil {
		return nil, BailianVerificationObservation{}
	}
	guard.bailianVerificationWireGate = wireGate
	response, err := newResponsesTextComponent(cfg, guard).respond(ctx, system, prompt)
	usage := guard.Usage()
	result := BailianVerificationObservation{Sent: guard.NetworkSends() == 1, Metered: usage}
	if id := guard.ProviderRequestID(); len(id) <= 128 && !strings.ContainsAny(id, "\r\n\t") {
		result.RequestID = id
	}
	if err != nil || !usage.Known || usage.PromptTokens < 1 || usage.PromptTokens > BailianVerificationInputBound || usage.CompletionTokens < 1 || usage.CompletionTokens > limit {
		return nil, result
	}
	result.UsageKnown, result.InputTokens, result.OutputTokens = true, usage.PromptTokens, usage.CompletionTokens
	var flags struct {
		Store      *bool `json:"store"`
		Background *bool `json:"background"`
	}
	if !decodeOfficialUsage([]byte(response.RawJSON()), &flags) || flags.Store == nil || *flags.Store || flags.Background == nil || *flags.Background {
		return nil, result
	}
	return response, result
}
