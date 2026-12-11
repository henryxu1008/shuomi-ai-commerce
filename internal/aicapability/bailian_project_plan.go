package aicapability

import "fmt"

const BailianProjectPlanStructuredPolicy = "bailian-responses-no-thinking-project-plan-v2"
const BailianOptionalProjectPlanPolicy = "bailian-responses-no-thinking-optional-project-plan-v1"
const BailianEstimatedProjectPlanPolicy = "bailian-responses-no-thinking-estimated-project-plan-v1"

func IsBailianOrdinaryProjectPlanPolicy(policy string) bool {
	return policy == BailianOptionalProjectPlanPolicy || policy == BailianEstimatedProjectPlanPolicy
}

const (
	BailianProjectStepStructuredPolicy    = "bailian-responses-no-thinking-project-step-v1"
	BailianBriefProjectStepPolicy         = "bailian-responses-no-thinking-project-step-v2"
	BailianSellingPointsProjectStepPolicy = "bailian-responses-no-thinking-project-selling-step-v3"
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
	Scope              BailianPlanningScope
	Brief              bool
	FullProductFacts   bool
	SellingPointsCount bool
	TextFormat         string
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
	case BailianSellingPointsProjectStepPolicy:
		return BailianPlanningPolicy{Scope: BailianPlanningProjectStep, Brief: true, SellingPointsCount: true, TextFormat: BailianSellingPointsProjectStepTextFormat}, true
	default:
		return BailianPlanningPolicy{}, false
	}
}

// BailianPlanningDecisionTextFormat is the fixed Responses shape for one planning decision.
const BailianPlanningDecisionTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","assistant_text","goal_summary"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"assistant_text":{"type":"string"},"goal_summary":{"type":"string"}}}}}`

const BailianBriefProjectStepTextMaxRunes = ProductPlanningTextMaxRunes

const BailianBriefProjectStepTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","text"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string","minLength":1,"maxLength":48}}}}}`

const BailianSellingPointsProjectStepTextFormat = `{"format":{"type":"json_schema","name":"decision","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["mode","text","count"],"properties":{` +
	`"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string","minLength":1,"maxLength":48},"count":{"type":"integer","enum":[0,1,2]}}}}}`

const projectPlanFormatPrefix = `{"format":{"type":"json_schema","name":"project_plan","strict":true,"schema":` +
	`{"type":"object","additionalProperties":false,"required":["title","goal","kind","dueDate","plan"],"properties":{` +
	`"title":{"type":"string","minLength":1},"goal":{"type":"string","minLength":1},` +
	`"kind":{"type":"string","enum":["STORE_OPERATIONS","PRODUCT_DEVELOPMENT","PRODUCT_RESEARCH","BRAND_BUILDING","OPC","OTHER"]},` +
	`"dueDate":{"type":"string"},"plan":{"type":"object","additionalProperties":false,"required":["version","stages","unverified"],"properties":{` +
	`"version":{"type":"integer","enum":[1]},"stages":{"type":"array",`

const projectPlanFormatSuffix = `"items":` +
	`{"type":"object","additionalProperties":false,"required":["title","description","outcome"],"properties":{` +
	`"title":{"type":"string","minLength":1},"description":{"type":"string","minLength":1},"outcome":{"type":"string"}}}},` +
	`"unverified":{"type":"array","maxItems":10,"items":{"type":"string","minLength":1}}}}}}}}`

// The pilot format is frozen at two stages. The optional ordinary route uses
// the existing Workbench plan range.
const BailianProjectPlanTextFormat = projectPlanFormatPrefix + `"minItems":2,"maxItems":2,` + projectPlanFormatSuffix

func BailianProjectPlanFormat(policy string) string {
	switch policy {
	case BailianProjectPlanStructuredPolicy:
		return BailianProjectPlanTextFormat
	case BailianOptionalProjectPlanPolicy, BailianEstimatedProjectPlanPolicy:
		return projectPlanFormatPrefix + `"minItems":1,"maxItems":10,` + projectPlanFormatSuffix
	default:
		return ""
	}
}

// Both selling-point policies use the same fixed schema. Frozen v1 requests
// retain medium reasoning, while v2 requests require non-thinking mode.
const (
	BailianBuyerCopyVerificationPolicy               = "bailian-responses-no-thinking-content-verification-v2"
	BailianConfirmedChatSellingPointsPolicy          = "bailian-responses-confirmed-chat-selling-points-v1"
	BailianMediumResponsesPolicy                     = "bailian-responses-medium-v1"
	BailianProjectSellingPointsPolicy                = "bailian-responses-medium-project-selling-points-v1"
	BailianProjectSellingPointsNonThinkingPolicy     = "bailian-responses-no-thinking-project-selling-points-v2"
	BailianProjectOneShortSellingPointPolicy         = "bailian-responses-no-thinking-project-one-short-selling-point-v3"
	BailianProjectTwoShortSellingPointsPolicy        = "bailian-responses-no-thinking-project-two-short-selling-points-v3"
	BailianProjectTwoSingleSourceSellingPointsPolicy = "bailian-responses-no-thinking-project-two-short-selling-points-single-source-v4"
	BailianShortSellingPointMaxRunes                 = 96
	BailianSellingPointsSourceAlias                  = ProjectSellingPointsSourceAlias
	BailianProjectSellingPointsTextFormat            = `{"format":{"type":"json_schema","name":"selling_points","strict":true,"schema":` +
		`{"type":"object","properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},` +
		`"selling_points":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":6},` +
		`"evidence_ids":{"type":"array","items":{"type":"string","minLength":1,"maxLength":160},"maxItems":8},` +
		`"unresolved":{"type":"array","items":{"type":"string","minLength":1,"maxLength":180},"maxItems":4}},` +
		`"required":["mode","selling_points","evidence_ids","unresolved"],"additionalProperties":false}}}`
)

func IsBailianProjectSellingPointsPolicy(policy string) bool {
	return policy == BailianProjectSellingPointsPolicy || IsBailianNonThinkingSellingPointsPolicy(policy)
}

func IsBailianNonThinkingSellingPointsPolicy(policy string) bool {
	return policy == BailianProjectSellingPointsNonThinkingPolicy || BailianShortSellingPointsCount(policy) != 0
}

func BailianShortSellingPointsCount(policy string) int {
	switch policy {
	case BailianProjectOneShortSellingPointPolicy:
		return 1
	case BailianProjectTwoShortSellingPointsPolicy, BailianProjectTwoSingleSourceSellingPointsPolicy:
		return 2
	default:
		return 0
	}
}

func BailianSellingPointsFormat(policy string) string {
	switch policy {
	case BailianProjectOneShortSellingPointPolicy, BailianProjectTwoShortSellingPointsPolicy, BailianProjectTwoSingleSourceSellingPointsPolicy:
		count := BailianShortSellingPointsCount(policy)
		evidenceItems, evidenceLimit := `{"type":"string","minLength":1,"maxLength":160}`, count
		if policy == BailianProjectTwoSingleSourceSellingPointsPolicy {
			evidenceItems = fmt.Sprintf(`{"type":"string","enum":[%q]}`, BailianSellingPointsSourceAlias)
			evidenceLimit = 1
		}
		const format = `{"format":{"type":"json_schema","name":"selling_points","strict":true,"schema":` +
			`{"type":"object","required":["mode","selling_points","evidence_ids","unresolved"],"additionalProperties":false,` +
			`"properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},` +
			`"selling_points":{"type":"array","items":{"type":"string","minLength":1,"maxLength":%d},"maxItems":%d},` +
			`"evidence_ids":{"type":"array","items":%s,"maxItems":%d},` +
			`"unresolved":{"type":"array","items":{"type":"string","minLength":1,"maxLength":%d},"maxItems":1}},` +
			`"if":{"properties":{"mode":{"const":"PROPOSE"}}},` +
			`"then":{"properties":{"selling_points":{"minItems":%d},"evidence_ids":{"minItems":1},"unresolved":{"maxItems":0}}},` +
			`"else":{"properties":{"selling_points":{"maxItems":0},"evidence_ids":{"maxItems":0},"unresolved":{"minItems":1}}}}}}`
		return fmt.Sprintf(format, BailianShortSellingPointMaxRunes, count, evidenceItems, evidenceLimit, BailianShortSellingPointMaxRunes, count)
	case BailianProjectSellingPointsPolicy, BailianProjectSellingPointsNonThinkingPolicy:
		return BailianProjectSellingPointsTextFormat
	default:
		return ""
	}
}
