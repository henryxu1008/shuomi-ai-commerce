package einomodel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

const (
	paidOpenAIModel    = "future-model"
	paidOpenAISnapshot = "future-model-2026-12-18"
)

func paidOpenAIFixture(t *testing.T) (*OrganizationRouteResolver, *changingPolicies, *channelReaderFixture) {
	t.Helper()
	id := ai.ScopedCommandID("uc-", "conn", "platform", "actor", "scope")
	reader := testChannelReader(credential.PlatformOwner, id, credential.OfficialOpenAIBaseURL)
	m := reader.secret.Metadata
	m.Provider, m.Region, m.Channel = "openai", "global", credential.OfficialOpenAIChannel
	reader.secret.Metadata = m.WithIdentity()
	p := testTextProfile(credential.OfficialOpenAIBaseURL)
	p.ClientName = ai.PlatformTextBindingID(id, paidOpenAIModel)
	p.ProviderID, p.ModelID, p.AdapterKind, p.AdapterPolicyVersion = "openai", paidOpenAIModel, string(AdapterOpenAIResponses), ai.PlatformOpenAITextPolicy
	p.UsageMappingVersion, p.BillingMode = "openai-text-v1", ai.ModelPlatformPoints
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	p.OfficialTariff.Model, p.OfficialTariff.WireModel, p.OfficialTariff.Channel, p.OfficialTariff.UsageVersion = paidOpenAISnapshot, p.ModelID, m.Channel, p.UsageMappingVersion
	p.OfficialTariff.Rates = ai.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion, CachedInputText: 100000}
	p.CostPricingVersion = p.OfficialTariff.PriceVersion
	p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 61440, MaximumMicropoints: 10000000}
	policy := fixtureChannelPolicy(p, reader)
	policy.CredentialOwner = credential.PlatformOwner
	policy.PlatformTextOrganization = "tenant"
	policy.TextPurposeSpendLimits = p.PlatformTextLimits
	live := &changingPolicies{policy: policy}
	resolver, err := NewManagedOrganizationRouteResolver(reader, live)
	require.NoError(t, err)
	return resolver, live, reader
}

func TestPlatformOpenAITextExecution(t *testing.T) {
	for _, kind := range []string{"plan", "content", "scoped", "title", "plain", "store", "fixed", "alias", "invalid", "retry", "wrong", "overflow", "missing", "reasoning", "audio", "tier", "limit", "unpriced", "zero", "revoked", "cap"} {
		t.Run(kind, func(t *testing.T) {
			resolver, live, reader := paidOpenAIFixture(t)
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
			if kind == "plain" {
				in.ChatPlainReply = true
				in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, CostMicros: 61440, ModelCalls: 1, Currency: "USD"}
			}
			if kind == "content" || kind == "scoped" {
				in.Operation = ai.OperationProductContentDecision
				in.AgentRunID = "run"
				live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-content-agent-v1", "product-content-action-v1"
			}
			if kind == "title" {
				in.Operation, in.AgentRunID = ai.OperationProductAgentDecision, "title-run"
				live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
			}
			if kind == "unpriced" || kind == "zero" {
				live.policy.Profile.OfficialTariff.Rates.CachedInputText = 0
			}
			bad := in
			bad.OrganizationID = "other"
			_, err := resolver.Resolve(t.Context(), bad)
			require.Error(t, err)
			bad = in
			bad.Operation = ai.OperationProductResearchDecision
			_, err = resolver.Resolve(t.Context(), bad)
			require.Error(t, err)
			require.Zero(t, reader.reads)
			if kind == "store" {
				resolver = resolver.WithChatStoreIntent("tenant")
				in.Operation = ai.OperationAIWorkbenchStoreRoute
				in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
			}
			route, err := resolver.Resolve(t.Context(), in)
			require.NoError(t, err)
			in.Profile = route.Profile
			if kind == "scoped" {
				in.Profile = agentconfig.ScopedContentProfile(in.Profile)
			}
			if kind != "fixed" && kind != "title" {
				in.Budget = ai.MiniTextBudget(in.Profile, 20000, 61440, 1, 10000000)
			}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			calls := 0
			e := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: scopedContentResolver(resolver), Authorize: func(context.Context, ai.TextInputIdentity) error { return nil },
				BaseTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, credential.OfficialOpenAIBaseURL+"/responses", req.URL.String())
					projected, e := dynamicResponsesWire(in, quote)
					require.NoError(t, e)
					raw, e := io.ReadAll(req.Body)
					require.NoError(t, e)
					require.JSONEq(t, string(projected), string(raw))
					var body map[string]any
					require.NoError(t, json.Unmarshal(raw, &body))
					require.Equal(t, paidOpenAIModel, body["model"])
					require.Equal(t, "default", body["service_tier"])
					require.EqualValues(t, quote.EffectiveBudget.OutputTokens, body["max_output_tokens"])
					require.Equal(t, false, body["store"])
					require.Equal(t, false, body["background"])
					if kind == "plain" {
						require.Len(t, body, 6)
						require.Len(t, body["input"], 2)
					} else {
						require.Len(t, body, 8)
						require.Equal(t, in.System+ai.PlatformTextJSONInstruction, body["instructions"])
						require.Equal(t, in.Prompt, body["input"])
						require.Equal(t, map[string]any{"format": map[string]any{"type": "json_object"}}, body["text"])
					}
					return paidOpenAIResponse(t, kind), nil
				})}
			if kind == "cap" {
				live.policy.TextPurposeSpendLimits.MaximumCostMicros = 1
			}
			_, err = e.GenerateWithGates(t.Context(), in, quote, func(string) error { return nil }, func(context.Context) error { return nil }, func(context.Context) (func(), error) {
				if kind == "revoked" {
					live.policy.PlatformTextOrganization = "other"
				}
				return func() {}, nil
			})
			switch kind {
			case "cap", "revoked":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, calls)
				if kind == "cap" {
					require.Empty(t, ledger.records)
				} else {
					require.Len(t, ledger.records, 2)
					require.Equal(t, "rejected_before_dispatch", ledger.records[1].ErrorCode)
				}
				return
			case "retry", "wrong", "missing", "overflow", "reasoning", "audio", "tier", "limit", "unpriced":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, calls)
				require.Len(t, ledger.records, 1)
				return
			case "invalid":
				require.Error(t, err)
				require.Len(t, ledger.records, 2)
				require.Equal(t, ai.InvocationUsageObservedFailed, ledger.records[1].Outcome)
			default:
				require.NoError(t, err)
			}
			require.Equal(t, 1, calls)
			require.True(t, ledger.reserved)
			require.Len(t, ledger.records, 2)
			terminal := ledger.records[1]
			if kind == "title" {
				require.Equal(t, ai.OperationProductAgentDecision, terminal.Operation)
				require.Equal(t, "title-run", terminal.AgentRunID)
				require.Empty(t, terminal.SettlementVersion)
			}
			require.Equal(t, quote.MaximumTokens, terminal.MaximumPromptTokens+terminal.MaximumCompletionTokens)
			require.EqualValues(t, 44, terminal.TotalTokens)
			require.True(t, terminal.UsageKnown)
			require.NotNil(t, terminal.BillableUsage)
			expected := ai.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 32, CachedInputText: 8, OutputText: 12}
			if kind == "zero" {
				expected.CachedInputText = 0
			}
			require.Equal(t, expected, *terminal.BillableUsage)
			require.Equal(t, "USD", terminal.OfficialTariff.Currency)
		})
	}
}

func paidOpenAIResponse(t *testing.T, kind string) *http.Response {
	t.Helper()
	text := `{"reply":"OK"}`
	if kind == "invalid" {
		text = "OK"
	}
	if kind == "plain" {
		text = "answer"
	}
	encoded, err := json.Marshal(text)
	require.NoError(t, err)
	body := `{"id":"resp_fixture","object":"response","status":"completed","model":"future-model-2026-12-18","service_tier":"default","tools":[],"output":[{"type":"reasoning"},{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":` + string(encoded) + `}]}],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":8},"output_tokens":12,"output_tokens_details":{"reasoning_tokens":6},"total_tokens":44}}`
	status := http.StatusOK
	switch kind {
	case "missing":
		body = strings.Replace(body, `"cached_tokens":8`, ``, 1)
	case "overflow":
		body = strings.Replace(body, `"cached_tokens":8`, `"cached_tokens":33`, 1)
	case "zero":
		body = strings.Replace(body, `"cached_tokens":8`, `"cached_tokens":0`, 1)
	case "audio":
		body = strings.Replace(body, `"cached_tokens":8`, `"cached_tokens":8,"audio_tokens":4`, 1)
	case "reasoning":
		body = strings.Replace(body, `"reasoning_tokens":6`, `"reasoning_tokens":13`, 1)
	case "alias":
		body = strings.Replace(body, paidOpenAISnapshot, paidOpenAIModel, 1)
	case "wrong":
		body = strings.Replace(body, paidOpenAISnapshot, "future-model-2026-12-19", 1)
	case "tier":
		body = strings.Replace(body, "default", "flex", 1)
	case "limit":
		body = strings.NewReplacer(`"output_tokens":12`, `"output_tokens":65`, `"total_tokens":44`, `"total_tokens":97`).Replace(body)
	case "retry":
		status = http.StatusTooManyRequests
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestPlatformOpenAITextGuard(t *testing.T) {
	cfg := GuardConfig{Adapter: AdapterOpenAIResponses, ProviderID: "openai", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		Endpoint: credential.OfficialOpenAIBaseURL, ModelID: paidOpenAIModel, ResponseModelID: paidOpenAISnapshot,
		MaximumOutputTokens: 64, MaximumRequestBytes: 8192, MaximumResponseBytes: 16384, Timeout: time.Second,
		BillingUsageVersion: "openai-text-v1", platformCachedPrice: true, operation: ai.OperationAIWorkbenchChatPlan,
		plainMessages: []ai.PlainReplyMessage{{Role: "system", Content: "task"}, {Role: "user", Content: "first"}, {Role: "assistant", Content: "earlier"}, {Role: "user", Content: "question"}}}
	for _, bad := range []func(*GuardConfig){
		func(g *GuardConfig) { g.Endpoint = paidBailianURL },
		func(g *GuardConfig) { g.MaximumOutputTokens = 15 },
		func(g *GuardConfig) { g.operation = ai.OperationProductContentDecision },
		func(g *GuardConfig) { g.UsageOnly = true },
		func(g *GuardConfig) { g.BillingUsageVersion = ai.ReferenceTextTotalsV1 },
		func(g *GuardConfig) { g.registeredResponsesReasoning = ai.RegisteredResponsesReasoningNone },
	} {
		invalid := cfg
		bad(&invalid)
		_, err := NewGuardedClient(invalid, nil, func(context.Context) error { return nil })
		require.Error(t, err)
	}
	calls := 0
	var guard *GuardedClient
	var err error
	guard, err = NewGuardedClient(cfg, openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		raw, e := io.ReadAll(req.Body)
		require.NoError(t, e)
		require.Contains(t, string(raw), "earlier")
		require.NotContains(t, string(raw), "stream")
		require.NotContains(t, string(raw), "changed")
		require.False(t, validWire([]byte(strings.Replace(string(raw), "earlier", "changed", 1)), guard.cfg))
		require.False(t, validWire([]byte(strings.Replace(string(raw), "{", `{"tools":[],`, 1)), guard.cfg))
		return paidOpenAIResponse(t, "plain"), nil
	}), func(context.Context) error { return nil })
	require.NoError(t, err)
	cfg.plainMessages[2].Content = "changed"
	ctx := WithPlainReplyPreview(t.Context(), func(context.Context, string) { t.Error("unexpected stream") })
	component, err := NewComponent(ctx, ComponentConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, APIKey: "fake", AdapterPolicyVersion: cfg.AdapterPolicyVersion, MaximumOutputTokens: cfg.MaximumOutputTokens}, guard)
	require.NoError(t, err)
	out, err := generatePlainMessages(ctx, component, guard)
	require.NoError(t, err)
	require.Equal(t, "answer", out.Content)
	_, err = generatePlainMessages(ctx, component, guard)
	require.Error(t, err)
	require.Equal(t, 1, calls)
}

func TestPlatformOpenAITextProbe(t *testing.T) {
	base := credential.OfficialOpenAIBaseURL
	wire, ok := NewPlatformOpenAITextTestWire(base, paidOpenAIModel, paidOpenAISnapshot, 96)
	require.True(t, ok)
	old, ok := NewPlatformTestWire("openai", base, paidOpenAIModel, paidOpenAISnapshot, 96)
	require.True(t, ok)
	require.NotEqual(t, wire.Digest(), old.Digest())
	for _, bad := range []struct {
		base, model, snapshot string
		n                     int
	}{
		{base + "/extra", paidOpenAIModel, "", 96}, {base, paidOpenAIModel, "", 15}, {base, paidOpenAIModel, "", 193}, {base, "gpt-5.4-mini", "", 33}, {base, paidOpenAIModel, "gpt-5.4-mini", 16},
	} {
		_, ok = NewPlatformOpenAITextTestWire(bad.base, bad.model, bad.snapshot, bad.n)
		require.False(t, ok)
	}
	for _, kind := range []string{"snapshot", "alias", "wrong", "missing", "overflow", "reasoning", "audio", "invalid", "tier", "retry"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			var count map[string]any
			transport := openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				var body map[string]any
				require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
				require.Equal(t, paidOpenAIModel, body["model"])
				require.Equal(t, map[string]any{"format": map[string]any{"type": "json_object"}}, body["text"])
				if calls == 1 {
					require.Equal(t, base+"/responses/input_tokens", req.URL.String())
					require.Len(t, body, 4)
					count = body
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"object":"response.input_tokens","input_tokens":32}`))}, nil
				}
				require.Equal(t, base+"/responses", req.URL.String())
				require.Len(t, body, 8)
				require.Equal(t, "default", body["service_tier"])
				require.EqualValues(t, 96, body["max_output_tokens"])
				require.Equal(t, false, body["store"])
				require.Equal(t, false, body["background"])
				for k, v := range count {
					require.Equal(t, v, body[k])
				}
				return paidOpenAIResponse(t, kind), nil
			})
			gate := func(context.Context) bool { return true }
			n, reason := CountPlatformTestInput(t.Context(), wire, "fake", gate, transport)
			require.Empty(t, reason)
			require.EqualValues(t, 32, n)
			out := SendPlatformTest(t.Context(), wire, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), gate, transport)
			require.Equal(t, 2, calls)
			require.Equal(t, kind == "snapshot" || kind == "alias", out.Passed)
			require.Equal(t, out.Passed, out.ReplyOK)
			require.Equal(t, out.Passed || kind == "invalid", out.Usage.Known)
			if out.Usage.Known {
				require.EqualValues(t, 8, out.CachedTokens)
			}
		})
	}
}
