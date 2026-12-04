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
	u, id := observeGRSaiResponsesUsage([]byte(valid), cfg)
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
		got, _ := observeGRSaiResponsesUsage([]byte(body), cfg)
		require.False(t, got.Known, body)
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
