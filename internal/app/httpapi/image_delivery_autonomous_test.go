package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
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

func TestImagePlanningChecksModeBeforeFirstSendAndRetry(t *testing.T) {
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
	require.NoError(t, r.checkPlanningConfiguration(t.Context(), scope, intent, true))
	require.NoError(t, r.checkPlanningConfiguration(t.Context(), scope, intent, false))
	current.mode.Revision = "2"
	require.ErrorIs(t, r.checkPlanningConfiguration(t.Context(), scope, intent, true), aiworkbench.ErrUnavailable)
	require.ErrorIs(t, r.checkPlanningConfiguration(t.Context(), scope, intent, false), aiworkbench.ErrUnavailable, "first planning send must respect the original mode revision even after a switch back")
	current.mode.Revision = "1"
	current.template.Lifecycle = "ARCHIVED"
	require.ErrorIs(t, r.checkPlanningConfiguration(t.Context(), scope, intent, true), aiworkbench.ErrUnavailable)
	require.NoError(t, r.checkPlanningConfiguration(t.Context(), scope, intent, false))
	intent.Autonomous.SettlementVersion = imageagent.ImageGenerationDirectSettlementV1
	require.ErrorIs(t, r.checkPlanningConfiguration(t.Context(), scope, intent, false), aiworkbench.ErrUnavailable)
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

func TestImagePlanningWaitStateDoesNotTreatLiveDispatchAsStopped(t *testing.T) {
	start := time.Date(2026, 12, 10, 17, 36, 24, 0, time.UTC)
	fact := aicapability.InvocationRecord{Outcome: aicapability.InvocationDispatched, StartedAt: start,
		TextEstimate: aicapability.TextEstimate{AllocationVersion: aicapability.ProductImageTrialAllocationV1}}
	threshold := imagePlanningContinuationLimit + imagePlanningRecoveryGrace
	require.False(t, imagePlanningWaitEnded(fact, start.Add(threshold-time.Millisecond)))
	require.True(t, imagePlanningWaitEnded(fact, start.Add(threshold)))
	fact.TextEstimate = aicapability.TextEstimate{}
	require.False(t, imagePlanningWaitEnded(fact, start.Add(threshold)))
	fact.SettlementVersion = aicapability.InvocationDirectSettlementV1
	require.False(t, imagePlanningWaitEnded(fact, start.Add(threshold-time.Millisecond)))
	require.True(t, imagePlanningWaitEnded(fact, start.Add(threshold)))
	fact.Outcome = aicapability.InvocationSucceeded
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

type publicImagePlanningTestQuotes struct {
	options []imageagent.ImageGenerationOption
	quotes  map[imageagent.ImageRouteSelection]imageagent.ImageGenerationQuote
}

func (q publicImagePlanningTestQuotes) ReadImageGenerationOptions(context.Context, imageagent.ExecutionIdentity) ([]imageagent.ImageGenerationOption, error) {
	return q.options, nil
}

func (q publicImagePlanningTestQuotes) ReadImageGenerationQuote(_ context.Context, _ imageagent.ExecutionIdentity, route *imageagent.ImageRouteSelection) (imageagent.ImageGenerationQuote, error) {
	return q.quotes[*route], nil
}

func TestPublicImagePlanningKeepsSixOriginalsAndUsesFlareForTheGap(t *testing.T) {
	openAI := imageagent.ImageRouteSelection{BindingID: routeconfig.PlatformProductImageDefaultBinding, RevisionID: "openai-price"}
	grsai := imageagent.ImageRouteSelection{BindingID: routeconfig.PlatformGRSaiProductImageBinding, RevisionID: "grsai-price"}
	conn := aicapability.ScopedCommandID("uc-", "grsai-flare-fixture", channelcredential.PlatformOwner, "admin", "flare")
	choices := []imageagent.ImageGenerationOption{{Route: &openAI, UnitVersion: aicapability.AIPointMicrounitV1}, {Route: &grsai, UnitVersion: aicapability.AIPointMicrounitV1}}
	quotes := map[imageagent.ImageRouteSelection]imageagent.ImageGenerationQuote{
		openAI: {Provider: "openai", Model: aicapability.FlareImageModel, Protocol: aicapability.FlareImageProtocol,
			RouteReference: routeconfig.PlatformProductImageRouteReference("openai")},
		grsai: {Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
			ConnectionID: conn, RouteReference: routeconfig.PlatformGRSaiProductImageRouteReference(conn), BillingMode: aicapability.ModelPlatformPoints,
			ConfiguredMaximumReferences: 3, Quality: "auto"},
	}
	runtime := autonomousImageRuntime{app: &fullImageApplication{platformDefaultEnabled: true,
		quotes: publicImagePlanningTestQuotes{options: choices, quotes: quotes}}}
	identity := imageagent.ExecutionIdentity{TenantID: "enterprise-outside-trial"}
	ordinary, err := runtime.generationRoute(t.Context(), identity, false)
	require.NoError(t, err)
	require.Equal(t, openAI, ordinary, "both generation options are eligible")
	grsaiProfile := aicapability.ModelProfile{AdapterKind: aicapability.GRSaiProductVisionAdapter}
	public, err := runtime.generationRoute(t.Context(), identity, imagePlanningUsesPlatformFlare(grsaiProfile))
	require.NoError(t, err)
	require.Equal(t, grsai, public)
	bailianProfile := aicapability.ModelProfile{AdapterPolicyVersion: aicapability.BailianProductVisionPolicy}
	require.True(t, imagePlanningUsesPlatformFlare(bailianProfile))
	choices[0], choices[1] = choices[1], choices[0]
	reversed, err := runtime.generationRoute(t.Context(), identity, true)
	require.NoError(t, err)
	require.Equal(t, public, reversed)

	var basis imageagent.ProductImagePlanningBasis
	wire := imageagent.ProductImagePlan{Version: imageagent.ProductImageEvidencePlanVersion}
	gap := imageagent.PlannedImageSlot{GoalID: "assembly", Action: "generate", Composition: "show the original frame joints", References: []string{"original-1"}}
	for i := 1; i <= 6; i++ {
		sourceID, goalID := fmt.Sprintf("original-%d", i), fmt.Sprintf("view-%d", i)
		basis.Originals = append(basis.Originals, imageagent.PlanningOriginal{ID: sourceID})
		basis.Goals = append(basis.Goals, imageagent.ProductImageGoal{ID: goalID, Group: "carousel", Purpose: "structure"})
		wire.Slots = append(wire.Slots, imageagent.PlannedImageSlot{GoalID: goalID, Action: "reuse", SourceID: sourceID, Reason: "visible original detail",
			Coverage: []imageagent.PlanningCoverage{{SourceID: sourceID, Fit: "reuse"}}})
		gap.Coverage = append(gap.Coverage, imageagent.PlanningCoverage{SourceID: sourceID, Fit: "unsuitable"})
	}
	basis.Goals = append(basis.Goals, imageagent.ProductImageGoal{ID: gap.GoalID, Group: "detail", Purpose: "structure"})
	wire.Slots = append(wire.Slots, gap)
	output, err := json.Marshal(wire)
	require.NoError(t, err)
	receipt := aiworkbench.ImagePlanningReceipt{Basis: basis, Output: string(output)}
	grsaiExecution := aiworkbench.AutonomousImageExecution{PlatformPlanningDefault: true, PlanningOutputVersion: aicapability.ProductImageEvidenceSchemaVersion}
	require.True(t, grsaiExecution.AllowsPublicPlanningRetry())
	bailianExecution := grsaiExecution
	bailianExecution.PlanningAdapterPolicy = aicapability.BailianProductVisionPolicy
	require.False(t, bailianExecution.AllowsPublicPlanningRetry())
	plan, err := receipt.DecodePlan(bailianExecution)
	require.NoError(t, err)
	require.Len(t, plan.Slots, 7)
	generated := plan.GenerationSlots()
	require.Len(t, generated, 1)
	require.Equal(t, gap.GoalID, generated[0].GoalID)
	require.NoError(t, matchAutonomousMissingImages(plan, imageagent.Plan{Slots: []imageagent.Slot{{
		ID: gap.GoalID, SourceAssetIDs: gap.References, Recipe: &imageagent.ImageSlotRecipe{Composition: gap.Composition,
			References: []imageagent.ImageSourceObservation{{AssetID: "original-1", SHA256: "original-digest"}}},
	}}}, map[string]string{"original-1": "original-digest"}))
}

func TestDirectImagePlanningSpendPreservesLivePointDenial(t *testing.T) {
	for _, example := range []struct {
		cause error
		want  aicapability.ErrorCategory
	}{
		{orgresource.ErrInsufficientBalance, aicapability.ErrorOrganizationPointBalance},
		{orgresource.ErrMemberLimitExceeded, aicapability.ErrorMemberPointLimit},
		{orgresource.ErrMemberLimitUnavailable, aicapability.ErrorMemberPointLimit},
	} {
		err := directImagePlanningSpendError(example.cause)
		require.ErrorIs(t, err, example.cause)
		require.Equal(t, example.want, aicapability.CategoryOf(err))
	}
	require.NoError(t, directImagePlanningSpendError(nil))
	require.ErrorIs(t, directImagePlanningSpendError(context.Canceled), context.Canceled)
}

func TestAutomaticPlanningQuoteKeepsBothBusinessAndRouteLimits(t *testing.T) {
	q := aicapability.TextQuote{Currency: "CNY", MaximumCostMicros: 50, MaximumTokens: 100,
		EffectiveBudget: aicapability.EffectiveTextBudget{MaximumMicropoints: 5000}}
	task := aicapability.TextTaskBudget{Currency: "CNY", CostMicros: 50, Tokens: 100, ModelCalls: 1}
	limits := aicapability.TextPurposeSpendLimits{MaximumCostMicros: 50, MaximumMicropoints: 5000}
	require.NoError(t, checkAutomaticPlanningQuote(q, task, limits, 5000))
	require.ErrorIs(t, checkAutomaticPlanningQuote(q, task, limits, 4999), asset.ErrDeliveryPointsInsufficient)
	lower := limits
	lower.MaximumMicropoints--
	require.ErrorIs(t, checkAutomaticPlanningQuote(q, task, lower, 5000), aicapability.ErrTextBudgetInsufficient)
	lower = limits
	lower.MaximumCostMicros--
	require.ErrorIs(t, checkAutomaticPlanningQuote(q, task, lower, 5000), aicapability.ErrTextBudgetInsufficient)
	task.CostMicros--
	require.ErrorIs(t, checkAutomaticPlanningQuote(q, task, limits, 5000), aicapability.ErrTextBudgetInsufficient)
}
