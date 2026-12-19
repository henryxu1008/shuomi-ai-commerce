package testrates

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Synthetic Markdown, including a different price under Fast and deliberately
// reordered columns. Only the approved Standard section is a test price.
const openAIStandardFixture = `# Pricing

    Prices per 1M tokens.

Standard

### Standard pricing data

| Model | Short context output | Short context input | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| gpt-future | $10 | $2 | $0.10 | $2.5 | $5 | $4 | $15 | $0.2 | $5 | $10 |
| gpt-next-pro (<272K context length) | $180 | $30 | - | - | - | $60 | $270 | - | - | - |

| Model | Input | Output | Cached input |
| --- | --- | --- | --- |
| gpt-5.4-mini | $0.75 | $4.50 | $0.075 |

### Fast pricing data

| Model | Input | Output | Cached input |
| --- | --- | --- | --- |
| gpt-5.4-mini | $3 | $9 | $0.25 |
`

const openAIDetailFixture = "# Mini\n\nModel ID: `gpt-5.4-mini`\n\n" +
	"## Model details\n\n- Default snapshot: `gpt-5.4-mini-2026-03-17`\n" +
	"- Input modalities: text, image\n- Output modalities: text\n\n" +
	"## Pricing\n\n### Text tokens\n\n" +
	"| Metric | Price | Unit |\n| --- | ---: | --- |\n" +
	"| Input | $0.750 | 1M tokens |\n| Cached input | $0.075 | 1M tokens |\n| Output | $4.5 | 1M tokens |\n\n" +
	"## Endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n" +
	"| Responses | `v1/responses` | Supported |\n"

func TestOpenAIStandardText(t *testing.T) {
	const mini = "gpt-5.4-mini"
	const snapshot = mini + "-2026-03-17"
	for _, request := range []string{mini, snapshot} {
		p, ok := openAIPrice([]byte(openAIStandardFixture), request)
		require.True(t, ok)
		require.Equal(t, Price{Provider: "openai", Model: mini, Input: 750000, Output: 4500000, Cached: 75000}, p)
		p, ok = verifyOpenAI(p, []byte(openAIDetailFixture), request)
		require.True(t, ok)
		require.Equal(t, request, p.Model)
		if request == mini {
			require.Equal(t, snapshot, p.Snapshot)
		} else {
			require.Empty(t, p.Snapshot)
		}
	}
	p, ok := openAIPrice([]byte(openAIStandardFixture), "gpt-future")
	require.True(t, ok)
	require.Equal(t, Price{Provider: "openai", Model: "gpt-future", Input: 2000000, Output: 10000000, Cached: 100000}, p)
	detail := strings.NewReplacer("- Default snapshot: `gpt-5.4-mini-2026-03-17`\n", "", "gpt-5.4-mini", p.Model,
		"### Text tokens", "### Text tokens\n\nStandard rates for `gpt-future` (short context).",
		"$0.750", "$2", "$0.075", "$0.1", "| Output | $4.5", "| Cache writes | $2.5 | 1M tokens |\n| Output | $10").Replace(openAIDetailFixture)
	for _, d := range []string{detail, strings.Replace(detail, "- Input modalities", "- Default snapshot: `gpt-future`\n- Input modalities", 1)} {
		got, ok := verifyOpenAI(p, []byte(d), p.Model)
		require.True(t, ok)
		require.Equal(t, p, got)
	}
	p, ok = openAIPrice([]byte(openAIStandardFixture), "gpt-next-pro")
	require.True(t, ok)
	require.Equal(t, Price{Provider: "openai", Model: "gpt-next-pro", Input: 30000000, Output: 180000000}, p)
	pro := strings.NewReplacer("gpt-5.4-mini", p.Model,
		"| Cached input | $0.075 | 1M tokens |\n", "", "$0.750", "$30", "$4.5", "$180").Replace(openAIDetailFixture)
	_, ok = verifyOpenAI(p, []byte(pro), p.Model)
	require.True(t, ok)
}

func TestOpenAIRejectScopeAndRateDrift(t *testing.T) {
	const model = "gpt-5.4-mini"
	for _, id := range []string{"gpt-5.4", "GPT-5.4-mini", "gpt-5.4-mini-x", "gpt-5.4-mini-2026-02-29", "../x", "a/b", "a%2Fb", "a..b", "?q=1", ""} {
		_, ok := openAIPrice([]byte(openAIStandardFixture), id)
		require.False(t, ok, id)
	}
	for _, pair := range [][2]string{
		{"1M tokens", "1K tokens"}, {"Standard pricing data", "Batch pricing data"}, {"\nStandard\n", "\nBatch\n"},
		{"Input | Output", "Input | Input"}, {"$0.75", "€0.75"}, {"$0.75", "$0.7500001"}, {"$0.075", "$0.8"},
		{"$4.50", "$4.5 *"}, {"$0.075 |", "$0.075 | $9 |"}, {"$0.075 |", "$0.075 |\n| gpt-5.4-mini | $8 | $9 | - |"},
		{"gpt-future", "gpt-5.4-mini"}, {"### Fast pricing data", "### Standard pricing data"},
		{"Short context input", "Long context input"}, {"$4.50 | $0.075 |", "$4.50 |"},
		{"\nStandard\n", "\n~~~\nStandard\n~~~\n"},
	} {
		_, ok := openAIPrice([]byte(strings.Replace(openAIStandardFixture, pair[0], pair[1], 1)), model)
		require.False(t, ok, pair[1])
	}
	p, ok := openAIPrice([]byte(openAIStandardFixture), model)
	require.True(t, ok)
	for _, pair := range [][2]string{
		{"Model ID: `gpt-5.4-mini`", "Model ID: `gpt-5.4`"}, {"Model ID:", "Model ID: `other`\n\nModel ID:"},
		{"2026-03-17", "2026-02-29"}, {"gpt-5.4-mini-2026-03-17", "gpt-5.4-mini-plus-2026-03-17"},
		{"Default snapshot: ", "Default snapshot:"}, {"Default snapshot:", "Default snapshot: `gpt-5.4-mini`\n- Default snapshot:"},
		{"Supported |", "Supported |\n| Responses | `v1/responses` | Not supported |"}, {"## Pricing", "## Batch pricing"},
		{"- Input modalities: text, image", "- Input modalities: image"}, {"Output modalities: text", "Output modalities: audio"},
		{"Supported |", "Not supported |"}, {"v1/responses", "v1/chat/completions"}, {"## Endpoints", "## Other"},
		{"### Text tokens", "### Audio tokens"}, {"### Text tokens", "### Text tokens\n\nBatch rates"},
		{"1M tokens", "1K tokens"}, {"$0.750", "$0.74"}, {"$0.075", "$0.076"}, {"$4.5", "$4.51"},
		{"| Cached input | $0.075 | 1M tokens |\n", ""}, {"| Input |", "| Input | $0.75 | 1M tokens |\n| Input |"},
	} {
		_, ok := verifyOpenAI(p, []byte(strings.Replace(openAIDetailFixture, pair[0], pair[1], 1)), model)
		require.False(t, ok, pair[1])
	}
	_, ok = verifyOpenAI(p, []byte(openAIDetailFixture), model+"-2026-03-18")
	require.False(t, ok)
}
