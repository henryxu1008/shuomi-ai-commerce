package testrates

import (
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// Prices are for exactly one synchronous product. The same ID can carry
// different rates for generation and editing (one reference). Never substitute
// a text tariff, a historical price or an example task total.
func domesticImages(provider string, doc, companion []byte) []ai.PresetImage {
	var candidates []ai.PresetImage
	switch provider {
	case "volcengine":
		candidates = arkImages(string(doc), string(companion))
	case "minimax":
		candidates = miniMaxImages(string(doc))
	case "siliconflow":
		candidates = siliconImages(doc, companion)
	case "zhipu":
		candidates = bigModelImages(string(doc))
	}
	seen := map[[2]string]int{}
	for _, p := range candidates {
		seen[[2]string{p.Model, p.Ability}]++
	}
	valid := candidates[:0]
	for _, p := range candidates {
		if validPublicID(p.Model) && p.Valid() && seen[[2]string{p.Model, p.Ability}] == 1 {
			valid = append(valid, p)
		}
	}
	return valid
}

func domesticItem(provider, model, ability, variant string, price int64) ai.PresetImage {
	return ai.PresetImage{Provider: provider, Model: model, Ability: ability, Variant: variant,
		Rates: ai.OfficialModelRates{OutputImagePerItem: price},
		Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}}
}

func imageSection(doc, heading string) string {
	doc = "\n" + doc
	h := "\n" + heading + "\n"
	if strings.Count(doc, h) != 1 {
		return ""
	}
	_, body, _ := strings.Cut(doc, h)
	level, _, _ := strings.Cut(heading, " ")
	body, _, _ = strings.Cut(body, "\n"+level+" ")
	body, _, _ = strings.Cut(body, "\n## ")
	return body
}

func imagePriceRows(section, header string) [][]string {
	var rows [][]string
	head := fields(header)
	lines := strings.Split(strings.TrimSpace(section), "\n")
	if len(lines) < 3 || lines[0] != header || strings.Count(section, header) != 1 {
		return nil
	}
	bars := fields(lines[1])
	if len(bars) != len(head) {
		return nil
	}
	for _, v := range bars {
		if !strings.Contains(v, "-") || strings.Trim(v, ":-") != "" {
			return nil
		}
	}
	for _, line := range lines[2:] {
		if strings.TrimSpace(line) == "" {
			break
		}
		values := fields(line)
		if len(values) != len(head) {
			return nil
		}
		rows = append(rows, values)
	}
	return rows
}

func miniMaxImages(doc string) []ai.PresetImage {
	const header = "| **模型** | **文本输入**  元/百万 tokens | **图片输入**  元/百万 tokens | **图片输出**  元/百万 tokens |"
	section := imageSection(imageSection(doc, "## 图片"), "### 图片生成")
	var out []ai.PresetImage
	for _, r := range imagePriceRows(section, header) {
		label, ok := strings.CutPrefix(r[0], "**")
		model, edition, end := strings.Cut(label, "**")
		if !ok || !end || edition != " 标准版" && edition != " 极速版" {
			continue
		}
		rates := ai.OfficialModelRates{InputText: amount(r[1]), InputImage: amount(r[2]), OutputImage: amount(r[3])}
		// Enhancement is compulsory for edits. Include it in the text estimate.
		// These are estimates for the 1K wire, never the supplier's final usage.
		p := ai.PresetImage{Provider: "minimax", Model: model, Ability: "generation", Variant: "minimax-h3-v1", Rates: rates,
			Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageTokensV1, InputText: 8192, OutputImage: 4096}}
		out = append(out, p)
		p.Ability = "editing"
		p.Bound.InputImage = 4096
		out = append(out, p)
	}
	return out
}

func bigModelImages(doc string) []ai.PresetImage {
	const header = "| 模型名称 | 简介 | 规格 | 单价 | Batch API 定价 |"
	section := imageSection(doc, "### 多模态生成")
	// The second standard table is an accordion; the final column is batch only.
	base, extra, _ := strings.Cut(section, "\n> [accordion] 更多多模态生成模型\n")
	main := imagePriceRows(base, header)
	if len(main) == 0 {
		return nil
	}
	extra = strings.ReplaceAll("\n"+extra, "\n> ", "\n")
	extra = strings.TrimPrefix(strings.TrimSpace(extra), ">")
	var out []ai.PresetImage
	for _, r := range append(main, imagePriceRows(extra, header)...) {
		if r[1] != "图像生成" || r[2] != "多分辨率" {
			continue
		}
		value, ok := strings.CutSuffix(r[3], " 元/次")
		if !ok {
			value = ""
		}
		out = append(out, domesticItem("zhipu", strings.ToLower(r[0]), "generation", "bigmodel-image-v1", amount(value)))
	}
	return out
}
