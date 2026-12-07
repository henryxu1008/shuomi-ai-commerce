package aicapability

const (
	ProjectSellingPointsSourceAlias          = "S1"
	ProjectSellingPointsContractVersion      = "project-selling-points-v1"
	ProjectSellingPointsPlanPromptVersion    = "project-selling-points-plan-context-v1"
	ProjectSellingPointsPlanSchemaVersion    = "project-selling-points-plan-decision-v1"
	ProjectSellingPointsContentPromptVersion = "project-selling-points-content-context-v1"
	ProjectSellingPointsContentSchemaVersion = "project-selling-points-content-decision-v1"
)

// Each schema is independent of the selected provider and the confirmed count.
// The result owner checks the exact count and original source authorization.
func ProjectSellingPointsFormat(operation Operation) string {
	switch operation {
	case OperationAIWorkbenchChatPlan:
		return `{"format":{"type":"json_schema","name":"project_selling_points_plan","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","text","count"],"properties":{"mode":{"type":"string","enum":["CLARIFY","READY"]},"text":{"type":"string"},"count":{"type":"integer","enum":[0,1,2]}}}}}`
	case OperationProductContentDecision:
		return `{"format":{"type":"json_schema","name":"project_selling_points_content","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","selling_points","evidence_ids","unresolved"],"properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},"selling_points":{"type":"array","items":{"type":"string"}},"evidence_ids":{"type":"array","items":{"type":"string"}},"unresolved":{"type":"array","items":{"type":"string"}}}}}}`
	}
	return ""
}

// ProjectSellingPointsOperation recognizes only the exact frozen pairs.
func (p ModelProfile) ProjectSellingPointsOperation() Operation {
	switch {
	case p.PromptVersion == ProjectSellingPointsPlanPromptVersion && p.OutputSchemaVersion == ProjectSellingPointsPlanSchemaVersion:
		return OperationAIWorkbenchChatPlan
	case p.PromptVersion == ProjectSellingPointsContentPromptVersion && p.OutputSchemaVersion == ProjectSellingPointsContentSchemaVersion:
		return OperationProductContentDecision
	}
	return ""
}

func (p ModelProfile) HasProjectSellingPointsVersion() bool {
	return p.PromptVersion == ProjectSellingPointsPlanPromptVersion || p.PromptVersion == ProjectSellingPointsContentPromptVersion ||
		p.OutputSchemaVersion == ProjectSellingPointsPlanSchemaVersion || p.OutputSchemaVersion == ProjectSellingPointsContentSchemaVersion
}
