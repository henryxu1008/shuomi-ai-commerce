package aicapability

// OperationCommerceGoalDecision is one configurable business purpose, not one operation per tool or agent.
const OperationCommerceGoalDecision Operation = "commerce.goal.decision"

// Content fields share a wire operation. Only a verified business selection
// determines which one of these configuration keys is used.
const (
	ContentTitle         = "product.content.title"
	ContentDescription   = "product.content.description"
	ContentSellingPoints = "product.content.selling_points"
	ContentSEO           = "product.content.seo_keywords"
	ContentCombined      = "product.content.combined"
)

func OperationPurposes(op Operation) []string {
	switch op {
	case OperationProductContentDecision:
		return []string{ContentTitle, ContentDescription, ContentSellingPoints, ContentSEO, ContentCombined}
	case OperationCommerceGoalDecision, OperationProductAgentDecision, OperationListingMaterialsDecision, OperationProductResearchDecision,
		OperationProductSelectionDecision, OperationShopDiagnosisDecision, OperationProductImageAnalysis, OperationOwnProductIntake,
		OperationAIWorkbenchChatPlan, OperationAIWorkbenchStoreRoute, OperationAIWorkbenchChatIntent, OperationAIWorkbenchChatImages,
		OperationAIWorkbenchSkillAuthoring, OperationAIWorkbenchProjectPlan:
		return []string{string(op)}
	}
	return nil
}
func PurposeOperation(p string) Operation {
	switch p {
	case ContentTitle, ContentDescription, ContentSellingPoints, ContentSEO, ContentCombined:
		return OperationProductContentDecision
	}
	if op := Operation(p); op != OperationProductContentDecision && len(OperationPurposes(op)) == 1 {
		return op
	}
	return ""
}
