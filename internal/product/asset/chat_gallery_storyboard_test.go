package asset

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func plannedGalleryReview(t *testing.T, ctx context.Context, f *galleryMemory, d GalleryDelivery, parent string) GalleryStoryboardConfirmRequest {
	t.Helper()
	in := GalleryStoryboardConfirmRequest{GalleryConfirmRequest: GalleryConfirmRequest{
		ActionID: uuid.NewString(), ParentActionID: parent, BasisDigest: f.b.Digest()},
		Approval: GalleryStoryboardApproval{Mode: GalleryStoryboardArchiveMode, Identity: f.b.StoryboardIdentity, Missing: []GalleryRole{}}}
	for _, slot := range f.b.Slots {
		if slot.Input == nil {
			in.Approval.Missing = append(in.Approval.Missing, slot.Role)
			continue
		}
		edit := GallerySlotEdit{Role: slot.Role}
		p, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: in.BasisDigest, ParentActionID: parent, Edit: edit})
		require.NoError(t, err)
		in.Slots = append(in.Slots, GalleryReviewSlot{GallerySlotEdit: edit, Digest: p.Digest})
	}
	return in
}

func TestGalleryStoryboardOnlySavesReviewedReadySlotsAndReusesTheirExactBytes(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	f.b.StoryboardIdentity = strings.Repeat("d", 64)
	f.b.StoryboardDigest = strings.Repeat("e", 64)
	f.b.Source.ContextKind, f.b.Source.ContextID = ImageDeliveryCollectionSource, f.b.Source.ItemID
	left := f.b.Slots[1].Input
	f.b.Slots[1].Input, f.b.Slots[3].Input = nil, nil
	in := plannedGalleryReview(t, ctx, f, d, "")
	require.Equal(t, []GalleryRole{GalleryScene, GalleryDetail}, in.Approval.Missing)
	_, err := d.Confirm(ctx, f.b.Source.Scope, in.GalleryConfirmRequest)
	require.ErrorIs(t, err, ErrGalleryInput, "old complete route must continue to require five")
	incorrect := in
	incorrect.Approval.Missing = []GalleryRole{GalleryDetail}
	_, err = d.ConfirmStoryboard(ctx, f.b.Source.Scope, incorrect)
	require.Error(t, err)
	require.Empty(t, f.rows)
	one, err := d.ConfirmStoryboard(ctx, f.b.Source.Scope, in)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, one.State)
	require.Equal(t, 1, f.puts)
	require.NotNil(t, one.StoryboardApproval)
	require.Equal(t, []GalleryRole{GalleryMain, GalleryBenefit, GallerySpecs}, galleryFileRoles(one.Manifest))
	oldRaw, _, err := d.Download(ctx, f.b.Source.Scope, one.ActionID, []GalleryRole{GalleryMain}, true)
	require.NoError(t, err)
	_, _, err = d.Download(ctx, f.b.Source.Scope, one.ActionID, []GalleryRole{GalleryScene}, true)
	require.ErrorIs(t, err, ErrGalleryNotFound, "no placeholder or accidental wrong ordinal download")

	// The original approved candidate can finish without re-authoring the first
	// three images. A verified transfer changes ContextID, not product identity.
	f.b.Source.ContextKind, f.b.Source.ContextID = ImageDeliverySupplySource, uuid.NewString()
	f.b.Slots = slices.Clone(f.b.Slots)
	f.b.Slots[1].Input = left
	twoIn := plannedGalleryReview(t, ctx, f, d, one.ActionID)
	require.NotEqual(t, in.BasisDigest, twoIn.BasisDigest)
	require.Equal(t, in.Approval.Identity, twoIn.Approval.Identity)
	reads := f.readers
	two, err := d.ConfirmStoryboard(ctx, f.b.Source.Scope, twoIn)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, two.State)
	require.Equal(t, 1, f.readers-reads, "only the newly ready slot is rendered; three old bytes are preserved")
	require.Equal(t, 2, f.puts)
	for _, entry := range one.Manifest.Entries {
		require.Contains(t, two.Manifest.Entries, entry)
	}
	require.Equal(t, []GalleryRole{GalleryDetail}, two.StoryboardApproval.Missing)
	newRaw, _, err := d.Download(ctx, f.b.Source.Scope, two.ActionID, []GalleryRole{GalleryMain}, true)
	require.NoError(t, err)
	require.Equal(t, oldRaw, newRaw)
	prior, err := d.Get(ctx, f.b.Source.Scope, one.ActionID)
	require.NoError(t, err)
	require.Equal(t, one.Manifest, prior.Manifest, "old pack remains independently readable under old authorization")
	f.b.Source.Version++
	_, err = d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), ParentActionID: two.ActionID, Edit: GallerySlotEdit{Role: GalleryMain}})
	require.ErrorIs(t, err, ErrGalleryChanged, "new catalog specs cannot be appended to the archived item")
}

func TestGalleryStoryboardPendingKeepsOriginalActionAndStopsAvailabilityDowngrade(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	f.b.StoryboardIdentity = strings.Repeat("a", 64)
	f.b.StoryboardDigest = strings.Repeat("b", 64)
	f.b.Slots[4].Input = nil
	in := plannedGalleryReview(t, ctx, f, d, "")
	f.loseOnce = true
	_, err := d.ConfirmStoryboard(ctx, f.b.Source.Scope, in)
	require.ErrorIs(t, err, ErrGalleryPending)
	require.Equal(t, 1, f.puts)
	f.denyRecovery = true
	_, err = d.Recover(ctx, f.b.Source.Scope, in.ActionID)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	f.denyRecovery = false
	got, err := d.Recover(ctx, f.b.Source.Scope, in.ActionID)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, got.State)
	require.Equal(t, 1, f.puts, "recovery checks rather than write again")
	require.Equal(t, 1, f.settled)

	f.b.Slots = slices.Clone(f.b.Slots)
	f.b.Slots[1].Input = nil
	next := plannedGalleryReview(t, ctx, f, d, got.ActionID)
	require.True(t, slices.Contains(next.Approval.Missing, GalleryScene))
	_, err = d.ConfirmStoryboard(ctx, f.b.Source.Scope, next)
	require.ErrorIs(t, err, ErrGalleryChanged, "do not silently shrink a prior approved package")
	require.Equal(t, 1, f.puts)
}

func TestGalleryStoryboardDoesNotAllowLegacyConfirmationEvenWhenFullyReady(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	f.b.StoryboardIdentity = strings.Repeat("9", 64)
	f.b.StoryboardDigest = strings.Repeat("0", 64)
	in := plannedGalleryReview(t, ctx, f, d, "")
	require.Empty(t, in.Approval.Missing)
	require.Len(t, in.Slots, 5)
	_, err := d.Confirm(ctx, f.b.Source.Scope, in.GalleryConfirmRequest)
	require.ErrorIs(t, err, ErrGalleryChanged)
	require.Empty(t, f.rows)
	require.Zero(t, f.puts)
	actual, err := d.ConfirmStoryboard(ctx, f.b.Source.Scope, in)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, actual.State)
	require.Equal(t, GalleryStoryboardArchiveMode, actual.StoryboardApproval.Mode)
	require.Empty(t, actual.StoryboardApproval.Missing)
	require.Len(t, actual.Manifest.Entries, 5)
}
