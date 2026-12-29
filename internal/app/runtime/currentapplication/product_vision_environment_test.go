package currentapplication

import (
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestProductVisionRequiresExplicitScopedActivation(t *testing.T) {
	const org = "trial"
	fixture := func() *Config {
		return &Config{
			ProductAgent: &ProductAgentConfig{Enabled: true, ContentOnly: true, ContentImageConfigurationOnly: true, OwnedTitleOptimization: true,
				AllowedOrganizationIDs: []string{org}, CostMicros: 61440, Currency: "USD", Steps: 8, Tokens: 40960, ModelCalls: 3, RuntimeSeconds: 110},
			ProductCollections: true, ProductAcquisitionDatabase: &DatabaseConfig{}, CommercialOwnerDatabase: &DatabaseConfig{}, StorageCapacity: true,
			SupplyChain: &SupplyChainConfig{}, SourceMedia: &coreconfig.ImageAgentArtifactStoreConfig{Enabled: true},
			ImageAgent:         &ImageAgentConfig{AllowedOrganizationIDs: []string{org}},
			AIWorkbench:        &AIWorkbenchConfig{Enabled: true, ContentTasks: true, AllowedOrganizationIDs: []string{org}},
			ModelRoutePricing:  &ModelRoutePricingConfig{Writer: &DatabaseConfig{}, TextTests: &qualified.TextTestConfig{UnifiedText: true}, FixedMiniPurposes: &qualified.FixedMiniPurposes{OrganizationID: org}},
			ChannelCredentials: &ChannelCredentialsConfig{ManagementWriter: &DatabaseConfig{}, ProtectionKeyID: "id", ProtectionKey: "synthetic"},
		}
	}
	c := fixture()
	require.NoError(t, c.applyProductVisionEnvironment(""))
	require.Empty(t, c.ProductAgent.ProductVisionOrganization)
	require.False(t, c.ProductAgent.productVisionEnabled(org, ai.OperationProductImageAnalysis))
	require.NoError(t, c.applyProductVisionEnvironment(org))
	require.Equal(t, org, c.ProductAgent.ProductVisionOrganization)
	require.True(t, c.ProductAgent.ContentOnly)
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		require.True(t, c.ProductAgent.productVisionEnabled(org, op))
		require.False(t, c.ProductAgent.productVisionEnabled("other", op))
	}
	require.False(t, c.ProductAgent.productVisionEnabled(org, ai.OperationProductImagePlanning))
	require.Empty(t, c.ProductAgent.ImageAnalysisPolicies)
	require.Empty(t, c.ProductAgent.OwnIntakePolicies)
	for _, bad := range []string{"other", " trial", "trial ", "trial,other", "*", " "} {
		require.Error(t, fixture().applyProductVisionEnvironment(bad))
	}
	for name, mutate := range map[string]func(*Config){
		"full":            func(c *Config) { c.ProductAgent.ContentOnly = false },
		"multiple":        func(c *Config) { c.ProductAgent.AllowedOrganizationIDs = []string{org, "other"} },
		"other image":     func(c *Config) { c.ImageAgent.AllowedOrganizationIDs = []string{"other"} },
		"other chat":      func(c *Config) { c.AIWorkbench.AllowedOrganizationIDs = []string{"other"} },
		"no image":        func(c *Config) { c.ImageAgent = nil },
		"no source":       func(c *Config) { c.SourceMedia = nil },
		"no collection":   func(c *Config) { c.ProductCollections = false },
		"no usage":        func(c *Config) { c.CommercialOwnerDatabase = nil },
		"other payer":     func(c *Config) { c.ModelRoutePricing.FixedMiniPurposes.OrganizationID = "other" },
		"no verification": func(c *Config) { c.ModelRoutePricing.TextTests.UnifiedText = false },
		"no manager":      func(c *Config) { c.ChannelCredentials = nil },
		"no budget":       func(c *Config) { c.ProductAgent.CostMicros = 0 },
		"wrong currency":  func(c *Config) { c.ProductAgent.Currency = "CNY" },
	} {
		t.Run(name, func(t *testing.T) {
			c := fixture()
			mutate(c)
			require.Error(t, c.applyProductVisionEnvironment(org))
			require.Empty(t, c.ProductAgent.ProductVisionOrganization)
		})
	}
}
