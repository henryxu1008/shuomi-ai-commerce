package temporal

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
	sdkactivity "go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

func TestGRSaiSlotContinuesOriginalLookupAfterShortWait(t *testing.T) {
	for _, tc := range []struct {
		name        string
		firstResult EffectRecoveryOutcome
		wantReads   int
		wantStatus  imageagent.SlotStatus
		cancel      bool
	}{
		{"slow success", EffectRecoveryOutcomeProviderPending, 2, imageagent.SlotStatusAccepted, false},
		{"no accepted task", EffectRecoveryOutcomeProviderUnknown, 1, imageagent.SlotStatusBlocked, false},
		{"still running at deadline", EffectRecoveryOutcomeProviderPending, 4, imageagent.SlotStatusBlocked, false},
		{"cancelled while waiting", EffectRecoveryOutcomeProviderPending, 1, imageagent.SlotStatusBlocked, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			env.SetStartWorkflowOptions(client.StartWorkflowOptions{TaskQueue: OrganizationTaskQueue})
			env.RegisterWorkflow(ImageSlotWorkflowV3)
			start := time.Date(2026, 12, 3, 11, 18, 0, 0, time.UTC)
			env.SetStartTime(start)
			if tc.cancel {
				env.RegisterDelayedCallback(env.CancelWorkflow, 5*time.Second)
			}
			identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, RunID: "run-slow", TenantID: "tenant-a", UserID: "user-a", MemberID: "member-user-a", BusinessTaskID: "task-1"}
			slot := imageagent.Slot{ID: "scene-1", Role: imageagent.SlotRoleScene, SourceAssetIDs: []string{"source-1"}, IdempotencyKey: "scene-key", Recipe: &imageagent.ImageSlotRecipe{Quote: imageagent.ImageGenerationQuote{Provider: "grsai", BillingMode: aicapability.ModelUsageOnly}}}
			sends, reads := 0, 0
			env.RegisterActivityWithOptions(func(context.Context, ExecuteSlotV3ActivityInput) (imageagent.SlotEffectV3PublishedResult, error) {
				sends++
				return imageagent.SlotEffectV3PublishedResult{}, sdktemporal.NewNonRetryableApplicationError("short result window elapsed", slotProviderOutcomeUnknownCode, nil)
			}, sdkactivity.RegisterOptions{Name: testExecuteSlotV3ActivityName})
			env.RegisterActivityWithOptions(func(_ context.Context, input EffectRecoveryWorkflowInput) (EffectRecoveryResult, error) {
				reads++
				require.Equal(t, identity, input.Identity)
				require.Equal(t, slot, input.Slot)
				require.Equal(t, int64(2), input.PlanRevision)
				require.Equal(t, 1, input.Attempt)
				require.Empty(t, input.ActionID)
				if tc.wantStatus == imageagent.SlotStatusAccepted && reads == 2 {
					return EffectRecoveryResult{
						Outcome: EffectRecoveryOutcomePublished, EffectPhase: imageagent.SlotEffectV3PublicationComplete,
						Published: imageagent.SlotEffectV3PublishedResult{SlotID: slot.ID, Attempt: 1, Candidates: []imageagent.SlotEffectV3AssetCandidate{{
							AssetID: "candidate-1", SourceAssetID: "source-1", Width: 1024, Height: 1024,
							DurableAsset: imageagent.DurableAssetIdentity{ObjectKey: fmt.Sprintf("image-agent/public/tenant-a/fc95297aa4f56781f0decb7d4bf59b1447f09b3611039b80188b1c6beb03ee6a/run-slow/2/scene-1/1/0-%s.png", v3SHA256), SHA256: v3SHA256},
						}}},
					}, nil
				}
				return EffectRecoveryResult{Outcome: tc.firstResult, EffectPhase: imageagent.SlotEffectV3ProviderUnknown}, nil
			}, sdkactivity.RegisterOptions{Name: activityRecoverEffectV3})
			env.ExecuteWorkflow(ImageSlotWorkflowV3, SlotWorkflowV3Input{
				RunID: identity.RunID, Identity: identity, PlanRevision: 2, Slot: slot, Attempt: 1,
				ImageSet:            &imageagent.ImageSetPlan{Source: imageagent.ImageSourceBinding{OwnProduct: true}},
				ExecuteActivityName: testExecuteSlotV3ActivityName, ExternalEffectFinalization: true,
			})
			require.NoError(t, env.GetWorkflowError())
			var result SlotWorkflowV3Result
			require.NoError(t, env.GetWorkflowResult(&result))
			require.Equal(t, tc.wantStatus, result.Status)
			require.Equal(t, 1, sends)
			require.Equal(t, tc.wantReads, reads)
			if tc.firstResult == EffectRecoveryOutcomeProviderUnknown {
				require.Less(t, env.Now().Sub(start), grsaiSlowLookupInterval, "missing evidence must not schedule a lookup timer")
			}
		})
	}
}
