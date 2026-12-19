package imageagent

import (
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// A frozen Chat request, not a new enterprise template. Only the original
// gallery roles can be instantiated. The source ID stays in the paired shot.
type GalleryExpansion struct {
	Total  int            `json:"total"`
	Style  string         `json:"style"`
	Frames []GalleryFrame `json:"frames"`
}
type GalleryFrame struct {
	Purpose string `json:"purpose"`
	Value   string `json:"value"`
}

func GalleryFrameID(index int) string { return "extra-" + strconv.Itoa(index+1) }

func (e *GalleryExpansion) tasks(shots []ImageSetSlotOriginal) (carousel, detail []agentconfig.ContentTask, ok bool) {
	clean := func(v string, n int) bool {
		return v != "" && v == strings.TrimSpace(v) && agentconfig.ValidSetText(v, n) && !strings.ContainsAny(v, "\r\n\t<>") && !strings.Contains(v, "://")
	}
	if len(e.Frames) != len(shots) || len(shots) == 0 || e.Total > 12 || e.Total <= len(shots) || !clean(e.Style, 160) {
		return nil, nil, false
	}
	seen := map[string]bool{}
	for i, f := range e.Frames {
		shot := shots[i]
		if shot.TaskID != GalleryFrameID(i) || shot.Color != "" || shot.OriginalID == "" || shot.OriginalIDs != nil || !clean(f.Value, 512) || seen[f.Value] {
			return nil, nil, false
		}
		seen[f.Value] = true
		t := agentconfig.ContentTask{ID: shot.TaskID, Purpose: f.Purpose, Brief: "风格：" + e.Style + "。构图：" + f.Value + "。只调整环境、光线和取景，保持商品数量、视角、纹理与原字，不增画未知部位或文字。"}
		switch f.Purpose {
		case "usage_scene", "structure":
			if len(detail) > 0 {
				return nil, nil, false
			}
			carousel = append(carousel, t)
		case "product_overview", "key_benefits", "detail_closeup":
			detail = append(detail, t)
		default:
			return nil, nil, false
		}
	}
	return carousel, detail, true
}
