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

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

// The underlying RoundTripper is an in-process fixture; no provider is called.
func TestOpenAIMiniTextUsesBoundedOfficialWireForChatAndContent(t *testing.T) {
	for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision} {
		t.Run(string(op), func(t *testing.T) {
			p := testTextProfile("https://api.openai.com/v1")
			p.ProviderID, p.ModelID = "openai", aicapability.SingleImageMiniModel
			p.Currency = "CNY"
			p.AdapterPolicyVersion, p.UsageMappingVersion = "openai-mini-text-v1", "openai-text-v1"
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
			p.OfficialTariff.Rates.CachedInputText = 5000
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: op, InvocationID: "fixture", System: "system", Prompt: "prompt", Profile: p}
			if op == aicapability.OperationProductContentDecision {
				in.AgentRunID = "fixture-run"
			}
			q, err := aicapability.QuoteText(in)
			require.NoError(t, err)
			var wire map[string]json.RawMessage
			sends := 0
			executor := &Executor{Ledger: &recordingLedger{}, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
				return QualifiedRoute{Profile: p, Endpoint: "https://api.openai.com/v1", APIKey: "fixture-only"}, nil
			}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }, BaseTransport: imageFixtureTransport(func(r *http.Request) (*http.Response, error) {
				sends++
				raw, e := io.ReadAll(r.Body)
				require.NoError(t, e)
				require.NoError(t, json.Unmarshal(raw, &wire))
				return singleImageResponse(), nil
			})}
			out, err := executor.Generate(context.Background(), in, q, nil)
			require.NoError(t, err)
			require.Equal(t, 1, sends)
			require.NotNil(t, out.Usage.BillableUsage)
			require.NotContains(t, wire, "max_tokens")
			require.NotContains(t, wire, "response_format")
			require.JSONEq(t, fmt.Sprint(p.MaximumCompletionTokens), string(wire["max_completion_tokens"]))
			require.JSONEq(t, `"none"`, string(wire["reasoning_effort"]))
			require.JSONEq(t, `"default"`, string(wire["service_tier"]))
			require.JSONEq(t, `false`, string(wire["store"]))
			require.JSONEq(t, `1`, string(wire["n"]))
		})
	}
}

func TestPlatformMiniUSDDispatch(t *testing.T) {
	const suffix = "a7fb0cfe-0ec6-8a63-bd16-aae105cfd692"
	for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision, aicapability.OperationProductAgentDecision, aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision} {
		t.Run(string(op), func(t *testing.T) {
			p := testTextProfile(credential.OfficialOpenAIBaseURL)
			p.ProviderID, p.ModelID = "openai", aicapability.SingleImageMiniModel
			p.ClientName, p.ConnectionID = "pm-"+suffix, "uc-"+suffix
			p.BillingMode, p.AdapterPolicyVersion, p.UsageMappingVersion = aicapability.ModelPlatformPoints, OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, credential.OfficialOpenAIChannel
			p.OfficialTariff.Rates.CachedInputText = 5000
			p.CostPricingVersion = p.OfficialTariff.PriceVersion
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion = p.OfficialTariff.Rates.InputText, p.OfficialTariff.Rates.OutputText
			if op == aicapability.OperationProductAgentDecision {
				p.PromptVersion, p.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
				require.False(t, ValidRouteProfile(p, aicapability.OperationProductContentDecision))
			}
			switch op {
			case aicapability.OperationProductResearchDecision:
				p.PromptVersion, p.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
			case aicapability.OperationProductSelectionDecision:
				p.PromptVersion, p.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
			}
			require.True(t, ValidRouteProfile(p, op))
			require.False(t, ValidRouteProfile(p, aicapability.OperationAIWorkbenchStoreRoute))
			for _, change := range []func(*aicapability.ModelProfile){
				func(v *aicapability.ModelProfile) { v.ClientName = "um-" + suffix },
				func(v *aicapability.ModelProfile) { v.InputMicrosPerMillion-- },
				func(v *aicapability.ModelProfile) { v.OutputMicrosPerMillion-- },
				func(v *aicapability.ModelProfile) { v.CostPricingVersion = "old" },
				func(v *aicapability.ModelProfile) { v.OfficialTariff.CNYMicrosPerCurrencyUnit = 0 },
			} {
				bad := p
				change(&bad)
				require.False(t, ValidRouteProfile(bad, op))
			}
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: op, InvocationID: "fixture", System: "system", Prompt: "prompt", Profile: p}
			if op == aicapability.OperationProductContentDecision {
				in.AgentRunID = "fixture-run"
				in.ModelPurpose = aicapability.ContentTitle
			}
			if op == aicapability.OperationProductAgentDecision {
				in.AgentRunID = "title-run"
			}
			if p.IsSharedDecision(op) {
				require.False(t, ValidRouteProfile(p, aicapability.OperationAIWorkbenchChatPlan))
				in.AgentRunID = "decision-run"
				var err error
				in.DecisionFormat, err = OwnedDecisionFormat(op, false)
				require.NoError(t, err)
			}
			q, err := aicapability.QuoteText(in)
			require.NoError(t, err)
			route := QualifiedRoute{Profile: p, Endpoint: credential.OfficialOpenAIBaseURL, APIKey: "fixture-only"}
			sends := 0
			executor := &Executor{Ledger: &recordingLedger{}, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) { return route, nil }, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }, BaseTransport: imageFixtureTransport(func(*http.Request) (*http.Response, error) { sends++; return singleImageResponse(), nil })}
			_, err = executor.Generate(context.Background(), in, q, nil)
			require.ErrorIs(t, err, ErrNotDispatched)
			require.Zero(t, sends)
			route.CredentialOwner = credential.PlatformOwner
			if op == aicapability.OperationProductAgentDecision || p.IsSharedDecision(op) {
				route.TextPurposeSpendLimits.MaximumCostMicros = q.MaximumCostMicros - 1
				_, err = executor.Generate(context.Background(), in, q, nil)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				route.TextPurposeSpendLimits.MaximumCostMicros++
			}
			if p.IsSharedDecision(op) {
				full, err := p.MaximumCost()
				require.NoError(t, err)
				require.Greater(t, full, q.MaximumCostMicros)
				route.TextPurposeSpendLimits.MaximumMicropoints = 10_000_000
				route.TextPurposeSpendLimits.MaximumCostMicros = full - 1
				_, err = executor.Generate(t.Context(), in, q, nil)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				route.TextPurposeSpendLimits.MaximumCostMicros = full
			}
			out, err := executor.Generate(context.Background(), in, q, nil)
			require.NoError(t, err)
			require.NotNil(t, out.Usage.BillableUsage)
			require.Equal(t, 1, sends)
			if op == aicapability.OperationAIWorkbenchChatPlan {
				in.ChatTextSkill = true
				in.InvocationID = "fixture-skill"
				executor.Ledger = &recordingLedger{}
				in.TaskBudget = aicapability.TextTaskBudget{Tokens: 8192, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
				in.Budget = aicapability.MiniTextBudget(p, 8192, 61440, 1, 10000000)
				skillQuote, err := aicapability.QuoteText(in)
				require.NoError(t, err)
				route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: skillQuote.MaximumCostMicros, MaximumMicropoints: skillQuote.EffectiveBudget.MaximumMicropoints - 1}
				_, err = executor.Generate(t.Context(), in, skillQuote, nil)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Equal(t, 1, sends)
				route.TextPurposeSpendLimits.MaximumMicropoints++
				_, err = executor.Generate(t.Context(), in, skillQuote, nil)
				require.NoError(t, err)
				require.Equal(t, 2, sends)
			}
		})
	}
}

func TestOpenAIMiniTextUnknownUsageOrTransportKeepsReservation(t *testing.T) {
	for _, tc := range []struct {
		name, old, replacement string
		transportFailure       bool
	}{
		{"missing_cache", `,"prompt_tokens_details":{"cached_tokens":10}`, ``, false},
		{"wrong_model", aicapability.SingleImageMiniModel, "wrong-model", false},
		{"contradictory_total", `"total_tokens":35`, `"total_tokens":36`, false},
		{"excess_completion", `"completion_tokens":5,"total_tokens":35`, `"completion_tokens":10000,"total_tokens":10030`, false},
		{"disconnected", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testTextProfile("https://api.openai.com/v1")
			p.ProviderID, p.ModelID, p.Currency = "openai", aicapability.SingleImageMiniModel, "CNY"
			p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "fixture", System: "system", Prompt: "prompt", Profile: p}
			quote, err := aicapability.QuoteText(in)
			require.NoError(t, err)
			ledger, sends := &recordingLedger{}, 0
			executor := &Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
				return QualifiedRoute{Profile: p, Endpoint: "https://api.openai.com/v1", APIKey: "fixture"}, nil
			}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }, BaseTransport: imageFixtureTransport(func(*http.Request) (*http.Response, error) {
				sends++
				if tc.transportFailure {
					return nil, errors.New("fixture disconnect")
				}
				r := singleImageResponse()
				raw, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(strings.NewReader(strings.Replace(string(raw), tc.old, tc.replacement, 1)))
				return r, nil
			})}
			_, err = executor.Generate(context.Background(), in, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.True(t, ledger.reserved)
			require.Len(t, ledger.records, 1)
			_, err = executor.Generate(context.Background(), in, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, 1, sends)
		})
	}
}

func TestOpenAIMiniTextFinalAuthorizationRevokedBeforeSend(t *testing.T) {
	p := testTextProfile("https://api.openai.com/v1")
	p.ProviderID, p.ModelID, p.Currency = "openai", aicapability.SingleImageMiniModel, "CNY"
	p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
	p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
	in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "fixture", System: "system", Prompt: "prompt", Profile: p}
	quote, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	checks, sends := 0, 0
	ledger := &recordingLedger{}
	executor := &Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
		return QualifiedRoute{Profile: p, Endpoint: "https://api.openai.com/v1", APIKey: "fixture"}, nil
	}, Authorize: func(context.Context, aicapability.TextInputIdentity) error {
		checks++
		if checks > 1 {
			return errors.New("revoked")
		}
		return nil
	}, BaseTransport: imageFixtureTransport(func(*http.Request) (*http.Response, error) { sends++; return singleImageResponse(), nil })}
	_, err = executor.Generate(context.Background(), in, quote, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Zero(t, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
}

func TestOpenAIMiniTextCannotBorrowAnotherPurposeOrProvider(t *testing.T) {
	p := testTextProfile("https://api.openai.com/v1")
	p.ProviderID, p.ModelID = "openai", aicapability.SingleImageMiniModel
	p.Currency = "CNY"
	p.AdapterPolicyVersion, p.UsageMappingVersion = "openai-mini-text-v1", "openai-text-v1"
	for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision} {
		require.True(t, ValidRouteShape(p, op))
	}
	require.False(t, ValidRouteShape(p, aicapability.OperationProductAgentDecision))
	wrong := p
	wrong.ProviderID = "other"
	require.False(t, ValidRouteShape(wrong, aicapability.OperationAIWorkbenchChatPlan))
	wrong = p
	wrong.EndpointIdentityDigest = endpointDigest("https://other.invalid/v1")
	require.False(t, ValidRouteShape(wrong, aicapability.OperationAIWorkbenchChatPlan))
	p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
	require.True(t, ValidRouteProfile(p, aicapability.OperationAIWorkbenchChatPlan))
	p.OfficialTariff.Channel = "other-channel"
	require.False(t, ValidRouteProfile(p, aicapability.OperationAIWorkbenchChatPlan))
}

func TestPlainReplyExactWire(t *testing.T) {
	input := aicapability.TextInputIdentity{System: "rules", Prompt: "current", PlainHistory: []aicapability.PlainReplyTurn{{User: "earlier", Assistant: "answer"}}}
	expected := input.PlainMessages()
	messages, err := json.Marshal(expected)
	require.NoError(t, err)
	wire := `{"model":"gpt-5.4-mini-2026-03-17","messages":` + string(messages) + `,"response_format":` + aicapability.PlainReplyFormat + `,"max_completion_tokens":512,"reasoning_effort":"none","service_tier":"default","n":1,"store":false}`
	cfg := GuardConfig{operation: aicapability.OperationAIWorkbenchChatPlan, decisionFormat: aicapability.PlainReplyFormat, plainMessages: expected, UsageOnly: true, AdapterPolicyVersion: OpenAIMiniTextAdapterPolicy, ModelID: aicapability.SingleImageMiniModel, MaximumOutputTokens: 512}
	require.True(t, validWire([]byte(wire), cfg))
	for _, bad := range []string{
		strings.Replace(wire, `"assistant"`, `"system"`, 1),
		strings.Replace(wire, "earlier", "other", 1),
		strings.Replace(wire, "current", "different", 1),
		strings.Replace(wire, `"answer"`, `"swapped"`, 1),
		strings.Replace(wire, `"store":false`, `"store":false,"tools":[]`, 1),
		strings.Replace(wire, `{"role":"user","content":"earlier"},{"role":"assistant","content":"answer"}`, `{"role":"assistant","content":"answer"},{"role":"user","content":"earlier"}`, 1),
	} {
		require.False(t, validWire([]byte(bad), cfg))
	}
	cfg.operation = aicapability.OperationAIWorkbenchChatIntent
	require.False(t, validWire([]byte(wire), cfg))
	cfg.plainMessages = nil
	cfg.decisionFormat = ""
	require.False(t, validWire([]byte(strings.Replace(wire, `,"response_format":`+aicapability.PlainReplyFormat, "", 1)), cfg))
}

func TestOpenAIMiniTextRejectsUnboundedOrExtraWire(t *testing.T) {
	base := `{"model":"gpt-5.4-mini-2026-03-17","messages":[{"role":"system","content":"system"},{"role":"user","content":"prompt"}],"max_completion_tokens":512,"reasoning_effort":"none","service_tier":"default","n":1,"store":false}`
	require.True(t, validBoundedOpenAITextWire([]byte(base), aicapability.SingleImageMiniModel, 512, "", nil))
	for name, changed := range map[string]string{
		"other model":  strings.Replace(base, "gpt-5.4-mini-2026-03-17", "gpt-5.4-mini", 1),
		"old limit":    strings.Replace(base, "max_completion_tokens", "max_tokens", 1),
		"larger limit": strings.Replace(base, "512", "513", 1),
		"reasoning":    strings.Replace(base, `"none"`, `"high"`, 1),
		"store":        strings.Replace(base, `"store":false`, `"store":true`, 1),
		"tool":         strings.Replace(base, `"store":false`, `"store":false,"tools":[]`, 1),
		"duplicate":    strings.Replace(base, `"store":false`, `"store":false,"n":1`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			require.False(t, validBoundedOpenAITextWire([]byte(changed), aicapability.SingleImageMiniModel, 512, "", nil))
		})
	}
}

func TestOfficialMiniAllocatesWithinFrozenTextBudget(t *testing.T) {
	const endpoint = "https://api.openai.com/v1"
	for _, billing := range []aicapability.ModelBillingMode{aicapability.ModelPlatformPoints, aicapability.ModelUsageOnly} {
		t.Run(string(billing), func(t *testing.T) {
			profile := testTextProfile(endpoint)
			profile.BillingMode = billing
			profile.ProviderID, profile.ModelID, profile.Currency = "openai", aicapability.SingleImageMiniModel, "CNY"
			profile.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org", "actor", "mini")
			profile.AdapterPolicyVersion, profile.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			profile.OfficialTariff.Model, profile.OfficialTariff.Channel = profile.ModelID, "openai-direct"
			profile.OfficialTariff.Rates.CachedInputText = 5000
			if billing == aicapability.ModelUsageOnly {
				profile.Currency, profile.CostPricingVersion = "", ""
				profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 0, 0
				profile.OfficialTariff = aicapability.OfficialModelTariff{}
			}
			input := aicapability.TextInputIdentity{
				OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: aicapability.OperationAIWorkbenchChatPlan,
				InvocationID: "fixture", System: "system", Prompt: "prompt", Profile: profile,
			}
			full, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			inputBound := full.MaximumTokens - profile.MaximumCompletionTokens
			input.TaskBudget = aicapability.TextTaskBudget{
				Tokens: inputBound + 20, CostMicros: full.MaximumCostMicros, ModelCalls: 1, Currency: profile.Currency,
			}
			input.Budget = aicapability.MiniTextBudget(profile, input.TaskBudget.Tokens, input.TaskBudget.CostMicros, 1, 1_000_000)
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err, "the real remaining budget can fit a smaller output")
			require.EqualValues(t, 20, quote.EffectiveBudget.OutputTokens)
			require.EqualValues(t, inputBound+20, quote.MaximumTokens)

			ledger, sends := &recordingLedger{}, 0
			executor := &Executor{
				Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: profile, Endpoint: endpoint, APIKey: "fixture-only"}, nil
				},
				Authorize:           func(context.Context, aicapability.TextInputIdentity) error { return nil },
				AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error { return nil },
				BaseTransport: imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					var wire struct {
						Maximum int64 `json:"max_completion_tokens"`
					}
					require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
					require.EqualValues(t, 20, wire.Maximum)
					return singleImageResponse(), nil
				}),
			}
			_, err = executor.Generate(context.Background(), input, quote, nil)
			require.NoError(t, err)
			require.Equal(t, 1, sends)
			require.Equal(t, billing != aicapability.ModelUsageOnly, ledger.reserved)
			require.Len(t, ledger.records, 2)
			require.EqualValues(t, 20, ledger.records[1].MaximumCompletionTokens)

			input.InvocationID = "pending-mini-fixture"
			pending := &recordingLedger{}
			executor.Ledger = pending
			executor.BaseTransport = imageFixtureTransport(func(*http.Request) (*http.Response, error) {
				sends++
				return nil, errors.New("fixture response lost after handoff")
			})
			_, err = executor.Generate(context.Background(), input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			_, err = executor.Generate(context.Background(), input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.Equal(t, 2, sends, "same pending invocation must not send a second time")
			require.Equal(t, billing != aicapability.ModelUsageOnly, pending.reserved)
			require.EqualValues(t, 20, pending.records[0].MaximumCompletionTokens)
			require.Equal(t, aicapability.InvocationDispatched, pending.records[0].Outcome)
			input.Profile.AdapterPolicyVersion = RegisteredCompatibleMiniPolicy
			_, err = aicapability.QuoteText(input)
			require.ErrorIs(t, err, aicapability.ErrTextEnvelope)
		})
	}
}

func TestOfficialMiniPurposeRechecksPlatformSpendAtHandoff(t *testing.T) {
	for _, operation := range []aicapability.Operation{aicapability.OperationAIWorkbenchStoreRoute, aicapability.OperationAIWorkbenchSkillAuthoring} {
		t.Run(string(operation), func(t *testing.T) { testMiniPurposeSpendAtHandoff(t, operation) })
	}
}

func testMiniPurposeSpendAtHandoff(t *testing.T, operation aicapability.Operation) {
	const endpoint = aicapability.OfficialOpenAITextEndpoint
	p := testTextProfile(endpoint)
	p.ProviderID, p.ModelID, p.Currency = "openai", aicapability.SingleImageMiniModel, "CNY"
	p.BillingMode = aicapability.ModelPlatformPoints
	p.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org", "actor", "store-route")
	p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
	p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, credential.OfficialOpenAIChannel
	input := aicapability.TextInputIdentity{
		OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: operation,
		InvocationID: "purpose-spend", System: "system", Prompt: "prompt", Profile: p,
	}
	whole, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	input.TaskBudget = aicapability.TextTaskBudget{Tokens: whole.MaximumTokens, CostMicros: whole.MaximumCostMicros, ModelCalls: 1, Currency: p.Currency}
	input.Budget = aicapability.MiniTextBudget(p, input.TaskBudget.Tokens, input.TaskBudget.CostMicros, 1, 1_000_000)
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)

	route := QualifiedRoute{CredentialOwner: credential.PlatformOwner, Profile: p, Endpoint: endpoint, APIKey: "fixture-only"}
	route.TextPurposeSpendLimits.MaximumCostMicros = quote.MaximumCostMicros
	ledger, sends := &recordingLedger{}, 0
	executor := &Executor{
		Ledger: ledger, Admission: NewBoundedAdmission(),
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
		Resolve:   func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) { return route, nil },
		BaseTransport: imageFixtureTransport(func(*http.Request) (*http.Response, error) {
			sends++
			return singleImageResponse(), nil
		}),
	}
	_, err = executor.GenerateWithGate(context.Background(), input, quote, nil, func(context.Context) (func(), error) {
		require.True(t, ledger.reserved, "zero extra point cap allows the original admission")
		route.TextPurposeSpendLimits.MaximumMicropoints = quote.EffectiveBudget.MaximumMicropoints - 1
		return nil, nil
	})
	require.ErrorIs(t, err, ErrNoDispatchReleased)
	require.Zero(t, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, quote.InputHash, ledger.records[1].InputHash)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)

	input.InvocationID = "cost-cut-before-claim"
	executor.Ledger = &recordingLedger{}
	route.TextPurposeSpendLimits.MaximumMicropoints = 0
	route.TextPurposeSpendLimits.MaximumCostMicros--
	_, err = executor.Generate(context.Background(), input, quote, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Empty(t, executor.Ledger.(*recordingLedger).records)
	require.Zero(t, sends)

	if operation == aicapability.OperationAIWorkbenchSkillAuthoring {
		input.TaskBudget, input.Budget = aicapability.TextTaskBudget{}, aicapability.TextBudgetRequest{}
		points, err := p.OfficialTariff.ReserveTextMicropoints(whole.MaximumTokens-p.MaximumCompletionTokens, p.MaximumCompletionTokens)
		require.NoError(t, err)
		route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: whole.MaximumCostMicros, MaximumMicropoints: points}
		require.True(t, miniPurposeAdmitted(route, input, whole))
		route.TextPurposeSpendLimits.MaximumMicropoints--
		require.False(t, miniPurposeAdmitted(route, input, whole), "a fixed authoring quote must count the original paid reservation")
	}
}

func TestManagedTitleOnlyConsumesOwnedUsage(t *testing.T) {
	for _, compatible := range []bool{false, true} {
		endpoint, channel := TitlePilotOpenAIEndpoint, credential.OfficialOpenAIChannel
		if compatible {
			endpoint, channel = "https://example.invalid/v1", credential.CompatibleOpenAIChannel
		}
		p := testTextProfile(endpoint)
		p.ProviderID, p.ModelID = "openai", aicapability.SingleImageMiniModel
		p.ClientName = aicapability.ScopedCommandID("um-", "fixture", "org", "actor", "model")
		p.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org", "actor", "mini")
		p.PromptVersion, p.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
		p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
		if compatible {
			p.AdapterPolicyVersion, p.UsageMappingVersion = RegisteredCompatibleMiniPolicy, aicapability.ReferenceTextTotalsV1
		}
		p.BillingMode, p.Currency, p.CostPricingVersion = aicapability.ModelUsageOnly, "", ""
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 0, 0
		p.OfficialTariff = aicapability.OfficialModelTariff{}
		require.True(t, ValidRouteProfile(p, aicapability.OperationProductAgentDecision))
		require.False(t, ValidRouteProfile(p, aicapability.OperationProductContentDecision))
		in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", AgentRunID: "run", InvocationID: "invoke", Operation: aicapability.OperationProductAgentDecision, System: "system", Prompt: "task"}
		reader := testChannelReader("org", p.ConnectionID, endpoint)
		meta := reader.secret.Metadata
		meta.Provider, meta.Channel, meta.Region = "openai", channel, "global"
		reader.secret.Metadata = meta.WithIdentity()
		live := &changingPolicies{policy: fixtureChannelPolicy(p, reader)}
		resolver, err := NewManagedOrganizationRouteResolver(reader, live)
		require.NoError(t, err)
		route, err := resolver.Resolve(t.Context(), in)
		require.NoError(t, err)
		in.Profile = route.Profile
		q, err := aicapability.QuoteText(in)
		require.NoError(t, err)
		require.Zero(t, q.MaximumCostMicros)
		require.Zero(t, q.EffectiveBudget.MaximumMicropoints)
		ledger := &recordingLedger{}
		sends := 0
		executor := &Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve,
			Authorize:           func(context.Context, aicapability.TextInputIdentity) error { return nil },
			AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error { return nil },
			BaseTransport: imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
				sends++
				require.Equal(t, endpoint+"/chat/completions", req.URL.String())
				return singleImageResponse(), nil
			})}
		_, err = executor.Generate(t.Context(), in, q, nil)
		require.NoError(t, err)
		require.Equal(t, 1, sends)
		require.False(t, ledger.reserved)
		require.Len(t, ledger.records, 2)
		terminal := ledger.records[1]
		require.True(t, terminal.UsageKnown)
		require.Equal(t, p.UsageMappingVersion, terminal.BillableUsage.MappingVersion)
		require.Equal(t, p.ClientName, terminal.RoutingKey)
		require.Equal(t, in.AgentRunID, terminal.AgentRunID)
		require.Empty(t, terminal.SettlementVersion)
		meta.Channel = "wrong-channel"
		reader.secret.Metadata = meta.WithIdentity()
		live.policy = fixtureChannelPolicy(p, reader)
		_, err = resolver.Resolve(t.Context(), in)
		require.Error(t, err)
		for _, change := range []func(*aicapability.ModelProfile){
			func(x *aicapability.ModelProfile) { x.ClientName = "unknown" },
			func(x *aicapability.ModelProfile) { x.PromptVersion = "product-content-agent-v1" },
			func(x *aicapability.ModelProfile) { x.OutputSchemaVersion = "product-content-action-v1" },
			func(x *aicapability.ModelProfile) { x.ModelID = "unrelated" },
		} {
			bad := p
			change(&bad)
			require.False(t, ValidRouteProfile(bad, aicapability.OperationProductAgentDecision))
			in.Profile = bad
			_, err = aicapability.QuoteText(in)
			require.Error(t, err)
		}
	}
}

func TestOwnedDecisionRoutes(t *testing.T) {
	for _, tc := range []struct {
		op             aicapability.Operation
		prompt, schema string
	}{
		{aicapability.OperationProductSelectionDecision, agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion},
		{aicapability.OperationProductResearchDecision, agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion},
	} {
		p := testTextProfile(TitlePilotOpenAIEndpoint)
		p.ProviderID, p.ModelID = "openai", aicapability.SingleImageMiniModel
		p.AdapterPolicyVersion, p.UsageMappingVersion = OwnedDecisionPolicy, "openai-text-v1"
		p.PromptVersion, p.OutputSchemaVersion = tc.prompt, tc.schema
		p.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org", "actor", "mini")
		require.False(t, ValidRouteShape(p, tc.op))
		p.BillingMode = aicapability.ModelUsageOnly
		p.Currency, p.CostPricingVersion = "", ""
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 0, 0
		p.OfficialTariff = aicapability.OfficialModelTariff{}
		require.NoError(t, p.Validate())
		require.True(t, ValidRouteProfile(p, tc.op))
		legacy := p
		legacy.AdapterPolicyVersion = OpenAIMiniTextAdapterPolicy
		require.False(t, ValidRouteProfile(legacy, tc.op))
		require.False(t, ValidRouteShape(p, aicapability.OperationAIWorkbenchChatPlan))
		input := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", Operation: tc.op, InvocationID: "fixture", AgentRunID: "run", System: "system", Prompt: "prompt", Profile: p}
		_, err := aicapability.QuoteText(input)
		require.Error(t, err)
		input.DecisionFormat, err = OwnedDecisionFormat(tc.op, false)
		require.NoError(t, err)
		first, err := aicapability.QuoteText(input)
		require.NoError(t, err)
		input.DecisionFormat, err = OwnedDecisionFormat(tc.op, true)
		require.NoError(t, err)
		second, err := aicapability.QuoteText(input)
		require.NoError(t, err)
		require.NotEqual(t, first.InputHash, second.InputHash)
		require.Greater(t, second.MaximumTokens, first.MaximumTokens)
		input.Profile.MaximumPromptTokens = second.MaximumTokens - p.MaximumCompletionTokens - 1
		_, err = aicapability.QuoteText(input)
		require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
		for _, change := range []func(*aicapability.ModelProfile){
			func(x *aicapability.ModelProfile) {
				x.AdapterPolicyVersion = RegisteredCompatibleMiniPolicy
				x.UsageMappingVersion = aicapability.ReferenceTextTotalsV1
			},
			func(x *aicapability.ModelProfile) { x.PromptVersion = "other" },
			func(x *aicapability.ModelProfile) { x.OutputSchemaVersion = "other" },
			func(x *aicapability.ModelProfile) { x.ImagePromptTokenEstimate = 1 },
			func(x *aicapability.ModelProfile) {
				x.EndpointIdentityDigest = endpointDigest("https://invalid.example/v1")
			},
		} {
			x := p
			change(&x)
			require.False(t, ValidRouteShape(x, tc.op))
		}
	}
}

func TestOwnedDecisionWireFormatIsPurposeBound(t *testing.T) {
	const base = `{"model":"gpt-5.4-mini-2026-03-17","messages":[{"role":"system","content":"Return JSON"},{"role":"user","content":"prompt"}],"max_completion_tokens":512,"reasoning_effort":"none","service_tier":"default","n":1,"store":false}`
	with := func(f string) []byte { return []byte(strings.TrimSuffix(base, "}") + `,"response_format":` + f + "}") }
	cfg := GuardConfig{Adapter: AdapterOpenAICompatible, Endpoint: TitlePilotOpenAIEndpoint, ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterPolicyVersion: OwnedDecisionPolicy, MaximumOutputTokens: 512, UsageOnly: true}
	var good []byte
	for _, op := range []aicapability.Operation{aicapability.OperationProductSelectionDecision, aicapability.OperationProductResearchDecision} {
		cfg.operation = op
		for _, observed := range []bool{false, true} {
			f, err := OwnedDecisionFormat(op, observed)
			require.NoError(t, err)
			cfg.decisionFormat = f
			good = with(f)
			require.True(t, validWire(good, cfg))
			require.False(t, validWire([]byte(base), cfg))
			other, err := OwnedDecisionFormat(op, !observed)
			require.NoError(t, err)
			for _, wrong := range []string{`null`, `{}`, `{"type":"json_object"}`, `{"type":"json_schema"}`, other, strings.Replace(f, `"strict":true`, `"strict":false`, 1), strings.Replace(f, `"additionalProperties":false`, `"additionalProperties":true`, 1), strings.Replace(f, `"strict":true`, `"strict":true,"strict":true`, 1), f + `,"response_format":` + f} {
				require.False(t, validWire(with(wrong), cfg), wrong)
			}
			cfg.decisionFormat = ""
			require.False(t, validWire(good, cfg))
			require.False(t, validWire([]byte(base), cfg))
		}
	}
	for _, op := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision} {
		cfg.operation = op
		cfg.AdapterPolicyVersion = OpenAIMiniTextAdapterPolicy
		require.True(t, validWire([]byte(base), cfg))
		require.False(t, validWire(good, cfg))
		require.False(t, validWire(with("null"), cfg))
	}
	cfg.operation = aicapability.OperationProductSelectionDecision
	cfg.UsageOnly = false
	require.False(t, validWire(good, cfg))
	cfg.UsageOnly = true
	cfg.AdapterPolicyVersion = RegisteredCompatibleMiniPolicy
	require.False(t, validWire(good, cfg))
}
