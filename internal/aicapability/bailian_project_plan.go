package aicapability

const BailianProjectPlanStructuredPolicy = "bailian-responses-no-thinking-project-plan-v2"
const BailianProjectStepStructuredPolicy = "bailian-responses-no-thinking-project-step-v1"
const BailianGeneralProductStructuredPolicy = "bailian-responses-no-thinking-general-product-v1"
const BailianBriefGeneralProductPolicy = "bailian-responses-no-thinking-general-product-v2"

func IsBailianGeneralProductPlanningPolicy(policy string) bool {
	return policy == BailianGeneralProductStructuredPolicy || policy == BailianBriefGeneralProductPolicy
}

// BailianPlanningDecisionFormat returns the fixed format for a product planning policy.
func BailianPlanningDecisionFormat(policy string) string {
	switch policy {
	case BailianGeneralProductStructuredPolicy:
		return BailianPlanningDecisionTextFormat
	case BailianBriefGeneralProductPolicy:
		return BailianBriefProjectStepTextFormat
	default:
		return BailianProjectStepFormat(policy)
	}
}

// BailianPlanningDecisionTextFormat is the fixed Responses shape for one planning decision.
const BailianPlanningDecisionTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","assistant_text","goal_summary"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"assistant_text":{"type":"string"},"goal_summary":{"type":"string"}}}}}`

const BailianBriefProjectStepPolicy = "bailian-responses-no-thinking-project-step-v2"
const BailianBriefProjectStepTextMaxRunes = 48

const BailianBriefProjectStepTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","text"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string","minLength":1,"maxLength":48}}}}}`

// BailianProjectStepFormat returns the fixed format of a frozen project-step policy.
func BailianProjectStepFormat(policy string) string {
	switch policy {
	case BailianProjectStepStructuredPolicy:
		return BailianPlanningDecisionTextFormat
	case BailianBriefProjectStepPolicy:
		return BailianBriefProjectStepTextFormat
	default:
		return ""
	}
}

// BailianProjectPlanTextFormat is the fixed Responses text format for the two-step trial.
// QuoteText includes these bytes in the input bound.
const BailianProjectPlanTextFormat = `{"format":{"type":"json_schema","name":"project_plan","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["title","goal","kind","dueDate","plan"],"properties":{` +
	`"title":{"type":"string","minLength":1},"goal":{"type":"string","minLength":1},` +
	`"kind":{"type":"string","enum":["STORE_OPERATIONS","PRODUCT_DEVELOPMENT","PRODUCT_RESEARCH","BRAND_BUILDING","OPC","OTHER"]},` +
	`"dueDate":{"type":"string"},"plan":{"type":"object","additionalProperties":false,"required":["version","stages","unverified"],"properties":{` +
	`"version":{"type":"integer","enum":[1]},"stages":{"type":"array","minItems":2,"maxItems":2,"items":` +
	`{"type":"object","additionalProperties":false,"required":["title","description","outcome"],"properties":{` +
	`"title":{"type":"string","minLength":1},"description":{"type":"string","minLength":1},"outcome":{"type":"string"}}}},` +
	`"unverified":{"type":"array","maxItems":10,"items":{"type":"string","minLength":1}}}}}}}}`

// The content policy retains the qualified medium-reasoning route and fixes
// only the native wire format for the project selling-points step.
const (
	BailianMediumResponsesPolicy          = "bailian-responses-medium-v1"
	BailianProjectSellingPointsPolicy     = "bailian-responses-medium-project-selling-points-v1"
	BailianProjectSellingPointsTextFormat = `{"format":{"type":"json_schema","name":"selling_points","strict":true,"schema":` +
		`{"type":"object","properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},` +
		`"selling_points":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":6},` +
		`"evidence_ids":{"type":"array","items":{"type":"string","minLength":1,"maxLength":160},"maxItems":8},` +
		`"unresolved":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":4}},` +
		`"required":["mode","selling_points","evidence_ids","unresolved"],"additionalProperties":false}}}`
)
