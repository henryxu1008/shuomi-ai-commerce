package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

type testGalleryRunHistory struct {
	imageRunHistory
	data map[string]imageagent.RunProjection
}

func (h testGalleryRunHistory) GetPreparedImageSet(_ context.Context, kind imageagent.ImageSourceContextKind, item, key string) (imageagent.RunProjection, error) {
	p, ok := h.data[key]
	if !ok || kind != imageagent.ImageSourceListing || p.Run.BusinessTaskID != item {
		return imageagent.RunProjection{}, imageagent.ErrRunNotFound
	}
	return p, nil
}

type testGalleryCandidate map[string]asset.ApprovedAsset

func (f testGalleryCandidate) ReadImageSetCandidate(_ context.Context, _ asset.SourceSelection, bind asset.ImageSetResultBinding, choice asset.ImageSetChoice) (asset.ImageSetCandidate, error) {
	a, ok := f[choice.AssetID]
	if !ok {
		return asset.ImageSetCandidate{}, asset.ErrGalleryChanged
	}
	return asset.ImageSetCandidate{Asset: a, Result: bind}, nil
}
func sealTestGalleryRun(t *testing.T, p imageagent.RunProjection, action string) imageagent.RunProjection {
	t.Helper()
	var err error
	p.Plan.Set.QuoteDigest, err = imageagent.ImageSetQuoteDigest(p.Plan)
	require.NoError(t, err)
	plan, err := imageagent.ImageSetPlanDigest(p.Plan)
	require.NoError(t, err)
	limits := agentconfig.ImageRunLimits{UnitVersion: "ai-micropoint-v1", Images: len(p.Plan.Slots), Points: p.Plan.Set.MaxPoints, ElapsedSeconds: 60}
	start := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	p.Run.ScopeProtocol = imageagent.OrganizationScopeProtocol
	p.Run.TargetPlatform = "product"
	p.Run.StartedAt = start
	p.Run.Budget = imageagent.ImageSetBudget(limits)
	r := agentconfig.ImageRunAdmissionReceipt{ID: uuid.NewString(), AdmittedAt: start, Deadline: start.Add(time.Minute), Command: agentconfig.ImageRunAdmissionCommand{
		Scope: agent.Scope{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID}, Snapshot: p.Plan.Set.Configuration,
		MemberID: p.Run.MemberID, RunID: p.Run.ID, ConfirmActionID: action, SourceDigest: imageagent.ImageSetSourceDigest(p.Plan.Set.Source, p.Plan),
		InputDigest: p.Plan.Set.InputDigest, PlanDigest: plan, QuoteDigest: p.Plan.Set.QuoteDigest, Limits: limits,
	}}
	raw, err := json.Marshal(r)
	require.NoError(t, err)
	sum := sha256.Sum256(raw)
	r.Digest = hex.EncodeToString(sum[:])
	p.Run.ImageAdmission = &r
	require.NoError(t, imageagent.ValidateImageSetAdmission(p.Run, p.Plan))
	return p
}
func testGalleryProjection(t *testing.T, scope asset.GalleryScope, selection asset.SourceSelection, phase int, g imageagent.GalleryStage, key, action string) imageagent.RunProjection {
	t.Helper()
	id := uuid.NewString
	hash := strings.Repeat("a", 64)
	purpose := g.Shots[phase].TaskID
	group := "carousel"
	if phase == 1 {
		group = "detail"
	}
	source := g.Shots[phase].OriginalID
	slot := imageagent.Slot{ID: purpose, Role: imageagent.SlotRoleForImagePurpose(purpose), Status: imageagent.SlotStatusPending,
		IdempotencyKey: id(), SourceAssetIDs: []string{source}, Brief: "Preserve every original product detail",
		Recipe: &imageagent.ImageSlotRecipe{Purpose: purpose, Background: "white", Language: "en", Placement: imageagent.ImagePlacement{Group: group, Order: 1},
			PromptVersion: imageagent.ImageSetSchema, Prompt: "Compose only the authorized original",
			References: []imageagent.ImageSourceObservation{{AssetID: source, SHA256: hash, MediaType: "image/png", Bytes: 20, Width: 1024, Height: 1024}},
			Quote: imageagent.ImageGenerationQuote{Billing: syntheticImageBilling("gpt-image-2.5", "price", 20), Provider: "grsai",
				Model: "gpt-image-2.5", Protocol: "grsai-json-sync-v1", Resolution: "1024x1024", Quality: "auto", PriceVersion: "price", Points: 20,
				RouteReference: "route", CredentialReference: "credential", ConfigurationVersion: "config"},
		}}
	p := imageagent.RunProjection{Run: imageagent.Run{ID: id(), TenantID: scope.TenantID, UserID: scope.ActorID, MemberID: scope.MemberID,
		BusinessTaskID: selection.ItemID, Status: imageagent.RunStatusAwaitingFinalApproval},
		Plan: imageagent.Plan{Revision: 1, IdempotencyKey: key, SourceAssetIDs: []string{source}, CreatedBy: scope.ActorID,
			Set: &imageagent.ImageSetPlan{Schema: imageagent.ImageSetSchema, Text: &imageagent.ImageTextBinding{PolicyVersion: imageagent.ImageTextPolicyVersion, Mode: "none", Language: "en"},
				Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, ProductID: selection.ProductKey, OperationID: selection.ItemID,
					OriginalPublicationID: selection.OriginalPublicationID, OriginalVersion: 1, EffectiveVersion: 1, CatalogHash: "catalog-v2:" + hash},
				Target: imageagent.ImageTarget{Platform: "product"}, Configuration: agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: id(), Digest: hash},
				ConfigurationEpoch: "1", ParametersDigest: hash, InputDigest: hash, MaxPoints: 20, Gallery: &g},
			Slots: []imageagent.Slot{slot}},
		ResultDigest: strings.Repeat("b", 64)}
	slot.Status = imageagent.SlotStatusAccepted
	p.Slots = []imageagent.SlotProjection{{Slot: slot, Attempt: 1, Candidates: []imageagent.AssetCandidate{{AssetID: purpose + "-result"}}}}
	return sealTestGalleryRun(t, p, action)
}

func TestChatGalleryCandidateProofSeparatelyValidatesBothRunsAndPreviewReference(t *testing.T) {
	id := uuid.NewString
	scope := asset.GalleryScope{TenantID: "B", ActorID: "seller", MemberID: "membership", ConversationID: id(), MessageID: id()}
	selection := asset.SourceSelection{TenantID: scope.TenantID, ActorID: scope.ActorID, MemberID: scope.MemberID, ProductKey: "own-product",
		ContextKind: asset.ImageDeliverySupplySource, ItemID: id(), OriginalPublicationID: id(), OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product", OwnProduct: true}
	a, b := "https://example.invalid/scene.jpg", "https://example.invalid/details.jpg"
	originals := []string{
		collection.StableID(scope.TenantID, selection.OriginalPublicationID, "source-image", a),
		collection.StableID(scope.TenantID, selection.OriginalPublicationID, "source-image", b),
	}
	stage := imageagent.GalleryStage{ConversationID: scope.ConversationID, MessageID: scope.MessageID, FirstKey: id(), FirstAction: id(),
		Shots: []imageagent.ImageSetSlotOriginal{{TaskID: "usage_scene", OriginalID: originals[0]}, {TaskID: "detail_closeup", OriginalID: originals[1]}}}
	scene := savedScene{PlanKey: stage.FirstKey, ConfirmKey: stage.FirstAction, PublicationID: selection.OriginalPublicationID,
		Gallery: &savedGallery{ConversationID: scope.ConversationID, MessageID: scope.MessageID, RemainingKey: imageagent.GalleryNext(stage.FirstKey),
			RemainingAction: imageagent.GalleryNext(stage.FirstAction), Shots: []savedShot{{Purpose: "usage_scene", Decision: "recommend", Image: a}, {Purpose: "detail_closeup", Decision: "recommend", Image: b}}}}
	hash := strings.Repeat("a", 64)
	first := testGalleryProjection(t, scope, selection, 0, stage, stage.FirstKey, stage.FirstAction)
	next := stage
	next.Preview = &imageagent.GalleryPreview{RunID: first.Run.ID, PlanRevision: 1, PlanDigest: first.Run.ImageAdmission.Command.PlanDigest,
		ResultDigest: first.ResultDigest, SlotID: "usage_scene", Attempt: 1, AssetID: "usage_scene-result"}
	rest := testGalleryProjection(t, scope, selection, 1, next, scene.Gallery.RemainingKey, scene.Gallery.RemainingAction)
	history := testGalleryRunHistory{data: map[string]imageagent.RunProjection{stage.FirstKey: first, scene.Gallery.RemainingKey: rest}}
	candidates := testGalleryCandidate{}
	for i, p := range []imageagent.RunProjection{first, rest} {
		id := p.Slots[0].Candidates[0].AssetID
		candidates[id] = asset.ApprovedAsset{ID: id, SourceAssetID: originals[i], GenerationEvidence: &asset.GenerationEvidence{ArtifactHash: hash}}
	}
	calls := map[string]int{}
	g := chatGalleryProofs{runs: history, materials: imageapp.DeliveryMaterials{
		Candidates: candidates, RunAdmission: func(_ context.Context, s asset.SourceSelection, c asset.ImageSetCommand) error {
			require.Equal(t, selection, s)
			require.Len(t, c.Choices, 1)
			require.Equal(t, c.ApprovingResult.RunID, c.Choices[0].RunID)
			calls[c.ApprovingResult.RunID]++
			return nil
		}}}
	got, err := g.readGalleryCandidates(t.Context(), scope, &scene, selection)
	require.NoError(t, err)
	require.Equal(t, map[string]int{first.Run.ID: 1, rest.Run.ID: 1}, calls)
	require.Equal(t, first.Run.ID, got["usage_scene"].Candidate.RunID)
	require.Equal(t, rest.Run.ID, got["detail_closeup"].Candidate.RunID)
	require.Equal(t, originals[1], got["detail_closeup"].OriginalID)
	firstAsset := candidates["usage_scene-result"]
	delete(candidates, "usage_scene-result")
	originOnly, err := g.readBoundGalleryCandidates(t.Context(), scope, &scene, selection, "detail_closeup", nil)
	require.NoError(t, err)
	require.Len(t, originOnly, 1, "an origin read inspects only the requested candidate, using the first stage only as lineage")
	require.Equal(t, got["detail_closeup"], originOnly["detail_closeup"])
	require.Equal(t, map[string]int{first.Run.ID: 1, rest.Run.ID: 1}, calls, "read-only origin lookup must not invoke write admission")
	candidates["usage_scene-result"] = firstAsset
	closed := rest
	closed.Run.Status = imageagent.RunStatusCompleted
	history.data[scene.Gallery.RemainingKey] = closed
	originOnly, err = g.readBoundGalleryCandidates(t.Context(), scope, &scene, selection, "detail_closeup", nil)
	require.NoError(t, err)
	require.Empty(t, originOnly, "old private delivery does not prove the candidate remains readable under the live owner")
	history.data[scene.Gallery.RemainingKey] = rest
	wrong := rest
	wrong.Plan.Set = imageagent.CloneImageSetPlan(rest.Plan.Set)
	wrong.Plan.Set.Gallery.Preview.AssetID = "different-accepted-asset"
	history.data[scene.Gallery.RemainingKey] = sealTestGalleryRun(t, wrong, scene.Gallery.RemainingAction)
	_, err = g.readGalleryCandidates(t.Context(), scope, &scene, selection)
	require.ErrorIs(t, err, asset.ErrGalleryChanged, "an internally consistent remainder cannot change the first preview")
	history.data[scene.Gallery.RemainingKey] = rest
	foreign := candidates["detail_closeup-result"]
	foreign.SourceAssetID = originals[0]
	candidates["detail_closeup-result"] = foreign
	_, err = g.readGalleryCandidates(t.Context(), scope, &scene, selection)
	require.ErrorIs(t, err, asset.ErrGalleryChanged, "matching PNG bytes do not authorize a different original")
}
