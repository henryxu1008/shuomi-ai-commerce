package einomodel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestBailianPlanningExecutorUsesFrozenRouteAndActualCounters(t *testing.T) {
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const body = `{"id":"synthetic-response","object":"chat.completion","model":"qwen3.8-flash","choices":[{"index":0,"message":{"role":"assistant","content":"{\"version\":\"product-image-plan-v2\",\"slots\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3513,"total_tokens":4773,"completion_tokens":1260,"prompt_tokens_details":{"cached_tokens":0,"image_tokens":2178,"text_tokens":1335},"completion_tokens_details":{"text_tokens":1260}}}`
	in := chatImageExecutionInput(t)
	in.Operation, in.BusinessTaskID = aicapability.OperationProductImagePlanning, "task"
	in.Prompt = `{"basis":{"originals":[{"id":"first"},{"id":"second"}],"goals":[{"id":"main"}]}}`
	in.Profile.ClientName = "platform-planning-test"
	in.Profile.BillingMode = aicapability.ModelPlatformPoints
	in.Profile.ConnectionID = aicapability.ScopedCommandID("uc-", "bailian-vision", credential.PlatformOwner, "admin", "fixture")
	in.Profile.ProviderID, in.Profile.ModelID = "bailian", aicapability.BailianProductVisionModel
	in.Profile.AdapterPolicyVersion = aicapability.BailianProductVisionPolicy
	in.Profile.EndpointIdentityDigest = EndpointIdentityDigest(endpoint)
	in.Profile.MaximumPromptTokens, in.Profile.MaximumCompletionTokens = aicapability.BailianProductVisionInputTokens, aicapability.BailianProductVisionOutputTokens
	in.Profile.PromptVersion, in.Profile.OutputSchemaVersion = aicapability.GRSaiPublicProductImagePromptVersion, aicapability.ProductImageEvidenceSchemaVersion
	in.Profile.OfficialTariff.Model, in.Profile.OfficialTariff.Channel = in.Profile.ModelID, aicapability.BailianProductVisionChannel
	in.Profile.OfficialTariff.Currency, in.Profile.OfficialTariff.CNYMicrosPerCurrencyUnit = "CNY", 1_000_000
	in.Profile.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 800000, CachedInputText: 100000, OutputText: 2700000}
	in.Profile.Currency, in.Profile.CostPricingVersion = "CNY", in.Profile.OfficialTariff.PriceVersion
	in.Profile.InputMicrosPerMillion, in.Profile.OutputMicrosPerMillion = 800000, 2700000
	in.TaskBudget = aicapability.TextTaskBudget{Tokens: 32768, ModelCalls: 1, CostMicros: 100000, Currency: "CNY"}
	in.Budget = aicapability.TextBudgetRequest{AllocationVersion: aicapability.ProductImagePlanningAllocationV1, TokensRemaining: 32768,
		ModelCallsRemaining: 1, CostMicrosRemaining: 100000, PointsRemaining: 10_000_000}
	require.True(t, in.Profile.BailianProductVisionProfile(), "%+v", in.Profile)
	require.True(t, in.TaskBudget.ValidFor(in.Profile))
	quote, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	sends := 0
	responseBody := body
	e := singleImageExecutor(in, ledger, imageFixtureTransport(func(r *http.Request) (*http.Response, error) {
		sends++
		require.Equal(t, endpoint+"/chat/completions", r.URL.String())
		request, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(request), `"enable_thinking":false`)
		require.Contains(t, string(request), `"response_format":{`)
		require.NotContains(t, string(request), `"detail":"high"`)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(responseBody))}, nil
	}))
	e.Resolve = func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
		return QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: in.Profile, Endpoint: endpoint, APIKey: "synthetic-only",
			TextPurposeSpendLimits: aicapability.TextPurposeSpendLimits{MaximumCostMicros: quote.MaximumCostMicros, MaximumMicropoints: quote.EffectiveBudget.MaximumMicropoints}}, nil
	}
	run := func() (TextOutput, error) {
		return e.GenerateWithGates(t.Context(), in, quote, func(output string) error {
			require.Contains(t, output, aicapability.ProductImageEvidenceSchemaVersion)
			return nil
		}, func(context.Context) error { return nil }, func(context.Context) (func(), error) { return func() {}, nil })
	}
	_, err = run()
	require.NoError(t, err)
	require.Equal(t, 1, sends)
	require.Len(t, ledger.records, 2)
	result := ledger.records[1]
	require.Equal(t, "synthetic-response", result.ProviderRequestID)
	require.EqualValues(t, 3513, result.BillableUsage.InputText)
	actual, err := result.OfficialTariff.SettlementMicropoints(*result.BillableUsage)
	require.NoError(t, err)
	expected, err := in.Profile.OfficialTariff.ReserveTextMicropoints(3513, 1260)
	require.NoError(t, err)
	require.Equal(t, expected, actual)
	require.Less(t, actual, quote.EffectiveBudget.MaximumMicropoints)
	_, err = run()
	require.ErrorIs(t, err, ErrOutcomeUnknown)
	require.Equal(t, 1, sends)

	*ledger = recordingLedger{}
	in.InvocationID = "direct-planning"
	in.DirectImagePlanning = true
	in.TaskBinding = strings.Repeat("a", 64)
	in.Budget = aicapability.TextBudgetRequest{}
	in.TaskBudget = aicapability.TextTaskBudget{}
	quote, err = aicapability.QuoteText(in)
	require.NoError(t, err)
	gates := 0
	_, err = run()
	require.ErrorIs(t, err, ErrNotDispatched)
	require.False(t, ledger.claimed)
	e.AuthorizeDirectImagePlanning = func(_ context.Context, fact aicapability.InvocationRecord) error {
		gates++
		require.Equal(t, in.InvocationID, fact.InvocationID)
		require.Equal(t, aicapability.InvocationDirectSettlementV1, fact.SettlementVersion)
		require.False(t, ledger.reserved)
		return nil
	}
	_, err = run()
	require.NoError(t, err)
	require.Equal(t, 1, gates)
	require.Equal(t, 2, sends)
	require.True(t, ledger.reserved)
	require.True(t, ledger.records[0].ReserveBeforeSend)
	require.Positive(t, quote.MaximumCostMicros)
	require.Positive(t, quote.EffectiveBudget.MaximumMicropoints)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationDirectSettlementV1, ledger.records[1].SettlementVersion)
	require.Equal(t, "synthetic-response", ledger.records[1].ProviderRequestID)

	*ledger = recordingLedger{}
	in.InvocationID = "direct-invalid-answer"
	quote, err = aicapability.QuoteText(in)
	require.NoError(t, err)
	responseBody = strings.Replace(body, `"message":{"role"`, `"message":{"invalid":null,"role":false,"unused"`, 1)
	_, err = run()
	require.ErrorIs(t, err, ErrObservedInvalidSettled)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationUsageObservedFailed, ledger.records[1].Outcome)
	require.EqualValues(t, 4773, ledger.records[1].TotalTokens)
	require.Equal(t, "synthetic-response", ledger.records[1].ProviderRequestID)
	require.True(t, ledger.reserved)

	*ledger = recordingLedger{}
	in.InvocationID = "direct-remaining-funds-changed"
	quote, err = aicapability.QuoteText(in)
	require.NoError(t, err)
	e.AuthorizeDirectImagePlanning = func(context.Context, aicapability.InvocationRecord) error {
		return aicapability.NewError(aicapability.ErrorOrganizationPointBalance, "fixture", nil)
	}
	_, err = run()
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Equal(t, aicapability.ErrorOrganizationPointBalance, aicapability.CategoryOf(err))
	require.Len(t, ledger.records, 2)
	require.True(t, ledger.records[1].NotSent())
	require.Equal(t, aicapability.ErrorOrganizationPointBalance, ledger.records[1].ErrorCategory)
	require.Equal(t, 3, sends)
	require.False(t, ledger.reserved)

	// The isolated shared route must use the same definitive claim as other payer consumers.
	e.AuthorizeDirectImagePlanning = func(context.Context, aicapability.InvocationRecord) error { return nil }
	e.Authorize = func(ctx context.Context, _ aicapability.TextInputIdentity) error {
		require.Nil(t, ctx.Value(sharedVisionClaimKey{}), "full business checks must stay outside the payer transaction")
		return nil
	}
	policy := aicapability.SharedPlatformSendPolicy{Account: "bailian-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	for _, tc := range []struct {
		name     string
		claimErr error
		replay   bool
		drift    bool
		wantErr  error
	}{
		{name: "accepted"},
		{name: "payer stopped", claimErr: aicapability.ErrSharedPlatformSendStopped, wantErr: ErrNotDispatched},
		{name: "payer pending", claimErr: aicapability.ErrSharedPlatformSendPending, wantErr: ErrNotDispatched},
		{name: "payer changed after claim", drift: true, wantErr: ErrNotDispatched},
		{name: "original key", replay: true, wantErr: ErrOutcomeUnknown},
		{name: "lost claim acknowledgement", claimErr: errors.New("claim not confirmed"), wantErr: ErrOutcomeUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := &sharedBailianVisionLedger{claimError: tc.claimErr, replay: tc.replay}
			e.Ledger = shared
			e.SharedImagePlanningPolicy = func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
				live := policy
				if tc.drift && shared.claimed {
					live.Account = "different-payer"
				}
				return live, nil
			}
			in.InvocationID = "shared-vision"
			quote, err = aicapability.QuoteText(in)
			require.NoError(t, err)
			responseBody = body
			sentBefore := sends
			_, err = run()
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				if tc.claimErr == aicapability.ErrSharedPlatformSendPending {
					require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
				}
				require.Equal(t, sentBefore, sends)
				if tc.drift {
					require.Len(t, shared.records, 2)
					require.True(t, shared.records[1].NotSent())
				} else {
					require.Empty(t, shared.records)
				}
			} else {
				require.NoError(t, err)
				require.Equal(t, sentBefore+1, sends)
				require.Len(t, shared.records, 2)
				require.EqualValues(t, 4773, shared.records[1].TotalTokens)
			}
			require.Equal(t, 1, shared.sharedCalls)
			require.Zero(t, shared.legacyCalls)
			require.Equal(t, tc.wantErr == nil, shared.reserved)
		})
	}
}

type sharedVisionClaimKey struct{}

type sharedBailianVisionLedger struct {
	recordingLedger
	sharedCalls, legacyCalls int
	claimError               error
	replay                   bool
}

func (l *sharedBailianVisionLedger) ClaimInvocation(context.Context, aicapability.InvocationRecord) (bool, error) {
	l.legacyCalls++
	return false, errors.New("shared vision must not claim the original path")
}

func (l *sharedBailianVisionLedger) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	l.sharedCalls++
	if l.claimError != nil || l.replay {
		return false, l.claimError
	}
	live, err := current(context.WithValue(ctx, sharedVisionClaimKey{}, true))
	if err != nil {
		return false, err
	}
	if policy != live {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	return l.recordingLedger.ClaimInvocation(ctx, fact)
}

func TestBailianPlanningUsageRequiresCompleteNativeCounters(t *testing.T) {
	const response = `{"id":"synthetic-response","model":"qwen3.8-flash","choices":[{"index":0}],"usage":{"prompt_tokens":3513,"total_tokens":4773,"completion_tokens":1260,"prompt_tokens_details":{"cached_tokens":0,"image_tokens":2178,"text_tokens":1335},"completion_tokens_details":{"text_tokens":1260}}}`
	usage, id := observeBailianPlanningUsage([]byte(response))
	if !usage.Known || id != "synthetic-response" || usage.BillableUsage == nil || usage.BillableUsage.InputText != 3513 || usage.BillableUsage.OutputText != 1260 {
		t.Fatalf("native usage not observed: %+v, %q", usage, id)
	}
	cached, _ := observeBailianPlanningUsage([]byte(strings.Replace(response, `"cached_tokens":0`, `"cached_tokens":2432`, 1)))
	if !cached.Known || cached.BillableUsage == nil || cached.BillableUsage.CachedInputText != 2432 {
		t.Fatalf("cached count not retained: %+v", cached)
	}
	for _, tc := range []struct{ name, old, new string }{
		{"wrong model", "qwen3.8-flash", "qwen4-max"},
		{"image count contradicts total", `"image_tokens":2178`, `"image_tokens":2179`},
		{"duplicate tokens", `"image_tokens":2178`, `"image_tokens":2178,"image_tokens":2178`},
		{"cache omitted", `"cached_tokens":0,`, ""},
		{"cache exceeds input", `"cached_tokens":0`, `"cached_tokens":3514`},
		{"unknown price dimensions", `"text_tokens":1260`, `"text_tokens":1260,"audio_tokens":1`},
		{"missing request identity", `"id":"synthetic-response",`, ""},
		{"multiple choices", `[{"index":0}]`, `[{"index":0},{"index":1}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage, _ := observeBailianPlanningUsage([]byte(strings.Replace(response, tc.old, tc.new, 1)))
			if usage.Known || usage.BillableUsage != nil {
				t.Fatalf("untrusted usage admitted: %+v", usage)
			}
		})
	}
}
