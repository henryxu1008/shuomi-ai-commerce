package httpapi

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	g "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestManagedDecisionsKeepDeploymentAndPayerLimits(t *testing.T) {
	p := ai.ModelProfile{ProviderID: "openai", ModelID: "future-model", AdapterKind: "openai-responses", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		ConnectionID: ai.ScopedCommandID("uc-", "conn", "org", "actor", "scope"), ClientName: ai.ScopedCommandID("um-", "binding", "org", "actor", "scope"),
		EndpointIdentityDigest: g.EndpointIdentityDigest(ai.OfficialOpenAITextEndpoint), CredentialVersion: "fixture-credential", RoutingPolicyVersion: "fixture-route",
		PromptVersion: agentconfig.ResearchPromptVersion, OutputSchemaVersion: agentconfig.ResearchActionVersion, UsageMappingVersion: "openai-text-v1",
		BillingMode: ai.ModelUsageOnly, OwnedTextEvidence: "proof", OwnedTextSnapshot: "future-model-2026-12-18",
		MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 32 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second}
	key := g.RouteKey{OrganizationID: "org", Operation: ai.OperationProductResearchDecision}
	policy := g.RoutePolicy{Profile: p, PlatformTextOrganization: "org", AdmittedCredentialVersion: p.CredentialVersion, AdmittedEndpointIdentityDigest: p.EndpointIdentityDigest}
	anchor := policy
	anchor.Profile.AdapterPolicyVersion, anchor.Profile.AdapterKind, anchor.Profile.ModelID = g.OwnedDecisionPolicy, "openai-compatible", ai.SingleImageMiniModel
	anchor.Profile.OwnedTextSnapshot, anchor.Profile.OwnedTextEvidence = "", ""
	cfg := ProductAgentDependencies{ContentOnly: true, ContentImageConfigurationOnly: true, OwnedResearchSelection: true, AllowedOrganizationIDs: []string{"org"},
		Limits:               agent.Limits{Currency: "USD", Tokens: 40960, CostMicros: 61440, ModelCalls: 3, Runtime: time.Minute},
		ResearchTextPolicies: map[string]g.RoutePolicy{"org": anchor}}
	read := func(c ProductAgentDependencies, policy g.RoutePolicy) error {
		r := workbenchPilotTextReader{product: &c, current: protectedTextLegacyPolicy{policy: policy}}
		got, err := r.ReadPolicy(t.Context(), key)
		if err == nil {
			require.Equal(t, policy, got)
		}
		return err
	}
	require.True(t, g.SupportsSharedDecision(p, key.Operation))
	require.NoError(t, read(cfg, policy))
	for _, mutate := range []func(*g.RoutePolicy){
		func(v *g.RoutePolicy) { v.Profile.OwnedTextEvidence = "" },
		func(v *g.RoutePolicy) { v.CredentialOwner = credential.PlatformOwner },
		func(v *g.RoutePolicy) { v.PlatformTextOrganization = "other" },
		func(v *g.RoutePolicy) { v.AdmittedCredentialVersion = "rotated" },
		func(v *g.RoutePolicy) { v.TextPurposeSpendLimits.MaximumCostMicros = 1 },
		func(v *g.RoutePolicy) { v.Profile.MaximumPromptTokens++ },
		func(v *g.RoutePolicy) { v.Profile.MaximumInputBytes++ },
	} {
		bad := policy
		mutate(&bad)
		require.ErrorIs(t, read(cfg, bad), d.ErrNeedsConfiguration)
	}
	p.OwnedTextEvidence, p.OwnedTextSnapshot = "", ""
	p.ClientName = ai.PlatformTextBindingID(p.ConnectionID, p.ModelID)
	p.BillingMode, p.Currency, p.CostPricingVersion = ai.ModelPlatformPoints, "USD", "approved"
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 750000, 4500000
	p.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: p.CostPricingVersion, Channel: credential.OfficialOpenAIChannel, Model: p.ModelID, UsageVersion: p.UsageMappingVersion, Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, FXVersion: "approved-fx", Rates: ai.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}}
	p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 30720, MaximumMicropoints: 30_000_000}
	policy.Profile, policy.CredentialOwner, policy.TextPurposeSpendLimits = p, credential.PlatformOwner, p.PlatformTextLimits
	require.True(t, g.SupportsSharedDecision(p, key.Operation))
	require.NoError(t, read(cfg, policy))
	for _, mutate := range []func(*g.RoutePolicy){
		func(v *g.RoutePolicy) { v.CredentialOwner = "" },
		func(v *g.RoutePolicy) { v.TextPurposeSpendLimits.MaximumCostMicros-- },
		func(v *g.RoutePolicy) {
			v.TextPurposeSpendLimits.MaximumCostMicros++
			v.Profile.PlatformTextLimits = v.TextPurposeSpendLimits
		},
	} {
		bad := policy
		mutate(&bad)
		require.ErrorIs(t, read(cfg, bad), d.ErrNeedsConfiguration)
	}
	cfg.OwnedResearchSelection = false
	require.ErrorIs(t, read(cfg, policy), d.ErrNeedsConfiguration)
}
