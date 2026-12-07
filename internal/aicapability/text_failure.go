package aicapability

const (
	ErrorMemberPointLimit         ErrorCategory = "member_point_limit"
	ErrorOrganizationPointBalance ErrorCategory = "organization_point_balance"
)

const (
	TextOutputLimitCode         = "text_output_limit"
	TextOutputEmptyCode         = "text_output_empty"
	TextOutputFormatInvalidCode = "text_output_format_invalid"
	TextUnexpectedReasoningCode = "text_unexpected_reasoning"
)

// ProductTextFailureFeedback includes the shared planning contract and the
// original frozen Bailian product contracts.
func (p ModelProfile) ProductTextFailureFeedback() bool {
	return p.UsesProductPlanning() || p.ProjectSellingPointsOperation() != "" || BailianProductTextFeedbackPolicy(p.AdapterPolicyVersion)
}

// BailianProductTextFeedbackPolicy identifies the existing product planning
// and project selling-point routes that can expose bounded failure details.
func BailianProductTextFeedbackPolicy(policy string) bool {
	_, structured := LookupBailianPlanningPolicy(policy)
	return structured || IsBailianProjectSellingPointsPolicy(policy)
}
