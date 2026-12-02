package asset

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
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
	_, err = RenderImageDelivery(deliveryFixture(t, 900, 700), DeliveryEdit{Operation: DeliveryPad})
	require.ErrorIs(t, err, ErrDeliveryCrop)
	_, err = RenderImageDelivery(input[:len(input)-8], DeliveryEdit{Operation: DeliveryPad})
	require.ErrorIs(t, err, ErrDeliveryImage)
	_, err = RenderImageDelivery(append(input, []byte("trailing payload")...), DeliveryEdit{Operation: DeliveryPad})
	require.ErrorIs(t, err, ErrDeliveryImage)
}
