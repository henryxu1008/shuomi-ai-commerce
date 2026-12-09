package temporal

import (
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	grsaiSlowLookupInterval = 15 * time.Second
	grsaiSlowLookupLimit    = 4
)

func isGRSaiImageSetSlot(set *imageagent.ImageSetPlan, slot imageagent.Slot) bool {
	return set != nil && set.Source.OwnProduct && slot.Recipe != nil &&
		slot.Recipe.Quote.Provider == "grsai" && slot.Recipe.Quote.UsesAsyncProductImage()
}

func canPublishExistingSlot(phase imageagent.SlotEffectV3Phase) bool {
	switch phase {
	case imageagent.SlotEffectV3StagingPrepared, imageagent.SlotEffectV3ArtifactStaged,
		imageagent.SlotEffectV3PublicationClaimed, imageagent.SlotEffectV3PublicationComplete:
		return true
	default:
		return false
	}
}

func continueGRSaiSlotLookup(ctx workflow.Context, input SlotWorkflowV3Input) (imageagent.SlotEffectV3PublishedResult, bool) {
	deadline := workflow.Now(ctx).Add(time.Minute)
	if !input.LifecycleDeadlineAt.IsZero() && input.LifecycleDeadlineAt.Before(deadline) {
		deadline = input.LifecycleDeadlineAt
	}
	lookup := EffectRecoveryWorkflowInput{
		RunID: input.RunID, Identity: input.Identity, PlanRevision: input.PlanRevision,
		Slot: input.Slot, Attempt: input.Attempt, AssetCatalog: input.AssetCatalog,
		ImageSet: input.ImageSet, TargetPlatform: input.TargetPlatform, ImagePolicyContext: input.ImagePolicyContext,
		ProviderLookupDeadline: deadline,
	}
	for attempt := 0; attempt < grsaiSlowLookupLimit; attempt++ {
		remaining := deadline.Sub(workflow.Now(ctx))
		if remaining <= 0 {
			break
		}
		lookupCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: remaining, ScheduleToCloseTimeout: remaining,
			HeartbeatTimeout: externalEffectHeartbeatTimeout, WaitForCancellation: true,
			RetryPolicy: &sdktemporal.RetryPolicy{MaximumAttempts: 1},
		})
		var result EffectRecoveryResult
		err := workflow.ExecuteActivity(lookupCtx, activityRecoverEffectV3, lookup).Get(lookupCtx, &result)
		if err != nil {
			break
		}
		if result.Outcome == EffectRecoveryOutcomePublished && result.EffectPhase == imageagent.SlotEffectV3PublicationComplete {
			return result.Published, true
		}
		if result.Outcome != EffectRecoveryOutcomeProviderPending {
			break
		}
		if attempt+1 < grsaiSlowLookupLimit && (!workflow.Now(ctx).Add(grsaiSlowLookupInterval).Before(deadline) ||
			workflow.Sleep(ctx, grsaiSlowLookupInterval) != nil) {
			break
		}
	}
	return imageagent.SlotEffectV3PublishedResult{}, false
}
