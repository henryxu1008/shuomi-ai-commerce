package httpapi

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestMixedImageReviewRecoversTheOlderApprovalBeforeAFileExists(t *testing.T) {
	original := workstore.MixedImageReview{Revision: 1, FileActionID: "same-file",
		Approval: &asset.ImageSetCommand{ActionID: "same-approval", SelectionDigest: "original-digest",
			Choices: []asset.ImageSetChoice{{Kind: "generated", AssetID: "candidate"}}}}
	alternate := *original.Approval
	alternate.Choices = []asset.ImageSetChoice{{Kind: "generated", AssetID: "candidate", Presentation: asset.ImagePresentation{Group: "detail", Order: 2}}}
	alternate.SelectionDigest = "another-digest"
	latest := workstore.MixedImageReview{Revision: 2, FileActionID: original.FileActionID, Approval: &alternate}
	commit := asset.ApprovalCommit{ActionID: "same-approval", Assets: []asset.ApprovedAsset{{ID: "saved"}},
		ImageSet: &asset.ImageSetSelection{Digest: original.Approval.SelectionDigest, RequestDigest: asset.ImageSetRequestDigest(*original.Approval)}}
	winner, err := mixedImageApprovalWinner(latest, commit, func(before int64) (workstore.MixedImageReview, error) {
		require.EqualValues(t, 2, before)
		return original, nil
	})
	require.NoError(t, err)
	require.Equal(t, original, winner)
	commit.ImageSet.RequestDigest = asset.ImageSetRequestDigest(alternate)
	_, err = mixedImageApprovalWinner(latest, commit, func(int64) (workstore.MixedImageReview, error) { return original, nil })
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
}

func TestAutonomousGenerationRejectsReferenceBytesChangedAfterPlanning(t *testing.T) {
	proposal := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
		{GoalID: "keep", Action: "reuse", SourceID: "first"},
		{GoalID: "missing", Action: "generate", Composition: "show the item", References: []string{"last", "first"}},
	}}
	generation := imageagent.Plan{Slots: []imageagent.Slot{{ID: "missing", SourceAssetIDs: []string{"last", "first"},
		Recipe: &imageagent.ImageSlotRecipe{Composition: "show the item", References: []imageagent.ImageSourceObservation{
			{AssetID: "last", SHA256: "hash-last"}, {AssetID: "first", SHA256: "hash-first"},
		}}}}}
	hashes := map[string]string{"first": "hash-first", "last": "hash-last"}
	require.NoError(t, matchAutonomousMissingImages(proposal, generation, hashes))
	hashes["last"] = "changed-since-vision"
	require.ErrorIs(t, matchAutonomousMissingImages(proposal, generation, hashes), imageagent.ErrRevisionConflict)
	generation.Slots = append(generation.Slots, imageagent.Slot{ID: "keep"})
	require.ErrorIs(t, matchAutonomousMissingImages(proposal, generation, hashes), imageagent.ErrRevisionConflict)
}

type testImageRetryConfiguration struct {
	imageMemberConfigurationReader
	mode     agentconfig.ExecutionModeRecord
	template agentconfig.Template
}

func (c *testImageRetryConfiguration) ReadExecutionMode(context.Context, agent.ExecutionIdentity, agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error) {
	return c.mode, nil
}

func (c *testImageRetryConfiguration) ReadTemplate(context.Context, agent.Scope, string, string, uint64) (agentconfig.Template, error) {
	return c.template, nil
}

func TestImagePlanningContinuationRequiresSameExecutionModeAndActiveStyle(t *testing.T) {
	ref := agentconfig.TemplateRef{TemplateID: "0aa2f89e-1261-4db0-9221-c522a4893dc0", Revision: "7"}
	current := &testImageRetryConfiguration{
		mode: agentconfig.ExecutionModeRecord{Mode: agent.ModeFullAccess, Revision: "1"},
		template: agentconfig.Template{
			TemplateID: ref.TemplateID, AgentID: agentconfig.ImageAgentID, Lifecycle: "ACTIVE", Revision: "8", Version: "7",
			TemplateInput: agentconfig.TemplateInput{TargetPlatform: "product", Image: &agentconfig.SetTemplate{
				Schema: agentconfig.ImageConfigurationSchema, Mode: "standard", Background: "warm lighting", Language: "en",
				Carousel: []agentconfig.ContentTask{{ID: "cover", Purpose: "product_identity"}},
			}},
		},
	}
	style, err := imageagent.FreezeProductImageStyle(ref, current.template)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "tenant", ActorID: "actor"}
	intent := aiworkbench.ImageTaskIntent{MemberID: "member", Style: &style, Autonomous: &aiworkbench.AutonomousImageExecution{ModeRevision: "1"}}
	r := &autonomousImageRuntime{app: &fullImageApplication{memberConfiguration: current}}
	require.NoError(t, r.checkPlanningRetryConfiguration(t.Context(), scope, intent))
	current.mode.Revision = "2"
	require.ErrorIs(t, r.checkPlanningRetryConfiguration(t.Context(), scope, intent), aiworkbench.ErrUnavailable)
	current.mode.Revision = "1"
	current.template.Lifecycle = "ARCHIVED"
	require.ErrorIs(t, r.checkPlanningRetryConfiguration(t.Context(), scope, intent), aiworkbench.ErrUnavailable)
}
