package asset

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var galleryBackground = color.RGBA{250, 246, 238, 255}
var galleryInk = color.RGBA{49, 33, 23, 255}
var galleryPaper = color.RGBA{255, 252, 247, 255}

// GalleryFontDigest pins the two embedded Go fonts (BSD-3-Clause, included
// in the existing golang.org/x/image dependency). It is part of a preview
// identity, not a browser-selected font or fetched resource.
func GalleryFontDigest() string {
	return deliveryHash(bytes.Join([][]byte{goregular.TTF, gobold.TTF}, nil))
}

func galleryText(s string, limit int) bool {
	if len(s) > limit || strings.TrimSpace(s) != s || strings.ContainsAny(s, "<>") || strings.Contains(s, "://") {
		return false
	}
	// The first layout is English. Don't substitute glyphs, trim hidden content,
	// or make bidirectional marks authoritative in a review.
	for _, r := range s {
		if r < 32 || r > 126 {
			return false
		}
	}
	return true
}

func ValidGalleryFact(fact GalleryFact) bool {
	return fact.Label != "" && fact.Value != "" && galleryText(fact.Label, 24) && galleryText(fact.Value, 43)
}

func validateGalleryCopy(role GalleryRole, copy GalleryCopy, facts []GalleryFact) error {
	if !slices.Contains(galleryRoles[:], role) || !galleryText(copy.Title, 53) || len(copy.Lines) > 2 || len(facts) > 3 {
		return ErrGalleryInput
	}
	if role != GallerySpecs && len(facts) > 0 || role == GallerySpecs && len(copy.Lines) > 0 ||
		role == GalleryMain && (copy.Title != "" || len(copy.Lines) > 0) {
		return ErrGalleryInput
	}
	if role == GallerySpecs && len(facts) == 0 {
		return ErrGalleryIncomplete
	}
	for _, line := range copy.Lines {
		if line.Text == "" || !galleryText(line.Text, 41) {
			return ErrGalleryInput
		}
		if role != GalleryBenefit && (line.X != 0 || line.Y != 0) || role == GalleryBenefit && (line.X < 50 || line.X > 950 || line.Y < 50 || line.Y > 950) {
			return ErrGalleryInput
		}
	}
	known := map[string]bool{}
	for _, fact := range facts {
		if !ValidGalleryFact(fact) || known[fact.Label] {
			return ErrGalleryInput
		}
		known[fact.Label] = true
	}
	return nil
}

// RenderGalleryImage only paints a presentation over the exact authorized
// input. It does not change the input, plan, product or any existing receipt.
func RenderGalleryImage(role GalleryRole, source []byte, copy GalleryCopy, facts []GalleryFact) ([]byte, error) {
	return renderGalleryImage(role, source, copy, facts, nil)
}

func renderGalleryImage(role GalleryRole, source []byte, copy GalleryCopy, facts []GalleryFact, photoFrame *image.Rectangle) ([]byte, error) {
	return renderGalleryLayout(role, source, copy, facts, photoFrame, true)
}

func renderGalleryLayout(role GalleryRole, source []byte, copy GalleryCopy, facts []GalleryFact, photoFrame *image.Rectangle, outlined bool) ([]byte, error) {
	if err := validateGalleryCopy(role, copy, facts); err != nil {
		return nil, err
	}
	if role == GalleryMain {
		if direct, err := RenderImageDelivery(source, DeliveryEdit{Operation: DeliveryDirect}); err == nil {
			return direct, nil
		}
		return RenderImageDelivery(source, DeliveryEdit{Operation: DeliveryPad})
	}
	in, _, err := decodeDeliveryImage(source)
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, ImageDeliverySide, ImageDeliverySide))
	paint := func(r image.Rectangle, fill color.Color) {
		draw.Draw(out, r, image.NewUniform(fill), image.Point{}, draw.Src)
	}
	paint(out.Bounds(), galleryBackground)
	letPhoto := func(x, y, w, h int) image.Rectangle {
		b := in.Bounds()
		iw, ih := w, max(1, b.Dy()*w/b.Dx())
		if ih > h {
			iw, ih = max(1, b.Dx()*h/b.Dy()), h
		}
		left, top := x+(w-iw)/2, y+(h-ih)/2
		canvas := image.Rect(left, top, left+iw, top+ih)
		draw.CatmullRom.Scale(out, canvas, in, b, draw.Over, nil)
		return canvas
	}
	ink := image.NewUniform(galleryInk)
	paper := image.NewUniform(galleryPaper)
	print := func(text string, x, y, maxWidth, size int, bold bool, src image.Image) error {
		if text == "" {
			return nil
		}
		data := goregular.TTF
		if bold {
			data = gobold.TTF
		}
		ttf, err := opentype.Parse(data)
		if err != nil {
			return err
		}
		face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return err
		}
		defer face.Close()
		for _, r := range text {
			if _, ok := face.GlyphAdvance(r); !ok {
				return ErrGalleryInput
			}
		}
		pen := font.Drawer{Dst: out, Src: src, Face: face, Dot: fixed.P(x, y)}
		bounds, advance := pen.BoundString(text)
		// Ink bounds include the page offset; the advance is a local width.
		if bounds.Min.X.Ceil() < -3 || bounds.Max.X.Ceil() > x+maxWidth || advance.Ceil() > maxWidth {
			return ErrGalleryInput
		}
		pen.DrawString(text)
		return nil
	}
	title := copy.Title
	if title == "" {
		switch role {
		case GalleryScene:
			title = "At home"
		case GalleryBenefit:
			title = "Product features"
		case GalleryDetail:
			title = "A closer look"
		case GallerySpecs:
			title = "Product details"
		}
	}
	switch role {
	case GalleryBenefit:
		photo := letPhoto(42, 250, 940, 731)
		if photoFrame != nil {
			*photoFrame = photo
		}
		if err = print(title, 56, 107, 910, 56, true, ink); err != nil {
			return nil, err
		}
		var strokes [][2]image.Point
		for i, line := range copy.Lines {
			x := 52 + i*475
			// Lines stay within the user's chosen real source frame. A marker never
			// points at the page or an unrelated source when the aspect ratio varies.
			targetX, targetY := photo.Min.X+photo.Dx()*line.X/1000, photo.Min.Y+photo.Dy()*line.Y/1000
			if err = print(line.Text, x, 196, 440, 31, true, ink); err != nil {
				return nil, err
			}
			start := len(strokes)
			strokes = append(strokes,
				[2]image.Point{{X: x + 105, Y: 211}, {X: x + 105, Y: 230}},
				[2]image.Point{{X: x + 105, Y: 230}, {X: targetX, Y: 230}},
				[2]image.Point{{X: targetX, Y: 230}, {X: targetX, Y: max(235, targetY-7)}},
				[2]image.Point{{X: targetX - 9, Y: targetY - 11}, {X: targetX, Y: targetY}},
				[2]image.Point{{X: targetX + 9, Y: targetY - 11}, {X: targetX, Y: targetY}},
			)
			if !outlined {
				for _, segment := range strokes[start:] {
					drawGalleryStroke(out, segment[0], segment[1], galleryInk, 1)
				}
			}
		}
		// Trace the same coordinates twice, including both arrowhead legs.
		// Outline all paths before the dark cores so a join never erases ink.
		if outlined {
			for _, line := range strokes {
				drawGalleryStroke(out, line[0], line[1], galleryPaper, 3)
			}
		}
		if outlined {
			for _, line := range strokes {
				drawGalleryStroke(out, line[0], line[1], galleryInk, 1)
			}
		}
	case GallerySpecs:
		letPhoto(56, 152, 912, 455)
		if err = print(title, 56, 109, 908, 56, true, ink); err != nil {
			return nil, err
		}
		paint(image.Rect(0, 630, 1024, 1024), color.RGBA{240, 225, 207, 255})
		printSpec := func(text string, x, y, width int, bold bool) error {
			original := print(text, x, y, width, 35, bold, ink)
			if original != ErrGalleryInput {
				return original
			}
			return drawGallerySpecOverflow(out, ink, text, x, y, width, bold)
		}
		for i, fact := range facts {
			y := 708 + i*110
			paint(image.Rect(56, y+30, 968, y+32), color.RGBA{204, 182, 159, 255})
			if err = printSpec(fact.Label, 56, y, 280, false); err != nil {
				return nil, err
			}
			if err = printSpec(fact.Value, 363, y, 605, true); err != nil {
				return nil, err
			}
		}
	default:
		letPhoto(0, 0, 1024, 771)
		paint(image.Rect(0, 771, 1024, 1024), galleryInk)
		if err = print(title, 56, 860, 910, 61, true, paper); err != nil {
			return nil, err
		}
		for i, line := range copy.Lines {
			if err = print(line.Text, 56, 922+i*56, 910, 33, false, paper); err != nil {
				return nil, err
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, out); err != nil {
		return nil, err
	}
	if err := validateDeliveredPNG(b.Bytes()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func drawGalleryStroke(img *image.NRGBA, a, b image.Point, c color.RGBA, radius int) {
	dx, dy := b.X-a.X, b.Y-a.Y
	n := max(absGallery(dx), absGallery(dy), 1)
	for i := 0; i <= n; i++ {
		x, y := a.X+dx*i/n, a.Y+dy*i/n
		for j := -radius; j <= radius; j++ {
			for k := -radius; k <= radius; k++ {
				img.Set(x+j, y+k, c)
			}
		}
	}
}
func absGallery(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
