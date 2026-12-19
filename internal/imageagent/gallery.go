package imageagent

import (
	"context"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// The entire shot list is fixed before the first generation. The second
// confirmation additionally covers the exact preview, including its attempt.
type GalleryStage struct {
	Expansion        *GalleryExpansion      `json:"expansion,omitempty"`
	ConversationID   string                 `json:"conversationId"`
	MessageID        string                 `json:"messageId"`
	FirstKey         string                 `json:"firstKey"`
	FirstAction      string                 `json:"firstAction"`
	Shots            []ImageSetSlotOriginal `json:"shots"`
	Preview          *GalleryPreview        `json:"preview,omitempty"`
	Redo             *GalleryPreview        `json:"redo,omitempty"`
	StoryboardDigest string                 `json:"storyboardDigest,omitempty"`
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
	if g.Redo != nil {
		return g.Alternative(g.Redo.SlotID).ActionID
	}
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
	if g.Expansion != nil {
		e := *g.Expansion
		e.Frames = slices.Clone(e.Frames)
		copy.Expansion = &e
	}
	copy.Shots = slices.Clone(g.Shots)
	if g.Redo != nil {
		p := *g.Redo
		copy.Redo = &p
	}
	if g.Preview != nil {
		p := *g.Preview
		copy.Preview = &p
	}
	return &copy
}

func (g *GalleryStage) valid(input PrepareImageSetInput) bool {
	if input.ContextKind != ImageSourceListing || input.Target.Platform != "product" ||
		input.autonomous != nil || input.Method != nil || input.Template == nil || input.Text == nil || input.Text.Mode != "none" || input.Route == nil ||
		(g.Redo == nil) != (input.RegenerateFromRunID == "") || g.Redo != nil && input.RegenerateFromRunID != g.Redo.RunID || input.ColorRework != nil || input.ApplyReceiptID != "" || input.ColorImages != nil || input.PerSlot == nil || input.PerSlot.ColorOption != "" {
		return false
	}
	selected, key := g.selection()
	return key == input.RequestID && len(selected) > 0 && reflect.DeepEqual(input.PerSlot.Selections, selected) &&
		slices.EqualFunc(selected, input.SelectedTaskIDs, func(shot ImageSetSlotOriginal, id string) bool { return shot.TaskID == id })
}

func (g *GalleryStage) selection() ([]ImageSetSlotOriginal, string) {
	if !agentconfig.UUID(g.ConversationID) || !agentconfig.UUID(g.MessageID) ||
		!agentconfig.UUID(g.FirstKey) || !agentconfig.UUID(g.FirstAction) || g.FirstKey == g.FirstAction ||
		g.StoryboardDigest != "" && (!agentconfig.ImageDigest(g.StoryboardDigest) || g.Expansion != nil || g.Redo != nil) ||
		len(g.Shots) == 0 || !(&ImageSetSlotReferences{Selections: g.Shots}).valid() {
		return nil, ""
	}
	if g.Expansion != nil {
		if _, _, ok := g.Expansion.tasks(g.Shots); !ok {
			return nil, ""
		}
	} else {
		gallery := agentconfig.GalleryInput().Image
		roles := append(gallery.Carousel, gallery.Detail...)
		for _, shot := range g.Shots {
			i := slices.IndexFunc(roles, func(task agentconfig.ContentTask) bool { return task.ID == shot.TaskID })
			if i < 0 || shot.OriginalID == "" || shot.OriginalIDs != nil || shot.Color != "" {
				return nil, ""
			}
			roles = roles[i+1:]
		}
	}
	if p := g.Redo; p != nil {
		for i, shot := range g.Shots {
			if shot.TaskID == p.SlotID && (i == 0) == (g.Preview == nil) && agentconfig.UUID(p.RunID) && p.PlanRevision > 0 && agentconfig.ImageDigest(p.PlanDigest) && agentconfig.ImageDigest(p.ResultDigest) && p.Attempt > 0 && p.AssetID != "" {
				return g.Shots[i : i+1], g.Alternative(p.SlotID).RequestID
			}
		}
		return nil, ""
	}
	if g.Preview != nil {
		return g.Shots[1:], GalleryNext(g.FirstKey)
	}
	return g.Shots[:1], g.FirstKey
}

// A worker checks its own slot. The complete plan must match the whole stage
// in order, with one policy throughout. Frozen older recipes stay unchanged.
func validGalleryMarks(plan Plan, single bool) bool {
	if (plan.Set == nil || plan.Set.Gallery == nil || plan.Set.Gallery.Expansion == nil) && !slices.ContainsFunc(plan.Slots, func(slot Slot) bool {
		return slot.Recipe != nil && slot.Recipe.PromptVersion == galleryMarksPromptV1
	}) {
		return true
	}
	set := plan.Set
	if set.Gallery == nil || set.Text.Mode != "none" || set.Method != nil || set.Autonomous != nil ||
		!validGalleryParent(set) || set.ColorImages != nil || !set.PerSlotReferences ||
		set.Source.ContextKind != ImageSourceListing || set.Source.ApplyReceiptID != "" || set.Target.Platform != "product" {
		return false
	}
	shots, key := set.Gallery.selection()
	if len(shots) == 0 || !single && key != plan.IdempotencyKey {
		return false
	}
	if p := set.Gallery.Preview; p != nil && (p.SlotID != set.Gallery.Shots[0].TaskID ||
		!agentconfig.UUID(p.RunID) || p.PlanRevision <= 0 || p.Attempt <= 0 || p.AssetID == "" ||
		!agentconfig.ImageDigest(p.PlanDigest) || !agentconfig.ImageDigest(p.ResultDigest)) {
		return false
	}
	if single {
		i := slices.IndexFunc(shots, func(shot ImageSetSlotOriginal) bool { return shot.TaskID == plan.Slots[0].ID })
		if i < 0 {
			return false
		}
		shots = shots[i : i+1]
	}
	var expanded []agentconfig.ContentTask
	if e := set.Gallery.Expansion; e != nil {
		carousel, detail, ok := e.tasks(set.Gallery.Shots)
		if !ok {
			return false
		}
		expanded = append(carousel, detail...)
	}
	return slices.EqualFunc(shots, plan.Slots, func(shot ImageSetSlotOriginal, slot Slot) bool {
		r := slot.Recipe
		purpose := slot.ID
		if expanded != nil {
			idx := slices.IndexFunc(expanded, func(t agentconfig.ContentTask) bool { return t.ID == slot.ID })
			if idx < 0 || expanded[idx].Brief != slot.Brief {
				return false
			}
			purpose = expanded[idx].Purpose
		}
		return r != nil && r.PromptVersion == galleryMarksPromptV1 && r.Quote.UsesProviderUsage() &&
			r.Purpose == purpose && slot.ID == shot.TaskID && len(slot.SourceAssetIDs) == 1 && slot.SourceAssetIDs[0] == shot.OriginalID
	})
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
	original.Redo = nil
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
