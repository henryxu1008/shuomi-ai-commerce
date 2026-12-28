package currentapplication

import (
	"encoding/json"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
	"testing"
)

func contentTasksConfig(t *testing.T) *Config {
	c := contentTitleRuntimeConfig(t)
	c.ProductCollections = true
	require.NoError(t, json.Unmarshal([]byte(`{"contentTitleOnly":false,"contentOnly":true}`), c.ProductAgent))
	policy := c.ProductAgent.ContentTextPolicies["org"]
	policy.Profile.ClientName = "chat"
	policy.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
	policy.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	policy.Profile.MaximumCompletionTokens = 4096
	policy.Profile.MaximumInputBytes = 128 << 10
	c.AIWorkbench.ConversationOnly = false
	require.NoError(t, json.Unmarshal([]byte(`{"contentTasks":true}`), c.AIWorkbench))
	c.AIWorkbench.PlanningTextPolicies = map[string]governed.RoutePolicy{"org": policy}
	return c
}
func TestContentTasksRequireExplicitBoundedContentConsumer(t *testing.T) {
	require.NoError(t, contentTasksConfig(t).validate())
	v4 := contentTasksConfig(t)
	policy := v4.AIWorkbench.PlanningTextPolicies["org"]
	policy.Profile.PromptVersion = "ai-workbench-chat-plan-v4"
	v4.AIWorkbench.PlanningTextPolicies["org"] = policy
	require.NoError(t, v4.validate(), "the product-context protocol must be admitted without weakening other bounds")
	for name, change := range map[string]func(*Config){
		"both profiles": func(c *Config) { c.ProductAgent.ContentTitleOnly = true },
		"title policy":  func(c *Config) { c.ProductAgent.TextPolicies = agentRuntimeConfig().ProductAgent.TextPolicies },
		"asset":         func(c *Config) { c.ProductAgent.AssetDatabase = agentRuntimeConfig().ProductAgent.AssetDatabase },
		"storage only":  func(c *Config) { c.AIWorkbench.ConversationOnly = true },
		"no allowlist":  func(c *Config) { c.AIWorkbench.AllowedOrganizationIDs = nil },
		"wrong planning version": func(c *Config) {
			p := c.AIWorkbench.PlanningTextPolicies["org"]
			p.Profile.PromptVersion = "ai-workbench-chat-plan-v1"
			c.AIWorkbench.PlanningTextPolicies["org"] = p
		},
	} {
		t.Run(name, func(t *testing.T) { c := contentTasksConfig(t); change(c); require.Error(t, c.validate()) })
	}
}

func TestContentTasksCoexistWithFullProductAgent(t *testing.T) {
	c := contentTasksConfig(t)
	full := agentRuntimeConfig().ProductAgent
	c.ProductAgent.ContentOnly = false
	c.ProductAgent.AssetDatabase = full.AssetDatabase
	c.ProductAgent.TextPolicies = full.TextPolicies
	require.NoError(t, c.validate())
	c.ProductAgent.ContentTextPolicies = nil
	require.Error(t, c.validate(), "content Chat requires its own content consumer")
}

func addContentOrganization(c *Config, id string) {
	p, w := c.ProductAgent, c.AIWorkbench
	p.AllowedOrganizationIDs = append([]string{id}, p.AllowedOrganizationIDs...)
	w.AllowedOrganizationIDs = append(w.AllowedOrganizationIDs, id)
	p.ContentTextPolicies[id] = p.ContentTextPolicies["org"]
	w.PlanningTextPolicies[id] = w.PlanningTextPolicies["org"]
}

func TestContentOrganizationScopeIsAnExactSet(t *testing.T) {
	for _, n := range []int{2, 64, 65} {
		c := contentTasksConfig(t)
		c.ProductAgent.ContentConfigurationOnly = true
		for i := 1; i < n; i++ {
			addContentOrganization(c, fmt.Sprintf("org-%d", i))
		}
		if n == 65 {
			require.Error(t, c.validate())
			continue
		}
		require.NoError(t, c.validate())
	}
	for name, change := range map[string]func(*Config){
		"empty": func(c *Config) {
			c.ProductAgent.AllowedOrganizationIDs = nil
			c.AIWorkbench.AllowedOrganizationIDs = nil
		},
		"wrong set":           func(c *Config) { c.ProductAgent.AllowedOrganizationIDs[0] = "org-c" },
		"duplicate product":   func(c *Config) { c.ProductAgent.AllowedOrganizationIDs[0] = "org" },
		"duplicate workbench": func(c *Config) { c.AIWorkbench.AllowedOrganizationIDs[1] = "org" },
		"invalid":             func(c *Config) { addContentOrganization(c, "   ") },
		"missing content":     func(c *Config) { delete(c.ProductAgent.ContentTextPolicies, "org-b") },
		"missing plan":        func(c *Config) { delete(c.AIWorkbench.PlanningTextPolicies, "org-b") },
		"extra plan": func(c *Config) {
			c.AIWorkbench.PlanningTextPolicies["org-c"] = c.AIWorkbench.PlanningTextPolicies["org"]
		},
		"extra content": func(c *Config) {
			c.ProductAgent.ContentTextPolicies["org-c"] = c.ProductAgent.ContentTextPolicies["org"]
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := contentTasksConfig(t)
			c.ProductAgent.ContentConfigurationOnly = true
			addContentOrganization(c, "org-b")
			change(c)
			require.Error(t, c.validate())
		})
	}
}

func TestContentConfigurationOnlyRequiresScopedContentProfile(t *testing.T) {
	valid := contentTasksConfig(t)
	valid.ProductAgent.ContentConfigurationOnly = true
	require.NoError(t, valid.validate())

	for name, change := range map[string]func(*Config){
		"agent disabled":       func(c *Config) { c.ProductAgent.Enabled = false },
		"not content-only":     func(c *Config) { c.ProductAgent.ContentOnly = false },
		"conversation only":    func(c *Config) { c.AIWorkbench.ConversationOnly = true },
		"no Workbench":         func(c *Config) { c.AIWorkbench = nil },
		"different enterprise": func(c *Config) { c.AIWorkbench.AllowedOrganizationIDs = []string{"another"} },
		"multiple enterprises": func(c *Config) { c.ProductAgent.AllowedOrganizationIDs = []string{"org", "another"} },
		"image consumer":       func(c *Config) { c.ImageAgent = &ImageAgentConfig{} },
		"private consumer":     func(c *Config) { c.AgentCustomizationDatabase = &DatabaseConfig{} },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := contentTasksConfig(t)
			cfg.ProductAgent.ContentConfigurationOnly = true
			change(cfg)
			require.ErrorContains(t, cfg.ProductAgent.validate(cfg), "content configuration scope")
		})
	}
}

func TestContentImageScope(t *testing.T) {
	makeProfile := func() *Config {
		c := contentTasksConfig(t)
		c.ProductAgent.ContentImageConfigurationOnly = true
		c.ProductAgent.Database.Database = "product_agent"
		c.AIWorkbench.Database.Database = "product_agent"
		supply := supplyRuntimeConfig(t)
		c.SupplyChain, c.StoreCenter = supply.SupplyChain, supply.StoreCenter
		c.Identity.TenantDirectoryToken = "fixture"
		i := fullImageGenericRuntimeConfig(t).ImageAgent
		i.Generation.Enabled = false
		i.Generation.UnitVersion = ""
		i.Generation.MaximumMicropoints = 0
		i.AllowedOrganizationIDs = []string{"org"}
		c.ImageAgent = i
		i.Database.Host, i.Database.Port, i.Database.Database = c.SourceAccountDatabase.Host, c.SourceAccountDatabase.Port, "retained_assets"
		i.AssetDatabase = i.Database
		i.AssetDatabase.User = "supply_asset_runtime"
		c.SupplyChain.AssetDatabase = i.AssetDatabase
		reader := i.Database
		reader.User = "account_audit_image_reader"
		reader.MaxConnections = 2
		c.AccountAuditUsage = &AccountAuditUsageConfig{Image: reader}
		return c
	}
	t.Run("dedicated image enterprise need not be first", func(t *testing.T) {
		c := makeProfile()
		addContentOrganization(c, "org-b")
		require.NoError(t, c.validate())
		require.Equal(t, "org", c.CoreConfig().ImageAgent.RestrictedOrganization)
		require.Equal(t, []string{"org"}, c.CoreConfig().ImageAgent.Admission.AllowedTenantIDs)
		c.ImageAgent.AllowedOrganizationIDs = []string{"org-c"}
		require.Error(t, c.validate())
		c.ImageAgent.AllowedOrganizationIDs = []string{"org-b", "org"}
		require.Error(t, c.validate())
	})
	t.Run("distinct title purpose", func(t *testing.T) {
		c := makeProfile()
		p := c.ProductAgent
		p.OwnedTitleOptimization = true
		require.Error(t, p.validate(c))
		writer := p.Database
		writer.User, writer.MaxConnections = "model_route_config_writer", 2
		c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
		require.NoError(t, p.validate(c))
		p.TextPolicies = p.ContentTextPolicies
		require.Error(t, p.validate(c))
		p.TextPolicies = agentRuntimeConfig().ProductAgent.TextPolicies
		p.Tokens, p.CostMicros = 5000000, 5000000
		require.NoError(t, p.validate(c))
		defs, err := c.modelRouteDefinitions()
		require.NoError(t, err)
		require.Len(t, defs, 3)
		require.True(t, defs[0].OptionalTitle)
		addContentOrganization(c, "org-b")
		require.NoError(t, p.validate(c))
		defs, err = c.modelRouteDefinitions()
		require.NoError(t, err)
		require.Len(t, defs, 5)

		p.OwnedTitleOptimization = false
		require.Error(t, p.validate(c))
		p.OwnedTitleOptimization = true
		c.TitlePilot = &TitlePilotConfig{}
		require.Error(t, p.validate(c))
		c.TitlePilot = nil
		p.ContentImageConfigurationOnly = false
		require.Error(t, p.validate(c))
	})
	t.Run("owned decision scope", func(t *testing.T) {
		c := makeProfile()
		p := c.ProductAgent
		writer := p.Database
		writer.User, writer.MaxConnections = "model_route_config_writer", 2
		c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
		c.ChannelCredentials = &ChannelCredentialsConfig{ManagementWriter: &writer, ProtectionKeyID: "fixture", ProtectionKey: "synthetic"}
		c.MarketResearch = &ResearchConfig{}
		p.Tokens, p.Steps, p.ModelCalls = 72000, 4, 2
		policy := p.ContentTextPolicies["org"]
		policy.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(governed.TitlePilotOpenAIEndpoint)
		profile := &policy.Profile
		profile.ProviderID, profile.ModelID, profile.AdapterKind = "openai", aicapability.SingleImageMiniModel, "openai-compatible"
		profile.AdapterPolicyVersion, profile.UsageMappingVersion = governed.OpenAIMiniTextAdapterPolicy, "openai-text-v1"
		profile.MaximumPromptTokens, profile.MaximumCompletionTokens, profile.MaximumInputBytes = 16000, 512, 65536
		profile.OfficialTariff.Model = profile.ModelID
		p.ContentTextPolicies["org"] = policy
		profile.BillingMode = aicapability.ModelUsageOnly
		profile.AdapterPolicyVersion = governed.OwnedDecisionPolicy
		profile.MaximumPromptTokens, profile.MaximumCompletionTokens = 32000, 4000
		profile.Currency, profile.CostPricingVersion = "", ""
		profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 0, 0
		profile.OfficialTariff = aicapability.OfficialModelTariff{}
		profile.PromptVersion, profile.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
		p.ResearchTextPolicies = map[string]governed.RoutePolicy{"org": policy}
		profile.PromptVersion, profile.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
		p.SelectionTextPolicies = map[string]governed.RoutePolicy{"org": policy}
		require.Error(t, p.validate(c))
		p.OwnedResearchSelection = true
		require.NoError(t, p.validate(c))
		defs, err := c.modelRouteDefinitions()
		require.NoError(t, err)
		require.Len(t, defs, 4)
		p.Tokens--
		require.Error(t, p.validate(c))
		p.Tokens++
		addContentOrganization(c, "org-b")
		require.Error(t, p.validate(c))
		p.ResearchTextPolicies["org-b"] = p.ResearchTextPolicies["org"]
		require.Error(t, p.validate(c))
		p.SelectionTextPolicies["org-b"] = p.SelectionTextPolicies["org"]
		require.NoError(t, p.validate(c))
		// Four policies per organization still count against the existing
		// process-wide catalog limit. The admission list grants no capacity.
		for n := 3; n <= 33; n++ {
			org := fmt.Sprintf("org-%d", n)
			addContentOrganization(c, org)
			p.ResearchTextPolicies[org] = p.ResearchTextPolicies["org"]
			p.SelectionTextPolicies[org] = p.SelectionTextPolicies["org"]
			if n == 32 {
				require.NoError(t, p.validate(c))
				full, err := c.modelRouteDefinitions()
				require.NoError(t, err)
				require.Len(t, full, 128)
			}
		}
		require.NoError(t, p.validate(c))
		_, err = c.modelRouteDefinitions()
		require.Error(t, err)
		p.SelectionTextPolicies = map[string]governed.RoutePolicy{"other": policy}
		require.Error(t, p.validate(c))
		p.SelectionTextPolicies = nil
		require.Error(t, p.validate(c))
	})
	c := makeProfile()
	require.NoError(t, c.validate())
	require.Equal(t, "org", c.CoreConfig().ImageAgent.RestrictedOrganization)
	require.Equal(t, []string{"org"}, c.CoreConfig().ImageAgent.Admission.AllowedTenantIDs)
	for name, change := range map[string]func(*Config){
		"plain":            func(c *Config) { c.ProductAgent.ContentImageConfigurationOnly = false },
		"mixed":            func(c *Config) { c.ProductAgent.ContentConfigurationOnly = true },
		"no audit":         func(c *Config) { c.AccountAuditUsage = nil },
		"other reader":     func(c *Config) { c.AccountAuditUsage.Image.User = "image_agent_runtime" },
		"different ledger": func(c *Config) { c.AccountAuditUsage.Image.Database = "image_agent" },
		"other owner":      func(c *Config) { c.SupplyChain.AssetDatabase.Database = "another" },
		"other enterprise": func(c *Config) { c.ImageAgent.AllowedOrganizationIDs = []string{"another"} },
		"many":             func(c *Config) { c.ImageAgent.AllowedOrganizationIDs = []string{"org", "another"} },
		"not full":         func(c *Config) { c.ImageAgent.WorkerConfigFile = "" },
		"missing":          func(c *Config) { c.ImageAgent = nil },
		"private":          func(c *Config) { c.AgentCustomizationDatabase = &DatabaseConfig{} },
		"batch":            func(c *Config) { c.ImageAgent.DeliveryBatchEnabled = true },
		"delivery":         func(c *Config) { c.ImageAgent.DeliveryTaskStartEnabled = true },
	} {
		t.Run(name, func(t *testing.T) { c := makeProfile(); change(c); require.Error(t, c.validate()) })
	}
}
