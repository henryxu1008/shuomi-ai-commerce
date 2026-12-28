package imageagent

import (
	"context"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// Each frozen slot has one independent comparison version. Keys are lookup
// hints, never authority to run the model or to include a candidate.
type GalleryAlternative struct {
	RequestID string `json:"requestId"`
	ActionID  string `json:"actionId"`
}

func (g *GalleryStage) Alternative(slot string) GalleryAlternative {
	key := func(k string) string {
		return uuid.NewSHA1(uuid.NameSpaceURL, []byte("shuomi/gallery/v1/alternative/"+k+"/"+slot)).String()
	}
	return GalleryAlternative{key(g.FirstKey), key(g.FirstAction)}
}

func validGalleryParent(s *ImageSetPlan) bool {
	r := s.Regeneration
	p := s.Gallery.Redo
	if p == nil {
		return r == nil
	}
	return r != nil && r.ColorRework == nil && r.RunID == p.RunID && r.ClosedEffectsDigest == p.ResultDigest && r.ResultDigest == p.ResultDigest
}

func galleryIdentity(run Run) ExecutionIdentity {
	return ExecutionIdentity{ScopeProtocol: OrganizationScopeProtocol, TenantID: run.TenantID, UserID: run.UserID, MemberID: run.MemberID, BusinessTaskID: run.BusinessTaskID, RunID: run.ID}
}

// The approving anchor can have its own pending approval when Asset commits.
// Never permit a separate pending command on the preview or alternative.
func GalleryFirstMatches(anchor, first RunProjection) bool {
	a := anchor.Plan.Set
	return a != nil && a.Gallery != nil && a.Gallery.Redo == nil && a.Gallery.Preview != nil && len(a.Gallery.Shots) > 1 &&
		matchesPreview(first, a.Gallery, galleryIdentity(anchor.Run), a.Source, a.Route)
}

func matchesRedoParent(parent RunProjection, g *GalleryStage, id ExecutionIdentity, source ImageSourceBinding, route *ImageRouteSelection, approving bool) bool {
	p := g.Redo
	r, s := parent.Run, parent.Plan.Set
	if p == nil || s == nil || s.Gallery == nil || s.Regeneration != nil || r.ID != p.RunID || r.Status != RunStatusAwaitingFinalApproval ||
		r.TenantID != id.TenantID || r.UserID != id.UserID || r.MemberID != id.MemberID || r.BusinessTaskID != source.OperationID ||
		(!approving && parent.PendingCommand != nil) || !reflect.DeepEqual(s.Route, route) || r.ImageAdmission == nil ||
		r.ImageAdmission.Command.ConfirmActionID != s.Gallery.action() || !SameImageSetRegenerationContext(s.Source, source, s.Target, s.Target) {
		return false
	}
	original := *g
	original.Redo = nil
	if !reflect.DeepEqual(s.Gallery, &original) {
		return false
	}
	digest, err := ImageSetCandidateResultDigest(parent)
	if err != nil || digest != p.ResultDigest {
		return false
	}
	plan, err := ImageSetPlanDigest(parent.Plan)
	if err != nil || plan != p.PlanDigest || parent.Plan.Revision != p.PlanRevision {
		return false
	}
	for _, slot := range parent.Slots {
		if slot.Slot.Status != SlotStatusAccepted || len(slot.Candidates) != 1 {
			return false
		}
	}
	return slices.ContainsFunc(parent.Slots, func(slot SlotProjection) bool {
		return slot.Slot.ID == p.SlotID && slot.Attempt == p.Attempt && slot.Candidates[0].AssetID == p.AssetID
	})
}

func sameGallerySlot(parent, child Plan) bool {
	if len(child.Slots) != 1 || child.Slots[0].Recipe == nil {
		return false
	}
	one := child.Slots[0]
	return slices.ContainsFunc(parent.Slots, func(slot Slot) bool {
		return slot.ID == one.ID && slot.Brief == one.Brief && slot.Recipe != nil && one.Recipe.Purpose == slot.Recipe.Purpose &&
			reflect.DeepEqual(slot.Recipe.References, one.Recipe.References)
	})
}

func (s *Service) checkAlternative(ctx context.Context, id ExecutionIdentity, p RunProjection) error {
	set := p.Plan.Set
	g := set.Gallery
	if g == nil || g.Redo == nil {
		return nil
	}
	parent, err := s.repository.GetProjection(ctx, RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: g.Redo.RunID})
	if err != nil {
		return err
	}
	if !matchesRedoParent(parent, g, id, set.Source, set.Route, false) || !sameGallerySlot(parent.Plan, p.Plan) {
		return ErrRevisionConflict
	}
	if err = s.checkGalleryGroup(ctx, id, parent); err != nil {
		return err
	}
	scope := agent.Scope{OrganizationID: id.TenantID, ActorID: id.UserID}
	before, err := s.imageSets.Configuration.LoadImageConfiguration(ctx, scope, parent.Plan.Set.Configuration)
	if err != nil {
		return err
	}
	after, err := s.imageSets.Configuration.LoadImageConfiguration(ctx, scope, set.Configuration)
	if err != nil {
		return err
	}
	if before.Ref() != parent.Plan.Set.Configuration || after.Ref() != set.Configuration || before.Template != after.Template {
		return ErrRevisionConflict
	}
	original, err := s.identityForRun(id, parent.Run)
	if err != nil {
		return err
	}
	return s.imageSets.Contexts.RevalidateImageSet(ctx, original, parent)
}

func GalleryAlternativeMatches(parent, child RunProjection, slot string) bool {
	c := child.Plan.Set
	if c == nil || c.Gallery == nil || c.Gallery.Redo == nil || c.Gallery.Redo.SlotID != slot || !validGalleryParent(c) ||
		child.PendingCommand != nil || child.Run.Status != RunStatusAwaitingFinalApproval || child.Run.ImageAdmission == nil ||
		child.Run.ImageAdmission.Command.ConfirmActionID != c.Gallery.action() || !sameGallerySlot(parent.Plan, child.Plan) ||
		!matchesRedoParent(parent, c.Gallery, galleryIdentity(child.Run), c.Source, c.Route, true) {
		return false
	}
	_, err := ImageSetCandidateResultDigest(child)
	return err == nil
}

// A closed image task can legitimately contain rejected slots. The Chat
// selection and comparison flow is narrower: require a complete set.
func CompleteGalleryStage(p RunProjection) bool {
	return p.Run.Status == RunStatusAwaitingFinalApproval && GalleryStageHasCompleteResults(p)
}

// GalleryStageHasCompleteResults also lets the approval reader check the
// original evidence after completion. New selections still require CompleteGalleryStage.
func GalleryStageHasCompleteResults(p RunProjection) bool {
	if p.Plan.Set == nil || p.Plan.Set.Gallery == nil || p.Plan.Set.Gallery.Redo != nil ||
		(p.Run.Status != RunStatusAwaitingFinalApproval && p.Run.Status != RunStatusCompleted) ||
		p.PendingCommand != nil || p.Run.ImageAdmission == nil || p.Run.ImageAdmission.Command.ConfirmActionID != p.Plan.Set.Gallery.action() {
		return false
	}
	if _, err := ImageSetCandidateResultDigest(p); err != nil {
		return false
	}
	shots, key := p.Plan.Set.Gallery.selection()
	return len(shots) > 0 && p.Plan.IdempotencyKey == key && slices.EqualFunc(shots, p.Slots, func(s ImageSetSlotOriginal, slot SlotProjection) bool {
		return s.TaskID == slot.Slot.ID && slot.Slot.Status == SlotStatusAccepted && len(slot.Candidates) == 1
	})
}
func (s *Service) checkGalleryGroup(ctx context.Context, id ExecutionIdentity, parent RunProjection) error {
	if !CompleteGalleryStage(parent) {
		return ErrRevisionConflict
	}
	g := parent.Plan.Set.Gallery
	if len(g.Shots) == 1 || g.Preview != nil {
		return nil
	} // The normal preview guard separately verifies the first image.
	restID := imageSetRunID(id, PrepareImageSetInput{ContextKind: ImageSourceListing, ContextID: parent.Run.BusinessTaskID, RequestID: GalleryNext(g.FirstKey)})
	rest, err := s.repository.GetProjection(ctx, RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: restID})
	if err != nil || rest.Run.ID != restID || !CompleteGalleryStage(rest) || !GalleryFirstMatches(rest, parent) {
		return ErrRevisionConflict
	}
	sibling, err := s.identityForRun(id, rest.Run)
	if err != nil {
		return err
	}
	return s.imageSets.Contexts.RevalidateImageSet(ctx, sibling, rest)
}
