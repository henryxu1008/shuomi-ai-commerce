package routeconfiguration

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func productTrialLimits() agent.Limits {
	return agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 40960, CostMicros: 61440, Currency: "USD", Runtime: 110 * time.Second}
}

func TestProductVisionBudgetIsExplicitAndHasNoChannel(t *testing.T) {
	c, _ := setupTitleCatalog(t)
	c.Platform.TextTests.cfg.UnifiedText = true
	c.PurposeEnabled = func(org string, op ai.Operation) bool {
		return org == "org" && (op == ai.OperationProductImageAnalysis || op == ai.OperationOwnProductIntake)
	}
	c.ProductVisionLimits = productTrialLimits()
	require.Empty(t, c.visionAnchors("org"))
	c.ProductVisionOrganization = "other"
	require.Empty(t, c.visionAnchors("org"))
	c.ProductVisionOrganization = "org"
	require.Empty(t, c.visionAnchors("other"))
	var err error
	c.Catalog, err = NewCatalog(nil) // No Chat model or static product binding.
	require.NoError(t, err)
	anchors := c.visionAnchors("org")
	require.Len(t, anchors, 2)
	require.Empty(t, c.ModelOperations("org"))
	for _, a := range anchors {
		p := a.Text.Profile
		require.Empty(t, p.ModelID)
		require.Empty(t, p.ClientName)
		require.Empty(t, p.ConnectionID)
		require.Empty(t, p.ProviderID)
		require.Equal(t, ai.Operation(a.Scope.Capability), ai.VisionPurpose(p.PromptVersion, p.OutputSchemaVersion))
		require.Equal(t, "USD", p.Currency)
		require.LessOrEqual(t, p.DeadlineBound, c.ProductVisionLimits.Runtime)
		require.EqualValues(t, 61440, a.MaximumCostMicros)
		require.EqualValues(t, 30000000, a.MaximumMicropoints)
	}
	c.PurposeEnabled = func(org string, op ai.Operation) bool { return op == ai.OperationProductImageAnalysis }
	require.Len(t, c.visionAnchors("org"), 1)
	c.ProductVisionLimits.Currency = "CNY"
	require.Empty(t, c.visionAnchors("org"))
	c.ProductVisionLimits = productTrialLimits()
	c.ProductVisionLimits.CostMicros = 70000
	c.ProductVisionLimits.Tokens = 80000
	anchor := c.visionAnchors("org")[0]
	require.EqualValues(t, 61440, anchor.MaximumCostMicros)
	require.LessOrEqual(t, anchor.Text.Profile.MaximumPromptTokens+anchor.Text.Profile.MaximumCompletionTokens, int64(40960))
	c.ProductVisionLimits.CostMicros = 21000
	c.ProductVisionLimits.Tokens = 8512
	anchor = c.visionAnchors("org")[0]
	require.EqualValues(t, 21000, anchor.MaximumCostMicros)
	require.EqualValues(t, 8000, anchor.Text.Profile.MaximumPromptTokens)
	require.EqualValues(t, 512, anchor.Text.Profile.MaximumCompletionTokens)
	c.ProductVisionLimits.Tokens--
	require.Empty(t, c.visionAnchors("org"))
	// A broken static binding must not be replaced by the trial.
	c.ProductVisionLimits = productTrialLimits()
	scope := anchors[0].Scope
	c.Catalog.definitions[scope] = map[string]Definition{"broken": {Scope: scope}}
	require.Empty(t, c.visionAnchors("org"))
}

func TestProductVisionBudgetFitsBothPayers(t *testing.T) {
	c, _ := setupTitleCatalog(t)
	c.Platform.TextTests.cfg.UnifiedText = true
	c.ProductVisionOrganization = "org"
	c.ProductVisionLimits = productTrialLimits()
	c.PurposeEnabled = func(_ string, op ai.Operation) bool {
		return op == ai.OperationProductImageAnalysis || op == ai.OperationOwnProductIntake
	}
	anchors := c.visionAnchors("org")
	require.Len(t, anchors, 2)
	now := time.Now()
	fx := []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Version: "v1", EffectiveFrom: now.Add(-time.Hour), EffectiveUntil: now.Add(time.Hour)}}
	for _, owner := range []string{cred.PlatformOwner, "org"} {
		m := cred.Metadata{Provider: "openai", Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, OrganizationID: owner, ConnectionID: ai.ScopedCommandID("uc-", "acct", owner, "a", "c"), Enabled: true, KeyPresent: true, Revision: 1, Account: "default"}
		a := admittedAbility{Owner: owner, Proof: "probe", Version: "revision", Rate: testrates.Observation{Price: testrates.Price{Provider: "openai", Model: "future", Input: 2000000, Output: 10000000, Cached: 200000}, EnterpriseMaxInput: 100000}, Target: textTestTarget{ability: "vision", model: "future", meta: m.WithIdentity()}}
		for _, anchor := range anchors {
			choice := a.productVision("org", anchor, fx, now)
			require.True(t, choice.Ready, choice.Reason)
			p := choice.Text
			require.GreaterOrEqual(t, p.MaximumPromptTokens, int64(8000))
			require.GreaterOrEqual(t, p.MaximumCompletionTokens, int64(512))
			cost := 2*p.MaximumPromptTokens + 10*p.MaximumCompletionTokens
			require.LessOrEqual(t, cost, int64(61440))
			require.LessOrEqual(t, cost*700, int64(30000000))
			if owner == "org" {
				require.True(t, p.OwnedProductVisionWithin("USD", cost))
				require.Equal(t, cost, p.DirectVisionMaxCostMicros)
				require.Zero(t, choice.Price)
			} else {
				require.Equal(t, ai.ModelPlatformPoints, p.BillingMode)
				require.Equal(t, ai.TextPurposeSpendLimits{MaximumCostMicros: 61440, MaximumMicropoints: 30000000}, choice.TextPurposeSpendLimits[anchor.Scope.Capability])
			}
			cheap := a
			cheap.Rate.Input, cheap.Rate.Output, cheap.Rate.Cached = 100000, 500000, 10000
			full := cheap.productVision("org", anchor, fx, now)
			require.True(t, full.Ready)
			require.EqualValues(t, 40960, full.Text.MaximumPromptTokens+full.Text.MaximumCompletionTokens)
			cheap.Rate.EnterpriseMaxInput = 8000
			require.True(t, cheap.productVision("org", anchor, fx, now).Ready)
			cheap.Rate.EnterpriseMaxInput--
			require.False(t, cheap.productVision("org", anchor, fx, now).Ready)
			high := a
			high.Rate.Input = 10000000
			require.False(t, high.productVision("org", anchor, fx, now).Ready)
			require.False(t, a.productVision("org", anchor, nil, now).Ready)
		}
		// CNY provider prices still bind the USD task ceiling and the
		// point equivalent, including Bailian's output tolerance.
		m.Provider, m.Channel, m.Region, m.BaseURL = "bailian", cred.EnterpriseBailianCatalog, "cn-beijing", cred.EnterpriseBailianCatalogBase("llm-fixture")
		if owner == cred.PlatformOwner {
			m.Channel, m.BaseURL = providerpreset.PlatformBailianTextSetup, cred.EnterpriseBailianInferenceBase(m.BaseURL)
		}
		a.Target.meta = m.WithIdentity()
		a.Rate.Price = testrates.Price{Provider: "bailian", Model: "future", Input: 12000000, Output: 80000000}
		for _, anchor := range anchors {
			choice := a.productVision("org", anchor, fx, now)
			require.True(t, choice.Ready, choice.Reason)
			p := choice.Text
			require.GreaterOrEqual(t, p.MaximumCompletionTokens, int64(512+ai.BailianPlainChatVerificationOutputTolerance))
			require.LessOrEqual(t, (12*p.MaximumPromptTokens+80*p.MaximumCompletionTokens)*100, int64(30000000))
			if owner == "org" {
				require.True(t, p.OwnedProductVisionWithin("USD", 61440))
			} else {
				require.Equal(t, "USD", p.Currency)
				require.Equal(t, "CNY", p.OfficialTariff.Currency)
			}
			require.False(t, a.productVision("org", anchor, nil, now).Ready)
		}
	}
}
