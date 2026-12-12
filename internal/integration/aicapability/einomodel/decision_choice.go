package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

const openAIDecisionChoiceAdapter = aicapability.StoreRouteDecisionAdapter
const openAIDecisionChoiceURL = credential.OfficialOpenAIBaseURL + "/decisions"

// preparedOpenAIDecisionChoice is the private provider protocol seam for the
// future admitted invocation path. It never resolves credentials or transport.
type preparedOpenAIDecisionChoice struct {
	identity  aicapability.DecisionChoiceIdentity
	params    openai.DecisionNewParams
	wire      []byte
	inputHash string
}

func prepareOpenAIDecisionChoice(identity aicapability.DecisionChoiceIdentity) (preparedOpenAIDecisionChoice, error) {
	p := identity.Profile
	if p.AdapterKind != openAIDecisionChoiceAdapter || p.EndpointIdentityDigest != EndpointIdentityDigest(credential.OfficialOpenAIBaseURL) ||
		p.UsageMappingVersion != aicapability.DecisionChoiceUsageV1 || p.MaximumOutputBytes < 1 || p.MaximumOutputBytes > 1<<20 {
		return preparedOpenAIDecisionChoice{}, aicapability.ErrDecisionChoice
	}
	r := identity.Request
	choice := openai.DecisionNewParamsQuestionChoice{Name: openai.String(r.Name), Instructions: r.Instructions}
	for _, value := range r.Options {
		choice.Choices = append(choice.Choices, openai.DecisionNewParamsQuestionChoiceChoice{
			Value: openai.DecisionNewParamsQuestionChoiceChoiceValueUnion{OfString: openai.String(value)},
		})
	}
	params := openai.DecisionNewParams{
		Model: p.ModelID, Input: openai.DecisionNewParamsInputUnion{OfString: openai.String(r.Input)},
		Questions: []openai.DecisionNewParamsQuestionUnion{{OfChoice: &choice}},
	}
	wire, err := params.MarshalJSON()
	if err != nil {
		return preparedOpenAIDecisionChoice{}, aicapability.ErrDecisionChoice
	}
	digest, err := identity.InputDigest(http.MethodPost, openAIDecisionChoiceURL, wire)
	if err != nil {
		return preparedOpenAIDecisionChoice{}, err
	}
	// The caller may reuse its options slice after preparation.
	identity.Request.Options = slices.Clone(r.Options)
	return preparedOpenAIDecisionChoice{identity: identity, params: params, wire: wire, inputHash: digest}, nil
}

type storeRouteChoiceOutcome struct {
	Answer            aicapability.DecisionChoiceAnswer
	Usage             aicapability.BillableModelUsage
	UsageKnown        bool
	ReasoningTokens   int64
	TotalTokens       int64
	ProviderRequestID string
}

// run requires the caller's already governed transport. The protocol guard
// only checks the SDK wire, disabling redirects and implicit request replay.
func (p preparedOpenAIDecisionChoice) run(ctx context.Context, key string, transport http.RoundTripper) (storeRouteChoiceOutcome, error) {
	if ctx == nil || ctx.Err() != nil || key == "" || transport == nil || p.inputHash == "" {
		return storeRouteChoiceOutcome{}, ErrNotDispatched
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	service := openai.NewDecisionService(option.WithBaseURL(credential.OfficialOpenAIBaseURL),
		option.WithAPIKey(key), option.WithMaxRetries(0), option.WithHTTPClient(client),
		option.WithMiddleware(checkStoreRouteChoiceWire(openAIDecisionChoiceURL, p.wire, p.identity.Profile.MaximumOutputBytes)))
	var response *http.Response
	var raw []byte
	// The SDK's coercing JSON decoder is unsuitable for trusted billing counters.
	_, err := service.New(ctx, p.params, option.WithResponseInto(&response), option.WithResponseBodyInto(&raw))
	var requestID string
	if response != nil {
		requestID = response.Header.Get("X-Request-Id")
		if !validOpenAIRequestID(requestID) {
			requestID = ""
		}
	}
	if errors.Is(err, ErrNotDispatched) {
		return storeRouteChoiceOutcome{}, ErrNotDispatched
	}
	if err != nil || response == nil || response.StatusCode != http.StatusOK {
		return storeRouteChoiceOutcome{ProviderRequestID: requestID}, ErrOutcomeUnknown
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return storeRouteChoiceOutcome{ProviderRequestID: requestID}, ErrOutcomeUnknown
	}
	outcome, err := decodeOpenAIDecisionChoice(raw, p.identity)
	outcome.ProviderRequestID = requestID
	return outcome, err
}

func checkStoreRouteChoiceWire(endpoint string, wire []byte, maxResponseBytes int) option.Middleware {
	return func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != endpoint || req.Body == nil {
			return nil, ErrNotDispatched
		}
		body, err := io.ReadAll(io.LimitReader(req.Body, int64(len(wire))+1))
		_ = req.Body.Close()
		if err != nil || !bytes.Equal(body, wire) {
			return nil, ErrNotDispatched
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.GetBody = nil
		response, err := next(req)
		if errors.Is(err, ErrNotDispatched) {
			return nil, ErrNotDispatched
		}
		if err != nil || response == nil || response.Body == nil {
			return nil, ErrOutcomeUnknown
		}
		response.Body = http.MaxBytesReader(nil, response.Body, int64(maxResponseBytes))
		return response, nil
	}
}

func decodeOpenAIDecisionChoice(raw []byte, identity aicapability.DecisionChoiceIdentity) (storeRouteChoiceOutcome, error) {
	var envelope struct {
		Model   string          `json:"model"`
		Answers json.RawMessage `json:"answers"`
		Usage   json.RawMessage `json:"usage"`
	}
	if !decodeOfficialUsage(raw, &envelope) || envelope.Model != identity.Profile.ModelID {
		return storeRouteChoiceOutcome{}, ErrUsageUnknown
	}
	usage, reasoning, total, err := decodeOpenAIDecisionUsage(envelope.Usage)
	if err != nil {
		return storeRouteChoiceOutcome{}, err
	}
	outcome := storeRouteChoiceOutcome{Usage: usage, UsageKnown: true, ReasoningTokens: reasoning, TotalTokens: total}
	outcome.Answer, err = decodeOpenAIDecisionAnswer(envelope.Answers, identity.Request)
	return outcome, err
}

func decodeOpenAIDecisionAnswer(raw []byte, request aicapability.DecisionChoiceRequest) (aicapability.DecisionChoiceAnswer, error) {
	var answers []struct {
		Type          string   `json:"type"`
		Name          string   `json:"name"`
		Value         *string  `json:"choice"`
		Confidence    *float64 `json:"confidence"`
		Probabilities []struct {
			Value       string   `json:"value"`
			Probability *float64 `json:"probability"`
		} `json:"probabilities"`
	}
	if !decodeOfficialUsage(raw, &answers) || len(answers) != 1 || answers[0].Name != request.Name {
		return aicapability.DecisionChoiceAnswer{}, aicapability.ErrDecisionChoice
	}
	answer := answers[0]
	if answer.Type == "refusal" {
		return aicapability.DecisionChoiceAnswer{}, aicapability.ErrDecisionRefused
	}
	if answer.Type != "choice" || answer.Value == nil || !slices.Contains(request.Options, *answer.Value) ||
		!validDecisionProbability(answer.Confidence) || len(answer.Probabilities) != len(request.Options) {
		return aicapability.DecisionChoiceAnswer{}, aicapability.ErrDecisionChoice
	}
	seen := make(map[string]bool, len(answer.Probabilities))
	sum := 0.0
	for _, p := range answer.Probabilities {
		if seen[p.Value] || !slices.Contains(request.Options, p.Value) || !validDecisionProbability(p.Probability) {
			return aicapability.DecisionChoiceAnswer{}, aicapability.ErrDecisionChoice
		}
		seen[p.Value] = true
		sum += *p.Probability
	}
	// Permit rounding of the numeric distribution, independent of classification confidence.
	if math.Abs(sum-1) > 1e-6 {
		return aicapability.DecisionChoiceAnswer{}, aicapability.ErrDecisionChoice
	}
	return aicapability.DecisionChoiceAnswer{Name: answer.Name, Value: *answer.Value}, nil
}

func validDecisionProbability(p *float64) bool {
	return p != nil && *p >= 0 && *p <= 1
}

func decodeOpenAIDecisionUsage(raw []byte) (aicapability.BillableModelUsage, int64, int64, error) {
	var usage struct {
		Input        *int64 `json:"input_tokens"`
		Output       *int64 `json:"output_tokens"`
		Total        *int64 `json:"total_tokens"`
		InputDetails struct {
			Cached     *int64 `json:"cached_tokens"`
			CacheWrite *int64 `json:"cache_write_tokens"`
		} `json:"input_tokens_details"`
		OutputDetails struct {
			Reasoning *int64 `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
	if !decodeOfficialUsage(raw, &usage) || !observedCounter(usage.Input, 1<<30) ||
		!observedCounter(usage.Output, 1<<30) || !observedCounter(usage.Total, 2<<30) ||
		*usage.Input+*usage.Output != *usage.Total ||
		!observedCounter(usage.InputDetails.Cached, *usage.Input) ||
		!observedCounter(usage.InputDetails.CacheWrite, *usage.Input-*usage.InputDetails.Cached) ||
		!observedCounter(usage.OutputDetails.Reasoning, *usage.Output) {
		return aicapability.BillableModelUsage{}, 0, 0, ErrUsageUnknown
	}
	measured := aicapability.BillableModelUsage{
		MappingVersion: aicapability.DecisionChoiceUsageV1, Complete: true,
		InputText: *usage.Input, CachedInputText: *usage.InputDetails.Cached,
		CacheWriteInputText: *usage.InputDetails.CacheWrite, OutputText: *usage.Output,
	}
	return measured, *usage.OutputDetails.Reasoning, *usage.Total, nil
}
