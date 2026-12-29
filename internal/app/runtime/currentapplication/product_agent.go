package currentapplication

import (
	"errors"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	qualification "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillsandbox"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
)

// ProductAgentConfig is an explicit local trial option. Credential values stay
// in the existing Organization AI credential owner, never in this option.
type ProductAgentConfig struct {
	// Only the scoped deployment grant can set this. The manifest's
	// content-only profile retains all its other restrictions.
	ProductVisionOrganization  string                                        `json:"-"`
	BailianAcquisitionTitle    *qualification.BailianAcquisitionTitleBinding `json:"bailianAcquisitionTitle,omitempty"`
	ConfirmedSellingPointScope *contentagent.ConfirmedSellingPointScope      `json:"confirmedSellingPointScope,omitempty"`

	ImagePlanningTrial            *imageagent.ProductImageTrialScope `json:"imagePlanningTrial,omitempty"`
	ImagePlanningTrialPolicy      *governed.RoutePolicy              `json:"imagePlanningTrialPolicy,omitempty"`
	ScriptSandbox                 *skillsandbox.Config               `json:"scriptSandbox,omitempty"`
	ScriptTrialIdentity           *agent.ExecutionIdentity           `json:"scriptTrialIdentity,omitempty"`
	Enabled                       bool                               `json:"enabled"`
	OwnedTitleOptimization        bool                               `json:"ownedTitleOptimization,omitempty"`
	OwnedResearchSelection        bool                               `json:"ownedResearchSelection,omitempty"`
	ContentImageConfigurationOnly bool                               `json:"contentImageConfigurationOnly,omitempty"`
	ContentConfigurationOnly      bool                               `json:"contentConfigurationOnly,omitempty"`
	ContentOnly                   bool                               `json:"contentOnly,omitempty"`
	ContentTitleOnly              bool                               `json:"contentTitleOnly,omitempty"`
	Database                      DatabaseConfig                     `json:"database"`
	ReviewDatabase                DatabaseConfig                     `json:"reviewDatabase"`
	AssetDatabase                 DatabaseConfig                     `json:"assetDatabase"`
	AllowedOrganizationIDs        []string                           `json:"allowedOrganizationIds"`
	TextPolicies                  map[string]governed.RoutePolicy    `json:"textPolicies"`
	ContentTextPolicies           map[string]governed.RoutePolicy    `json:"contentTextPolicies,omitempty"`
	MaterialsTextPolicies         map[string]governed.RoutePolicy    `json:"materialsTextPolicies,omitempty"`
	DiagnosisTextPolicies         map[string]governed.RoutePolicy    `json:"diagnosisTextPolicies,omitempty"`
	ResearchTextPolicies          map[string]governed.RoutePolicy    `json:"researchTextPolicies,omitempty"`
	SelectionTextPolicies         map[string]governed.RoutePolicy    `json:"selectionTextPolicies,omitempty"`
	ImagePlanningPolicies         map[string]governed.RoutePolicy    `json:"imagePlanningPolicies,omitempty"`
	ImageAnalysisPolicies         map[string]governed.RoutePolicy    `json:"imageAnalysisPolicies,omitempty"`
	OwnIntakePolicies             map[string]governed.RoutePolicy    `json:"ownIntakePolicies,omitempty"`
	Currency                      string                             `json:"currency"`
	Steps                         int                                `json:"steps"`
	ModelCalls                    int                                `json:"modelCalls"`
	Tokens                        int64                              `json:"tokens"`
	CostMicros                    int64                              `json:"costMicros"`
	RuntimeSeconds                int                                `json:"runtimeSeconds"`
}

func (p *ProductAgentConfig) Limits() agent.Limits {
	return agent.Limits{Steps: p.Steps, ModelCalls: p.ModelCalls, Tokens: p.Tokens, CostMicros: p.CostMicros, Currency: p.Currency, Runtime: time.Duration(p.RuntimeSeconds) * time.Second}
}

func (p *ProductAgentConfig) validate(cfg *Config) error {
	if title := p.BailianAcquisitionTitle; title != nil && (!title.Valid() || !p.Enabled || p.ContentTitleOnly ||
		cfg.AIWorkbench == nil || !cfg.AIWorkbench.Enabled || !cfg.AIWorkbench.ContentTasks || cfg.AIWorkbench.ConversationOnly ||
		!slices.Contains(p.AllowedOrganizationIDs, title.OrganizationID) || !slices.Contains(cfg.AIWorkbench.AllowedOrganizationIDs, title.OrganizationID)) {
		return errors.New("invalid ordinary Chat acquisition title binding")
	}
	if scope := p.ConfirmedSellingPointScope; scope != nil && (!p.Enabled || p.ContentTitleOnly || !scope.Valid() ||
		!slices.Contains(p.AllowedOrganizationIDs, scope.Identity.OrganizationID) || cfg.AIWorkbench == nil ||
		!cfg.AIWorkbench.Enabled || !cfg.AIWorkbench.ContentTasks || cfg.AIWorkbench.ConversationOnly ||
		!slices.Contains(cfg.AIWorkbench.AllowedOrganizationIDs, scope.Identity.OrganizationID)) {
		return errors.New("invalid Workbench confirmed selling point scope")
	}
	if p.ImagePlanningTrial != nil || p.ImagePlanningTrialPolicy != nil {
		if !p.Enabled || p.ImagePlanningTrial == nil || p.ImagePlanningTrialPolicy == nil ||
			!p.ImagePlanningTrial.Valid() || !p.ImagePlanningTrialPolicy.ShapeProfile().ProductImageTrialProfile() {
			return errors.New("invalid product image trial configuration")
		}
	}
	if p.OwnedResearchSelection && (!cfg.ProductCollections || cfg.MarketResearch == nil || cfg.ModelRoutePricing == nil || cfg.ModelRoutePricing.Writer == nil || !cfg.channelManagementEnabled()) {
		return errors.New("invalid owned research and selection configuration")
	}
	if p.OwnedTitleOptimization && (!p.Enabled || !p.ContentOnly || !p.ContentImageConfigurationOnly ||
		cfg.TitlePilot != nil || cfg.SupplyChain == nil || cfg.ShopifyPreviewOnly() || cfg.ControlledLocalDraft != nil ||
		cfg.PrivateDraftTrial != nil || cfg.LocalTrial != nil || cfg.ModelRoutePricing == nil || cfg.ModelRoutePricing.Writer == nil) {
		return errors.New("title optimization requires the shared formal product, asset and managed route owners")
	}
	if p.ContentConfigurationOnly || p.ContentImageConfigurationOnly {
		chat := cfg.AIWorkbench
		if !p.Enabled || !p.ContentOnly || chat == nil || !chat.Enabled || chat.ConversationOnly || !chat.ContentTasks ||
			!agentconfig.SharedContentScope(p.AllowedOrganizationIDs, chat.AllowedOrganizationIDs, p.ContentTextPolicies, chat.PlanningTextPolicies) ||
			p.ContentConfigurationOnly && (cfg.ImageAgent != nil || p.ContentImageConfigurationOnly) || cfg.AgentCustomizationDatabase != nil {
			return errors.New("content configuration scope requires matching admitted organizations without additional consumers")
		}
		if p.ContentImageConfigurationOnly {
			i := cfg.ImageAgent
			if i == nil || i.WorkerConfigFile == "" || len(i.AllowedOrganizationIDs) != 1 || !slices.Contains(p.AllowedOrganizationIDs, i.AllowedOrganizationIDs[0]) ||
				cfg.AccountAuditUsage == nil || cfg.SupplyChain == nil || i.AssetDatabase != cfg.SupplyChain.AssetDatabase || !sameDatabaseTarget(i.Database, i.AssetDatabase) ||
				i.DeliveryStorage != nil || i.DeliveryTaskStartEnabled || i.DeliveryBatchEnabled || p.ImagePlanningTrial != nil || len(p.ImageAnalysisPolicies) > 0 {
				return errors.New("content and image configuration requires one shared manual image consumer with its current audit reader")
			}
		}
	}
	if !p.Enabled {
		if e := p.Database.validate("productAgent.database"); e != nil {
			return e
		}
		if p.hasPolicies() {
			return p.validatePolicyMetadata()
		}
		return nil
	}
	if cfg.ProductAcquisitionDatabase == nil || cfg.CommercialOwnerDatabase == nil {
		return errors.New("product agent requires acquisition and current commercial owner")
	}
	if p.ContentOnly && p.ContentTitleOnly {
		return errors.New("contentOnly and contentTitleOnly are mutually exclusive")
	}
	databases := map[string]DatabaseConfig{"database": p.Database, "reviewDatabase": p.ReviewDatabase}
	if p.ContentOnly || p.ContentTitleOnly {
		if p.Database.User != "product_agent_runtime" || p.ReviewDatabase.User != "product_review_runtime" {
			return errors.New("content-title-only requires the prepared Run and Review runtime identities")
		}
		if p.AssetDatabase != (DatabaseConfig{}) || len(p.ContentTextPolicies) == 0 || !p.OwnedTitleOptimization && len(p.TextPolicies) != 0 ||
			len(p.MaterialsTextPolicies) != 0 || !p.OwnedResearchSelection && (len(p.ResearchTextPolicies) != 0 || len(p.SelectionTextPolicies) != 0) || len(p.DiagnosisTextPolicies) != 0 || len(p.ImageAnalysisPolicies) != 0 || len(p.ImagePlanningPolicies) != 0 || len(p.OwnIntakePolicies) != 0 ||
			p.ContentTitleOnly && cfg.AIWorkbench != nil && (len(cfg.AIWorkbench.PlanningTextPolicies) != 0 || cfg.AIWorkbench.Enabled && !cfg.AIWorkbench.ConversationOnly) {
			return errors.New("content-title-only requires only content policies and no Asset or Chat execution")
		}
	} else {
		databases["assetDatabase"] = p.AssetDatabase
	}
	for name, db := range databases {
		if err := db.validate("productAgent." + name); err != nil {
			return err
		}
		if db.MaxConnections > 8 {
			return errors.New("product agent pools must use at most 8 connections")
		}
	}
	product := cfg.ProductAcquisitionDatabase
	if p.ReviewDatabase.Host != product.Host || p.ReviewDatabase.Port != product.Port || p.ReviewDatabase.Database != product.Database {
		return errors.New("product agent review must use the current Product database")
	}
	if (p.ContentTitleOnly || p.ContentOnly) && sameDatabaseTarget(p.Database, p.ReviewDatabase) {
		return errors.New("content-title-only requires separate Run and Product/Review databases")
	}
	return p.validatePolicyMetadata()
}

func (p *ProductAgentConfig) hasPolicies() bool {
	return len(p.TextPolicies)+len(p.ContentTextPolicies)+len(p.MaterialsTextPolicies)+len(p.ResearchTextPolicies)+len(p.SelectionTextPolicies)+len(p.DiagnosisTextPolicies)+len(p.ImageAnalysisPolicies)+len(p.ImagePlanningPolicies)+len(p.OwnIntakePolicies) > 0
}

// Configuration metadata remains bounded even when no executor is assembled.
func (p *ProductAgentConfig) validatePolicyMetadata() error {
	if p.ScriptSandbox != nil {
		if err := p.ScriptSandbox.Validate(); err != nil {
			return err
		}
		if len(p.ContentTextPolicies) == 0 {
			return errors.New("script sandbox requires content consumer")
		}
	}
	if identity := p.ScriptTrialIdentity; identity != nil {
		if p.ScriptSandbox == nil {
			return errors.New("script trial identity requires the script sandbox")
		}
		if !identity.Valid() {
			return errors.New("script sandbox requires an exact trial identity")
		}
		if _, configured := p.ContentTextPolicies[identity.OrganizationID]; !configured {
			return errors.New("script trial organization requires a content policy")
		}
	}
	if p.OwnedResearchSelection && (!p.ContentOnly || !p.ContentImageConfigurationOnly || !governed.OwnedDecisionTemplates(p.AllowedOrganizationIDs, p.ResearchTextPolicies, p.SelectionTextPolicies, p.Tokens)) {
		return errors.New("invalid owned research and selection configuration")
	}
	if p.ContentOnly && p.ContentTitleOnly {
		return errors.New("contentOnly and contentTitleOnly are mutually exclusive")
	}
	if (p.ContentOnly || p.ContentTitleOnly) && (len(p.ContentTextPolicies) == 0 || !p.OwnedTitleOptimization && len(p.TextPolicies) != 0 || len(p.MaterialsTextPolicies)+len(p.DiagnosisTextPolicies)+len(p.ImageAnalysisPolicies)+len(p.ImagePlanningPolicies)+len(p.OwnIntakePolicies) != 0 || !p.OwnedResearchSelection && len(p.ResearchTextPolicies)+len(p.SelectionTextPolicies) != 0) {
		return errors.New("content-only metadata requires only content policies")
	}
	if !p.Limits().Valid() || p.RuntimeSeconds > 120 || p.RuntimeSeconds < 1 || p.Steps > 16 || p.ModelCalls > 8 {
		return errors.New("product agent limits or title policy invalid")
	}
	if len(p.AllowedOrganizationIDs) == 0 || len(p.AllowedOrganizationIDs) > 64 {
		return errors.New("product agent organization allowlist required")
	}
	seen := agentconfig.OrganizationSet(p.AllowedOrganizationIDs)
	if seen == nil {
		return errors.New("product agent organization allowlist invalid")
	}
	if len(p.TextPolicies)+len(p.ContentTextPolicies)+len(p.MaterialsTextPolicies)+len(p.ResearchTextPolicies)+len(p.SelectionTextPolicies)+len(p.DiagnosisTextPolicies)+len(p.ImageAnalysisPolicies)+len(p.ImagePlanningPolicies)+len(p.OwnIntakePolicies) == 0 || len(p.TextPolicies) > len(seen) {
		return errors.New("product agent text policies invalid")
	}
	for organizationID, policy := range p.TextPolicies {
		profile := policy.ShapeProfile()
		costMicros, err := profile.MaximumCost()
		if p.OwnedTitleOptimization && (profile.BillingMode == aicapability.ModelUsageOnly || profile.AdapterPolicyVersion == governed.TitlePilotOpenAIAdapterPolicy) || !seen[organizationID] || profile.PromptVersion != "product-title-agent-v1" || profile.OutputSchemaVersion != "product-title-action-v1" ||
			profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationProductAgentDecision) || err != nil ||
			profile.MaximumPromptTokens+profile.MaximumCompletionTokens > p.Tokens || costMicros > p.CostMicros {
			return errors.New("product agent organization text policy invalid")
		}
	}
	if len(p.ContentTextPolicies) > len(seen) {
		return errors.New("content policy outside current organization admission")
	}
	for organizationID, policy := range p.ContentTextPolicies {
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[organizationID] || profile.PromptVersion != agentconfig.ContentPromptVersion || profile.OutputSchemaVersion != agentconfig.ContentActionVersion || profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationProductContentDecision) || err != nil || profile.MaximumPromptTokens+profile.MaximumCompletionTokens > p.Tokens || cost > p.CostMicros {
			return errors.New("product content policy invalid")
		}
	}
	if len(p.MaterialsTextPolicies) > len(seen) {
		return errors.New("platform material policy outside current organization admission")
	}
	for org, policy := range p.MaterialsTextPolicies {
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[org] || profile.PromptVersion != agentconfig.MaterialsPromptVersion || profile.OutputSchemaVersion != agentconfig.MaterialsActionVersion || profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationListingMaterialsDecision) || err != nil || profile.MaximumPromptTokens+profile.MaximumCompletionTokens > p.Tokens || cost > p.CostMicros {
			return errors.New("platform materials text policy invalid")
		}
	}
	if len(p.ResearchTextPolicies) > len(seen) {
		return errors.New("research policy outside current organization admission")
	}
	for org, policy := range p.ResearchTextPolicies {
		if p.Steps < 4 || p.ModelCalls < 2 {
			return errors.New("product research requires at least four steps and two model calls")
		}
		if p.OwnedResearchSelection {
			continue
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[org] || profile.PromptVersion != agentconfig.ResearchPromptVersion || profile.OutputSchemaVersion != agentconfig.ResearchActionVersion || profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationProductResearchDecision) || err != nil || profile.MaximumCompletionTokens > p.Tokens/2 || profile.MaximumPromptTokens > p.Tokens/2-profile.MaximumCompletionTokens || cost > p.CostMicros/2 {
			return errors.New("product research text policy invalid")
		}
	}
	if len(p.SelectionTextPolicies) > len(seen) {
		return errors.New("selection policy outside current organization admission")
	}
	for org, policy := range p.SelectionTextPolicies {
		if p.Steps < 4 || p.ModelCalls < 2 {
			return errors.New("product selection requires at least four steps and two model calls")
		}
		if p.OwnedResearchSelection {
			continue
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[org] || profile.PromptVersion != agentconfig.SelectionPromptVersion || profile.OutputSchemaVersion != agentconfig.SelectionActionVersion || profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationProductSelectionDecision) || err != nil || profile.MaximumCompletionTokens > p.Tokens/2 || profile.MaximumPromptTokens > p.Tokens/2-profile.MaximumCompletionTokens || cost > p.CostMicros/2 {
			return errors.New("product selection text policy invalid")
		}
	}
	if len(p.DiagnosisTextPolicies) > len(seen) {
		return errors.New("diagnosis policy outside current organization admission")
	}
	for org, policy := range p.DiagnosisTextPolicies {
		if p.Steps < 4 || p.ModelCalls < 2 {
			return errors.New("shop diagnosis requires at least four steps and two model calls")
		}
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[org] || profile.PromptVersion != agentconfig.DiagnosisPromptVersion || profile.OutputSchemaVersion != agentconfig.DiagnosisActionVersion || profile.Currency != p.Currency || !governed.ValidRouteShape(profile, aicapability.OperationShopDiagnosisDecision) || err != nil || profile.MaximumCompletionTokens > p.Tokens/2 || profile.MaximumPromptTokens > p.Tokens/2-profile.MaximumCompletionTokens || cost > p.CostMicros/2 {
			return errors.New("product diagnosis text policy invalid")
		}
	}
	for org, policy := range p.ImagePlanningPolicies {
		profile := policy.ShapeProfile()
		if !seen[org] || !profile.ProductImagePlanningProfileShape() || profile.Currency != p.Currency ||
			profile.MaximumPromptTokens > p.Tokens-profile.MaximumCompletionTokens {
			return errors.New("product image planning policy outside current consumer admission")
		}
	}
	if len(p.ImageAnalysisPolicies) > len(seen) {
		return errors.New("image analysis policy outside current organization admission")
	}
	for org, policy := range p.OwnIntakePolicies {
		profile := policy.ShapeProfile()
		cost, err := profile.MaximumCost()
		if !seen[org] || !agentconfig.OwnIntakeProfileShape(profile) || !governed.ValidRouteShape(profile, aicapability.OperationOwnProductIntake) || profile.Currency != p.Currency || err != nil || cost > p.CostMicros || profile.MaximumPromptTokens > p.Tokens-profile.MaximumCompletionTokens {
			return errors.New("own product intake policy exceeds original consumer admission")
		}
	}
	for org, policy := range p.ImageAnalysisPolicies {
		if !seen[org] || !agentconfig.ImageAnalysisProfileAdmissible(policy.ShapeProfile(), p.Limits()) {
			return errors.New("image analysis policy exceeds original consumer admission")
		}
	}
	return nil
}
