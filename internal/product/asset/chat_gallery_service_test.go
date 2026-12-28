package asset

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type galleryMemory struct {
	b                                 GalleryBasis
	raw                               []byte
	rows                              map[string]GalleryRecord
	head                              string
	objects                           map[string][]byte
	readers, reserved, puts, settled  int
	revoke, loseOnce, revokeOnReserve bool
	loseClaim, dispatchedOnly         bool
	interruptBeforeClaim              bool
	denyRecovery                      bool
	closed                            int
}

func galleryFixture(t *testing.T) (context.Context, *galleryMemory, GalleryDelivery) {
	t.Helper()
	id := uuid.NewString
	s := GalleryScope{TenantID: "tenant", ActorID: "actor", MemberID: "member", ConversationID: id(), MessageID: id()}
	f := &galleryMemory{b: GalleryBasis{Source: GallerySource{Scope: s, ProductKey: "product", ItemID: id(), ContextID: id(), ContextKind: ImageDeliverySupplySource, PublicationID: "original", Version: 1}},
		rows: make(map[string]GalleryRecord), objects: make(map[string][]byte), raw: galleryTestSource(t)}
	for _, role := range GalleryRoles() {
		f.b.Slots = append(f.b.Slots, GalleryBasisSlot{Role: role, Input: &GalleryInput{OriginalID: id(), SHA256: deliveryHash(f.raw)}})
	}
	f.b.Slots[4].Facts = []GalleryFact{{Label: "Color", Value: "Camel"}}
	return t.Context(), f, GalleryDelivery{Proofs: f, Records: f, Objects: f}
}
func (f *galleryMemory) ResolveGallerySources(_ context.Context, s GalleryScope) (GalleryBasis, error) {
	if f.revoke || s != f.b.Source.Scope {
		return GalleryBasis{}, ErrSourceApprovalForbidden
	}
	return f.b, nil
}
func (f *galleryMemory) AuthorizeGalleryHistory(_ context.Context, s GallerySource) error {
	if f.revoke || s.Scope != f.b.Source.Scope || s.ProductKey != f.b.Source.ProductKey || s.PublicationID != "original" || s.Version != 1 {
		return ErrSourceApprovalForbidden
	}
	return nil
}
func (f *galleryMemory) AuthorizeGalleryRecovery(ctx context.Context, s GallerySource) error {
	if f.denyRecovery {
		return ErrGalleryNotFound
	}
	return f.AuthorizeGalleryHistory(ctx, s)
}
func (f *galleryMemory) ReadGalleryMaterial(_ context.Context, src GallerySource, in GalleryInput) ([]byte, error) {
	if f.revoke || src != f.b.Source || in.SHA256 != deliveryHash(f.raw) {
		return nil, ErrGalleryChanged
	}
	f.readers++
	return f.raw, nil
}
func (f *galleryMemory) ReadGalleryAction(_ context.Context, s GalleryScope, key string) (GalleryRecord, error) {
	g, ok := f.rows[key]
	if !ok || g.Source.Scope != s {
		return GalleryRecord{}, ErrGalleryNotFound
	}
	return g, nil
}
func (f *galleryMemory) ReadGalleryHead(ctx context.Context, s GalleryScope) (GalleryRecord, error) {
	return f.ReadGalleryAction(ctx, s, f.head)
}
func (f *galleryMemory) BeginGallery(ctx context.Context, g GalleryRecord, expect int64) (GalleryRecord, error) {
	if prior, err := f.ReadGalleryAction(ctx, g.Source.Scope, g.ActionID); err == nil {
		if prior.Fingerprint != g.Fingerprint {
			return GalleryRecord{}, ErrGalleryChanged
		}
		return prior, nil
	}
	head := f.rows[f.head]
	parent := head.ActionID
	if head.State == GalleryClosed || head.State == GalleryQuotaRejected || head.State == GallerySourceChanged {
		parent = head.ParentActionID
	}
	if head.Revision != expect || head.State == GalleryPending || parent != g.ParentActionID {
		return GalleryRecord{}, ErrGalleryChanged
	}
	f.rows[g.ActionID] = g
	f.head = g.ActionID
	return g, nil
}
func (f *galleryMemory) ClaimGallery(_ context.Context, g GalleryRecord) (bool, error) {
	if f.interruptBeforeClaim {
		return false, errors.New("interrupted before claiming")
	}
	row := f.rows[g.ActionID]
	if row.Claimed {
		return false, nil
	}
	row.Claimed = true
	f.rows[g.ActionID] = row
	if f.loseClaim {
		f.loseClaim = false
		return false, errors.New("lost claim acknowledgement")
	}
	return true, nil
}
func (f *galleryMemory) ChangeGalleryState(_ context.Context, g GalleryRecord, state GalleryState) (GalleryRecord, error) {
	row := f.rows[g.ActionID]
	if row.Fingerprint != g.Fingerprint || state == GalleryReady && !row.Claimed {
		return GalleryRecord{}, ErrGalleryChanged
	}
	row.State = state
	f.rows[g.ActionID] = row
	return row, nil
}
func (f *galleryMemory) ReadGalleryArchive(_ context.Context, g GalleryRecord) ([]byte, error) {
	raw := f.objects[g.ObjectKey()]
	if raw == nil {
		return nil, ErrDeliveryObjectMissing
	}
	return raw, nil
}
func (f *galleryMemory) ReserveGalleryArchive(context.Context, GalleryRecord) error {
	f.reserved++
	if f.revokeOnReserve {
		f.revoke = true
	}
	return nil
}
func (f *galleryMemory) PublishGalleryArchive(_ context.Context, g GalleryRecord, data []byte) error {
	if !g.Claimed || f.objects[g.ObjectKey()] != nil {
		return ErrGalleryPending
	}
	f.puts++
	if f.dispatchedOnly {
		return errors.New("dispatch unknown")
	}
	f.objects[g.ObjectKey()] = bytes.Clone(data)
	if f.loseOnce {
		f.loseOnce = false
		return errors.New("lost acknowledgement")
	}
	return nil
}
func (f *galleryMemory) CloseUnstartedGalleryArchive(context.Context, GalleryRecord) error {
	if f.dispatchedOnly {
		return ErrDeliveryAlreadyClaimed
	}
	f.closed++
	return nil
}
func (f *galleryMemory) ConfirmGalleryArchive(context.Context, GalleryRecord) error {
	f.settled++
	return nil
}

func galleryReview(t *testing.T, ctx context.Context, f *galleryMemory, d GalleryDelivery, parent, title string) GalleryConfirmRequest {
	t.Helper()
	request := GalleryConfirmRequest{ActionID: uuid.NewString(), ParentActionID: parent, BasisDigest: f.b.Digest()}
	for _, r := range GalleryRoles() {
		edit := GallerySlotEdit{Role: r}
		if r == GalleryBenefit {
			edit.Copy.Title = title
		}
		p, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), ParentActionID: parent, Edit: edit})
		require.NoError(t, err)
		request.Slots = append(request.Slots, GalleryReviewSlot{GallerySlotEdit: edit, Digest: p.Digest})
	}
	return request
}

func TestGalleryConfirmEditOnlyOneVersionAndDownloadFrozenBytes(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	first := galleryReview(t, ctx, f, d, "", "Comfort in the details")
	require.Zero(t, f.reserved)
	require.Empty(t, f.rows)
	old, err := d.Confirm(ctx, f.b.Source.Scope, first)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, old.State)
	require.Equal(t, 1, f.puts)
	unchangedReads := f.readers
	reused, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{
		BasisDigest: f.b.Digest(), ParentActionID: old.ActionID, Edit: first.Slots[2].GallerySlotEdit,
	})
	require.NoError(t, err)
	require.True(t, reused.PhotoFrame.Empty(), "do not give old PNGs a guessed photo frame")
	require.Equal(t, unchangedReads, f.readers)
	require.Equal(t, old.Manifest.Entries[2].Digest, reused.File.Digest)
	second := galleryReview(t, ctx, f, d, old.ActionID, "Warmth you can see")
	priorReads := f.readers
	now, err := d.Confirm(ctx, f.b.Source.Scope, second)
	require.NoError(t, err)
	require.Equal(t, int64(2), now.Revision)
	require.Equal(t, 1, f.readers-priorReads)
	require.Equal(t, 2, f.puts)
	before, after := old.Manifest.Entries, now.Manifest.Entries
	require.Equal(t, before[:2], after[:2])
	require.NotEqual(t, before[2].Digest, after[2].Digest)
	require.Equal(t, before[3:], after[3:])
	reread, err := d.Get(ctx, f.b.Source.Scope, old.ActionID)
	require.NoError(t, err)
	require.Equal(t, old.Manifest, reread.Manifest)
	single, name, err := d.Download(ctx, f.b.Source.Scope, now.ActionID, []GalleryRole{GalleryBenefit}, true)
	require.NoError(t, err)
	require.Equal(t, "03-benefits.png", name)
	require.Equal(t, after[2].Digest, deliveryHash(single))
	_, name, err = d.Download(ctx, f.b.Source.Scope, now.ActionID, []GalleryRole{GalleryMain, GalleryBenefit}, false)
	require.NoError(t, err)
	require.Equal(t, "product-gallery.zip", name)
	require.Equal(t, 2, f.reserved)
	require.Equal(t, 2, f.puts)
	require.Equal(t, 2, f.settled)
	changed := second
	changed.Slots = slices.Clone(second.Slots)
	changed.Slots[2].Copy.Title = "Other payload with same key"
	_, err = d.Confirm(ctx, f.b.Source.Scope, changed)
	require.ErrorIs(t, err, ErrGalleryChanged)
	f.b.Source.Version = 2
	_, _, err = d.Download(ctx, f.b.Source.Scope, old.ActionID, []GalleryRole{GalleryMain}, true)
	require.NoError(t, err, "new product head is not the historical source")
	f.revoke = true
	_, _, err = d.Download(ctx, f.b.Source.Scope, old.ActionID, []GalleryRole{GalleryMain}, true)
	require.ErrorIs(t, err, ErrSourceApprovalForbidden)
}

func TestGalleryLostWriteAcknowledgementReadNeverResendsAndSameKeyReconciles(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	request := galleryReview(t, ctx, f, d, "", "Cozy at home")
	f.loseOnce = true
	_, err := d.Confirm(ctx, f.b.Source.Scope, request)
	require.ErrorIs(t, err, ErrGalleryPending)
	pending, err := d.Get(ctx, f.b.Source.Scope, request.ActionID)
	require.NoError(t, err)
	require.Equal(t, GalleryPending, pending.State)
	require.True(t, pending.Claimed)
	require.Equal(t, 1, f.reserved)
	require.Equal(t, 1, f.puts)
	require.Zero(t, f.settled)
	_, _, err = d.Download(ctx, f.b.Source.Scope, request.ActionID, []GalleryRole{GalleryMain}, true)
	require.ErrorIs(t, err, ErrGalleryPending)
	ready, err := d.Confirm(ctx, f.b.Source.Scope, request)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, ready.State)
	require.Equal(t, 1, f.puts)
	require.Equal(t, 1, f.reserved)
	require.Equal(t, 1, f.settled)
	stranger := f.b.Source.Scope
	stranger.MemberID = "someone-else"
	_, err = d.Get(ctx, stranger, ready.ActionID)
	require.ErrorIs(t, err, ErrGalleryNotFound)
}

// The first action lookup has completed, but its caller has not yet checked
// the current basis and message head. Commit the other request in that gap.
type galleryAfterMiss struct {
	GalleryRepository
	commit func()
}

func (r *galleryAfterMiss) ReadGalleryAction(ctx context.Context, s GalleryScope, key string) (GalleryRecord, error) {
	g, err := r.GalleryRepository.ReadGalleryAction(ctx, s, key)
	if errors.Is(err, ErrGalleryNotFound) && r.commit != nil {
		commit := r.commit
		r.commit = nil
		commit()
	}
	return g, err
}

func TestGalleryConcurrentConfirmationAfterMiss(t *testing.T) {
	for _, tc := range []struct {
		name    string
		wantErr error
	}{
		{"ready", nil},
		{"changed basis after save", nil},
		{"storyboard ready", nil},
		{"written but acknowledgement lost", nil},
		{"pending before claim", ErrGalleryPending},
		{"dispatch unknown", ErrGalleryPending},
		{"recovery denied", ErrGalleryNotFound},
		{"history revoked", ErrSourceApprovalForbidden},
		{"same key different content", ErrGalleryChanged},
		{"different action", ErrGalleryChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, f, d := galleryFixture(t)
			scope := f.b.Source.Scope
			var req GalleryConfirmRequest
			var confirm func(GalleryDelivery, GalleryConfirmRequest) (GalleryRecord, error)
			if tc.name == "storyboard ready" {
				f.b.StoryboardIdentity = deliveryHash([]byte("storyboard"))
				f.b.StoryboardDigest = deliveryHash([]byte("plan"))
				f.b.Slots[4].Input = nil
				plan := plannedGalleryReview(t, ctx, f, d, "")
				req = plan.GalleryConfirmRequest
				confirm = func(s GalleryDelivery, v GalleryConfirmRequest) (GalleryRecord, error) {
					return s.ConfirmStoryboard(ctx, scope, GalleryStoryboardConfirmRequest{GalleryConfirmRequest: v, Approval: plan.Approval})
				}
			} else {
				req = galleryReview(t, ctx, f, d, "", "Warmth")
				confirm = func(s GalleryDelivery, v GalleryConfirmRequest) (GalleryRecord, error) {
					return s.Confirm(ctx, scope, v)
				}
			}
			lost := tc.name == "written but acknowledgement lost" || tc.name == "recovery denied"
			f.loseOnce = lost
			f.dispatchedOnly = tc.name == "dispatch unknown"
			unclaimed := tc.name == "pending before claim"
			f.interruptBeforeClaim = unclaimed
			delayed := d
			delayed.Records = &galleryAfterMiss{GalleryRepository: f, commit: func() {
				_, err := confirm(d, req)
				if f.dispatchedOnly || lost || unclaimed {
					require.ErrorIs(t, err, ErrGalleryPending)
				} else {
					require.NoError(t, err)
				}
				f.interruptBeforeClaim = false
				f.denyRecovery = tc.name == "recovery denied"
				f.revoke = tc.name == "history revoked"
				if tc.name == "changed basis after save" {
					f.b.Source.ContextID = uuid.NewString()
				}
			}}
			other := req
			if tc.name == "same key different content" {
				other.Slots = slices.Clone(req.Slots)
				other.Slots[2].Copy.Title = "Different"
			}
			if tc.name == "different action" {
				other.ActionID = uuid.NewString()
			}
			got, err := confirm(delayed, other)
			require.Len(t, f.rows, 1)
			if unclaimed {
				require.ErrorIs(t, err, tc.wantErr)
				require.Zero(t, got)
				require.False(t, f.rows[req.ActionID].Claimed)
				require.Zero(t, f.reserved)
				require.Zero(t, f.puts)
				require.Zero(t, f.settled)
				return
			}
			require.Equal(t, 1, f.reserved)
			require.Equal(t, 1, f.puts)
			require.Zero(t, f.closed)
			if f.dispatchedOnly || f.denyRecovery {
				require.Equal(t, GalleryPending, f.rows[req.ActionID].State)
				require.Zero(t, f.settled)
			} else {
				require.Equal(t, 1, f.settled)
			}
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Zero(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, GalleryReady, got.State)
			require.Equal(t, f.rows[req.ActionID], got)
		})
	}
}
func TestGalleryChangedOrMissingApprovedMediaCannotCreateAnArchive(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	r := galleryReview(t, ctx, f, d, "", "Test")
	f.b.Slots[4].Input = nil
	_, err := d.Confirm(ctx, f.b.Source.Scope, r)
	require.ErrorIs(t, err, ErrGalleryChanged)
	_, err = d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), Edit: GallerySlotEdit{Role: GallerySpecs}})
	require.ErrorIs(t, err, ErrGalleryIncomplete)
	require.Empty(t, f.rows)
	require.Zero(t, f.puts)
}

func TestGalleryRevocationAfterReservationClosesBeforeAnyWrite(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	request := galleryReview(t, ctx, f, d, "", "Material in focus")
	f.revokeOnReserve = true
	result, err := d.Confirm(ctx, f.b.Source.Scope, request)
	require.NoError(t, err)
	require.Equal(t, GallerySourceChanged, result.State)
	require.Equal(t, 1, f.reserved)
	require.Equal(t, 1, f.closed)
	require.Zero(t, f.puts)
	require.Zero(t, f.settled)
	f.revoke = false
	_, err = d.Confirm(ctx, f.b.Source.Scope, request)
	require.NoError(t, err)
	require.Equal(t, 1, f.closed)
	require.Zero(t, f.puts)
}

func TestGalleryRecoveryUsesExactLedgerToCloseOnlyUndispatchedClaim(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	first := galleryReview(t, ctx, f, d, "", "Saved claim only")
	f.loseClaim = true
	_, err := d.Confirm(ctx, f.b.Source.Scope, first)
	require.ErrorIs(t, err, ErrGalleryPending)
	pending, err := d.Get(ctx, f.b.Source.Scope, first.ActionID)
	require.NoError(t, err)
	require.True(t, pending.Claimed)
	require.Equal(t, GalleryPending, pending.State)
	require.Zero(t, f.reserved, "read cannot allocate or close")
	closed, err := d.Recover(ctx, f.b.Source.Scope, first.ActionID)
	require.NoError(t, err)
	require.Equal(t, GalleryClosed, closed.State)
	require.Zero(t, f.reserved)
	require.Zero(t, f.puts)
	require.Equal(t, 1, f.closed, "only the capacity proof closes the original action")
	again, err := d.Recover(ctx, f.b.Source.Scope, first.ActionID)
	require.NoError(t, err)
	require.Equal(t, closed, again)
	correct := galleryReview(t, ctx, f, d, "", "The next reviewed version")
	now, err := d.Confirm(ctx, f.b.Source.Scope, correct)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, now.State)
	require.Equal(t, 1, f.puts)
}
func TestGalleryRecoveryCannotTreatMissingObjectAfterDispatchAsUnstarted(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	first := galleryReview(t, ctx, f, d, "", "An attempted dispatch")
	f.dispatchedOnly = true
	_, err := d.Confirm(ctx, f.b.Source.Scope, first)
	require.ErrorIs(t, err, ErrGalleryPending)
	for i := 0; i < 2; i++ {
		_, err = d.Recover(ctx, f.b.Source.Scope, first.ActionID)
		require.ErrorIs(t, err, ErrGalleryPending)
	}
	require.Zero(t, f.closed)
	require.Equal(t, 1, f.reserved)
	require.Equal(t, 1, f.puts)
	current, err := d.Get(ctx, f.b.Source.Scope, first.ActionID)
	require.NoError(t, err)
	require.Equal(t, GalleryPending, current.State)
}

func TestGalleryReadPermissionCannotRecoverOrSettleAnOriginalKey(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	first := galleryReview(t, ctx, f, d, "", "Previously approved")
	ready, err := d.Confirm(ctx, f.b.Source.Scope, first)
	require.NoError(t, err)
	edit := galleryReview(t, ctx, f, d, ready.ActionID, "One later change")
	f.loseOnce = true
	_, err = d.Confirm(ctx, f.b.Source.Scope, edit)
	require.ErrorIs(t, err, ErrGalleryPending)
	f.denyRecovery = true
	_, err = d.Recover(ctx, f.b.Source.Scope, edit.ActionID)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	_, err = d.Confirm(ctx, f.b.Source.Scope, edit)
	require.ErrorIs(t, err, ErrGalleryNotFound)
	require.Equal(t, GalleryPending, f.rows[edit.ActionID].State)
	require.Zero(t, f.closed)
	require.Equal(t, 1, f.settled, "never finish the second action without write permissions")
	require.Equal(t, 2, f.puts, "never re-dispatch")
	_, err = d.Get(ctx, f.b.Source.Scope, edit.ActionID)
	require.NoError(t, err, "the authorized status read is independent")
	_, _, err = d.Download(ctx, f.b.Source.Scope, ready.ActionID, []GalleryRole{GalleryMain}, true)
	require.NoError(t, err, "readable approved history remains independent")
}

func TestGalleryPreviewReportsTheRenderedBenefitPhotoFrame(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		crop *DeliveryEdit
		want image.Rectangle
	}{
		{"landscape", 1536, 1024, nil, image.Rect(42, 302, 982, 928)},
		{"portrait", 1024, 1536, nil, image.Rect(268, 250, 755, 981)},
		{"verified crop", 1536, 1024, &DeliveryEdit{Operation: DeliveryCrop, X: 256, Side: 1024}, image.Rect(146, 250, 877, 981)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, f, d := galleryFixture(t)
			blank := image.NewNRGBA(image.Rect(0, 0, tc.w, tc.h))
			draw.Draw(blank, blank.Bounds(), image.NewUniform(color.NRGBA{R: 150, G: 90, B: 40, A: 255}), image.Point{}, draw.Src)
			var raw bytes.Buffer
			require.NoError(t, png.Encode(&raw, blank))
			f.raw = raw.Bytes()
			for i := range f.b.Slots {
				f.b.Slots[i].Input.SHA256 = deliveryHash(f.raw)
			}
			f.b.Slots[2].Input.Crop = tc.crop
			edit := GallerySlotEdit{Role: GalleryBenefit, Copy: GalleryCopy{Lines: []GalleryCallout{{Text: "Closed toe", X: 320, Y: 284}, {Text: "Open heel", X: 783, Y: 500}}}}
			p, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), Edit: edit})
			require.NoError(t, err)
			require.Equal(t, tc.want, p.PhotoFrame)
			raster, err := png.Decode(bytes.NewReader(p.PNG))
			require.NoError(t, err)
			for _, line := range edit.Copy.Lines {
				x, y := tc.want.Min.X+tc.want.Dx()*line.X/1000, tc.want.Min.Y+tc.want.Dy()*line.Y/1000
				require.Equal(t, color.NRGBAModel.Convert(galleryInk), color.NRGBAModel.Convert(raster.At(x, y)), "arrow endpoint must agree with the reported photo frame")
			}
			edit = GallerySlotEdit{Role: GalleryScene}
			p, err = d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), Edit: edit})
			require.NoError(t, err)
			require.True(t, p.PhotoFrame.Empty(), "other roles must not advertise an editable photo")
			require.Zero(t, f.puts, "preview does not save a package")
		})
	}
}
