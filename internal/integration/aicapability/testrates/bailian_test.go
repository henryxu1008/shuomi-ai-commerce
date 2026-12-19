package testrates

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const bjTable = `## 文本生成-千问 <span id="q" />
### 千问Flash
<Tabs>
<Tab title="华北2（北京）">
<table style={{ display: "table" }}>
<thead><tr><th>模型 ID（Model ID）</th><th>模式</th><th>单次请求的输入Token数</th>
<th>输入单价（每百万Token）</th><th>输出单价（每百万Token）
&gt; 思维链+回答</th><th>免费额度</th></tr></thead>
<tbody>
<tr><td rowSpan={2}>future-qwen
> 当前能力等同于future-qwen-2030
> [Batch调用](/batch)半价</td>
<td rowspan="2">非思考和思考模式</td><td>0\<Token≤32K</td>
<td>原价0.15元<strong>（限时8折）</strong></td><td>1.5元</td><td rowspan="2">无</td></tr>
<tr><td>32K\<Token≤1M</td><td>0.6元</td><td>6元</td></tr>
</tbody></table>
</Tab>
</Tabs>`

func TestBailianBeijingTextPrice(t *testing.T) {
	for _, doc := range []string{bjTable, strings.ReplaceAll(bjTable, "\\<", "&lt;"), strings.ReplaceAll(bjTable, "32K", "4096")} {
		price, ok := bailianPrice([]byte(doc), "future-qwen")
		require.True(t, ok)
		require.Equal(t, Price{Provider: "bailian", Model: "future-qwen", Input: 150000, Output: 1500000}, price)
		for _, model := range []string{"future-qwen-2030", "future", "Future-qwen", ""} {
			_, ok = bailianPrice([]byte(doc), model)
			require.False(t, ok)
		}
	}
}

func TestBailianRejectsInapplicableOrAmbiguousPrice(t *testing.T) {
	doc := bjTable
	for _, tc := range [][2]string{
		{"华北2（北京）", "新加坡"}, {"华北2（北京）", "国际（北京）"}, {"文本生成-千问", "图像生成"}, {"千问Flash", "千问VL"},
		{"千问Flash", "千问翻译模型"}, {"千问Flash", "千问Omni-Realtime"}, {"千问Flash", "Qwen-Audio"},
		{"每百万Token", "每千Token"}, {"输入单价", "Batch输入单价"}, {"原价0.15元", "0.15元"}, {"原价0.15元", "原价0.15美元"},
		{"非思考和思考模式", "仅思考模式"}, {"≤32K", "≤4K"}, {"≤32K", "≤4095"}, {"0\\<Token", "1\\<Token"}, {"32K\\<Token", "4K\\<Token"},
		{"1.5元", "忙时1.5元 闲时1元"}, {"1.5元", "1.5元/百万"}, {"1.5元", "1.5美元"}, {"1.5元", "-1元"},
		{"rowSpan={2}", "rowSpan={3}"}, {"</table>", ""}, {"</Tab>", ""},
		{"1.5元", "<del>1.5元</del>"}, {"1.5元", "1<br/>.5元"},
		{"<thead>", "<caption>闲时价</caption><thead>"}, {"<tbody>", "<tbody><tr><th>型号</th><th>模式</th><th>阶梯</th><th>批量价</th><th>输出</th><th>免费</th></tr>"},
	} {
		_, ok := bailianPrice([]byte(strings.Replace(doc, tc[0], tc[1], 1)), "future-qwen")
		require.False(t, ok, "%v", tc)
	}
	_, ok := bailianPrice([]byte(doc+"\n"+strings.Replace(doc, "1.5元", "1.6元", 1)), "future-qwen")
	require.False(t, ok)
}

func TestBailianRejectsNonStandardSectionOrTab(t *testing.T) {
	for _, tc := range [][2]string{
		{"文本生成-千问", "文本生成-批量"},
		{"<table ", "##### 闲时专价\n<table "},
		{"<table ", "活动专价\n<table "},
		{"<table ", "<Note>批量调用</Note>\n<table "},
		{"<Tabs>", "#### 闲时专价\n<Tabs>"},
		{"</table>", "</table>\n仅限闲时"},
		{"<table ", "<Accordion title=\"批量推理\"><table "},
		{"<table ", "##### 更多模型 <span id=\"md\" />\n<table "},
		{"<table ", "<table><tr><td><table "},
	} {
		t.Run(tc[1], func(t *testing.T) {
			_, ok := bailianPrice([]byte(strings.Replace(bjTable, tc[0], tc[1], 1)), "future-qwen")
			require.False(t, ok)
		})
	}
}

func TestBailianAdditionalTable(t *testing.T) {
	_, body, _ := strings.Cut(bjTable, `<Tab title="华北2（北京）">`)
	table, _, _ := strings.Cut(body, "</Tab>")
	second := strings.ReplaceAll(table, "future-qwen", "additional")
	doc := strings.Replace(bjTable, "</Tab>", "##### 更多模型 <span id=\"extra-1\" />\n"+second+"</Tab>", 1)
	price, ok := bailianPrice([]byte(doc), "additional")
	require.True(t, ok)
	require.Equal(t, int64(150000), price.Input)
	_, ok = bailianPrice([]byte(strings.Replace(doc, "更多模型", "闲时专价", 1)), "additional")
	require.False(t, ok)
}

func TestBailianNoTierAndMixedRegions(t *testing.T) {
	doc := `## 文本生成-第三方模型
### 新一代模型
<Tabs><Tab title="华北2（北京）">
<table><thead><tr><th>模型 ID（Model ID）</th><th>输入单价（每百万Token）</th><th>输出单价（每百万Token）</th></tr></thead>
<tbody><tr><td>future-long</td><td>0.5元</td><td>2元</td></tr></tbody></table></Tab></Tabs>`
	other := strings.NewReplacer("华北2（北京）", "新加坡", "0.5元", "0.1元").Replace(doc)
	price, ok := bailianPrice([]byte(other+"\n"+doc), "future-long")
	require.True(t, ok)
	require.Equal(t, Price{Provider: "bailian", Model: "future-long", Input: 500000, Output: 2000000}, price)
	obs := fixtureRate(t, "bailian", "future-long", doc, "")
	require.EqualValues(t, 1_000_000_000, obs.EnterpriseMaxInput)
	require.False(t, obs.EnterpriseSharedMode)
	_, ok = bailianPrice([]byte(strings.Replace(doc, "输入单价（每百万Token）", "输入：文本/图片/视频", 1)), "future-long")
	require.False(t, ok)
	multi := strings.NewReplacer("<td>future-long", "<td rowSpan={2}>future-long", "</tbody>", "<tr><td>1元</td><td>3元</td></tr></tbody>").Replace(doc)
	_, ok = bailianPrice([]byte(multi), "future-long")
	require.False(t, ok)
}

func TestBailianNonThinkingColumnAndNoTier(t *testing.T) {
	doc := `## 文本生成-千问-开源版
### Qwen4
<Tabs><Tab title="华北2（北京）">
<table><thead><tr><th rowSpan={2}>模型 ID（Model ID）</th><th rowSpan={2}>单次请求的输入Token范围</th><th rowSpan={2}>输入单价（每百万Token）</th><th colSpan={2}>输出单价（每百万Token）</th></tr>
<tr><th>思考模式（思维链+回答）</th><th><strong>非思考模式</strong></th></tr></thead>
<tbody><tr><td><p>future-dense</p></td><td>无阶梯计价</td><td>0.8元</td><td>8元</td><td>2元</td></tr></tbody></table></Tab></Tabs>`
	price, ok := bailianPrice([]byte(doc), "future-dense")
	require.True(t, ok)
	require.Equal(t, Price{Provider: "bailian", Model: "future-dense", Input: 800000, Output: 2000000}, price)
	for _, v := range []struct {
		thinking string
		shared   bool
	}{{"8元", false}, {"2元", true}, {"忙时2元", false}} {
		obs := fixtureRate(t, "bailian", "future-dense", strings.Replace(doc, "<td>8元", "<td>"+v.thinking, 1), "")
		require.EqualValues(t, 1_000_000_000, obs.EnterpriseMaxInput)
		require.Equal(t, v.shared, obs.EnterpriseSharedMode)
		require.Equal(t, price, obs.Price)
	}
	_, ok = bailianPrice([]byte(strings.Replace(doc, "非思考模式", "忙时", 1)), "future-dense")
	require.False(t, ok)
}
