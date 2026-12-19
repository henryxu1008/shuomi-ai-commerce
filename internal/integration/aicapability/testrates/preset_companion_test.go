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

const arkTariff = `## 大语言模型

### 在线推理（常规）

#### 计费单价

|模型名称 |条件<br>K token |输入 非音频 元/M token |输入 音频 元/M token |缓存命中 非音频 元/M token |缓存命中 音频 元/M token |输出 元/M token |缓存存储 元/M token/小时 |
|---|---|---|---|---|---|---|---|
|Future\-4.1 |输入长度 [0, 32] |<br>0.2<br> |2 |0.1 |1 |3 |0.001 |
| |输入长度 (32, 64] |1 |4 |0.3 |2 |6 |0.001 |
`
const arkDirectory = `## 文本生成能力

|模型 ID (Model ID) |**能力支持** |**长度限制（token）**  |限流 |
|---|---|---|---|
|[future-4-1-261123](https://ark.volcengine.com/region:cn-beijing/model/detail?name=future-4-1) |深度思考<br><br>文本生成 |上下文窗口: 64K<br><br>最大输入: 64K |限流 |
`

const zhiTariff = `## 模型推理

### 文本模型

` + zhiColumns + `
|---|---|---|---|---|---|
|Example-4.2 |输入长度 \[0, 32K) |1 |2 |限时免费 |0.5 |
|Example-4.2 |输入长度 ≥32K |4 |8 |限时免费 |2 |
`
const zhiDirectory = "\x60\x60\x60\x60yaml /openapi/openapi.json post /paas/v4/chat/completions\n" + `components:
  schemas:
    ChatCompletionLanguageRequest:
      properties:
        model:
          type: string
          enum:
            - example-4.2
` + "\x60\x60\x60\x60\n"

func TestFixedPublicCompanionRequiresUniqueOfficialID(t *testing.T) {
	for _, tc := range []struct {
		provider, model, tariff, directory, bad string
		cap                                     int64
	}{
		{"volcengine", "future-4-1-261123", arkTariff, arkDirectory, arkDirectory + strings.ReplaceAll(arkDirectory, "261123", "261124"), 32000},
		{"zhipu", "example-4.2", zhiTariff, zhiDirectory, strings.ReplaceAll(zhiDirectory, "example-4.2", "example-4.2-beta"), 31999},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			now := time.Now()
			calls := 0
			companion := tc.directory
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.True(t, documentRequestAllowed(r))
				switch r.URL.String() {
				case providerpreset.OfficialTextPriceURL(tc.provider):
					return publicReply(tc.tariff), nil
				case publicIDSource(tc.provider):
					return publicReply(companion), nil
				default:
					t.Fatalf("unrecognized companion %v", r.URL)
					return nil, nil
				}
			}))
			c.now = func() time.Time { return now }
			allow := func(context.Context) bool { return true }
			require.Equal(t, []string{tc.model}, c.PublicModels(t.Context(), tc.provider, allow))
			q, why := c.Resolve(t.Context(), tc.provider, tc.model, allow)
			require.Empty(t, why)
			require.Equal(t, tc.cap, q.EnterpriseMaxInput)
			require.NotEqual(t, [32]byte{}, q.Detail)
			require.Equal(t, 2, calls)
			now = now.Add(time.Minute)
			companion = tc.bad
			_, why = c.Resolve(t.Context(), tc.provider, tc.model, allow)
			require.Equal(t, "price-missing", why)
			require.Len(t, c.Preview(t.Context(), tc.provider, []string{tc.model}, allow), 0)
		})
	}
}
