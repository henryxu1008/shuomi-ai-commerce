package asset

import (
	"context"
	"slices"
)

// GalleryStoryboardArchiveMode identifies the explicit available-images
// approval, not the legacy complete (exactly five images) statement.
const GalleryStoryboardArchiveMode = "product-gallery-storyboard-archive-v1"

type GalleryStoryboardApproval struct {
	Mode     string        `json:"mode"`
	Identity string        `json:"identity"`
	Missing  []GalleryRole `json:"missing"`
}

type GalleryStoryboardConfirmRequest struct {
	GalleryConfirmRequest
	Approval GalleryStoryboardApproval `json:"storyboardApproval"`
}

func (in GalleryStoryboardConfirmRequest) valid() bool {
	if !validGalleryID(in.ActionID) || in.ParentActionID != "" && !validGalleryID(in.ParentActionID) ||
		in.ActionID == in.ParentActionID || !imageSetDigest(in.BasisDigest) ||
		in.Approval.Mode != GalleryStoryboardArchiveMode || !imageSetDigest(in.Approval.Identity) || in.Approval.Missing == nil {
		return false
	}
	roles := galleryReviewRoles(in.Slots)
	if !validGallerySelection(roles) || len(roles)+len(in.Approval.Missing) != len(galleryRoles) {
		return false
	}
	var actualMissing []GalleryRole
	for _, r := range galleryRoles {
		if !slices.Contains(roles, r) {
			actualMissing = append(actualMissing, r)
		}
	}
	if !slices.Equal(actualMissing, in.Approval.Missing) {
		return false
	}
	for _, s := range in.Slots {
		if !imageSetDigest(s.Digest) {
			return false
		}
	}
	return true
}

func galleryReviewHash(in GalleryConfirmRequest, mode *GalleryStoryboardApproval) string {
	if mode == nil {
		return deliveryDigest(in)
	}
	return deliveryDigest(GalleryStoryboardConfirmRequest{GalleryConfirmRequest: in, Approval: *mode})
}

func galleryReviewRoles(slots []GalleryReviewSlot) []GalleryRole {
	roles := make([]GalleryRole, len(slots))
	for i, slot := range slots {
		roles[i] = slot.Role
	}
	return roles
}

func galleryFileRoles(m GalleryManifest) []GalleryRole {
	roles := make([]GalleryRole, len(m.Entries))
	for i, f := range m.Entries {
		roles[i] = f.Slot
	}
	return roles
}

func (b GalleryBasis) availableGalleryRoles() []GalleryRole {
	roles := make([]GalleryRole, 0, len(b.Slots))
	for _, slot := range b.Slots {
		if slot.Input != nil {
			roles = append(roles, slot.Role)
		}
	}
	return roles
}

func sameGalleryProduct(a, b GallerySource) bool {
	return a.Scope == b.Scope && a.ProductKey == b.ProductKey && a.ItemID == b.ItemID &&
		a.PublicationID == b.PublicationID && a.Version == b.Version
}

// GalleryDetailOriginal is an already authorized original from this exact
// release. It is not a close-up by implication; only an explicit choice of
// its alternative review digest makes it a detail slot.
type GalleryDetailOriginal struct {
	Input  GalleryInput
	Image  string
	Number int
}
type GalleryDetailChoice struct {
	Digest string `json:"digest"`
	Image  string `json:"image"`
	Number int    `json:"number"`
}

func (b GalleryBasis) withDetail(photo GalleryDetailOriginal) (GalleryBasis, bool) {
	i := slices.Index(galleryRoles[:], GalleryDetail)
	if b.StoryboardIdentity == "" || len(b.Slots) != len(galleryRoles) || b.Slots[i].Input != nil ||
		!photo.Input.valid() || photo.Input.Crop != nil || photo.Input.Candidate != nil ||
		photo.Image == "" || photo.Number < 1 || photo.Number > 40 {
		return GalleryBasis{}, false
	}
	main := b.Slots[slices.Index(galleryRoles[:], GalleryMain)].Input
	if main != nil && main.SHA256 == photo.Input.SHA256 {
		return GalleryBasis{}, false
	}
	b.Slots = slices.Clone(b.Slots)
	b.Slots[i].Input, b.Slots[i].ConfirmedDetail = &photo.Input, true
	b.DetailOriginals = nil
	return b, true
}

func (b GalleryBasis) DetailChoices() []GalleryDetailChoice {
	var out []GalleryDetailChoice
	for _, photo := range b.DetailOriginals {
		if chosen, ok := b.withDetail(photo); ok {
			out = append(out, GalleryDetailChoice{Digest: chosen.Digest(), Image: photo.Image, Number: photo.Number})
		}
	}
	return out
}

// For a later edit, use the original consciously picked close-up only if
// it is still eligible. Old archives retain their exact bytes regardless.
func (b GalleryBasis) KeepReviewedDetail(record GalleryRecord) GalleryBasis {
	if record.State != GalleryReady || record.StoryboardApproval == nil || !sameGalleryProduct(record.Source, b.Source) ||
		record.StoryboardApproval.Identity != b.StoryboardIdentity || len(record.Basis.Slots) != len(galleryRoles) {
		return b
	}
	saved := record.Basis.Slots[slices.Index(galleryRoles[:], GalleryDetail)]
	if !saved.ConfirmedDetail || saved.Input == nil {
		return b
	}
	for _, photo := range b.DetailOriginals {
		if saved.Input.OriginalID == photo.Input.OriginalID && saved.Input.SHA256 == photo.Input.SHA256 {
			if chosen, ok := b.withDetail(photo); ok {
				return chosen
			}
		}
	}
	return b
}

// All preview, confirmation and pre-dispatch checks resolve the same
// current whitelist. The request cannot supply a URL, candidate, crop or SKU.
func (d GalleryDelivery) reviewBasis(ctx context.Context, scope GalleryScope, digest string) (GalleryBasis, error) {
	b, err := d.Basis(ctx, scope)
	if err != nil {
		return GalleryBasis{}, err
	}
	if b.Digest() == digest {
		return b, nil
	}
	retiredOutline := digest != "" && b.OutlineV1Digest() == digest
	for _, photo := range b.DetailOriginals {
		if chosen, ok := b.withDetail(photo); ok {
			if chosen.Digest() == digest {
				return chosen, nil
			}
			retiredOutline = retiredOutline || digest != "" && chosen.OutlineV1Digest() == digest
		}
	}
	if retiredOutline {
		return GalleryBasis{}, ErrGalleryRendererChanged
	}
	return GalleryBasis{}, ErrGalleryChanged
}

// ConfirmStoryboard is only for the displayed frozen storyboard and requires
// explicit acceptance of every absent role. A caller cannot use this command
// to suppress a currently available file, invent one, or migrate a v1 pack.
func (d GalleryDelivery) ConfirmStoryboard(ctx context.Context, scope GalleryScope, in GalleryStoryboardConfirmRequest) (GalleryRecord, error) {
	if !d.ready() || !scope.Valid() || !in.valid() {
		return GalleryRecord{}, ErrGalleryInput
	}
	return d.confirmReview(ctx, scope, in.GalleryConfirmRequest, &in.Approval)
}
