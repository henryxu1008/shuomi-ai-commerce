package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	texteino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

const contentEvidenceLimitText = "这件商品的规格资料超出本次卖点生成可处理的范围。请改选资料较少的商品后再试。"
const contentProjectionLimitText = "这件商品的资料太多，暂时无法读取来生成卖点。请改选资料较少的商品后再试。"
const contentQuoteLimitText = "按现有设置，这次卖点生成超出单次预算。请改选资料较少的商品后再试。"

func scopedWorkbenchContentProfile(profile aicapability.ModelProfile, projectStep bool, work aiworkbench.WorkScope, sellingPrompt string) aicapability.ModelProfile {
	selected := work.TaskSelection
	if !projectStep || selected == nil || selected.Subject.Kind != contentagent.OwnProductContext ||
		!selected.Parameters.SellingPointsOnly() || work.TemplateID != "" || work.KnowledgeBaseID != "" {
		return agentconfig.ScopedContentProfile(profile)
	}
	if aicapability.IsBailianNonThinkingSellingPointsPolicy(agentconfig.BailianProjectSellingPointsPolicyForPrompt(sellingPrompt)) {
		if work.TextSkill != nil || len(work.ChatImages) != 0 || work.ShortDescriptionPilot {
			return agentconfig.ScopedContentProfile(profile)
		}
		if selected.Parameters.TargetLanguage != "en-US" {
			if aicapability.BailianShortSellingPointsCount(agentconfig.BailianProjectSellingPointsPolicyForPrompt(sellingPrompt)) != 0 {
				return agentconfig.ScopedContentProfile(profile)
			}
			sellingPrompt = agentconfig.BailianProjectSellingPointsPromptVersion
		}
	}
	return agentconfig.ScopedContentProfileForPrompt(profile, sellingPrompt)
}

func (a *productAgentApplication) workbenchCanonicalText(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding) (json.RawMessage, error) {
	inspection, err := a.workbenchCanonicalInspection(ctx, identity, binding)
	if err != nil {
		return nil, err
	}
	return contentagent.CanonicalTextFromInspection(inspection)
}

func (a *productAgentApplication) workbenchCanonicalInspection(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding) (json.RawMessage, error) {
	fresh, err := a.freshIdentity(ctx)
	if err != nil || fresh.TenantID != identity.OrganizationID || fresh.UserID != identity.ActorID || fresh.EffectiveMemberID != identity.MemberID {
		return nil, review.ErrForbidden
	}
	source, err := a.ownSource(ctx, fresh, binding.ContextID, &ownSourceSelection{binding.CatalogVersion, binding.PublicationID})
	if err != nil {
		return nil, err
	}
	if source.Binding != binding {
		return nil, aiworkbench.ErrProposalStale
	}
	return canonicalinspect.Project(source.Effective)
}

func (a *productAgentApplication) checkSharedSellingPointSource(ctx context.Context, identity authidentity.AuthenticatedIdentity, binding agent.Binding, profile aicapability.ModelProfile, estimate bool) error {
	evidence, err := a.workbenchCanonicalText(ctx, agent.ExecutionIdentity{
		OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
	}, binding)
	if err != nil {
		return err
	}
	source, err := contentagent.SingleCanonicalSellingPointSource(evidence, binding)
	if err != nil || source == "" {
		return agent.ErrUnavailable
	}
	return texteino.CheckProjectSellingPointsEvidenceLimit(profile, evidence, estimate)
}

func (a *productAgentApplication) quoteWorkbenchSellingPoints(ctx context.Context, identity authidentity.AuthenticatedIdentity, binding agent.Binding, profile aicapability.ModelProfile, limits agent.Limits, selection reviewproposal.ContentSelection, goal string, workContext any, capacity aicapability.TextCapacityEvidence) (json.RawMessage, error) {
	actor := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	evidence, err := a.workbenchCanonicalText(ctx, actor, binding)
	if err != nil {
		return nil, err
	}
	budget, err := a.previewDynamicContentBudget(ctx, actor, capacity, limits, selection)
	if err != nil {
		return nil, err
	}
	if err := texteino.CheckProjectSellingPointsQuote(actor, binding, profile, limits, selection, goal, workContext, evidence, budget); err != nil {
		return nil, err
	}
	return evidence, nil
}

func (a *productAgentApplication) checkWorkbenchDescriptionPoints(ctx context.Context, identity agent.ExecutionIdentity, binding agent.Binding, input agent.ModelInput) error {
	evidence, err := a.workbenchCanonicalText(ctx, identity, binding)
	if err != nil {
		return err
	}
	required, err := a.model.QuoteInitialDescriptionPoints(ctx, input, evidence)
	if err != nil {
		return err
	}
	err = a.checkAgentModelPoints(ctx, identity, required, orgresource.ErrInsufficientBalance)
	if errors.Is(err, orgresource.ErrInsufficientBalance) || errors.Is(err, orgresource.ErrMemberLimitExceeded) || errors.Is(err, orgresource.ErrMemberLimitUnavailable) {
		return &aiworkbench.ContentPointsInsufficientError{RequiredMicropoints: required}
	}
	return err
}

func contentPreflightClarification(err error) string {
	const planningUsage = "卖点生成尚未开始，本次规划的用量可在「用量明细」查看。"
	switch {
	case errors.Is(err, knowledge.ErrContextTooLarge):
		return "所选知识库的资料超出可处理的范围，尚未开始生成商品内容。请移除或更换知识库后重新提交需求。本次规划的用量可在「用量明细」查看。"
	case errors.Is(err, canonicalinspect.ErrProjectionTooLarge):
		return contentProjectionLimitText + planningUsage
	case errors.Is(err, agent.ErrContentInputLimit):
		return contentEvidenceLimitText + planningUsage
	case errors.Is(err, agent.ErrContentQuoteLimit):
		return contentQuoteLimitText + planningUsage
	case errors.Is(err, aicapability.ErrTextBudgetInsufficient):
		return "本次规划已使用部分额度，剩余预算不足以生成所选内容。可缩小这次的处理范围后重新发起。"
	default:
		return "当前商品或配置已变化，请刷新选择后重新提交。"
	}
}
