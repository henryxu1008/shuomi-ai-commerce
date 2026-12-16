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

// ConfirmStoryboard is only for the displayed frozen storyboard and requires
// explicit acceptance of every absent role. A caller cannot use this command
// to suppress a currently available file, invent one, or migrate a v1 pack.
func (d GalleryDelivery) ConfirmStoryboard(ctx context.Context, scope GalleryScope, in GalleryStoryboardConfirmRequest) (GalleryRecord, error) {
	if !d.ready() || !scope.Valid() || !in.valid() {
		return GalleryRecord{}, ErrGalleryInput
	}
	return d.confirmReview(ctx, scope, in.GalleryConfirmRequest, &in.Approval)
}
