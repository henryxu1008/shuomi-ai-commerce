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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

const contentEvidenceLimitText = "这件商品的规格资料超出本次卖点生成可处理的范围。请改选资料较少的商品后再试。"
const contentProjectionLimitText = "这件商品的资料太多，暂时无法读取来生成卖点。请改选资料较少的商品后再试。"
const contentQuoteLimitText = "按现有设置，这次卖点生成超出单次预算。请改选资料较少的商品后再试。"

func scopedWorkbenchContentProfile(profile aicapability.ModelProfile, projectStep bool, work aiworkbench.WorkScope) aicapability.ModelProfile {
	prompt := ""
	if selected := work.TaskSelection; projectStep && selected != nil && selected.Subject.Kind == contentagent.OwnProductContext &&
		selected.Parameters.SellingPointsOnly() && work.TemplateID == "" && work.KnowledgeBaseID == "" {
		prompt = agentconfig.BailianProjectSellingPointsPromptVersion
	}
	return agentconfig.ScopedContentProfileForPrompt(profile, prompt)
}

func (a *productAgentApplication) workbenchSellingPointsEvidence(ctx context.Context, identity authidentity.AuthenticatedIdentity, binding agent.Binding) (json.RawMessage, error) {
	fresh, err := a.freshIdentity(ctx)
	if err != nil || fresh.TenantID != identity.TenantID || fresh.UserID != identity.UserID || fresh.EffectiveMemberID != identity.EffectiveMemberID {
		return nil, review.ErrForbidden
	}
	source, err := a.ownSource(ctx, fresh, binding.ContextID, &ownSourceSelection{binding.CatalogVersion, binding.PublicationID})
	if err != nil {
		return nil, err
	}
	if source.Binding != binding {
		return nil, aiworkbench.ErrProposalStale
	}
	inspection, err := canonicalinspect.Project(source.Effective)
	if err != nil {
		return nil, err
	}
	return contentagent.CanonicalTextFromInspection(inspection)
}

func (a *productAgentApplication) checkWorkbenchSellingPointsQuote(ctx context.Context, identity authidentity.AuthenticatedIdentity, binding agent.Binding, profile aicapability.ModelProfile, limits agent.Limits, selection reviewproposal.ContentSelection, goal string, workContext any) error {
	evidence, err := a.workbenchSellingPointsEvidence(ctx, identity, binding)
	if err != nil {
		return err
	}
	return texteino.CheckProjectSellingPointsQuote(agent.ExecutionIdentity{
		OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID,
	}, profile, limits, selection, goal, workContext, evidence)
}

func contentPreflightClarification(err error) string {
	const planningUsage = "卖点生成尚未开始，本次规划的用量可在「用量明细」查看。"
	switch {
	case errors.Is(err, canonicalinspect.ErrProjectionTooLarge):
		return contentProjectionLimitText + planningUsage
	case errors.Is(err, agent.ErrContentInputLimit):
		return contentEvidenceLimitText + planningUsage
	case errors.Is(err, agent.ErrContentQuoteLimit):
		return contentQuoteLimitText + planningUsage
	default:
		return "当前商品或配置已变化，请刷新选择后重新提交。"
	}
}
