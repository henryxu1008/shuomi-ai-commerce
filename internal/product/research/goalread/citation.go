package goalread

import (
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// DescribeSource is a bounded human label, computed after fresh owner checks;
// the planner supplies no name, URL, date or amount to this projection.
func DescribeSource(obs agent.Observation, local string) (string, error) {
	o, err := parse(obs)
	if err != nil {
		return "", err
	}
	if local == "" {
		if len(o.Rows) != 0 {
			return "", agent.ErrInvalid
		}
		names := map[string]string{"NO_VISIBLE_PROJECTS": "未找到当前可读的活跃调研项目", "PROJECT_PAGE_INCOMPLETE": "项目列表还未查完", "NO_VISIBLE_SAMPLES": "这个项目没有可见的已保存样本", "SAMPLE_PAGE_INCOMPLETE": "这页没有可核实的样本，不能判断资料为空", "SOURCE_NOT_SUPPORTED": "当前深读不支持这类已存来源", "ASSESSMENT_UNAVAILABLE": "无法核验这件样本的经营评估", "ASSESSMENT_PAGE_INCOMPLETE": "存档未查全，不能判断没有当前评估", "NO_CURRENT_ASSESSMENT": "未找到这件样本的当前经营评估"}
		if v := names[o.Status]; v != "" {
			return v, nil
		}
		return "", agent.ErrInvalid
	}
	if !agent.ValidLocalRef(local) {
		return "", agent.ErrInvalid
	}
	i, _ := strconv.Atoi(local[1:])
	if i > len(o.Rows) {
		return "", agent.ErrInvalid
	}
	r := o.Rows[i-1]
	var parts []string
	switch obs.Tool {
	case DiscoverRef():
		parts = []string{"调研项目", r.Title}
	case SamplesRef():
		parts = []string{"已保存样本", r.Title, r.SourceKind}
	case InspectRef():
		parts = []string{"已存报价观测", r.Title, r.Site, r.CapturedAt}
		if r.Pack != "" {
			parts = append(parts, "包装 "+r.Pack)
		}
		if r.Unit != "" {
			parts = append(parts, "单位 "+r.Unit)
		}
		if r.Price != nil {
			parts = append(parts, strconv.FormatFloat(*r.Price, 'f', -1, 64)+" "+r.Currency)
			switch r.PriceBasis {
			case "synthetic_listing_offer":
				parts = append(parts, "合成样例展示价")
			case "displayed_listing_offer":
				parts = append(parts, "采集时展示价")
			default:
				parts = append(parts, "报价口径未核实")
			}
		}
	case AssessmentRef():
		if r.Applicability == "HISTORICAL" {
			parts = []string{"历史经营评估（不作当前依据）", r.CapturedAt}
		} else {
			parts = []string{"当前已保存经营评估", r.CapturedAt}
			if r.Contribution != "" {
				parts = append(parts, "情景贡献 "+r.Contribution+" "+r.ContributionCurrency)
			}
			if a := r.Assumptions; a != nil {
				parts = append(parts, a.Channel, a.Specification, "数量 "+a.Quantity)
			}
		}
	default:
		return "", agent.ErrInvalid
	}
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			rs := []rune(v)
			if len(rs) > 64 {
				v = string(rs[:63]) + "…"
			}
			clean = append(clean, v)
		}
	}
	return strings.Join(clean, " · "), nil
}
