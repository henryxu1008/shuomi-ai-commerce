package asset

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
)

func TestGallerySpecsPreservesExistingShortPNG(t *testing.T) {
	source := galleryTestSource(t)
	data, err := RenderGalleryImage(GallerySpecs, source, GalleryCopy{Title: "Product details"}, []GalleryFact{{Label: "Color", Value: "Camel"}})
	require.NoError(t, err)
	require.Equal(t, "feb728ea327bfc55fd49283438db574ba1f45483263f6c4148adef84f266a14c", deliveryHash(data))
}

func TestGallerySpecsLaysOutAllConfirmedRows(t *testing.T) {
	source := galleryTestSource(t)
	facts := []GalleryFact{
		{Label: "Material", Value: "100% recycled polyester with cotton lining"},
		{Label: strings.Repeat("W", 24), Value: strings.Repeat("W", 43)},
		{Label: "Finish", Value: "Finish with softly brushed cotton trim"},
	}
	for _, item := range facts {
		require.True(t, ValidGalleryFact(item))
	}
	for _, item := range facts[:2] {
		t.Run(item.Value, func(t *testing.T) {
			_, err := RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, []GalleryFact{item})
			require.NoError(t, err)
		})
	}
	data, err := RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, facts)
	require.NoError(t, err)
	same, err := RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, facts)
	require.NoError(t, err)
	require.Equal(t, data, same)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1024, 1024), img.Bounds())
	for i := range facts {
		y := 708 + i*110
		ink := 0
		minY := max(630, y-78)
		for cy := minY; cy < y+30; cy++ {
			for x := 363; x < 968; x++ {
				if color.RGBAModel.Convert(img.At(x, cy)) == galleryInk {
					ink++
				}
			}
		}
		require.Positive(t, ink, "confirmed value %d absent", i)
		separator := img.At(56, y+30)
		for x := 56; x < 968; x++ {
			require.Equal(t, separator, img.At(x, y+30), "row separator overwritten")
		}
	}
}

func TestGallerySpecsOverflowKeepsEveryCharacter(t *testing.T) {
	const reviewed = "100% recycled polyester with cotton lining"
	ttf, err := opentype.Parse(gobold.TTF)
	require.NoError(t, err)
	full, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 35, DPI: 72, Hinting: font.HintingNone})
	require.NoError(t, err)
	defer full.Close()
	for _, value := range []string{reviewed, strings.Repeat("W", 43)} {
		bounds, adv := font.BoundString(full, value)
		require.Greater(t, max(bounds.Max.X.Ceil(), adv.Ceil()), 605, "overflow exists without the #2108 coordinate bug")
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 31, DPI: 72, Hinting: font.HintingNone})
	require.NoError(t, err)
	defer face.Close()
	lines := gallerySpecLines(face, reviewed, 605, true)
	require.Equal(t, reviewed, strings.Join(lines, ""))
	require.GreaterOrEqual(t, len(lines), 2)
	for _, line := range lines[:len(lines)-1] {
		require.True(t, strings.HasSuffix(line, " "))
	}
	ref := strings.Repeat("W", 43)
	lines = gallerySpecLines(face, ref, 605, true)
	require.Equal(t, ref, strings.Join(lines, ""))
	require.Len(t, lines, 3)
	require.True(t, gallerySpecInkFits(face, lines, 605, 708))
}

func TestGallerySpecsCannotConfirmAnUnseenPNG(t *testing.T) {
	ctx, f, d := galleryFixture(t)
	old := galleryReview(t, ctx, f, d, "", "Product features")
	f.b.Slots[4].Facts[0].Value = "100% recycled polyester with cotton lining"
	exact := galleryReview(t, ctx, f, d, "", "Product features")
	forged := exact
	forged.Slots = append([]GalleryReviewSlot(nil), exact.Slots...)
	forged.Slots[4].Digest = old.Slots[4].Digest
	_, err := d.Confirm(ctx, f.b.Source.Scope, forged)
	require.ErrorIs(t, err, ErrGalleryChanged)
	require.Zero(t, f.puts)
	ready, err := d.Confirm(ctx, f.b.Source.Scope, exact)
	require.NoError(t, err)
	require.Equal(t, GalleryReady, ready.State)
	require.Equal(t, exact.Slots[4].Digest, ready.Slots[4].Digest)
	want, err := RenderGalleryImage(GallerySpecs, f.raw, GalleryCopy{}, f.b.Slots[4].Facts)
	require.NoError(t, err)
	require.Equal(t, deliveryHash(want), ready.Manifest.Entries[4].Digest)
	require.Equal(t, 1, f.puts)
}
