package currentapplication

import (
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelRouteWriterUsesOneOriginalOwnerPool(t *testing.T) {
	owner := &DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "model_route_config_writer", Database: "product_agent", MaxConnections: 2}
	m := &ModelRoutePricingConfig{Writer: owner}
	require.Equal(t, 2, m.writerConnections(*owner))
	other := *owner
	other.Port++
	require.Zero(t, m.writerConnections(other))
	m.Writer = nil
	require.Zero(t, m.writerConnections(*owner))
}

func TestModelRouteEnrichesSameAnchorOnceWithoutWideningConsumer(t *testing.T) {
	c := agentRuntimeConfig()
	writer := c.ProductAgent.Database
	writer.User, writer.MaxConnections = "model_route_config_writer", 2
	p := c.ProductAgent.TextPolicies["org"]
	def := qualified.Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(aicapability.OperationProductAgentDecision)}, Text: &p, Manufacturer: "deepseek", Region: "cn-beijing", ServiceType: "standard-sync", Channel: "bailian-beijing", PriceID: "synthetic-price", ReferenceVersion: "synthetic-reference", BoundEvidenceVersion: "synthetic-bound"}
	c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer, Bindings: []qualified.Definition{def}}
	defs, err := c.modelRouteDefinitions()
	require.NoError(t, err, "same admitted (scope,id) enriches the anchor instead of duplicating it")
	require.Len(t, defs, 1)
	require.Equal(t, def.ReferenceVersion, defs[0].ReferenceVersion)
	require.Equal(t, p.ShapeProfile(), defs[0].Text.ShapeProfile())
	c.ModelRoutePricing.Bindings[0].MaximumCostMicros = c.ProductAgent.CostMicros - 1
	defs, err = c.modelRouteDefinitions()
	require.NoError(t, err)
	require.Equal(t, c.ProductAgent.CostMicros-1, defs[0].MaximumCostMicros)
	c.ModelRoutePricing.Bindings[0].MaximumCostMicros = -1
	_, err = c.modelRouteDefinitions()
	require.Error(t, err)
	c.ModelRoutePricing.Bindings[0] = def
	c.ModelRoutePricing.Bindings = append(c.ModelRoutePricing.Bindings, def)
	_, err = c.modelRouteDefinitions()
	require.Error(t, err, "two explicit definitions still conflict")
	c.ModelRoutePricing.Bindings = []qualified.Definition{def}
	wider := p
	wider.Profile.MaximumPromptTokens++
	c.ModelRoutePricing.Bindings[0].Text = &wider
	_, err = c.modelRouteDefinitions()
	require.Error(t, err, "enrichment must not raise the original token bound")
}

func TestImageRouteUsesOnlyEnabledGenerationCeiling(t *testing.T) {
	cfg := agentRuntimeConfig()
	writer := cfg.ProductAgent.Database
	writer.User, writer.MaxConnections = "model_route_config_writer", 2
	cfg.ImageAgent = &ImageAgentConfig{AllowedOrganizationIDs: []string{"org"}}
	g := &cfg.ImageAgent.Generation
	g.Enabled, g.UnitVersion, g.MaximumMicropoints = true, aicapability.AIPointMicrounitV1, 70_000_000
	image := &qualified.ImageAdmission{UnitVersion: g.UnitVersion, ClientName: "image", Provider: "openai", Model: aicapability.FlareImageModel, Endpoint: "https://api.openai.com/v1"}
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer, Bindings: []qualified.Definition{{
		Scope: d.Scope{OrganizationID: "org", Capability: d.ImageCapability}, Image: image,
	}}}
	for _, limit := range []int64{0, g.MaximumMicropoints - 1} {
		image.MaximumMicropoints = limit
		defs, err := cfg.modelRouteDefinitions()
		require.NoError(t, err)
		require.Equal(t, limit, image.MaximumMicropoints, "do not update the stored configuration")
		want := g.MaximumMicropoints
		if limit > 0 {
			want = limit
		}
		require.Equal(t, want, defs[len(defs)-1].Image.MaximumMicropoints)
	}
	for _, limit := range []int64{-1, g.MaximumMicropoints + 1} {
		image.MaximumMicropoints = limit
		_, err := cfg.modelRouteDefinitions()
		require.Error(t, err)
	}
	image.MaximumMicropoints = 0
	g.MaximumMicropoints = 0
	_, err := cfg.modelRouteDefinitions()
	require.Error(t, err)
}

func TestManagedCandidateProvisionUsesExplicitSharedConnection(t *testing.T) {
	c, in := channelProvisionFixture()
	_, e := c.modelRouteDefinitions()
	require.NoError(t, e)
	require.NoError(t, ValidateChannelCredentialProvision(c, in))
	in.ConnectionID = "unadmitted"
	require.Error(t, ValidateChannelCredentialProvision(c, in))
}

func TestManagedSelectionKeepsExistingHalfRunCostCeiling(t *testing.T) {
	c := agentRuntimeConfig()
	c.ProductCollections = true
	writer := c.ProductAgent.Database
	writer.User = "model_route_config_writer"
	writer.MaxConnections = 2
	p := c.ProductAgent.TextPolicies["org"]
	p.Profile.ClientName = "selection"
	c.ProductAgent.SelectionTextPolicies = map[string]governed.RoutePolicy{"org": p}
	c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
	defs, e := c.modelRouteDefinitions()
	require.NoError(t, e)
	found := false
	for _, def := range defs {
		if def.Scope.Capability == string(aicapability.OperationProductSelectionDecision) {
			found = true
			require.Equal(t, c.ProductAgent.CostMicros/2, def.MaximumCostMicros)
		}
	}
	require.True(t, found)
}

func TestDecisionBindingsKeepTighterCostCeilings(t *testing.T) {
	for _, op := range []aicapability.Operation{aicapability.OperationProductResearchDecision, aicapability.OperationProductSelectionDecision} {
		t.Run(string(op), func(t *testing.T) {
			c := agentRuntimeConfig()
			c.ProductCollections = true
			writer := c.ProductAgent.Database
			writer.User, writer.MaxConnections = "model_route_config_writer", 2
			p := c.ProductAgent.TextPolicies["org"]
			c.ProductAgent.TextPolicies = nil
			if op == aicapability.OperationProductResearchDecision {
				c.MarketResearch = &ResearchConfig{}
				p.Profile.PromptVersion, p.Profile.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
				c.ProductAgent.ResearchTextPolicies = map[string]governed.RoutePolicy{"org": p}
			} else {
				p.Profile.PromptVersion, p.Profile.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
				c.ProductAgent.SelectionTextPolicies = map[string]governed.RoutePolicy{"org": p}
			}
			binding := qualified.Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(op)}, Text: &p, MaximumMicropoints: 12345}
			c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer, Bindings: []qualified.Definition{binding}}
			half := c.ProductAgent.CostMicros / 2
			for _, tc := range []struct{ declared, want int64 }{{0, half}, {half + 1, half}, {half - 1, half - 1}} {
				c.ModelRoutePricing.Bindings[0].MaximumCostMicros = tc.declared
				defs, err := c.modelRouteDefinitions()
				require.NoError(t, err)
				require.Len(t, defs, 1)
				require.Equal(t, tc.want, defs[0].MaximumCostMicros)
				require.Equal(t, binding.MaximumMicropoints, defs[0].MaximumMicropoints)
			}
			c.ModelRoutePricing.Bindings[0].MaximumCostMicros = -1
			_, err := c.modelRouteDefinitions()
			require.Error(t, err)
		})
	}
}

func TestResearchAdmissionDescriptorUsesSharedPriceAtExecution(t *testing.T) {
	c := agentRuntimeConfig()
	c.ProductCollections = true
	c.MarketResearch = &ResearchConfig{}
	p := c.ProductAgent.TextPolicies["org"]
	p.Profile.PromptVersion, p.Profile.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
	p.Profile.OfficialTariff = aicapability.OfficialModelTariff{}
	c.ProductAgent.TextPolicies = nil
	c.ProductAgent.ResearchTextPolicies = map[string]governed.RoutePolicy{"org": p}
	require.NoError(t, c.ProductAgent.validate(c), "private descriptors declare bounds; the shared owner supplies execution prices")
	writer := c.ProductAgent.Database
	writer.User, writer.MaxConnections = "model_route_config_writer", 2
	c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
	defs, err := c.modelRouteDefinitions()
	require.NoError(t, err)
	require.Len(t, defs, 1)
	require.Equal(t, string(aicapability.OperationProductResearchDecision), defs[0].Scope.Capability)
	require.Equal(t, c.ProductAgent.CostMicros/2, defs[0].MaximumCostMicros)
	require.False(t, defs[0].Text.Profile.OfficialTariff.Valid(), "an admission descriptor cannot become a serving price")

	for _, field := range []string{"tokens", "cost"} {
		invalid := *c.ProductAgent
		cost, err := p.ShapeProfile().MaximumCost()
		require.NoError(t, err)
		invalid.Tokens, invalid.CostMicros = 2*(p.Profile.MaximumPromptTokens+p.Profile.MaximumCompletionTokens), 2*cost
		if field == "tokens" {
			invalid.Tokens--
		} else {
			invalid.CostMicros--
		}
		require.Error(t, invalid.validate(c), "the existing two-call bound remains required: %s", field)
	}
}

func TestModelRoutePricingAdmitsOnlyAssembledConsumers(t *testing.T) {
	for _, tc := range []struct {
		name       string
		capability aicapability.Operation
		prompt     string
		schema     string
		policies   func(*ProductAgentConfig, map[string]governed.RoutePolicy)
		enable     func(*Config)
	}{
		{"materials", aicapability.OperationListingMaterialsDecision, agentconfig.MaterialsPromptVersion, agentconfig.MaterialsActionVersion,
			func(p *ProductAgentConfig, policies map[string]governed.RoutePolicy) {
				p.MaterialsTextPolicies = policies
			},
			func(c *Config) { c.SupplyChain = &SupplyChainConfig{} }},
		{"selection", aicapability.OperationProductSelectionDecision, agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion,
			func(p *ProductAgentConfig, policies map[string]governed.RoutePolicy) {
				p.SelectionTextPolicies = policies
			},
			func(c *Config) { c.ProductCollections = true }},
		{"diagnosis", aicapability.OperationShopDiagnosisDecision, agentconfig.DiagnosisPromptVersion, agentconfig.DiagnosisActionVersion,
			func(p *ProductAgentConfig, policies map[string]governed.RoutePolicy) {
				p.DiagnosisTextPolicies = policies
			},
			func(c *Config) { c.StoreCenter = &StoreCenterConfig{Enabled: true, OperationsCockpit: true} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, enabled := range []bool{false, true} {
				c := agentRuntimeConfig()
				writer := c.ProductAgent.Database
				writer.User, writer.MaxConnections = "model_route_config_writer", 2
				c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
				policy := c.ProductAgent.TextPolicies["org"]
				policy.Profile.ClientName = tc.name
				policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = tc.prompt, tc.schema
				tc.policies(c.ProductAgent, map[string]governed.RoutePolicy{"org": policy})
				if enabled {
					tc.enable(c)
				}
				defs, err := c.modelRouteDefinitions()
				require.NoError(t, err)
				catalog, err := qualified.NewCatalog(defs)
				require.NoError(t, err)
				scope := d.Scope{OrganizationID: "org", Capability: string(tc.capability)}
				require.Equal(t, enabled, slices.Contains(catalog.Scopes("org"), scope), "consumer enabled=%v", enabled)
				candidate := policy
				candidate.Profile.ClientName += "-candidate"
				c.ModelRoutePricing.Bindings = []qualified.Definition{{Scope: scope, Text: &candidate}}
				_, err = c.modelRouteDefinitions()
				if enabled {
					require.NoError(t, err)
				} else {
					require.Error(t, err, "candidate descriptors must not reopen an unavailable consumer")
					c.ModelRoutePricing.Bindings = nil
					c.ProductAgent.TextPolicies = nil
					_, err = c.modelRouteDefinitions()
					require.Error(t, err, "management requires at least one assembled text consumer")
				}
			}
		})
	}
}

func TestModelRoutePricingRequiresSameOwnerAndBoundedWriter(t *testing.T) {
	c := agentRuntimeConfig()
	writer := c.ProductAgent.Database
	writer.User = "model_route_config_writer"
	writer.MaxConnections = 2
	c.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer}
	defs, e := c.modelRouteDefinitions()
	require.NoError(t, e)
	require.NotEmpty(t, defs)
	_, e = qualified.NewCatalog(defs)
	require.NoError(t, e)
	for _, change := range []func(*DatabaseConfig){func(v *DatabaseConfig) { v.Database = "other" }, func(v *DatabaseConfig) { v.User = c.ProductAgent.Database.User }, func(v *DatabaseConfig) { v.MaxConnections = 9 }} {
		bad := writer
		change(&bad)
		c.ModelRoutePricing.Writer = &bad
		_, e = c.modelRouteDefinitions()
		require.Error(t, e)
	}
	c.ModelRoutePricing.Writer = &writer
	def := defs[0]
	p := *def.Text
	p.Profile.ClientName = "other-binding"
	p.Profile.PromptVersion = "wrong"
	def.Text = &p
	c.ModelRoutePricing.Bindings = []qualified.Definition{def}
	_, e = c.modelRouteDefinitions()
	require.Error(t, e)
	c.ModelRoutePricing.Bindings = []qualified.Definition{{Scope: d.Scope{OrganizationID: "unadmitted", Capability: def.Scope.Capability}, Text: def.Text}}
	_, e = c.modelRouteDefinitions()
	require.Error(t, e)
}

func TestModelRoutePricingAdmitsBoundChatImagesThroughApplicationConfig(t *testing.T) {
	cfg := agentRuntimeConfig()
	writer := cfg.ProductAgent.Database
	writer.User, writer.MaxConnections = "model_route_config_writer", 2
	policy := cfg.ProductAgent.TextPolicies["org"]
	policy.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(governed.TitlePilotOpenAIEndpoint)
	policy.Profile.ProviderID = "openai"
	policy.Profile.AdapterKind = "openai-compatible"
	policy.Profile.ModelID = aicapability.SingleImageMiniModel
	policy.Profile.AdapterPolicyVersion = aicapability.ChatImageAdapterPolicy
	policy.Profile.PromptVersion = aicapability.ChatImagePromptVersion
	policy.Profile.OutputSchemaVersion = aicapability.ChatImageAnswerVersion
	policy.Profile.UsageMappingVersion = "openai-text-v1"
	policy.Profile.MaximumInputBytes = aicapability.MaximumChatImageWire
	policy.Profile.MaximumPromptTokens = 18_000
	require.True(t, governed.ValidRouteShape(policy.ShapeProfile(), aicapability.OperationAIWorkbenchChatImages))
	config, err := json.Marshal(map[string]any{
		"enabled": true, "contentTasks": true, "chatImageStorage": struct{}{},
		"chatImageTextPolicies": map[string]governed.RoutePolicy{"org": policy},
	})
	require.NoError(t, err)
	cfg.AIWorkbench = &AIWorkbenchConfig{}
	require.NoError(t, json.Unmarshal(config, cfg.AIWorkbench))
	cfg.StorageCapacity = true
	scope := d.Scope{OrganizationID: "org", Capability: string(aicapability.OperationAIWorkbenchChatImages)}
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Writer: &writer, Bindings: []qualified.Definition{{
		Scope: scope, Text: &policy, ReferenceVersion: "vision-test", MaximumMicropoints: 30_000_000,
	}}}
	defs, err := cfg.modelRouteDefinitions()
	require.NoError(t, err)
	catalog, err := qualified.NewCatalog(defs)
	require.NoError(t, err)
	require.Contains(t, catalog.Scopes("org"), scope)
	require.Equal(t, []string{policy.Profile.ClientName}, catalog.Candidates(scope))

	wider := policy
	wider.Profile.MaximumPromptTokens++
	cfg.ModelRoutePricing.Bindings[0].Text = &wider
	_, err = cfg.modelRouteDefinitions()
	require.Error(t, err, "a priced candidate cannot enlarge its consumer budget")

	cfg.ModelRoutePricing.Bindings[0].Text = &policy
	cfg.AIWorkbench.ChatImageStorage = nil
	_, err = cfg.modelRouteDefinitions()
	require.Error(t, err, "the binding cannot enable a consumer when private storage is absent")
}

func TestProviderPresetConfigRequiresExplicitCredentialScope(t *testing.T) {
	const id = "deepseek-official-chat-v1"
	c := &Config{ModelRoutePricing: &ModelRoutePricingConfig{}}
	scopes, err := c.providerPresetScopes()
	require.NoError(t, err)
	require.Empty(t, scopes)
	c.ModelRoutePricing.PresetRegistrationScopes = []providerPresetRegistrationScope{{OrganizationID: "org", Template: id}}
	_, err = c.providerPresetScopes()
	require.Error(t, err)
	c.ChannelCredentials = &ChannelCredentialsConfig{ManagementWriter: &DatabaseConfig{}, ProtectionKeyID: "synthetic", ProtectionKey: "fixture"}
	scopes, err = c.providerPresetScopes()
	require.NoError(t, err)
	require.Len(t, scopes, 1)
	c.ModelRoutePricing.PresetRegistrationScopes = append(c.ModelRoutePricing.PresetRegistrationScopes, c.ModelRoutePricing.PresetRegistrationScopes[0])
	_, err = c.providerPresetScopes()
	require.Error(t, err)
	c.ModelRoutePricing.PresetRegistrationScopes = []providerPresetRegistrationScope{{OrganizationID: "org", Template: "openai-compatible-mini-v1"}}
	_, err = c.providerPresetScopes()
	require.Error(t, err)
	c.ModelRoutePricing.PresetRegistrationScopes = []providerPresetRegistrationScope{{OrganizationID: "platform-model-channel-owner", Template: id}}
	_, err = c.providerPresetScopes()
	require.Error(t, err)
	c.ModelRoutePricing.PlatformMaintainerOrganization = "trusted"
	scopes, err = c.providerPresetScopes()
	require.NoError(t, err)
	require.Len(t, scopes, 1)
}
