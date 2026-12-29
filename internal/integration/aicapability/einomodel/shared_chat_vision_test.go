package einomodel

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func TestSharedVisionActualGuardedWireAndPayer(t *testing.T) {
	for _, provider := range []string{"openai", "bailian"} {
		for _, tc := range []struct {
			op    ai.Operation
			owner string
		}{
			{ai.OperationAIWorkbenchChatImages, cred.PlatformOwner}, {ai.OperationAIWorkbenchChatImages, ""},
			{ai.OperationOwnProductIntake, cred.PlatformOwner}, {ai.OperationOwnProductIntake, ""},
			{ai.OperationProductImageAnalysis, cred.PlatformOwner}, {ai.OperationProductImageAnalysis, ""},
		} {
			owner := tc.owner
			t.Run(provider+"-"+owner+"-"+string(tc.op), func(t *testing.T) {
				in := chatImageExecutionInput(t)
				in.Images, in.ImageContents = in.Images[:1], in.ImageContents[:1]
				p := &in.Profile
				p.AdapterPolicyVersion = ai.SharedChatVisionPolicy
				p.BillingMode = ai.ModelPlatformPoints
				p.ConnectionID = ai.ScopedCommandID("uc-", "account", "org", "acct", "version")
				p.ClientName = ai.ScopedCommandID("vision-", "chat", "org", "acct", "future")
				p.ProviderID, p.ModelID, p.VisionSnapshot = provider, "future", "future-v2"
				p.OfficialTariff.WireModel, p.OfficialTariff.Model = p.ModelID, p.VisionSnapshot
				p.OfficialTariff.Rates = ai.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion, CachedInputText: 10000}
				endpoint := cred.OfficialOpenAIBaseURL
				if provider == "bailian" {
					endpoint = "https://llm-example.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
					p.EndpointIdentityDigest = endpointDigest(endpoint)
					p.OfficialTariff.Model, p.OfficialTariff.WireModel, p.VisionSnapshot = p.ModelID, "", ""
					p.OfficialTariff.Rates.CachedInputText = 0
					p.OfficialTariff.Channel = providerpreset.PlatformBailianTextSetup
					p.UsageMappingVersion, p.OfficialTariff.UsageVersion, p.OfficialTariff.Currency = ai.ReferenceTextTotalsV1, ai.ReferenceTextTotalsV1, "CNY"
				}
				in.TaskBudget = ai.TextTaskBudget{Tokens: 12000, CostMicros: 100000, ModelCalls: 1, Currency: "USD"}
				in.Budget = ai.TextBudgetRequest{AllocationVersion: ai.ChatImageAllocationV1, TokensRemaining: 12000, CostMicrosRemaining: 100000, PointsRemaining: 10000000, ModelCallsRemaining: 1}
				if owner == "" {
					p.ClientName = ai.ScopedCommandID("um-vision-", "chat", "org", "acct", "future")
					p.BillingMode = ai.ModelUsageOnly
					p.Currency, p.CostPricingVersion = "", ""
					p.OfficialTariff, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = ai.OfficialModelTariff{}, 0, 0
					if provider == "bailian" {
						p.OwnedInferenceDigest = p.EndpointIdentityDigest
						p.EndpointIdentityDigest = endpointDigest("catalog")
					}
					in.TaskBudget.CostMicros, in.TaskBudget.Currency, in.Budget.CostMicrosRemaining, in.Budget.PointsRemaining = 0, "", 0, 0
				}
				data := in.ImageContents[0]
				product := tc.op != ai.OperationAIWorkbenchChatImages
				if product {
					in.Operation, in.AgentRunID = tc.op, "run"
					in.Image, in.ImageContent = &in.Images[0], data
					in.Images, in.ImageContents = nil, nil
					in.TaskBudget, in.Budget = ai.TextTaskBudget{}, ai.TextBudgetRequest{}
					p.AdapterPolicyVersion = ai.SharedProductVisionPolicy
					p.MaximumInputBytes = 1 << 20
					if owner == "" {
						p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "CNY", 100000
					} else {
						p.Currency = "CNY"
					}
					p.PromptVersion, p.OutputSchemaVersion = ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
					if tc.op == ai.OperationOwnProductIntake {
						p.PromptVersion, p.OutputSchemaVersion = ai.OwnIntakeImagePrompt, ai.OwnIntakeImageResult
					}
					noImage := in
					noImage.Image, noImage.ImageContent = nil, nil
					_, err := ai.QuoteText(noImage)
					require.Error(t, err)
				}
				if owner == cred.PlatformOwner {
					wrong := *p
					wrong.OfficialTariff.Channel = "other"
					require.False(t, ValidRouteProfile(wrong, in.Operation))
				}
				q, err := ai.QuoteText(in)
				require.NoError(t, err)
				l := &recordingLedger{}
				sends := 0
				e := singleImageExecutor(in, l, imageFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					body, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.Contains(t, string(body), base64.StdEncoding.EncodeToString(data))
					resp := singleImageResponse()
					var raw string
					if provider == "openai" {
						require.Equal(t, "/v1/responses", req.URL.Path)
						require.Contains(t, string(body), `"detail":"low"`)
						raw = `{"id":"resp_fixture","object":"response","model":"future-v2","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"visible"}]}],"usage":{"input_tokens":30,"input_tokens_details":{"cached_tokens":2},"output_tokens":5,"total_tokens":35}}`
					} else {
						require.Equal(t, "/compatible-mode/v1/chat/completions", req.URL.Path)
						require.Contains(t, string(body), `"enable_thinking":false`)
						require.Contains(t, string(body), `"max_pixels":1048576`)
						raw = `{"id":"fixture","object":"chat.completion","model":"future","choices":[{"index":0,"message":{"role":"assistant","content":"visible"},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5,"total_tokens":35}}`
					}
					resp.Body = io.NopCloser(strings.NewReader(raw))
					return resp, nil
				}))
				route := QualifiedRoute{Profile: *p, CredentialOwner: owner, Endpoint: endpoint, APIKey: "synthetic-only", TextPurposeSpendLimits: ai.TextPurposeSpendLimits{MaximumCostMicros: q.MaximumCostMicros, MaximumMicropoints: q.EffectiveBudget.MaximumMicropoints}}
				if product && owner == cred.PlatformOwner {
					route.TextPurposeSpendLimits.MaximumCostMicros, err = p.MaximumCost()
					require.NoError(t, err)
					route.TextPurposeSpendLimits.MaximumMicropoints, err = p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
					require.NoError(t, err)
				}
				e.Resolve = func(context.Context, ai.TextInputIdentity) (QualifiedRoute, error) { return route, nil }
				e.AuthorizeInvocation = func(context.Context, ai.InvocationRecord) error { return nil }
				reserve := func(context.Context) error { return nil }
				if product {
					reserve = nil
				}
				out, err := e.GenerateWithGates(context.Background(), in, q, func(string) error { return nil }, reserve, func(context.Context) (func(), error) { return nil, nil })
				require.NoError(t, err)
				require.Equal(t, "visible", out.Content)
				require.Equal(t, 1, sends)
				require.Equal(t, 35, out.Usage.TotalTokens)
				require.NotEmpty(t, l.records)
				last := l.records[len(l.records)-1]
				require.Equal(t, p.BillingMode, last.BillingMode)
				require.Equal(t, p.OfficialTariff, last.OfficialTariff)
				if owner == "" {
					require.False(t, l.reserved)
					require.True(t, last.UsageKnown)
					require.False(t, last.EstimatedCostKnown)
					require.Zero(t, last.EstimatedCostMicros)
					require.Zero(t, last.OfficialTariff)
				}
			})
		}
	}
}
