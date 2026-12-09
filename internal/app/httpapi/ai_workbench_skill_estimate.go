package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

func workbenchSkillEstimateDigest(route governed.QualifiedRoute, operation aicapability.Operation) string {
	if !route.WorkbenchSkillEstimateReady(operation, time.Now()) {
		return ""
	}
	raw, err := json.Marshal(struct {
		Operation aicapability.Operation
		Capacity  aicapability.TextCapacityEvidence
		Spend     aicapability.TextPurposeSpendLimits
	}{operation, route.TextCapacity, route.TextPurposeSpendLimits})
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func sameWorkbenchSkillEstimateRoute(intent, authoring governed.QualifiedRoute) bool {
	return intent.Profile.SupportsWorkbenchSkillEstimate(aicapability.OperationAIWorkbenchChatIntent) &&
		workbenchSkillEstimateDigest(authoring, authoringOperation) != "" &&
		sameWorkbenchTextRoute(intent.Profile, authoring.Profile) &&
		intent.TextCapacity.EstimatePolicy.SameRiskControl(authoring.TextCapacity.EstimatePolicy)
}

func (a *aiWorkbenchApplication) workbenchSkillEstimateBudget(ctx context.Context, scope aiworkbench.Scope, member string,
	task aicapability.TextTaskBudget, route governed.QualifiedRoute, frozenPoints int64,
) (aicapability.TextBudgetRequest, error) {
	if !task.ValidFor(route.Profile) {
		return aicapability.TextBudgetRequest{}, aicapability.ErrTextBudgetInsufficient
	}
	points := frozenPoints
	if points == 0 {
		var err error
		points, err = a.agent.availableAgentModelPoints(ctx, agent.ExecutionIdentity{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
		})
		if pointsUnavailable(err) {
			return aicapability.TextBudgetRequest{}, aicapability.ErrTextBudgetInsufficient
		}
		if err != nil {
			return aicapability.TextBudgetRequest{}, err
		}
	}
	spend := route.TextPurposeSpendLimits
	if spend.MaximumMicropoints > 0 {
		points = min(points, spend.MaximumMicropoints)
	}
	if points <= 0 || spend.MaximumCostMicros <= 0 {
		return aicapability.TextBudgetRequest{}, aicapability.ErrTextBudgetInsufficient
	}
	return aicapability.TextBudgetRequest{
		AllocationVersion: aicapability.WorkbenchSkillEstimateV1, Capacity: route.TextCapacity,
		TokensRemaining: task.Tokens, CostMicrosRemaining: min(task.CostMicros, spend.MaximumCostMicros),
		ModelCallsRemaining: task.ModelCalls, PointsRemaining: points,
	}, nil
}

func matchesWorkbenchSkillEstimate(snapshot aicapability.TextProfileSnapshot, quote aicapability.TextQuote) bool {
	return quote.Estimate.AllocationVersion == aicapability.WorkbenchSkillEstimateV1 &&
		snapshot.EstimateApproval == quote.ApprovalDigest &&
		snapshot.EstimatedMicropoints == quote.Estimate.EstimatedMicropoints &&
		snapshot.MaximumMicropoints == quote.Estimate.CustomerMicropoints
}

func (a *aiWorkbenchApplication) confirmWorkbenchSkillEstimate(ctx context.Context, fact aicapability.InvocationRecord) bool {
	return a.agent.points != nil &&
		a.agent.points.ConfirmWorkbenchIntentEstimateSettlement(ctx, fact.TenantID, fact.InvocationID) == nil
}

// The other authoring target still uses the static profile. The startup anchor
// no longer enforces that profile on title drafts, so check it at this path.
func fixedWorkbenchSkillTaskCovers(limits agent.Limits, profile aicapability.ModelProfile) bool {
	task := textTaskBudget(limits, profile)
	cost, err := profile.MaximumCost()
	return err == nil && task.ValidFor(profile) && task.Tokens >= profile.MaximumPromptTokens+profile.MaximumCompletionTokens && task.CostMicros >= cost
}
