package einomodel

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func presetVisionInput(t *testing.T, channel string, own bool, op ai.Operation) ai.TextInputIdentity {
	t.Helper()
	desc, ok := providerpreset.PlatformTextProfile(channel)
	require.True(t, ok)
	in := singleImageExecutionInput(t)
	p := &in.Profile
	in.Operation = op
	p.AdapterPolicyVersion = ai.SharedProductVisionPolicy
	p.PromptVersion, p.OutputSchemaVersion = agentconfig.ImageAnalysisPromptVersion, agentconfig.ImageAnalysisResultVersion
	switch op {
	case ai.OperationAIWorkbenchChatImages:
		in.AgentRunID = ""
		in.Images, in.ImageContents = []ai.SingleImageInput{*in.Image}, [][]byte{in.ImageContent}
		in.Image, in.ImageContent = nil, nil
		p.AdapterPolicyVersion = ai.SharedChatVisionPolicy
		p.PromptVersion, p.OutputSchemaVersion = ai.ChatImagePromptVersion, ai.ChatImageAnswerVersion
		in.TaskBudget = ai.TextTaskBudget{Tokens: 12000, CostMicros: 100000, ModelCalls: 1, Currency: "USD"}
		in.Budget = ai.TextBudgetRequest{AllocationVersion: ai.ChatImageAllocationV1, TokensRemaining: 12000, CostMicrosRemaining: 100000, PointsRemaining: 10000000, ModelCallsRemaining: 1}
	case ai.OperationOwnProductIntake:
		p.PromptVersion, p.OutputSchemaVersion = agentconfig.OwnIntakePromptVersion, agentconfig.OwnIntakeActionVersion
	}
	p.BillingMode = ai.ModelPlatformPoints
	p.ConnectionID = ai.ScopedCommandID("uc-", "account", "org", "acct", "version")
	p.ClientName = ai.ScopedCommandID("vision-", "chat", "org", "acct", "future")
	p.ProviderID, p.ModelID, p.AdapterKind = desc.BillingService, "future", desc.Protocol
	if p.ProviderID == "openrouter" {
		p.ModelID = "source/future"
	}
	p.EndpointIdentityDigest = endpointDigest(desc.BaseURL())
	p.UsageMappingVersion = ai.ReferenceTextTotalsV1
	p.OfficialTariff.Channel, p.OfficialTariff.Model, p.OfficialTariff.Currency = channel, p.ModelID, desc.Currency
	p.OfficialTariff.UsageVersion = ai.ReferenceTextTotalsV1
	p.OfficialTariff.Rates = ai.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}
	p.CostPricingVersion = p.OfficialTariff.PriceVersion
	if own {
		if op != ai.OperationAIWorkbenchChatImages {
			p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "CNY", 100000
		}
		p.BillingMode = ai.ModelUsageOnly
		p.ClientName = ai.ScopedCommandID("um-vision-", "chat", "org", "acct", "future")
		p.Currency, p.CostPricingVersion = "", ""
		p.OfficialTariff, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = ai.OfficialModelTariff{}, 0, 0
		in.TaskBudget.CostMicros, in.TaskBudget.Currency, in.Budget.CostMicrosRemaining, in.Budget.PointsRemaining = 0, "", 0, 0
	}
	return in
}

func TestSharedVisionPresetActualWire(t *testing.T) {
	for _, channel := range providerpreset.Templates() {
		desc, ok := providerpreset.PlatformTextProfile(channel)
		if !ok || !desc.SupportsVision() {
			continue
		}
		for _, op := range []ai.Operation{ai.OperationAIWorkbenchChatImages, ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
			for _, own := range []bool{true, false} {
				t.Run(channel+"-"+string(op)+map[bool]string{true: "-owned", false: "-platform"}[own], func(t *testing.T) {
					in := presetVisionInput(t, channel, own, op)
					var resolver *OrganizationRouteResolver
					var live *changingPolicies
					if own {
						resolver, live, _ = ownedTextFixture(t, channel)
					} else {
						resolver, live, _ = presetFixture(t, channel)
						live.policy.TextPurposeSpendLimits.MaximumCostMicros = 100_000
						if op == ai.OperationAIWorkbenchChatImages {
							live.policy.TextPurposeSpendLimits.MaximumMicropoints = 0
						}
					}
					in.OrganizationID = "tenant"
					in.Profile.ConnectionID = live.policy.Profile.ConnectionID
					in.Profile.CredentialVersion = live.policy.Profile.CredentialVersion
					live.policy.Profile = in.Profile
					p := in.Profile
					require.True(t, ValidRouteProfile(p, op))
					require.False(t, ValidRouteProfile(p, ai.OperationProductImagePlanning))
					q, err := ai.QuoteText(in)
					require.NoError(t, err)
					if op == ai.OperationAIWorkbenchChatImages {
						snapshot := ai.TextProfileSnapshot{AllocationVersion: in.Budget.AllocationVersion, Profile: p, Budget: in.Budget, TaskBudget: in.TaskBudget}
						raw, err := snapshot.Encode()
						require.NoError(t, err)
						decoded, err := ai.DecodeTextProfileSnapshot(raw)
						require.NoError(t, err)
						require.Equal(t, p, decoded.Profile)
					}
					var sends int
					transport := imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
						sends++
						require.Equal(t, presetEndpoint(desc, p.ModelID), req.URL.String())
						require.True(t, validPresetPath(req, GuardConfig{ProviderID: p.ProviderID, ModelID: p.ModelID, Adapter: AdapterKind(p.AdapterKind)}))
						body, err := io.ReadAll(req.Body)
						require.NoError(t, err)
						content := in.ImageContent
						if in.Image == nil {
							content = in.ImageContents[0]
						}
						require.Contains(t, string(body), base64.StdEncoding.EncodeToString(content))
						require.Contains(t, string(body), in.Prompt)
						require.Contains(t, string(body), in.System)
						var reply string
						switch p.ProviderID {
						case "google":
							require.Contains(t, string(body), `"inlineData"`)
							reply = `{"modelVersion":"future","candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[{"text":"answer"}]}}],"usageMetadata":{"promptTokenCount":29,"candidatesTokenCount":3,"totalTokenCount":35,"thoughtsTokenCount":3}}`
						case "anthropic":
							require.Contains(t, string(body), `"type":"base64"`)
							reply = `{"model":"future","type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"answer"}],"usage":{"input_tokens":27,"output_tokens":6,"cache_read_input_tokens":2,"cache_creation_input_tokens":0}}`
						case "openrouter":
							require.Contains(t, string(body), `"allow_fallbacks":false`)
							reply = `{"object":"chat.completion","provider":"Source","model":"source/future","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":29,"completion_tokens":6,"total_tokens":35}}`
						default:
							require.Contains(t, string(body), `"type":"image_url"`)
							reply = `{"object":"chat.completion","model":"future","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":29,"completion_tokens":6,"total_tokens":35}}`
						}
						resp := singleImageResponse()
						resp.Body = io.NopCloser(strings.NewReader(reply))
						return resp, nil
					})
					l := &recordingLedger{}
					e := singleImageExecutor(in, l, nil)
					if own {
						e.OwnedPresetTransport = transport
					} else {
						e.PresetVisionTransport = transport
					}
					e.Resolve = resolver.Resolve
					wrong := in
					wrong.OrganizationID = "other-tenant"
					_, err = e.Resolve(t.Context(), wrong)
					require.ErrorIs(t, err, ErrNotDispatched)
					if own && op != ai.OperationAIWorkbenchChatImages {
						live.policy.TextPurposeSpendLimits.MaximumMicropoints = 1
						_, err = e.Resolve(t.Context(), in)
						require.ErrorIs(t, err, ErrNotDispatched)
						live.policy.TextPurposeSpendLimits.MaximumMicropoints = 0
					} else if op != ai.OperationAIWorkbenchChatImages {
						cap := live.policy.TextPurposeSpendLimits.MaximumMicropoints
						live.policy.TextPurposeSpendLimits.MaximumMicropoints = 0
						_, err = e.Resolve(t.Context(), in)
						require.ErrorIs(t, err, ErrNotDispatched)
						live.policy.TextPurposeSpendLimits.MaximumMicropoints = cap
					}
					e.AuthorizeInvocation = func(context.Context, ai.InvocationRecord) error { return nil }
					out, err := e.GenerateWithGates(t.Context(), in, q, func(string) error { return nil }, func(context.Context) error { return nil }, func(context.Context) (func(), error) { return nil, nil })
					require.NoError(t, err)
					require.Equal(t, 1, sends)
					require.Equal(t, "answer", out.Content)
					require.Equal(t, 35, out.Usage.TotalTokens)
					require.Equal(t, 29, out.Usage.PromptTokens)
					last := l.records[len(l.records)-1]
					require.Equal(t, p.BillingMode, last.BillingMode)
					require.Equal(t, p.OfficialTariff, last.OfficialTariff)
					if own {
						require.False(t, l.reserved)
						require.True(t, last.UsageKnown)
						require.False(t, last.EstimatedCostKnown)
						require.Zero(t, last.OfficialTariff)
					}
				})
			}
		}
	}
}

func TestOwnedProductVisionRechecksCurrentPolicyAtHandoff(t *testing.T) {
	const channel = "google-gemini-content-v1"
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		t.Run(string(op), func(t *testing.T) {
			input := presetVisionInput(t, channel, true, op)
			resolver, live, _ := ownedTextFixture(t, channel)
			input.OrganizationID = "tenant"
			input.Profile.ConnectionID = live.policy.Profile.ConnectionID
			input.Profile.CredentialVersion = live.policy.Profile.CredentialVersion
			live.policy.Profile = input.Profile
			q, err := ai.QuoteText(input)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			e := singleImageExecutor(input, ledger, nil)
			e.Resolve = resolver.Resolve
			e.OwnedPresetTransport = imageFixtureTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("superseded direct quote reached the network")
				return nil, nil
			})
			rechecked := false
			e.AuthorizeInvocation = func(context.Context, ai.InvocationRecord) error {
				rechecked = true
				live.policy.Profile.RoutingPolicyVersion = "new-price"
				return nil
			}
			_, err = e.GenerateWithGate(t.Context(), input, q, func(string) error { return nil },
				func(context.Context) (func(), error) { return nil, nil })
			require.True(t, rechecked)
			require.ErrorIs(t, err, ErrNotDispatched)
			require.False(t, ledger.reserved)
			require.Len(t, ledger.records, 2)
			require.True(t, ledger.records[1].NotSent())
		})
	}
}
