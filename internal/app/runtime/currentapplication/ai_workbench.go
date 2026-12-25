package currentapplication

import (
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"net"
	"slices"
	"strconv"
	"time"

	modelconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
)

// AIWorkbenchConfig uses the Product Agent's logical database with its own
// least-privilege role. Planning policies never borrow title admission.
type AIWorkbenchConfig struct {
	DynamicCommerceGoal               bool                                           `json:"dynamicCommerceGoal,omitempty"`
	CommerceDecision                  *aiworkbench.CommerceGoalDeployment            `json:"commerceDecision,omitempty"`
	CompatibleModelDirectory          *qualified.CompatibleModelDirectoryGrant       `json:"compatibleModelDirectory,omitempty"`
	RegisteredOfficialResponsesModels []modelconfig.RegisteredOfficialResponsesModel `json:"registeredOfficialResponsesModels,omitempty"`
	AllowManualChatCompletions        bool                                           `json:"allowManualChatCompletions,omitempty"`
	RegisteredPlainChatEnabled        bool                                           `json:"registeredPlainChatEnabled,omitempty"`
	PlainReplyOrganizationID          string                                         `json:"plainReplyOrganizationId,omitempty"`
	OwnProductAnalysis                *aiworkbench.OwnProductAnalysis                `json:"ownProductAnalysis,omitempty"`
	ChatImageTextPolicies             map[string]governed.RoutePolicy                `json:"chatImageTextPolicies,omitempty"`
	ChatImageStorage                  *KnowledgeStorageConfig                        `json:"chatImageStorage,omitempty"`
	PublicWebSearch                   bool                                           `json:"publicWebSearch,omitempty"`
	Schedules                         *AIWorkbenchSchedulesConfig                    `json:"schedules,omitempty"`
	ChatTurnsEnabled                  bool                                           `json:"chatTurnsEnabled,omitempty"`
	OwnProductIntakeEnabled           bool                                           `json:"ownProductIntakeEnabled,omitempty"`
	Enabled                           bool                                           `json:"enabled"`
	ContentTasks                      bool                                           `json:"contentTasks,omitempty"`
	ShopTitleReceipts                 bool                                           `json:"shopTitleReceipts,omitempty"`
	ConversationOnly                  bool                                           `json:"conversationOnly"`
	AllowedOrganizationIDs            []string                                       `json:"allowedOrganizationIds,omitempty"`
	Database                          DatabaseConfig                                 `json:"database"`
	PlanningTextPolicies              map[string]governed.RoutePolicy                `json:"planningTextPolicies"`
	StoreRouteTextPolicies            map[string]governed.RoutePolicy                `json:"storeRouteTextPolicies,omitempty"`
	ChatIntentTextPolicies            map[string]governed.RoutePolicy                `json:"chatIntentTextPolicies,omitempty"`
	SkillAuthoringTextPolicies        map[string]governed.RoutePolicy                `json:"skillAuthoringTextPolicies,omitempty"`
	ProjectPlanTextPolicies           map[string]governed.RoutePolicy                `json:"projectPlanTextPolicies,omitempty"`

	OptionalProjectPlanOrganizations  []string `json:"optionalProjectPlanOrganizations,omitempty"`
	EstimatedProjectPlanOrganizations []string `json:"estimatedProjectPlanOrganizations,omitempty"`

	StoreRouteChoice *qualified.StoreRouteChoiceBinding `json:"storeRouteChoice,omitempty"`
}

func (w *AIWorkbenchConfig) validate(cfg *Config) error {
	if w == nil {
		return nil
	}
	if w.DynamicCommerceGoal && ((!cfg.nativeDynamicCommerceGoalShape() && !cfg.retainedFullCommerceGoalShape()) || !cfg.channelManagementEnabled() || cfg.validateChannelSecretReader() != nil) {
		return errors.New("dynamic commerce requires the prepared native scoped Chat and existing model, research and commercial owners")
	}
	if s := w.CommerceDecision; s != nil && (!s.Valid() || s.Task.OrganizationID != w.PlainReplyOrganizationID || !w.Enabled || w.ConversationOnly || !w.ContentTasks || cfg.MarketResearch == nil || cfg.ProjectCenter == nil || cfg.ProductAgent == nil || !cfg.ProductAgent.Enabled || cfg.ModelRoutePricing == nil || !cfg.channelManagementEnabled()) {
		return errors.New("commerce decisions require the existing Chat, scoped model, research and resource owners")
	}
	if w.ShopTitleReceipts && (!w.Enabled || w.ConversationOnly || !w.ContentTasks || !cfg.ProductCollections ||
		cfg.StoreCenter == nil || !cfg.StoreCenter.Enabled || cfg.StoreCenter.Shopify == nil) {
		return errors.New("Shopify title receipts require enabled content Chat, current Product Collections and the existing Shopify Store owner")
	}
	if trial := w.OwnProductAnalysis; trial != nil && (!trial.Valid() || !w.Enabled || !w.OwnProductIntakeEnabled || w.ConversationOnly ||
		!w.ContentTasks || w.ChatImageStorage == nil || !cfg.StorageCapacity || cfg.SourceMedia == nil ||
		cfg.ProductAgent == nil || !cfg.ProductAgent.Enabled || !cfg.ProductAgent.ContentOnly || !cfg.ProductAgent.ContentImageConfigurationOnly ||
		cfg.ProductAgent.ContentTitleOnly || !cfg.channelManagementEnabled() ||
		!slices.Equal(w.AllowedOrganizationIDs, []string{trial.Organization}) ||
		!slices.Equal(cfg.ProductAgent.AllowedOrganizationIDs, []string{trial.Organization})) {
		return errors.New("Chat product analysis requires private storage and the existing single-enterprise runtime")
	}
	if choice := w.StoreRouteChoice; choice != nil {
		if !w.Enabled || w.ConversationOnly || cfg.ProductAgent == nil || !choice.Valid() ||
			cfg.ModelRoutePricing == nil || !cfg.channelManagementEnabled() {
			return errors.New("AI Workbench Choice requires bounded platform channel qualification")
		}
		seen := map[string]bool{}
		for _, org := range choice.Organizations {
			if !slices.Contains(w.AllowedOrganizationIDs, org) || cfg.ProductAgent.Enabled && !slices.Contains(cfg.ProductAgent.AllowedOrganizationIDs, org) || seen[org] {
				return errors.New("AI Workbench Choice organization scope is invalid")
			}
			seen[org] = true
		}
	}
	if w.PublicWebSearch && (!w.Enabled || cfg.ModelRoutePricing == nil || cfg.ModelRoutePricing.PlatformMaintainerOrganization == "" || !cfg.channelManagementEnabled()) {
		return errors.New("public web search requires platform channels and channel credential management")
	}
	if len(w.ChatImageTextPolicies) > 64 || len(w.ChatImageTextPolicies) > 0 && w.ChatImageStorage == nil {
		return errors.New("Chat image policies require private storage")
	}
	if w.ChatImageStorage != nil {
		if !w.Enabled || w.ConversationOnly || !w.ContentTasks || !cfg.StorageCapacity || cfg.ModelRoutePricing == nil {
			return errors.New("Chat image storage requires a metered, priced content workbench")
		}
		if err := w.ChatImageStorage.validateCapacityIdentity(); err != nil {
			return errors.New("Chat image storage identity is invalid")
		}
		if err := w.ChatImageStorage.validatePrivateEndpoint("Chat image storage"); err != nil {
			return err
		}
	}
	if org := w.PlainReplyOrganizationID; org != "" && (!w.Enabled || w.ConversationOnly || !w.ContentTasks || cfg.ModelRoutePricing == nil || !slices.Contains(w.AllowedOrganizationIDs, org) || w.PlanningTextPolicies[org].Profile.PromptVersion == "") {
		return errors.New("ordinary Chat replies require an admitted organization with current model pricing")
	}
	if w.AllowManualChatCompletions && !w.RegisteredPlainChatEnabled {
		return errors.New("manual Chat Completions requires registered plain chat")
	}
	if err := w.validateCompatibleDirectory(cfg); err != nil {
		return err
	}
	if len(w.RegisteredOfficialResponsesModels) > 0 && (!w.RegisteredPlainChatEnabled || !modelconfig.ValidRegisteredOfficialResponsesModels(w.RegisteredOfficialResponsesModels)) {
		return errors.New("registered official OpenAI Responses needs an enabled ordinary Chat and unique text-streaming model evidence")
	}
	if w.RegisteredPlainChatEnabled && (w.PlainReplyOrganizationID == "" || !cfg.channelManagementEnabled()) {
		return errors.New("registered ordinary Chat requires a single admitted organization and existing channel management")
	}
	if w.ChatTurnsEnabled && (!w.Enabled || w.ConversationOnly || cfg.ModelRoutePricing == nil) {
		return errors.New("Chat turns require an enabled priced-model workbench")
	}
	if len(w.ChatIntentTextPolicies) > 64 || len(w.ChatIntentTextPolicies) > 0 && (!w.Enabled || w.ConversationOnly || cfg.ModelRoutePricing == nil) || len(w.SkillAuthoringTextPolicies) > 64 || len(w.SkillAuthoringTextPolicies) > 0 && (!w.Enabled || w.ConversationOnly || cfg.ModelRoutePricing == nil) {
		return errors.New("Chat skill authoring requires an enabled model workbench and current model pricing")
	}
	if len(w.ProjectPlanTextPolicies) > 64 || len(w.ProjectPlanTextPolicies) > 0 &&
		(!w.Enabled || w.ConversationOnly || !w.ContentTasks || cfg.ModelRoutePricing == nil || cfg.ProjectCenter == nil) {
		return errors.New("project planning requires the content workbench, project center and current model pricing")
	}
	if len(w.OptionalProjectPlanOrganizations) > 0 &&
		(!w.Enabled || w.ConversationOnly || !w.ContentTasks || cfg.ModelRoutePricing == nil || cfg.ProjectCenter == nil ||
			len(w.OptionalProjectPlanOrganizations) > len(w.AllowedOrganizationIDs)) {
		return errors.New("optional project planning requires a priced project workbench")
	}
	for i, org := range w.OptionalProjectPlanOrganizations {
		if !slices.Contains(w.AllowedOrganizationIDs, org) || slices.Contains(w.OptionalProjectPlanOrganizations[:i], org) {
			return errors.New("optional project planning requires distinct allowed organizations")
		}
	}
	for i, org := range w.EstimatedProjectPlanOrganizations {
		if !slices.Contains(w.OptionalProjectPlanOrganizations, org) ||
			slices.Contains(w.EstimatedProjectPlanOrganizations[:i], org) {
			return errors.New("estimated project planning requires distinct optional project planning organizations")
		}
		if _, found := w.ProjectPlanTextPolicies[org]; !found {
			return errors.New("estimated project planning requires its project policy anchor")
		}
	}
	if err := w.validateSchedules(cfg); err != nil {
		return err
	}
	if cfg.ProductAgent != nil && cfg.ProductAgent.ContentTitleOnly &&
		(len(w.PlanningTextPolicies) != 0 || len(w.StoreRouteTextPolicies) != 0 || len(w.ChatIntentTextPolicies) != 0 || w.Enabled && !w.ConversationOnly) {
		return errors.New("content-title-only permits only storage-only Chat")
	}
	if !w.Enabled {
		return w.Database.validate("aiWorkbench.database")
	}
	if w.ContentTasks && (!cfg.ProductCollections || w.ConversationOnly || cfg.ProductAgent == nil || !cfg.ProductAgent.Enabled || len(cfg.ProductAgent.ContentTextPolicies) == 0) || !w.ContentTasks && cfg.ProductAgent != nil && cfg.ProductAgent.ContentOnly && !w.ConversationOnly {
		return errors.New("content tasks require an explicit content execution consumer")
	}
	if w.ConversationOnly {
		// Storage and history remain available when new daily capture is disabled.
		standaloneStorage := cfg.ProductAgent == nil
		if !standaloneStorage && (cfg.ProductAgent == nil || cfg.ProductAgent.Enabled && !cfg.ProductAgent.ContentTitleOnly && !cfg.ProductAgent.ContentOnly) || len(w.PlanningTextPolicies) != 0 || len(w.StoreRouteTextPolicies) != 0 || len(w.ChatIntentTextPolicies) != 0 ||
			w.Database.validate("aiWorkbench.database") != nil || w.Database.User != "ai_workbench_runtime" ||
			!standaloneStorage && (w.Database.User == cfg.ProductAgent.Database.User || w.Database.Host != cfg.ProductAgent.Database.Host ||
				w.Database.Port != cfg.ProductAgent.Database.Port || w.Database.Database != cfg.ProductAgent.Database.Database) ||
			w.Database.MaxConnections > 8 || len(w.AllowedOrganizationIDs) == 0 || len(w.AllowedOrganizationIDs) > 64 {
			return errors.New("conversation-only Chat requires scoped storage without model execution")
		}
		seen := map[string]bool{}
		for _, id := range w.AllowedOrganizationIDs {
			if !agent.ValidID(id) || seen[id] {
				return errors.New("conversation-only Chat organization allowlist invalid")
			}
			seen[id] = true
		}
		return nil
	}
	if w.StoreRouteChoice != nil && cfg.ProductAgent != nil && !cfg.ProductAgent.Enabled {
		return w.validateIntentOnlyChoice(cfg)
	}
	if cfg.ProductAgent == nil || !cfg.ProductAgent.Enabled || cfg.CommercialOwnerDatabase == nil ||
		w.Database.validate("aiWorkbench.database") != nil || w.Database.User != "ai_workbench_runtime" ||
		w.Database.User == cfg.ProductAgent.Database.User ||
		w.Database.Host != cfg.ProductAgent.Database.Host || w.Database.Port != cfg.ProductAgent.Database.Port ||
		w.Database.Database != cfg.ProductAgent.Database.Database || w.Database.MaxConnections > 8 ||
		len(w.PlanningTextPolicies) == 0 || len(w.PlanningTextPolicies) > 64 {
		return errors.New("AI Workbench requires its own scoped runtime on Product Agent database")
	}
	allowed := make(map[string]bool, len(cfg.ProductAgent.AllowedOrganizationIDs))
	for _, id := range cfg.ProductAgent.AllowedOrganizationIDs {
		allowed[id] = true
	}
	promptVersion := "ai-workbench-chat-plan-v1"
	if w.ContentTasks {
		promptVersion = "ai-workbench-chat-plan-v3"
		if len(w.AllowedOrganizationIDs) == 0 || len(w.AllowedOrganizationIDs) > 64 {
			return errors.New("content tasks require organization admission")
		}
		seen := map[string]bool{}
		for _, id := range w.AllowedOrganizationIDs {
			if !agent.ValidID(id) || seen[id] || !allowed[id] {
				return errors.New("invalid content task admission")
			}
			seen[id] = true
		}
		allowed = seen
	}
	for org, policy := range w.PlanningTextPolicies {
		profile := policy.ShapeProfile()
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchChatPlan) || (profile.PromptVersion != promptVersion && !(w.ContentTasks && profile.PromptVersion == "ai-workbench-chat-plan-v4")) ||
			profile.OutputSchemaVersion != "ai-workbench-plan-decision-v1" ||
			profile.Currency != cfg.ProductAgent.Currency ||
			profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.ProductAgent.Tokens ||
			profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 ||
			profile.MaximumOutputBytes > 16<<10 {
			return errors.New("AI Workbench planning policy invalid")
		}
		if _, err := profile.CostFor(profile.MaximumPromptTokens, profile.MaximumCompletionTokens); err != nil {
			return errors.New("AI Workbench planning price invalid")
		}
	}
	if len(w.StoreRouteTextPolicies) > 64 {
		return errors.New("AI Workbench store route policies invalid")
	}
	for org, policy := range w.StoreRouteTextPolicies {
		profile := policy.ShapeProfile()
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchStoreRoute) || profile.PromptVersion != einorouter.PromptVersion || profile.OutputSchemaVersion != einorouter.SchemaVersion || profile.Currency != cfg.ProductAgent.Currency ||
			(!profile.OfficialMiniTextShape() && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.ProductAgent.Tokens) ||
			profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 || profile.MaximumOutputBytes > 16<<10 {
			return errors.New("AI Workbench store route policy invalid")
		}
		if _, err := profile.CostFor(profile.MaximumPromptTokens, profile.MaximumCompletionTokens); err != nil {
			return errors.New("AI Workbench store route price invalid")
		}
	}
	for org, policy := range w.ChatImageTextPolicies {
		profile := policy.ShapeProfile()
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchChatImages) ||
			profile.PromptVersion != aicapability.ChatImagePromptVersion || profile.OutputSchemaVersion != aicapability.ChatImageAnswerVersion ||
			profile.Currency != cfg.ProductAgent.Currency || profile.MaximumCompletionTokens > 4096 || profile.MaximumOutputBytes > 16<<10 {
			return errors.New("Chat image policy invalid")
		}
		bound := false
		for _, binding := range cfg.ModelRoutePricing.Bindings {
			if binding.Scope.OrganizationID == org && binding.Scope.Capability == string(aicapability.OperationAIWorkbenchChatImages) &&
				binding.Text != nil && binding.ReferenceVersion != "" && binding.ConnectionID != "" && binding.PriceID != "" && binding.MaximumMicropoints > 0 {
				bound = true
				break
			}
		}
		if !bound {
			return errors.New("Chat images require their current priced model binding")
		}
	}
	for org, policy := range w.ChatIntentTextPolicies {
		profile := policy.ShapeProfile()
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchChatIntent) || profile.PromptVersion != einorouter.ChatPromptVersion || profile.OutputSchemaVersion != einorouter.ChatSchemaVersion || profile.Currency != cfg.ProductAgent.Currency || (!profile.WorkbenchSkillEstimateShape() && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.ProductAgent.Tokens) || profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 || profile.MaximumOutputBytes > 16<<10 {
			return errors.New("Chat intent policy invalid")
		}
		bound := false
		for _, binding := range cfg.ModelRoutePricing.Bindings {
			if binding.Scope.OrganizationID == org && binding.Scope.Capability == string(aicapability.OperationAIWorkbenchChatIntent) && binding.Text != nil && binding.ReferenceVersion != "" && binding.ConnectionID != "" && binding.PriceID != "" {
				bound = true
				break
			}
		}
		if !bound {
			return errors.New("Chat intent requires its current priced model binding")
		}
	}
	for org, policy := range w.ProjectPlanTextPolicies {
		profile := policy.ShapeProfile()
		estimated := slices.Contains(w.EstimatedProjectPlanOrganizations, org)
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchProjectPlan) ||
			profile.PromptVersion != pc.PlanPromptVersion || profile.OutputSchemaVersion != pc.PlanSchemaVersion ||
			profile.Currency != cfg.ProductAgent.Currency ||
			!estimated && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.ProductAgent.Tokens ||
			profile.MaximumCompletionTokens > 4096 || profile.MaximumOutputBytes > pc.PlanMaxBytes || profile.DeadlineBound > 90*time.Second {
			return errors.New("Chat project planning policy invalid")
		}
		bound := false
		for _, binding := range cfg.ModelRoutePricing.Bindings {
			if binding.Scope.OrganizationID == org && binding.Scope.Capability == string(aicapability.OperationAIWorkbenchProjectPlan) &&
				binding.Text != nil && binding.ReferenceVersion != "" && binding.ConnectionID != "" && binding.PriceID != "" &&
				(!estimated || binding.MaximumMicropoints > 0) {
				bound = true
				break
			}
		}
		if !bound && (estimated || !slices.Contains(w.OptionalProjectPlanOrganizations, org)) {
			return errors.New("Chat project planning requires its current priced model binding")
		}
	}
	for org, policy := range w.SkillAuthoringTextPolicies {
		profile := policy.ShapeProfile()
		versionOne := profile.PromptVersion == "ai-workbench-skill-authoring-v1" && profile.OutputSchemaVersion == "personal-title-skill-draft-v1"
		versionTwo := profile.PromptVersion == "ai-workbench-skill-authoring-v2" && profile.OutputSchemaVersion == "personal-title-skill-draft-v2"
		if !allowed[org] || !governed.ValidRouteShape(profile, aicapability.OperationAIWorkbenchSkillAuthoring) ||
			(!versionOne && !versionTwo) || profile.Currency != cfg.ProductAgent.Currency ||
			(!profile.OfficialMiniTextShape() && !profile.WorkbenchSkillEstimateShape() && profile.MaximumPromptTokens+profile.MaximumCompletionTokens > cfg.ProductAgent.Tokens) ||
			profile.MaximumCompletionTokens > 4096 || profile.MaximumInputBytes > 128<<10 || profile.MaximumOutputBytes > 16<<10 {
			return errors.New("Chat skill authoring policy invalid")
		}
		hasBinding := false
		for _, binding := range cfg.ModelRoutePricing.Bindings {
			if binding.Scope.OrganizationID == org && binding.Scope.Capability == string(aicapability.OperationAIWorkbenchSkillAuthoring) &&
				binding.Text != nil && binding.ReferenceVersion != "" && binding.ConnectionID != "" && binding.PriceID != "" {
				hasBinding = true
				break
			}
		}
		if !hasBinding {
			return errors.New("Chat skill authoring requires its current priced model binding")
		}
	}
	return nil
}

// The native reader is admitted to exactly this consumer, never an old Agent
// or a general-purpose Chat model. This predicate is safe before the private
// model-owner bundle is loaded; regular validation checks all bounded pools.
func (c *Config) nativeDynamicCommerceGoalShape() bool {
	if c == nil || !c.NativeModelOwnerCredentials || c.AIWorkbench == nil || c.ProductAgent == nil || c.ModelRoutePricing == nil || c.ChannelCredentials == nil ||
		c.CommercialOwnerDatabase == nil || c.ProjectCenter == nil || c.MarketResearch == nil || !c.ProductCollections {
		return false
	}
	w, p, m := c.AIWorkbench, c.ProductAgent, c.ModelRoutePricing
	return w.Enabled && w.ConversationOnly && w.DynamicCommerceGoal && !w.ContentTasks && w.CommerceDecision == nil &&
		!w.ShopTitleReceipts && w.OwnProductAnalysis == nil && !w.OwnProductIntakeEnabled && !w.ChatTurnsEnabled &&
		w.ChatImageStorage == nil && !w.PublicWebSearch && w.Schedules == nil && w.StoreRouteChoice == nil &&
		w.PlainReplyOrganizationID == "" && !w.RegisteredPlainChatEnabled && !w.AllowManualChatCompletions &&
		w.CompatibleModelDirectory == nil && len(w.RegisteredOfficialResponsesModels)+len(w.PlanningTextPolicies)+len(w.StoreRouteTextPolicies)+
		len(w.ChatIntentTextPolicies)+len(w.SkillAuthoringTextPolicies)+len(w.ProjectPlanTextPolicies)+len(w.ChatImageTextPolicies)+
		len(w.OptionalProjectPlanOrganizations)+len(w.EstimatedProjectPlanOrganizations) == 0 &&
		!p.Enabled && !p.hasPolicies() && !p.ContentOnly && !p.ContentTitleOnly && !p.ContentConfigurationOnly && !p.ContentImageConfigurationOnly &&
		!p.OwnedTitleOptimization && !p.OwnedResearchSelection && p.Database.User == "product_agent_runtime" &&
		w.Database.User == "ai_workbench_runtime" && sameDatabaseTarget(w.Database, p.Database) &&
		(c.ImageAgent == nil || !c.ImageAgent.Generation.Enabled) && !c.webSearchEnabled() &&
		m.OwnedCommerceActionTests && m.TextTests == nil && m.FixedMiniPurposes == nil && !c.hasFixedMini() && m.OpenAIPlatformTextProbe == nil &&
		len(m.Bindings)+len(m.CommerceDecisionEvidence) == 0
}

// retainedFullCommerceGoalShape adds exactly the selected Commerce purpose to
// the existing single-organization full content/image runtime. It does not
// admit a native credential bundle, alternate owner, or second agent.
func (c *Config) retainedFullCommerceGoalShape() bool {
	if c == nil || c.NativeModelOwnerCredentials || c.AIWorkbench == nil || c.ProductAgent == nil || c.ModelRoutePricing == nil || c.ChannelCredentials == nil ||
		c.CommercialOwnerDatabase == nil || c.ProjectCenter == nil || c.MarketResearch == nil || !c.ProductCollections {
		return false
	}
	w, p, m := c.AIWorkbench, c.ProductAgent, c.ModelRoutePricing
	return w.DynamicCommerceGoal && w.Enabled && !w.ConversationOnly && w.ContentTasks && w.CommerceDecision == nil &&
		p.Enabled && p.ContentOnly && p.ContentImageConfigurationOnly && !p.ContentTitleOnly && !p.ContentConfigurationOnly &&
		len(w.AllowedOrganizationIDs) == 1 && slices.Equal(w.AllowedOrganizationIDs, p.AllowedOrganizationIDs) &&
		p.Database.User == "product_agent_runtime" && w.Database.User == "ai_workbench_runtime" &&
		sameDatabaseTarget(w.Database, p.Database) && m.OwnedCommerceActionTests
}

type AIWorkbenchSchedulesConfig struct {
	StoreDailyReports bool   `json:"storeDailyReports,omitempty"`
	TemporalAddress   string `json:"temporalAddress"`
	TemporalNamespace string `json:"temporalNamespace"`
}

func (w *AIWorkbenchConfig) validateIntentOnlyChoice(cfg *Config) error {
	runDB := cfg.ProductAgent.Database
	if w.StoreRouteChoice.SystemOne == nil || cfg.CommercialOwnerDatabase == nil || cfg.ModelRoutePricing.PlatformMaintainerOrganization == "" ||
		w.Database.validate("aiWorkbench.database") != nil || w.Database.User != "ai_workbench_runtime" ||
		runDB.User != "product_agent_runtime" || !sameDatabaseTarget(w.Database, runDB) ||
		w.Database.MaxConnections > 8 || len(w.AllowedOrganizationIDs) == 0 || len(w.AllowedOrganizationIDs) > 64 ||
		w.ChatTurnsEnabled || w.ContentTasks || w.PublicWebSearch || w.ChatImageStorage != nil || w.Schedules != nil ||
		len(w.PlanningTextPolicies)+len(w.StoreRouteTextPolicies)+len(w.ChatIntentTextPolicies)+len(w.SkillAuthoringTextPolicies)+
			len(w.ProjectPlanTextPolicies)+len(w.ChatImageTextPolicies) != 0 {
		return errors.New("AI Workbench Choice intent requires scoped model and storage owners without other model routes")
	}
	for i, org := range w.AllowedOrganizationIDs {
		if !agent.ValidID(org) || slices.Contains(w.AllowedOrganizationIDs[:i], org) {
			return errors.New("AI Workbench Choice intent organization scope is invalid")
		}
	}
	return nil
}

func (w *AIWorkbenchConfig) validateSchedules(cfg *Config) error {
	if w == nil || w.Schedules == nil {
		return nil
	}
	content := cfg != nil && w.ContentTasks && !w.ConversationOnly && cfg.ProductAgent != nil && cfg.ProductAgent.Enabled
	report := cfg != nil && w.Schedules.StoreDailyReports && cfg.StoreCenter != nil && cfg.StoreCenter.Enabled && cfg.StoreCenter.OperationsCockpit && cfg.ReportCenter != nil
	storageOnly := cfg != nil && w.ConversationOnly && !w.ContentTasks
	if !w.Enabled || (!content && !report && !storageOnly) || cfg == nil || cfg.Identity.TenantDirectoryToken == "" || w.Schedules.StoreDailyReports && !report {
		return errors.New("scheduled Workbench requires an admitted execution or storage consumer and exact service IAM")
	}
	host, port, err := net.SplitHostPort(w.Schedules.TemporalAddress)
	value, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || value < 1 || value > 65535 || !boundedValue(w.Schedules.TemporalNamespace, 128) {
		return errors.New("scheduled Workbench requires explicit bounded loopback Temporal")
	}
	return nil
}
