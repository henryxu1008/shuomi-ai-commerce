package routeconfiguration

import (
	"sort"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

const (
	productVisionMinimumPrompt = 8000
	productVisionMinimumReply  = 512
)

// productVisionBudget supplies only the consumer's limits and schema when
// the deployment explicitly permits it. Never add this to Catalog or
// ModelOperations: it is neither a model nor a separate purpose selector.
func (c *SharedCatalog) productVisionBudget(scope d.Scope) (Definition, bool) {
	l := c.ProductVisionLimits
	tokens := min(l.Tokens, ai.ProductVisionMaxTokens)
	if c.ProductVisionOrganization == "" || c.ProductVisionOrganization != scope.OrganizationID ||
		!l.Valid() || l.Currency != "USD" || tokens < productVisionMinimumPrompt+productVisionMinimumReply {
		return Definition{}, false
	}
	output := min(int64(4096), tokens-productVisionMinimumPrompt)
	p := ai.ModelProfile{Currency: l.Currency, MaximumPromptTokens: tokens - output, MaximumCompletionTokens: output,
		MaximumInputBytes: 1 << 20, MaximumOutputBytes: 64 << 10, DeadlineBound: min(l.Runtime, 2*time.Minute)}
	switch ai.Operation(scope.Capability) {
	case ai.OperationProductImageAnalysis:
		if l.Steps < 4 {
			return Definition{}, false
		}
		p.PromptVersion, p.OutputSchemaVersion = ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
	case ai.OperationOwnProductIntake:
		p.PromptVersion, p.OutputSchemaVersion = ai.OwnIntakeImagePrompt, ai.OwnIntakeImageResult
	default:
		return Definition{}, false
	}
	return Definition{Scope: scope, Text: &governed.RoutePolicy{Profile: p}, productVisionTrial: true,
		MaximumCostMicros: min(l.CostMicros, ai.ProductVisionMaxCostUSDMicros), MaximumMicropoints: ai.ProductVisionMaxMicropoints}, true
}

// Fit a complete single-image envelope, retaining room for both the original
// prompt/evidence and the structured result. Test the full envelope first,
// then scale both margins together. Both payers use the same live tariff.
func fitProductVisionBudget(p *ai.ModelProfile, limits ai.TextPurposeSpendLimits) bool {
	minReply := int64(productVisionMinimumReply)
	if p.ProviderID == "bailian" {
		minReply += ai.BailianPlainChatVerificationOutputTolerance
	}
	inRoom, outRoom := p.MaximumPromptTokens-productVisionMinimumPrompt, p.MaximumCompletionTokens-minReply
	if inRoom < 0 || outRoom < 0 {
		return false
	}
	fits := func(in, out int64) bool {
		cost, err := p.CostFor(in, out)
		points, pe := p.OfficialTariff.ReserveTextMicropoints(in, out)
		return err == nil && pe == nil && limits.Covers(cost, points)
	}
	if fits(p.MaximumPromptTokens, p.MaximumCompletionTokens) {
		return true
	}
	if !fits(productVisionMinimumPrompt, minReply) {
		return false
	}
	span := max(inRoom, outRoom)
	envelope := func(step int64) (int64, int64) {
		return productVisionMinimumPrompt + inRoom*step/span, minReply + outRoom*step/span
	}
	// Step zero fits and step span does not.
	firstOver := sort.Search(int(span)+1, func(step int) bool { return !fits(envelope(int64(step))) })
	p.MaximumPromptTokens, p.MaximumCompletionTokens = envelope(int64(firstOver - 1))
	return true
}
