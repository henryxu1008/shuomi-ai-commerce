package httpapi

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// A full application keeps its existing per-purpose admission. In the
// restricted content profile, a model selection alone never mounts a route.
func (c *ProductAgentDependencies) productVisionEnabled() bool {
	if c.ProductVisionOrganization == "" {
		return !c.ContentOnly && !c.ContentTitleOnly
	}
	return c.managedProductVision(c.ProductVisionOrganization)
}

func (c *ProductAgentDependencies) managedProductVision(org string) bool {
	return org != "" && org == c.ProductVisionOrganization && len(c.AllowedOrganizationIDs) == 1 && c.AllowedOrganizationIDs[0] == org &&
		c.Enabled && c.ContentOnly && c.ContentImageConfigurationOnly && c.OwnedTitleOptimization && !c.ContentTitleOnly && !c.ContentConfigurationOnly &&
		len(c.ImageAnalysisPolicies) == 0 && c.Limits.Currency == "USD"
}

// Recheck the selected route at preparation and dispatch. The qualifier
// checks both caps before discarding the tariff for a direct-pay model.
func (c *ProductAgentDependencies) validProductVisionPolicy(key governed.RouteKey, policy governed.RoutePolicy) bool {
	p := policy.Profile
	if policy.PlatformTextOrganization != key.OrganizationID || p != policy.ShapeProfile() ||
		p.AdapterPolicyVersion != ai.SharedProductVisionPolicy || !governed.ValidRouteProfile(p, key.Operation) ||
		p.MaximumPromptTokens > min(c.Limits.Tokens, ai.ProductVisionMaxTokens)-p.MaximumCompletionTokens {
		return false
	}
	cap := min(c.Limits.CostMicros, ai.ProductVisionMaxCostUSDMicros)
	limits := policy.TextPurposeSpendLimits
	if p.BillingMode == ai.ModelUsageOnly {
		return policy.CredentialOwner == "" && limits == (ai.TextPurposeSpendLimits{}) && p.OwnedProductVisionWithin(c.Limits.Currency, cap)
	}
	if policy.CredentialOwner != credential.PlatformOwner || p.Currency != c.Limits.Currency ||
		limits.MaximumCostMicros > cap || limits.MaximumMicropoints <= 0 || limits.MaximumMicropoints > ai.ProductVisionMaxMicropoints {
		return false
	}
	cost, err := p.MaximumCost()
	points, pe := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
	return err == nil && pe == nil && limits.Covers(cost, points)
}
