package asset

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestGallerySingleCopyReviewReusesOnlyUnchangedApprovedProofs(t *testing.T) {
	for _, planned := range []bool{false, true} {
		name := "complete"
		if planned {
			name = "storyboard"
		}
		t.Run(name, func(t *testing.T) {
			ctx, f, d := galleryFixture(t)
			var first, saved GalleryRecord
			var err error
			if planned {
				f.b.StoryboardIdentity = strings.Repeat("b", 64)
				f.b.StoryboardDigest = strings.Repeat("a", 64)
				f.b.Slots[4].Input = nil
				first, err = d.ConfirmStoryboard(ctx, f.b.Source.Scope, plannedGalleryReview(t, ctx, f, d, ""))
			} else {
				first, err = d.Confirm(ctx, f.b.Source.Scope, galleryReview(t, ctx, f, d, "", ""))
			}
			require.NoError(t, err)
			require.Equal(t, GalleryReady, first.State)

			edit := GallerySlotEdit{Role: GalleryBenefit, Copy: GalleryCopy{Title: "Look closer"}}
			digest, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{
				ParentActionID: first.ActionID, BasisDigest: first.BasisDigest, Edit: edit,
			})
			require.NoError(t, err)
			newRequest := GalleryConfirmRequest{ActionID: uuid.NewString(), ParentActionID: first.ActionID,
				BasisDigest: first.BasisDigest, Slots: slices.Clone(first.Slots)}
			index := slices.Index(galleryReviewRoles(newRequest.Slots), GalleryBenefit)
			require.GreaterOrEqual(t, index, 0)
			newRequest.Slots[index] = GalleryReviewSlot{GallerySlotEdit: edit, Digest: digest.Digest}
			save := func(request GalleryConfirmRequest) (GalleryRecord, error) {
				if planned {
					return d.ConfirmStoryboard(ctx, f.b.Source.Scope, GalleryStoryboardConfirmRequest{
						GalleryConfirmRequest: request, Approval: *first.StoryboardApproval,
					})
				}
				return d.Confirm(ctx, f.b.Source.Scope, request)
			}

			// A changed current basis cannot reuse the earlier review proof.
			before := f.b.Slots
			f.b.Slots = slices.Clone(before)
			f.b.Slots[1].LayoutTitle = "A different source view"
			_, err = save(newRequest)
			require.ErrorIs(t, err, ErrGalleryChanged)
			require.Equal(t, 1, f.puts)
			require.Equal(t, 1, f.reserved)
			f.b.Slots = before
			// An unchanged slot only counts as approved if both its copy and
			// its previous exact review proof are kept together.
			tampered := newRequest
			tampered.ActionID = uuid.NewString()
			tampered.Slots = slices.Clone(newRequest.Slots)
			tampered.Slots[1].Copy.Title = "Unreviewed alternative"
			_, err = save(tampered)
			require.ErrorIs(t, err, ErrGalleryChanged)
			require.Equal(t, 1, f.puts)
			reads := f.readers

			saved, err = save(newRequest)
			require.NoError(t, err)
			require.Equal(t, GalleryReady, saved.State)
			require.Equal(t, int64(2), saved.Revision)
			require.Equal(t, 2, f.puts)
			require.Equal(t, 1, f.readers-reads)
			for i, entry := range first.Manifest.Entries {
				if i == index {
					require.NotEqual(t, entry.Digest, saved.Manifest.Entries[i].Digest)
					continue
				}
				require.Equal(t, entry, saved.Manifest.Entries[i])
				require.Equal(t, first.Slots[i], saved.Slots[i])
			}
			old, err := d.Get(ctx, f.b.Source.Scope, first.ActionID)
			require.NoError(t, err)
			require.Equal(t, first.Manifest, old.Manifest)

			// Another editor using the same old predecessor cannot win.
			newRequest.ActionID = uuid.NewString()
			_, err = save(newRequest)
			require.ErrorIs(t, err, ErrGalleryChanged)
			require.Equal(t, 2, f.puts)
		})
	}
}
