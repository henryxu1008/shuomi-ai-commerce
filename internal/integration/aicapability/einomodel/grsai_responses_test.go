package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestObserveGRSaiResponsesUsage(t *testing.T) {
	cfg := GuardConfig{ModelID: "gpt-6.2-sol", MaximumOutputTokens: 256}
	valid := `{"id":"resp-test","model":"gpt-6.2-sol","status":"incomplete","usage":{"input_tokens":32,"output_tokens":256,"total_tokens":288,"output_tokens_details":{"reasoning_tokens":256}}}`
	u, id := observeResponsesTextUsage([]byte(valid), cfg)
	require.True(t, u.Known)
	require.Equal(t, "resp-test", id)
	require.Equal(t, 256, u.CompletionTokens)
	require.Equal(t, int64(256), u.BillableUsage.OutputText)
	require.Equal(t, aicapability.ReferenceTextTotalsV1, u.BillableUsage.MappingVersion)
	for _, body := range []string{
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"in_progress","usage":{"input_tokens":32,"output_tokens":2,"total_tokens":34}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","usage":{"input_tokens":32,"output_tokens":2,"total_tokens":34}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":2,"total_tokens":34},"output":[{"type":"web_search_call"}]}`,
		`{"id":"resp-test","model":"gpt-6.1-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":256,"total_tokens":288}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"total_tokens":32}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":256,"total_tokens":289}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":257,"total_tokens":289}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":256,"total_tokens":288,"output_tokens_details":{"reasoning_tokens":257}}}`,
		`{"id":"resp-test","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":32,"output_tokens":254,"output_tokens":256,"total_tokens":288}}`,
	} {
		got, _ := observeResponsesTextUsage([]byte(body), cfg)
		require.False(t, got.Known, body)
	}
}

func TestResponsesEstimatedSettlementParsesTrustedUsageAboveWireLimit(t *testing.T) {
	cfg := GuardConfig{Adapter: AdapterOpenAIResponses, ModelID: "fixture-model", MaximumOutputTokens: 256}
	valid := `{"id":"resp-test","model":"fixture-model","status":"completed","service_tier":"default","usage":{"input_tokens":32,"output_tokens":257,"total_tokens":289,"output_tokens_details":{"reasoning_tokens":257}}}`
	strict, _ := observeResponsesTextUsage([]byte(valid), cfg)
	require.False(t, strict.Known)

	cfg.estimatedSettlement = true
	observed, id := observeResponsesTextUsage([]byte(valid), cfg)
	require.True(t, observed.Known)
	require.Equal(t, "resp-test", id)
	require.Equal(t, 257, observed.CompletionTokens)
	require.EqualValues(t, 257, observed.BillableUsage.OutputText)
	for _, invalid := range []string{
		strings.Replace(valid, `"total_tokens":289`, `"total_tokens":288`, 1),
		strings.Replace(valid, `"model":"fixture-model"`, `"model":"another-model"`, 1),
		strings.Replace(valid, `"reasoning_tokens":257`, `"reasoning_tokens":258`, 1),
		strings.Replace(valid, `"service_tier":"default"`, `"service_tier":"priority"`, 1),
	} {
		rejected, _ := observeResponsesTextUsage([]byte(invalid), cfg)
		require.False(t, rejected.Known, invalid)
	}
}

func TestGRSaiResponsesUsesOneBoundedSendAndSettlesOnlyFinalUsage(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "synthetic-environment-key")
	t.Setenv("OPENAI_ORG_ID", "synthetic-environment-org")
	t.Setenv("OPENAI_PROJECT_ID", "synthetic-environment-project")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Environment: synthetic")
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.1-sol"} {
		for _, tc := range []struct {
			name, status, output, usage string
			expectedError               error
			outcome                     aicapability.InvocationOutcome
		}{
			{"completed", "completed", `[{"id":"msg-test","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fixture answer","annotations":[]}]}]`, `{"input_tokens":32,"output_tokens":64,"total_tokens":96,"output_tokens_details":{"reasoning_tokens":40}}`, nil, aicapability.InvocationSucceeded},
			{"incomplete", "incomplete", `[]`, `{"input_tokens":32,"output_tokens":64,"total_tokens":96,"output_tokens_details":{"reasoning_tokens":64}}`, ErrObservedInvalidSettled, aicapability.InvocationUsageObservedFailed},
			{"pending", "in_progress", `[]`, `{"input_tokens":32,"output_tokens":64,"total_tokens":96}`, ErrOutcomeUnknown, aicapability.InvocationDispatched},
			{"missing usage", "completed", `[]`, `null`, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		} {
			t.Run(model+"/"+tc.name, func(t *testing.T) {
				p := testTextProfile(credential.GRSaiResponsesBaseURL)
				p.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
				p.ModelID, p.ProviderID, p.AdapterKind = model, "grsai", string(AdapterGRSaiResponses)
				p.AdapterPolicyVersion, p.UsageMappingVersion = GRSaiResponsesPolicy, aicapability.ReferenceTextTotalsV1
				p.BillingMode = aicapability.ModelPlatformPoints
				p.OfficialTariff.Model, p.OfficialTariff.Channel, p.OfficialTariff.UsageVersion = model, credential.GRSaiResponsesChannel, aicapability.ReferenceTextTotalsV1
				input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: aicapability.OperationAIWorkbenchChatPlan,
					InvocationID: "fixture-invocation", System: "system", Prompt: "prompt", Profile: p}
				quote, err := aicapability.QuoteText(input)
				require.NoError(t, err)
				ledger, sends, validated := &recordingLedger{}, 0, 0
				executor := &Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: p, Endpoint: credential.GRSaiResponsesBaseURL, APIKey: "fixture-key"}, nil
				}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }, BaseTransport: imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					require.Equal(t, credential.GRSaiResponsesBaseURL+"/responses", req.URL.String())
					require.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
					require.Empty(t, req.Header.Get("X-Environment"))
					require.Empty(t, req.Header.Get("OpenAI-Organization"))
					require.Empty(t, req.Header.Get("OpenAI-Project"))
					body, e := io.ReadAll(req.Body)
					require.NoError(t, e)
					require.JSONEq(t, fmt.Sprintf(`{"model":%q,"input":"prompt","instructions":"system","reasoning":{"effort":"medium"},"max_output_tokens":64,"store":false,"background":false}`, model), string(body))
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
						Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"resp-test","model":%q,"status":%q,"output":%s,"usage":%s}`, model, tc.status, tc.output, tc.usage)))}, nil
				})}
				out, err := executor.Generate(context.Background(), input, quote, func(string) error { validated++; return nil })
				require.ErrorIs(t, err, tc.expectedError)
				require.Equal(t, 1, sends)
				require.True(t, ledger.reserved)
				last := ledger.records[len(ledger.records)-1]
				require.Equal(t, tc.outcome, last.Outcome)
				if tc.outcome == aicapability.InvocationDispatched {
					require.Zero(t, validated)
					require.Len(t, ledger.records, 1, "missing final usage cannot release or settle")
					_, err = executor.Generate(context.Background(), input, quote, nil)
					require.ErrorIs(t, err, ErrOutcomeUnknown)
					require.Equal(t, 1, sends)
				} else {
					require.True(t, last.UsageKnown)
					require.Equal(t, int64(64), last.BillableUsage.OutputText)
					require.Equal(t, 64, out.Usage.CompletionTokens)
					if tc.expectedError != nil {
						require.Empty(t, out.Content)
						require.Zero(t, validated)
					} else {
						require.Equal(t, "fixture answer", out.Content)
						require.Equal(t, 1, validated)
					}
				}
			})
		}
	}
}

func TestOfficialResponsesUsesOneBoundedSendAndStandardTier(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "unused-environment-key")
	t.Setenv("OPENAI_ORG_ID", "unused-environment-org")
	t.Setenv("OPENAI_PROJECT_ID", "unused-environment-project")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Environment: synthetic")
	const (
		endpoint = credential.OfficialOpenAIBaseURL
		model    = "gpt-6.2-sol"
		usage    = `"usage":{"input_tokens":32,"output_tokens":64,"total_tokens":96,"output_tokens_details":{"reasoning_tokens":40}}`
		message  = `"output":[{"id":"msg-test","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"fixture answer","annotations":[]}]}]`
	)
	for _, tc := range []struct {
		name, fields string
		status       int
		want         error
		outcome      aicapability.InvocationOutcome
	}{
		{"complete", `"status":"completed","service_tier":"default",` + message + "," + usage, 200, nil, aicapability.InvocationSucceeded},
		{"shared planning schema", `"status":"completed","service_tier":"default",` + message + "," + usage, 200, nil, aicapability.InvocationSucceeded},
		{"output limit", `"status":"incomplete","service_tier":"default","incomplete_details":{"reason":"max_output_tokens"},` + usage, 200, ErrObservedInvalidSettled, aicapability.InvocationUsageObservedFailed},
		{"other incomplete", `"status":"incomplete","service_tier":"default","incomplete_details":{"reason":"content_filter"},` + usage, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"missing tier", `"status":"completed",` + usage, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"different tier", `"status":"completed","service_tier":"priority",` + usage, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"missing total", `"status":"completed","service_tier":"default","usage":{"input_tokens":32,"output_tokens":64}`, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"over cap", `"status":"completed","service_tier":"default","usage":{"input_tokens":32,"output_tokens":927,"total_tokens":959}`, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"duplicate meter", `"status":"completed","service_tier":"default","usage":{"input_tokens":32,"output_tokens":927,"output_tokens":64,"total_tokens":96}`, 200, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"redirect", "null", 307, ErrOutcomeUnknown, aicapability.InvocationDispatched},
		{"server failure", `"status":"completed","service_tier":"default",` + usage, 500, ErrOutcomeUnknown, aicapability.InvocationDispatched},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := testTextProfile(endpoint)
			profile.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
			profile.ModelID, profile.ProviderID, profile.AdapterKind = model, "openai", "openai-responses"
			profile.AdapterPolicyVersion, profile.UsageMappingVersion = "openai-responses-medium-v1", aicapability.ReferenceTextTotalsV1
			profile.BillingMode = aicapability.ModelPlatformPoints
			tariff := &profile.OfficialTariff
			tariff.Model, tariff.Channel, tariff.UsageVersion = model, credential.OfficialOpenAIChannel, aicapability.ReferenceTextTotalsV1
			tariff.CNYMicrosPerCurrencyUnit = 7_000_000
			tariff.Rates = aicapability.OfficialModelRates{InputText: 2_000_000, OutputText: 10_000_000}
			profile.Currency, profile.CostPricingVersion = "CNY", tariff.PriceVersion
			profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 14_000_000, 70_000_000
			input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "official-fixture", System: "system", Prompt: "prompt", Profile: profile}
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			useSharedPlanning := tc.name == "shared planning schema"
			if useSharedPlanning {
				baseline := quote
				profile.PromptVersion = aicapability.ProductPlanningPromptVersion
				profile.OutputSchemaVersion = aicapability.ProductPlanningSchemaVersion
				input.ProductPlanning, input.Profile = true, profile
				quote, err = aicapability.QuoteText(input)
				require.NoError(t, err)
				require.Equal(t, int64(len(aicapability.ProductPlanningTextFormat)), quote.MaximumTokens-baseline.MaximumTokens)
				require.NotEqual(t, baseline.InputHash, quote.InputHash)
				tooSmall := input
				tooSmall.Profile.MaximumPromptTokens = quote.MaximumTokens - profile.MaximumCompletionTokens - 1
				_, err = aicapability.QuoteText(tooSmall)
				require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
			}
			ledger, sends := &recordingLedger{}, 0
			executor := &Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
				return QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: profile, Endpoint: endpoint, APIKey: "fixture-key"}, nil
			}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }, BaseTransport: imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
				sends++
				require.Equal(t, endpoint+"/responses", req.URL.String())
				require.Equal(t, "Bearer fixture-key", req.Header.Get("Authorization"))
				for _, header := range []string{"OpenAI-Organization", "OpenAI-Project", "X-Environment"} {
					require.Empty(t, req.Header.Get(header))
				}
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				expected := `{"model":"gpt-6.2-sol","input":"prompt","instructions":"system","reasoning":{"effort":"medium"},"service_tier":"default","max_output_tokens":64,"store":false,"background":false`
				if useSharedPlanning {
					expected += `,"text":` + aicapability.ProductPlanningTextFormat
					cfg := GuardConfig{Adapter: AdapterOpenAIResponses, AdapterPolicyVersion: OpenAIResponsesPolicy,
						ModelID: model, MaximumOutputTokens: 64, ProductPlanning: true}
					require.False(t, validResponsesTextWire([]byte(strings.Replace(string(body), "product_planning", "changed_schema", 1)), cfg))
				}
				require.JSONEq(t, expected+"}", string(body))
				raw := `{"id":"resp-test","model":"gpt-6.2-sol",` + tc.fields + "}"
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": []string{"application/json"}, "Location": []string{"https://elsewhere.example/v1/responses"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
			})}
			out, err := executor.Generate(context.Background(), input, quote, nil)
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, 1, sends)
			require.True(t, ledger.reserved)
			last := ledger.records[len(ledger.records)-1]
			require.Equal(t, tc.outcome, last.Outcome)
			if tc.outcome == aicapability.InvocationDispatched {
				require.Len(t, ledger.records, 1)
				_, err := executor.Generate(context.Background(), input, quote, nil)
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, sends)
			} else {
				require.True(t, last.UsageKnown)
				require.EqualValues(t, 64, last.BillableUsage.OutputText)
			}
			if tc.want == nil {
				require.Equal(t, "fixture answer", out.Content)
			} else {
				require.Empty(t, out.Content)
			}
		})
	}
}
