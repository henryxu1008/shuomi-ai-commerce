package testrates

import (
	"regexp"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// Bind the Beijing catalog's published IDs to its priced service labels.
// The operating profile always uses the 1024x1024 single-image tier, never
// decomposition, grouped output, subscription pricing or an alias suffix.
func arkImages(doc, companion string) []ai.PresetImage {
	const header = "|模型名称 |输入图单价<br><br>元/张 |输出图单价<br><br>元/张 |"
	section := imageSection(imageSection(doc, "## 图片生成模型"), "### 计费单价")
	list := imageSection(companion, "## 图片生成能力")
	const columns = "|模型 ID (Model ID) |**能力支持** |限流 |"
	_, items, found := strings.Cut(list, columns+"\n")
	if !found || strings.Count(list, columns) != 1 {
		return nil
	}
	ids := publicModelMap{}
	for _, line := range strings.Split(items, "\n") {
		if !strings.HasPrefix(line, "|") {
			break
		}
		r := fields(line)
		if len(r) != 3 {
			return nil
		}
		link, _, _ := strings.Cut(r[0], "<br><br>")
		pair := arkLink.FindStringSubmatch(link)
		if pair != nil && strings.HasSuffix(r[1], "**单图生成**<br><br>文生图、单图生图、多参考图生图") {
			ids.bind(pair[2], pair[1])
		}
	}
	var out []ai.PresetImage
	for _, r := range imagePriceRows(section, header) {
		model := ids[arkService(strings.ReplaceAll(r[0], "\\-", "-"))]
		if model == "" {
			continue
		}
		unit := arkSinglePrice(r[2])
		p := domesticItem("volcengine", model, "generation", "ark-single-v1", unit)
		out = append(out, p)
		p.Ability = "editing"
		input := r[1]
		if second, free := strings.CutPrefix(input, "首张免费<br><br>第 2 张起："); free && amount(second) > 0 {
			input = "免费"
		}
		if input != "免费" {
			fee := amount(input)
			p.Rates.InputImage = fee
			p.Bound.InputImage = 1
			p.Variant = "ark-paid-input-v1"
		}
		out = append(out, p)
	}
	return out
}

var arkTierPattern = regexp.MustCompile(`^P ≤ 2\.61M：([0-9.]+)<br><br>2\.61M < P ≤ 4\.63M：([0-9.]+)<br><br>4\.63M < P ≤ 8\.30M：([0-9.]+)$`)
var arkLayerPattern = regexp.MustCompile(`^\*\*单图生成场景：\*\* <br><br>P ≤ 2\.61M：([0-9.]+)<br><br>P \\> 2\.61M：([0-9.]+)<br><br>\*\*图层拆分场景：\*\* <br><br>P ≤ 2\.61M：([0-9.]+)<br><br>P \\> 2\.61M：([0-9.]+)$`)

func arkSinglePrice(output string) int64 {
	for _, pattern := range []*regexp.Regexp{arkTierPattern, arkLayerPattern} {
		if prices := pattern.FindStringSubmatch(output); prices != nil {
			for _, v := range prices[1:] {
				if amount(v) <= 0 {
					return -1
				}
			}
			return amount(prices[1])
		}
	}
	return amount(output)
}
