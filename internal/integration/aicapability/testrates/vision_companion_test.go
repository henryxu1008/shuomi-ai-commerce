package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func TestVisionSpecialistPriceAndUnifiedPrice(t *testing.T) {
	zhi := "## 模型推理\n### 视觉理解\n" + zhiColumns + "\n|---|---|---|---|---|---|\n| Example-4.2 | 输入长度 \\[0, 32K) | 1 | 2 | 免费 | 0.2 |\n| Example-4.2 | 输入长度 ≥32K | 2 | 3 | 免费 | 0.5 |\n"
	google := "\n# Gemini Developer API pricing\n\n## Example\n*[\x60future\x60](/docs/models/future)*" + `
Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><td>Input price</td><td>-</td><td>$4</td></tr>
<tr><td>Output price (including thinking tokens)</td><td>-</td><td>$20</td></tr>
<tr><td>Context caching price</td><td>-</td><td>$0.1</td></tr>
</table>
`
	models := "# Models\n## Latest\n*   *Model code* `future`\n*   *Context* **1M tokens**\n*   *Max output* **64K tokens**\n*   *Modalities* **Text, Image, Audio, Video**\n"
	for _, tc := range []struct {
		provider, model, doc, extra string
		vision, text                bool
	}{
		{"zhipu", "example-4.2", zhi, zhiDirectory, true, false},
		{"google", "future", google, models, true, true},
		{"google", "future", google, strings.Replace(models, "Image, ", "", 1), false, true},
		{"google", "future", strings.Replace(google, "$4", "$4 (text)", 1), models, false, true},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				require.True(t, documentRequestAllowed(r))
				doc := tc.doc
				if r.URL.String() != providerpreset.OfficialTextPriceURL(tc.provider) {
					doc = tc.extra
				}
				return publicReply(doc), nil
			}))
			allow := func(context.Context) bool { return true }
			_, why := c.ResolveAbility(t.Context(), tc.provider, tc.model, "vision", allow)
			require.Equal(t, tc.vision, why == "", why)
			_, why = c.Resolve(t.Context(), tc.provider, tc.model, allow)
			require.Equal(t, tc.text, why == "", why)
		})
	}
}

func TestVisionSchedules(t *testing.T) {
	ark := arkDirectory + "\n" + strings.NewReplacer("文本生成能力", "视觉理解能力", "<br><br>文本生成 ", "<br><br>文本生成<br><br>多模态理解 ").Replace(arkDirectory)
	zhi := "## 最新模型\n" + zhiColumns + " 输入模态 |\n|---|---|---|---|---|---|---|\n| Example-4.2 | 128K | 1 | 2 | 免费 | 0.2 | 图片、视频、文件、文本 |\n"
	mm := "# 模型对比\n## 基础能力\n<table><tr><th>模型</th><th>支持接口</th><th>输入模态</th><th>上下文 / 输出（默认 / 最大）</th><th>思考与 <code>effort</code></th></tr><tr><td>官方模型</td><td></td></tr><tr><td>`Future-X4`</td><td>Chat Completions</td><td>文本、图片、视频</td><td>64K</td><td>默认</td></tr></table>"
	deep := strings.Replace(deepPrices, "<td>价格", "<td>图像理解</td><td>支持</td></tr><tr><td>价格", 1)
	kimi := "1 MTok = 1,000,000 tokens\n" + strings.ReplaceAll("groups:[{title:@基础 tokens@,span:2},{title:@上下文缓存@,span:1}],columns:[{title:@模型@,width:@20%@},{title:@输入@,width:@20%@},{title:@输出@,width:@20%@},{title:_jsx(Tooltip,{tip:@提示@,children:@缓存命中@}),width:@20%@}],rows:[[@future-x@,@¥1 / MTok@,@¥2 / MTok@,@¥0.1 / MTok@]]}", "@", "`")
	models := "<h2>多模态模型</h2><table><tr><th>模型名称</th><th>描述</th></tr><tr><td><code>future-x</code></td><td>原生支持视觉理解</td></tr></table><h2>已下线模型</h2>"
	for _, tc := range []struct{ provider, model, sheet, supplement, missing string }{
		{"volcengine", "future-4-1-261123", arkTariff, ark, arkDirectory},
		{"zhipu", "example-4.2", zhi, zhiDirectory, ""},
		{"minimax", "Future-X4", miniPriceSample, mm, strings.Replace(mm, "文本、图片、视频", "文本", 1)},
		{"moonshot", "future-x", kimi, models, strings.Replace(models, "多模态模型", "已下线模型", 1)},
		{"deepseek", "example-x", deep, "", ""},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			now := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				require.True(t, documentRequestAllowed(r))
				doc := tc.sheet
				if r.URL.String() != providerpreset.OfficialTextPriceURL(tc.provider) {
					doc = tc.supplement
				}
				reply := publicReply(doc)
				reply.Header.Set("Content-Type", documentType(r.URL.String()))
				return reply, nil
			}))
			c.now = func() time.Time { return now }
			allow := func(context.Context) bool { return true }
			rate, why := c.ResolveAbility(t.Context(), tc.provider, tc.model, "vision", allow)
			require.Empty(t, why)
			require.True(t, rate.VisionInput)
			require.True(t, c.LocalAbilities(t.Context(), tc.provider, []string{tc.model})[tc.model].Vision)
			_, ok := c.Current(tc.provider, tc.model, now)
			require.False(t, ok)
			if visionCompanion(tc.provider) != "" {
				text, why := c.Resolve(t.Context(), tc.provider, tc.model, allow)
				require.Empty(t, why)
				require.False(t, text.VisionInput)
				require.Zero(t, text.Detail, "vision-only document must never become a text prerequisite")
			}
			now = now.Add(42 * time.Second)
			tc.supplement = tc.missing
			tc.sheet = strings.NewReplacer("图片、视频、文件、文本", "文本", "图像理解", "非图片").Replace(tc.sheet)
			_, why = c.ResolveAbility(t.Context(), tc.provider, tc.model, "vision", allow)
			require.NotEmpty(t, why)
			_, ok = c.CurrentAbility(tc.provider, tc.model, "vision", now)
			require.False(t, ok)
		})
	}
}
