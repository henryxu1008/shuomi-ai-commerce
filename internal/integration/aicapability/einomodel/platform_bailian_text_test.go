package einomodel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

const paidBailianURL = "https://trial.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

type paidBailianReader struct {
	*channelReaderFixture
	special int
}

func (r *paidBailianReader) ResolvePlatformBailianText(_ context.Context, id, ref string) (credential.Secret, error) {
	r.special++
	if r.secret.Metadata.ConnectionID != id || r.secret.Metadata.Reference != ref {
		return credential.Secret{}, credential.ErrChanged
	}
	return r.secret, nil
}

func paidBailianFixture(t *testing.T) (*OrganizationRouteResolver, *changingPolicies, *paidBailianReader) {
	t.Helper()
	id := ai.ScopedCommandID("uc-", "conn", "platform", "actor", "scope")
	reader := &paidBailianReader{channelReaderFixture: testChannelReader(credential.PlatformOwner, id, paidBailianURL)}
	m := reader.secret.Metadata
	m.Provider, m.Region, m.Channel = "bailian", "cn-beijing", providerpreset.PlatformBailianTextSetup
	reader.secret.Metadata = m.WithIdentity()
	p := testTextProfile(paidBailianURL)
	p.ClientName = ai.PlatformTextBindingID(id, "future-model")
	p.ProviderID, p.ModelID, p.AdapterPolicyVersion = "bailian", "future-model", ai.PlatformBailianTextPolicy
	p.UsageMappingVersion, p.BillingMode = ai.ReferenceTextTotalsV1, ai.ModelPlatformPoints
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	p.OfficialTariff.Currency, p.OfficialTariff.Model, p.OfficialTariff.Channel, p.OfficialTariff.UsageVersion = "CNY", p.ModelID, m.Channel, p.UsageMappingVersion
	p.CostPricingVersion = p.OfficialTariff.PriceVersion
	policy := fixtureChannelPolicy(p, reader.channelReaderFixture)
	policy.CredentialOwner = credential.PlatformOwner
	policy.PlatformTextOrganization = "tenant"
	policy.TextPurposeSpendLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 61440, MaximumMicropoints: 10000000}
	live := &changingPolicies{policy: policy}
	resolver, err := NewManagedOrganizationRouteResolver(reader, live)
	require.NoError(t, err)
	return resolver, live, reader
}

func TestPlatformBailianTextRouting(t *testing.T) {
	resolver, live, reader := paidBailianFixture(t)
	in := ai.TextInputIdentity{OrganizationID: "tenant", Operation: ai.OperationAIWorkbenchChatPlan}
	_, err := resolver.Resolve(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, 1, reader.special)
	require.Zero(t, reader.reads)
	in.ChatPlainReply = true
	route, err := resolver.Resolve(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, ai.PlainReplyOutput, route.Profile.OutputSchemaVersion)
	require.Equal(t, ai.PlainTextReplyPrompt, route.Profile.PromptVersion)
	wrong := route.Profile
	wrong.PromptVersion = ai.PlainReplyPrompt
	require.False(t, ValidRouteShape(wrong, in.Operation))
	in.ChatPlainReply = false
	for _, bad := range []ai.TextInputIdentity{
		{OrganizationID: "tenant", Operation: ai.OperationProductContentDecision},
		{OrganizationID: "other", Operation: in.Operation},
		{OrganizationID: "tenant", Operation: ai.OperationProductSelectionDecision},
		{OrganizationID: "tenant", Operation: ai.OperationProductResearchDecision},
		{OrganizationID: "tenant", Operation: in.Operation, ChatTextSkill: true},
	} {
		_, err = resolver.Resolve(t.Context(), bad)
		require.Error(t, err)
	}
	live.policy.CredentialOwner = ""
	_, err = resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	require.Equal(t, 2, reader.special)
	require.Zero(t, reader.reads)
}

func paidBailianResponse(text string) *http.Response {
	body, _ := json.Marshal(map[string]any{
		"object": "chat.completion", "model": "future-model",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": text}}},
		"usage":   map[string]int{"prompt_tokens": 32, "completion_tokens": 6, "total_tokens": 38},
	})
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(body)))}
}

func paidBailianThinkingResponse(t *testing.T, kind string) *http.Response {
	t.Helper()
	r := paidBailianResponse(`{"reply":"OK"}`)
	raw, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	body := string(raw)
	switch kind {
	case "reasoning-count":
		body = strings.Replace(body, `"usage":{`, `"usage":{"completion_tokens_details":{"reasoning_tokens":3},`, 1)
	case "reasoning-text":
		body = strings.Replace(body, `"message":{`, `"message":{"reasoning_content":"thinking",`, 1)
	default:
		t.Fatal("unknown fixture")
	}
	require.NotEqual(t, string(raw), body)
	r.Body = io.NopCloser(strings.NewReader(body))
	return r
}

func TestPlatformBailianTextExecution(t *testing.T) {
	for _, purpose := range []string{"plain", "plan", "content", "bad-output", "store", "no-usage", "wrong-model", "over-bound", "reasoning-count", "reasoning-text", "revoked", "spend-cap", "fixed-plan", "fixed-content", "fixed-title", "fixed-point-cap"} {
		t.Run(purpose, func(t *testing.T) {
			resolver, live, _ := paidBailianFixture(t)
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
			if purpose == "plain" {
				in.ChatPlainReply = true
				in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, CostMicros: 61440, ModelCalls: 1, Currency: "USD"}
			}
			if purpose == "content" || purpose == "fixed-content" {
				in.Operation = ai.OperationProductContentDecision
				in.AgentRunID = "run"
				live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-content-agent-v1", "product-content-action-v1"
			}
			if purpose == "fixed-title" {
				in.Operation, in.AgentRunID = ai.OperationProductAgentDecision, "title-run"
				live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
			}
			if purpose == "store" {
				resolver = resolver.WithChatStoreIntent("tenant")
				in.Operation = ai.OperationAIWorkbenchStoreRoute
				in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
			}
			route, err := resolver.Resolve(t.Context(), in)
			require.NoError(t, err)
			in.Profile = route.Profile
			in.Budget = ai.MiniTextBudget(in.Profile, 20000, 61440, 1, 10000000)
			if strings.HasPrefix(purpose, "fixed-") {
				in.Budget = ai.TextBudgetRequest{}
			}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			calls := 0
			e := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, Authorize: func(context.Context, ai.TextInputIdentity) error { return nil },
				BaseTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					calls++
					result := paidBailianResponse(`{"reply":"done"}`)
					switch purpose {
					case "plain":
						return paidBailianResponse("answer"), nil
					case "bad-output":
						return paidBailianResponse("oops"), nil
					case "reasoning-count", "reasoning-text":
						return paidBailianThinkingResponse(t, purpose), nil
					case "no-usage", "wrong-model", "over-bound":
						raw, err := io.ReadAll(result.Body)
						require.NoError(t, err)
						body := string(raw)
						switch purpose {
						case "no-usage":
							body = strings.Replace(body, "usage", "no_usage", 1)
						case "wrong-model":
							body = strings.Replace(body, "future-model", "another", 1)
						case "over-bound":
							body = strings.NewReplacer(`"completion_tokens":6`, `"completion_tokens":65`, `"total_tokens":38`, `"total_tokens":97`).Replace(body)
						}
						result.Body = io.NopCloser(strings.NewReader(body))
					}
					return result, nil
				})}
			if purpose == "spend-cap" {
				live.policy.TextPurposeSpendLimits.MaximumCostMicros = 1
			}
			if purpose == "fixed-point-cap" {
				live.policy.TextPurposeSpendLimits.MaximumMicropoints = 1
			}
			_, err = e.GenerateWithGates(t.Context(), in, quote, func(string) error { return nil }, func(context.Context) error {
				if purpose == "revoked" {
					live.policy.PlatformTextOrganization = "other"
				}
				return nil
			}, func(context.Context) (func(), error) { return func() {}, nil })
			switch purpose {
			case "spend-cap", "revoked", "fixed-point-cap":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, calls)
				if purpose != "revoked" {
					require.Empty(t, ledger.records)
				} else {
					require.Len(t, ledger.records, 2)
					require.Equal(t, "rejected_before_dispatch", ledger.records[1].ErrorCode)
				}
				return
			case "no-usage", "wrong-model", "over-bound", "reasoning-count", "reasoning-text":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, calls)
				require.Len(t, ledger.records, 1)
				return
			case "bad-output":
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
			require.Equal(t, quote.MaximumTokens, terminal.MaximumPromptTokens+terminal.MaximumCompletionTokens)
			if strings.HasPrefix(purpose, "fixed-") {
				require.Equal(t, in.Profile.MaximumCompletionTokens, terminal.MaximumCompletionTokens)
			}
			require.EqualValues(t, 38, terminal.TotalTokens)
			require.True(t, terminal.UsageKnown)
			require.Equal(t, ai.ReferenceTextTotalsV1, terminal.BillableUsage.MappingVersion)
			require.Equal(t, "CNY", terminal.OfficialTariff.Currency)
			require.Equal(t, "USD", terminal.Currency)
		})
	}
}

func TestPlatformBailianJSONProbeRejectsThinking(t *testing.T) {
	wire, ok := NewPlatformBailianTextTestWire(paidBailianURL, "future-model", 32)
	require.True(t, ok)
	for _, kind := range []string{"reasoning-count", "reasoning-text"} {
		t.Run(kind, func(t *testing.T) {
			sent := 0
			out := SendPlatformTest(t.Context(), wire, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return true }, openAIProbeTransport(func(*http.Request) (*http.Response, error) {
				sent++
				return paidBailianThinkingResponse(t, kind), nil
			}))
			require.Equal(t, 1, sent)
			require.True(t, out.Sent)
			require.False(t, out.Passed)
			require.False(t, out.Usage.Known)
			require.Equal(t, "probe_usage_unverified", out.Status)
		})
	}
}

func TestPlatformBailianJSONProbe(t *testing.T) {
	wire, ok := NewPlatformBailianTextTestWire(paidBailianURL, "future-model", 32)
	require.True(t, ok)
	old, ok := NewPlatformTestWire("bailian", paidBailianURL, "future-model", "", 32)
	require.True(t, ok)
	require.NotEqual(t, old.Digest(), wire.Digest())
	for _, text := range []string{`{"reply":"OK"}`, "OK", `{"reply":"ok"}`, `{"reply":" OK "}`, `{"reply":"OK","extra":true}`, `{"reply":"OK","reply":"OK"}`} {
		sent := 0
		out := SendPlatformTest(t.Context(), wire, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return true }, openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
			sent++
			require.Equal(t, paidBailianURL+"/chat/completions", req.URL.String())
			var body map[string]any
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			require.Len(t, body, 5)
			require.Equal(t, false, body["enable_thinking"])
			require.EqualValues(t, 32, body["max_completion_tokens"])
			require.Equal(t, map[string]any{"type": "json_object"}, body["response_format"])
			return paidBailianResponse(text), nil
		}))
		require.Equal(t, 1, sent)
		require.True(t, out.Usage.Known)
		require.Equal(t, text == `{"reply":"OK"}`, out.Passed)
		require.Equal(t, out.Passed, out.ReplyOK)
	}
}

func TestPlatformBailianTextSDK(t *testing.T) {
	for _, purpose := range []string{"plain", "plan", "content"} {
		t.Run(purpose, func(t *testing.T) {
			cfg := GuardConfig{Adapter: AdapterOpenAICompatible, ProviderID: "bailian", AdapterPolicyVersion: ai.PlatformBailianTextPolicy, Endpoint: paidBailianURL,
				ModelID: "future-model", MaximumOutputTokens: 266, MaximumRequestBytes: 32768, MaximumResponseBytes: 65536, Timeout: time.Second, BillingUsageVersion: ai.ReferenceTextTotalsV1, operation: ai.OperationAIWorkbenchChatPlan}
			if purpose == "content" {
				cfg.operation = ai.OperationProductContentDecision
			}
			system := "task" + ai.PlatformTextJSONInstruction
			if purpose == "plain" {
				cfg.plainMessages = []ai.PlainReplyMessage{{Role: "system", Content: "plain"}, {Role: "user", Content: "before"}, {Role: "assistant", Content: "answer"}, {Role: "user", Content: "question"}}
			} else {
				cfg.responsesInput = &boundVisionText{System: system, Prompt: "question"}
			}
			calls := 0
			guard, err := NewGuardedClient(cfg, openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, paidBailianURL+"/chat/completions", req.URL.String())
				raw, e := io.ReadAll(req.Body)
				require.NoError(t, e)
				var body map[string]any
				require.NoError(t, json.Unmarshal(raw, &body))
				require.Equal(t, false, body["enable_thinking"])
				require.EqualValues(t, 256, body["max_completion_tokens"])
				require.NotContains(t, body, "max_tokens")
				require.False(t, validWire([]byte(strings.Replace(string(raw), "question", "another", 1)), cfg))
				require.False(t, validWire([]byte(strings.Replace(string(raw), "{", `{"tools":[],`, 1)), cfg))
				if purpose == "plain" {
					require.Len(t, body["messages"], 4)
					require.NotContains(t, body, "response_format")
					return paidBailianResponse("answer"), nil
				}
				require.Len(t, body["messages"], 2)
				require.Equal(t, map[string]any{"type": "json_object"}, body["response_format"])
				return paidBailianResponse(`{"result":"answer"}`), nil
			}), func(context.Context) error { return nil })
			require.NoError(t, err)
			component, err := NewComponent(t.Context(), ComponentConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, APIKey: "fake", AdapterPolicyVersion: cfg.AdapterPolicyVersion, MaximumOutputTokens: cfg.MaximumOutputTokens}, guard)
			require.NoError(t, err)
			send := func() (TextOutput, error) {
				if purpose == "plain" {
					return generatePlainMessages(t.Context(), component, guard)
				}
				return GenerateText(t.Context(), component, system, "question", guard)
			}
			output, err := send()
			require.NoError(t, err)
			require.True(t, output.Usage.Known)
			require.EqualValues(t, 38, output.Usage.TotalTokens)
			require.Equal(t, ai.ReferenceTextTotalsV1, output.Usage.BillableUsage.MappingVersion)
			_, err = send()
			require.Error(t, err)
			require.Equal(t, 1, calls)
		})
	}
}
