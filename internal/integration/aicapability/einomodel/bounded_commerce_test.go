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

func TestBoundedCommerceProbe(t *testing.T) {
	for _, template := range append(providerpreset.Templates(), providerpreset.PlatformBailianTextSetup, credential.EnterpriseBailianCatalog, providerpreset.PlatformGRSaiTextSetup) {
		t.Run(template, func(t *testing.T) {
			p, preset := providerpreset.PlatformTextProfile(template)
			model, provider, base, path := "future-model", "bailian", paidBailianURL, paidBailianURL+"/chat/completions"
			if template == credential.EnterpriseBailianCatalog {
				base = credential.EnterpriseBailianInferenceBase(credential.EnterpriseBailianCatalogBase("llm-synthetic"))
				path = base + "/chat/completions"
			} else if preset {
				if p.Broker {
					_, ok := NewBoundedCommerceTestWire(p.BillingService, p.BaseURL(), model, template)
					require.False(t, ok)
					if p.BillingService != "openrouter" {
						return
					}
					model = "vendor/future-model"
				}
				provider, base, path = p.BillingService, p.BaseURL(), presetEndpoint(p, model)
			}
			_, ok := NewBoundedCommerceTestWire("openai", base, model, template)
			require.False(t, ok)
			_, ok = NewBoundedCommerceTestWire(provider, base+"/bad", model, template)
			require.False(t, ok)
			w, ok := NewBoundedCommerceTestWire(provider, base, model, template)
			require.True(t, ok)
			require.Len(t, w.Digest(), 64)
			require.Empty(t, w.wire.countBody)
			for _, mode := range []string{"exact", "plain", "duplicate", "wrong-attribute", "wrong-model", "missing-usage", "denied"} {
				n := 0
				out := SendPlatformTest(t.Context(), w, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return mode != "denied" }, openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
					n++
					require.Equal(t, path, r.URL.String())
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.LessOrEqual(t, len(body)+128, ai.CommerceActionTestInput)
					require.Contains(t, string(body), "Fixture bin")
					var fields map[string]any
					require.NoError(t, json.Unmarshal(body, &fields))
					require.NotContains(t, fields, "tools")
					if !preset {
						require.EqualValues(t, ai.CommerceActionTestOutput-ai.BailianPlainChatVerificationOutputTolerance, fields["max_completion_tokens"])
						require.Equal(t, false, fields["enable_thinking"])
					}
					text := commercePrepareTestExpected
					switch mode {
					case "plain":
						text = `{"reply":"OK"}`
					case "duplicate":
						text = strings.Replace(text, `"quantity":0`, `"quantity":1,"quantity":0`, 1)
					case "wrong-attribute":
						text = strings.Replace(text, "Blue", "", 1)
					}
					resp := presetReply(p.Protocol, text)
					raw, err := io.ReadAll(resp.Body)
					require.NoError(t, err)
					reply := string(raw)
					if provider == "openrouter" {
						reply = strings.Replace(reply, `"model":"future-model"`, `"model":"vendor/future-model","provider":"vendor"`, 1)
					}
					switch mode {
					case "wrong-model":
						reply = strings.Replace(reply, model, "other-model", 1)
					case "missing-usage":
						reply = strings.Replace(reply, "usage", "omitted", 1)
					}
					resp.Body = io.NopCloser(strings.NewReader(reply))
					return resp, nil
				}))
				if mode == "denied" {
					require.Zero(t, n)
					require.False(t, out.Sent)
					continue
				}
				require.Equal(t, 1, n)
				require.True(t, out.Sent)
				require.Equal(t, mode == "exact", out.Passed, mode)
				require.Equal(t, out.Passed, out.ReplyOK)
				require.Equal(t, mode != "missing-usage" && mode != "wrong-model", out.Usage.Known, mode)
				if out.Passed {
					require.Equal(t, model, out.ResponseModel)
				}
			}
		})
	}
}

func TestBoundedCommerceGuardedSDK(t *testing.T) {
	for _, template := range []string{providerpreset.PlatformBailianTextSetup, "deepseek-official-chat-v1", "anthropic-official-messages-v1", "google-gemini-content-v1"} {
		t.Run(template, func(t *testing.T) {
			p, preset := providerpreset.PlatformTextProfile(template)
			system := ai.BoundedCommerceSystem("business system")
			cfg := GuardConfig{Adapter: AdapterOpenAICompatible, ProviderID: "bailian", AdapterPolicyVersion: ai.PlatformBailianTextPolicy, Endpoint: paidBailianURL,
				ModelID: "future-model", ResponseModelID: "future-model", MaximumOutputTokens: 266, MaximumRequestBytes: 16384, MaximumResponseBytes: 65536, Timeout: time.Second, BillingUsageVersion: ai.ReferenceTextTotalsV1,
				operation: ai.OperationCommerceGoalDecision, commerceSchema: ai.CommerceDecisionSchemaV2, boundedCommerceInput: 16384 + 128, responsesInput: &boundVisionText{System: system, Prompt: "question"}}
			path := paidBailianURL + "/chat/completions"
			if preset {
				cfg.Adapter, cfg.ProviderID, cfg.AdapterPolicyVersion, cfg.Endpoint = AdapterKind(p.Protocol), p.BillingService, ai.PlatformPresetTextPolicy, p.BaseURL()
				path = presetEndpoint(p, cfg.ModelID)
			}
			var serialized int64
			for _, scenario := range []string{"platform", "owned", "short-by-one"} {
				owned := scenario == "owned"
				if scenario == "short-by-one" {
					cfg.boundedCommerceInput = serialized + 128 - 1
				}
				cfg.ownedText, cfg.UsageOnly, cfg.directSettlement = owned, owned, !owned
				bad := cfg
				bad.directSettlement = owned
				require.False(t, bad.validDecisionFormat())
				bad = cfg
				bad.boundedCommerceInput = 0
				require.False(t, bad.validDecisionFormat())
				bad = cfg
				bad.responsesInput = &boundVisionText{System: "missing action schema" + ai.PlatformTextJSONInstruction, Prompt: "question"}
				require.False(t, bad.validDecisionFormat())
				calls, gates := 0, 0
				guard, err := NewGuardedClient(cfg, openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, path, r.URL.String())
					raw, e := io.ReadAll(r.Body)
					require.NoError(t, e)
					require.Contains(t, string(raw), "commerce_action_v2")
					serialized = int64(len(raw))
					require.False(t, validWire([]byte(strings.Replace(string(raw), "question", "tamper", 1)), cfg))
					require.False(t, validWire([]byte(strings.Replace(string(raw), "{", `{"tools":[],`, 1)), cfg))
					return presetReply(p.Protocol, commercePrepareTestExpected), nil
				}), func(context.Context) error { gates++; return nil })
				require.NoError(t, err)
				component, err := NewComponent(t.Context(), ComponentConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID, Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, APIKey: "fake", AdapterPolicyVersion: cfg.AdapterPolicyVersion, MaximumOutputTokens: cfg.MaximumOutputTokens, commerceDecision: true, commerceSchema: ai.CommerceDecisionSchemaV2}, guard)
				require.NoError(t, err)
				out, err := GenerateText(t.Context(), component, system, "question", guard)
				if scenario == "short-by-one" {
					require.Error(t, err)
					require.Zero(t, calls)
					require.Zero(t, gates)
					continue
				}
				require.NoError(t, err)
				require.Equal(t, commercePrepareTestExpected, out.Content)
				require.Equal(t, 1, calls)
				require.Equal(t, 1, gates)
				require.True(t, out.Usage.Known)
				require.EqualValues(t, 38, out.Usage.TotalTokens)
			}
		})
	}
}

func TestBoundedCommerceExecution(t *testing.T) {
	for _, provider := range []string{"bailian", "deepseek-official-chat-v1", "anthropic-official-messages-v1", "google-gemini-content-v1"} {
		for _, scenario := range []string{"owned", "platform", "revoked", "no-funds", "missing-usage", "invalid"} {
			t.Run(provider+"/"+scenario, func(t *testing.T) {
				owned := scenario == "owned"
				var resolver *OrganizationRouteResolver
				var live *changingPolicies
				var metadata *ownedTextReader
				if owned {
					resolver, live, metadata = ownedTextFixture(t, provider)
				} else {
					var base *channelReaderFixture
					if provider == "bailian" {
						r, l, reader := paidBailianFixture(t)
						resolver, live, base = r, l, reader.channelReaderFixture
					} else {
						r, l, reader := presetFixture(t, provider)
						resolver, live, base = r, l, reader.channelReaderFixture
					}
					metadata = &ownedTextReader{channelReaderFixture: base}
					resolver = resolver.WithPlainReplyMetadata(metadata)
				}
				p := &live.policy.Profile
				m := metadata.secret.Metadata
				d, preset := providerpreset.PlatformTextProfile(m.Channel)
				currency, endpoint := "CNY", m.BaseURL
				if preset {
					currency = d.Currency
				} else if owned {
					endpoint = credential.EnterpriseBailianInferenceBase(m.BaseURL)
				}
				protocol, _ := ai.CommerceProtocolForSchema(ai.CommerceDecisionSchemaV2)
				p.PromptVersion, p.OutputSchemaVersion = protocol.Prompt, protocol.Schema
				p.MaximumPromptTokens, p.MaximumCompletionTokens, p.MaximumInputBytes = 16384, 4096, 16384
				p.CommerceExecutionVersion = ai.CommerceExecutionBoundedV1
				p.OwnedTextEvidence, p.OwnedTextSnapshot, p.OwnedInferenceDigest = "", "", ""
				p.ModelID = "future-model"
				p.OwnedCommerceAction = ai.OwnedCommerceActionEvidence{SchemaVersion: protocol.Schema,
					Capacity:     ai.NewBoundedCommerceCapacity(m.Provider, m.Channel, p.ModelID, p.EndpointIdentityDigest, endpointDigest(endpoint), currency, strings.Repeat("a", 64), 16384, time.Now()),
					ReceiptProof: ai.ScopedCommandID("ability-", "action", m.OrganizationID, p.ConnectionID, p.ModelID), RegisteredModel: p.ModelID, ModelVersion: "v1", CredentialRevision: 1, RegistrationRevision: 1, PriceMaxInput: 16384, InputMicros: 1000000, OutputMicros: 1000000}
				grant := &ai.InvocationTaskBudget{Qualification: strings.Repeat("b", 64)}
				alloc := ai.TextBudgetRequest{AllocationVersion: ai.CommerceCountedAllocationV1, TokensRemaining: 32000, ModelCallsRemaining: 2}
				if owned {
					p.ClientName = ai.ScopedCommandID("um-commerce-", "purpose", "tenant", p.ConnectionID, p.ModelID)
				} else {
					p.PlatformTextLimits = live.policy.TextPurposeSpendLimits
					p.OfficialTariff.Rates = ai.OfficialModelRates{InputText: 1000000, OutputText: 1000000}
					if currency == "CNY" {
						p.CommerceFXMicros, p.CommerceFXVersion = 7000000, "fixture-fx"
						grant.CommerceFXMicros, grant.CommerceFXVersion = p.CommerceFXMicros, p.CommerceFXVersion
						p.CostPricingVersion = ai.CommerceCostVersion(p.ProviderID, p.ConnectionID, p.OfficialTariff.PriceVersion, p.CommerceFXVersion)
						p.InputMicrosPerMillion, p.OutputMicrosPerMillion, _ = ai.CommerceUSDRates(1000000, 1000000, p.CommerceFXMicros)
					}
					grant.MaxCostMicros, grant.MaxMicropoints = 61440, 10000000
					alloc.CostMicrosRemaining, alloc.PointsRemaining = 61440, 10000000
				}
				require.True(t, p.BoundedCommerceAction())
				require.False(t, p.UsesRemoteCommerceCount())
				require.NoError(t, p.Validate())
				in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", AgentRunID: "run", InvocationID: "run:step:1", Operation: ai.OperationCommerceGoalDecision, System: "strict action", Prompt: "synthetic request", Profile: *p, CommerceTaskBudget: grant, Budget: alloc}
				q, err := ai.QuoteText(in)
				require.NoError(t, err)
				if owned {
					// 16,384 is a shared context, including serialized schema and the reply.
					larger := in
					larger.Prompt += strings.Repeat("a", 15000-int(q.EffectiveBudget.BillableInputTokens))
					near, err := ai.QuoteText(larger)
					require.NoError(t, err)
					require.EqualValues(t, 15000, near.EffectiveBudget.BillableInputTokens)
					require.EqualValues(t, 1384, near.EffectiveBudget.OutputTokens)
					larger.Prompt += strings.Repeat("b", 1384)
					_, err = ai.QuoteText(larger)
					require.Error(t, err)
				}
				ledger := &commerceDirectLedger{test: t, scenario: scenario}
				calls, permits := 0, 0
				send := openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					require.True(t, ledger.claimed)
					require.Equal(t, 1, permits)
					require.Equal(t, !owned, ledger.checks == 1)
					calls++
					body, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.Contains(t, string(body), "commerce_action_v2")
					require.LessOrEqual(t, int64(len(body)+128), q.EffectiveBudget.BillableInputTokens)
					require.LessOrEqual(t, int64(len(body)), q.EffectiveBudget.WireBytes)
					resp := presetReply(d.Protocol, commercePrepareTestExpected)
					if scenario == "missing-usage" {
						raw, _ := io.ReadAll(resp.Body)
						resp.Body = io.NopCloser(strings.NewReader(strings.Replace(string(raw), "usage", "omitted", 1)))
					}
					return resp, nil
				})
				e := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(ctx context.Context, i ai.TextInputIdentity) (QualifiedRoute, error) {
					require.True(t, ledger.claimed)
					return resolver.Resolve(ctx, i)
				}, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata, Authorize: func(context.Context, ai.TextInputIdentity) error { return nil }, AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil }}
				if !preset {
					e.BaseTransport = send
				} else if owned {
					e.OwnedPresetTransport = send
				} else {
					e.PresetTransport = send
				}
				out, err := e.GenerateWithGates(t.Context(), in, q, func(s string) error {
					if scenario == "invalid" || s != commercePrepareTestExpected {
						return ErrInvalid
					}
					return nil
				}, func(context.Context) error { return nil }, func(context.Context) (func(), error) {
					permits++
					if scenario == "revoked" {
						live.policy.CredentialOwner = ""
					}
					return nil, nil
				})
				switch scenario {
				case "revoked", "no-funds":
					require.ErrorIs(t, err, ErrNotDispatched)
					require.Zero(t, calls)
					require.Len(t, ledger.records, 2)
					require.True(t, ledger.records[1].NotSent())
					return
				case "missing-usage":
					require.ErrorIs(t, err, ErrOutcomeUnknown)
					require.Len(t, ledger.records, 1)
					require.Equal(t, 1, calls)
					return
				case "invalid":
					require.ErrorIs(t, err, ErrObservedInvalidSettled)
				default:
					require.NoError(t, err)
				}
				require.Equal(t, 1, calls)
				require.EqualValues(t, 38, out.Usage.TotalTokens)
				require.Len(t, ledger.records, 2)
				require.Equal(t, !owned, ledger.records[1].SettlementVersion == ai.InvocationDirectSettlementV1)
				require.Equal(t, ai.ReferenceTextTotalsV1, ledger.records[1].BillableUsage.MappingVersion)
			})
		}
	}
}
