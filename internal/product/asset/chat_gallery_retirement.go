package asset

import (
	"context"
	"errors"
	"slices"
)

var ErrGalleryRetirementUnavailable = errors.New("gallery retirement fence unavailable")

type GalleryRetirementStore interface {
	RetireGallery(context.Context, GalleryScope, GalleryRetirementRecord) error
}

type GalleryRetirementRecord struct {
	ActionID, BasisDigest, RequestHash, ParentActionID string
	ExpectedRevision                                   int64
}

func (r GalleryRetirementRecord) Valid() bool {
	return validGalleryID(r.ActionID) && imageSetDigest(r.BasisDigest) && imageSetDigest(r.RequestHash) &&
		(r.ParentActionID == "" || validGalleryID(r.ParentActionID) && r.ActionID != r.ParentActionID) && r.ExpectedRevision >= 0
}

type GalleryRetirementRequest struct {
	GalleryConfirmRequest
	Approval *GalleryStoryboardApproval `json:"storyboardApproval,omitempty"`
}

type GalleryRetirementReceipt struct {
	ActionID    string `json:"actionId"`
	BasisDigest string `json:"basisDigest"`
	Disposition string `json:"disposition"`
}

// RetireOutline only fences an absent operation in its original current scope.
// A v1 client UUID was not signed by the preview endpoint. To avoid treating
// it as proof, recheck the current authoritative v1 basis and each v1 PNG
// approval without ever dispatching or storing an archive.
func (d GalleryDelivery) RetireOutline(ctx context.Context, scope GalleryScope, in GalleryRetirementRequest) (GalleryRetirementReceipt, error) {
	var empty GalleryRetirementReceipt
	if !d.ready() || !scope.Valid() {
		return empty, ErrGalleryInput
	}
	if in.Approval == nil {
		if !in.GalleryConfirmRequest.valid() {
			return empty, ErrGalleryInput
		}
	} else if !(GalleryStoryboardConfirmRequest{GalleryConfirmRequest: in.GalleryConfirmRequest, Approval: *in.Approval}).valid() {
		return empty, ErrGalleryInput
	}
	store, ok := d.Records.(GalleryRetirementStore)
	if !ok {
		return empty, ErrGalleryRetirementUnavailable
	}
	// Never reinterpret an existing action, even if it is pending and there
	// are no object bytes. A record appearing after this read is also checked
	// in the retirement transaction under the original Begin lock.
	if _, err := d.Get(ctx, scope, in.ActionID); !errors.Is(err, ErrGalleryNotFound) {
		if err != nil {
			return empty, err
		}
		return empty, ErrGalleryChanged
	}
	base, err := d.Basis(ctx, scope)
	if err != nil {
		return empty, err
	}
	b := base
	match := in.BasisDigest == b.OutlineV1Digest()
	if !match {
		for _, image := range base.DetailOriginals {
			if chosen, ok := base.withDetail(image); ok && chosen.OutlineV1Digest() == in.BasisDigest {
				b = chosen
				match = true
				break
			}
		}
	}
	if !match || (in.Approval == nil) != (b.StoryboardIdentity == "") {
		return empty, ErrGalleryChanged
	}
	if in.Approval != nil && (in.Approval.Identity != b.StoryboardIdentity || !slices.Equal(galleryReviewRoles(in.Slots), b.availableGalleryRoles())) {
		return empty, ErrGalleryChanged
	}
	if err = d.Proofs.AuthorizeGalleryRecovery(ctx, b.Source); err != nil {
		return empty, err
	}
	head, err := d.Get(ctx, scope, "")
	if err != nil && !errors.Is(err, ErrGalleryNotFound) {
		return empty, err
	}
	parent := head.ActionID
	if head.State == GalleryClosed || head.State == GalleryQuotaRejected || head.State == GallerySourceChanged {
		parent = head.ParentActionID
	}
	if head.State == GalleryPending || parent != in.ParentActionID {
		return empty, ErrGalleryChanged
	}
	reuse, err := d.loadParent(ctx, b, parent)
	if err != nil {
		return empty, err
	}
	if parent != "" {
		// Only the supported v1 predecessor can authorize a v1 reviewed pack.
		if !galleryOutlinePredecessor(reuse.record) || (reuse.record.StoryboardApproval == nil) != (in.Approval == nil) {
			return empty, ErrGalleryChanged
		}
		for _, old := range reuse.record.Slots {
			if !slices.Contains(galleryReviewRoles(in.Slots), old.Role) {
				return empty, ErrGalleryChanged
			}
		}
	}
	for _, reviewed := range in.Slots {
		slot, err := b.slot(reviewed.Role)
		if err != nil {
			return empty, err
		}
		if err = validateGalleryCopy(slot.Role, reviewed.Copy, slot.Facts); err != nil {
			return empty, err
		}
		p, err := d.renderReview(ctx, b, slot, reviewed.Copy, reuse, true)
		if err != nil {
			return empty, err
		}
		if p.Digest != reviewed.Digest {
			return empty, ErrGalleryChanged
		}
	}
	if _, err = d.reviewBasis(ctx, scope, in.BasisDigest); !errors.Is(err, ErrGalleryRendererChanged) {
		if err != nil {
			return empty, err
		}
		return empty, ErrGalleryChanged
	}
	if err = d.Proofs.AuthorizeGalleryRecovery(ctx, b.Source); err != nil {
		return empty, err
	}
	err = store.RetireGallery(ctx, scope, GalleryRetirementRecord{
		ActionID: in.ActionID, BasisDigest: in.BasisDigest, RequestHash: galleryReviewHash(in.GalleryConfirmRequest, in.Approval),
		ParentActionID: parent, ExpectedRevision: head.Revision,
	})
	if err != nil {
		return empty, err
	}
	return GalleryRetirementReceipt{ActionID: in.ActionID, BasisDigest: in.BasisDigest, Disposition: "retired"}, nil
}
