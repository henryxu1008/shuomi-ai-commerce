package asset

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// PrepareImageAnalysisCopy fits one raster within a model's input limits. It
// uses the delivery decoder's bounded raster and metadata checks before
// re-encoding. The source bytes are never modified.
func PrepareImageAnalysisCopy(raw []byte, maxSide, maxBytes int) ([]byte, error) {
	if maxSide < 1 || maxSide > deliveryMaxInputSide || maxBytes < 1 || maxBytes > ImageDeliveryInputLimit {
		return nil, ErrDeliveryImage
	}
	src, _, err := decodeDeliveryImage(raw)
	if err != nil {
		return nil, err
	}
	size := src.Bounds().Size()
	long := max(size.X, size.Y)
	side := min(long, maxSide)
	floor := min(side, 512)
	for {
		width := max(1, (size.X*side+long/2)/long)
		height := max(1, (size.Y*side+long/2)/long)
		raster := image.NewNRGBA(image.Rect(0, 0, width, height))
		draw.CatmullRom.Scale(raster, raster.Bounds(), src, src.Bounds(), draw.Src, nil)
		var out bytes.Buffer
		if raster.Opaque() {
			err = jpeg.Encode(&out, raster, &jpeg.Options{Quality: 88})
		} else {
			err = png.Encode(&out, raster)
		}
		if err != nil {
			return nil, err
		}
		if out.Len() <= maxBytes {
			return out.Bytes(), nil
		}
		if side == floor {
			return nil, ErrDeliverySize
		}
		side = max(floor, side*3/4)
	}
}
