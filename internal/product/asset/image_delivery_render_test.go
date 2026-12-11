package asset

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func deliveryFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(m, m.Bounds(), image.NewUniform(color.RGBA{22, 43, 58, 255}), image.Point{}, draw.Src)
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, m))
	return b.Bytes()
}

func TestImageDeliveryRendersSelectedPixels(t *testing.T) {
	input := deliveryFixture(t, 1600, 1200)
	direct := deliveryFixture(t, 1024, 1024)
	got, err := RenderImageDelivery(direct, DeliveryEdit{Operation: DeliveryDirect})
	require.NoError(t, err)
	require.Equal(t, direct, got)

	padded, err := RenderImageDelivery(input, DeliveryEdit{Operation: DeliveryPad})
	require.NoError(t, err)
	reader, err := png.Decode(bytes.NewReader(padded))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1024, 1024), reader.Bounds())
	require.Equal(t, color.RGBA{248, 248, 248, 255}, color.RGBAModel.Convert(reader.At(512, 127)))
	require.Equal(t, color.RGBA{22, 43, 58, 255}, color.RGBAModel.Convert(reader.At(512, 128)))
	require.Equal(t, color.RGBA{22, 43, 58, 255}, color.RGBAModel.Convert(reader.At(512, 895)))
	require.Equal(t, color.RGBA{248, 248, 248, 255}, color.RGBAModel.Convert(reader.At(512, 896)))

	edit := DeliveryEdit{Operation: DeliveryCrop, X: 400, Y: 10, Side: 1100}
	cropped, err := RenderImageDelivery(input, edit)
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(cropped))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1024, 1024), img.Bounds())
	require.Equal(t, color.RGBA{22, 43, 58, 255}, color.RGBAModel.Convert(img.At(0, 0)))
	again, err := RenderImageDelivery(input, edit)
	require.NoError(t, err)
	require.Equal(t, cropped, again)
}

func TestImageDeliveryRejectsUnusablePixels(t *testing.T) {
	input := deliveryFixture(t, 1300, 1200)
	_, err := RenderImageDelivery(input, DeliveryEdit{Operation: DeliveryCrop, X: 300, Side: 1024})
	require.ErrorIs(t, err, ErrDeliveryCrop)
	_, err = RenderImageDelivery(input, DeliveryEdit{Operation: DeliveryCrop, Side: 1000})
	require.ErrorIs(t, err, ErrDeliveryCrop)
	_, err = RenderImageDelivery(input, DeliveryEdit{Operation: DeliveryDirect})
	require.ErrorIs(t, err, ErrDeliveryDirect)
	_, err = RenderImageDelivery(input[:len(input)-8], DeliveryEdit{Operation: DeliveryPad})
	require.ErrorIs(t, err, ErrDeliveryImage)
	_, err = RenderImageDelivery(append(input, []byte("trailing payload")...), DeliveryEdit{Operation: DeliveryPad})
	require.ErrorIs(t, err, ErrDeliveryImage)
}

func TestImageDeliveryPadsSmallSRGBJPEGWithoutResampling(t *testing.T) {
	// Unmodified ICC v2 reference profile, distributed under ICC Profile Library terms.
	// https://registry.color.org/rgb-registry/srgbprofiles
	profile, err := os.ReadFile("testdata/sRGB2014.icc")
	require.NoError(t, err)
	original := image.NewRGBA(image.Rect(0, 0, 1000, 1000))
	draw.Draw(original, original.Bounds(), image.NewUniform(color.RGBA{23, 44, 61, 255}), image.Point{}, draw.Src)
	var encoded bytes.Buffer
	require.NoError(t, jpeg.Encode(&encoded, original, nil))
	raw := encoded.Bytes()
	buildJPEG := func(chunks ...[]byte) []byte {
		var result bytes.Buffer
		result.Write(raw[:2])
		for _, chunk := range chunks {
			result.Write([]byte{0xff, 0xe2})
			result.Write(binary.BigEndian.AppendUint16(nil, uint16(2+len(chunk))))
			result.Write(chunk)
		}
		result.Write(raw[2:])
		return result.Bytes()
	}
	segment := func(sequence, count byte, data []byte) []byte {
		return append([]byte("ICC_PROFILE\x00"), append([]byte{sequence, count}, data...)...)
	}
	edit := DeliveryEdit{Operation: DeliveryPad}
	out, err := RenderImageDelivery(buildJPEG(segment(1, 1, profile)), edit)
	require.NoError(t, err)
	plain, err := RenderImageDelivery(raw, edit)
	require.NoError(t, err)
	require.Equal(t, plain, out)
	split, err := RenderImageDelivery(buildJPEG(segment(2, 2, profile[1500:]), segment(1, 2, profile[:1500])), edit)
	require.NoError(t, err)
	require.Equal(t, plain, split)
	padded, err := png.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	native, err := jpeg.Decode(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1024, 1024), padded.Bounds())
	require.Equal(t, color.RGBA{248, 248, 248, 255}, color.RGBAModel.Convert(padded.At(11, 512)))
	require.Equal(t, color.RGBAModel.Convert(native.At(0, 500)), color.RGBAModel.Convert(padded.At(12, 512)))
	require.Equal(t, color.RGBAModel.Convert(native.At(999, 500)), color.RGBAModel.Convert(padded.At(1011, 512)))
	require.Equal(t, color.RGBA{248, 248, 248, 255}, color.RGBAModel.Convert(padded.At(1012, 512)))

	badProfile := bytes.Clone(profile)
	badProfile[len(badProfile)-1] ^= 1
	for _, invalid := range [][][]byte{
		{segment(1, 1, badProfile)},
		{segment(1, 2, profile[:1500])},
		{segment(1, 1, profile), segment(1, 1, profile)},
		{segment(1, 2, profile[:1500]), segment(2, 3, profile[1500:])},
		{segment(1, 1, profile), []byte("MPF\x00")},
	} {
		_, err := RenderImageDelivery(buildJPEG(invalid...), edit)
		require.ErrorIs(t, err, ErrDeliveryImage)
	}
}
