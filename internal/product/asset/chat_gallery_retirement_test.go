package asset

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type galleryRetirementFixture struct {
	*galleryMemory
	resolved []GalleryRetirementRecord
}

func (f *galleryRetirementFixture) RetireGallery(_ context.Context, scope GalleryScope, in GalleryRetirementRecord) error {
	if scope != f.b.Source.Scope || !in.Valid() {
		return ErrGalleryInput
	}
	if _, exists := f.rows[in.ActionID]; exists {
		return ErrGalleryChanged
	}
	f.resolved = append(f.resolved, in)
	return nil
}

func TestGalleryRetirementRequiresExactOldPreviewsAndKeepsExistingActions(t *testing.T) {
	ctx, mem, d := galleryFixture(t)
	authorized := &galleryRetirementFixture{galleryMemory: mem}
	d.Records = authorized
	input := GalleryRetirementRequest{GalleryConfirmRequest: GalleryConfirmRequest{ActionID: uuid.NewString(), BasisDigest: mem.b.OutlineV1Digest()}}
	for _, r := range GalleryRoles() {
		slot, e := mem.b.slot(r)
		require.NoError(t, e)
		copy := GalleryCopy{}
		if r == GalleryBenefit {
			copy.Lines = []GalleryCallout{{Text: "Closed toe", X: 330, Y: 440}}
		}
		p, e := d.renderReview(ctx, mem.b, slot, copy, galleryReusedFiles{}, true)
		require.NoError(t, e)
		input.Slots = append(input.Slots, GalleryReviewSlot{GallerySlotEdit: GallerySlotEdit{Role: r, Copy: copy}, Digest: p.Digest})
	}
	change := input
	change.Slots = append([]GalleryReviewSlot(nil), input.Slots...)
	change.Slots[2].Digest = deliveryHash([]byte("unproved"))
	_, err := d.RetireOutline(ctx, mem.b.Source.Scope, change)
	require.ErrorIs(t, err, ErrGalleryChanged)
	mem.denyRecovery = true
	_, err = d.RetireOutline(ctx, mem.b.Source.Scope, input)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	mem.denyRecovery = false
	require.Empty(t, authorized.resolved)
	receipt, err := d.RetireOutline(ctx, mem.b.Source.Scope, input)
	require.NoError(t, err)
	require.Equal(t, GalleryRetirementReceipt{ActionID: input.ActionID, BasisDigest: input.BasisDigest, Disposition: "retired"}, receipt)
	require.Len(t, authorized.resolved, 1)
	require.Empty(t, mem.rows)
	require.Zero(t, mem.puts)
	require.Zero(t, mem.reserved)
	saved, _, _ := storeGallerySingleStroke(t, mem, GalleryFontDigest(), galleryRendererSingleStroke)
	input.ActionID = saved.ActionID
	_, err = d.RetireOutline(ctx, mem.b.Source.Scope, input)
	require.ErrorIs(t, err, ErrGalleryChanged)
	require.Len(t, authorized.resolved, 1)
	after, e := d.Get(ctx, mem.b.Source.Scope, saved.ActionID)
	require.NoError(t, e)
	require.Equal(t, saved, after)
}
