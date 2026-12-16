package agentconfig

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ImageAgentID               = "product.image.agent"
	ImageAgentVersion          = "v1.0.0"
	ImageConfigurationSchema   = "image-config-v1"
	MaxSetTasks                = 32
	MaxSetTemplateBytes        = 64 << 10
	MaxSetBackgroundBytes      = 1024
	MaxSetBriefBytes           = 2048
	MaxSetSourceReferences     = 8
	MaxSetSourceAggregateBytes = 16 << 20
)

// SetTemplate describes content preferences. Platform requirements are read
// from their marketplace owner for the actual product, never from this template.
type SetTemplate struct {
	Schema         string        `json:"schema"`
	Mode           string        `json:"mode"`
	ShareOriginals bool          `json:"shareOriginals"`
	Background     string        `json:"background"`
	Language       string        `json:"language"`
	Carousel       []ContentTask `json:"carousel"`
	Detail         []ContentTask `json:"detail"`
}

type ContentTask struct {
	ID      string `json:"id"`
	Purpose string `json:"purpose"`
	Brief   string `json:"brief,omitempty"`
}

type ContentTaskDefinition struct {
	Purpose  string `json:"purpose"`
	Label    string `json:"label"`
	Evidence string `json:"evidence,omitempty"`
}

// Return new slices: callers cannot modify the code-owned content library.
func CarouselContentTasks() []ContentTaskDefinition {
	return []ContentTaskDefinition{
		{"product_identity", "商品识别主图", ""},
		{"purchase_reason", "核心购买理由图", ""},
		{"need_solution", "核心需求解决图", ""},
		{"structure", "产品结构确认图", ""},
		{"detail_evidence", "核心细节证据图", ""},
		{"usage_scene", "核心使用场景图", ""},
		{"choice_reason", "卖点选择理由图", ""},
		{"purchase_specs", "规格购买确认图", "specifications"},
	}
}

func DetailContentTasks() []ContentTaskDefinition {
	return []ContentTaskDefinition{
		{"product_overview", "商品全貌", ""},
		{"key_benefits", "核心卖点", ""},
		{"use_scenario", "使用场景", ""},
		{"structure_functions", "结构功能", ""},
		{"detail_closeup", "细节特写", ""},
		{"specification_dimensions", "规格尺寸", "specifications"},
		{"usage_steps", "使用步骤", "instructions"},
		{"packaging_accessories", "包装配件", "accessories"},
	}
}

var contentTaskID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

func ValidSetText(value string, maximum int) bool {
	return len(value) <= maximum && utf8.ValidString(value) && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) < 0
}

func (t SetTemplate) Validate() error {
	if t.Schema != ImageConfigurationSchema || t.Mode != "standard" && t.Mode != "custom" || !ValidSetText(t.Background, MaxSetBackgroundBytes) || strings.TrimSpace(t.Background) == "" {
		return fmt.Errorf("%w: invalid image template schema, mode or background", ErrInvalid)
	}
	switch t.Language {
	case "en", "zh", "es", "fr", "de", "ja":
	default:
		return fmt.Errorf("%w: unsupported image text language", ErrInvalid)
	}
	count := len(t.Carousel) + len(t.Detail)
	if count < 1 || count > MaxSetTasks {
		return fmt.Errorf("%w: choose between 1 and %d image tasks", ErrInvalid, MaxSetTasks)
	}
	seen := make(map[string]bool, count)
	for index, group := range [][]ContentTask{t.Carousel, t.Detail} {
		definitions := CarouselContentTasks()
		if index == 1 {
			definitions = DetailContentTasks()
		}
		known := make(map[string]bool, len(definitions))
		for _, definition := range definitions {
			known[definition.Purpose] = true
		}
		purposes := make(map[string]bool)
		for _, task := range group {
			if !contentTaskID.MatchString(task.ID) || seen[task.ID] || !ValidSetText(task.Brief, MaxSetBriefBytes) {
				return fmt.Errorf("%w: invalid, duplicate or oversized image task", ErrInvalid)
			}
			seen[task.ID] = true
			if t.Mode == "custom" {
				if task.Purpose != "custom" || strings.TrimSpace(task.Brief) == "" {
					return fmt.Errorf("%w: custom image task requires an instruction", ErrInvalid)
				}
			} else {
				if !known[task.Purpose] || purposes[task.Purpose] {
					return fmt.Errorf("%w: invalid or repeated content task", ErrInvalid)
				}
				purposes[task.Purpose] = true
			}
		}
	}
	raw, err := json.Marshal(t)
	if err != nil || len(raw) > MaxSetTemplateBytes {
		return fmt.Errorf("%w: image template exceeds the byte limit", ErrInvalid)
	}
	return nil
}

func CloneSetTemplate(t SetTemplate) SetTemplate {
	t.Carousel = append([]ContentTask(nil), t.Carousel...)
	t.Detail = append([]ContentTask(nil), t.Detail...)
	return t
}

func RequiredTaskEvidence(purpose string) string {
	for _, group := range [][]ContentTaskDefinition{CarouselContentTasks(), DetailContentTasks()} {
		for _, task := range group {
			if task.Purpose == purpose {
				return task.Evidence
			}
		}
	}
	return ""
}

const HomeScenePreset = "home-scene-v1"

// HomeSceneInput returns the entire reusable recipe, including the constraints
// shown on the Chat card. Each call owns its slices.
func HomeSceneInput() TemplateInput {
	return TemplateInput{Name: "居家场景", TargetPlatform: "product", Image: &SetTemplate{
		Schema: ImageParameterSchema, Mode: "standard", ShareOriginals: true, Language: "zh",
		Background: "温馨的居家室内，浅木地板与浅色地毯边缘，柔和自然光，背景轻度虚化",
		Carousel: []ContentTask{{
			ID: "generic-product-scene", Purpose: "usage_scene",
			Brief: "将原图中的商品自然陈列在家中合适的位置。保留原有数量、配对、视角、颜色、图案、标识、材质、结构和比例。只换环境，不补画未知部位，不加入文字、人物或额外配件。",
		}}, Detail: []ContentTask{},
	}}
}

const GalleryPreset = "product-gallery-v1"

func GalleryInput() TemplateInput {
	return TemplateInput{Name: "商品套图 · 自然光", TargetPlatform: "product", Image: &SetTemplate{
		Schema: ImageParameterSchema, Mode: "standard", ShareOriginals: true, Language: "zh",
		Background: "统一柔和自然光，干净中性背景。忠实保留参考商品的数量、结构、视角、比例、原色、纹样、材质和已有标识。保留可见原字，不改写、抹除或添加文字，不补画未展示部位，不虚构功能或配件。",
		Carousel: []ContentTask{
			{ID: "product_identity", Purpose: "product_identity", Brief: "以纯白为背景，完整展示参考商品并居中，保留真实接触阴影。"},
			{ID: "usage_scene", Purpose: "usage_scene", Brief: "根据商品用途，在真实使用环境中自然陈列原商品。家居用品采用浅木与浅色织物的温馨居家背景，不添加人物。"},
			{ID: "structure", Purpose: "structure", Brief: "以浅灰底和柔和侧光衬出原图可见的轮廓与连接结构，不换角度，不拆解。"},
		},
		Detail: []ContentTask{
			{ID: "detail_closeup", Purpose: "detail_closeup", Brief: "只对原图清楚可见的材质与边缘做微距构图，突出真实纹理和工艺，保留足够轮廓以辨认商品。"},
			{ID: "product_overview", Purpose: "product_overview", Brief: "画册首屏构图，在温润浅米色背景下方完整展示商品，上方保留大面积干净留白。"},
			{ID: "key_benefits", Purpose: "key_benefits", Brief: "突出原图最显著的一处可见设计特征，留出周边环境与局部轮廓，不加入营销字样或效果演示。"},
		},
	}}
}
func ImagePresetInput(preset string) (TemplateInput, bool) {
	switch preset {
	case HomeScenePreset:
		return HomeSceneInput(), true
	case GalleryPreset:
		return GalleryInput(), true
	}
	return TemplateInput{}, false
}
