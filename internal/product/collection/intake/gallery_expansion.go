package intake

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

type GalleryExpansion struct {
	Total     int            `json:"total"`
	Style     string         `json:"style"`
	StyleText string         `json:"styleText"`
	Text      string         `json:"text"`
	Frames    []GalleryFrame `json:"frames"`
}
type GalleryFrame struct {
	ID      string `json:"id"`
	Purpose string `json:"purpose"`
	Value   string `json:"value"`
}

func (f GalleryFrame) group() int {
	switch f.Purpose {
	case "usage_scene", "structure":
		return 1
	case "detail_closeup", "product_overview", "key_benefits":
		return 2
	}
	return 0
}

// Preserve the requested order within the two presentation groups.
func (e *GalleryExpansion) Order() {
	slices.SortStableFunc(e.Frames, func(a, b GalleryFrame) int { return cmp.Compare(a.group(), b.group()) })
}

func (e GalleryExpansion) valid(m Materials, photos []PhotoChoice) bool {
	clean := func(s string, n int) bool {
		return plain(s, n) && !strings.ContainsAny(s, "\r\n\t") && !strings.Contains(s, "://")
	}
	if e.Total < 2 || e.Total > 12 || len(e.Frames) == 0 || !m.SupportsQuote(e.Text) || !clean(e.Style, 160) || !m.SupportsQuote(e.StyleText) || !strings.Contains(e.StyleText, e.Style) {
		return false
	}
	// Check the literal number in the cited passage, never infer intent from a keyword.
	nums := strings.FieldsFunc(e.Text, func(r rune) bool {
		return !(r >= '0' && r <= '9' || strings.ContainsRune("零一二两三四五六七八九十百千万点.+-−%$¥￥", r))
	})
	cn := [...]string{"", "", "二", "三", "四", "五", "六", "七", "八", "九", "十", "十一", "十二"}
	if !slices.Contains(nums, strconv.Itoa(e.Total)) && !slices.Contains(nums, cn[e.Total]) && !(e.Total == 2 && slices.Contains(nums, "两")) {
		return false
	}
	common := map[string]bool{}
	for _, p := range photos {
		if p.Use == "common" {
			common[p.ID] = true
		}
	}
	if len(common) == 0 || len(common)+len(e.Frames) != e.Total {
		return false
	}
	seen := map[string]bool{}
	prev := 1
	for _, f := range e.Frames {
		if !common[f.ID] || f.group() < prev || !clean(f.Value, 512) || seen[f.Value] {
			return false
		}
		seen[f.Value] = true
		prev = f.group()
	}
	return true
}
