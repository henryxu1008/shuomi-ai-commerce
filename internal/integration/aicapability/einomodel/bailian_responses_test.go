package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestBailianResponsesBoundedWireAndUsage(t *testing.T) {
	const endpoint = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const wire = `{"model":"qwen4-max","input":"prompt","instructions":"system","reasoning":{"effort":"medium"},"max_output_tokens":32,"store":false,"background":false}`
	cfg := GuardConfig{Adapter: "bailian-responses", Endpoint: endpoint, ProviderID: "bailian", ModelID: "qwen4-max",
		AdapterPolicyVersion: "bailian-responses-medium-v1", BillingUsageVersion: aicapability.ReferenceTextTotalsV1,
		MaximumOutputTokens: 32, MaximumRequestBytes: 8192, MaximumResponseBytes: 8192, Timeout: time.Second}
	for _, tc := range []struct {
		name      string
		status    int
		fields    string
		wantSends int
		used      bool
	}{
		{"completed", 200, `"status":"completed","service_tier":"default","usage":{"input_tokens":103,"output_tokens":22,"total_tokens":125,"output_tokens_details":{"reasoning_tokens":14}}`, 1, true},
		{"output cap", 200, `"status":"incomplete","service_tier":"default","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120,"output_tokens_details":{"reasoning_tokens":32}}`, 1, true},
		{"too many tokens", 200, `"status":"completed","service_tier":"default","usage":{"input_tokens":88,"output_tokens":33,"total_tokens":121}`, 1, false},
		{"wrong tier", 200, `"status":"completed","service_tier":"priority","usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120}`, 1, false},
		{"wrong stop", 200, `"status":"incomplete","service_tier":"default","incomplete_details":{"reason":"content_filter"},"usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120}`, 1, false},
		{"missing usage", 200, `"status":"completed","service_tier":"default","usage":{"input_tokens":88,"output_tokens":32}`, 1, false},
		{"403", 403, `"error":{"code":"PERMISSION_DENIED"}`, 1, false},
		{"wrong host header", 200, `"status":"completed"`, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"fixture","model":"qwen4-max",%s}`, tc.fields)))}, nil
			})
			guard, err := NewGuardedClient(cfg, transport, func(context.Context) error { return nil })
			require.NoError(t, err)
			request, err := http.NewRequest(http.MethodPost, endpoint+"/responses", strings.NewReader(wire))
			require.NoError(t, err)
			if tc.wantSends == 0 {
				request.Host = "wrong.example"
			}
			resp, _ := guard.Client.Do(request)
			if resp != nil {
				resp.Body.Close()
			}
			require.Equal(t, tc.wantSends, guard.NetworkSends())
			require.Equal(t, tc.used, guard.Usage().Known)
			if tc.used {
				require.EqualValues(t, guard.Usage().CompletionTokens, guard.Usage().BillableUsage.OutputText)
			}
		})
	}
}

func TestBailianShortTaskVerificationCannotQualifyABusinessRoute(t *testing.T) {
	p := testTextProfile("https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1")
	p.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
	p.ModelID, p.ProviderID = credential.BailianResponsesModel, credential.BailianResponsesProvider
	p.AdapterKind, p.AdapterPolicyVersion = string(AdapterBailianResponses), BailianShortTaskVerificationPolicy
	p.UsageMappingVersion = aicapability.ReferenceTextTotalsV1
	operation := aicapability.OperationAIWorkbenchChatPlan
	require.NoError(t, p.ValidateShape())
	require.False(t, ValidRouteShape(p, operation))
	require.False(t, ValidRouteProfile(p, operation))
}

func TestBailianProjectPlanWireRequiresTheFixedOutputFormat(t *testing.T) {
	const base = `{"model":"qwen4-max","input":"prompt","instructions":"system","reasoning":{"effort":"none"},"max_output_tokens":32,"store":false,"background":false`
	const format = aicapability.BailianProjectPlanTextFormat
	request := func(text string) string { return base + `,"text":` + text + "}" }
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 32,
		AdapterPolicyVersion: BailianProjectPlanPilotPolicy}
	require.True(t, validResponsesTextWire([]byte(request(format)), cfg))
	for name, body := range map[string]string{
		"missing":    base + "}",
		"json mode":  request(`{"format":{"type":"json_object"}}`),
		"non-strict": request(strings.Replace(format, `"strict":true`, `"strict":false`, 1)),
		"changed":    request(strings.Replace(format, `"maxItems":2`, `"maxItems":3`, 1)),
		"duplicate":  request(strings.Replace(format, `"strict":true`, `"strict":true,"strict":true`, 1)),
	} {
		t.Run(name, func(t *testing.T) {
			require.False(t, validResponsesTextWire([]byte(body), cfg))
		})
	}
	cfg.AdapterPolicyVersion = BailianDescriptionPilotPolicy
	require.False(t, validResponsesTextWire([]byte(request(format)), cfg))
}

func TestBailianOptionalProjectPlanWireAllowsOrdinaryStageRange(t *testing.T) {
	const policy = aicapability.BailianOptionalProjectPlanPolicy
	const base = `{"model":"qwen4-max","input":"goal","instructions":"plan","reasoning":{"effort":"none"},"max_output_tokens":1024,"store":false,"background":false`
	format := strings.Replace(aicapability.BailianProjectPlanTextFormat, `"minItems":2,"maxItems":2`, `"minItems":1,"maxItems":10`, 1)
	request := func(text string) []byte { return []byte(base + `,"text":` + text + "}") }
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 1024, AdapterPolicyVersion: policy}
	require.True(t, validResponsesTextWire(request(format), cfg))
	require.False(t, validResponsesTextWire(request(aicapability.BailianProjectPlanTextFormat), cfg))
	require.False(t, IsBailianPilotPolicy(policy))
}

func TestBailianProjectStepWireRequiresTheDecisionSchema(t *testing.T) {
	const policy = aicapability.BailianProjectStepStructuredPolicy
	const format = aicapability.BailianPlanningDecisionTextFormat
	const base = `{"model":"qwen4-max","input":"project","instructions":"plan","reasoning":{"effort":"none"},"max_output_tokens":400,"store":false,"background":false`
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", AdapterPolicyVersion: policy, MaximumOutputTokens: 400}
	valid := base + `,"text":` + format + "}"
	require.True(t, validResponsesTextWire([]byte(valid), cfg))
	require.False(t, validResponsesTextWire([]byte(base+"}"), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(valid, format, aicapability.BailianProjectPlanTextFormat, 1)), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(valid, `"none"`, `"medium"`, 1)), cfg))
	cfg.AdapterPolicyVersion = BailianShortBusinessPolicy
	require.False(t, validResponsesTextWire([]byte(valid), cfg))
}

func TestBailianProjectSellingPointsWireKeepsMediumReasoning(t *testing.T) {
	const wire = `{"model":"qwen4-max","input":"project facts","instructions":"plan selling points","reasoning":{"effort":"medium"},"max_output_tokens":500,"store":false,"background":false,"text":` +
		aicapability.BailianProjectSellingPointsTextFormat + "}"
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 500,
		AdapterPolicyVersion: aicapability.BailianProjectSellingPointsPolicy}
	require.True(t, validResponsesTextWire([]byte(wire), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(wire, `"medium"`, `"none"`, 1)), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(wire, aicapability.BailianProjectSellingPointsTextFormat,
		aicapability.BailianSkillAuthoringJSONFormat, 1)), cfg))
}

func TestBailianProjectSellingPointsNonThinkingWire(t *testing.T) {
	const wire = `{"model":"qwen4-max","input":"project facts","instructions":"plan selling points","reasoning":{"effort":"none"},"max_output_tokens":500,"store":false,"background":false,"text":` +
		aicapability.BailianProjectSellingPointsTextFormat + "}"
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 500,
		AdapterPolicyVersion: aicapability.BailianProjectSellingPointsNonThinkingPolicy}
	require.True(t, validResponsesTextWire([]byte(wire), cfg))
	for _, invalid := range []string{
		strings.Replace(wire, `"none"`, `"medium"`, 1),
		strings.Replace(wire, `"max_output_tokens":500`, `"max_output_tokens":501`, 1),
		strings.Replace(wire, aicapability.BailianProjectSellingPointsTextFormat, aicapability.BailianSkillAuthoringJSONFormat, 1),
	} {
		require.False(t, validResponsesTextWire([]byte(invalid), cfg))
	}
}

func TestBailianBoundedContentVerificationUsesTheExistingResponsesWire(t *testing.T) {
	const policy = BailianContentVerificationPolicy
	const outputBudget = 2910
	request := responsesTextRequest(ComponentConfig{
		Adapter: AdapterBailianResponses, ModelID: credential.BailianResponsesModel,
		AdapterPolicyVersion: policy, MaximumOutputTokens: outputBudget,
	}, "Return the requested content fields as JSON", "Synthetic product facts")
	wire, err := request.MarshalJSON()
	require.NoError(t, err)
	require.Contains(t, string(wire), `"effort":"none"`)
	require.NotContains(t, string(wire), `"text":`)
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: credential.BailianResponsesModel,
		AdapterPolicyVersion: policy, MaximumOutputTokens: outputBudget}
	require.True(t, validResponsesTextWire(wire, cfg))
	for _, invalid := range []string{
		strings.Replace(string(wire), `"none"`, `"medium"`, 1),
		strings.Replace(string(wire), `"max_output_tokens":2910`, `"max_output_tokens":2911`, 1),
		strings.TrimSuffix(string(wire), "}") + `,"text":{"format":{"type":"json_object"}}}`,
	} {
		require.False(t, validResponsesTextWire([]byte(invalid), cfg))
	}
}

func TestBailianSkillAuthoringWireRequiresJSONObject(t *testing.T) {
	const wire = `{"model":"qwen4-max","input":"draft requirements","instructions":"Return JSON only","reasoning":{"effort":"none"},"max_output_tokens":2048,"store":false,"background":false,"text":{"format":{"type":"json_object"}}}`
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 2048,
		AdapterPolicyVersion: aicapability.BailianSkillAuthoringJSONPolicy}
	require.True(t, validResponsesTextWire([]byte(wire), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(wire, `,"text":{"format":{"type":"json_object"}}`, "", 1)), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(wire, "Return JSON only", "Draft rules", 1)), cfg))
	require.False(t, validResponsesTextWire([]byte(strings.Replace(wire, "json_object", "text", 1)), cfg))
	cfg.AdapterPolicyVersion = BailianShortBusinessPolicy
	require.False(t, validResponsesTextWire([]byte(wire), cfg))
}

func TestBailianSingleSourceSellingPointsWireOnlyAcceptsTheFixedAlias(t *testing.T) {
	const policy = aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy
	format := aicapability.BailianSellingPointsFormat(policy)
	var result struct {
		Format struct {
			Schema struct {
				Properties map[string]json.RawMessage
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(format), &result))
	require.JSONEq(t, `{"type":"array","items":{"type":"string","enum":["S1"]},"maxItems":1}`, string(result.Format.Schema.Properties["evidence_ids"]))

	const prefix = `{"model":"qwen4-max","input":"project facts","instructions":"plan selling points","reasoning":{"effort":"none"},"max_output_tokens":500,"store":false,"background":false,"text":`
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 500, AdapterPolicyVersion: policy}
	require.True(t, validResponsesTextWire([]byte(prefix+format+"}"), cfg))
	legacy := aicapability.BailianSellingPointsFormat(aicapability.BailianProjectTwoShortSellingPointsPolicy)
	require.False(t, validResponsesTextWire([]byte(prefix+legacy+"}"), cfg))
}

func TestBailianResponsesExecutorSettlesFinalUsageOnce(t *testing.T) {
	const endpoint = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const sample = `{"id":"fixture","model":"qwen4-max","service_tier":"default",%s}`
	const success = `"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fixture"}]}],"usage":{"input_tokens":103,"output_tokens":22,"total_tokens":125`
	const noThinking = BailianDescriptionPilotPolicy
	const projectPlan = BailianProjectPlanPilotPolicy
	const projectStep = aicapability.BailianProjectStepStructuredPolicy
	const generalProduct = aicapability.BailianGeneralProductStructuredPolicy
	const briefStep = aicapability.BailianBriefProjectStepPolicy
	const briefGeneral = aicapability.BailianBriefGeneralProductPolicy
	const fullFacts = aicapability.BailianGeneralProductFactsPolicy
	const sellingPoints = aicapability.BailianProjectSellingPointsPolicy
	const nonThinkingSelling = aicapability.BailianProjectSellingPointsNonThinkingPolicy
	const shortSelling = aicapability.BailianProjectTwoShortSellingPointsPolicy
	const singleSourceSelling = aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy
	const rejectedGeneralJSON = "brief general rejected JSON"
	for _, tc := range []struct {
		name, fields, policy, effort string
		outcome                      aicapability.InvocationOutcome
		want                         error
		billed                       int64
	}{
		{"success", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, BailianResponsesPolicy, "medium", aicapability.InvocationSucceeded, nil, 22},
		{"non-thinking success", success + `}`, noThinking, "none", aicapability.InvocationSucceeded, nil, 22},
		{"non-thinking returned reasoning tokens", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, noThinking, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"non-thinking returned a reasoning item", strings.Replace(success, `"output":[`, `"output":[{"type":"reasoning"},`, 1) + `}`, noThinking, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"non-thinking project success", success + `}`, projectPlan, "none", aicapability.InvocationSucceeded, nil, 22},
		{"non-thinking project returned reasoning tokens", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, projectPlan, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"non-thinking project returned a reasoning item", strings.Replace(success, `"output":[`, `"output":[{"type":"reasoning"},`, 1) + `}`, projectPlan, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"structured project step", success + `}`, projectStep, "none", aicapability.InvocationSucceeded, nil, 22},
		{"structured general product", success + `}`, generalProduct, "none", aicapability.InvocationSucceeded, nil, 22},
		{"structured project step rejected reasoning", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, projectStep, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"brief project step", success + `}`, briefStep, "none", aicapability.InvocationSucceeded, nil, 22},
		{"brief general product", success + `}`, briefGeneral, "none", aicapability.InvocationSucceeded, nil, 22},
		{"full facts general product", success + `}`, fullFacts, "none", aicapability.InvocationSucceeded, nil, 22},
		{rejectedGeneralJSON, success + `}`, briefGeneral, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"output_token_limit", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120}`, briefStep, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 32},
		{"non_thinking_has_reasoning", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, briefStep, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"response_not_completed", `"status":"incomplete","incomplete_details":{"reason":"private-reason"},"usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120}`, briefStep, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"invalid_completed_output", `"status":"completed","usage":{"input_tokens":88,"output_tokens":20,"total_tokens":108}`, briefStep, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 20},
		{"non-thinking business success", success + `}`, BailianShortBusinessPolicy, "none", aicapability.InvocationSucceeded, nil, 22},
		{"non-thinking business returned thinking", success + `,"output_tokens_details":{"reasoning_tokens":14}}`, BailianShortBusinessPolicy, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"non-thinking business contradictory usage", success + `,"output_tokens_details":{"reasoning_tokens":23}}`, BailianShortBusinessPolicy, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"non-thinking malformed reasoning usage", success + `,"output_tokens_details":{"reasoning_tokens":-1}}`, noThinking, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"cap", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":88,"output_tokens":32,"total_tokens":120,"output_tokens_details":{"reasoning_tokens":32}}`, BailianResponsesPolicy, "medium", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 32},
		{"non-thinking selling success", success + `}`, nonThinkingSelling, "none", aicapability.InvocationSucceeded, nil, 22},
		{"non-thinking selling reasoning item", strings.Replace(success, `"output":[`, `"output":[{"type":"reasoning"},`, 1) + `}`, nonThinkingSelling, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"non-thinking selling truncated", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":1082,"output_tokens":500,"total_tokens":1582}`, nonThinkingSelling, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 500},
		{"non-thinking selling empty", `"status":"completed","usage":{"input_tokens":1082,"output_tokens":20,"total_tokens":1102}`, nonThinkingSelling, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 20},
		{"non-thinking selling unknown", `"status":"completed","usage":{"input_tokens":1082,"output_tokens":20,"total_tokens":1103}`, nonThinkingSelling, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"short selling truncated", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":909,"output_tokens":500,"total_tokens":1409}`, shortSelling, "none", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 500},
		{"short selling unknown", `"status":"completed","usage":{"input_tokens":909,"output_tokens":20,"total_tokens":930}`, shortSelling, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"single-source selling unknown", `"status":"completed","usage":{"input_tokens":909,"output_tokens":20,"total_tokens":930}`, singleSourceSelling, "none", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"selling points medium accepts reasoning item", strings.Replace(success, `"output":[`, `"output":[{"type":"reasoning"},`, 1) + `}`, sellingPoints, "medium", aicapability.InvocationSucceeded, nil, 22},
		{"selling points at cap without a stop reason", `"status":"completed","usage":{"input_tokens":1082,"output_tokens":500,"total_tokens":1582}`, sellingPoints, "medium", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 500},
		{"selling points explicitly truncated", `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":1082,"output_tokens":500,"total_tokens":1582,"output_tokens_details":{"reasoning_tokens":500}}`, sellingPoints, "medium", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 500},
		{"selling points whitespace only", strings.Replace(success, `"fixture"`, `"   "`, 1) + `}`, sellingPoints, "medium", aicapability.InvocationUsageObservedFailed, ErrObservedInvalidSettled, 22},
		{"project step member points denied", "", briefStep, "none", aicapability.InvocationFailed, ErrNoDispatchReleased, 0},
		{"project step balance denied", "", briefStep, "none", aicapability.InvocationFailed, ErrNoDispatchReleased, 0},
		{"selling points stop unconfirmed", `"status":"incomplete","usage":{"input_tokens":1082,"output_tokens":500,"total_tokens":1582}`, sellingPoints, "medium", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
		{"invalid usage", `"status":"completed","usage":{"input_tokens":88,"output_tokens":33,"total_tokens":121}`, BailianResponsesPolicy, "medium", aicapability.InvocationDispatched, ErrOutcomeUnknown, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testTextProfile(endpoint)
			p.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
			p.ModelID, p.ProviderID = credential.BailianResponsesModel, credential.BailianResponsesProvider
			p.AdapterKind, p.AdapterPolicyVersion = string(AdapterBailianResponses), tc.policy
			p.BillingMode, p.UsageMappingVersion = aicapability.ModelPlatformPoints, aicapability.ReferenceTextTotalsV1
			p.MaximumPromptTokens, p.MaximumCompletionTokens = BailianDescriptionPlanningInputCap, 32
			p.Currency = "CNY"
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 10_000_000, 30_000_000
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, credential.BailianResponsesChannel
			p.OfficialTariff.Currency, p.OfficialTariff.CNYMicrosPerCurrencyUnit = "CNY", 1_000_000
			p.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}
			p.OfficialTariff.UsageVersion, p.CostPricingVersion = p.UsageMappingVersion, p.OfficialTariff.PriceVersion
			operation := aicapability.OperationAIWorkbenchChatPlan
			if tc.policy == projectPlan {
				operation = aicapability.OperationAIWorkbenchProjectPlan
			}
			selling := aicapability.IsBailianProjectSellingPointsPolicy(tc.policy)
			if selling {
				operation = aicapability.OperationProductContentDecision
				p.MaximumPromptTokens, p.MaximumCompletionTokens = 8000, 500
				require.True(t, ValidRouteShape(p, operation))
				require.False(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchChatPlan))
				aboveCap := p
				aboveCap.MaximumPromptTokens++
				require.False(t, ValidRouteShape(aboveCap, operation))
				aboveCap = p
				aboveCap.MaximumCompletionTokens++
				require.False(t, ValidRouteShape(aboveCap, operation))
			}
			projectPlanning := tc.policy == projectStep || tc.policy == briefStep
			generalPlanning := tc.policy == generalProduct || tc.policy == briefGeneral || tc.policy == fullFacts
			if projectPlanning || generalPlanning {
				p.MaximumPromptTokens = 2400
				require.True(t, ValidRouteShape(p, operation))
				require.False(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchProjectPlan))
				require.False(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchSkillAuthoring))
			}
			if tc.policy == BailianShortBusinessPolicy {
				require.True(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchChatPlan))
				require.True(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchSkillAuthoring))
				require.False(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchChatIntent))
				require.False(t, ValidRouteShape(p, aicapability.OperationProductContentDecision))
			}
			input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				Operation: operation, InvocationID: "bailian-fixture", System: "system", Prompt: "prompt", Profile: p,
				ChatProjectStep: projectPlanning, ChatGeneralProduct: generalPlanning, ChatGeneralProductFacts: tc.policy == fullFacts}
			if selling {
				input.AgentRunID = "fixture-run"
			}
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			if tc.policy == shortSelling {
				baseline := input
				baseline.Profile.AdapterPolicyVersion = aicapability.BailianProjectOneShortSellingPointPolicy
				one, err := aicapability.QuoteText(baseline)
				require.NoError(t, err)
				require.NotEqual(t, one.InputHash, quote.InputHash)
			}
			if tc.policy == nonThinkingSelling {
				baseline := input
				baseline.Profile.AdapterPolicyVersion = BailianResponsesPolicy
				withoutSchema, err := aicapability.QuoteText(baseline)
				require.NoError(t, err)
				require.EqualValues(t, len(aicapability.BailianProjectSellingPointsTextFormat), quote.MaximumTokens-withoutSchema.MaximumTokens)
				baseline.Profile.AdapterPolicyVersion = sellingPoints
				legacy, err := aicapability.QuoteText(baseline)
				require.NoError(t, err)
				require.Equal(t, legacy.MaximumTokens, quote.MaximumTokens)
				require.Equal(t, legacy.MaximumCostMicros, quote.MaximumCostMicros)
				require.NotEqual(t, legacy.InputHash, quote.InputHash)
			}
			if projectPlanning || generalPlanning {
				mismatched := input
				mismatched.ChatGeneralProduct, mismatched.ChatProjectStep = projectPlanning, generalPlanning
				_, err := aicapability.QuoteText(mismatched)
				require.ErrorIs(t, err, aicapability.ErrTextEnvelope)
				mismatched.ChatGeneralProduct, mismatched.ChatProjectStep = true, true
				_, err = aicapability.QuoteText(mismatched)
				require.ErrorIs(t, err, aicapability.ErrTextEnvelope)
				mismatched = input
				mismatched.ChatGeneralProductFacts = !input.ChatGeneralProductFacts
				_, err = aicapability.QuoteText(mismatched)
				require.ErrorIs(t, err, aicapability.ErrTextEnvelope)
			}
			if tc.policy == projectPlan {
				oldInput := input
				oldInput.Profile.AdapterPolicyVersion = "bailian-responses-no-thinking-project-plan-v1"
				oldQuote, err := aicapability.QuoteText(oldInput)
				require.NoError(t, err)
				require.EqualValues(t, len(aicapability.BailianProjectPlanTextFormat), quote.MaximumTokens-oldQuote.MaximumTokens)
			}
			ledger, sends := &recordingLedger{}, 0
			switch tc.name {
			case "project step member points denied":
				ledger.reserveErr = aicapability.NewError("member_point_limit", "reserve", ErrInvalid)
			case "project step balance denied":
				ledger.reserveErr = aicapability.NewError("organization_point_balance", "reserve", ErrInvalid)
			}
			var diagnosticLog bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&diagnosticLog)
			executor := &Executor{Ledger: ledger, Logger: logrus.NewEntry(logger), Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
				return QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: p, Endpoint: endpoint, APIKey: "fixture-key"}, nil
			}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				BaseTransport: imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					require.Equal(t, endpoint+"/responses", req.URL.String())
					require.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
					body, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					if tc.policy == projectPlan || projectPlanning || generalPlanning {
						var wire struct {
							Reasoning struct{ Effort string }
							Text      struct {
								Format struct {
									Type, Name string
									Strict     bool
									Schema     map[string]any
								}
							}
						}
						require.NoError(t, json.Unmarshal(body, &wire))
						require.Equal(t, "json_schema", wire.Text.Format.Type)
						expectedName := "project_plan"
						if tc.policy == projectStep || tc.policy == generalProduct {
							expectedName = "decision"
							const v1Wire = `{"background":false,"instructions":"system","max_output_tokens":32,"store":false,"input":"prompt","model":"qwen4-max","reasoning":{"effort":"none"},"text":` +
								`{"format":{"type":"json_schema","name":"decision","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","assistant_text","goal_summary"],` +
								`"properties":{"mode":{"type":"string","enum":["CLARIFY","READY"]},"assistant_text":{"type":"string"},"goal_summary":{"type":"string"}}}}}}`
							require.Equal(t, v1Wire, string(body))
							require.Equal(t, []any{"mode", "assistant_text", "goal_summary"}, wire.Text.Format.Schema["required"])
						} else if tc.policy == briefStep || tc.policy == briefGeneral || tc.policy == fullFacts {
							expectedName = "decision"
							require.Equal(t, []any{"mode", "text"}, wire.Text.Format.Schema["required"])
							props := wire.Text.Format.Schema["properties"].(map[string]any)
							require.Equal(t, map[string]any{"type": "string", "minLength": float64(1), "maxLength": float64(aicapability.BailianBriefProjectStepTextMaxRunes)}, props["text"])
						}
						require.Equal(t, expectedName, wire.Text.Format.Name)
						require.Equal(t, "none", wire.Reasoning.Effort)
						require.True(t, wire.Text.Format.Strict)
						require.Equal(t, "object", wire.Text.Format.Schema["type"])
						require.Equal(t, false, wire.Text.Format.Schema["additionalProperties"])
					} else if selling {
						require.JSONEq(t, fmt.Sprintf(`{"model":"qwen4-max","input":"prompt","instructions":"system","reasoning":{"effort":%q},"max_output_tokens":500,"store":false,"background":false,"text":%s}`,
							tc.effort, aicapability.BailianSellingPointsFormat(tc.policy)), string(body))
					} else {
						require.JSONEq(t, fmt.Sprintf(`{"model":"qwen4-max","input":"prompt","instructions":"system","reasoning":{"effort":%q},"max_output_tokens":32,"store":false,"background":false}`, tc.effort), string(body))
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(fmt.Sprintf(sample, tc.fields)))}, nil
				})}
			out, err := executor.Generate(context.Background(), input, quote, func(string) error {
				if tc.name == rejectedGeneralJSON || tc.name == "selling points whitespace only" {
					return TextInvalidJSON
				}
				return nil
			})
			require.ErrorIs(t, err, tc.want)
			if tc.name == rejectedGeneralJSON {
				require.Contains(t, diagnosticLog.String(), "validation_reason=invalid_json")
				require.NotContains(t, diagnosticLog.String(), "fixture-key")
			}
			if tc.policy == briefStep && ledger.reserveErr == nil {
				if tc.want != nil {
					require.Contains(t, diagnosticLog.String(), "project_step_output="+tc.name)
				} else {
					require.NotContains(t, diagnosticLog.String(), "project_step_output=")
				}
				require.NotContains(t, diagnosticLog.String(), "private-reason")
			}
			log := diagnosticLog.String()
			switch tc.name {
			case "selling points at cap without a stop reason":
				require.Contains(t, log, "response_status=completed")
				require.Contains(t, log, "response_stop_reason=unknown")
				require.Contains(t, log, "response_text_present=false")
				require.Contains(t, log, "response_output_tokens=500")
				require.Contains(t, log, "response_output_limit=500")
				require.Contains(t, log, "response_output_issue=empty_output")
				require.Contains(t, log, "category=response_rejected")
				require.NotContains(t, log, "category=schema_rejected")
				require.NotContains(t, log, "response_reasoning_tokens=")
			case "selling points explicitly truncated":
				require.Contains(t, log, "response_status=incomplete")
				require.Contains(t, log, "response_stop_reason=max_output_tokens")
				require.Contains(t, log, "response_text_present=false")
				require.Contains(t, log, "response_reasoning_tokens=500")
				require.Contains(t, log, "response_output_issue=output_token_limit")
			case "selling points stop unconfirmed":
				require.Contains(t, log, "response_status=incomplete")
				require.Contains(t, log, "response_stop_reason=unknown")
				require.Contains(t, log, "response_output_issue=response_not_completed")
				require.NotContains(t, log, "response_output_tokens=")
			case "non_thinking_has_reasoning":
				require.Contains(t, log, "response_reasoning_tokens=14")
				require.Contains(t, log, "response_text_present=true")
				require.Contains(t, log, "response_output_issue=non_thinking_has_reasoning")
			case rejectedGeneralJSON:
				require.Contains(t, log, "category=schema_rejected")
				require.Contains(t, log, "response_text_present=true")
				require.NotContains(t, log, "response_output_issue=")
			}
			last := ledger.records[len(ledger.records)-1]
			require.Equal(t, tc.outcome, last.Outcome)
			if ledger.reserveErr != nil {
				require.Zero(t, sends)
				require.True(t, last.NotSent())
				require.Equal(t, aicapability.CategoryOf(ledger.reserveErr), last.ErrorCategory)
				require.Equal(t, "reservation_failed_before_dispatch", last.ErrorCode)
				return
			}
			require.Equal(t, 1, sends)
			switch tc.name {
			case "selling points at cap without a stop reason", "invalid_completed_output", "selling points whitespace only", "non-thinking selling empty":
				require.Equal(t, "text_output_empty", last.ErrorCode)
			case "selling points explicitly truncated", "output_token_limit", "non-thinking selling truncated", "short selling truncated":
				require.Equal(t, "text_output_limit", last.ErrorCode)
			case "selling points stop unconfirmed", "response_not_completed", "cap", "short selling unknown", "single-source selling unknown":
				require.Empty(t, last.ErrorCode)
			case rejectedGeneralJSON:
				require.Equal(t, "text_output_format_invalid", last.ErrorCode)
			case "non_thinking_has_reasoning", "non-thinking selling reasoning item":
				require.Equal(t, "text_unexpected_reasoning", last.ErrorCode)
			}
			if tc.name == "selling points whitespace only" {
				require.Equal(t, "   ", out.Content)
			} else if tc.want == nil || tc.name == rejectedGeneralJSON {
				require.Equal(t, "fixture", out.Content)
			} else {
				require.Empty(t, out.Content)
			}
			if tc.billed > 0 {
				require.Len(t, ledger.records, 2)
				require.NotNil(t, last.BillableUsage)
				require.Equal(t, tc.billed, last.BillableUsage.OutputText)
			}
			if tc.outcome == aicapability.InvocationDispatched {
				require.Len(t, ledger.records, 1)
				_, err = executor.Generate(context.Background(), input, quote, nil)
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, sends)
			} else if tc.policy == projectStep || tc.policy == generalProduct || tc.policy == sellingPoints || tc.policy == nonThinkingSelling {
				_, err = executor.Generate(context.Background(), input, quote, nil)
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, sends, "the frozen invocation has already been sent and settled")
			}
		})
	}
}
