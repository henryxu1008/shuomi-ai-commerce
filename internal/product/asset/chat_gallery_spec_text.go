package asset

import (
	"image"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// A previously admitted one-line spec bypasses this function; preserve its
// exact ink and preview hash. This fallback cannot replace a previously
// confirmable PNG. Confirm still checks the exact PNG digest for every slot.
func drawGallerySpecOverflow(dst *image.NRGBA, src image.Image, text string, x, y, width int, bold bool) error {
	data := goregular.TTF
	if bold {
		data = gobold.TTF
	}
	ttf, err := opentype.Parse(data)
	if err != nil {
		return err
	}
	for _, size := range []int{35, 31} {
		face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return err
		}
		lines := []string{text}
		if size != 35 {
			lines = gallerySpecLines(face, text, width, true)
			if len(lines) > 3 {
				lines = gallerySpecLines(face, text, width, false)
			}
		}
		if gallerySpecInkFits(face, lines, width, y) {
			for i, line := range lines {
				d := font.Drawer{Dst: dst, Src: src, Face: face, Dot: fixed.P(x, gallerySpecBaseline(y, i, len(lines)))}
				d.DrawString(line)
			}
			_ = face.Close()
			return nil
		}
		_ = face.Close()
	}
	return ErrGalleryInput
}

func gallerySpecBaseline(y, i, count int) int {
	if count == 1 {
		return y
	}
	// Last line remains above the existing divider (y+30). The prior
	// divider ends at y-78; neither the picture nor the row heights move.
	return y + 17 - (count-1-i)*31
}

func gallerySpecInkFits(face font.Face, lines []string, width, y int) bool {
	if len(lines) == 0 || len(lines) > 3 {
		return false
	}
	for i, line := range lines {
		bounds, advance := font.BoundString(face, line)
		baseline := gallerySpecBaseline(y, i, len(lines))
		if !gallerySpecWidthFits(bounds, advance, width) ||
			baseline+bounds.Min.Y.Floor() < max(630, y-78) ||
			baseline+bounds.Max.Y.Ceil() > y+29 {
			return false
		}
	}
	return true
}

func gallerySpecWidthFits(bounds fixed.Rectangle26_6, advance fixed.Int26_6, width int) bool {
	// BoundString here measures in local column coordinates, not from x.
	// A glyph may overhang the left by at most three pixels into the gap.
	return bounds.Min.X.Floor() >= -3 && bounds.Max.X.Ceil() <= width && advance.Ceil() <= width
}

// Facts have passed galleryText, so indices are printable ASCII bytes.
// Keep every byte in a line, including spaces at a line break. Prefer words,
// falling back to the longest fitting prefix for unbroken references.
func gallerySpecLines(face font.Face, text string, width int, words bool) []string {
	var lines []string
	for text != "" {
		stop := 0
		for end := 1; end <= len(text); end++ {
			bounds, advance := font.BoundString(face, text[:end])
			if !gallerySpecWidthFits(bounds, advance, width) {
				break
			}
			stop = end
		}
		if stop == 0 {
			return nil
		}
		if words && stop < len(text) {
			if space := strings.LastIndexByte(text[:stop], ' '); space > 0 {
				stop = space + 1
			}
		}
		lines = append(lines, text[:stop])
		text = text[stop:]
	}
	return lines
}
