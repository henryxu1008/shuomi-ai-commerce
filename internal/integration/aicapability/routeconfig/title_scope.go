package routeconfiguration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// Project only the qualified consumer of this exact binding. Neither the
// enterprise content override nor the shared default's required scopes change.
func (c *SharedCatalog) titleFromContent(q d.ModelQualification) d.ModelQualification {
	const content = string(ai.OperationProductContentDecision)
	const title = string(ai.OperationProductAgentDecision)
	p, ok := q.TextProfiles[content]
	q.Ready, q.Reason = false, "OPEN_CONSUMER_MISSING"
	if !ok || !c.UsesTitleScope(q.OrganizationID) || p.ClientName != q.Reference.ID || p.ModelID != q.Model ||
		p.PromptVersion != agentconfig.ContentPromptVersion || p.OutputSchemaVersion != agentconfig.ContentActionVersion ||
		p.OfficialTariff != q.Price || q.TextCapacities[content] != (ai.TextCapacityEvidence{}) ||
		!governed.ValidRouteProfile(p, ai.OperationProductContentDecision) {
		return q
	}
	p.PromptVersion, p.OutputSchemaVersion = ai.ProductTitleProfilePrompt, ai.ProductTitleProfileOutput
	if !p.IsSharedProductTitle() || !governed.ValidRouteProfile(p, ai.OperationProductAgentDecision) {
		return q
	}
	if c.TitleMaximumTokens < p.MaximumPromptTokens+p.MaximumCompletionTokens || c.TitleMaximumCostMicros <= 0 || c.TitleCurrency == "" {
		q.Reason = "COST_BOUND_MISSING"
		return q
	}
	var limits ai.TextPurposeSpendLimits
	switch p.BillingMode {
	case ai.ModelUsageOnly:
		if q.CredentialOwner != "" || q.Source != "enterprise" || !d.IsManagedBindingID(q.Reference.ID) {
			return q
		}
	case ai.ModelPlatformPoints:
		if q.CredentialOwner != cred.PlatformOwner || q.Source != "platform" || d.PlatformConnection(q.Reference.ID) != p.ConnectionID {
			return q
		}
		q.Reason = "COST_BOUND_MISSING"
		if c.TitleCurrency != p.Currency {
			return q
		}
		limits = q.TextPurposeSpendLimits[content]
		if p.PlatformOpenAIText() || p.PlatformPresetText() {
			if limits != p.PlatformTextLimits || limits.MaximumCostMicros <= 0 || limits.MaximumMicropoints < 0 {
				return q
			}
			limits.MaximumCostMicros = min(limits.MaximumCostMicros, c.TitleMaximumCostMicros)
			p.PlatformTextLimits = limits
		} else {
			cost, err := p.MaximumCost()
			points, pointErr := q.Price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
			if err != nil || pointErr != nil || cost > c.TitleMaximumCostMicros {
				return q
			}
			// Fixed Mini has already been admitted against its entire content
			// envelope. Its route carries no separate dynamic spending limits.
			if p.PlatformMiniUSD() && limits == (ai.TextPurposeSpendLimits{}) {
				limits = ai.TextPurposeSpendLimits{MaximumCostMicros: cost, MaximumMicropoints: points}
			}
			limits.MaximumCostMicros = min(limits.MaximumCostMicros, c.TitleMaximumCostMicros)
			if !limits.Covers(cost, points) {
				return q
			}
		}
	default:
		return q
	}
	raw, err := json.Marshal(struct {
		Source, Component, Currency string
		Tokens, Cost                int64
		Profile                     ai.ModelProfile
		Limits                      ai.TextPurposeSpendLimits
	}{q.ProfileVersion, governed.ComponentExecutionBinding(p), c.TitleCurrency, c.TitleMaximumTokens, c.TitleMaximumCostMicros, p, limits})
	if err != nil {
		return q
	}
	sum := sha256.Sum256(raw)
	return d.ModelQualification{
		OrganizationID: q.OrganizationID, Category: q.Category, Reference: q.Reference, Channel: q.Channel, ChannelName: q.ChannelName,
		Model: q.Model, Ready: true, Source: q.Source, CredentialOwner: q.CredentialOwner, Price: q.Price,
		BoundEvidenceVersion: q.BoundEvidenceVersion, ProfileVersion: hex.EncodeToString(sum[:]),
		Text: &p, TextProfiles: map[string]ai.ModelProfile{title: p}, TextPurposeSpendLimits: map[string]ai.TextPurposeSpendLimits{title: limits},
	}
}
