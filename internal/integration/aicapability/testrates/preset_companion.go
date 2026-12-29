package testrates

import (
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// These vendors publish display labels on their rate cards. Require an
// unambiguous service-to-ID binding in a separate official public document.
func publicIDSource(provider string) string {
	switch provider {
	case "zhipu":
		return "https://docs.bigmodel.cn/api-reference/%E6%A8%A1%E5%9E%8B-api/%E5%AF%B9%E8%AF%9D%E8%A1%A5%E5%85%A8.md"
	case "volcengine":
		return "https://docs.volcengine.com/docs/zh/ark/model-list.md"
	}
	return ""
}

type publicModelMap map[string]string

func (m publicModelMap) bind(name, id string) {
	if _, ok := m[name]; ok {
		m[name] = ""
		return
	}
	m[name] = id
}

func (s *schedule) bindPublicIDs(provider string, raw []byte) {
	ids := publicModelMap{}
	var vision publicModelMap
	normalize := strings.ToLower
	switch provider {
	case "volcengine":
		ids = arkModels(string(raw))
		vision = arkVisionModels(string(raw))
		normalize = arkService
	case "zhipu":
		ids = zhiModels(string(raw))
	default:
		return
	}
	rates := s.rows
	s.hints = map[string]DirectoryHint{}
	s.rows = map[string]Observation{}
	s.seen = map[string]bool{}
	for label, row := range rates {
		id := ids[normalize(label)]
		if id != "" {
			s.put(id, row.Input, row.Output, row.Cached, row.EnterpriseMaxInput)
			if row.visionOnly {
				s.visionOnly(id)
			} else if row.VisionInput || id == vision[normalize(label)] {
				s.admitVision(id)
			}
		}
	}
}

// A dedicated vision tariff must not become a plain chat offer.
func (s *schedule) visionOnly(id string) {
	row, ok := s.rows[id]
	if !ok {
		return
	}
	row.visionOnly, row.VisionInput = true, true
	s.rows[id] = row
	if s.hints != nil {
		s.hints[id] = DirectoryHint{Vision: true}
	}
}

func zhiModels(doc string) publicModelMap {
	const fence = "\x60\x60\x60\x60"
	const opening = fence + "yaml /openapi/openapi.json post /paas/v4/chat/completions\n"
	if strings.Count(doc, opening) != 1 {
		return nil
	}
	_, suffix, _ := strings.Cut(doc, opening)
	data, _, ok := strings.Cut(suffix, "\n"+fence)
	var spec struct {
		Components struct {
			Schemas struct {
				Request struct {
					Properties struct {
						Model struct {
							Type string
							Enum []string
						}
					}
				} `yaml:"ChatCompletionLanguageRequest"`
			}
		}
	}
	if !ok || yaml.Unmarshal([]byte(data), &spec) != nil {
		return nil
	}
	model := spec.Components.Schemas.Request.Properties.Model
	if model.Type != "string" {
		return nil
	}
	ids := publicModelMap{}
	for _, id := range model.Enum {
		ids.bind(strings.ToLower(id), id)
	}
	return ids
}

const arkHeader = "模型名称|条件 K token|输入 非音频 元/M token|输入 音频 元/M token|缓存命中 非音频 元/M token|缓存命中 音频 元/M token|输出 元/M token|缓存存储 元/M token/小时"

var arkInput = regexp.MustCompile(`^输入长度 \[0, ([0-9]+)\]$`)
var arkLink = regexp.MustCompile(`^\[([a-z0-9-]+)\]\(https://(?:ark\.volcengine\.com|console\.volcengine\.com/ark)/region:cn-beijing/model/detail\?(?:Id|name)=([a-z0-9-]+)\)$`)

// The console's service key is lower-case, with dashes for version separators.
// Never derive a request model ID from a label or strip a customer-supplied
// suffix. A second edition under the same service invalidates the binding.
func arkService(label string) string { return strings.ReplaceAll(strings.ToLower(label), ".", "-") }

func arkModels(doc string) publicModelMap {
	return arkTable(doc, "## 文本生成能力\n", false)
}
func arkVisionModels(doc string) publicModelMap {
	return arkTable(doc, "## 视觉理解能力\n", true)
}
func arkTable(doc, heading string, vision bool) publicModelMap {
	if strings.Count(doc, heading) != 1 {
		return nil
	}
	_, part, _ := strings.Cut(doc, heading)
	chapter, _, _ := strings.Cut(part, "\n## ")
	ids := publicModelMap{}
	active := false
	for _, line := range strings.Split(chapter, "\n") {
		if !strings.HasPrefix(line, "|") {
			active = false
			continue
		}
		if line == "|模型 ID (Model ID) |**能力支持** |**长度限制（token）**  |限流 |" {
			active = true
			continue
		}
		r := fields(line)
		if !active || len(r) != 4 || !slices.Contains(strings.Split(r[1], "<br><br>"), "文本生成") || vision && !slices.Contains(strings.Split(r[1], "<br><br>"), "多模态理解") {
			continue
		}
		link, _, _ := strings.Cut(r[0], "<br><br>")
		if pair := arkLink.FindStringSubmatch(link); pair != nil {
			ids.bind(pair[2], pair[1])
		}
	}
	return ids
}

func (s *schedule) ark(doc string) {
	const scope = "## 大语言模型\n\n### 在线推理（常规）\n\n#### 计费单价\n\n"
	if strings.Count(doc, scope) != 1 {
		return
	}
	_, tail, _ := strings.Cut(doc, scope)
	table, _, _ := strings.Cut(tail, "\n\n")
	rows := strings.Split(table, "\n")
	if len(rows) < 3 || rows[1] != "|---|---|---|---|---|---|---|---|" {
		return
	}
	for i, line := range rows {
		if i == 1 {
			continue
		}
		r := fields(strings.ReplaceAll(line, "<br>", " "))
		if len(r) != 8 {
			return
		}
		if i == 0 {
			for j, x := range r {
				r[j] = strings.Join(strings.Fields(x), " ")
			}
			if strings.Join(r, "|") != arkHeader {
				return
			}
			continue
		}
		cap := arkInput.FindStringSubmatch(r[1])
		if cap == nil {
			continue
		}
		s.put(strings.ReplaceAll(r[0], `\-`, "-"), amount(r[2]), amount(r[6]), amount(r[4]), bailianTokenCount(cap[1]+"K"))
	}
}
