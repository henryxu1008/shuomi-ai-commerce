package asset

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"

	"golang.org/x/image/draw"
)

const (
	ImageDeliverySide         = 1024
	ImageDeliveryFileLimit    = 3 << 20
	ImageDeliveryInputLimit   = 8 << 20
	ImageDeliveryArchiveLimit = 3*ImageDeliveryFileLimit + 64<<10
	ImageDeliverySpec         = "product-image-square-png-v1"

	deliveryMaxInputSide   = 4096
	deliveryMaxInputPixels = 8 << 20
	deliveryRenderer       = "go-square-v1"
)

var (
	ErrDeliveryImage  = errors.New("unsupported delivery image")
	ErrDeliveryDirect = errors.New("image does not match direct delivery specification")
	ErrDeliveryCrop   = errors.New("invalid delivery crop or insufficient native pixels")
	ErrDeliverySize   = errors.New("delivery file exceeds byte limit")
)

type DeliveryOperation string

const (
	DeliveryDirect DeliveryOperation = "direct"
	DeliveryCrop   DeliveryOperation = "crop"
	DeliveryPad    DeliveryOperation = "pad"
)

type DeliveryEdit struct {
	Operation DeliveryOperation `json:"operation"`
	X         int               `json:"x,omitempty"`
	Y         int               `json:"y,omitempty"`
	Side      int               `json:"side,omitempty"`
}

func (edit DeliveryEdit) valid() bool {
	switch edit.Operation {
	case DeliveryDirect, DeliveryPad:
		return edit.X == 0 && edit.Y == 0 && edit.Side == 0
	case DeliveryCrop:
		return edit.X >= 0 && edit.X <= deliveryMaxInputSide && edit.Y >= 0 && edit.Y <= deliveryMaxInputSide &&
			edit.Side >= ImageDeliverySide && edit.Side <= deliveryMaxInputSide
	default:
		return false
	}
}

// RenderImageDelivery never resamples a direct delivery or upscales input pixels.
func RenderImageDelivery(raw []byte, edit DeliveryEdit) ([]byte, error) {
	if !edit.valid() {
		return nil, ErrDeliveryCrop
	}
	img, kind, err := decodeDeliveryImage(raw)
	if err != nil {
		return nil, err
	}
	source := img.Bounds()
	target := image.Rect(0, 0, ImageDeliverySide, ImageDeliverySide)
	if edit.Operation == DeliveryDirect {
		if kind != "png" || raw[24] != 8 || source.Size() != target.Size() {
			return nil, ErrDeliveryDirect
		}
		if len(raw) > ImageDeliveryFileLimit {
			return nil, ErrDeliverySize
		}
		return raw, nil
	}

	out := image.NewNRGBA(target)
	if edit.Operation == DeliveryCrop {
		source = image.Rect(edit.X, edit.Y, edit.X+edit.Side, edit.Y+edit.Side).Add(source.Min)
		if !source.In(img.Bounds()) {
			return nil, ErrDeliveryCrop
		}
	} else {
		w, h := source.Dx(), source.Dy()
		long := max(w, h)
		side := min(long, ImageDeliverySide)
		width := max(1, (w*side+long/2)/long)
		height := max(1, (h*side+long/2)/long)
		x, y := (ImageDeliverySide-width)/2, (ImageDeliverySide-height)/2
		target = image.Rect(x, y, x+width, y+height)
		background := image.NewUniform(color.NRGBA{R: 248, G: 248, B: 248, A: 255})
		draw.Draw(out, out.Bounds(), background, image.Point{}, draw.Src)
	}
	op := draw.Src
	if edit.Operation == DeliveryPad {
		op = draw.Over
	}
	draw.CatmullRom.Scale(out, target, img, source, op, nil)
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		return nil, err
	}
	data := b.Bytes()
	if err := validateDeliveredPNG(data); err != nil {
		return nil, err
	}
	return data, nil
}

func validateDeliveredPNG(raw []byte) error {
	if len(raw) > ImageDeliveryFileLimit {
		return ErrDeliverySize
	}
	img, kind, err := decodeDeliveryImage(raw)
	if err != nil || kind != "png" || raw[24] != 8 || img.Bounds().Size() != (image.Point{X: ImageDeliverySide, Y: ImageDeliverySide}) {
		return ErrDeliveryImage
	}
	return nil
}

func decodeDeliveryImage(raw []byte) (image.Image, string, error) {
	if len(raw) == 0 || len(raw) > ImageDeliveryInputLimit {
		return nil, "", ErrDeliverySize
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > deliveryMaxInputSide || cfg.Height > deliveryMaxInputSide ||
		cfg.Width*cfg.Height > deliveryMaxInputPixels {
		return nil, "", ErrDeliveryImage
	}
	var img image.Image
	switch kind {
	case "png":
		if !validDeliveryPNGMetadata(raw) {
			return nil, "", ErrDeliveryImage
		}
		img, err = png.Decode(bytes.NewReader(raw))
	case "jpeg":
		if cfg.ColorModel == color.CMYKModel || !validDeliveryJPEGMetadata(raw) {
			return nil, "", ErrDeliveryImage
		}
		img, err = jpeg.Decode(bytes.NewReader(raw))
	default:
		return nil, "", ErrDeliveryImage
	}
	if err != nil || img.Bounds().Size() != (image.Point{X: cfg.Width, Y: cfg.Height}) {
		return nil, "", ErrDeliveryImage
	}
	return img, kind, nil
}

// The decoder handles pixel format and CRCs. This walk also rejects animated,
// unsupported color-space and orientation metadata, and data after IEND.
func validDeliveryPNGMetadata(raw []byte) bool {
	if len(raw) < 33 || raw[24] > 8 {
		return false
	}
	srgbChromaticities := [8]uint32{31270, 32900, 64000, 33000, 30000, 60000, 15000, 6000}
	for chunks := raw[8:]; len(chunks) >= 12; {
		size := int(binary.BigEndian.Uint32(chunks[:4]))
		if size < 0 || size > len(chunks)-12 {
			return false
		}
		data := chunks[8 : 8+size]
		switch string(chunks[4:8]) {
		case "acTL", "fcTL", "fdAT", "iCCP", "cICP", "mDCv", "cLLi":
			return false
		case "gAMA":
			if len(data) != 4 || binary.BigEndian.Uint32(data) != 45455 {
				return false
			}
		case "cHRM":
			if len(data) != 32 {
				return false
			}
			for i, expected := range srgbChromaticities {
				if binary.BigEndian.Uint32(data[i*4:]) != expected {
					return false
				}
			}
		case "sRGB":
			if len(data) != 1 || data[0] > 3 {
				return false
			}
		case "eXIf":
			if !uprightDeliveryEXIF(data) {
				return false
			}
		case "IEND":
			return size == 0 && len(chunks) == 12
		}
		chunks = chunks[size+12:]
	}
	return false
}

func validDeliveryJPEGMetadata(raw []byte) bool {
	const iccMarker = "ICC_PROFILE"
	const iccHeader = iccMarker + "\x00"
	const maxProfileBytes = 3144
	var profileSegments [256][]byte
	var segmentCount, storedSegments, profileBytes int
	for segments := raw[2:]; len(segments) >= 4; {
		if segments[0] != 0xff {
			return false
		}
		if segments[1] == 0xff {
			segments = segments[1:]
			continue
		}
		marker := segments[1]
		size := int(binary.BigEndian.Uint16(segments[2:4]))
		if size < 2 || size > len(segments)-2 {
			return false
		}
		data := segments[4 : 2+size]
		if marker == 0xe1 {
			const xmp = "http://ns.adobe.com/xap/1.0/\x00"
			switch {
			case bytes.HasPrefix(data, []byte("Exif\x00\x00")):
				if !uprightDeliveryEXIF(data[6:]) {
					return false
				}
			case bytes.HasPrefix(data, []byte(xmp)):
				if !uprightDeliveryXMP(data[len(xmp):]) {
					return false
				}
			default:
				return false
			}
		}
		if marker == 0xe2 {
			switch {
			case bytes.HasPrefix(data, []byte("MPF\x00")):
				return false
			case bytes.HasPrefix(data, []byte(iccMarker)):
				if len(data) <= len(iccHeader)+2 || !bytes.HasPrefix(data, []byte(iccHeader)) {
					return false
				}
				sequence, count := int(data[len(iccHeader)]), int(data[len(iccHeader)+1])
				chunk := data[len(iccHeader)+2:]
				if sequence == 0 || sequence > count || (segmentCount != 0 && segmentCount != count) ||
					profileSegments[sequence] != nil || len(chunk) > maxProfileBytes-profileBytes {
					return false
				}
				segmentCount = count
				profileSegments[sequence] = chunk
				storedSegments++
				profileBytes += len(chunk)
			}
		}
		if marker == 0xda {
			if segmentCount == 0 {
				return true
			}
			if segmentCount != storedSegments {
				return false
			}
			profileHash := sha256.New()
			for _, chunk := range profileSegments[1 : segmentCount+1] {
				profileHash.Write(chunk)
			}
			// The Go decoder does not transform ICC colors. Only admit exact,
			// independently identifiable standard sRGB encodings into this path.
			switch hex.EncodeToString(profileHash.Sum(nil)) {
			case "2b3aa1645779a9e634744faf9b01e9102b0c9b88fd6deced7934df86b949af7e", // Windows sRGB Color Space Profile, IEC 61966-2-1.
				"384b832de3412066743b52a75ee906b6fb9fb8d9e09e936fc2c43223815c6e0a", // ICC sRGB2014 v2.
				"674784321fec65ae80128004b27b883f020442c96f0481e525713bbf4b1a70c6": // Canon sRGB v1.31.
				return true
			default:
				return false
			}
		}
		segments = segments[2+size:]
	}
	return false
}

func uprightDeliveryXMP(raw []byte) bool {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	requiresSRGB := func(name xml.Name) bool {
		return name.Space == "http://ns.adobe.com/tiff/1.0/" && name.Local == "Orientation" ||
			name.Space == "http://ns.adobe.com/exif/1.0/" && name.Local == "ColorSpace"
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			return errors.Is(err, io.EOF)
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attr := range start.Attr {
			if requiresSRGB(attr.Name) && strings.TrimSpace(attr.Value) != "1" {
				return false
			}
		}
		if requiresSRGB(start.Name) {
			var value string
			if decoder.DecodeElement(&value, &start) != nil || strings.TrimSpace(value) != "1" {
				return false
			}
		}
	}
}

// Only the first TIFF directory controls the orientation of the main image.
// Metadata is never applied to pixels, and malformed orientation is rejected.
func uprightDeliveryEXIF(raw []byte) bool {
	if len(raw) < 8 {
		return false
	}
	var order binary.ByteOrder
	switch string(raw[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return false
	}
	if order.Uint16(raw[2:4]) != 42 {
		return false
	}
	entries, valid := deliveryTIFFDirectory(raw, order, order.Uint32(raw[4:8]))
	if !valid {
		return false
	}
	orientationSeen, exifSeen := false, false
	for len(entries) != 0 {
		entry := entries[:12]
		entries = entries[12:]
		switch order.Uint16(entry) {
		case 0x0112:
			if orientationSeen || order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 || order.Uint16(entry[8:]) != 1 {
				return false
			}
			orientationSeen = true
		case 0x8769:
			if exifSeen || order.Uint16(entry[2:]) != 4 || order.Uint32(entry[4:]) != 1 {
				return false
			}
			exifSeen = true
			colors, valid := deliveryTIFFDirectory(raw, order, order.Uint32(entry[8:]))
			if !valid {
				return false
			}
			for len(colors) != 0 {
				tag := colors[:12]
				colors = colors[12:]
				if order.Uint16(tag) == 0xa001 && (order.Uint16(tag[2:]) != 3 || order.Uint32(tag[4:]) != 1 || order.Uint16(tag[8:]) != 1) {
					return false
				}
			}
		}
	}
	return true
}

func deliveryTIFFDirectory(raw []byte, order binary.ByteOrder, offset uint32) ([]byte, bool) {
	if offset < 8 || uint64(offset) > uint64(len(raw)-2) {
		return nil, false
	}
	count := int(order.Uint16(raw[offset:]))
	entries := raw[offset+2:]
	if count > len(entries)/12 {
		return nil, false
	}
	return entries[:count*12], true
}
