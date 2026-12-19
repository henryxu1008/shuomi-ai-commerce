package testrates

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGeminiCacheRatesAndTimeChanges(t *testing.T) {
	standard := "# Gemini Developer API pricing\n\n## Example\n*[`future`](/docs/models/future)*" + `
Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><td>Input price</td><td>-</td><td>$2</td></tr>
<tr><td>Output price (including thinking tokens)</td><td>-</td><td>$7</td></tr>
<tr><td>Context caching price</td><td>-</td><td>$0.1 Implicit caching only (explicit caching is not supported).</td></tr>
</table>
`
	const warning = "> Starting January 12, 2027, cache writes on all Gemini 4 models cost 1.25x your service tier's base input rate."
	doc := "\n" + warning + "\n" + standard
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	m := parseSchedule("google", []byte(doc), now)
	require.Equal(t, int64(100_000), m.rows["future"].Cached)
	until := time.Date(2027, 1, 11, 10, 0, 0, 0, time.UTC)
	require.Equal(t, until, m.rows["future"].ValidBefore)
	require.Empty(t, parseSchedule("google", []byte(doc), until).rows)
	require.Empty(t, parseSchedule("google", []byte(strings.ReplaceAll(doc, "$0.1", "$0.1 per minute")), now).rows)
	dated := strings.NewReplacer("$2", "$2 through December 31, 2026. $4 starting January 1, 2027.", "$7", "$7 through December 31, 2026. $14 starting January 1, 2027.", "$0.1 Implicit caching only (explicit caching is not supported).", "$0.1 through December 31, 2026. $0.2 starting January 1, 2027. $0.50 / 1,000,000 tokens per hour (storage price) through December 31, 2026. $1.00 / 1,000,000 tokens per hour (storage price) starting January 1, 2027.").Replace(doc)
	m = parseSchedule("google", []byte(dated), now)
	require.Equal(t, int64(7_000_000), m.rows["future"].Output)
	require.Equal(t, time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC), m.rows["future"].ValidBefore)
	require.Empty(t, parseSchedule("google", []byte(dated), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)).rows)
	m = parseSchedule("google", []byte(dated), time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
	require.Equal(t, int64(14_000_000), m.rows["future"].Output)
	require.Equal(t, int64(200_000), m.rows["future"].Cached)
}
