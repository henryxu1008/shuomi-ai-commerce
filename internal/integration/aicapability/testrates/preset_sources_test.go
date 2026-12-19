package testrates

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

const miniPriceSample = `## 语言模型

### 官方模型

| **模型** | **输入价格**  元/百万 tokens | **输出价格**  元/百万 tokens | **缓存读取**  元/百万 tokens |
| :- | :-: | :-: | :-: |
| **Future-X4** | 1.80 | 4.2 | 0.30 |
| **Future-X5** | 2.00 | 8.00 | 0.30 |
`

func TestPublicCatalogPreviewBoundToSource(t *testing.T) {
	calls := 0
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, providerpreset.OfficialTextPriceURL("minimax"), r.URL.String())
		require.True(t, documentRequestAllowed(r))
		require.Empty(t, r.Header.Get("Authorization"))
		return publicReply(miniPriceSample), nil
	}))
	allow := func(context.Context) bool { return true }
	now := time.Now()
	c.now = func() time.Time { return now }
	models := []string{"Future-X4", "Future-X5", "Enterprise/Secret"}
	rates := c.Preview(t.Context(), "minimax", models, allow)
	require.Equal(t, 1, calls)
	require.Len(t, rates, 2)
	require.Equal(t, int64(1800000), rates["Future-X4"].Input)
	require.Equal(t, int64(8000000), rates["Future-X5"].Output)
	require.Equal(t, models[:2], c.PublicModels(t.Context(), "minimax", allow))
	require.Empty(t, c.PublicModels(t.Context(), "minimax", func(context.Context) bool { return false }))
	q, why := c.Resolve(t.Context(), "minimax", "Future-X4", allow)
	require.Empty(t, why)
	require.Equal(t, rates["Future-X4"], q)
	require.Equal(t, 1, calls)
	now = now.Add(2 * time.Minute)
	_, ok := c.Current("minimax", "Future-X4", now)
	require.False(t, ok)
	count := 0
	require.Empty(t, c.Preview(t.Context(), "minimax", models, func(context.Context) bool { count++; return count <= 2 }))
	_, ok = c.Current("minimax", "Future-X4", now)
	require.False(t, ok)
}
func TestOpenAIPreviewNeverSignsAnOffer(t *testing.T) {
	calls := 0
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, openAIURL, r.URL.String())
		return publicReply(openAIStandardFixture), nil
	}))
	preview := c.Preview(t.Context(), "openai", []string{"gpt-5.4-mini", "gpt-private"}, func(context.Context) bool { return true })
	require.Equal(t, 1, calls)
	require.Len(t, preview, 1)
	_, ok := c.Current("openai", "gpt-5.4-mini", time.Now())
	require.False(t, ok)
}
