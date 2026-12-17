package asset

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func galleryTestSource(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{190, uint8(x), uint8(y), 255})
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

func TestGalleryRendererPinsEnglishTypographyAndOnlyRendersVerifiedSpecs(t *testing.T) {
	source := galleryTestSource(t)
	first, err := RenderGalleryImage(GalleryBenefit, source, GalleryCopy{Title: "Comfort in the details", Lines: []GalleryCallout{{Text: "Closed toe", X: 350, Y: 540}}}, nil)
	require.NoError(t, err)
	same, err := RenderGalleryImage(GalleryBenefit, source, GalleryCopy{Title: "Comfort in the details", Lines: []GalleryCallout{{Text: "Closed toe", X: 350, Y: 540}}}, nil)
	require.NoError(t, err)
	require.Equal(t, first, same)
	config, err := png.DecodeConfig(bytes.NewReader(first))
	require.NoError(t, err)
	require.Equal(t, 1024, config.Width)
	require.Equal(t, 1024, config.Height)
	changed, err := RenderGalleryImage(GalleryBenefit, source, GalleryCopy{Title: "Made for home"}, nil)
	require.NoError(t, err)
	require.NotEqual(t, deliveryHash(first), deliveryHash(changed))
	_, err = RenderGalleryImage(GallerySpecs, source, GalleryCopy{Title: "Product details"}, nil)
	require.ErrorIs(t, err, ErrGalleryIncomplete)
	_, err = RenderGalleryImage(GallerySpecs, source, GalleryCopy{Title: "Product details"}, []GalleryFact{{Label: "Color", Value: "Camel"}})
	require.NoError(t, err)
	for _, title := range []string{"\u202eCamel", "商品详情", "https://ignored.invalid", "<title>", "Long long long long long long long long long long long title"} {
		_, err = RenderGalleryImage(GalleryScene, source, GalleryCopy{Title: title}, nil)
		require.Error(t, err, "%q should fail rather than becoming a misleading export", title)
	}
	_, err = RenderGalleryImage(GalleryMain, source, GalleryCopy{Title: "Not on the main shot"}, nil)
	require.Error(t, err)
}

func TestGalleryImagesPackageVerifiesCompleteFrozenPackBeforeServingSelection(t *testing.T) {
	source := galleryTestSource(t)
	keys := GalleryRoles()
	shots := make([][]byte, 0, len(keys))
	for _, key := range keys {
		var facts []GalleryFact
		if key == GallerySpecs {
			facts = []GalleryFact{{Label: "Color", Value: "Camel"}}
		}
		shot, err := RenderGalleryImage(key, source, GalleryCopy{}, facts)
		require.NoError(t, err)
		shots = append(shots, shot)
	}
	pack, manifest, err := buildGalleryArchive(keys, shots)
	require.NoError(t, err)
	restored, err := readGalleryArchive(manifest, pack)
	require.NoError(t, err)
	require.Equal(t, shots, restored)
	selected, _, err := buildGalleryArchive([]GalleryRole{GalleryMain, GalleryBenefit}, [][]byte{restored[0], restored[2]})
	require.NoError(t, err)
	archive, err := zip.NewReader(bytes.NewReader(selected), int64(len(selected)))
	require.NoError(t, err)
	require.Len(t, archive.File, 2)
	require.Equal(t, "01-main.png", archive.File[0].Name)
	require.Equal(t, "03-benefits.png", archive.File[1].Name)
	open, err := archive.File[1].Open()
	require.NoError(t, err)
	png, err := io.ReadAll(open)
	require.NoError(t, err)
	require.NoError(t, open.Close())
	require.Equal(t, deliveryHash(shots[2]), deliveryHash(png))
	wrong := manifest
	wrong.Entries[0].Digest = deliveryHash(shots[2])
	_, err = readGalleryArchive(wrong, pack)
	require.ErrorIs(t, err, ErrDeliveryArchive)
	_, _, err = buildGalleryArchive([]GalleryRole{GalleryBenefit, GalleryMain}, [][]byte{restored[2], restored[0]})
	require.ErrorIs(t, err, ErrGalleryInput)
}

func TestGalleryRendererMeasuresLocalColumnWidths(t *testing.T) {
	source := galleryTestSource(t)
	t.Run("second feature starts to the right of a column width", func(t *testing.T) {
		copy := GalleryCopy{Title: "From toe to heel", Lines: []GalleryCallout{
			{Text: "Closed toe", X: 201, Y: 583},
			{Text: "Open heel", X: 783, Y: 500},
		}}
		_, err := RenderGalleryImage(GalleryBenefit, source, copy, nil)
		require.NoError(t, err)
		copy.Lines[1].Text = strings.Repeat("W", 20)
		require.NoError(t, validateGalleryCopy(GalleryBenefit, copy, nil))
		_, err = RenderGalleryImage(GalleryBenefit, source, copy, nil)
		require.ErrorIs(t, err, ErrGalleryInput)
	})
	t.Run("specification value uses its entire column and wraps when valid", func(t *testing.T) {
		facts := []GalleryFact{{Label: "Style", Value: "Closed toe, open back"}}
		_, err := RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, facts)
		require.NoError(t, err)
		facts[0].Value = strings.Repeat("W", 24)
		require.NoError(t, validateGalleryCopy(GallerySpecs, GalleryCopy{}, facts))
		_, err = RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, facts)
		require.NoError(t, err)
		facts[0].Value = strings.Repeat("W", 44)
		_, err = RenderGalleryImage(GallerySpecs, source, GalleryCopy{}, facts)
		require.ErrorIs(t, err, ErrGalleryInput)
	})
	t.Run("a leading overhang inside the canvas remains valid", func(t *testing.T) {
		_, err := RenderGalleryImage(GalleryScene, source, GalleryCopy{Title: "just at home"}, nil)
		require.NoError(t, err)
	})
}
