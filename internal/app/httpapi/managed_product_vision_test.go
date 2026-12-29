package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	g "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestManagedProductVisionOnlyCurrentScopeAndPayer(t *testing.T) {
	s, _ := directIntakeExample()
	p := s.ExecutionModelProfile
	p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "USD", 61_440
	p.MaximumPromptTokens = 8000
	cfg := ProductAgentDependencies{Enabled: true, ContentOnly: true, OwnedTitleOptimization: true, ContentImageConfigurationOnly: true,
		ProductVisionOrganization: "org", AllowedOrganizationIDs: []string{"org"}, Limits: agent.Limits{Tokens: 40_960, CostMicros: 61_440, Currency: "USD"}}
	key := g.RouteKey{OrganizationID: "org", Operation: ai.OperationOwnProductIntake}
	policy := g.RoutePolicy{PlatformTextOrganization: "org", Profile: p, AdmittedEndpointIdentityDigest: p.EndpointIdentityDigest, AdmittedCredentialVersion: p.CredentialVersion}
	read := func(cfg ProductAgentDependencies, policy g.RoutePolicy) error {
		r := workbenchPilotTextReader{product: &cfg, current: protectedTextLegacyPolicy{policy: policy}}
		got, err := r.ReadPolicy(t.Context(), key)
		if err == nil {
			require.Equal(t, policy, got)
		}
		return err
	}
	require.NoError(t, read(cfg, policy))
	for name, mutate := range map[string]func(*ProductAgentDependencies){
		"no admission":             func(c *ProductAgentDependencies) { c.ProductVisionOrganization = "" },
		"different organization":   func(c *ProductAgentDependencies) { c.ProductVisionOrganization = "other" },
		"extra organization":       func(c *ProductAgentDependencies) { c.AllowedOrganizationIDs = []string{"org", "other"} },
		"no content images":        func(c *ProductAgentDependencies) { c.ContentImageConfigurationOnly = false },
		"no shared asset consumer": func(c *ProductAgentDependencies) { c.OwnedTitleOptimization = false },
		"static analysis policy":   func(c *ProductAgentDependencies) { c.ImageAnalysisPolicies = map[string]g.RoutePolicy{"org": policy} },
		"tighter task cost":        func(c *ProductAgentDependencies) { c.Limits.CostMicros-- },
		"tighter task tokens":      func(c *ProductAgentDependencies) { c.Limits.Tokens = 8511 },
	} {
		t.Run(name, func(t *testing.T) {
			config := cfg
			mutate(&config)
			require.ErrorIs(t, read(config, policy), d.ErrNeedsConfiguration)
		})
	}
	cfg.Limits.CostMicros, cfg.Limits.Tokens = 200_000, 100_000
	for name, mutate := range map[string]func(*g.RoutePolicy){
		"wrong payer":        func(p *g.RoutePolicy) { p.CredentialOwner = credential.PlatformOwner },
		"direct cap":         func(p *g.RoutePolicy) { p.Profile.DirectVisionMaxCostMicros++ },
		"direct currency":    func(p *g.RoutePolicy) { p.Profile.DirectVisionCurrency = "CNY" },
		"absolute tokens":    func(p *g.RoutePolicy) { p.Profile.MaximumPromptTokens = 40_960 },
		"wrong organization": func(p *g.RoutePolicy) { p.PlatformTextOrganization = "other" },
		"changed proof":      func(p *g.RoutePolicy) { p.AdmittedCredentialVersion = "new" },
	} {
		t.Run(name, func(t *testing.T) {
			copy := policy
			mutate(&copy)
			require.ErrorIs(t, read(cfg, copy), d.ErrNeedsConfiguration)
		})
	}
	key.Operation = ai.OperationProductImageAnalysis
	require.ErrorIs(t, read(cfg, policy), d.ErrNeedsConfiguration)
	p.PromptVersion, p.OutputSchemaVersion = ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
	p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "", 0
	p.ClientName = ai.ScopedCommandID("vision-", ai.SharedChatVisionPolicy, "org", p.ConnectionID, p.ModelID)
	p.BillingMode, p.Currency, p.CostPricingVersion = ai.ModelPlatformPoints, "USD", "approved"
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 750_000, 4_500_000
	p.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: "approved", Channel: credential.OfficialOpenAIChannel, Model: p.ModelID, UsageVersion: p.UsageMappingVersion, Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, FXVersion: "approved-fx", Rates: ai.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}}
	policy.Profile, policy.CredentialOwner = p, credential.PlatformOwner
	policy.TextPurposeSpendLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 61_440, MaximumMicropoints: 30_000_000}
	require.NoError(t, read(cfg, policy))
	for _, limits := range []ai.TextPurposeSpendLimits{
		{MaximumCostMicros: 61_441, MaximumMicropoints: 30_000_000},
		{MaximumCostMicros: 61_440, MaximumMicropoints: 30_000_001},
		{MaximumCostMicros: 61_440, MaximumMicropoints: 1},
		{MaximumCostMicros: 1, MaximumMicropoints: 30_000_000},
	} {
		policy.TextPurposeSpendLimits = limits
		require.ErrorIs(t, read(cfg, policy), d.ErrNeedsConfiguration)
	}
}

func TestManagedProductVisionCatalog(t *testing.T) {
	c := productAgentCatalog{contentOnly: true, imageOrganization: "org", managedIntake: true}
	for _, org := range []string{"org", "other"} {
		ctx := authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{TenantID: org, EffectiveOrganizationID: org, UserID: "actor", EffectiveMemberID: "member"})
		entries, err := c.ReadCatalog(ctx)
		require.NoError(t, err)
		var found bool
		for _, e := range entries {
			if e.Definition.ID == agentconfig.OwnIntakeAgentID {
				found = true
			}
		}
		require.Equal(t, org == "org", found)
	}
}
