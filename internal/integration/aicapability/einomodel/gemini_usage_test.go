package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func geminiReplyWithUsage(fields string) string {
	return fmt.Sprintf(`{"modelVersion":"models/future-model","candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"{\"reply\":\"OK\"}"}]}}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,%s}}`, fields)
}

func TestGeminiPresetAndExecutionCountTheSameOutput(t *testing.T) {
	const template = "google-gemini-content-v1"
	desc, ok := providerpreset.Lookup(template)
	require.True(t, ok)
	wire, ok := NewPresetTextTestWire(template, desc.BaseURL(), "future-model", 64)
	require.True(t, ok)
	for _, tc := range []struct {
		name, fields  string
		output        int
		rejectContent bool
	}{
		{"explicit", `"thoughtsTokenCount":3,"totalTokenCount":18`, 8, false},
		{"omitted", `"totalTokenCount":18`, 8, false},
		{"omitted-no-difference", `"totalTokenCount":15`, 5, false},
		{"explicit-zero", `"thoughtsTokenCount":0,"totalTokenCount":15`, 5, false},
		{"contradiction", `"thoughtsTokenCount":4,"totalTokenCount":18`, 0, false},
		{"missing-total", `"thoughtsTokenCount":3`, 0, false},
		{"omitted-invalid-content", `"totalTokenCount":18`, 8, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := geminiReplyWithUsage(tc.fields)
			probe := observePresetTest(wire.wire, []byte(raw), OpenAITextProbeObservation{})
			require.Equal(t, tc.output > 0, probe.Passed)
			resolver, _, _ := presetFixture(t, template)
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
			route, err := resolver.Resolve(t.Context(), in)
			require.NoError(t, err)
			in.Profile = route.Profile
			q, err := ai.QuoteText(in)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			sends, validated := 0, 0
			e := Executor{
				Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve,
				Authorize: func(context.Context, ai.TextInputIdentity) error { return nil },
				BaseTransport: openAIProbeTransport(func(*http.Request) (*http.Response, error) {
					t.Fatal("unexpected transport")
					return nil, nil
				}),
				PresetTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					require.Equal(t, desc.Origin+strings.Replace(desc.InferencePath, "{model}", "future-model", 1), req.URL.String())
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
				}),
			}
			generate := func() (TextOutput, error) {
				return e.Generate(t.Context(), in, q, func(content string) error {
					validated++
					require.JSONEq(t, `{"reply":"OK"}`, content)
					if tc.rejectContent {
						return ErrInvalid
					}
					return nil
				})
			}
			out, err := generate()
			require.Equal(t, 1, sends)
			require.True(t, ledger.reserved)
			if tc.output == 0 {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Zero(t, validated)
				require.Len(t, ledger.records, 1)
				require.Equal(t, ai.InvocationDispatched, ledger.records[0].Outcome)
			} else {
				require.Len(t, ledger.records, 2)
				fact := ledger.records[1]
				if tc.rejectContent {
					require.ErrorIs(t, err, ErrObservedInvalidSettled)
					require.Equal(t, ai.InvocationUsageObservedFailed, fact.Outcome)
				} else {
					require.NoError(t, err)
					require.Equal(t, ai.InvocationSucceeded, fact.Outcome)
				}
				require.Equal(t, 1, validated)
				require.True(t, fact.UsageKnown)
				require.Equal(t, 10, fact.PromptTokens)
				require.Equal(t, tc.output, fact.CompletionTokens)
				require.Equal(t, 10+tc.output, fact.TotalTokens)
				require.Equal(t, tc.output, out.Usage.CompletionTokens)
				require.Equal(t, probe.Usage.BillableUsage, fact.BillableUsage)
				require.Equal(t, &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 10, OutputText: int64(tc.output)}, fact.BillableUsage)
			}
			_, err = generate()
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, 1, sends)
		})
	}
}

// Inject SDK-only discrepancies that cannot be expressed by a genuine, consistent wire reply.
type geminiUsageFixture struct {
	model.BaseChatModel
	tokens *schema.TokenUsage
	err    error
}

func (f geminiUsageFixture) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &schema.Message{Role: schema.Assistant, Content: "hello", ResponseMeta: &schema.ResponseMeta{Usage: f.tokens, FinishReason: "STOP"}}, nil
}

func TestGeminiDerivedUsagePreservesSDKFailure(t *testing.T) {
	cfg := GuardConfig{Adapter: AdapterGoogleGenerateContent, AdapterPolicyVersion: ai.PlatformPresetTextPolicy, ModelID: "models/future-model"}
	usage := observeNativeReferenceUsage([]byte(geminiReplyWithUsage(`"totalTokenCount":18`)), cfg)
	guard := &GuardedClient{cfg: cfg, usage: usage}
	guard.sent.Store(true)
	out, err := GenerateText(t.Context(), geminiUsageFixture{err: io.ErrUnexpectedEOF}, "system", "prompt", guard)
	require.ErrorIs(t, err, ErrInvalid)
	require.Empty(t, out.Content)
	require.Equal(t, 8, out.Usage.CompletionTokens)
}

func TestGeminiOnlyAcceptsExactCandidateCountWhenThoughtsOmitted(t *testing.T) {
	const implicit = `"totalTokenCount":18`
	for _, tc := range []struct {
		name, fields string
		tokens       *schema.TokenUsage
	}{
		{"missing-sdk-usage", implicit, nil},
		{"wrong-sdk-input", implicit, &schema.TokenUsage{PromptTokens: 11, CompletionTokens: 5, TotalTokens: 18}},
		{"wrong-sdk-total", implicit, &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}},
		{"wrong-sdk-candidates", implicit, &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 6, TotalTokens: 18}},
		{"sdk-reports-thoughts", implicit, &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 18, CompletionTokensDetails: schema.CompletionTokensDetails{ReasoningTokens: 1}}},
		{"explicit-thoughts-sdk-mismatch", `"thoughtsTokenCount":3,"totalTokenCount":18`, &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 18}},
		{"null-is-not-omitted", `"thoughtsTokenCount":null,"totalTokenCount":18`, &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 18}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := GuardConfig{Adapter: AdapterGoogleGenerateContent, ModelID: "models/future-model"}
			usage := observeNativeReferenceUsage([]byte(geminiReplyWithUsage(tc.fields)), cfg)
			require.True(t, usage.Known)
			guard := &GuardedClient{cfg: cfg, usage: usage}
			out, err := GenerateText(t.Context(), geminiUsageFixture{tokens: tc.tokens}, "system", "prompt", guard)
			require.ErrorIs(t, err, ErrInvalid)
			require.Equal(t, 8, out.Usage.CompletionTokens)
		})
	}
}
