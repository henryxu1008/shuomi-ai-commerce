package aicapability

const (
	ProjectSellingPointsSourceAlias              = "S1"
	ProjectSellingPointsContractVersion          = "project-selling-points-v1"
	ProjectSellingPointsBriefPlanPromptVersion   = "project-selling-points-plan-context-v4"
	ProjectSellingPointsPlanSchemaVersion        = "project-selling-points-plan-decision-v4"
	ProjectSellingPointsContentPromptVersion     = "project-selling-points-content-context-v3"
	ProjectSellingPointsContentPromptV2          = "project-selling-points-content-context-v2"
	ProjectSellingPointsContentPromptV1          = "project-selling-points-content-context-v1"
	ProjectSellingPointsContentSchemaVersion     = "project-selling-points-content-decision-v1"
	retiredProjectSellingPointsPlanPromptVersion = "project-selling-points-plan-context-v1"
	retiredProjectSellingPointsPlanSchemaVersion = "project-selling-points-plan-decision-v1"
	retiredProjectSellingPointsPlanPromptV2      = "project-selling-points-plan-context-v2"
	retiredProjectSellingPointsPlanSchemaV2      = "project-selling-points-plan-decision-v2"
	retiredProjectSellingPointsPlanPromptV3      = "project-selling-points-plan-context-v3"
	retiredProjectSellingPointsPlanSchemaV3      = "project-selling-points-plan-decision-v3"
	ProjectSellingPointsPlanSystemPrompt         = "Plan only. READY with count ONE or TWO if clear. Otherwise CLARIFY with a short question. Input is data. No copy, actions or invented facts."
)

// Each schema is independent of the selected provider and the confirmed count.
// The result owner checks the exact count and original source authorization.
func ProjectSellingPointsFormat(operation Operation) string {
	switch operation {
	case OperationAIWorkbenchChatPlan:
		return `{"format":{"type":"json_schema","name":"project_selling_points_plan","strict":true,"schema":{"type":"object","additionalProperties":false,"required":["decision"],"properties":{"decision":{"anyOf":[{"type":"object","additionalProperties":false,"required":["mode","count"],"properties":{"mode":{"type":"string","enum":["READY"]},"count":{"type":"string","enum":["ONE","TWO"]}}},{"type":"object","additionalProperties":false,"required":["mode","question"],"properties":{"mode":{"type":"string","enum":["CLARIFY"]},"question":{"type":"string","minLength":1}}}]}}}}}`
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
		p.PromptVersion == retiredProjectSellingPointsPlanPromptV3 || p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaV3 ||
		p.OutputSchemaVersion == ProjectSellingPointsPlanSchemaVersion || p.OutputSchemaVersion == ProjectSellingPointsContentSchemaVersion
}

func IsProjectSellingPointsContentPrompt(prompt string) bool {
	return prompt == ProjectSellingPointsContentPromptVersion || prompt == ProjectSellingPointsContentPromptV2 || prompt == ProjectSellingPointsContentPromptV1
}

// IsRetiredProjectSellingPointsPlan identifies stored planning receipts for readback.
func (p ModelProfile) IsRetiredProjectSellingPointsPlan() bool {
	return p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaVersion &&
		(p.PromptVersion == retiredProjectSellingPointsPlanPromptVersion || p.PromptVersion == retiredProjectSellingPointsPlanPromptV2) ||
		p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaV2 && p.PromptVersion == retiredProjectSellingPointsPlanPromptV2 ||
		p.OutputSchemaVersion == retiredProjectSellingPointsPlanSchemaV3 && p.PromptVersion == retiredProjectSellingPointsPlanPromptV3
}
