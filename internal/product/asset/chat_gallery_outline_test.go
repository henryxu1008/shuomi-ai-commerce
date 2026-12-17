package asset

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestGalleryCalloutOutlineAcrossDarkLightAndMixedPhoto(t *testing.T) {
	dark := color.NRGBA{37, 42, 45, 255}
	light := color.NRGBA{240, 237, 227, 255}
	for _, fixture := range []struct {
		name        string
		top, bottom color.NRGBA
	}{{"dark", dark, dark}, {"light", light, light}, {"mixed", light, dark}} {
		t.Run(fixture.name, func(t *testing.T) {
			photo := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
			for y := 0; y < 1024; y++ {
				for x := 0; x < 1024; x++ {
					c := fixture.top
					if y >= 512 {
						c = fixture.bottom
					}
					photo.SetNRGBA(x, y, c)
				}
			}
			var input bytes.Buffer
			require.NoError(t, png.Encode(&input, photo))
			var frame image.Rectangle
			copy := GalleryCopy{Title: "Visible details", Lines: []GalleryCallout{{Text: "Visible feature", X: 500, Y: 720}}}
			raw, err := renderGalleryImage(GalleryBenefit, input.Bytes(), copy, nil, &frame)
			require.NoError(t, err)
			img, err := png.Decode(bytes.NewReader(raw))
			require.NoError(t, err)
			x, y := frame.Min.X+frame.Dx()*500/1000, frame.Min.Y+frame.Dy()*720/1000
			at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) }
			darkInk := color.NRGBAModel.Convert(galleryInk).(color.NRGBA)
			lightEdge := color.NRGBAModel.Convert(galleryPaper).(color.NRGBA)
			require.Equal(t, darkInk, at(x, y), "the tip and center-line stay on the confirmed original photo point")
			require.Equal(t, lightEdge, at(x, y+3), "the outline must also surround the arrow tip")
			require.Equal(t, fixture.bottom, at(x, y+4), "the arrow must not expand further into source pixels")
			for _, y := range []int{frame.Min.Y + 100, frame.Min.Y + 450} {
				require.Equal(t, darkInk, at(x, y))
				require.Equal(t, lightEdge, at(x+3, y), "the outline must stay present across dark and light areas")
			}
		})
	}
}

// Install a receipt and object as produced by the pre-outline layout. Only
// this test reconstructs v1 artwork; the live path never re-renders it.
func storeGallerySingleStroke(t *testing.T, f *galleryMemory, font, renderer string) (GalleryRecord, GalleryConfirmRequest, []byte) {
	t.Helper()
	b := f.b
	req := GalleryConfirmRequest{ActionID: uuid.NewString(), BasisDigest: b.digestFor(renderer, font)}
	roles := b.availableGalleryRoles()
	var files [][]byte
	for _, role := range roles {
		slot, err := b.slot(role)
		require.NoError(t, err)
		var frame image.Rectangle
		sourcePNG, err := renderGalleryImage(role, f.raw, GalleryCopy{}, slot.Facts, &frame)
		require.NoError(t, err)
		edit := GallerySlotEdit{Role: role}
		if role == GalleryBenefit {
			edit.Copy.Lines = []GalleryCallout{{Text: "Visible feature", X: 500, Y: 720}}
			decoded, err := png.Decode(bytes.NewReader(sourcePNG))
			require.NoError(t, err)
			photo := image.NewNRGBA(decoded.Bounds())
			draw.Draw(photo, photo.Bounds(), decoded, image.Point{}, draw.Src)
			x, y := frame.Min.X+frame.Dx()/2, frame.Min.Y+frame.Dy()*720/1000
			segments := [][2]image.Point{
				{{X: 157, Y: 211}, {X: 157, Y: 230}},
				{{X: 157, Y: 230}, {X: x, Y: 230}},
				{{X: x, Y: 230}, {X: x, Y: y - 7}},
				{{X: x - 9, Y: y - 11}, {X: x, Y: y}},
				{{X: x + 9, Y: y - 11}, {X: x, Y: y}},
			}
			for _, segment := range segments {
				drawGalleryStroke(photo, segment[0], segment[1], galleryInk, 1)
			}
			var output bytes.Buffer
			require.NoError(t, png.Encode(&output, photo))
			sourcePNG = output.Bytes()
		}
		file := GalleryFile{Slot: role, Bytes: len(sourcePNG), Digest: deliveryHash(sourcePNG)}
		digest := deliveryDigest(struct {
			Basis string
			Copy  GalleryCopy
			File  GalleryFile
		}{req.BasisDigest, edit.Copy, file})
		req.Slots = append(req.Slots, GalleryReviewSlot{GallerySlotEdit: edit, Digest: digest})
		files = append(files, sourcePNG)
	}
	var approval *GalleryStoryboardApproval
	if b.StoryboardIdentity != "" {
		approval = &GalleryStoryboardApproval{Mode: GalleryStoryboardArchiveMode, Identity: b.StoryboardIdentity, Missing: []GalleryRole{}}
		for _, role := range GalleryRoles() {
			if !slices.Contains(roles, role) {
				approval.Missing = append(approval.Missing, role)
			}
		}
	}
	archive, manifest, err := buildGalleryArchive(roles, files)
	require.NoError(t, err)
	old := GalleryRecord{Source: b.Source, Basis: b, Claimed: true, RequestHash: galleryReviewHash(req, approval), GalleryReceipt: GalleryReceipt{
		ActionID: req.ActionID, Revision: 1, State: GalleryReady, BasisDigest: req.BasisDigest, Renderer: renderer, FontDigest: font, Slots: req.Slots,
		Manifest: manifest, StoryboardApproval: approval,
	}}
	old.Fingerprint = old.fingerprint()
	require.True(t, old.Valid())
	f.rows[old.ActionID], f.head = old, old.ActionID
	f.objects[old.ObjectKey()] = bytes.Clone(archive)
	return old, req, archive
}

func TestGalleryOutlineMigrationRequiresFreshReviewAndKeepsApprovedSiblings(t *testing.T) {
	for _, planned := range []bool{true, false} {
		name := "legacy"
		if planned {
			name = "storyboard"
		}
		t.Run(name, func(t *testing.T) {
			ctx, f, d := galleryFixture(t)
			if planned {
				f.b.StoryboardIdentity = deliveryHash([]byte("frozen plan authority"))
				f.b.StoryboardDigest = deliveryHash([]byte("plan stays byte-identical"))
				f.b.Slots[1].Input = nil
			}
			old, previous, archive := storeGallerySingleStroke(t, f, GalleryFontDigest(), galleryRendererSingleStroke)
			scope := f.b.Source.Scope
			save := func(in GalleryConfirmRequest) (GalleryRecord, error) {
				if old.StoryboardApproval != nil {
					return d.ConfirmStoryboard(ctx, scope, GalleryStoryboardConfirmRequest{GalleryConfirmRequest: in, Approval: *old.StoryboardApproval})
				}
				return d.Confirm(ctx, scope, in)
			}
			already, err := save(previous)
			require.NoError(t, err)
			require.Equal(t, old, already, "idempotent success returns the existing v1 receipt")
			require.Zero(t, f.puts)
			require.NotEqual(t, old.BasisDigest, f.b.Digest())
			stale := previous
			stale.ParentActionID, stale.ActionID = old.ActionID, uuid.NewString()
			_, err = save(stale)
			require.ErrorIs(t, err, ErrGalleryRendererChanged, "a previously unsubmitted v1 request cannot be newly confirmed")
			_, err = d.Preview(ctx, scope, GalleryPreviewRequest{BasisDigest: previous.BasisDigest, ParentActionID: old.ActionID, Edit: previous.Slots[0].GallerySlotEdit})
			require.ErrorIs(t, err, ErrGalleryRendererChanged)
			f.revoke = true
			_, err = save(stale)
			require.ErrorIs(t, err, ErrSourceApprovalForbidden)
			require.NotErrorIs(t, err, ErrGalleryRendererChanged, "loss of authorization is not proof that a submission is retired")
			f.revoke = false
			stale.BasisDigest = f.b.Digest()
			_, err = save(stale)
			require.ErrorIs(t, err, ErrGalleryChanged, "replacing only the basis digest cannot relabel v1 preview proofs")
			require.Zero(t, f.puts)
			current := stale
			current.Slots = nil
			reads := f.readers
			for _, slot := range old.Slots {
				p, err := d.Preview(ctx, scope, GalleryPreviewRequest{BasisDigest: current.BasisDigest, ParentActionID: old.ActionID, Edit: slot.GallerySlotEdit})
				require.NoError(t, err)
				require.NotEqual(t, slot.Digest, p.Digest)
				current.Slots = append(current.Slots, GalleryReviewSlot{GallerySlotEdit: slot.GallerySlotEdit, Digest: p.Digest})
			}
			require.Equal(t, 1, f.readers-reads, "only the benefits material needs re-rendering in the unchanged reviewed selection")
			reads = f.readers
			next, err := save(current)
			require.NoError(t, err)
			require.Equal(t, GalleryRendererVersion, next.Renderer)
			require.Equal(t, old.ActionID, next.ParentActionID)
			require.Equal(t, int64(2), next.Revision)
			require.Equal(t, 1, f.readers-reads)
			require.Equal(t, 1, f.puts)
			require.NotEqual(t, old.Manifest.Digest, next.Manifest.Digest)
			for i, item := range old.Manifest.Entries {
				if item.Slot == GalleryBenefit {
					require.NotEqual(t, item.Digest, next.Manifest.Entries[i].Digest)
					require.Equal(t, old.Slots[i].Copy, next.Slots[i].Copy)
				} else {
					require.Equal(t, item, next.Manifest.Entries[i])
				}
			}
			past, _, err := d.Download(ctx, scope, old.ActionID, f.b.availableGalleryRoles(), false)
			require.NoError(t, err)
			require.Equal(t, archive, past)
			repeat, err := save(current)
			require.NoError(t, err)
			require.Equal(t, next, repeat)
			require.Equal(t, 1, f.puts)
			originalReplay, err := save(previous)
			require.NoError(t, err)
			require.Equal(t, old, originalReplay, "the same v1 action still resolves to its own receipt after v2 saves")
			require.Equal(t, 1, f.puts)

		})
	}
}

func TestGalleryOutlineMigrationRejectsUnknownParentFontAndTamperedArchive(t *testing.T) {
	for _, negative := range []string{"unknown renderer", "old font", "tampered archive", "forged basis"} {
		t.Run(negative, func(t *testing.T) {
			ctx, f, d := galleryFixture(t)
			f.b.StoryboardIdentity = deliveryHash([]byte("frozen plan"))
			f.b.StoryboardDigest = deliveryHash([]byte("proof"))
			renderer, font := galleryRendererSingleStroke, GalleryFontDigest()
			if negative == "unknown renderer" {
				renderer = "shuomi-other-layout"
			}
			if negative == "old font" {
				font = deliveryHash([]byte("a different embedded font"))
			}
			old, _, _ := storeGallerySingleStroke(t, f, font, renderer)
			if negative == "tampered archive" {
				f.objects[old.ObjectKey()][10] ^= 1
			}
			if negative == "forged basis" {
				old.BasisDigest = deliveryHash([]byte("invented basis"))
				f.rows[old.ActionID] = old
			}
			_, err := d.Preview(ctx, f.b.Source.Scope, GalleryPreviewRequest{BasisDigest: f.b.Digest(), ParentActionID: old.ActionID, Edit: GallerySlotEdit{Role: GalleryMain}})
			require.Error(t, err)
			require.Zero(t, f.readers)
			require.Zero(t, f.puts)
		})
	}
}

func TestGalleryOutlineMigrationRechecksChangedSiblingEvidence(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	f.b.StoryboardIdentity = deliveryHash([]byte("bound plan"))
	f.b.StoryboardDigest = deliveryHash([]byte("bound story"))
	old, _, _ := storeGallerySingleStroke(t, f, GalleryFontDigest(), galleryRendererSingleStroke)
	f.b.Slots = slices.Clone(f.b.Slots)
	sameBytesNewWitness := *f.b.Slots[0].Input
	sameBytesNewWitness.OriginalID = uuid.NewString()
	f.b.Slots[0].Input = &sameBytesNewWitness
	p := GalleryPreviewRequest{BasisDigest: f.b.Digest(), ParentActionID: old.ActionID, Edit: GallerySlotEdit{Role: GalleryMain}}
	checked, err := d.Preview(ctx, f.b.Source.Scope, p)
	require.NoError(t, err)
	require.Equal(t, 1, f.readers, "matching PNG bytes do not bypass changed original evidence")
	require.Equal(t, old.Manifest.Entries[0].Digest, checked.File.Digest)
	sameBytesNewWitness.SHA256 = deliveryHash([]byte("different claimed source bytes"))
	p.BasisDigest = f.b.Digest()
	_, err = d.Preview(ctx, f.b.Source.Scope, p)
	require.ErrorIs(t, err, ErrGalleryChanged, "a mismatched new source hash must never use a frozen sibling as a substitute")
	require.Zero(t, f.puts)
}

func TestGalleryOutlineReviewGateUsesExactLegacyParent(t *testing.T) {
	_, f, _ := galleryFixture(t)
	old, _, _ := storeGallerySingleStroke(t, f, GalleryFontDigest(), galleryRendererSingleStroke)
	baseline := f.b
	require.True(t, baseline.CanReviewOutlinePredecessor(old))
	for name, edit := range map[string]func(*GalleryBasis){
		"different product version": func(b *GalleryBasis) { b.Source.Version++ },
		"different confirmed fact": func(b *GalleryBasis) {
			b.Slots = slices.Clone(b.Slots)
			b.Slots[4].Facts = []GalleryFact{{Label: "Color", Value: "Brown"}}
		},
		"different original input": func(b *GalleryBasis) {
			b.Slots = slices.Clone(b.Slots)
			in := *b.Slots[0].Input
			in.SHA256 = deliveryHash([]byte("new-photo"))
			b.Slots[0].Input = &in
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := baseline
			edit(&changed)
			require.False(t, changed.CanReviewOutlinePredecessor(old))
		})
	}
	for _, change := range []func(*GalleryRecord){
		func(g *GalleryRecord) { g.State = GalleryPending },
		func(g *GalleryRecord) { g.FontDigest = deliveryHash([]byte("other font")) },
		func(g *GalleryRecord) { g.Renderer = "unknown-renderer" },
		func(g *GalleryRecord) { g.StoryboardApproval = &GalleryStoryboardApproval{} },
	} {
		altered := old
		change(&altered)
		require.False(t, baseline.CanReviewOutlinePredecessor(altered))
	}
}
