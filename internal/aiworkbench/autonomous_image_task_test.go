package aiworkbench

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

func TestPublicImagePlanningRetryGrantKeepsOriginalConsentScope(t *testing.T) {
	digest := strings.Repeat("b", 64)
	task := BusinessTask{ID: "7d78d42a-faef-520d-b864-644dab484f39", ExecutionRequestDigest: digest,
		CreatedAt: time.Unix(1_000, 0), Scope: Scope{OrganizationID: "org", ActorID: "actor"}}
	intent := ImageTaskIntent{MemberID: "member", Autonomous: &AutonomousImageExecution{
		PlatformPlanningDefault: true, PlanningOutputVersion: aicapability.ProductImageEvidenceSchemaVersion, ExpiresUnix: 2_800}}
	grant := NewPublicImagePlanningRetryGrant(task, intent, digest, time.Unix(2_900, 0))
	require.True(t, grant.ValidFor(task, intent))
	require.EqualValues(t, 4_700, grant.ExpiresUnix)
	require.EqualValues(t, 2_800, intent.Autonomous.ExpiresUnix)
	require.EqualValues(t, 2_800, NewPublicImagePlanningRetryGrant(task, intent, digest, time.Unix(2_000, 0)).ExpiresUnix)
	other := intent
	other.MemberID = "other"
	require.False(t, grant.ValidFor(task, other))
	grant.ExpiresUnix++
	require.False(t, grant.ValidFor(task, intent))
}

func TestImagePlanningReceiptUsesFrozenOutputVersion(t *testing.T) {
	digest := strings.Repeat("a", 64)
	goals := []imageagent.ProductImageGoal{{ID: "detail", Group: "detail", Purpose: "structure"}}
	basis := imageagent.ProductImagePlanningBasis{Goals: goals, Originals: []imageagent.PlanningOriginal{{ID: "source"}}}
	task := BusinessTask{ExecutionRequestDigest: digest}
	receipt := ImagePlanningReceipt{Version: ImagePlanningReceiptVersion, InputHash: digest, IntentHash: digest,
		Basis: basis, SourceContentSHA256: []string{digest}}
	legacy := imageagent.ProductImagePlan{Version: aicapability.ProductImagePlanningSchemaVersion,
		Slots: []imageagent.PlannedImageSlot{{GoalID: "detail", Action: "pad", SourceID: "source"}}}
	raw, err := json.Marshal(legacy)
	require.NoError(t, err)
	receipt.Output = string(raw)
	oldIntent := ImageTaskIntent{Autonomous: &AutonomousImageExecution{Goals: goals}}
	evidenceIntent := ImageTaskIntent{Autonomous: &AutonomousImageExecution{Goals: goals, PlanningOutputVersion: imageagent.ProductImageEvidencePlanVersion}}
	require.True(t, receipt.ValidFor(task, oldIntent))
	require.False(t, receipt.ValidFor(task, evidenceIntent))

	legacy.Version = imageagent.ProductImageEvidencePlanVersion
	legacy.Slots[0].Coverage = []imageagent.PlanningCoverage{{SourceID: "source", Fit: "pad"}}
	legacy.Slots[0].Reason = "The whole assembly is visible; only the frame needs to be extended."
	raw, err = json.Marshal(legacy)
	require.NoError(t, err)
	receipt.Output = string(raw)
	require.True(t, receipt.ValidFor(task, evidenceIntent))
	require.False(t, receipt.ValidFor(task, oldIntent))
}

func TestImagePlanningReceiptBindsOnlyItsOwnGRSaiContinuation(t *testing.T) {
	digest := strings.Repeat("a", 64)
	task := BusinessTask{ID: "b4853f16-562b-45af-b4f1-469eac4fecc9", ExecutionRequestDigest: digest}
	other := "f42492f5-95e5-5ee7-b53b-3a981629a16e"
	require.Equal(t, "6b9ce3d4-0264-5483-a379-71fd983392c7", ImagePlanningInvocationID(task.ID))
	require.NotEqual(t, ImagePlanningInvocationID(task.ID), ImagePlanningRetryInvocationID(task.ID))
	goals := []imageagent.ProductImageGoal{{
		ID: "angle", Group: "carousel", Purpose: "product_identity",
		VisibleRequirements: map[string]imageagent.ImageVisibleRequirement{
			"angle": {Expected: "angled", Allowed: []string{"angled", "front"}},
		},
	}}
	intent := ImageTaskIntent{Autonomous: &AutonomousImageExecution{Goals: goals, PlanningOutputVersion: imageagent.ProductImageObservationPlanVersion}}
	receipt := ImagePlanningReceipt{Version: ImagePlanningReceiptVersion, InputHash: digest, IntentHash: digest,
		Basis:               imageagent.ProductImagePlanningBasis{Goals: goals, Originals: []imageagent.PlanningOriginal{{ID: "source"}}},
		SourceContentSHA256: []string{digest},
		Output:              "{" + "\"observations\":[{\"sourceId\":\"source\",\"observed\":{\"angle\":\"angled\"}}]}",
	}
	require.True(t, receipt.ValidFor(task, intent))
	receipt.InvocationID = ImagePlanningRetryInvocationID(task.ID)
	require.True(t, receipt.ValidFor(task, intent))
	receipt.InvocationID = ImagePlanningRetryInvocationID(other)
	require.False(t, receipt.ValidFor(task, intent))
}
