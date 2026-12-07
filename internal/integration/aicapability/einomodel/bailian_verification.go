package einomodel

import (
	"context"
	"net/http"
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
)

type BailianVerificationObservation struct {
	Sent, Passed, UsageKnown  bool
	InputTokens, OutputTokens int
	RequestID                 string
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
	response, result := runBailianVerification(ctx, endpoint, key, policy, system, prompt, limit, false, transport, gate)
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
		BailianShortTaskNormalCap, true, transport, gate)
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

func runBailianVerification(ctx context.Context, endpoint, key, policy, system, prompt string, limit int, productPlanning bool,
	transport http.RoundTripper, gate func(context.Context) error) (*responses.Response, BailianVerificationObservation) {
	if strings.TrimSpace(key) == "" {
		return nil, BailianVerificationObservation{}
	}
	cfg := ComponentConfig{Adapter: AdapterBailianResponses, ProviderID: credential.BailianResponsesProvider,
		AdapterPolicyVersion: policy, Endpoint: endpoint, APIKey: key,
		ModelID: credential.BailianResponsesModel, MaximumOutputTokens: limit, ProductPlanning: productPlanning}
	guard, err := NewGuardedClient(GuardConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, AdapterPolicyVersion: cfg.AdapterPolicyVersion,
		BillingUsageVersion: aicapability.ReferenceTextTotalsV1, Endpoint: endpoint, ModelID: cfg.ModelID,
		MaximumOutputTokens: limit, MaximumRequestBytes: 512, MaximumResponseBytes: 32 << 10, Timeout: 10 * time.Second,
		ProductPlanning: productPlanning}, transport, gate)
	if err != nil {
		return nil, BailianVerificationObservation{}
	}
	response, err := newResponsesTextComponent(cfg, guard).respond(ctx, system, prompt)
	usage := guard.Usage()
	result := BailianVerificationObservation{Sent: guard.NetworkSends() == 1}
	if id := guard.ProviderRequestID(); len(id) <= 128 && !strings.ContainsAny(id, "\r\n\t") {
		result.RequestID = id
	}
	if err != nil || !usage.Known || usage.PromptTokens < 1 || usage.PromptTokens > BailianVerificationInputBound || usage.CompletionTokens < 1 {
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
