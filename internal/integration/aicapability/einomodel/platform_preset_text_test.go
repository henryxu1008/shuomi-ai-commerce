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

func presetReply(protocol, text string) *http.Response {
	var data any
	switch protocol {
	case "google-generate-content":
		data = map[string]any{"modelVersion": "models/future-model", "candidates": []any{map[string]any{"finishReason": "STOP", "content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": text}}}}}, "usageMetadata": map[string]int{"promptTokenCount": 32, "candidatesTokenCount": 5, "thoughtsTokenCount": 1, "totalTokenCount": 38}}
	case "claude-native":
		data = map[string]any{"model": "future-model", "type": "message", "role": "assistant", "stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": text}}, "usage": map[string]int{"input_tokens": 32, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 6}}
	default:
		return paidBailianResponse(text)
	}
	b, _ := json.Marshal(data)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(b)))}
}

func TestPresetTextTestWire(t *testing.T) {
	for _, template := range providerpreset.Templates() {
		if template == "siliconflow-cn-chat-v1" || template == "openrouter-chat-v1" {
			continue
		}
		t.Run(template, func(t *testing.T) {
			p, _ := providerpreset.Lookup(template)
			_, ok := NewPresetTextTestWire(template, p.BaseURL()+"/other", "future-model", 64)
			require.False(t, ok)
			w, ok := NewPresetTextTestWire(template, p.BaseURL(), "future-model", 64)
			require.True(t, ok)
			require.Len(t, w.Digest(), 64)
			for _, mode := range []string{"ok", "wrong-model", "wrong-reply", "missing-usage", "denied"} {
				n := 0
				out := SendPlatformTest(t.Context(), w, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return mode != "denied" }, openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
					n++
					require.Equal(t, "POST", r.Method)
					require.Equal(t, p.Origin+strings.Replace(p.InferencePath, "{model}", "future-model", 1), r.URL.String())
					header, value := "Authorization", "Bearer fake"
					switch p.Protocol {
					case "claude-native":
						header, value = "X-Api-Key", "fake"
						require.Equal(t, "2023-06-01", r.Header.Get("Anthropic-Version"))
					case "google-generate-content":
						header, value = "X-Goog-Api-Key", "fake"
					}
					require.Equal(t, value, r.Header.Get(header))
					b, _ := io.ReadAll(r.Body)
					require.Contains(t, string(b), "OK")
					require.NotContains(t, string(b), "fake")
					require.Contains(t, string(b), "64")
					text := "{\"reply\":\"OK\"}"
					if mode == "wrong-reply" {
						text = "OK"
					}
					resp := presetReply(p.Protocol, text)
					raw, _ := io.ReadAll(resp.Body)
					body := string(raw)
					if mode == "missing-usage" {
						body = strings.Replace(body, "usage", "omitted", 1)
					}
					if mode == "wrong-model" {
						body = strings.Replace(body, "future-model", "drifted", 1)
					}
					resp.Body = io.NopCloser(strings.NewReader(body))
					return resp, nil
				}))
				if mode == "denied" {
					require.Zero(t, n)
					require.False(t, out.Sent)
					continue
				}
				require.Equal(t, 1, n)
				require.True(t, out.Sent)
				require.Equal(t, mode == "ok", out.Passed)
				require.Equal(t, mode == "ok", out.ReplyOK)
				require.Equal(t, mode == "ok" || mode == "wrong-reply", out.Usage.Known)
				if mode == "missing-usage" {
					require.Equal(t, 200, out.ResponseStatus)
				}
				if out.Usage.Known {
					require.EqualValues(t, 38, out.Usage.TotalTokens)
					require.EqualValues(t, 6, out.Usage.CompletionTokens)
				}
			}
		})
	}
}

type presetReader struct{ *paidBailianReader }

func (r *presetReader) ResolvePlatformPresetText(ctx context.Context, id, reference string) (credential.Secret, error) {
	return r.ResolvePlatformBailianText(ctx, id, reference)
}

func presetFixture(t *testing.T, template string) (*OrganizationRouteResolver, *changingPolicies, *presetReader) {
	t.Helper()
	desc, ok := providerpreset.PlatformTextProfile(template)
	require.True(t, ok)
	_, live, old := paidBailianFixture(t)
	reader := &presetReader{old}
	m := reader.secret.Metadata
	m.Provider, m.Region, m.Channel, m.BaseURL = desc.BillingService, desc.Region, template, desc.BaseURL()
	reader.secret.Metadata = m.WithIdentity()
	p := live.policy.Profile
	p.ProviderID, p.AdapterKind, p.AdapterPolicyVersion = m.Provider, desc.Protocol, providerpreset.PresetTextPolicy
	if desc.BillingService == "openrouter" {
		p.ModelID = "openai/future-model"
		p.OfficialTariff.Model = p.ModelID
		p.ClientName = ai.PlatformTextBindingID(m.ConnectionID, p.ModelID)
	}
	p.EndpointIdentityDigest = endpointDigest(m.BaseURL)
	p.PlatformTextLimits = live.policy.TextPurposeSpendLimits
	p.OfficialTariff.Currency, p.OfficialTariff.Channel = desc.Currency, template
	p.OfficialTariff.Rates.InputText, p.OfficialTariff.Rates.OutputText = p.InputMicrosPerMillion, p.OutputMicrosPerMillion
	policy := fixtureChannelPolicy(p, reader.channelReaderFixture)
	live.policy.Profile = policy.Profile
	live.policy.AdmittedCredentialVersion = policy.AdmittedCredentialVersion
	live.policy.AdmittedEndpointIdentityDigest = policy.AdmittedEndpointIdentityDigest
	resolver, err := NewManagedOrganizationRouteResolver(reader, live)
	require.NoError(t, err)
	return resolver, live, reader
}

func TestPresetRejectsUnpinnedSupplierAndExtraSecrets(t *testing.T) {
	for _, id := range []string{providerpreset.PlatformGRSaiTextSetup, "siliconflow-cn-chat-v1"} {
		p, _ := providerpreset.PlatformTextProfile(id)
		_, admitted := NewPresetTextTestWire(id, p.BaseURL(), "vendor/model", 64)
		require.False(t, admitted)
		resolver, live, _ := presetFixture(t, id)
		require.False(t, ValidRouteProfile(live.policy.Profile, ai.OperationAIWorkbenchChatPlan))
		_, err := resolver.Resolve(t.Context(), ai.TextInputIdentity{OrganizationID: "tenant", Operation: ai.OperationAIWorkbenchChatPlan})
		require.Error(t, err)
	}
	p, _ := providerpreset.PlatformTextService("deepseek")
	req, err := http.NewRequest(http.MethodPost, presetEndpoint(p, "future-model"), nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer synthetic")
	cfg := GuardConfig{Adapter: AdapterOpenAICompatible, ProviderID: "deepseek", ModelID: "future-model"}
	require.True(t, validPresetPath(req, cfg))
	req.Header.Add("X-Api-Key", "first")
	req.Header.Add("X-Api-Key", "second")
	require.False(t, validPresetPath(req, cfg))
}

func TestPresetRouterBoundSupplier(t *testing.T) {
	const id = "openrouter-chat-v1"
	p, _ := providerpreset.PlatformTextProfile(id)
	for _, invalid := range []string{"none", "OpenAI/model", "openai/model:free", "openai/one/two", "openai/"} {
		_, ok := NewPresetTextTestWire(id, p.BaseURL(), invalid, 64)
		require.False(t, ok, invalid)
	}
	const model = "openai/future-model"
	w, ok := NewPresetTextTestWire(id, p.BaseURL(), model, 64)
	require.True(t, ok)
	for _, supplier := range []string{"OpenAI", "", "other"} {
		out := SendPlatformTest(t.Context(), w, ai.TextTestInvocationID("router"), "synthetic", time.Now().Add(time.Minute), func(context.Context) bool { return true }, openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
			var wire struct{ Provider json.RawMessage }
			require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
			require.JSONEq(t, "{\"order\":[\"openai\"],\"only\":[\"openai\"],\"allow_fallbacks\":false,\"require_parameters\":true}", string(wire.Provider))
			resp := presetReply(p.Protocol, "{\"reply\":\"OK\"}")
			raw, _ := io.ReadAll(resp.Body)
			reply := strings.Replace(string(raw), "future-model", model, 1)
			resp.Body = io.NopCloser(strings.NewReader("{\"provider\":\"" + supplier + "\"," + reply[1:]))
			return resp, nil
		}))
		require.Equal(t, supplier == "OpenAI", out.Passed)
		require.Equal(t, supplier == "OpenAI", out.Usage.Known)
	}
}

func TestPresetGuardRejectsAmbiguousUsageAndChangedRequests(t *testing.T) {
	for _, id := range []string{"anthropic-official-messages-v1", "deepseek-official-chat-v1", "google-gemini-content-v1", "openrouter-chat-v1"} {
		t.Run(id, func(t *testing.T) {
			p, _ := providerpreset.PlatformTextProfile(id)
			model := "future-model"
			if p.BillingService == "openrouter" {
				model = "openai/" + model
			}
			cfg := GuardConfig{Adapter: AdapterKind(p.Protocol), Endpoint: p.BaseURL(), ModelID: model, AdapterPolicyVersion: providerpreset.PresetTextPolicy, ProviderID: p.BillingService,
				BillingUsageVersion: ai.ReferenceTextTotalsV1, MaximumOutputTokens: 64, operation: ai.OperationAIWorkbenchChatPlan, plainMessages: []ai.PlainReplyMessage{{Role: "system", Content: "task"}, {Role: "user", Content: "question"}}}
			raw := presetTextBody(p, model, 64, cfg.plainMessages)
			require.True(t, validWire(raw, cfg))
			for _, bad := range []string{
				strings.Replace(string(raw), "question", "altered", 1),
				strings.Replace(string(raw), "64", "65", 1),
				"{\"stream\":false," + string(raw[1:]),
				"{\"tools\":[]," + string(raw[1:]),
				"{\"tools\":null," + string(raw[1:]),
			} {
				require.False(t, validWire([]byte(bad), cfg))
			}
			cfg.Endpoint += "/other"
			require.False(t, validWire(raw, cfg))
			if p.BillingService == "openrouter" {
				return
			}
			resp := presetReply(p.Protocol, "{\"reply\":\"OK\"}")
			body, _ := io.ReadAll(resp.Body)
			for _, bad := range []string{
				"{\"service_tier\":\"flex\"," + string(body[1:]),
				"{\"error\":{\"code\":\"failed\"}," + string(body[1:]),
				strings.Replace(string(body), "future-model", "wrong-version", 1),
			} {
				u, valid, _ := observePreset([]byte(bad), cfg, exactPlatformTestReply)
				require.False(t, u.Known)
				require.False(t, valid)
			}
		})
	}
}

func TestPresetTextPlanChatAndContent(t *testing.T) {
	for _, template := range []string{"deepseek-official-chat-v1", "anthropic-official-messages-v1", "google-gemini-content-v1", "minimax-cn-chat-v1", "openrouter-chat-v1"} {
		for _, mode := range []string{"plan", "content", "title", "chat", "store", "wrong-model", "missing", "wrong-reply", "revoked", "cap"} {
			t.Run(template+"/"+mode, func(t *testing.T) {
				resolver, live, reader := presetFixture(t, template)
				in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
				bad := in
				bad.OrganizationID = "other"
				_, err := resolver.Resolve(t.Context(), bad)
				require.Error(t, err)
				bad = in
				bad.Operation = ai.OperationProductSelectionDecision
				_, err = resolver.Resolve(t.Context(), bad)
				require.Error(t, err)
				if mode == "chat" {
					in.ChatPlainReply = true
					in.PlainHistory = []ai.PlainReplyTurn{{User: "prior question", Assistant: "prior response"}}
					in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, CostMicros: 61440, ModelCalls: 1, Currency: "USD"}
				}
				if mode == "content" {
					in.Operation = ai.OperationProductContentDecision
					in.AgentRunID = "run"
					live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-content-agent-v1", "product-content-action-v1"
				}
				if mode == "title" {
					in.Operation, in.AgentRunID = ai.OperationProductAgentDecision, "title-run"
					live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-title-agent-v1", "product-title-action-v1"
				}
				if mode == "store" {
					resolver = resolver.WithChatStoreIntent("tenant")
					in.Operation = ai.OperationAIWorkbenchStoreRoute
					in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
				}
				route, err := resolver.Resolve(t.Context(), in)
				require.NoError(t, err)
				require.Equal(t, 1, reader.special)
				require.Zero(t, reader.reads)
				in.Profile = route.Profile
				if mode == "chat" || mode == "store" {
					in.Budget = ai.MiniTextBudget(in.Profile, 20000, 61440, 1, 10000000)
				}
				q, err := ai.QuoteText(in)
				require.NoError(t, err)
				require.GreaterOrEqual(t, int(q.EffectiveBudget.OutputTokens), 16)
				ledger := &recordingLedger{}
				calls := 0
				e := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, Authorize: func(context.Context, ai.TextInputIdentity) error { return nil },
					BaseTransport: openAIProbeTransport(func(*http.Request) (*http.Response, error) { t.Fatal("crossed platform transports"); return nil, nil }),
					PresetTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
						calls++
						desc, _ := providerpreset.Lookup(template)
						require.Equal(t, desc.Origin+strings.Replace(desc.InferencePath, "{model}", "future-model", 1), req.URL.String())
						b, _ := io.ReadAll(req.Body)
						require.Contains(t, string(b), "question")
						if mode == "chat" {
							require.Contains(t, string(b), "prior response")
						}
						if mode != "chat" {
							require.Contains(t, string(b), "JSON")
						}
						text := "{\"reply\":\"OK\"}"
						if mode == "chat" || mode == "wrong-reply" {
							text = "ordinary"
						}
						resp := presetReply(desc.Protocol, text)
						raw, _ := io.ReadAll(resp.Body)
						body := string(raw)
						if desc.BillingService == "openrouter" {
							body = "{\"provider\":\"OpenAI\"," + strings.Replace(body[1:], "future-model", in.Profile.ModelID, 1)
						}
						if mode == "missing" {
							body = strings.Replace(body, "usage", "unsupported", 1)
						}
						if mode == "wrong-model" {
							body = strings.Replace(body, "future-model", "other", 1)
						}
						resp.Body = io.NopCloser(strings.NewReader(body))
						return resp, nil
					})}
				if mode == "cap" {
					live.policy.TextPurposeSpendLimits.MaximumCostMicros = 1
				}
				_, err = e.GenerateWithGates(t.Context(), in, q, func(string) error { return nil }, func(context.Context) error {
					if mode == "revoked" {
						live.policy.PlatformTextOrganization = "revoked"
					}
					return nil
				}, func(context.Context) (func(), error) { return func() {}, nil })
				if mode == "revoked" || mode == "cap" {
					require.ErrorIs(t, err, ErrNotDispatched)
					require.Zero(t, calls)
					return
				}
				require.Equal(t, 1, calls, "dispatch error %v", err)
				if mode == "wrong-model" || mode == "missing" {
					require.ErrorIs(t, err, ErrOutcomeUnknown)
					require.Len(t, ledger.records, 1)
					return
				}
				if mode == "wrong-reply" {
					require.Error(t, err)
					require.Equal(t, ai.InvocationUsageObservedFailed, ledger.records[1].Outcome)
				} else {
					require.NoError(t, err)
				}
				require.Len(t, ledger.records, 2)
				term := ledger.records[1]
				require.True(t, term.UsageKnown)
				require.EqualValues(t, 38, term.TotalTokens)
				require.EqualValues(t, 32, term.BillableUsage.InputText)
				require.EqualValues(t, 6, term.BillableUsage.OutputText)
				require.Equal(t, in.Profile.OfficialTariff, term.OfficialTariff)
			})
		}
	}
}
