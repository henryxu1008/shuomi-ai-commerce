package aicapability

const ProductPlanningPromptVersion = "product-planning-context-v1"
const ProductPlanningSchemaVersion = "product-planning-decision-v1"
const ProductPlanningTextMaxRunes = 48

// ProductPlanningTextFormat is the strict Responses schema for the shared
// decision. Domain limits that are not portable across schema implementations
// are enforced by the existing local decision decoder.
const ProductPlanningTextFormat = `{"format":{"type":"json_schema","name":"product_planning","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","text"],"properties":{"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string"}}}}}`

func (p ModelProfile) UsesProductPlanning() bool {
	return p.PromptVersion == ProductPlanningPromptVersion && p.OutputSchemaVersion == ProductPlanningSchemaVersion
}
