package agentconfig

import reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"

const (
	ContentAgentID                           = "product.content.agent"
	ContentAgentVersion                      = "v1.1.0"
	ContentAgentVersionV1                    = "v1.0.0"
	ContentParameterSchema                   = "content-config-v1"
	ContentPromptVersion                     = "product-content-agent-v1"
	ScopedContentPromptVersion               = "product-content-scoped-agent-v1"
	BailianContentPromptVersion              = "product-content-bailian-bounded-v1"
	BailianScopedContentPromptVersion        = "product-content-bailian-scoped-bounded-v1"
	BailianProjectSellingPointsPromptVersion = "product-content-bailian-project-selling-points-v1"
	ShortDescriptionPilotPromptVersion       = "product-content-short-description-pilot-v2"
	ContentActionVersion                     = "product-content-action-v1"
	ContentSellingPointFactsActionVersion    = "product-content-selling-point-facts-v1"
	MaxContentTemplateBytes                  = 4096

	ContentConfirmedSellingPointsActionVersion = "product-content-confirmed-selling-points-v1"

	BailianProjectSellingPointsNonThinkingPromptVersion     = "product-content-bailian-project-selling-points-v2"
	BailianProjectOneShortSellingPointPromptVersion         = "product-content-bailian-project-one-short-selling-point-v3"
	BailianProjectTwoShortSellingPointsPromptVersion        = "product-content-bailian-project-two-short-selling-points-v3"
	BailianProjectTwoSingleSourceSellingPointsPromptVersion = "product-content-bailian-project-two-short-selling-points-single-source-v4"
)

// Template preferences are data; the execution confirmation freezes the actual
// selection separately in Request and never trusts a later template head.
type ContentTemplate struct {
	Schema    string                          `json:"schema"`
	Selection reviewproposal.ContentSelection `json:"selection"`
}

func (t ContentTemplate) Valid() bool {
	return t.Schema == ContentParameterSchema && t.Selection.SellingPointsCount == 0 && t.Selection.Valid()
}
