package asset

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImageAnalysisCopyPreservesTransparencyAndAspectRatio(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1200, 600))
	src.SetNRGBA(10, 10, color.NRGBA{R: 150, A: 255})
	var source bytes.Buffer
	require.NoError(t, png.Encode(&source, src))
	original := bytes.Clone(source.Bytes())
	data, err := PrepareImageAnalysisCopy(source.Bytes(), 1000, 32<<10)
	require.NoError(t, err)
	decoded, format, err := image.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, "png", format)
	require.Equal(t, image.Pt(1000, 500), decoded.Bounds().Size())
	_, _, _, alpha := decoded.At(500, 250).RGBA()
	require.Zero(t, alpha)
	require.Equal(t, original, source.Bytes())

	_, err = PrepareImageAnalysisCopy(source.Bytes(), 1000, 32)
	require.ErrorIs(t, err, ErrDeliverySize)
	damaged := bytes.Clone(original)
	damaged[len(damaged)-4] ^= 1
	_, err = PrepareImageAnalysisCopy(damaged, 1000, 32<<10)
	require.ErrorIs(t, err, ErrDeliveryImage)
}
