package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"math"
	"strconv"
)

func (s *listingProductAgent) titleSelection(ctx context.Context, scope agent.Scope, selected agentconfig.TemplateRef) (aicapability.ModelProfile, agentconfig.OrganizationAgent, agentconfig.Template, error) {
	var profile aicapability.ModelProfile
	var config agentconfig.OrganizationAgent
	var template agentconfig.Template
	if s == nil || s.agent == nil || s.agent.configuration == nil || s.agent.selectTitleProfile == nil {
		return profile, config, template, record.ErrNotReady
	}
	revision, err := strconv.ParseUint(selected.Revision, 10, 63)
	if !agentconfig.UUID(selected.TemplateID) || err != nil || revision == 0 || strconv.FormatUint(revision, 10) != selected.Revision {
		return profile, config, template, preparation.ErrInvalid
	}
	config, err = s.agent.configuration.ReadAgent(ctx, scope, s.agent.definition.ID)
	if err != nil || config.Activation != "ENABLED" {
		return profile, config, template, record.ErrNotReady
	}
	template, err = s.agent.configuration.ReadTemplate(ctx, scope, s.agent.definition.ID, selected.TemplateID, revision)
	if err != nil || template.Version != selected.Revision || template.Lifecycle != "ACTIVE" || template.TargetPlatform != "shein" || template.DefaultKnowledgeBaseID != "" {
		return profile, config, template, record.ErrNotReady
	}
	profile, err = s.agent.selectTitleProfile(ctx, scope.OrganizationID)
	if err != nil || profile.Validate() != nil || profile.Currency != s.agent.config.Limits.Currency {
		return profile, config, template, record.ErrNotReady
	}
	return profile, config, template, nil
}
func (s *listingProductAgent) titleQuote(scope agent.Scope, profile aicapability.ModelProfile, config agentconfig.OrganizationAgent, template agentconfig.Template) string {
	return collection.Digest(struct {
		Scope                                                                                      agent.Scope
		Profile                                                                                    aicapability.ModelProfile
		Limits                                                                                     agent.Limits
		AgentID, AgentVersion, Epoch, AgentRevision, TemplateID, TemplateVersion, TemplateRevision string
	}{scope, profile, s.agent.config.Limits, s.agent.definition.ID, s.agent.definition.Version, config.ActivationEpoch, config.Revision, template.TemplateID, template.Version, template.Revision})
}
func (s *listingProductAgent) validateTitleSelection(ctx context.Context, scope agent.Scope, selected agentconfig.TemplateRef, in preparation.OperationInput) (textExecutionApproval, error) {
	profile, config, template, err := s.titleSelection(ctx, scope, selected)
	if err != nil {
		return textExecutionApproval{}, err
	}
	if s.titleQuote(scope, profile, config, template) != in.TitleQuoteHash {
		return textExecutionApproval{}, record.ErrConflict
	}
	return textExecutionApproval{Profile: profile, ModeRevision: in.TitleModeRevision,
		Activation: &agentconfig.ActivationPrecondition{Epoch: config.ActivationEpoch, Revision: config.Revision}}, nil
}
func (s *listingProductAgent) options(ctx context.Context, q collection.Query) (listingapp.OptimizationOptions, error) {
	out := listingapp.OptimizationOptions{Titles: []listingapp.TitleOptimizationChoice{}, ImageReason: "当前图片智能体开放采集主图编辑，供应链图片模板尚未开放"}
	if s == nil || s.agent == nil {
		out.Reason = "商品标题智能体未配置"
		return out, nil
	}
	identity, err := s.agent.freshIdentity(ctx)
	if err != nil {
		out.Reason = "当前身份或企业未开放标题优化"
		return out, nil
	}
	scope := agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}
	mode, err := s.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}, s.agent.modeSubject())
	if err != nil {
		return out, err
	}
	config, err := s.agent.configuration.ReadAgent(ctx, scope, s.agent.definition.ID)
	if err != nil || config.Activation != "ENABLED" {
		out.Reason = "请先在我的智能体中启用商品标题智能体"
		return out, nil
	}
	templates, next, err := s.agent.configuration.Templates(ctx, scope, s.agent.definition.ID, q.After, "ACTIVE", q.Limit)
	if err != nil {
		return out, err
	}
	out.NextCursor = next
	for _, template := range templates {
		if template.TargetPlatform != "shein" || template.DefaultKnowledgeBaseID != "" {
			continue
		}
		selected := agentconfig.TemplateRef{TemplateID: template.TemplateID, Revision: template.Version}
		profile, config, current, err := s.titleSelection(ctx, scope, selected)
		if err != nil {
			continue
		}
		points, err := profile.OfficialTariff.ReserveTextMicropoints(profile.MaximumPromptTokens, profile.MaximumCompletionTokens)
		calls := int64(s.agent.config.Limits.ModelCalls)
		if err != nil || calls < 1 || points > math.MaxInt64/calls {
			continue
		}
		out.Titles = append(out.Titles, listingapp.TitleOptimizationChoice{
			ModelID: profile.ModelID, BillingMode: string(productModelBilling(profile)),
			UnitVersion: "ai-micropoint-v1", AgentID: s.agent.definition.ID, ModeRevision: mode.Revision, ExecutionMode: string(mode.Mode), TemplateID: current.TemplateID, Revision: current.Version, Name: current.Name, QuoteHash: s.titleQuote(scope, profile, config, current), MaximumCostMicros: s.agent.config.Limits.CostMicros, Currency: s.agent.config.Limits.Currency, MaximumPoints: points * calls, PriceVersion: profile.OfficialTariff.PriceVersion})
	}
	if len(out.Titles) == 0 {
		out.Reason = "没有可执行的 SHEIN 标题模板或模型报价；可直接补全并上传"
	}
	return out, nil
}
func (s *listingProductAgent) authorizeRequest(ctx context.Context, in preparation.OperationInput) error {
	if in.Validate() != nil {
		return preparation.ErrInvalid
	}
	if in.ImageTemplateID != "" || in.TitleTemplateID == "" {
		return record.ErrNotReady
	}
	identity, err := s.agent.freshIdentity(ctx)
	if err != nil {
		return preparation.ErrForbidden
	}
	if err := s.requireOptimizationStore(ctx, collection.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}, in.StoreID); err != nil {
		return err
	}
	mode, err := s.agent.configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}, s.agent.modeSubject())
	if err != nil || mode.Revision != in.TitleModeRevision {
		return agentconfig.ErrChanged
	}
	_, err = s.validateTitleSelection(ctx, agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, agentconfig.TemplateRef{TemplateID: in.TitleTemplateID, Revision: in.TitleTemplateRevision}, in)
	return err
}

func (s *listingProductAgent) requireOptimizationStore(ctx context.Context, scope collection.Scope, storeID string) error {
	if s == nil || s.app == nil || s.app.TargetMerchants == nil {
		return record.ErrNotReady
	}
	binding, err := s.app.TargetMerchants.ReadTargetMerchant(ctx, scope, storeID)
	if err != nil {
		return err
	}
	if binding.Platform != storecenter.PlatformShein || binding.OrganizationID != scope.OrganizationID || binding.StoreID != storeID {
		return record.ErrNotReady
	}
	return nil
}
