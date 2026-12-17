package asset

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type galleryOriginFixture struct {
	*galleryMemory
	received      GalleryInput
	calls         int
	ok            bool
	revokeOnCheck bool
}

func (f *galleryOriginFixture) VerifyGalleryOriginCandidate(_ context.Context, _ GallerySource, _ GalleryRole, input GalleryInput) bool {
	f.received = input
	f.calls++
	if f.revokeOnCheck {
		f.revoke = true
	}
	return f.ok
}

func TestGalleryOriginUsesOnlyAnAuthorizedReadySlot(t *testing.T) {
	ctx, memory, d := galleryFixture(t)
	f := &galleryOriginFixture{galleryMemory: memory}
	d.Proofs = f
	in := galleryReview(t, ctx, memory, d, "", "")
	saved, err := d.Confirm(ctx, f.b.Source.Scope, in)
	require.NoError(t, err)
	got, err := d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GalleryMain)
	require.NoError(t, err)
	require.Equal(t, GalleryOrigin{
		ActionID: saved.ActionID, Role: GalleryMain, BasisDigest: saved.BasisDigest, Revision: saved.Revision,
		Kind: GalleryOriginOriginal, SourceVersion: "1",
	}, got)
	require.Zero(t, f.calls)
	for _, role := range []GalleryRole{"unknown", "../main"} {
		_, err = d.Origin(ctx, f.b.Source.Scope, saved.ActionID, role)
		require.ErrorIs(t, err, ErrGalleryInput)
	}
	another := f.b.Source.Scope
	another.MessageID = uuid.NewString()
	_, err = d.Origin(ctx, another, saved.ActionID, GalleryMain)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	f.revoke = true
	_, err = d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GalleryMain)
	require.ErrorIs(t, err, ErrSourceApprovalForbidden)
	require.Zero(t, f.calls)
	require.Equal(t, 1, f.puts)
}

func TestGalleryOriginDoesNotAssumeAStoredCandidateIsStillAvailable(t *testing.T) {
	ctx, memory, d := galleryFixture(t)
	f := &galleryOriginFixture{galleryMemory: memory, ok: true}
	d.Proofs = f
	f.b.StoryboardIdentity = strings.Repeat("e", 64)
	f.b.StoryboardDigest = strings.Repeat("f", 64)
	f.b.Slots[4].Input = nil
	scene := *f.b.Slots[1].Input
	scene.Candidate = &GalleryCandidate{RunID: uuid.NewString(), PlanRevision: 1, SlotID: "usage_scene",
		Attempt: 2, AssetID: "result-2", ResultDigest: strings.Repeat("a", 64)}
	f.b.Slots[1].Input = &scene
	in := plannedGalleryReview(t, ctx, memory, d, "")
	saved, err := d.ConfirmStoryboard(ctx, f.b.Source.Scope, in)
	require.NoError(t, err)
	_, err = d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GallerySpecs)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	got, err := d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GalleryScene)
	require.NoError(t, err)
	require.Equal(t, GalleryOriginCandidate, got.Kind)
	require.Equal(t, 2, got.Attempt)
	require.Equal(t, scene, f.received)
	f.revokeOnCheck = true
	revoked, err := d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GalleryScene)
	require.ErrorIs(t, err, ErrSourceApprovalForbidden)
	require.Equal(t, GalleryOrigin{}, revoked, "losing access during a check does not return candidate details")
	f.revoke, f.revokeOnCheck = false, false
	f.b.Slots = slices.Clone(f.b.Slots)
	current := scene
	current.Candidate = &GalleryCandidate{RunID: uuid.NewString(), PlanRevision: 2, SlotID: "usage_scene",
		Attempt: 3, AssetID: "result-3", ResultDigest: strings.Repeat("b", 64)}
	f.b.Slots[1].Input = &current
	f.ok = false
	got, err = d.Origin(ctx, f.b.Source.Scope, saved.ActionID, GalleryScene)
	require.NoError(t, err)
	require.Equal(t, GalleryOriginUnavailable, got.Kind)
	require.Empty(t, got.SourceVersion)
	require.Zero(t, got.Attempt)
	require.Equal(t, scene, f.received, "not the newly generated slot for this product")
	buf, _, err := d.Download(ctx, f.b.Source.Scope, saved.ActionID, []GalleryRole{GalleryScene}, true)
	require.NoError(t, err, "old approved file download must not depend on how the origin currently reads")
	require.NotEmpty(t, buf)
	require.Equal(t, 1, f.puts)
}
