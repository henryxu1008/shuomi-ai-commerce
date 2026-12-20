package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestImageCandidateHasNoTextPriceOrDispatchToken(t *testing.T) {
	doc := openAIStandardFixture + `
<a id="image-generation"></a>

Images

Speed

Standard

### Grouped Pricing Table data

| Model | Modality | Input | Output | Cached input |
| --- | --- | --- | --- | --- |
| some-picture | Image | $8.00 | $30.00 | $2.00 |
| some-picture | Text | $5.00 | - | $1.25 |
`
	calls := 0
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, openAIURL, req.URL.String())
		return publicReply(doc), nil
	}))
	allow := func(context.Context) bool { return true }
	preview := c.Preview(t.Context(), "openai", []string{"some-picture", "gpt-5.4-mini", "some-picture-v2"}, allow)
	require.True(t, preview["some-picture"].ImageCandidate)
	require.False(t, preview["gpt-5.4-mini"].ImageCandidate)
	require.NotContains(t, preview, "some-picture-v2")
	for _, kind := range []string{"generation", "editing"} {
		v, why := c.ResolveAbility(t.Context(), "openai", "some-picture", kind, allow)
		require.True(t, v.ImageCandidate)
		require.Equal(t, "price-missing", why)
		_, ok := c.CurrentAbility("openai", "some-picture", kind, time.Now())
		require.False(t, ok)
	}
	require.Equal(t, 1, calls)
	_, why := c.ResolveAbility(t.Context(), "openai", "some-picture", "", allow)
	require.Equal(t, "price-missing", why)
}

const bjImageSheet = `## 图像生成
### 千问图像生成与编辑
#### 千问图像生成与编辑2.0系列 <span id="qwen-image-2-0-series-pricing" />
qwen-image-2.0 系列按张计费，支持文生图与图生图/图像编辑，各地域单价如下。
<Tabs>
 <Tab title="华北2（北京）">
 <table><thead><tr><th>模型 ID（Model ID）</th><th>输出单价</th><th>免费额度</th></tr></thead>
 <tbody><tr><td>future-output</td><td><p>0.32元/张</p></td><td>2张</td></tr></tbody></table>
 </Tab>
 <Tab title="新加坡"><table><tr><td>future-output</td><td>0.25元/张</td></tr></table></Tab>
</Tabs>`

const bjVisionList = `# 文本生成与视觉理解
## 推荐模型
### 图像与视频参数
<table><thead><tr><th>模型 ID（Model ID）</th><th>最大像素/图</th><th>最大图片数</th></tr></thead>
<tbody><tr><td><code>future-qwen</code></td><td>16M</td><td>12</td></tr></tbody></table>`

func TestImageTariffIsNotTokenPricing(t *testing.T) {
	const model = "future-output"
	allow := func(context.Context) bool { return true }
	doc := bjTable + "\n" + bjImageSheet
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, bailianURL, req.URL.String())
		require.Empty(t, req.Header.Get("Authorization"))
		return publicReply(doc), nil
	}))
	preview := c.Preview(t.Context(), "bailian", []string{model, "future-qwen"}, allow)
	require.EqualValues(t, 320000, preview[model].ImageMicros)
	require.Zero(t, preview[model].Input)
	require.EqualValues(t, 150000, preview["future-qwen"].Input)
	_, ok := c.CurrentAbility("bailian", model, "generation", time.Now())
	require.False(t, ok)
	for _, mode := range []string{"generation", "editing"} {
		obs, why := c.ResolveAbility(t.Context(), "bailian", model, mode, allow)
		require.Empty(t, why)
		require.EqualValues(t, 320000, obs.ImageMicros)
		require.Equal(t, Price{Provider: "bailian", Model: model}, obs.Price)
		stored, ok := c.CurrentAbility("bailian", model, mode, time.Now())
		require.True(t, ok)
		require.Equal(t, obs, stored)
		_, ok = c.CurrentAbility("bailian", model, mode, obs.Until)
		require.False(t, ok)
		_, why = c.ResolveAbility(t.Context(), "bailian", model, mode, func(context.Context) bool { return false })
		require.Equal(t, "account-changed", why)
	}
	_, ok = c.Current("bailian", model, time.Now())
	require.False(t, ok)
	for _, mode := range []string{"", "text", "vision", "unexpected"} {
		_, why := c.ResolveAbility(t.Context(), "bailian", model, mode, allow)
		require.NotEmpty(t, why)
	}
	doc = bjTable
	c.Preview(t.Context(), "bailian", []string{model}, allow)
	_, ok = c.CurrentAbility("bailian", model, "editing", time.Now())
	require.False(t, ok)
}

func TestImageRejectsAmbiguousOrIncompleteTariff(t *testing.T) {
	for _, pair := range [][2]string{
		{"华北2（北京）", "新加坡"}, {"输出单价", "输入单价"}, {"0.32元/张", "0.32元/次"}, {"0.32元/张", "0元/张"},
		{"0.32元/张", "0.32美元/张"}, {"0.32元/张", "0.32元/张+输入价"}, {"0.32元/张", "0.3200001元/张"},
		{"<table>", "仅限批量\n<table>"}, {"<tbody>", "<tbody><tr><td>future-output</td><td>0.3元/张</td><td>无</td></tr>"},
		{"</Tab>", ""}, {"支持文生图与图生图/图像编辑", "不支持图像编辑"}, {"千问图像生成与编辑2.0系列", "视频生成"},
		{"免费额度", "输入单价"}, {"<th>输出单价</th>", "<th>输入单价</th><th>输出单价</th>"},
	} {
		doc := strings.Replace(bjImageSheet, pair[0], pair[1], 1)
		c := New(publicTransport(func(*http.Request) (*http.Response, error) { return publicReply(doc), nil }))
		_, why := c.ResolveAbility(t.Context(), "bailian", "future-output", "generation", func(context.Context) bool { return true })
		require.NotEmpty(t, why, "%v", pair)
	}
}

func TestVisionRequiresModelSpecificImageInputAndMatchedTariff(t *testing.T) {
	for _, tc := range []struct {
		provider, model, price, detail string
		ok                             bool
	}{
		{"openai", "gpt-5.4-mini", openAIStandardFixture, openAIDetailFixture, true},
		{"openai", "gpt-5.4-mini", openAIStandardFixture, strings.Replace(openAIDetailFixture, "text, image", "text", 1), false},
		{"openai", "gpt-5.4-mini", openAIStandardFixture, strings.Replace(openAIDetailFixture, "## Endpoints", "### Image tokens\n\nSeparate pricing\n\n## Endpoints", 1), false},
		{"bailian", "future-qwen", bjTable, bjVisionList, true},
		{"bailian", "future-qwen", bjTable, strings.Replace(bjVisionList, "future-qwen", "future-qwen-v2", 1), false},
		{"bailian", "future-qwen", bjTable, strings.Replace(bjVisionList, "最大图片数", "最大视频数", 1), false},
		{"bailian", "future-qwen", bjTable, strings.Replace(bjVisionList, ">12<", ">0<", 1), false},
		{"bailian", "future-qwen", strings.Replace(bjTable, "千问Flash", "千问VL", 1), "", true},
	} {
		c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
			switch req.URL.String() {
			case openAIURL, bailianURL:
				return publicReply(tc.price), nil
			case "https://developers.openai.com/api/docs/models/gpt-5.4-mini.md", "https://help.aliyun.com/zh/model-studio/text-generation-model.md":
				return publicReply(tc.detail), nil
			default:
				t.Fatal(req.URL)
			}
			return nil, context.Canceled
		}))
		allow := func(context.Context) bool { return true }
		if !strings.Contains(tc.price, "千问VL") {
			old, reason := c.Resolve(t.Context(), tc.provider, tc.model, allow)
			require.Empty(t, reason)
			same, reason := c.ResolveAbility(t.Context(), tc.provider, tc.model, "", allow)
			require.Empty(t, reason)
			require.Equal(t, old, same)
		}
		obs, why := c.ResolveAbility(t.Context(), tc.provider, tc.model, "vision", allow)
		require.Equal(t, tc.ok, why == "", "%s %s %s", tc.provider, tc.model, why)
		stored, ok := c.CurrentAbility(tc.provider, tc.model, "vision", time.Now())
		require.Equal(t, tc.ok, ok)
		if tc.ok {
			require.Equal(t, obs, stored)
			require.Positive(t, stored.Input)
			require.Positive(t, stored.Output)
			require.Zero(t, stored.ImageMicros)
		}
	}
}
