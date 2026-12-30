package routeconfiguration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestBailianPurposeLimitsRequireCompleteEvidence(t *testing.T) {
	chat := aicapability.OperationAIWorkbenchChatPlan
	content := aicapability.OperationProductContentDecision
	evidence := BailianTextEvidence{
		StandardResponsesTextEvidence: StandardResponsesTextEvidence{
			ConnectionID:        aicapability.ScopedCommandID("uc-", "fixture", "platform", "actor", "qwen"),
			CredentialReference: "channel-credential-v1:fixture",
			Model:               credential.BailianResponsesModel,
			ServiceTier:         "default",
			Version:             "fixture-v1",
			Purposes:            []aicapability.Operation{chat, content},
			MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048,
		},
		EndpointDigest: strings.Repeat("a", 64),
	}
	for _, test := range []struct {
		name, limits string
		valid        bool
	}{
		{"common limits", "null", true},
		{"all purposes", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, true},
		{"missing purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400}]`, false},
		{"empty purpose set", "[]", false},
		{"duplicate purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2450,"maximumCompletionTokens":400}]`, false},
		{"undeclared purpose", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":400},{"operation":"aiworkbench_chat_intent","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"above common input cap", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":8193,"maximumCompletionTokens":400},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"above common output cap", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":2049},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
		{"below provider output minimum", `[{"operation":"aiworkbench_chat_plan","maximumPromptTokens":2400,"maximumCompletionTokens":15},{"operation":"product.content.decision","maximumPromptTokens":8000,"maximumCompletionTokens":500}]`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := evidence
			require.NoError(t, json.Unmarshal([]byte(`{"purposeLimits":`+test.limits+`}`), &row))
			err := ValidateBailianTextEvidence([]BailianTextEvidence{row})
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, d.ErrInvalid)
			}
		})
	}
	evidence.Purposes = []aicapability.Operation{chat, chat}
	require.ErrorIs(t, ValidateBailianTextEvidence([]BailianTextEvidence{evidence}), d.ErrInvalid)
}

func TestStrictPlanningUsesOnlyCurrentProofWithinOriginalCostAndPointBounds(t *testing.T) {
	_, fixture := newBailianVerificationFixture(t)
	meta := fixture.meta
	price, err := fixture.heads[d.PlatformPricesScope()].Payload.PlatformPrices.Resolve("beijing-qwen", credential.BailianResponsesModel, meta.Channel, time.Now())
	require.NoError(t, err)
	profile := aicapability.ModelProfile{
		ClientName: "fixture", ConnectionID: meta.ConnectionID, CredentialVersion: meta.Reference,
		EndpointIdentityDigest: meta.EndpointDigest, RoutingPolicyVersion: "fixture-v1",
		ProviderID: meta.Provider, ModelID: credential.BailianResponsesModel, AdapterKind: string(governed.AdapterBailianResponses),
		AdapterPolicyVersion: governed.BailianShortBusinessPolicy, PromptVersion: "fixture-plan", OutputSchemaVersion: "fixture-actions",
		BillingMode: aicapability.ModelPlatformPoints, OfficialTariff: price, UsageMappingVersion: price.UsageVersion,
		CostPricingVersion: price.PriceVersion, Currency: "CNY", InputMicrosPerMillion: price.Rates.InputText, OutputMicrosPerMillion: price.Rates.OutputText,
		MaximumPromptTokens: 2400, MaximumCompletionTokens: 400, MaximumInputBytes: 1 << 15, MaximumOutputBytes: 1 << 15, DeadlineBound: time.Second,
	}
	bounds := aicapability.PlanningTokenBounds{InputTokens: 5000, OutputTokens: 720}
	capacity := aicapability.TextCapacityEvidence{Version: "strict-proof", PriceVersion: price.PriceVersion, EndpointDigest: meta.EndpointDigest,
		ValidUntil: time.Now().Add(time.Hour).Unix(), ContextTokens: 8192, InputTokens: 5000, OutputTokens: 720, WireBytes: 1 << 15,
		ContextFraming: 40, BillingFraming: 40, OutputIncludesReasoning: true}
	def := Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(aicapability.OperationAIWorkbenchChatPlan)},
		MaximumCostMicros: 300_000, MaximumMicropoints: 20_000_000}
	for _, test := range []struct {
		name   string
		mutate func(*Definition)
	}{
		{"no explicit purpose", func(d *Definition) { d.Text.StrictProductPlanningBounds = aicapability.PlanningTokenBounds{} }},
		{"above strict proof", func(d *Definition) { d.Text.StrictProductPlanningBounds.InputTokens++ }},
		{"expired proof", func(d *Definition) { d.Text.TextCapacity.ValidUntil = 1 }},
		{"other endpoint", func(d *Definition) { d.Text.TextCapacity.EndpointDigest = strings.Repeat("b", 64) }},
		{"other price", func(d *Definition) { d.Text.TextCapacity.PriceVersion = "another-price" }},
		{"over purpose cost", func(d *Definition) { d.MaximumCostMicros = 60_000 }},
		{"over purpose points", func(d *Definition) { d.MaximumMicropoints = 4_000_000 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := def
			candidate.Text = &governed.RoutePolicy{TextCapacity: capacity, StrictProductPlanningBounds: bounds}
			require.Equal(t, bounds, qualifyStrictProductPlanning(candidate, profile))
			automatic := candidate
			automatic.MaximumMicropoints = 0
			require.Equal(t, bounds, qualifyStrictProductPlanning(automatic, profile))
			test.mutate(&candidate)
			require.Empty(t, qualifyStrictProductPlanning(candidate, profile))
		})
	}
}
