package currentapplication

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
)

func TestAIWorkbenchConversationOnlyNeedsNoModel(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.ProductAgent.Enabled = false
	cfg.CommercialOwnerDatabase = nil
	var w AIWorkbenchConfig
	if err := json.Unmarshal([]byte(`{"enabled":true,"conversationOnly":true,"allowedOrganizationIds":["org"]}`), &w); err != nil {
		t.Fatal(err)
	}
	w.Database = cfg.ProductAgent.Database
	w.Database.User = "ai_workbench_runtime"
	if err := w.validate(cfg); err != nil {
		t.Fatalf("model-free conversation management rejected: %v", err)
	}
	for _, test := range []struct {
		name   string
		change func(*AIWorkbenchConfig)
	}{
		{"implicit-full", func(v *AIWorkbenchConfig) { v.ConversationOnly = false }},
		{"empty-organizations", func(v *AIWorkbenchConfig) { v.AllowedOrganizationIDs = nil }},
		{"duplicate-organizations", func(v *AIWorkbenchConfig) { v.AllowedOrganizationIDs = []string{"org", "org"} }},
		{"invalid-organization", func(v *AIWorkbenchConfig) { v.AllowedOrganizationIDs = []string{" org"} }},
		{"wrong-owner", func(v *AIWorkbenchConfig) { v.Database.Database = "other" }},
		{"wrong-role", func(v *AIWorkbenchConfig) { v.Database.User = "product_agent_runtime" }},
		{"unbounded-pool", func(v *AIWorkbenchConfig) { v.Database.MaxConnections = 9 }},
		{"commerce-decisions-in-model-free-chat", func(v *AIWorkbenchConfig) { v.CommerceDecision = &aiworkbench.CommerceGoalDeployment{} }},
		{"model-policy", func(v *AIWorkbenchConfig) { v.PlanningTextPolicies = map[string]governed.RoutePolicy{"org": {}} }},
		{"chat-intent-policy", func(v *AIWorkbenchConfig) { v.ChatIntentTextPolicies = map[string]governed.RoutePolicy{"org": {}} }},
		{"chat-turns-without-execution", func(v *AIWorkbenchConfig) { v.ChatTurnsEnabled = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			copy := w
			test.change(&copy)
			if copy.validate(cfg) == nil {
				t.Fatal("unsafe conversation configuration admitted")
			}
		})
	}
	cfg.ProductAgent.Enabled = true
	if w.validate(cfg) == nil {
		t.Fatal("conversation-only mode admitted alongside execution")
	}
}

func TestShopTitleReceiptsDeclarativeLocalOptIn(t *testing.T) {
	cfg := contentTasksConfig(t)
	w := cfg.AIWorkbench
	if w.ShopTitleReceipts {
		t.Fatal("old manifest silently enabled a new history read route")
	}
	if err := w.validate(cfg); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"shopTitleReceipts":true}`), w); err != nil || !w.ShopTitleReceipts {
		t.Fatalf("explicit ShopTitleReceipts manifest value was not retained: %v", err)
	}
	if err := w.validate(cfg); err == nil {
		t.Fatal("title receipts admitted without an existing Store owner")
	}
	// Validate only the Chat feature's composition here, without opening any
	// DB/store/model or requiring startup preparation for the Store owner.
	cfg.StoreCenter = &StoreCenterConfig{Enabled: true, Shopify: &ShopifyConfig{}}
	if err := w.validate(cfg); err != nil {
		t.Fatalf("read-only receipt opt-in rejected alongside existing Chat dependencies: %v", err)
	}
	for name, change := range map[string]func(*Config){
		"disabled chat":     func(c *Config) { c.AIWorkbench.Enabled = false },
		"storage only chat": func(c *Config) { c.AIWorkbench.ConversationOnly = true },
		"no content tasks":  func(c *Config) { c.AIWorkbench.ContentTasks = false },
		"no collections":    func(c *Config) { c.ProductCollections = false },
		"disabled store":    func(c *Config) { c.StoreCenter.Enabled = false },
		"unconfigured shop": func(c *Config) { c.StoreCenter.Shopify = nil },
	} {
		t.Run(name, func(t *testing.T) {
			copy := *cfg
			chat, stores := *cfg.AIWorkbench, *cfg.StoreCenter
			copy.AIWorkbench, copy.StoreCenter = &chat, &stores
			change(&copy)
			if err := copy.AIWorkbench.validate(&copy); err == nil {
				t.Fatal("title receipts admitted without required existing owner")
			}
		})
	}
}

func TestStoreRoutePolicyNeedsItsOwnExplicitContract(t *testing.T) {
	cfg := agentRuntimeConfig()
	policy := cfg.ProductAgent.TextPolicies["org"]
	policy.Profile.ClientName = "chat"
	policy.Profile.PromptVersion = "ai-workbench-chat-plan-v1"
	policy.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	policy.Profile.MaximumPromptTokens = 4096
	policy.Profile.MaximumCompletionTokens = 1024
	policy.Profile.MaximumInputBytes = 128 << 10
	policy.Profile.MaximumOutputBytes = 16 << 10
	w := &AIWorkbenchConfig{Enabled: true, Database: cfg.ProductAgent.Database, PlanningTextPolicies: map[string]governed.RoutePolicy{"org": policy}}
	w.Database.User = "ai_workbench_runtime"
	cfg.AIWorkbench = w
	route := policy
	route.Profile.PromptVersion = einorouter.PromptVersion
	route.Profile.OutputSchemaVersion = einorouter.SchemaVersion
	w.StoreRouteTextPolicies = map[string]governed.RoutePolicy{"org": route}
	if err := w.validate(cfg); err != nil {
		t.Fatal(err)
	}
	fixed := route
	cfg.ProductAgent.Tokens = policy.Profile.MaximumPromptTokens + policy.Profile.MaximumCompletionTokens
	fixed.Profile.MaximumPromptTokens++
	w.StoreRouteTextPolicies["org"] = fixed
	if err := w.validate(cfg); err == nil {
		t.Fatal("fixed store route exceeds the configured task allowance")
	}

	route = fixed
	route.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(aicapability.OfficialOpenAITextEndpoint)
	route.Profile.ProviderID = "openai"
	route.Profile.ModelID = aicapability.SingleImageMiniModel
	route.Profile.AdapterPolicyVersion = aicapability.OpenAIMiniTextPolicy
	route.Profile.UsageMappingVersion = "openai-text-v1"
	w.StoreRouteTextPolicies["org"] = route
	if err := w.validate(cfg); err != nil {
		t.Fatalf("official Mini capacity should be allocated at request time: %v", err)
	}

	route.Profile.PromptVersion = policy.Profile.PromptVersion
	w.StoreRouteTextPolicies["org"] = route
	if err := w.validate(cfg); err == nil {
		t.Fatal("planning prompt cannot qualify as route contract")
	}
}

func TestAIWorkbenchRejectsSharedProductAgentRuntimeRole(t *testing.T) {
	cfg := agentRuntimeConfig()
	planning := cfg.ProductAgent.TextPolicies["org"]
	planning.Profile.ClientName = "chat"
	planning.Profile.PromptVersion = "ai-workbench-chat-plan-v1"
	planning.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	planning.Profile.MaximumCompletionTokens = 4096
	planning.Profile.MaximumInputBytes = 128 << 10
	cfg.AIWorkbench = &AIWorkbenchConfig{Enabled: true, Database: cfg.ProductAgent.Database,
		PlanningTextPolicies: map[string]governed.RoutePolicy{"org": planning}}
	cfg.AIWorkbench.Database.User = "ai_workbench_runtime"
	if err := cfg.AIWorkbench.validate(cfg); err != nil {
		t.Fatalf("distinct runtime role rejected: %v", err)
	}
	cfg.ProductAgent.Database.User = cfg.AIWorkbench.Database.User
	if err := cfg.AIWorkbench.validate(cfg); err == nil {
		t.Fatal("shared Product Agent and AI Workbench runtime role admitted")
	}
}

func TestChatImageStorageRequiresHTTPSOutsidePrivateNetwork(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.ProductCollections = true
	cfg.StorageCapacity = true
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{}
	planning := cfg.ProductAgent.TextPolicies["org"]
	planning.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
	planning.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	planning.Profile.MaximumCompletionTokens = 4096
	planning.Profile.MaximumInputBytes = 128 << 10
	planning.Profile.MaximumOutputBytes = 16 << 10
	cfg.ProductAgent.ContentTextPolicies = cfg.ProductAgent.TextPolicies
	w := &AIWorkbenchConfig{
		Enabled:                true,
		ContentTasks:           true,
		Database:               cfg.ProductAgent.Database,
		AllowedOrganizationIDs: []string{"org"},
		PlanningTextPolicies:   map[string]governed.RoutePolicy{"org": planning},
		ChatImageStorage: &KnowledgeStorageConfig{
			Region: "local", Bucket: "chat-images", Mode: "aws",
			AccessKeyID: "isolated-access", SecretAccessKey: "isolated-secret",
		},
	}
	w.Database.User = "ai_workbench_runtime"
	for _, tc := range []struct {
		endpoint string
		allowed  bool
	}{
		{"http://objects.example.com:9000", false},
		{"https://objects.example.com", true},
		{"http://127.0.0.1:9000", true},
		{"http://knowledge-objects:9000", true},
		{"", true},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			w.ChatImageStorage.Endpoint = tc.endpoint
			if err := w.validate(cfg); (err == nil) != tc.allowed {
				t.Fatalf("endpoint allowed = %t, want %t (error: %v)", err == nil, tc.allowed, err)
			}
		})
	}
}

func TestScheduledWorkbenchRequiresExplicitExecutionAndTemporal(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.Identity.TenantDirectoryToken = "fixture-service-token"
	w := AIWorkbenchConfig{Enabled: true, ContentTasks: true, Schedules: &AIWorkbenchSchedulesConfig{TemporalAddress: "127.0.0.1:7233", TemporalNamespace: "default"}}
	if err := w.validateSchedules(cfg); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*AIWorkbenchConfig){
		func(c *AIWorkbenchConfig) { c.ConversationOnly = true },
		func(c *AIWorkbenchConfig) { c.ContentTasks = false },
		func(c *AIWorkbenchConfig) { c.Enabled = false },
		func(c *AIWorkbenchConfig) { s := *c.Schedules; s.TemporalAddress = "0.0.0.0:7233"; c.Schedules = &s },
		func(c *AIWorkbenchConfig) { s := *c.Schedules; s.TemporalNamespace = ""; c.Schedules = &s },
	} {
		copy := w
		change(&copy)
		if copy.validateSchedules(cfg) == nil {
			t.Fatal("incomplete scheduled execution admitted")
		}
	}
}

func TestOfficialMiniSkillAuthoringCanStartWithSmallerTaskBudget(t *testing.T) {
	cfg := agentRuntimeConfig()
	plan := cfg.ProductAgent.TextPolicies["org"]
	plan.Profile.ClientName = "chat"
	plan.Profile.PromptVersion = "ai-workbench-chat-plan-v1"
	plan.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	plan.Profile.MaximumPromptTokens = 4096
	plan.Profile.MaximumCompletionTokens = 512
	plan.Profile.MaximumInputBytes = 64 << 10
	cfg.ProductAgent.Tokens = 4608
	w := &AIWorkbenchConfig{Enabled: true, Database: cfg.ProductAgent.Database, PlanningTextPolicies: map[string]governed.RoutePolicy{"org": plan}}
	w.Database.User = "ai_workbench_runtime"
	cfg.AIWorkbench = w
	authoring := plan
	authoring.Profile.PromptVersion = "ai-workbench-skill-authoring-v2"
	authoring.Profile.OutputSchemaVersion = "personal-title-skill-draft-v2"
	authoring.Profile.MaximumPromptTokens = 16384
	authoring.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(aicapability.OfficialOpenAITextEndpoint)
	authoring.Profile.ProviderID, authoring.Profile.ModelID = "openai", aicapability.SingleImageMiniModel
	authoring.Profile.AdapterPolicyVersion, authoring.Profile.UsageMappingVersion = aicapability.OpenAIMiniTextPolicy, "openai-text-v1"
	w.SkillAuthoringTextPolicies = map[string]governed.RoutePolicy{"org": authoring}
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Bindings: []qualified.Definition{{
		Scope: routeconfig.Scope{OrganizationID: "org", Capability: string(aicapability.OperationAIWorkbenchSkillAuthoring)},
		Text:  &authoring, ReferenceVersion: "fixture", ConnectionID: "fixture", PriceID: "fixture",
	}}}
	if err := w.validate(cfg); err != nil {
		t.Fatalf("official Mini skill should use a per-request allowance: %v", err)
	}
	cfg.ModelRoutePricing.Bindings = nil
	if w.validate(cfg) == nil {
		t.Fatal("shape alone must not qualify as a skill authoring route")
	}
}

// The Qwen-purpose deployment policies are anchors. A valid prompt shape with a
// shorter authorized task budget must reach the current purpose resolver.
func TestWorkbenchQwenSkillPoliciesAcceptSmallerTaskBudget(t *testing.T) {
	cfg := agentRuntimeConfig()
	plan := cfg.ProductAgent.TextPolicies["org"]
	plan.Profile.ClientName, plan.Profile.PromptVersion = "chat", "ai-workbench-chat-plan-v1"
	plan.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	plan.Profile.MaximumPromptTokens, plan.Profile.MaximumCompletionTokens, plan.Profile.MaximumInputBytes = 4096, 512, 64<<10
	cfg.ProductAgent.Tokens = 4608
	w := &AIWorkbenchConfig{Enabled: true, Database: cfg.ProductAgent.Database, PlanningTextPolicies: map[string]governed.RoutePolicy{"org": plan}}
	w.Database.User = "ai_workbench_runtime"
	cfg.AIWorkbench = w
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{}
	for _, entry := range []struct {
		operation      aicapability.Operation
		prompt, output string
		policies       *map[string]governed.RoutePolicy
	}{
		{aicapability.OperationAIWorkbenchChatIntent, "ai-workbench-chat-intent-v1", "ai-workbench-chat-intent-decision-v1", &w.ChatIntentTextPolicies},
		{aicapability.OperationAIWorkbenchSkillAuthoring, "ai-workbench-skill-authoring-v2", "personal-title-skill-draft-v2", &w.SkillAuthoringTextPolicies},
	} {
		policy := plan
		policy.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest("https://dashscope.aliyuncs.com/api/v2/apps/protocols/compatible-mode/v1")
		p := &policy.Profile
		p.ConnectionID = aicapability.ScopedCommandID("uc-", "create-channel-v1", "org", "actor", "qwen-workbench-fixture")
		p.ProviderID, p.ModelID, p.AdapterKind = "bailian", "qwen4-max", "bailian-responses"
		p.AdapterPolicyVersion, p.UsageMappingVersion = governed.BailianResponsesPolicy, aicapability.ReferenceTextTotalsV1
		p.BillingMode = aicapability.ModelPlatformPoints
		p.PromptVersion, p.OutputSchemaVersion = entry.prompt, entry.output
		p.MaximumPromptTokens, p.MaximumCompletionTokens = 8192, 256
		*entry.policies = map[string]governed.RoutePolicy{"org": policy}
		cfg.ModelRoutePricing.Bindings = append(cfg.ModelRoutePricing.Bindings, qualified.Definition{
			Scope: routeconfig.Scope{OrganizationID: "org", Capability: string(entry.operation)},
			Text:  &policy, ReferenceVersion: "fixture", ConnectionID: p.ConnectionID, PriceID: "fixture",
		})
	}
	if err := w.validate(cfg); err != nil {
		t.Fatalf("current Qwen workbench purposes must resolve per request: %v", err)
	}
	cfg.ModelRoutePricing.Bindings = nil
	if w.validate(cfg) == nil {
		t.Fatal("a purpose anchor does not replace its current model binding")
	}
}

func TestWorkbenchEstimatedProjectPlanAnchorCanExceedTaskBudget(t *testing.T) {
	cfg := agentRuntimeConfig()
	cfg.ProductCollections = true
	cfg.ProjectCenter = &ProjectCenterConfig{}
	cfg.ProductAgent.Tokens = 3500
	original := cfg.ProductAgent.TextPolicies["org"]
	cfg.ProductAgent.ContentTextPolicies = map[string]governed.RoutePolicy{"org": original}
	plan := original
	plan.Profile.ClientName, plan.Profile.PromptVersion = "chat", "ai-workbench-chat-plan-v3"
	plan.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	plan.Profile.MaximumPromptTokens, plan.Profile.MaximumCompletionTokens, plan.Profile.MaximumInputBytes = 2400, 400, 64<<10
	project := plan
	project.Profile.ClientName, project.Profile.ConnectionID = "project", "project-fixture"
	project.Profile.PromptVersion, project.Profile.OutputSchemaVersion = pc.PlanPromptVersion, pc.PlanSchemaVersion
	project.Profile.MaximumPromptTokens, project.Profile.MaximumCompletionTokens = 4096, 1024
	project.Profile.MaximumOutputBytes = pc.PlanMaxBytes
	w := &AIWorkbenchConfig{Enabled: true, ContentTasks: true, Database: cfg.ProductAgent.Database,
		AllowedOrganizationIDs: []string{"org"}, OptionalProjectPlanOrganizations: []string{"org"},
		PlanningTextPolicies: map[string]governed.RoutePolicy{"org": plan}, ProjectPlanTextPolicies: map[string]governed.RoutePolicy{"org": project}}
	w.Database.User = "ai_workbench_runtime"
	cfg.AIWorkbench = w
	cfg.ModelRoutePricing = &ModelRoutePricingConfig{Bindings: []qualified.Definition{{
		Scope: routeconfig.Scope{OrganizationID: "org", Capability: string(aicapability.OperationAIWorkbenchProjectPlan)},
		Text:  &project, ConnectionID: project.Profile.ConnectionID, PriceID: "fixture", ReferenceVersion: "fixture", MaximumMicropoints: 7_168_000,
	}}}
	if w.validate(cfg) == nil {
		t.Fatal("the fixed optional purpose must still fit the whole task")
	}
	if err := json.Unmarshal([]byte(`{"estimatedProjectPlanOrganizations":["org"]}`), w); err != nil {
		t.Fatal(err)
	}
	if err := w.validate(cfg); err != nil {
		t.Fatalf("an estimate-only optional project plan uses its smaller task budget: %v", err)
	}
	cfg.ModelRoutePricing.Bindings[0].MaximumMicropoints = 0
	if err := w.validate(cfg); err != nil {
		t.Fatalf("priced estimate must be admissible without a separate point limit: %v", err)
	}
	cfg.ModelRoutePricing.Bindings[0].MaximumMicropoints = -1
	if err := w.validate(cfg); err == nil {
		t.Fatal("negative limits cannot inherit the original amount")
	}
}
