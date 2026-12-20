package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestDynamicResponsesReservesAndSendsTheSameBound(t *testing.T) {
	for _, model := range []struct {
		adapter                                         AdapterKind
		id, provider, channel, region, endpoint, policy string
		context                                         int64
	}{
		{AdapterBailianResponses, credential.BailianResponsesModel, credential.BailianResponsesProvider, credential.BailianResponsesChannel,
			credential.BailianResponsesRegion, "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", BailianShortBusinessPolicy, 540},
		{AdapterOpenAIResponses, credential.OpenAIResponsesModel, "openai", credential.OfficialOpenAIChannel,
			"global", credential.OfficialOpenAIBaseURL, OpenAIResponsesPolicy, 690},
	} {
		t.Run(model.id, func(t *testing.T) {
			ctx := context.Background()
			p := testTextProfile(model.endpoint)
			p.ConnectionID = "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d"
			p.ModelID, p.ProviderID, p.AdapterKind, p.AdapterPolicyVersion = model.id, model.provider, string(model.adapter), model.policy
			p.BillingMode, p.UsageMappingVersion = aicapability.ModelPlatformPoints, aicapability.ReferenceTextTotalsV1
			p.MaximumPromptTokens, p.MaximumCompletionTokens = 2400, 400
			p.Currency, p.CostPricingVersion = "CNY", p.OfficialTariff.PriceVersion
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 14_000_000, 70_000_000
			p.OfficialTariff.Model, p.OfficialTariff.Channel, p.OfficialTariff.UsageVersion = model.id, model.channel, aicapability.ReferenceTextTotalsV1
			p.OfficialTariff.Currency, p.OfficialTariff.CNYMicrosPerCurrencyUnit = "USD", 7_000_000
			p.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 2_000_000, OutputText: 10_000_000}
			if model.adapter == AdapterBailianResponses {
				p.OfficialTariff.Currency, p.OfficialTariff.CNYMicrosPerCurrencyUnit = "CNY", 1_000_000
				p.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}
			}
			reader := testChannelReader(credential.PlatformOwner, p.ConnectionID, model.endpoint)
			meta := reader.secret.Metadata
			meta.Provider, meta.Channel, meta.Region = model.provider, model.channel, model.region
			reader.secret.Metadata = meta.WithIdentity()
			var evidence = aicapability.TextCapacityEvidence{Version: "isolated-wire-proof", PriceVersion: p.OfficialTariff.PriceVersion,
				EndpointDigest: p.EndpointIdentityDigest, ValidUntil: time.Now().Add(time.Hour).Unix(),
				ContextTokens: model.context, InputTokens: 500, OutputTokens: 400, WireBytes: 1500,
				ContextFraming: 22, BillingFraming: 38, OutputIncludesReasoning: true}
			policy := fixtureChannelPolicy(p, reader)
			policy.CredentialOwner, policy.TextCapacity = credential.PlatformOwner, evidence
			current := func(context.Context, RouteKey) (RoutePolicy, error) { return policy, nil }
			resolver, err := NewManagedOrganizationRouteResolver(reader, dynamicTestPolicy(current))
			require.NoError(t, err)
			input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				InvocationID: "dynamic-wire", Operation: aicapability.OperationAIWorkbenchChatPlan,
				System: "Plan the description using the observed facts.", Prompt: strings.Repeat("保温杯", 27),
				Budget: aicapability.TextBudgetRequest{Capacity: evidence, MinimumOutput: 64, DesiredOutput: 400,
					TokensRemaining: 750, CostMicrosRemaining: 1_000_000, PointsRemaining: 10_000_000}}
			route, err := resolver.Resolve(ctx, input)
			require.NoError(t, err)
			input.Profile = route.Profile
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			require.Less(t, quote.EffectiveBudget.OutputTokens, p.MaximumCompletionTokens)
			require.NoError(t, CheckDynamicResponsesWire(input, quote))

			sends := 0
			unknown := false
			ledger := &recordingLedger{}
			executor := Executor{Resolve: resolver.Resolve, Ledger: ledger, Admission: NewBoundedAdmission(),
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				BaseTransport: managedFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					require.True(t, ledger.reserved)
					var wire struct {
						Instructions, Input string
						MaximumOutput       int64 `json:"max_output_tokens"`
					}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
					require.Equal(t, input.System, wire.Instructions)
					require.Equal(t, input.Prompt, wire.Input)
					require.Equal(t, quote.EffectiveBudget.OutputTokens, wire.MaximumOutput)
					result := fmt.Sprintf(`{"id":"fixture","model":%q,"status":"in_progress","output":[]}`, model.id)
					if !unknown {
						result = fmt.Sprintf(`{"id":"fixture","model":%q,"service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ready"}]}],"usage":{"input_tokens":31,"output_tokens":23,"total_tokens":54,"output_tokens_details":{"reasoning_tokens":0}}}`, model.id)
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
						Body: io.NopCloser(strings.NewReader(result))}, nil
				})}
			_, err = executor.Generate(ctx, input, quote, nil)
			require.NoError(t, err)
			require.Equal(t, 1, sends)
			require.Equal(t, quote.EffectiveBudget.OutputTokens, ledger.records[0].MaximumCompletionTokens)
			require.Equal(t, quote.EffectiveBudget.BillableInputTokens, ledger.records[0].MaximumPromptTokens)
			require.Equal(t, quote.InputHash, ledger.records[0].InputHash)

			executor.Ledger = &recordingLedger{}
			policy.TextCapacity.Version = "changed-proof"
			_, err = executor.Generate(ctx, input, quote, nil)
			require.ErrorIs(t, err, ErrNotDispatched)
			require.Empty(t, executor.Ledger.(*recordingLedger).records)
			policy.TextCapacity = evidence

			executor.Ledger = &recordingLedger{}
			_, err = executor.GenerateWithGate(ctx, input, quote, nil, func(context.Context) (func(), error) {
				policy.TextCapacity.Version = "changed-after-permit"
				return nil, nil
			})
			require.ErrorIs(t, err, ErrNoDispatchReleased)
			require.Equal(t, 1, sends)
			policy.TextCapacity = evidence

			other := input
			other.OrganizationID = "other-organization"
			executor.Ledger = &recordingLedger{}
			_, err = executor.Generate(ctx, other, quote, nil)
			require.ErrorIs(t, err, ErrNotDispatched)
			require.Empty(t, executor.Ledger.(*recordingLedger).records)

			smallWire := input
			smallWire.Budget.Capacity.WireBytes = 315
			smallQuote, err := aicapability.QuoteText(smallWire)
			require.NoError(t, err, "tokens and decoded input fit independently")
			require.ErrorIs(t, CheckDynamicResponsesWire(smallWire, smallQuote), aicapability.ErrTextInputLimit)
			_, err = executor.Generate(ctx, smallWire, smallQuote, nil)
			require.ErrorIs(t, err, ErrNotDispatched)
			require.Equal(t, 1, sends)

			ledger = &recordingLedger{reserveErr: errors.New("fixture concurrency consumed funds")}
			executor.Ledger = ledger
			_, err = executor.Generate(ctx, input, quote, nil)
			require.ErrorIs(t, err, ErrNoDispatchReleased)
			require.Equal(t, 1, sends)

			ledger, unknown = &recordingLedger{}, true
			executor.Ledger = ledger
			input.InvocationID = "dynamic-unknown"
			_, err = executor.Generate(ctx, input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			_, err = executor.Generate(ctx, input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, 2, sends)
			require.Len(t, ledger.records, 2)
			for _, record := range ledger.records {
				require.Equal(t, aicapability.InvocationDispatched, record.Outcome)
			}
			require.True(t, ledger.reserved)
			synctest.Test(t, func(t *testing.T) {
				// The capacity is current at the last route read but expires
				// while the Skill handoff waits for its terminal connection.
				time.Sleep(800 * time.Millisecond)
				policy.TextCapacity.ValidUntil = time.Now().Unix() + 1
				expiring := input
				expiring.InvocationID = "expiring-at-handoff"
				expiring.Budget.Capacity = policy.TextCapacity
				q, err := aicapability.QuoteText(expiring)
				require.NoError(t, err)
				pending := &delayedTerminalLedger{}
				attempt := executor
				attempt.Admission = NewBoundedAdmission()
				attempt.Ledger = pending
				attempt.BaseTransport = managedFixtureTransport(func(*http.Request) (*http.Response, error) {
					sends++
					return nil, io.ErrUnexpectedEOF
				})
				_, err = attempt.GenerateWithGate(WithSkillFence(t.Context()), expiring, q, nil, func(context.Context) (func(), error) {
					return func() {}, nil
				})
				require.True(t, pending.released)
				require.Equal(t, 2, sends)
				require.ErrorIs(t, err, ErrNoDispatchReleased)
			})
		})
	}
}

type delayedTerminalLedger struct {
	recordingLedger
	released bool
}

func (l *delayedTerminalLedger) ReserveInvocationTerminal(ctx context.Context, _, _ string) (context.Context, func(), error) {
	time.Sleep(300 * time.Millisecond)
	return ctx, func() { l.released = true }, nil
}

type dynamicTestPolicy func(context.Context, RouteKey) (RoutePolicy, error)

func (p dynamicTestPolicy) ReadPolicy(ctx context.Context, key RouteKey) (RoutePolicy, error) {
	return p(ctx, key)
}
