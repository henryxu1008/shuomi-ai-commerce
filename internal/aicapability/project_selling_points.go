package aicapability

const (
	ProjectSellingPointsSourceAlias              = "S1"
	ProjectSellingPointsContractVersion          = "project-selling-points-v1"
	ProjectSellingPointsBriefPlanPromptVersion   = "project-selling-points-plan-context-v3"
	ProjectSellingPointsPlanSchemaVersion        = "project-selling-points-plan-decision-v3"
	ProjectSellingPointsContentPromptVersion     = "project-selling-points-content-context-v3"
	ProjectSellingPointsContentPromptV2          = "project-selling-points-content-context-v2"
	ProjectSellingPointsContentPromptV1          = "project-selling-points-content-context-v1"
	ProjectSellingPointsContentSchemaVersion     = "project-selling-points-content-decision-v1"
	retiredProjectSellingPointsPlanPromptVersion = "project-selling-points-plan-context-v1"
	retiredProjectSellingPointsPlanSchemaVersion = "project-selling-points-plan-decision-v1"
	retiredProjectSellingPointsPlanPromptV2      = "project-selling-points-plan-context-v2"
	retiredProjectSellingPointsPlanSchemaV2      = "project-selling-points-plan-decision-v2"
)

// Each schema is independent of the selected provider and the confirmed count.
// The result owner checks the exact count and original source authorization.
func ProjectSellingPointsFormat(operation Operation) string {
	switch operation {
	case OperationAIWorkbenchChatPlan:
		return `{"format":{"type":"json_schema","name":"project_selling_points_plan","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","count","question"],"properties":{"mode":{"type":"string","enum":["CLARIFY","READY"]},"count":{"type":"integer","enum":[0,1,2]},"question":{"type":"string"}}}}}`
	case OperationProductContentDecision:
		return `{"format":{"type":"json_schema","name":"project_selling_points_content","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["mode","selling_points","evidence_ids","unresolved"],"properties":{"mode":{"type":"string","enum":["PROPOSE","INTERRUPT"]},"selling_points":{"type":"array","items":{"type":"string"}},"evidence_ids":{"type":"array","items":{"type":"string"}},"unresolved":{"type":"array","items":{"type":"string"}}}}}}`
	}
	return ""
}

// ProjectSellingPointsOperation recognizes only the exact frozen pairs.
func (p ModelProfile) ProjectSellingPointsOperation() Operation {
	switch {
	case p.PromptVersion == ProjectSellingPointsBriefPlanPromptVersion && p.OutputSchemaVersion == ProjectSellingPointsPlanSchemaVersion:
		return OperationAIWorkbenchChatPlan
	case IsProjectSellingPointsContentPrompt(p.PromptVersion) && p.OutputSchemaVersion == ProjectSellingPointsContentSchemaVersion:
		return OperationProductContentDecision
	}
	return ""
}

func (p ModelProfile) HasProjectSellingPointsVersion() bool {
	return p.PromptVersion == ProjectSellingPointsBriefPlanPromptVersion || IsProjectSellingPointsContentPrompt(p.PromptVersion) ||
		p.PromptVersion == retiredProjectSellingPointsPlanPromptVersion || p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaVersion ||
		p.PromptVersion == retiredProjectSellingPointsPlanPromptV2 || p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaV2 ||
		p.OutputSchemaVersion == ProjectSellingPointsPlanSchemaVersion || p.OutputSchemaVersion == ProjectSellingPointsContentSchemaVersion
}

func IsProjectSellingPointsContentPrompt(prompt string) bool {
	return prompt == ProjectSellingPointsContentPromptVersion || prompt == ProjectSellingPointsContentPromptV2 || prompt == ProjectSellingPointsContentPromptV1
}

// IsRetiredProjectSellingPointsPlan identifies stored planning receipts for readback.
func (p ModelProfile) IsRetiredProjectSellingPointsPlan() bool {
	return p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaVersion &&
		(p.PromptVersion == retiredProjectSellingPointsPlanPromptVersion || p.PromptVersion == retiredProjectSellingPointsPlanPromptV2) ||
		p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaV2 && p.PromptVersion == retiredProjectSellingPointsPlanPromptV2
}
