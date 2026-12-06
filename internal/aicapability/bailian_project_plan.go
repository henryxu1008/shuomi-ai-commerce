package aicapability

const BailianProjectPlanStructuredPolicy = "bailian-responses-no-thinking-project-plan-v2"
const (
	BailianProjectStepStructuredPolicy    = "bailian-responses-no-thinking-project-step-v1"
	BailianBriefProjectStepPolicy         = "bailian-responses-no-thinking-project-step-v2"
	BailianGeneralProductStructuredPolicy = "bailian-responses-no-thinking-general-product-v1"
	BailianBriefGeneralProductPolicy      = "bailian-responses-no-thinking-general-product-v2"
	BailianGeneralProductFactsPolicy      = "bailian-responses-no-thinking-general-product-v3"

	BailianPlanningInputCap  = 2400
	BailianPlanningOutputCap = 400
)

type BailianPlanningScope uint8

const (
	BailianPlanningGeneralProduct BailianPlanningScope = iota + 1
	BailianPlanningProjectStep
)

type BailianPlanningPolicy struct {
	Scope            BailianPlanningScope
	Brief            bool
	FullProductFacts bool
	TextFormat       string
}

// LookupBailianPlanningPolicy describes the exact frozen wire contract.
// Workbench scope and current route qualification are checked separately.
func LookupBailianPlanningPolicy(version string) (BailianPlanningPolicy, bool) {
	switch version {
	case BailianGeneralProductStructuredPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningGeneralProduct, TextFormat: BailianPlanningDecisionTextFormat}, true
	case BailianBriefGeneralProductPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningGeneralProduct, Brief: true, TextFormat: BailianBriefProjectStepTextFormat}, true
	case BailianGeneralProductFactsPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningGeneralProduct, Brief: true, FullProductFacts: true, TextFormat: BailianBriefProjectStepTextFormat}, true
	case BailianProjectStepStructuredPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningProjectStep, TextFormat: BailianPlanningDecisionTextFormat}, true
	case BailianBriefProjectStepPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningProjectStep, Brief: true, TextFormat: BailianBriefProjectStepTextFormat}, true
	default:
		return BailianPlanningPolicy{}, false
	}
}

// BailianPlanningDecisionTextFormat is the fixed Responses shape for one planning decision.
const BailianPlanningDecisionTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","assistant_text","goal_summary"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"assistant_text":{"type":"string"},"goal_summary":{"type":"string"}}}}}`

const BailianBriefProjectStepTextMaxRunes = 48

const BailianBriefProjectStepTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","text"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string","minLength":1,"maxLength":48}}}}}`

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

// Both selling-point policies use the same fixed schema. Frozen v1 requests
// retain medium reasoning, while v2 requests require non-thinking mode.
const (
	BailianMediumResponsesPolicy                 = "bailian-responses-medium-v1"
	BailianProjectSellingPointsPolicy            = "bailian-responses-medium-project-selling-points-v1"
	BailianProjectSellingPointsNonThinkingPolicy = "bailian-responses-no-thinking-project-selling-points-v2"
	BailianProjectSellingPointsTextFormat        = `{"format":{"type":"json_schema","name":"selling_points","strict":true,"schema":` +
		`{"type":"object","properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},` +
		`"selling_points":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":6},` +
		`"evidence_ids":{"type":"array","items":{"type":"string","minLength":1,"maxLength":160},"maxItems":8},` +
		`"unresolved":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":4}},` +
		`"required":["mode","selling_points","evidence_ids","unresolved"],"additionalProperties":false}}}`
)

func IsBailianProjectSellingPointsPolicy(policy string) bool {
	return policy == BailianProjectSellingPointsPolicy || policy == BailianProjectSellingPointsNonThinkingPolicy
}
