package einomodel

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

const decisionChoiceUsageFixture = `{"input_tokens":120,"input_tokens_details":{"cached_tokens":10,"cache_write_tokens":20},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":5},"total_tokens":126}`
const decisionChoiceAnswerFixture = `{"type":"choice","name":"intent","choice":"PRODUCT_TASK","confidence":0.8,"probabilities":[{"value":"PRODUCT_TASK","probability":0.8},{"value":"CLARIFY","probability":0.2}]}`

func decisionChoiceIdentity() aicapability.DecisionChoiceIdentity {
	return aicapability.DecisionChoiceIdentity{
		OrganizationID: "org", ActorID: "actor", MemberID: "member", InvocationID: "invocation",
		Capability: aicapability.CapabilityDecision, Operation: aicapability.OperationAIWorkbenchStoreRoute,
		Profile: aicapability.ModelProfile{
			ModelID: "gpt-6-luna", AdapterKind: openAIDecisionChoiceAdapter,
			EndpointIdentityDigest: EndpointIdentityDigest("https://api.openai.com/v1"),
			AdapterPolicyVersion:   "test-policy", PromptVersion: "test-prompt", OutputSchemaVersion: "test-schema",
			UsageMappingVersion: aicapability.DecisionChoiceUsageV1, MaximumOutputBytes: 4096,
		},
		Request: aicapability.DecisionChoiceRequest{
			Input: "Only this question <商品>?", Name: "intent", Instructions: "Classify the current question.",
			Options: []string{"PRODUCT_TASK", "CLARIFY"},
		},
	}
}

func TestDecisionChoiceWireAndIdentity(t *testing.T) {
	identity := decisionChoiceIdentity()
	prepared, err := prepareOpenAIDecisionChoice(identity)
	require.NoError(t, err)
	changed := identity
	changed.MemberID = "different"
	other, err := prepareOpenAIDecisionChoice(changed)
	require.NoError(t, err)
	require.NotEqual(t, prepared.inputHash, other.inputHash)
	changed = identity
	changed.Profile.PromptVersion = "different"
	other, err = prepareOpenAIDecisionChoice(changed)
	require.NoError(t, err)
	require.NotEqual(t, prepared.inputHash, other.inputHash)

	called := 0
	transport := managedFixtureTransport(func(req *http.Request) (*http.Response, error) {
		called++
		require.Equal(t, "https://api.openai.com/v1/decisions", req.URL.String())
		require.Equal(t, http.MethodPost, req.Method)
		require.Equal(t, "Bearer test", req.Header.Get("Authorization"))
		raw, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		body, err := prepared.params.MarshalJSON()
		require.NoError(t, err)
		require.Equal(t, body, raw)
		require.JSONEq(t, `{"model":"gpt-6-luna","input":"Only this question <商品>?","questions":[{"type":"choice","name":"intent","instructions":"Classify the current question.","choices":[{"value":"PRODUCT_TASK"},{"value":"CLARIFY"}]}]}`, string(raw))
		headers := http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"req_choice"}}
		return &http.Response{StatusCode: http.StatusOK, Header: headers, Body: io.NopCloser(strings.NewReader(decisionChoiceResponse(decisionChoiceAnswerFixture, decisionChoiceUsageFixture)))}, nil
	})
	outcome, err := prepared.run(t.Context(), "test", transport)
	require.NoError(t, err)
	require.Equal(t, 1, called)
	require.Equal(t, "req_choice", outcome.ProviderRequestID)
	require.Equal(t, "PRODUCT_TASK", outcome.Answer.Value)
	require.True(t, outcome.UsageKnown)
	require.EqualValues(t, 120, outcome.Usage.InputText)
	require.EqualValues(t, 10, outcome.Usage.CachedInputText)
	require.EqualValues(t, 20, outcome.Usage.CacheWriteInputText)
	require.EqualValues(t, 6, outcome.Usage.OutputText)
	require.EqualValues(t, 5, outcome.ReasoningTokens)
	require.EqualValues(t, 126, outcome.TotalTokens)

	_, err = prepared.run(context.Background(), "test", nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	_, err = prepared.run(t.Context(), "test", managedFixtureTransport(func(*http.Request) (*http.Response, error) {
		return nil, ErrNotDispatched
	}))
	require.ErrorIs(t, err, ErrNotDispatched)
	require.NotErrorIs(t, err, ErrOutcomeUnknown)

	tampered := prepared
	tampered.params.Model = "other-model"
	_, err = tampered.run(t.Context(), "test", transport)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Equal(t, 1, called, "a changed SDK payload never reaches the caller's transport")
}

func TestDecisionChoiceRetainsRequestIDWhenResponseIsUnusable(t *testing.T) {
	identity := decisionChoiceIdentity()
	prepared, err := prepareOpenAIDecisionChoice(identity)
	require.NoError(t, err)
	cases := []struct {
		name, contentType string
		body              io.Reader
	}{
		{"non JSON media type", "text/plain", strings.NewReader(decisionChoiceResponse(decisionChoiceAnswerFixture, decisionChoiceUsageFixture))},
		{"oversized body", "application/json", strings.NewReader(strings.Repeat(" ", identity.Profile.MaximumOutputBytes+1))},
		{"body read error", "application/json", iotest.ErrReader(io.ErrUnexpectedEOF)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := managedFixtureTransport(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {tc.contentType}, "X-Request-Id": {"req_unusable"}},
					Body: io.NopCloser(tc.body),
				}, nil
			})
			outcome, err := prepared.run(t.Context(), "test", transport)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, openAIDecisionChoiceOutcome{ProviderRequestID: "req_unusable"}, outcome)
			require.Equal(t, 1, calls)
		})
	}
}

func TestDecisionChoiceSeparatesUsageAndAnswer(t *testing.T) {
	identity := decisionChoiceIdentity()
	invalidAnswers := map[string]string{
		"refusal":                   `{"type":"refusal","name":"intent"}`,
		"unknown choice":            strings.Replace(decisionChoiceAnswerFixture, `"choice":"PRODUCT_TASK"`, `"choice":"OTHER"`, 1),
		"wrong question":            strings.Replace(decisionChoiceAnswerFixture, `"name":"intent"`, `"name":"other"`, 1),
		"confidence is not numeric": strings.Replace(decisionChoiceAnswerFixture, `"confidence":0.8`, `"confidence":"0.8"`, 1),
		"repeated value":            strings.Replace(decisionChoiceAnswerFixture, `"value":"CLARIFY"`, `"value":"PRODUCT_TASK"`, 1),
		"missing confidence":        strings.Replace(decisionChoiceAnswerFixture, `"confidence":0.8,`, "", 1),
	}
	for name, invalid := range invalidAnswers {
		t.Run(name, func(t *testing.T) {
			got, err := decodeOpenAIDecisionChoice([]byte(decisionChoiceResponse(invalid, decisionChoiceUsageFixture)), identity)
			require.Error(t, err)
			require.Zero(t, got.Answer)
			require.True(t, got.UsageKnown)
			require.EqualValues(t, 6, got.Usage.OutputText)
		})
	}

	changes := [][2]string{
		{`,"cache_write_tokens":20`, ""},
		{`"cache_write_tokens":20`, `"cache_write_tokens":null`},
		{`"cache_write_tokens":20`, `"cache_write_tokens":"20"`},
		{`"cache_write_tokens":20`, `"cache_write_tokens":20.0`},
		{`"cache_write_tokens":20`, `"cache_write_tokens":true`},
		{`"cache_write_tokens":20`, `"cache_write_tokens":20,"cache_write_tokens":0`},
		{`"cache_write_tokens":20`, `"cache_write_tokens":111`},
		{`"reasoning_tokens":5`, `"reasoning_tokens":7`},
		{`"total_tokens":126`, `"total_tokens":127`},
	}
	for _, tc := range changes {
		t.Run(tc[1], func(t *testing.T) {
			usage := strings.Replace(decisionChoiceUsageFixture, tc[0], tc[1], 1)
			got, err := decodeOpenAIDecisionChoice([]byte(decisionChoiceResponse(decisionChoiceAnswerFixture, usage)), identity)
			require.ErrorIs(t, err, ErrUsageUnknown)
			require.Zero(t, got)
		})
	}
}

func decisionChoiceResponse(answer, usage string) string {
	return `{"model":"gpt-6-luna","answers":[` + answer + `],"usage":` + usage + "}"
}
