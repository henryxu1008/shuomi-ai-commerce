package asset

import (
	"context"
	"errors"
	"image"
	"slices"
	"strings"
)

type GalleryScope struct {
	TenantID       string `json:"tenantId"`
	ActorID        string `json:"actorId"`
	MemberID       string `json:"memberId"`
	ConversationID string `json:"conversationId"`
	MessageID      string `json:"messageId"`
}

type GallerySource struct {
	Scope         GalleryScope `json:"scope"`
	ProductKey    string       `json:"productKey"`
	ItemID        string       `json:"itemId"`
	ContextID     string       `json:"sourceContextId"`
	ContextKind   string       `json:"contextKind"`
	PublicationID string       `json:"publicationId"`
	Version       uint64       `json:"version,string"`
}

type GalleryCandidate struct {
	RunID        string `json:"runId"`
	PlanRevision int64  `json:"planRevision"`
	ResultDigest string `json:"resultDigest"`
	SlotID       string `json:"slotId"`
	Attempt      int    `json:"attempt"`
	AssetID      string `json:"assetId"`
}

type GalleryInput struct {
	OriginalID string            `json:"originalId"`
	SHA256     string            `json:"sha256"`
	Candidate  *GalleryCandidate `json:"candidate,omitempty"`
	Crop       *DeliveryEdit     `json:"crop,omitempty"`
}

type GalleryBasisSlot struct {
	Role            GalleryRole   `json:"role"`
	Input           *GalleryInput `json:"input,omitempty"`
	Facts           []GalleryFact `json:"facts,omitempty"`
	LayoutTitle     string        `json:"layoutTitle,omitempty"`
	ConfirmedDetail bool          `json:"confirmedDetail,omitempty"`
}
type GalleryBasis struct {
	Source             GallerySource      `json:"source"`
	Slots              []GalleryBasisSlot `json:"slots"`
	StoryboardDigest   string             `json:"storyboardDigest,omitempty"`
	StoryboardIdentity string             `json:"storyboardIdentity,omitempty"`
	// DetailOriginals is a live, authorized read projection, never part of a
	// frozen pack. Only a deliberately picked detail becomes a frozen slot.
	DetailOriginals []GalleryDetailOriginal `json:"-"`
}

type GalleryProofs interface {
	// ResolveGallerySources proves the caller, exact saved message and source,
	// and every currently usable role from the authoritative owners.
	ResolveGallerySources(context.Context, GalleryScope) (GalleryBasis, error)
	// AuthorizeGalleryHistory rechecks current access to the saved message and
	// own product and proves the exact historical source without reading new art.
	AuthorizeGalleryHistory(context.Context, GallerySource) error
	AuthorizeGalleryRecovery(context.Context, GallerySource) error
	ReadGalleryMaterial(context.Context, GallerySource, GalleryInput) ([]byte, error)
}

type GallerySlotEdit struct {
	Role GalleryRole `json:"role"`
	Copy GalleryCopy `json:"copy"`
}
type GalleryPreviewRequest struct {
	BasisDigest    string          `json:"basisDigest"`
	ParentActionID string          `json:"parentActionId,omitempty"`
	Edit           GallerySlotEdit `json:"edit"`
}
type GalleryPreviewResult struct {
	PNG    []byte      `json:"-"`
	Digest string      `json:"digest"`
	File   GalleryFile `json:"file"`
	// PhotoFrame is rendering metadata for a fresh benefits preview only.
	// It is not part of a saved receipt, review digest, or reused PNG.
	PhotoFrame image.Rectangle `json:"-"`
}
type GalleryReviewSlot struct {
	GallerySlotEdit
	Digest string `json:"digest"`
}
type GalleryConfirmRequest struct {
	ActionID       string              `json:"actionId"`
	ParentActionID string              `json:"parentActionId,omitempty"`
	BasisDigest    string              `json:"basisDigest"`
	Slots          []GalleryReviewSlot `json:"slots"`
}
type GalleryState string

const (
	GalleryPending       GalleryState = "pending"
	GalleryReady         GalleryState = "ready"
	GalleryQuotaRejected GalleryState = "quota_rejected"
	GallerySourceChanged GalleryState = "source_changed"
	GalleryClosed        GalleryState = "closed"
)

type GalleryReceipt struct {
	ActionID           string                     `json:"actionId"`
	ParentActionID     string                     `json:"parentActionId,omitempty"`
	Revision           int64                      `json:"revision"`
	State              GalleryState               `json:"state"`
	BasisDigest        string                     `json:"basisDigest"`
	Renderer           string                     `json:"renderer"`
	FontDigest         string                     `json:"fontDigest"`
	Slots              []GalleryReviewSlot        `json:"slots"`
	Manifest           GalleryManifest            `json:"manifest"`
	StoryboardApproval *GalleryStoryboardApproval `json:"storyboardApproval,omitempty"`
}

// GalleryRecord is an immutable reviewed pack. Only State and Claimed can
// change through the dedicated Gallery CAS; legacy DeliveryRecord is untouched.
type GalleryRecord struct {
	GalleryReceipt
	Source      GallerySource `json:"source"`
	Basis       GalleryBasis  `json:"basis"`
	RequestHash string        `json:"requestHash"`
	Fingerprint string        `json:"fingerprint"`
	Claimed     bool          `json:"claimed"`
}
type GalleryRepository interface {
	ReadGalleryAction(context.Context, GalleryScope, string) (GalleryRecord, error)
	ReadGalleryHead(context.Context, GalleryScope) (GalleryRecord, error)
	BeginGallery(context.Context, GalleryRecord, int64) (GalleryRecord, error)
	ClaimGallery(context.Context, GalleryRecord) (bool, error)
	ChangeGalleryState(context.Context, GalleryRecord, GalleryState) (GalleryRecord, error)
}
type GalleryPrivateObjects interface {
	ReadGalleryArchive(context.Context, GalleryRecord) ([]byte, error)
	ReserveGalleryArchive(context.Context, GalleryRecord) error
	PublishGalleryArchive(context.Context, GalleryRecord, []byte) error
	ConfirmGalleryArchive(context.Context, GalleryRecord) error
	CloseUnstartedGalleryArchive(context.Context, GalleryRecord) error
}

type GalleryDelivery struct {
	Proofs  GalleryProofs
	Records GalleryRepository
	Objects GalleryPrivateObjects
}

func validGalleryID(s string) bool { return validDeliveryID(s) }

func (s GalleryScope) Valid() bool {
	return galleryKey(s.TenantID) && galleryKey(s.ActorID) && galleryKey(s.MemberID) && validGalleryID(s.ConversationID) && validGalleryID(s.MessageID)
}

func (s GallerySource) valid() bool {
	return s.Scope.Valid() && galleryKey(s.ProductKey) && galleryKey(s.PublicationID) && validGalleryID(s.ItemID) && validGalleryID(s.ContextID) && ValidImageDeliverySource(s.ContextKind) && s.Version > 0
}
func galleryKey(v string) bool {
	return v != "" && len(v) <= 128 && strings.TrimSpace(v) == v && !strings.ContainsAny(v, "\x00\r\n")
}

func (m GalleryInput) valid() bool {
	if !galleryKey(m.OriginalID) || !imageSetDigest(m.SHA256) {
		return false
	}
	if m.Crop != nil && (m.Candidate != nil || m.Crop.Operation != DeliveryCrop || !m.Crop.valid()) {
		return false
	}
	if c := m.Candidate; c != nil {
		return validGalleryID(c.RunID) && c.PlanRevision > 0 && c.Attempt > 0 && galleryKey(c.AssetID) && galleryKey(c.SlotID) && imageSetDigest(c.ResultDigest)
	}
	return true
}
func (b GalleryBasis) valid() bool {
	if !b.Source.valid() || len(b.Slots) != len(galleryRoles) ||
		b.StoryboardDigest != "" && !imageSetDigest(b.StoryboardDigest) ||
		b.StoryboardIdentity != "" && (b.StoryboardDigest == "" || !imageSetDigest(b.StoryboardIdentity)) {
		return false
	}
	for i, slot := range b.Slots {
		if slot.Role != galleryRoles[i] || slot.Input != nil && !slot.Input.valid() || slot.Role != GallerySpecs && len(slot.Facts) > 0 {
			return false
		}
		if slot.LayoutTitle != "" && (b.StoryboardDigest == "" || !galleryText(slot.LayoutTitle, 53)) {
			return false
		}
		if slot.ConfirmedDetail && (b.StoryboardIdentity == "" || slot.Role != GalleryDetail ||
			slot.Input == nil || slot.Input.Candidate != nil || slot.Input.Crop != nil) {
			return false
		}
		if slot.Role == GalleryMain && slot.LayoutTitle != "" {
			return false
		}
		if slot.Role == GallerySpecs && slot.Input != nil {
			if slot.Input.Candidate != nil || validateGalleryCopy(slot.Role, GalleryCopy{}, slot.Facts) != nil {
				return false
			}
		}
	}
	return true
}
func (b GalleryBasis) Digest() string {
	return b.digestFor(GalleryRendererVersion, GalleryFontDigest())
}

// OutlineV1Digest identifies exactly the previous stroke-only preview for
// these unchanged inputs. It is a read-only retirement witness, never a
// digest accepted by Preview or Confirm in the outlined renderer.
func (b GalleryBasis) OutlineV1Digest() string {
	if GalleryRendererVersion != galleryRendererOutlined {
		return ""
	}
	return b.digestFor(galleryRendererSingleStroke, GalleryFontDigest())
}
func (b GalleryBasis) digestFor(renderer, font string) string {
	return deliveryDigest(struct {
		Source             GallerySource
		Slots              []GalleryBasisSlot
		Renderer           string
		FontDigest         string
		StoryboardDigest   string `json:",omitempty"`
		StoryboardIdentity string `json:",omitempty"`
	}{b.Source, b.Slots, renderer, font, b.StoryboardDigest, b.StoryboardIdentity})
}
func (b GalleryBasis) slot(role GalleryRole) (GalleryBasisSlot, error) {
	i := slices.Index(galleryRoles[:], role)
	if i < 0 {
		return GalleryBasisSlot{}, ErrGalleryInput
	}
	slot := b.Slots[i]
	if slot.Input == nil {
		return GalleryBasisSlot{}, ErrGalleryIncomplete
	}
	return slot, nil
}
func (g GalleryRecord) Valid() bool {
	if !g.Source.valid() || !g.Basis.valid() || g.Basis.Source != g.Source || g.BasisDigest != g.Basis.digestFor(g.Renderer, g.FontDigest) || !validGalleryID(g.ActionID) || g.ParentActionID != "" && !validGalleryID(g.ParentActionID) || g.Revision < 1 ||
		g.ParentActionID == g.ActionID || !imageSetDigest(g.BasisDigest) || !imageSetDigest(g.RequestHash) || !imageSetDigest(g.FontDigest) ||
		!galleryKey(g.Renderer) || !g.Manifest.valid() ||
		g.State != GalleryPending && g.State != GalleryReady && g.State != GalleryQuotaRejected && g.State != GallerySourceChanged && g.State != GalleryClosed || g.State != GalleryPending && !g.Claimed ||
		g.Fingerprint != g.fingerprint() {
		return false
	}
	request := GalleryConfirmRequest{ActionID: g.ActionID, ParentActionID: g.ParentActionID, BasisDigest: g.BasisDigest, Slots: g.Slots}
	if g.RequestHash != galleryReviewHash(request, g.StoryboardApproval) {
		return false
	}
	roles := galleryReviewRoles(g.Slots)
	if !slices.Equal(roles, galleryFileRoles(g.Manifest)) {
		return false
	}
	if newMode := g.StoryboardApproval; newMode != nil {
		return (GalleryStoryboardConfirmRequest{GalleryConfirmRequest: request, Approval: *newMode}).valid() &&
			g.Basis.StoryboardIdentity == newMode.Identity && slices.Equal(roles, g.Basis.availableGalleryRoles())
	}
	return request.valid() && slices.Equal(roles, g.Basis.availableGalleryRoles())
}
func (g GalleryRecord) fingerprint() string {
	return deliveryDigest(struct {
		Source           GallerySource
		Request, Archive string
		Revision         int64
	}{g.Source, g.RequestHash, g.Manifest.Digest, g.Revision})
}
func (g GalleryRecord) ObjectKey() string {
	namespace := "chat-gallery-v1/"
	if g.StoryboardApproval != nil {
		namespace = "chat-gallery-storyboard-v1/"
	}
	return ImageDeliveryObjectPrefix + namespace + deliveryHash([]byte(g.Source.Scope.TenantID)) + "/" + g.ActionID + "/" + g.Manifest.Digest + ".zip"
}

func (d GalleryDelivery) ready() bool { return d.Proofs != nil && d.Records != nil && d.Objects != nil }

func (d GalleryDelivery) Basis(ctx context.Context, scope GalleryScope) (GalleryBasis, error) {
	if !d.ready() || !scope.Valid() {
		return GalleryBasis{}, ErrGalleryInput
	}
	b, err := d.Proofs.ResolveGallerySources(ctx, scope)
	if err != nil {
		return GalleryBasis{}, err
	}
	if b.Source.Scope != scope || !b.valid() {
		return GalleryBasis{}, ErrGalleryChanged
	}
	return b, nil
}
func (d GalleryDelivery) Get(ctx context.Context, scope GalleryScope, action string) (GalleryRecord, error) {
	if !d.ready() || !scope.Valid() || action != "" && !validGalleryID(action) {
		return GalleryRecord{}, ErrGalleryInput
	}
	var g GalleryRecord
	var err error
	if action != "" {
		g, err = d.Records.ReadGalleryAction(ctx, scope, action)
	} else {
		g, err = d.Records.ReadGalleryHead(ctx, scope)
	}
	if err != nil {
		return GalleryRecord{}, err
	}
	if g.Source.Scope != scope || action != "" && action != g.ActionID || !g.Valid() {
		return GalleryRecord{}, ErrGalleryNotFound
	}
	if err = d.Proofs.AuthorizeGalleryHistory(ctx, g.Source); err != nil {
		return GalleryRecord{}, err
	}
	return g, nil
}

func (d GalleryDelivery) Preview(ctx context.Context, scope GalleryScope, in GalleryPreviewRequest) (GalleryPreviewResult, error) {
	b, err := d.reviewBasis(ctx, scope, in.BasisDigest)
	if err != nil {
		return GalleryPreviewResult{}, err
	}
	slot, err := b.slot(in.Edit.Role)
	if err != nil {
		return GalleryPreviewResult{}, err
	}
	if err = validateGalleryCopy(slot.Role, in.Edit.Copy, slot.Facts); err != nil {
		return GalleryPreviewResult{}, err
	}
	reuse, err := d.loadParent(ctx, b, in.ParentActionID)
	if err != nil {
		return GalleryPreviewResult{}, err
	}
	return d.render(ctx, b, slot, in.Edit.Copy, reuse)
}

type galleryReusedFiles struct {
	record GalleryRecord
	files  [][]byte
}

// Only this known stroke change can share an older approved archive.
// It is not a general allowance to mix renderer or font versions.
func galleryOutlinePredecessor(g GalleryRecord) bool {
	return g.Renderer == galleryRendererSingleStroke && GalleryRendererVersion == galleryRendererOutlined &&
		g.FontDigest == GalleryFontDigest()
}

// CanReviewOutlinePredecessor projects a fresh-review entry point for an
// existing, authorized full archive. Callers first obtain g via Get and b via
// Basis. Preview/Confirm still re-read and verify the parent bytes and hashes.
func (b GalleryBasis) CanReviewOutlinePredecessor(g GalleryRecord) bool {
	return g.State == GalleryReady && g.StoryboardApproval == nil &&
		galleryOutlinePredecessor(g) && b.matchesLegacyGalleryParent(g)
}

func (b GalleryBasis) matchesLegacyGalleryParent(g GalleryRecord) bool {
	return g.Source == b.Source && (g.BasisDigest == b.Digest() ||
		galleryOutlinePredecessor(g) && g.BasisDigest == b.digestFor(g.Renderer, g.FontDigest))
}

func (d GalleryDelivery) loadParent(ctx context.Context, b GalleryBasis, action string) (galleryReusedFiles, error) {
	if action == "" {
		return galleryReusedFiles{}, nil
	}
	g, err := d.Get(ctx, b.Source.Scope, action)
	if err != nil {
		return galleryReusedFiles{}, err
	}
	outlineUpgrade := galleryOutlinePredecessor(g)
	if g.State != GalleryReady || g.Renderer != GalleryRendererVersion && !outlineUpgrade {
		return galleryReusedFiles{}, ErrGalleryChanged
	}
	if g.StoryboardApproval != nil {
		// Get has already checked current access to the historical original
		// context. Basis independently authorized the new current context.
		if g.StoryboardApproval.Identity != b.StoryboardIdentity || !sameGalleryProduct(g.Source, b.Source) {
			return galleryReusedFiles{}, ErrGalleryChanged
		}
		i := slices.Index(galleryRoles[:], GalleryDetail)
		prior, chosen := g.Basis.Slots[i], b.Slots[i]
		if chosen.ConfirmedDetail && prior.Input != nil && (!prior.ConfirmedDetail || prior.Input.OriginalID != chosen.Input.OriginalID || prior.Input.SHA256 != chosen.Input.SHA256) {
			// This operation adds a missing close-up. Replaying an option
			// digest must not replace one already in a saved pack.
			return galleryReusedFiles{}, ErrGalleryChanged
		}
	} else if !b.matchesLegacyGalleryParent(g) {
		return galleryReusedFiles{}, ErrGalleryChanged
	}
	raw, err := d.Objects.ReadGalleryArchive(ctx, g)
	if err != nil {
		return galleryReusedFiles{}, err
	}
	data, err := readGalleryArchive(g.Manifest, raw)
	return galleryReusedFiles{g, data}, err
}
func (d GalleryDelivery) render(ctx context.Context, b GalleryBasis, slot GalleryBasisSlot, copy GalleryCopy, reuse galleryReusedFiles) (GalleryPreviewResult, error) {
	return d.renderReview(ctx, b, slot, copy, reuse, false)
}

func (d GalleryDelivery) renderReview(ctx context.Context, b GalleryBasis, slot GalleryBasisSlot, copy GalleryCopy, reuse galleryReusedFiles, legacy bool) (GalleryPreviewResult, error) {
	if err := ctx.Err(); err != nil {
		return GalleryPreviewResult{}, err
	}
	var png []byte
	var photoFrame image.Rectangle
	i := slices.Index(galleryRoles[:], slot.Role)
	if i < 0 || slot.Input == nil {
		return GalleryPreviewResult{}, ErrGalleryIncomplete
	}
	priorIndex := slices.Index(galleryReviewRoles(reuse.record.Slots), slot.Role)
	sameRender := reuse.record.Renderer == GalleryRendererVersion ||
		slot.Role != GalleryBenefit && galleryOutlinePredecessor(reuse.record)
	if legacy {
		sameRender = galleryOutlinePredecessor(reuse.record)
	}
	if priorIndex >= 0 && priorIndex < len(reuse.files) && sameRender &&
		reuse.record.FontDigest == GalleryFontDigest() && copy.Title == reuse.record.Slots[priorIndex].Copy.Title &&
		slices.Equal(copy.Lines, reuse.record.Slots[priorIndex].Copy.Lines) &&
		deliveryDigest(slot) == deliveryDigest(reuse.record.Basis.Slots[i]) {
		png = reuse.files[priorIndex]
	} else {
		input, err := d.Proofs.ReadGalleryMaterial(ctx, b.Source, *slot.Input)
		if err != nil {
			return GalleryPreviewResult{}, err
		}
		if deliveryHash(input) != slot.Input.SHA256 {
			return GalleryPreviewResult{}, ErrGalleryChanged
		}
		if slot.Input.Crop != nil {
			input, err = RenderImageDelivery(input, *slot.Input.Crop)
			if err != nil {
				return GalleryPreviewResult{}, err
			}
		}
		layout := copy
		if layout.Title == "" && slot.LayoutTitle != "" {
			layout.Title = slot.LayoutTitle
		}
		png, err = renderGalleryLayout(slot.Role, input, layout, slot.Facts, &photoFrame, !legacy)
		if err != nil {
			return GalleryPreviewResult{}, err
		}
	}
	file := GalleryFile{Slot: slot.Role, Bytes: len(png), Digest: deliveryHash(png)}
	basisDigest := b.Digest()
	if legacy {
		basisDigest = b.OutlineV1Digest()
	}
	proof := deliveryDigest(struct {
		Basis string
		Copy  GalleryCopy
		File  GalleryFile
	}{basisDigest, copy, file})
	return GalleryPreviewResult{PNG: png, Digest: proof, File: file, PhotoFrame: photoFrame}, nil
}

func (in GalleryConfirmRequest) valid() bool {
	if !validGalleryID(in.ActionID) || in.ParentActionID != "" && !validGalleryID(in.ParentActionID) || in.ParentActionID == in.ActionID ||
		!imageSetDigest(in.BasisDigest) || len(in.Slots) != len(galleryRoles) {
		return false
	}
	for i, s := range in.Slots {
		if s.Role != galleryRoles[i] || !imageSetDigest(s.Digest) {
			return false
		}
	}
	return true
}

// Confirm freezes one reviewed selection. If a prior attempt already touched
// storage, only reconcile that immutable object; never start a second PUT.
func (d GalleryDelivery) Confirm(ctx context.Context, scope GalleryScope, in GalleryConfirmRequest) (GalleryRecord, error) {
	if !d.ready() || !scope.Valid() || !in.valid() {
		return GalleryRecord{}, ErrGalleryInput
	}
	return d.confirmReview(ctx, scope, in, nil)
}

// reviewedAction uses the original action and frozen request, even if a newer
// revision is now the head. A claimed save may only reconcile its own bytes.
func (d GalleryDelivery) reviewedAction(ctx context.Context, scope GalleryScope, action, hash string) (GalleryRecord, error) {
	g, err := d.Get(ctx, scope, action)
	if errors.Is(err, ErrGalleryNotFound) {
		return GalleryRecord{}, nil
	}
	if err != nil {
		return GalleryRecord{}, err
	}
	if g.RequestHash != hash {
		return GalleryRecord{}, ErrGalleryChanged
	}
	if g.State == GalleryPending && g.Claimed {
		return d.finishClaim(ctx, g)
	}
	return g, nil
}

func (d GalleryDelivery) beginReviewedGallery(ctx context.Context, scope GalleryScope, in GalleryConfirmRequest, approval *GalleryStoryboardApproval, hash string, existing GalleryRecord) (GalleryRecord, []byte, error) {
	b, err := d.reviewBasis(ctx, scope, in.BasisDigest)
	if err != nil {
		return GalleryRecord{}, nil, err
	}
	roles := galleryReviewRoles(in.Slots)
	// A storyboard never enters the legacy write path, even if all roles are
	// available. Its current evidence and explicit approval are inseparable.
	if (approval == nil) != (b.StoryboardIdentity == "") {
		return GalleryRecord{}, nil, ErrGalleryChanged
	}
	if approval != nil && (approval.Identity != b.StoryboardIdentity || !slices.Equal(roles, b.availableGalleryRoles())) {
		return GalleryRecord{}, nil, ErrGalleryChanged
	}
	head, found := d.Get(ctx, scope, "")
	if found != nil && !errors.Is(found, ErrGalleryNotFound) {
		return GalleryRecord{}, nil, found
	}
	predecessor := head.ActionID
	// A rejected quota reservation did not advance the current ready version.
	if head.State == GalleryQuotaRejected || head.State == GallerySourceChanged || head.State == GalleryClosed {
		predecessor = head.ParentActionID
	}
	revision := head.Revision + 1
	expected := head.Revision
	if existing.ActionID != "" {
		if head.ActionID != existing.ActionID || existing.Source != b.Source {
			return GalleryRecord{}, nil, ErrGalleryChanged
		}
		revision = existing.Revision
	} else if head.State == GalleryPending || predecessor != in.ParentActionID {
		return GalleryRecord{}, nil, ErrGalleryChanged
	}
	reuse, err := d.loadParent(ctx, b, in.ParentActionID)
	if err != nil {
		return GalleryRecord{}, nil, err
	}
	if reuse.record.ActionID != "" {
		if (reuse.record.StoryboardApproval == nil) != (approval == nil) {
			return GalleryRecord{}, nil, ErrGalleryChanged
		}
		for _, old := range reuse.record.Slots {
			if !slices.Contains(roles, old.Role) {
				return GalleryRecord{}, nil, ErrGalleryChanged
			}
		}
	}
	images := make([][]byte, len(roles))
	for i, s := range in.Slots {
		slot, err := b.slot(s.Role)
		if err != nil {
			return GalleryRecord{}, nil, err
		}
		if err = validateGalleryCopy(s.Role, s.Copy, slot.Facts); err != nil {
			return GalleryRecord{}, nil, err
		}
		preview, err := d.render(ctx, b, slot, s.Copy, reuse)
		if err != nil {
			return GalleryRecord{}, nil, err
		}
		if preview.Digest != s.Digest {
			return GalleryRecord{}, nil, ErrGalleryChanged
		}
		images[i] = preview.PNG
	}
	raw, manifest, err := buildGalleryArchive(roles, images)
	if err != nil {
		return GalleryRecord{}, nil, err
	}
	if _, err := d.reviewBasis(ctx, scope, in.BasisDigest); err != nil {
		return GalleryRecord{}, nil, err
	}
	next := GalleryRecord{Source: b.Source, Basis: b, RequestHash: hash, GalleryReceipt: GalleryReceipt{ActionID: in.ActionID, ParentActionID: in.ParentActionID,
		Revision: revision, State: GalleryPending, BasisDigest: b.Digest(), Renderer: GalleryRendererVersion, FontDigest: GalleryFontDigest(), Slots: in.Slots, Manifest: manifest, StoryboardApproval: approval}}
	next.Fingerprint = next.fingerprint()
	g, err := d.Records.BeginGallery(ctx, next, expected)
	if err != nil {
		return GalleryRecord{}, nil, err
	}
	if !g.Valid() || g.Fingerprint != next.Fingerprint || g.ActionID != next.ActionID {
		return GalleryRecord{}, nil, ErrGalleryChanged
	}
	return g, raw, nil
}

func (d GalleryDelivery) confirmReview(ctx context.Context, scope GalleryScope, in GalleryConfirmRequest, approval *GalleryStoryboardApproval) (GalleryRecord, error) {
	hash := galleryReviewHash(in, approval)
	existing, err := d.reviewedAction(ctx, scope, in.ActionID, hash)
	if err != nil || existing.ActionID != "" && existing.State != GalleryPending {
		return existing, err
	}
	g, raw, err := d.beginReviewedGallery(ctx, scope, in, approval, hash, existing)
	if err != nil {
		// The basis or predecessor may have changed because another caller
		// committed this action after our lookup. Recheck before rejecting,
		// without claiming, reserving, or uploading on this path.
		current, lookupErr := d.reviewedAction(ctx, scope, in.ActionID, hash)
		if lookupErr != nil || current.ActionID != "" && current.State != GalleryPending {
			return current, lookupErr
		}
		if current.State == GalleryPending && existing.ActionID == "" {
			return GalleryRecord{}, ErrGalleryPending
		}
		return GalleryRecord{}, err
	}
	if g.State != GalleryPending {
		return g, nil
	}
	if g.Claimed {
		return d.finishClaim(ctx, g)
	}
	// The only winner of the durable message/action CAS may reserve or PUT.
	// A concurrent retry only checks this exact existing claim.
	claimed, err := d.Records.ClaimGallery(ctx, g)
	if err != nil {
		return GalleryRecord{}, ErrGalleryPending
	}
	if !claimed {
		current, err := d.Get(ctx, scope, in.ActionID)
		if err != nil || current.Fingerprint != g.Fingerprint || !current.Claimed {
			return GalleryRecord{}, ErrGalleryPending
		}
		if current.State != GalleryPending {
			return current, nil
		}
		return d.finishClaim(ctx, current)
	}
	g.Claimed = true
	if err = d.Objects.ReserveGalleryArchive(ctx, g); errors.Is(err, ErrDeliveryQuota) {
		return d.Records.ChangeGalleryState(ctx, g, GalleryQuotaRejected)
	}
	if err != nil {
		return GalleryRecord{}, ErrGalleryPending
	}
	// Recheck current authority after reserve, before this unique writer can
	// dispatch. This path has not called PUT. Resolve/close the exact reservation.
	if _, err := d.reviewBasis(ctx, scope, in.BasisDigest); err != nil {
		if closeErr := d.Objects.CloseUnstartedGalleryArchive(ctx, g); closeErr != nil {
			return GalleryRecord{}, ErrGalleryPending
		}
		closed, stateErr := d.Records.ChangeGalleryState(ctx, g, GallerySourceChanged)
		if stateErr != nil {
			return GalleryRecord{}, ErrGalleryPending
		}
		return closed, nil
	}
	if err = d.Objects.PublishGalleryArchive(ctx, g, raw); err != nil {
		return GalleryRecord{}, ErrGalleryPending
	}
	return d.finishClaim(ctx, g)
}

// Recover is explicitly scoped to an existing reviewed action. It never
// renders, reserves capacity, or reports missing bytes as proof of non-dispatch.
func (d GalleryDelivery) Recover(ctx context.Context, scope GalleryScope, action string) (GalleryRecord, error) {
	if !validGalleryID(action) {
		return GalleryRecord{}, ErrGalleryInput
	}
	g, err := d.Get(ctx, scope, action)
	if err != nil || g.State != GalleryPending {
		return g, err
	}
	if err = d.Proofs.AuthorizeGalleryRecovery(ctx, g.Source); err != nil {
		return GalleryRecord{}, err
	}
	if !g.Claimed {
		// Close the gap before the original Confirm claims the message. If that
		// other requester wins, the exact capacity row arbitrates dispatch/abort.
		if _, err = d.Records.ClaimGallery(ctx, g); err != nil {
			return GalleryRecord{}, ErrGalleryPending
		}
		g, err = d.Get(ctx, scope, action)
		if err != nil || g.State != GalleryPending {
			return g, err
		}
	}
	if !g.Claimed {
		return GalleryRecord{}, ErrGalleryPending
	}
	ready, err := d.finishClaim(ctx, g)
	if err == nil {
		return ready, nil
	}
	if !errors.Is(err, ErrGalleryPending) {
		return GalleryRecord{}, err
	}
	// This operation uses the same durable capacity owner/intent and atomic
	// dispatch-vs-abort transition. NOT_FOUND for the object is never enough.
	if err = d.Proofs.AuthorizeGalleryRecovery(ctx, g.Source); err != nil {
		return GalleryRecord{}, err
	}
	if err = d.Objects.CloseUnstartedGalleryArchive(ctx, g); err != nil {
		ready, err = d.Get(ctx, scope, action)
		if err == nil && ready.State != GalleryPending {
			return ready, nil
		}
		return GalleryRecord{}, ErrGalleryPending
	}
	return d.Records.ChangeGalleryState(ctx, g, GalleryClosed)
}

func (d GalleryDelivery) finishClaim(ctx context.Context, g GalleryRecord) (GalleryRecord, error) {
	if g.State != GalleryPending || !g.Claimed {
		return GalleryRecord{}, ErrGalleryPending
	}
	if err := d.Proofs.AuthorizeGalleryRecovery(ctx, g.Source); err != nil {
		return GalleryRecord{}, err
	}
	raw, err := d.Objects.ReadGalleryArchive(ctx, g)
	if err != nil {
		return GalleryRecord{}, ErrGalleryPending
	}
	if _, err = readGalleryArchive(g.Manifest, raw); err != nil {
		return GalleryRecord{}, err
	}
	if err = d.Proofs.AuthorizeGalleryRecovery(ctx, g.Source); err != nil {
		return GalleryRecord{}, err
	}
	if err = d.Objects.ConfirmGalleryArchive(ctx, g); err != nil {
		return GalleryRecord{}, ErrGalleryPending
	}
	return d.Records.ChangeGalleryState(ctx, g, GalleryReady)
}

func (d GalleryDelivery) Download(ctx context.Context, scope GalleryScope, action string, slots []GalleryRole, single bool) ([]byte, string, error) {
	if action == "" || !validGallerySelection(slots) || single && len(slots) != 1 {
		return nil, "", ErrGalleryInput
	}
	g, err := d.Get(ctx, scope, action)
	if err != nil {
		return nil, "", err
	}
	if g.State != GalleryReady {
		return nil, "", ErrGalleryPending
	}
	blob, err := d.Objects.ReadGalleryArchive(ctx, g)
	if err != nil {
		return nil, "", err
	}
	files, err := readGalleryArchive(g.Manifest, blob)
	if err != nil {
		return nil, "", err
	}
	// A delayed object read must not disclose bytes after the user loses access.
	if err = d.Proofs.AuthorizeGalleryHistory(ctx, g.Source); err != nil {
		return nil, "", err
	}
	saved := galleryFileRoles(g.Manifest)
	selected := make([][]byte, len(slots))
	for i, r := range slots {
		j := slices.Index(saved, r)
		if j < 0 {
			return nil, "", ErrGalleryNotFound
		}
		selected[i] = files[j]
	}
	if single {
		return selected[0], GalleryFilename(slots[0]), nil
	}
	if slices.Equal(slots, saved) {
		return blob, "product-gallery.zip", nil
	}
	output, _, err := buildGalleryArchive(slots, selected)
	return output, "product-gallery.zip", err
}
