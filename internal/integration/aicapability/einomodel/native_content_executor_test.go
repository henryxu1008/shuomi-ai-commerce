package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type nativeContentTestLedger struct {
	recordingLedger
	writerUnavailable bool
}

func (l *nativeContentTestLedger) ReserveInvocationTerminal(ctx context.Context, _, _ string) (context.Context, func(), error) {
	if l.writerUnavailable {
		return nil, nil, context.DeadlineExceeded
	}
	return ctx, func() {}, nil
}

func (l *nativeContentTestLedger) HasInvocationID(_ context.Context, id string) (bool, error) {
	for _, fact := range l.records {
		if fact.InvocationID == id {
			return true, nil
		}
	}
	return false, nil
}

func (l *nativeContentTestLedger) ClaimInvocation(context.Context, aicapability.InvocationRecord) (bool, error) {
	return false, errors.New("native content must not use the legacy invocation claim")
}

func (l *nativeContentTestLedger) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	if l.claimed {
		return false, nil
	}
	live, err := current(ctx)
	if err != nil {
		return false, err
	}
	if live != policy {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	return l.recordingLedger.ClaimInvocation(ctx, fact)
}

func TestNativeContentExecutorReservesOnlyAfterWireClaim(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		funds, short              bool
		unknown                   bool
		revokeAfterClaim          bool
		writerUnavailable         bool
		loseClaimReply            bool
		purposeLimit              bool
		purposeLimitAfterClaim    bool
		payerChangesAfterClaim    bool
		replayAfterRouteChange    bool
		replayAfterRevocation     bool
		replayAfterProfileInvalid bool
		oversize                  bool
	}{
		{name: "actual_usage", funds: true},
		{name: "no terminal connection after claim", funds: true, writerUnavailable: true},
		{name: "replay with changed route retains original outcome", funds: true, replayAfterRouteChange: true},
		{name: "replay after revocation retains original outcome", funds: true, replayAfterRevocation: true},
		{name: "replay with invalid profile retains original outcome", funds: true, replayAfterProfileInvalid: true},
		{name: "no_spend_authority"},
		{name: "hold fails after claim", funds: true, short: true},
		{name: "lost_response", funds: true, unknown: true},
		{name: "late_revocation_after_claim", funds: true, revokeAfterClaim: true},
		{name: "lost_claim_reply", funds: true, loseClaimReply: true},
		{name: "unsupported explicit purpose ceiling", funds: true, purposeLimit: true},
		{name: "explicit purpose ceiling added before dispatch", funds: true, purposeLimitAfterClaim: true},
		{name: "payer changes after claim", funds: true, payerChangesAfterClaim: true},
		{name: "necessary context over the request boundary", funds: true, oversize: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testTextProfile(TitlePilotOpenAIEndpoint)
			p.ProviderID, p.ModelID, p.BillingMode = "openai", aicapability.SingleImageMiniModel, aicapability.ModelPlatformPoints
			p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
			p.Currency = "CNY"
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				AgentRunID: "run", BusinessTaskID: "task", InvocationID: "run:step:1", Operation: aicapability.OperationProductContentDecision, Profile: p}
			source, err := (nativeCallingFixtureTool{}).Info(t.Context())
			require.NoError(t, err)
			ledger := &nativeContentTestLedger{writerUnavailable: tc.writerUnavailable}
			if tc.short {
				ledger.reserveErr = aicapability.NewError(aicapability.ErrorMemberPointLimit, "reserve", nil)
			}
			if tc.loseClaimReply {
				ledger.claimErr = errors.New("synthetic claim acknowledgement lost")
			}
			sends := 0
			routeChanged, authorizationRevoked := false, false
			executor := Executor{
				Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					route := QualifiedRoute{Profile: p, Endpoint: TitlePilotOpenAIEndpoint, APIKey: "synthetic-only", CredentialOwner: credential.PlatformOwner}
					if tc.purposeLimit || tc.purposeLimitAfterClaim && ledger.claimed || routeChanged {
						route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumMicropoints: 100}
					}
					return route, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error {
					if authorizationRevoked {
						return errors.New("synthetic revoked authorization")
					}
					return nil
				},
				AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error {
					if tc.revokeAfterClaim && ledger.claimed {
						return errors.New("synthetic late revocation")
					}
					return nil
				},
				BaseTransport: nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
					sends++
					body, err := io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
					if len(ledger.records) != 1 || ledger.records[0].InputHash != responseWireDigest(body) {
						return nil, errors.New("missing original invocation bound to the provider body")
					}
					if tc.unknown {
						return nil, errors.New("synthetic missing transport response")
					}
					resp := singleImageResponse()
					resp.Request = r
					return resp, nil
				}),
			}
			messages := []*schema.Message{schema.SystemMessage("Use saved facts."), schema.UserMessage("Draft an English title.")}
			admit := func(context.Context) error {
				if !tc.funds {
					return errors.New("synthetic account has insufficient funds")
				}
				return nil
			}
			admission := NativeProductContentAdmission{
				Policy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
					policy := aicapability.SharedPlatformSendPolicy{Account: "synthetic-payer", Window: time.Hour, ActualLimitMicropoints: 100, MaxInFlight: 1}
					if tc.payerChangesAfterClaim && ledger.claimed {
						policy.Account = "other-synthetic-payer"
					}
					return policy, nil
				},
				AdmitSpend: admit,
				BeforeSend: func(context.Context) error { return nil },
			}
			if tc.oversize {
				messages[1].Content = strings.Repeat("SKU-required ", p.MaximumInputBytes)
			}
			message, err := executor.GenerateNativeProductContent(t.Context(), in, messages, source, admission)
			if tc.oversize {
				require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Empty(t, ledger.records)
				return
			}
			require.Equal(t, sends != 0 || tc.writerUnavailable, ledger.reserved)
			if !tc.funds || tc.purposeLimit {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Empty(t, ledger.records)
				return
			}
			if tc.revokeAfterClaim || tc.purposeLimitAfterClaim || tc.payerChangesAfterClaim || tc.writerUnavailable || tc.short {
				if tc.short {
					require.Len(t, ledger.records, 2)
					require.Equal(t, "reservation_failed_before_dispatch", ledger.records[1].ErrorCode)
				}
				require.ErrorIs(t, err, ErrNotDispatched)
				require.NotErrorIs(t, err, ErrOutcomeUnknown)
				require.Zero(t, sends)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].UsageKnown)
				require.Zero(t, ledger.records[1].TotalTokens)
				return
			}
			if tc.loseClaimReply {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.NotErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Len(t, ledger.records, 1)
				return
			}
			require.Equal(t, 1, sends)
			require.Equal(t, aicapability.InvocationDirectSettlementV1, ledger.records[0].SettlementVersion)
			if tc.unknown {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Len(t, ledger.records, 1)
			} else {
				require.NoError(t, err)
				require.NotNil(t, message)
				require.Len(t, ledger.records, 2)
				require.Equal(t, aicapability.InvocationSucceeded, ledger.records[1].Outcome)
				require.Equal(t, 35, ledger.records[1].TotalTokens)
				require.NotNil(t, ledger.records[1].BillableUsage)
			}
			routeChanged = tc.replayAfterRouteChange
			authorizationRevoked = tc.replayAfterRevocation
			if tc.replayAfterProfileInvalid {
				in.Profile.MaximumPromptTokens = 0
			}
			_, err = executor.GenerateNativeProductContent(t.Context(), in, messages, source, admission)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.NotErrorIs(t, err, ErrNotDispatched)
			require.Equal(t, 1, sends)
		})
	}
}

func TestNativeBailianContentUsesSharedClaimAndObservedUsage(t *testing.T) {
	for _, tc := range []struct {
		name, policy, promptVersion, schemaVersion, request, output string
		invalid, unknown, tools, extraHistory, overLimit            bool
	}{
		{name: "original_title", policy: agentconfig.BailianNativeTitlePolicy,
			promptVersion: agentconfig.BailianScopedContentPromptVersion, schemaVersion: agentconfig.ContentActionVersion,
			request: "Draft an English title.", output: "600 mL Travel Tumbler"},
		{name: "selling_points", policy: BailianResponsesPolicy, promptVersion: "synthetic-selling-points-v1",
			schemaVersion: "synthetic-selling-points-array-v1", request: "Draft two selling points.", output: `["600 mL capacity","Travel-ready lid"]`},
		{name: "description", policy: BailianResponsesPolicy, promptVersion: "synthetic-description-v1",
			schemaVersion: "synthetic-description-object-v1", request: "Draft a description.", output: `{"description":"600 mL travel tumbler"}`},
		{name: "invalid_selling_points_still_settles", policy: BailianResponsesPolicy, promptVersion: "synthetic-selling-points-v1",
			schemaVersion: "synthetic-selling-points-array-v1", request: "Draft two selling points.", output: `["600 mL capacity"]`, invalid: true},
		{name: "over_limit_usage_remains_billable", policy: BailianResponsesPolicy, promptVersion: "synthetic-selling-points-v1",
			schemaVersion: "synthetic-selling-points-array-v1", request: "Draft two selling points.", output: `["600 mL capacity","Travel-ready lid"]`, overLimit: true},
		{name: "unknown_usage_keeps_original", policy: BailianResponsesPolicy, promptVersion: "synthetic-selling-points-v1",
			schemaVersion: "synthetic-selling-points-array-v1", request: "Draft two selling points.", output: `["600 mL capacity","Travel-ready lid"]`, unknown: true},
		{name: "text_only_refuses_tools", policy: BailianResponsesPolicy, promptVersion: "synthetic-description-v1",
			schemaVersion: "synthetic-description-object-v1", request: "Draft a description.", tools: true},
		{name: "text_only_refuses_history", policy: BailianResponsesPolicy, promptVersion: "synthetic-description-v1",
			schemaVersion: "synthetic-description-object-v1", request: "Draft a description.", extraHistory: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const endpoint = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
			p := testTextProfile(endpoint)
			p.MaximumCompletionTokens = 32
			p.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
			p.ModelID, p.ProviderID = credential.BailianResponsesModel, credential.BailianResponsesProvider
			p.AdapterKind, p.AdapterPolicyVersion = string(AdapterBailianResponses), tc.policy
			p.PromptVersion, p.OutputSchemaVersion = tc.promptVersion, tc.schemaVersion
			p.BillingMode, p.UsageMappingVersion = aicapability.ModelPlatformPoints, aicapability.ReferenceTextTotalsV1
			p.Currency = "CNY"
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 10_000_000, 30_000_000
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, credential.BailianResponsesChannel
			p.OfficialTariff.Currency = p.Currency
			p.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}
			p.OfficialTariff.UsageVersion, p.CostPricingVersion = p.UsageMappingVersion, p.OfficialTariff.PriceVersion
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				AgentRunID: "run", BusinessTaskID: "task", InvocationID: "run:step:1", Operation: aicapability.OperationProductContentDecision, Profile: p}
			ledger := &nativeContentTestLedger{}
			sends := 0
			executor := Executor{
				Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: p, Endpoint: endpoint, APIKey: "synthetic-only", CredentialOwner: credential.PlatformOwner}, nil
				},
				Authorize:           func(context.Context, aicapability.TextInputIdentity) error { return nil },
				AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error { return nil },
				BaseTransport: nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
					sends++
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.Equal(t, endpoint+"/responses", r.URL.String())
					require.Len(t, ledger.records, 1)
					require.Equal(t, responseWireDigest(body), ledger.records[0].InputHash)
					var wire map[string]any
					require.NoError(t, json.Unmarshal(body, &wire))
					require.Equal(t, "qwen4-max", wire["model"])
					require.Equal(t, map[string]any{"effort": "none"}, wire["reasoning"])
					require.Equal(t, false, wire["store"])
					require.Equal(t, false, wire["background"])
					require.NotContains(t, wire, "tools")
					require.NotContains(t, wire, "text")
					require.Equal(t, "Use saved facts.", wire["instructions"])
					require.Equal(t, tc.request, wire["input"])
					require.NotContains(t, wire, "previous_response_id")
					content, err := json.Marshal(tc.output)
					require.NoError(t, err)
					output := `{"id":"resp_fixture","object":"response","model":"qwen4-max","status":"completed","service_tier":"default","output":[{"type":"message","id":"msg_fixture","role":"assistant","status":"completed","content":[{"type":"output_text","text":` + string(content) + `,"annotations":[]}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`
					if tc.overLimit {
						output = strings.Replace(output, `"output_tokens":10,"total_tokens":30`, `"output_tokens":60,"total_tokens":80`, 1)
					}
					if tc.unknown {
						output = strings.Replace(output, `"total_tokens":30`, `"total_tokens":31`, 1)
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(output)), Request: r}, nil
				}),
			}
			admission := NativeProductContentAdmission{
				Policy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
					return aicapability.SharedPlatformSendPolicy{Account: "synthetic-beijing", Window: time.Hour, ActualLimitMicropoints: 100, MaxInFlight: 1}, nil
				},
				AdmitSpend: func(context.Context) error { return nil },
				BeforeSend: func(context.Context) error { return nil },
			}
			messages := []*schema.Message{schema.SystemMessage("Use saved facts."), schema.UserMessage(tc.request)}
			admission.ValidateTerminal = func(answer string) bool { return answer == tc.output && !tc.invalid }
			var source *schema.ToolInfo
			if tc.tools {
				var err error
				source, err = (nativeCallingFixtureTool{}).Info(t.Context())
				require.NoError(t, err)
			}
			if tc.extraHistory {
				messages = append(messages, schema.AssistantMessage("Earlier output", nil), schema.UserMessage("Revise it."))
			}
			message, err := executor.GenerateNativeProductContent(t.Context(), in, messages, source, admission)
			if tc.tools || tc.extraHistory {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Empty(t, ledger.records)
				return
			}
			if tc.unknown {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Len(t, ledger.records, 1)
				require.Equal(t, aicapability.InvocationDispatched, ledger.records[0].Outcome)
				_, err = executor.GenerateNativeProductContent(t.Context(), in, messages, nil, admission)
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, sends)
				require.True(t, ledger.reserved)
				return
			}
			if tc.invalid || tc.overLimit {
				require.ErrorIs(t, err, ErrObservedInvalidSettled)
				require.Empty(t, message.Content)
			} else {
				require.NoError(t, err, "sends=%d records=%d", sends, len(ledger.records))
				require.Equal(t, tc.output, message.Content)
			}
			require.Equal(t, 1, sends)
			require.True(t, ledger.reserved)
			require.Len(t, ledger.records, 2)
			if tc.invalid || tc.overLimit {
				require.Equal(t, aicapability.InvocationUsageObservedFailed, ledger.records[1].Outcome)
			} else {
				require.Equal(t, aicapability.InvocationSucceeded, ledger.records[1].Outcome)
			}
			require.Equal(t, tc.promptVersion, ledger.records[1].PromptVersion)
			require.Equal(t, tc.schemaVersion, ledger.records[1].PromptKey)
			require.Equal(t, "resp_fixture", ledger.records[1].ProviderRequestID)
			expectedOutputTokens := 10
			if tc.overLimit {
				expectedOutputTokens = 60
			}
			require.Equal(t, 20+expectedOutputTokens, ledger.records[1].TotalTokens)
			require.Equal(t, int64(20), ledger.records[1].BillableUsage.InputText)
			require.Equal(t, int64(expectedOutputTokens), ledger.records[1].BillableUsage.OutputText)
			_, err = executor.GenerateNativeProductContent(t.Context(), in, messages, nil, admission)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, 1, sends)
		})
	}
}
