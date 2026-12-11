package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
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

type testPlanningReceiptStore struct {
	writes    []aiworkbench.ImagePlanningReceipt
	saved     aiworkbench.ImagePlanningReceipt
	fault     error
	firstLost bool
	allLost   bool
}

func (s *testPlanningReceiptStore) BindImagePlanningReceipt(ctx context.Context, _ aiworkbench.BusinessTask, receipt aiworkbench.ImagePlanningReceipt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.writes = append(s.writes, receipt)
	if s.fault != nil {
		return s.fault
	}
	if len(s.writes) == 1 && s.firstLost {
		return aiworkbench.ErrUnavailable
	}
	s.saved = receipt
	if s.allLost {
		return aiworkbench.ErrUnavailable
	}
	return nil
}

func (s *testPlanningReceiptStore) ReadImagePlanningReceipt(ctx context.Context, _ aiworkbench.BusinessTask) (aiworkbench.ImagePlanningReceipt, error) {
	if s.saved.Output == "" {
		return aiworkbench.ImagePlanningReceipt{}, aiworkbench.ErrNotFound
	}
	return s.saved, ctx.Err()
}

func TestImagePlanningReceiptRetainsOneObservedResultAfterLostWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	want := aiworkbench.ImagePlanningReceipt{InputHash: "original-input", Output: "original-output"}
	store := &testPlanningReceiptStore{firstLost: true, allLost: true}
	require.NoError(t, persistImagePlanningReceipt(ctx, store, aiworkbench.BusinessTask{}, want))
	require.Equal(t, []aiworkbench.ImagePlanningReceipt{want, want}, store.writes)

	store = &testPlanningReceiptStore{fault: aiworkbench.ErrIdempotencyConflict}
	require.ErrorIs(t, persistImagePlanningReceipt(ctx, store, aiworkbench.BusinessTask{}, want), aiworkbench.ErrIdempotencyConflict)
	require.Len(t, store.writes, 1)
}

func TestGRSaiPlanningWaitStateDoesNotTreatLiveDispatchAsStopped(t *testing.T) {
	start := time.Date(2026, 12, 10, 17, 36, 24, 0, time.UTC)
	fact := aicapability.InvocationRecord{Outcome: aicapability.InvocationDispatched, StartedAt: start,
		TextEstimate: aicapability.TextEstimate{AllocationVersion: aicapability.ProductImageTrialAllocationV1}}
	threshold := imagePlanningContinuationLimit + imagePlanningRecoveryGrace
	require.False(t, imagePlanningWaitEnded(fact, start.Add(threshold-time.Millisecond)))
	require.True(t, imagePlanningWaitEnded(fact, start.Add(threshold)))
	fact.TextEstimate = aicapability.TextEstimate{}
	require.False(t, imagePlanningWaitEnded(fact, start.Add(threshold)))
}

func TestAutonomousReviewNamesTheUnconfirmedGoal(t *testing.T) {
	plan := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
		{GoalID: "front", Action: "reuse", SourceID: "front"},
		{GoalID: "scenario", Group: "carousel", Purpose: "usage_scene", Action: "check", Reason: "无法确认玄关原图中鞋架是否空置。"},
	}}
	slots, messages := autonomousReviewSlots(plan, imageagent.RunProjection{}, "task", nil)
	require.Len(t, slots, 1)
	require.Equal(t, []string{"第 2 张 · 核心使用场景图：无法确认玄关原图中鞋架是否空置。"}, messages)
}

func TestAutonomousReviewExplainsQueuedPointsDenial(t *testing.T) {
	plan := imageagent.ProductImagePlan{Slots: []imageagent.PlannedImageSlot{
		{GoalID: "front", Action: "reuse", SourceID: "front"},
		{GoalID: "scenario", Group: "carousel", Purpose: "usage_scene", Action: "generate"},
	}}
	run := imageagent.RunProjection{
		Run:  imageagent.Run{Status: imageagent.RunStatusBlocked},
		Plan: imageagent.Plan{Set: &imageagent.ImageSetPlan{Autonomous: &imageagent.AutonomousImageGrant{TaskID: "task"}}},
		Slots: []imageagent.SlotProjection{
			{Slot: imageagent.Slot{ID: "scenario", Status: imageagent.SlotStatusBlocked}, ErrorCode: imageagent.SlotPointsInsufficientCode},
		},
	}
	slots, messages := autonomousReviewSlots(plan, run, "task", nil)
	require.Len(t, slots, 1)
	require.Equal(t, []string{"第 2 张 · 核心使用场景图：" + imageDeliveryPointsMessage}, messages)

	_, messages = autonomousReviewSlots(plan, run, "other-task", nil)
	require.Equal(t, []string{"第 2 张 · 核心使用场景图：补图尚未达到可审核状态。"}, messages)

	run.Slots[0].ErrorCode = imageagent.SlotProviderOutcomeUnknownCode
	_, messages = autonomousReviewSlots(plan, run, "task", nil)
	require.Equal(t, []string{"第 2 张 · 核心使用场景图：补图尚未达到可审核状态。"}, messages)
}

func TestImageReviewMessageKeepsItsExistingSizeLimit(t *testing.T) {
	slot := imageagent.PlannedImageSlot{Group: "carousel", Purpose: "usage_scene", Action: "check"}
	message := imageReviewSlotMessage(3, slot, strings.Repeat("界", 169)+"边")
	require.LessOrEqual(t, len(message), 512)
	require.True(t, utf8.ValidString(message))
	require.True(t, strings.HasPrefix(message, "第 4 张 · 核心使用场景图："))
	require.True(t, strings.HasSuffix(message, "…"))
}
