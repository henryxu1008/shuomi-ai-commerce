package currentapplication

import (
	"errors"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

const productVisionEnvironment = "SHUOMI_PRODUCT_VISION_ORGANIZATION"

// Scope the extra consumers independently of the enterprise model choice.
// An existing full deployment keeps its original per-purpose admission.
func (c *Config) applyProductVisionEnvironment(org string) error {
	if org == "" {
		return nil
	}
	invalid := errors.New("product vision requires a single authorized content and image organization")
	if c == nil || !d.ValidFact(org, 128) || !c.ProductCollections || c.ProductAcquisitionDatabase == nil ||
		c.CommercialOwnerDatabase == nil || c.SupplyChain == nil || !c.StorageCapacity || c.SourceMedia == nil || !c.SourceMedia.Enabled || !c.channelManagementEnabled() {
		return invalid
	}
	p, w, i, m := c.ProductAgent, c.AIWorkbench, c.ImageAgent, c.ModelRoutePricing
	scope := []string{org}
	if p == nil || !p.Enabled || !p.ContentOnly || p.ContentTitleOnly || !p.ContentImageConfigurationOnly || !p.OwnedTitleOptimization ||
		!slices.Equal(p.AllowedOrganizationIDs, scope) || p.Currency != "USD" || !p.Limits().Valid() ||
		len(p.ImageAnalysisPolicies) != 0 || len(p.OwnIntakePolicies) != 0 ||
		w == nil || !w.Enabled || !w.ContentTasks || w.ConversationOnly || !slices.Equal(w.AllowedOrganizationIDs, scope) ||
		i == nil || !slices.Equal(i.AllowedOrganizationIDs, scope) || i.AssetDatabase != c.SupplyChain.AssetDatabase ||
		m == nil || m.Writer == nil || m.TextTests == nil || !m.TextTests.UnifiedText || m.FixedMiniPurposes == nil || m.FixedMiniPurposes.OrganizationID != org {
		return invalid
	}
	p.ProductVisionOrganization = org
	return nil
}

func (p *ProductAgentConfig) productVisionEnabled(org string, op ai.Operation) bool {
	if p == nil || !p.Enabled {
		return false
	}
	if p.ContentOnly || p.ContentTitleOnly {
		return org != "" && org == p.ProductVisionOrganization && (op == ai.OperationProductImageAnalysis || op == ai.OperationOwnProductIntake)
	}
	return true // The existing per-purpose deployment policy is still required.
}
