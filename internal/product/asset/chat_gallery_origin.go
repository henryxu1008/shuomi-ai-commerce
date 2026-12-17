package asset

import (
	"context"
	"slices"
	"strconv"
)

type GalleryOriginKind string

const (
	GalleryOriginOriginal    GalleryOriginKind = "original"
	GalleryOriginCrop        GalleryOriginKind = "original_crop"
	GalleryOriginCandidate   GalleryOriginKind = "generated_candidate"
	GalleryOriginUnavailable GalleryOriginKind = "unavailable"
)

// GalleryOrigin is a read-only explanation of a single archived image. It is
// not an approval receipt, a model request, or a link to another product.
type GalleryOrigin struct {
	ActionID      string            `json:"actionId"`
	Role          GalleryRole       `json:"role"`
	BasisDigest   string            `json:"basisDigest"`
	Revision      int64             `json:"revision"`
	Kind          GalleryOriginKind `json:"kind"`
	SourceVersion string            `json:"sourceVersion,omitempty"`
	Attempt       int               `json:"attempt,omitempty"`
}

type GalleryCandidateOriginReader interface {
	VerifyGalleryOriginCandidate(context.Context, GallerySource, GalleryRole, GalleryInput) bool
}

func (d GalleryDelivery) Origin(ctx context.Context, scope GalleryScope, action string, role GalleryRole) (GalleryOrigin, error) {
	if !validGalleryID(action) || !slices.Contains(galleryRoles[:], role) {
		return GalleryOrigin{}, ErrGalleryInput
	}
	archived, err := d.Get(ctx, scope, action)
	if err != nil {
		return GalleryOrigin{}, err
	}
	if archived.State != GalleryReady || !slices.Contains(galleryFileRoles(archived.Manifest), role) {
		return GalleryOrigin{}, ErrGalleryNotFound
	}
	slot, err := archived.Basis.slot(role)
	if err != nil {
		return GalleryOrigin{}, ErrGalleryNotFound
	}
	found := GalleryOrigin{ActionID: action, Role: role, BasisDigest: archived.BasisDigest, Revision: archived.Revision}
	m := *slot.Input
	if m.Candidate == nil {
		found.Kind = GalleryOriginOriginal
		if m.Crop != nil {
			found.Kind = GalleryOriginCrop
		}
		found.SourceVersion = strconv.FormatUint(archived.Source.Version, 10)
		return found, nil
	}
	reader, reads := d.Proofs.(GalleryCandidateOriginReader)
	verified := reads && reader.VerifyGalleryOriginCandidate(ctx, archived.Source, role, m)
	if err := ctx.Err(); err != nil {
		return GalleryOrigin{}, err
	}
	// The source owner can take longer to read than the archive. Do not
	// disclose candidate details if the original access changed meanwhile.
	if err = d.Proofs.AuthorizeGalleryHistory(ctx, archived.Source); err != nil {
		return GalleryOrigin{}, err
	}
	if !verified {
		found.Kind = GalleryOriginUnavailable
		return found, nil
	}
	found.Kind = GalleryOriginCandidate
	found.SourceVersion = strconv.FormatUint(archived.Source.Version, 10)
	found.Attempt = m.Candidate.Attempt
	return found, nil
}
