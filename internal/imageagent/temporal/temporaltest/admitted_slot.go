package temporaltest

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	"github.com/stretchr/testify/require"
	sdkactivity "go.temporal.io/sdk/activity"
	sdkclient "go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
)

// RunAdmittedSlot runs the first attempt of a real, already admitted image slot
// in an in-process Temporal test environment and persists its real activity result.
// Callers supply the same activity dependencies and inspect the domain projection;
// they do not own a Temporal SDK environment or create the admission themselves.
func RunAdmittedSlot(t *testing.T, ctx context.Context, activities *imagetemporal.Activities, id imageagent.ExecutionIdentity, current imageagent.RunProjection, slot imageagent.Slot) imageagent.SlotProjection {
	t.Helper()
	require.NotNil(t, current.Run.ImageAdmission)
	policy, err := current.Run.Budget.Policy()
	require.NoError(t, err)
	deadline := current.Run.ImageAdmission.Deadline
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * time.Second)
	env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{TaskQueue: imagetemporal.OrganizationTaskQueue})
	const activityName = "fixture-execute-admitted-slot"
	env.RegisterActivityWithOptions(activities.ExecuteSlotV3, sdkactivity.RegisterOptions{Name: activityName})
	env.ExecuteWorkflow(imagetemporal.ImageSlotWorkflowV3, imagetemporal.SlotWorkflowV3Input{
		ImageSet: current.Plan.Set, RunID: id.RunID, TargetPlatform: current.Run.TargetPlatform,
		Identity: id, PlanRevision: current.Plan.Revision, Slot: slot, Attempt: 1, AssetCatalog: current.AssetCatalog,
		ExecuteActivityName: activityName, ExternalEffectFinalization: true,
		BudgetAuthorization: true, BudgetPolicy: policy, DeadlineAt: deadline, LifecycleDeadlineAt: deadline,
	})
	require.NoError(t, env.GetWorkflowError())
	var result imagetemporal.SlotWorkflowV3Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, imageagent.SlotStatusAccepted, result.Status, "%+v", result)
	stored, err := activities.PersistImageSetSlotResult(ctx, imagetemporal.PersistSlotResultV3ActivityInput{
		RunID: id.RunID, Identity: id, PlanRevision: current.Plan.Revision,
		AttemptKey: imageagent.SlotAttemptKey(current.Plan.Revision, slot, 1), Result: result,
	})
	require.NoError(t, err)
	return stored
}
