package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

func TestImagePlanningContinuationRequiresTheSameExpiredAuthorizationScope(t *testing.T) {
	prior := aiworkbench.BusinessTask{ID: "e70b1b4d-957d-4150-8a19-d860d439d522"}
	original := aiworkbench.ImageTaskIntent{
		MemberID: "member", ProductKey: "product",
		Input: aiworkbench.ImageTaskInput{Count: 2, Consent: &aiworkbench.AutonomousImageConsent{UseAvailablePoints: true}},
		Autonomous: &aiworkbench.AutonomousImageExecution{
			ExpiresUnix: 1, PlanningOutputVersion: imageagent.ProductImageObservationPlanVersion,
			Goals: []imageagent.ProductImageGoal{{ID: "front"}, {ID: "scene"}},
		},
	}
	reuse := *original.Autonomous
	reuse.PriorPlanningTaskID = prior.ID
	next := original
	next.Input.Consent = &aiworkbench.AutonomousImageConsent{UseAvailablePoints: true, ReusePriorPlanning: true}
	next.Autonomous = &reuse
	next.Key = imageagent.ProductImagePlanningContinuationKey(prior.ID)
	require.True(t, sameImagePlanningContinuation(prior, original, next, 2))
	require.False(t, sameImagePlanningContinuation(prior, original, next, 0), "original authorization must have expired")

	wrongSource := next
	wrongSource.Input.Source.EffectiveCatalogVersion = 2
	require.False(t, sameImagePlanningContinuation(prior, original, wrongSource, 2))
	wrongMember := next
	wrongMember.MemberID = "another-member"
	require.False(t, sameImagePlanningContinuation(prior, original, wrongMember, 2))
	wrongKey := next
	wrongKey.Key = "different-key"
	require.False(t, sameImagePlanningContinuation(prior, original, wrongKey, 2))
}

func TestImagePlanningContinuationRequiresOneProvenGap(t *testing.T) {
	plan := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
		{GoalID: "front", Action: "reuse"}, {GoalID: "scene", Action: "generate"},
	}}
	require.True(t, validContinuationImagePlan(plan, 2))
	require.False(t, validContinuationImagePlan(plan, 3))
	plan.Slots[0].Action = "check"
	require.False(t, validContinuationImagePlan(plan, 2))
	plan.Slots[0].Action = "generate"
	require.False(t, validContinuationImagePlan(plan, 2))
}

func TestStaleImagePlanningContinuationDoesNotAuthorizeVision(t *testing.T) {
	prior := &imageagent.ProductImageTrialScope{PriorPlanningTaskID: "previous-task"}
	continuation := aiworkbench.AutonomousImageConsent{UseAvailablePoints: true, ReusePriorPlanning: true}
	ordinary := aiworkbench.AutonomousImageConsent{UseAvailablePoints: true}
	require.True(t, matchesImagePlanningAuthorization(continuation, prior))
	require.False(t, matchesImagePlanningAuthorization(continuation, nil))
	require.False(t, matchesImagePlanningAuthorization(continuation, &imageagent.ProductImageTrialScope{}))
	require.False(t, matchesImagePlanningAuthorization(ordinary, prior))
	require.True(t, matchesImagePlanningAuthorization(ordinary, nil))
}

func TestDeliveryTrialCannotChangeReuseOnlyAuthorization(t *testing.T) {
	reuse := &imageagent.ProductImageTrialScope{TaskKey: "fixed", ExistingFill: &imageagent.ProductImageExistingFill{}}
	input := deliveryRequestBody{TaskKey: "fixed", FixedTrial: true, ExistingFillOnly: true}
	require.True(t, input.matchesTrial(reuse))
	require.False(t, input.matchesTrial(nil))
	require.False(t, input.matchesTrial(&imageagent.ProductImageTrialScope{TaskKey: "fixed"}))
	require.False(t, input.matchesTrial(&imageagent.ProductImageTrialScope{TaskKey: "another", ExistingFill: reuse.ExistingFill}))
	input.ExistingFillOnly = false
	require.False(t, input.matchesTrial(reuse))
}
