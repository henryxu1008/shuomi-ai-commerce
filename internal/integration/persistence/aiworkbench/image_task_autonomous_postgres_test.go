//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestAutonomousImageTaskKeepsOriginalPlanningAndPrivateReviewAcrossRefresh(t *testing.T) {
	ctx := t.Context()
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "member-owner"}
	source := asset.SourceSelectionRequest{ContextKind: "supply", ItemID: uuid.NewString(),
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	input := aiworkbench.ImageTaskInput{Source: source, Basis: asset.DeliveryReuseOriginals, Count: 2,
		Consent: &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 13_000_000}}
	goals := []imageagent.ProductImageGoal{{ID: "front", Group: "carousel", Purpose: "product_identity"},
		{ID: "detail", Group: "detail", Purpose: "detail_closeup"}}
	sha := strings.Repeat("a", 64)
	key := uuid.NewString()
	task, _, err := store.CreateImageTask(ctx, scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return aiworkbench.ImageTaskIntent{Key: key, Version: aiworkbench.AutonomousImageTaskIntentVersion,
			MemberID: "member", ProductKey: "product", Input: input, Style: &imageagent.ProductImageStyle{
				Template: agentconfig.TemplateRef{TemplateID: uuid.NewString(), Revision: "1"}, TemplateDigest: sha, Background: "white"},
			Plan: asset.DeliveryReusePlan{Requested: 2, Slots: []asset.DeliverySlot{}},
			Autonomous: &aiworkbench.AutonomousImageExecution{GenerationKey: uuid.NewString(), Goals: goals, ProfileDigest: sha, ModeRevision: "0", ExpiresUnix: time.Now().Add(time.Hour).Unix(),
				Route: imageagent.ImageRouteSelection{BindingID: "qualified", RevisionID: sha}}}, nil
	})
	require.NoError(t, err)
	raw, err := json.Marshal(imageagent.ProductImagePlan{Version: aicapability.ProductImagePlanningSchemaVersion,
		Slots: []imageagent.PlannedImageSlot{{GoalID: "front", Action: "reuse", SourceID: "source-1"}, {GoalID: "detail", Action: "check", Reason: "缺少结构证据"}}})
	require.NoError(t, err)
	receipt := aiworkbench.ImagePlanningReceipt{Version: aiworkbench.ImagePlanningReceiptVersion, InputHash: sha,
		IntentHash: task.ExecutionRequestDigest, Output: string(raw), SourceContentSHA256: []string{sha},
		Basis: imageagent.ProductImagePlanningBasis{Goals: goals, Originals: []imageagent.PlanningOriginal{{ID: "source-1"}}}}
	require.NoError(t, store.BindImagePlanningReceipt(ctx, task, receipt))
	require.NoError(t, store.BindImagePlanningReceipt(ctx, task, receipt))
	got, err := store.ReadImagePlanningReceipt(ctx, task)
	require.NoError(t, err)
	require.Equal(t, receipt, got)
	changed := got
	changed.InputHash = strings.Repeat("b", 64)
	require.ErrorIs(t, store.BindImagePlanningReceipt(ctx, task, changed), aiworkbench.ErrIdempotencyConflict)

	review := MixedImageReview{FileActionID: uuid.NewString(), Partial: true,
		Selection: asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
			Slots: []asset.DeliverySlot{{Material: asset.DeliveryMaterial{SourceID: "source-1"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}}}},
		Files: []asset.DeliveryFile{{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500}}}
	original, err := store.BindMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	review.FileActionID = uuid.NewString()
	replayed, err := store.BindMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, original, replayed)
	require.NoError(t, store.FinishTaskAction(ctx, scope, original.ActionKey, aiworkbench.TaskActionFailed, "REVISION_MISMATCH"))
	stale, err := store.ReadMixedImageReview(ctx, task)
	require.NoError(t, err)
	require.True(t, stale.Stale)
	review.ActionKey, review.FileActionID = stale.ActionKey, stale.FileActionID
	review.Files[0].PreviewDigest = changed.InputHash
	refreshed, err := store.BindMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, stale.FileActionID, refreshed.FileActionID)
	require.EqualValues(t, 2, refreshed.Revision)
	require.False(t, refreshed.Stale)
	history, err := store.ReadMixedImageReviewBefore(ctx, task, refreshed.Revision)
	require.NoError(t, err)
	require.Equal(t, original.ActionKey, history.ActionKey)
	require.Equal(t, sha, history.Files[0].PreviewDigest)

	// A partial review does not establish that all originals fit the task.
	wanted, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	require.NoError(t, err)
	_, err = store.LastReviewedOriginalImageTask(ctx, scope, wanted)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)

	wanted.Key = uuid.NewString()
	full, _, err := store.CreateImageTask(ctx, scope, wanted.Key, wanted.MemberID, wanted.Input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return wanted, nil
	})
	require.NoError(t, err)
	_, err = store.BindMixedImageReview(ctx, full, MixedImageReview{
		FileActionID: uuid.NewString(),
		Selection: asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
			Slots: []asset.DeliverySlot{
				{Material: asset.DeliveryMaterial{SourceID: "source-1"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
				{Material: asset.DeliveryMaterial{SourceID: "source-2"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
			}},
		Files: []asset.DeliveryFile{
			{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500},
			{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500},
		},
	})
	require.NoError(t, err)
	reusable, err := store.LastReviewedOriginalImageTask(ctx, scope, wanted)
	require.NoError(t, err)
	require.Equal(t, full.ID, reusable.ID)

	changedTarget := wanted
	changedTarget.Input.Consent = &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 20_000_000, Brief: "改为室内使用场景"}
	_, err = store.LastReviewedOriginalImageTask(ctx, scope, changedTarget)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	changedTarget = wanted
	changedTarget.MemberID = "another-member"
	_, err = store.LastReviewedOriginalImageTask(ctx, scope, changedTarget)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
}
func TestBalanceImageTaskReplayKeepsTheFirstCeiling(t *testing.T) {
	store, err := New(workbenchDB(t))
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	source := asset.SourceSelectionRequest{ContextKind: "own_product", ItemID: uuid.NewString(),
		OriginalPublicationID: "synthetic", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	input := aiworkbench.ImageTaskInput{Source: source, Basis: asset.DeliveryReuseOriginals, Count: 1,
		Consent: &aiworkbench.AutonomousImageConsent{UseAvailablePoints: true}}
	key := uuid.NewString()
	sha := strings.Repeat("a", 64)
	bound := aiworkbench.ImageTaskIntent{Key: key, Version: aiworkbench.AutonomousImageTaskIntentVersion,
		MemberID: "member", ProductKey: "product", Input: input,
		Plan: asset.DeliveryReusePlan{Requested: 1, Slots: []asset.DeliverySlot{}},
		Autonomous: &aiworkbench.AutonomousImageExecution{
			PlatformPlanningDefault: true, PlanningOutputVersion: imageagent.ProductImageEvidencePlanVersion, AvailablePointCeiling: 2_000_000, GenerationKey: uuid.NewString(), Goals: imageagent.FlexibleImageGoals(1),
			ProfileDigest: sha, ModeRevision: "0", ExpiresUnix: time.Now().Add(time.Hour).Unix(),
			Route: imageagent.ImageRouteSelection{BindingID: "qualified", RevisionID: sha}}}
	first, replay, err := store.CreateImageTask(t.Context(), scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return bound, nil
	})
	require.NoError(t, err)
	require.False(t, replay)
	second, replay, err := store.CreateImageTask(t.Context(), scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		t.Fatal("an existing public task must not recheck model availability, price, or snapshot the wallet again")
		return bound, nil
	})
	require.NoError(t, err)
	require.True(t, replay)
	require.Equal(t, first.ID, second.ID)
	decoded, _, err := aiworkbench.DecodeImageTaskIntent(second.ExecutionRequest)
	require.NoError(t, err)
	require.EqualValues(t, 2_000_000, decoded.AuthorizedImageMicropoints())
	require.Zero(t, decoded.Input.Consent.MaximumMicropoints)
	_, err = store.ReadPublicImagePlanningRetryGrant(t.Context(), first)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	grant, err := store.AuthorizePublicImagePlanningRetry(t.Context(), first, sha)
	require.NoError(t, err)
	require.Equal(t, decoded.Autonomous.ExpiresUnix, grant.ExpiresUnix)
	repeated, err := store.AuthorizePublicImagePlanningRetry(t.Context(), first, sha)
	require.NoError(t, err)
	require.Equal(t, grant, repeated)
	_, err = store.AuthorizePublicImagePlanningRetry(t.Context(), first, strings.Repeat("b", 64))
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
	other := first
	other.Scope.ActorID = "other-actor"
	_, err = store.ReadPublicImagePlanningRetryGrant(t.Context(), other)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	changed := input
	changed.Consent = &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 5_000_000}
	_, _, err = store.CreateImageTask(t.Context(), scope, key, "member", changed, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		t.Fatal("different authorization with the same task key must conflict")
		return bound, nil
	})
	require.ErrorIs(t, err, aiworkbench.ErrIdempotencyConflict)
}
