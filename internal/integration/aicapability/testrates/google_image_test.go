package testrates

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestGoogleImageStandardTariff(t *testing.T) {
	heading := "\n# Gemini Developer API pricing\n"
	section := "\n## New image {#new-image}\n\n*[" + "\x60" + "new-image" + "\x60" + "](/docs/models/new-image)*\n\n" +
		`Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><th>Input price</th><td>Not available</td><td>$0.50 (text/image)</td></tr>
<tr><th>Output price</th><td>Not available</td><td>$3 (text and thinking)
$60.00 (images)
Equivalent to $0.067 per 1K image.</td></tr>
</table>

Batch

<table><tr><td>$0.15 (text/image)</td></tr></table>

* Image output is priced at $60 per 1,000,000 tokens.
Output images at 1K (1024x1024px) consume 1,120 tokens and are equivalent to $0.067 per image.
`
	source := heading + section
	got := googleImages([]byte(source))
	require.Len(t, got, 2)
	for i, a := range []string{"generation", "editing"} {
		require.Equal(t, ai.PresetImage{Provider: "google", Model: "new-image", Ability: a, Variant: "google-1k", Rates: ai.OfficialModelRates{InputText: 500000, InputImage: 500000, OutputText: 3000000, OutputImage: 60000000}, Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageTokensV1, Complete: true, InputText: 4096, InputImage: int64(i) * 4096, OutputText: 2048, OutputImage: 1120}}, got[i])
	}
	for _, bad := range []string{
		source + section, strings.Replace(source, "Standard", "Flex", 1), strings.Replace(source, "USD", "EUR", 1), strings.Replace(source, "$60.00", "$1.00", 1),
		strings.Replace(source, "$0.50 (text/image)", "$0.50 (text) $0.40 (image)", 1), strings.Replace(source, "1,120", "-1", 1),
		strings.Replace(source, "$60.00 (images)", "$60.00 (images) $2 (other)", 1), strings.Replace(source, "/models/new-image", "/models/other", 1),
		strings.Replace(source, "</table>", "<tr><th>Output price</th></tr></table>", 1), strings.Replace(source, "consume 1,120", "consume 1,120.9", 1),
	} {
		require.Empty(t, googleImages([]byte(bad)), bad)
	}
}
