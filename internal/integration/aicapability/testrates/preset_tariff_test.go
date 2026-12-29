package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const deepPrices = `<table><tr><th>模型</th><th>example-x</th></tr>
<tr><td>价格</td><td>百万tokens输入 （缓存命中）</td><td>空闲时段</td><td>0.5元</td></tr>
<tr><td>高峰时段</td><td>1元</td></tr>
<tr><td>百万tokens输入 （缓存未命中）</td><td>空闲时段</td><td>1元</td></tr>
<tr><td>高峰时段</td><td>2元</td></tr>
<tr><td>百万tokens输出</td><td>空闲时段</td><td>2元</td></tr>
<tr><td>高峰时段</td><td>4元</td></tr></table>` + deepSchedule

func TestDeepSeekCannotCarryRateAcrossBoundary(t *testing.T) {
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		require.True(t, documentRequestAllowed(r))
		resp := publicReply(deepPrices)
		resp.Header.Set("Content-Type", "text/html")
		return resp, nil
	}))
	allow := func(context.Context) bool { return true }
	monday := time.Date(2026, 12, 21, 9, 0, 0, 0, time.FixedZone("CST", 8*3600))
	now := monday.Add(-48 * time.Hour)
	c.now = func() time.Time { return now }
	quote := func() (Observation, string) { return c.Resolve(t.Context(), "deepseek", "example-x", allow) }
	p, why := quote()
	require.Empty(t, why)
	require.Equal(t, int64(500_000), p.Cached)
	require.Equal(t, int64(1_000_000), p.Input)
	require.Equal(t, int64(2_000_000), p.Output)
	require.Equal(t, monday.UTC(), p.ValidBefore)
	// The action route reuses a resolved, provider-scoped rate after the
	// one-minute offer expires, never beyond the applicable tariff window.
	r, ok := c.ProviderCommerceObservation("deepseek", "example-x", now.Add(time.Hour))
	require.True(t, ok)
	require.Equal(t, p, r)
	_, ok = c.ProviderCommerceObservation("bailian", "example-x", now)
	require.False(t, ok)
	now = monday.Add(-37 * time.Second)
	p, why = quote()
	require.Empty(t, why)
	require.Equal(t, p.ValidBefore, p.Until)
	now = monday
	_, ok = c.Current("deepseek", "example-x", now)
	require.False(t, ok)
	_, ok = c.ProviderCommerceObservation("deepseek", "example-x", now)
	require.False(t, ok)
	_, why = quote()
	require.Equal(t, "price-missing", why)
	now = monday.Add(3 * time.Hour)
	p, why = quote()
	require.Empty(t, why)
	require.Equal(t, monday.UTC().Add(5*time.Hour), p.ValidBefore)
	for _, bad := range []string{strings.Replace(deepPrices, "4元", "3元", 1), strings.Replace(deepPrices, "9:00", "8:00", 1), strings.Replace(deepPrices, "0.5元", "0.5美元", 1)} {
		require.Empty(t, parseSchedule("deepseek", []byte(bad), now).rows)
	}
}

func TestPaidTierAndExactPublicModel(t *testing.T) {
	claude := "## Latest models\n" + `|Feature|New Model|
|---|---|
|Claude API ID|@future@|
|Cloud alias|@other@|
|[Pricing](https://platform.claude.com/docs/en/about-claude/pricing)|$1 / input MTok, $2 / output MTok|
|[Context window](https://platform.claude.com/docs/en/build-with-claude/context-windows)|1M tokens|
`
	const vision = "All current models support text and image input, text output, multilingual capabilities, vision, and tool use."
	hints := parseSchedule("anthropic", []byte(strings.NewReplacer("@", "`", "## Latest models", "## Latest models\n"+vision).Replace(claude)), time.Now()).hints
	require.Equal(t, map[string]DirectoryHint{"future": {Text: true, Vision: true}}, hints)
	current := strings.Replace(vision, "vision, ", "", 1)
	for _, input := range []string{"More detail. " + current + " See docs.", "Text input."} {
		parser := parseSchedule("anthropic", []byte(strings.NewReplacer("@", "\x60", "## Latest models", "## Latest models\n"+input).Replace(claude)), time.Now())
		require.Equal(t, strings.Contains(input, current), parser.rows["future"].VisionInput)
	}
	require.Empty(t, parseSchedule("anthropic", []byte(strings.ReplaceAll(claude, "@", "`")), time.Now()).hints)
	gemini := `---
# Gemini Developer API pricing

## Next model
*[@future@](/docs/models/future)*

Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><td>Input price</td><td>0</td><td>$1 (text)</td></tr>
<tr><td>Output price (including thinking tokens)</td><td>0</td><td>$2</td></tr>
<tr><td>Context caching price</td><td>0</td><td>$0.1</td></tr>
</table>
`
	kimi := `1 MTok = 1,000,000 tokens
groups:[{title:@基础 tokens@,span:2},{title:@上下文缓存@,span:1}],columns:[{title:@模型@,width:@25%@},{title:@输入@,width:@25%@},{title:@输出@,width:@25%@},{title:_jsx(Tooltip,{tip:@read@,children:@缓存命中@}),width:@25%@}],rows:[[@future@,@¥1 / MTok@,@¥2 / MTok@,@¥0.2 / MTok@]]}`
	for _, tc := range []struct{ provider, doc, find, replace string }{
		{"google", gemini, "Standard", "Batch"},
		{"google", gemini, "1M tokens", "1K tokens"},
		{"google", gemini, "/docs/models/future", "/docs/models/other"},
		{"google", gemini, "$1 (text)", "$1 (audio)"},
		{"anthropic", claude, "Claude API ID", "Cloud API ID"},
		{"anthropic", claude, "input MTok", "cached MTok"},
		{"moonshot", kimi, "缓存命中", "缓存写入"},
		{"moonshot", kimi, "上下文缓存@,span:1", "上下文缓存@,span:2"},
	} {
		parse := func(raw string) map[string]Observation {
			return parseSchedule(tc.provider, []byte(strings.ReplaceAll(raw, "@", "\x60")), time.Now()).rows
		}
		rows := parse(tc.doc)
		require.Len(t, rows, 1, tc.provider)
		require.Equal(t, int64(1_000_000), rows["future"].Input)
		require.Equal(t, int64(2_000_000), rows["future"].Output)
		require.Empty(t, parse(strings.ReplaceAll(tc.doc, tc.find, tc.replace)), tc.provider)
		require.Empty(t, parse(tc.doc+"\n"+tc.doc), tc.provider)
	}
}

func TestPreviewExistingCatalogReadsOnce(t *testing.T) {
	for _, tc := range []struct {
		provider, doc string
		names         []string
	}{
		{"bailian", bjTable + "\n" + strings.ReplaceAll(bjTable, "future-qwen", "extra"), []string{"future-qwen", "extra"}},
		{"openai", openAIStandardFixture, []string{"gpt-5.4-mini", "gpt-future"}},
	} {
		calls := 0
		c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			require.True(t, documentRequestAllowed(r))
			return publicReply(tc.doc), nil
		}))
		ids := append(tc.names, "missing", "extra-2030", "gpt-5.4-mini-2030-01-01")
		for len(ids) < 300 {
			ids = append(ids, "other")
		}
		preview := c.Preview(t.Context(), tc.provider, ids, func(context.Context) bool { return true })
		require.Equal(t, 1, calls)
		require.Len(t, preview, 2, tc.provider)
		for _, model := range tc.names {
			if model == "gpt-future" {
				require.Zero(t, preview[model].EnterpriseMaxInput)
			} else {
				require.Positive(t, preview[model].EnterpriseMaxInput)
			}
			_, ok := c.Current(tc.provider, model, time.Now())
			require.False(t, ok)
		}
	}
}
