package testrates

import (
	"regexp"
	"slices"
	"strings"
)

func amount(raw string) int64 {
	v, ok := micros(raw)
	if !ok {
		return -1
	}
	return v
}

// Match the full header, section and row width. No positional fallback if
// the provider changes units or introduces a further billing dimension.
func fields(row string) []string {
	if !strings.HasPrefix(row, "|") || !strings.HasSuffix(row, "|") {
		return nil
	}
	cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(row, "|"), "|"), "|")
	for i, v := range cells {
		cells[i] = strings.TrimSpace(v)
	}
	return cells
}

const (
	miniColumns  = "| **模型** | **输入价格**  元/百万 tokens | **输出价格**  元/百万 tokens | **缓存读取**  元/百万 tokens |"
	zhiColumns   = "| 模型名称 | 上下文 | 输入单价（元/百万 Tokens） | 输出单价（元/百万 Tokens） | 缓存存储（元/百万 Tokens/小时） | 缓存命中（元/百万 Tokens） |"
	claudePrices = "[Pricing](https://platform.claude.com/docs/en/about-claude/pricing)"
)

func (s *schedule) markdown(provider, doc string) {
	var chapter, section string
	claudeVision := false
	var table [][]string
	flush := func() {
		if len(table) < 3 {
			return
		}
		header := strings.Join(table[0], "|")
		for _, r := range table {
			if len(r) != len(table[0]) {
				return
			}
		}
		for _, col := range table[1] {
			if !strings.Contains(col, "-") || strings.Trim(col, ":-") != "" {
				return
			}
		}
		switch {
		case provider == "minimax" && chapter == "语言模型" && section == "官方模型" && header == strings.Join(fields(miniColumns), "|"):
			for _, r := range table[2:] {
				if !strings.HasPrefix(r[0], "**") || !strings.HasSuffix(r[0], "**") {
					continue
				}
				s.put(strings.TrimSuffix(strings.TrimPrefix(r[0], "**"), "**"), amount(r[1]), amount(r[2]), amount(r[3]), untieredInputLimit)
			}
		case provider == "zhipu" && ((chapter == "最新模型" && section == "" && header == strings.Join(fields(zhiColumns+" 输入模态 |"), "|")) ||
			(chapter == "模型推理" && (section == "文本模型" || section == "视觉理解") && header == strings.Join(fields(zhiColumns), "|"))):
			for i := 2; i < len(table); i++ {
				r := table[i]
				if r[4] != "限时免费" && r[4] != "免费" || len(r) == 7 && !strings.HasSuffix(r[6], "文本") {
					continue
				}
				limit := bailianTokenCount(r[1])
				if tier, ok := strings.CutPrefix(r[1], "输入长度 \\[0, "); ok {
					bound, ok := strings.CutSuffix(tier, ")")
					if !ok || i+1 >= len(table) || table[i+1][0] != r[0] || table[i+1][1] != "输入长度 ≥"+bound {
						continue
					}
					limit = bailianTokenCount(bound) - 1
					i++
				}
				s.put(r[0], amount(r[2]), amount(r[3]), amount(r[5]), limit)
				if section == "视觉理解" {
					s.visionOnly(r[0])
				} else if len(r) == 7 && slices.Contains(strings.Split(r[6], "、"), "图片") {
					s.admitVision(r[0])
				}
			}
		case provider == "anthropic" && chapter == "Latest models" && section == "" && table[0][0] == "Feature":
			s.claude(table[2:])
			if claudeVision && s.hints != nil {
				for id := range s.rows {
					s.admitVision(id)
				}
			}
		}
	}
	for _, row := range strings.Split(doc, "\n") {
		row = strings.TrimSpace(row)
		if strings.HasPrefix(row, "|") {
			f := fields(row)
			if f == nil {
				return
			}
			table = append(table, f)
			continue
		}
		flush()
		table = nil
		if strings.HasPrefix(row, "## ") {
			chapter = strings.TrimPrefix(row, "## ")
			claudeVision = false
			section = ""
		} else if strings.HasPrefix(row, "### ") {
			section = strings.TrimPrefix(row, "### ")
		} else if strings.HasPrefix(row, "#") {
			chapter = ""
			section = ""
		} else if chapter == "Latest models" && section == "" && claudeImageInput.MatchString(row) {
			claudeVision = true
		}
	}
	flush()
}

var claudeImageInput = regexp.MustCompile(`(?:^|\. )All current models support text and image input, text output, multilingual capabilities, (?:vision, )?and tool use\.(?: |$)`)
var claudePrice = regexp.MustCompile(`^\$([.0-9]+) / input MTok, \$([.0-9]+) / output MTok$`)

// Only the explicit first-party ID row can pair with this USD comparison.
// Display names, rollout aliases and cloud-partner IDs are not model IDs.
func (s *schedule) claude(rows [][]string) {
	data := map[string][]string{}
	for _, r := range rows {
		if data[r[0]] != nil {
			return
		}
		data[r[0]] = r[1:]
	}
	ids, prices := data["Claude API ID"], data[claudePrices]
	limits := data["[Context window](https://platform.claude.com/docs/en/build-with-claude/context-windows)"]
	if len(ids) != len(prices) || len(ids) != len(limits) {
		return
	}
	for i, id := range ids {
		p := claudePrice.FindStringSubmatch(prices[i])
		window, ok := strings.CutSuffix(limits[i], " tokens")
		if !ok || p == nil || !strings.HasPrefix(id, "`") || !strings.HasSuffix(id, "`") {
			continue
		}
		s.put(strings.TrimSuffix(strings.TrimPrefix(id, "`"), "`"), amount(p[1]), amount(p[2]), 0, bailianTokenCount(window))
	}
}
