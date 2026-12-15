package imageagent

import (
	"context"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"reflect"
	"slices"
)

// The entire shot list is fixed before the first generation. The second
// confirmation additionally covers the exact preview, including its attempt.
type GalleryStage struct {
	ConversationID string                 `json:"conversationId"`
	MessageID      string                 `json:"messageId"`
	FirstKey       string                 `json:"firstKey"`
	FirstAction    string                 `json:"firstAction"`
	Shots          []ImageSetSlotOriginal `json:"shots"`
	Preview        *GalleryPreview        `json:"preview,omitempty"`
}
type GalleryPreview struct {
	RunID        string `json:"runId"`
	PlanRevision int64  `json:"planRevision"`
	PlanDigest   string `json:"planDigest"`
	ResultDigest string `json:"resultDigest"`
	SlotID       string `json:"slotId"`
	Attempt      int    `json:"attempt"`
	AssetID      string `json:"assetId"`
}

func GalleryNext(key string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("shuomi/gallery/v1/remainder/"+key)).String()
}
func (g *GalleryStage) action() string {
	if g.Preview != nil {
		return GalleryNext(g.FirstAction)
	}
	return g.FirstAction
}
func (g *GalleryStage) clone() *GalleryStage {
	if g == nil {
		return nil
	}
	copy := *g
	copy.Shots = slices.Clone(g.Shots)
	if g.Preview != nil {
		p := *g.Preview
		copy.Preview = &p
	}
	return &copy
}
func (g *GalleryStage) valid(input PrepareImageSetInput) bool {
	if !agentconfig.UUID(g.FirstKey) || !agentconfig.UUID(g.FirstAction) || g.FirstKey == g.FirstAction || input.ContextKind != ImageSourceListing || input.Target.Platform != "product" ||
		input.autonomous != nil || input.Method != nil || input.Template == nil || input.Text == nil || input.Text.Mode != "none" || input.Route == nil ||
		input.RegenerateFromRunID != "" || input.ColorRework != nil || input.ApplyReceiptID != "" || input.ColorImages != nil || input.PerSlot == nil || input.PerSlot.ColorOption != "" ||
		len(g.Shots) == 0 || !(&ImageSetSlotReferences{Selections: g.Shots}).valid() {
		return false
	}
	gallery := agentconfig.GalleryInput().Image
	roles := append(gallery.Carousel, gallery.Detail...)
	for _, shot := range g.Shots {
		i := slices.IndexFunc(roles, func(task agentconfig.ContentTask) bool { return task.ID == shot.TaskID })
		if i < 0 || shot.OriginalID == "" || shot.OriginalIDs != nil || shot.Color != "" {
			return false
		}
		roles = roles[i+1:]
	}
	selected, key := g.Shots[:1], g.FirstKey
	if g.Preview != nil {
		selected, key = g.Shots[1:], GalleryNext(key)
	}
	return key == input.RequestID && len(selected) > 0 && reflect.DeepEqual(input.PerSlot.Selections, selected) &&
		slices.EqualFunc(selected, input.SelectedTaskIDs, func(shot ImageSetSlotOriginal, id string) bool { return shot.TaskID == id })
}

func (s *Service) checkGalleryPreview(ctx context.Context, identity ExecutionIdentity, g *GalleryStage, source ImageSourceBinding, route *ImageRouteSelection) error {
	if g == nil || g.Preview == nil {
		return nil
	}
	runID := imageSetRunID(identity, PrepareImageSetInput{ContextKind: source.ContextKind, ContextID: source.OperationID, RequestID: g.FirstKey})
	if runID != g.Preview.RunID {
		return ErrRevisionConflict
	}
	first, err := s.repository.GetProjection(ctx, RunScope{TenantID: identity.TenantID, OwnerUserID: identity.UserID, RunID: runID})
	if err != nil {
		return err
	}
	if !matchesPreview(first, g, identity, source, route) {
		return ErrRevisionConflict
	}
	// Catalog hashes cover the subset used in each phase. Revalidate the
	// original preview's subset too, not just the new references.
	parent, err := s.identityForRun(identity, first.Run)
	if err != nil {
		return err
	}
	return s.imageSets.Contexts.RevalidateImageSet(ctx, parent, first)
}

func matchesPreview(first RunProjection, g *GalleryStage, id ExecutionIdentity, source ImageSourceBinding, route *ImageRouteSelection) bool {
	run, set := first.Run, first.Plan.Set
	if set == nil || run.ID != g.Preview.RunID || run.TenantID != id.TenantID || run.UserID != id.UserID || run.MemberID != id.MemberID ||
		run.Status != RunStatusAwaitingFinalApproval || first.PendingCommand != nil || len(first.Slots) != 1 || run.ImageAdmission == nil ||
		run.ImageAdmission.Command.ConfirmActionID != g.FirstAction || first.Plan.IdempotencyKey != g.FirstKey || !reflect.DeepEqual(set.Route, route) {
		return false
	}
	original := *g
	original.Preview = nil
	source.CatalogHash = set.Source.CatalogHash
	if set.Source != source || !reflect.DeepEqual(set.Gallery, &original) {
		return false
	}
	slot := first.Slots[0]
	if slot.Slot.Status != SlotStatusAccepted || len(slot.Candidates) != 1 || slot.Slot.ID != g.Shots[0].TaskID || !slices.Equal(slot.Slot.SourceAssetIDs, []string{g.Shots[0].OriginalID}) {
		return false
	}
	digest, err := ImageSetCandidateResultDigest(first)
	if err != nil {
		return false
	}
	plan, err := ImageSetPlanDigest(first.Plan)
	return err == nil && *g.Preview == (GalleryPreview{run.ID, first.Plan.Revision, plan, digest, slot.Slot.ID, slot.Attempt, slot.Candidates[0].AssetID})
}
