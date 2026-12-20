package testrates

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestDomesticArkPriceBinding(t *testing.T) {
	const model = "vendor-x-0-123456"
	const row = "|Vendor-X.0 |0.05 |P ≤ 2.61M：0.13<br><br>2.61M < P ≤ 4.63M：0.23<br><br>4.63M < P ≤ 8.30M：0.52 |\n"
	const sheet = "## 图片生成模型\n\n### 计费单价\n\n|模型名称 |输入图单价<br><br>元/张 |输出图单价<br><br>元/张 |\n|---|---|---|\n" + row + "\n### 补充说明\n"
	const link = "|[vendor-x-0-123456](https://ark.volcengine.com/region:cn-beijing/model/detail?Id=vendor-x-0) |**单图生成**<br><br>文生图、单图生图、多参考图生图 |最大 IPM：50 |\n"
	const directory = "## 图片生成能力\n\n|模型 ID (Model ID) |**能力支持** |限流 |\n|---|---|---|\n" + link
	parse := func(doc, ids string) []ai.PresetImage { return domesticImages("volcengine", []byte(doc), []byte(ids)) }
	got := parse(sheet, directory)
	require.Len(t, got, 2)
	for _, p := range got {
		require.Equal(t, model, p.Model)
		bound := ai.BillableModelUsage{Complete: true, OutputImageItems: 1, MappingVersion: ai.PresetImageItemsV1}
		if p.Ability == "editing" {
			bound.InputImage = 1
			require.Equal(t, int64(50000), p.Rates.InputImage)
			require.Equal(t, "ark-paid-input-v1", p.Variant)
		}
		require.Equal(t, int64(130000), p.Rates.OutputImagePerItem)
		require.Equal(t, bound, p.Bound)
	}
	require.Empty(t, parse(sheet, directory+link))
	require.Empty(t, parse(strings.Replace(sheet, row, row+row, 1), directory))
	require.Empty(t, parse(sheet, strings.ReplaceAll(directory, "图片生成能力", "文本生成能力")))
	require.Empty(t, parse(strings.ReplaceAll(sheet, "元/张", "元/千张"), directory))
	require.Empty(t, parse(strings.ReplaceAll(sheet, "2.61M", "0.61M"), directory))
	require.Empty(t, parse(strings.ReplaceAll(sheet, "0.52", "0.52（另收费用）"), directory))
	flat := strings.Replace(sheet, row, "|Vendor-X.0 |免费 |0.12 |\n", 1)
	require.Equal(t, int64(120000), parse(flat, directory)[1].Rates.OutputImagePerItem)
	layered := strings.Replace(sheet, row, "|Vendor-X.0 |首张免费<br><br>第 2 张起：0.02 |**单图生成场景：** <br><br>P ≤ 2.61M：0.30<br><br>P \\> 2.61M：0.60<br><br>**图层拆分场景：** <br><br>P ≤ 2.61M：0.15<br><br>P \\> 2.61M：0.30 |\n", 1)
	require.Equal(t, int64(300000), parse(layered, directory)[1].Rates.OutputImagePerItem)
}

func TestDomesticStandardSingleImageSheet(t *testing.T) {
	const mm = "## 图片\n\n### 图片生成\n\n| **模型** | **文本输入**  元/百万 tokens | **图片输入**  元/百万 tokens | **图片输出**  元/百万 tokens |\n| :- | :-: | :-: | :-: |\n| **New-Image** 标准版 | 15 | 10 | 25 |\n"
	profiles := domesticImages("minimax", []byte(mm), nil)
	require.Len(t, profiles, 2)
	for _, p := range profiles {
		require.Equal(t, "New-Image", p.Model)
		require.Equal(t, ai.OfficialModelRates{InputText: 15000000, InputImage: 10000000, OutputImage: 25000000}, p.Rates)
		require.Equal(t, ai.PresetImageTokensV1, p.Bound.MappingVersion)
		require.Equal(t, p.Ability == "editing", p.Bound.InputImage > 0)
	}
	for _, s := range []string{mm + mm, strings.Replace(mm, "元/百万", "元/千", 1), strings.Replace(mm, "15", "10-15", 1), mm + "| **New-Image** 极速版 | 15 | 10 | 26 |\n"} {
		require.Empty(t, domesticImages("minimax", []byte(s), nil))
	}
	const zh = "### 多模态生成\n\n| 模型名称 | 简介 | 规格 | 单价 | Batch API 定价 |\n| - | - | - | - | - |\n| Example-Image | 图像生成 | 多分辨率 | 0.1 元/次 | 0.05 元/次 |\n| Example-Video | 视频生成 | 多分辨率 | 0.1 元/次 | 不支持 |\n"
	entries := domesticImages("zhipu", []byte(zh), nil)
	require.Len(t, entries, 1)
	require.Equal(t, "example-image", entries[0].Model)
	require.Equal(t, "generation", entries[0].Ability)
	require.Equal(t, int64(100000), entries[0].Rates.OutputImagePerItem)
	require.Empty(t, domesticImages("zhipu", []byte(strings.ReplaceAll(zh, "元/次", "元/秒")), nil))
}
func TestDomesticSiliconFlowOperationTerms(t *testing.T) {
	const item = `{"type":"image","status":"normal","subType":"text-to-image","modelName":"A/B","targetModelName":"A/B","price":"0.3","priceUnit":"/ Image","currency":"¥","pricing":[{"price":"0.3","unitOfGood":"/ Image","specification":"image_cnt"}]}`
	const spec = `<p>图片分辨率，格式为 "widthxheight"。<strong>A/B 和 A/C 不支持此字段，其他模型为必填项。</strong></p><p>输入图片列表，用于图生图或图片编辑场景。每个数组元素为一个仅包含 <code>url</code> 属性的对象，支持传入图片 URL 或 base64 编码字符串。不同模型支持的图片张数不同：A/B 最多 3 张，A/C、V/F 最多 1 张。</p>`
	const rate = `{"playgroundName":"A/B","componentCode":"image-cnt","componentZhCnName":"生成图片","coordinateDesc":"","realTimePriceCnyUnit":"0.300000","unitZhCnName":"图片"}`
	const visible = `<div id="pricing-row-image-1"><div><div>A/B</div></div><div>生成图片每图片¥ 0.30</div></div>`
	require.Empty(t, domesticImages("siliconflow", []byte(consoleSample(`{"data":{"models":[`+item+`]}}`)), []byte(spec)))
	get := func(items, doc string) []ai.PresetImage {
		info := `{"data":{"models":[` + items + `],"pricingApiItems":[` + rate + "," + strings.ReplaceAll(rate, "A/B", "A/F") + `]}}`
		return domesticImages("siliconflow", []byte(visible+strings.ReplaceAll(visible, "A/B", "A/F")+consoleSample(info)), []byte(doc))
	}
	b := strings.ReplaceAll(item, "A/B", "A/F")
	prices := get(item+","+b, spec)
	require.Len(t, prices, 2)
	for _, p := range prices {
		require.Equal(t, p.Model == "A/B", p.Ability == "editing")
		require.Equal(t, int64(300000), p.Rates.OutputImagePerItem)
	}
	require.Empty(t, get(item, ""))
	require.Empty(t, get(item+","+item, spec))
	require.Empty(t, get(item, strings.Replace(spec, "A/B 最多", "A/M 最多", 1)))
	for _, change := range []string{"image_cnt", "normal", "¥", "/ Image", "0.3"} {
		require.Empty(t, get(strings.Replace(item, change, "bad", 1), spec))
	}
}
func TestSiliconFlowActiveRenderedFee(t *testing.T) {
	const spec = `<p>图片分辨率，格式为 "widthxheight"。<strong>A/B 和 A/C 不支持此字段，其他模型为必填项。</strong></p><p>输入图片列表，用于图生图或图片编辑场景。每个数组元素为一个仅包含 <code>url</code> 属性的对象，支持传入图片 URL 或 base64 编码字符串。不同模型支持的图片张数不同：A/B 最多 3 张，A/C、V/F 最多 1 张。</p>`
	const data = `{"data":{"models":[{"type":"image","status":"normal","subType":"text-to-image","modelName":"A/F","targetModelName":"A/F","price":"0","priceUnit":"/ Image","currency":"¥","pricing":[{"price":"0","unitOfGood":"/ Image","specification":"image_cnt"}]}],"pricingApiItems":[{"playgroundName":"A/F","componentCode":"image-cnt","componentZhCnName":"生成图片","coordinateDesc":"","realTimePriceCnyUnit":"0.300000","unitZhCnName":"图片"}]}}`
	const visible = `<div id="pricing-row-image-77"><div><a title="A/F">model</a><div>A/F</div></div><div>生成图片每图片¥ 0.30</div></div>`
	parse := func(info, body string) []ai.PresetImage {
		return domesticImages("siliconflow", []byte(body+consoleSample(info)), []byte(spec))
	}
	rows := parse(data, visible)
	require.Len(t, rows, 1)
	require.Equal(t, int64(300000), rows[0].Rates.OutputImagePerItem)
	require.Empty(t, parse(data, ""))
	require.Empty(t, parse(data, strings.Replace(visible, "0.30", "0.20", 1)))
	require.Empty(t, parse(strings.Replace(data, "image-cnt", "tokens", 1), visible))
	require.Empty(t, parse(strings.Replace(data, "0.300000", "0.000000", 1), visible))
}
