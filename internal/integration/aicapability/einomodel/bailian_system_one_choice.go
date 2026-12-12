package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

type preparedBailianSystemOneChoice struct {
	identity  aicapability.DecisionChoiceIdentity
	baseURL   string
	wire      []byte
	inputHash string
}

func prepareBailianSystemOneChoice(identity aicapability.DecisionChoiceIdentity, baseURL string) (preparedBailianSystemOneChoice, error) {
	profile := identity.Profile
	if profile.AdapterKind != aicapability.BailianSystemOneChoiceAdapter || profile.AdapterPolicyVersion != aicapability.BailianSystemOneChoiceAdapter ||
		profile.MaximumPromptTokens > aicapability.BailianSystemOneMaxInput {
		return preparedBailianSystemOneChoice{}, aicapability.ErrDecisionChoice
	}
	// Each option label is the stable business choice ID. The existing intent
	// instructions define their meanings. No caller-supplied keys or assets
	// are accepted by the Workbench StoreRoute preparer.
	request := identity.Request
	criteria := make(map[string]string, len(request.Options))
	for _, value := range request.Options {
		criteria[value] = value
	}
	type question struct {
		Type         string            `json:"type"`
		Instructions string            `json:"instructions"`
		Criteria     map[string]string `json:"criteria"`
	}
	wire, err := json.Marshal(struct {
		Model     string              `json:"model"`
		State     string              `json:"state"`
		Questions map[string]question `json:"questions"`
	}{
		Model: profile.ModelID, State: request.Input,
		Questions: map[string]question{request.Name: {Type: "choice", Instructions: request.Instructions, Criteria: criteria}},
	})
	if err != nil {
		return preparedBailianSystemOneChoice{}, aicapability.ErrDecisionChoice
	}
	digest, err := identity.InputDigest(http.MethodPost, baseURL+"/systemone", wire)
	if err != nil {
		return preparedBailianSystemOneChoice{}, err
	}
	identity.Request.Options = slices.Clone(request.Options)
	return preparedBailianSystemOneChoice{identity: identity, baseURL: baseURL, wire: wire, inputHash: digest}, nil
}

func (p preparedBailianSystemOneChoice) run(ctx context.Context, key string, transport http.RoundTripper) (storeRouteChoiceOutcome, error) {
	if !dispatchContextActive(ctx) || key == "" || transport == nil || p.inputHash == "" {
		return storeRouteChoiceOutcome{}, ErrNotDispatched
	}
	client := openai.NewClient(option.WithBaseURL(p.baseURL+"/"), option.WithAPIKey(key), option.WithMaxRetries(0),
		option.WithHTTPClient(&http.Client{
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}), option.WithMiddleware(checkStoreRouteChoiceWire(p.baseURL+"/systemone", p.wire, p.identity.Profile.MaximumOutputBytes)))
	var response *http.Response
	var raw []byte
	err := client.Post(ctx, "systemone", nil, nil, option.WithRequestBody("application/json", p.wire),
		option.WithResponseInto(&response), option.WithResponseBodyInto(&raw))
	if errors.Is(err, ErrNotDispatched) {
		return storeRouteChoiceOutcome{}, ErrNotDispatched
	}
	if err != nil || response == nil || response.StatusCode != http.StatusOK {
		return storeRouteChoiceOutcome{}, ErrOutcomeUnknown
	}
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		return storeRouteChoiceOutcome{}, ErrOutcomeUnknown
	}
	return decodeBailianSystemOneChoice(raw, p.identity)
}

func decodeBailianSystemOneChoice(raw []byte, identity aicapability.DecisionChoiceIdentity) (storeRouteChoiceOutcome, error) {
	var envelope struct {
		Model     string          `json:"model"`
		RequestID string          `json:"request_id"`
		Usage     json.RawMessage `json:"usage"`
		Answers   json.RawMessage `json:"answers"`
	}
	if !decodeOfficialUsage(raw, &envelope) || envelope.Model != identity.Profile.ModelID ||
		!validSystemOneRequestID(envelope.RequestID) {
		return storeRouteChoiceOutcome{}, ErrUsageUnknown
	}
	outcome := storeRouteChoiceOutcome{ProviderRequestID: envelope.RequestID}
	var usage map[string]*int64
	if !decodeOfficialUsage(envelope.Usage, &usage) || len(usage) != 1 ||
		!observedCounter(usage["input_tokens"], identity.Profile.MaximumPromptTokens) {
		return outcome, ErrUsageUnknown
	}
	outcome.TotalTokens = *usage["input_tokens"]
	outcome.Usage = aicapability.BillableModelUsage{
		MappingVersion: aicapability.BailianSystemOneChoiceUsageV1, Complete: true, InputText: outcome.TotalTokens,
	}
	outcome.UsageKnown = true

	var answers map[string]struct {
		Type   string `json:"type"`
		Choice string `json:"choice"`
	}
	name := identity.Request.Name
	if !decodeOfficialUsage(envelope.Answers, &answers) || len(answers) != 1 ||
		answers[name].Type != "choice" || !slices.Contains(identity.Request.Options, answers[name].Choice) {
		return outcome, aicapability.ErrDecisionChoice
	}
	outcome.Answer = aicapability.DecisionChoiceAnswer{Name: name, Value: answers[name].Choice}
	return outcome, nil
}

func validSystemOneRequestID(id string) bool {
	return len(id) > 0 && len(id) <= 128 && !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '_' || r == '-')
	})
}
