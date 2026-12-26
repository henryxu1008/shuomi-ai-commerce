package testrates

import (
	"context"
	"encoding/hex"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func modelCapacityFixture() string {
	return strings.Replace(openAIDetailFixture, "- Output modalities: text\n", "- Output modalities: text\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n", 1) + "\n## Supported features\n\n- structured_outputs\n"
}

func TestOpenAIModelCapacityIsDistinctFromPriceAndRequiresExactCard(t *testing.T) {
	const model = "gpt-5.4-mini"
	good := modelCapacityFixture()
	for _, doc := range []string{good, strings.Replace(good, "Default snapshot: `gpt-5.4-mini-2026-03-17`", "Default snapshot: `gpt-5.4-mini`", 1)} {
		f := fixtureRate(t, "openai", model, openAIStandardFixture, doc)
		require.Equal(t, OpenAIModelLimits{400000, 272000, 128000}, f.CommerceLimits)
		require.EqualValues(t, 1_000_000_000, f.EnterpriseMaxInput)
	}
	for _, doc := range []string{
		strings.Replace(good, "- Maximum input tokens: 272,000\n", "", 1),
		strings.Replace(good, "- 128,000 max output tokens\n", "", 1),
		strings.Replace(good, "400,000 context window", "400K context window", 1),
		strings.Replace(good, "272,000", "272,00", 1),
		strings.Replace(good, "272,000", "500,000", 1),
		strings.Replace(good, "- 400,000 context window", "- 400,000 context window\n- 401,000 context window", 1),
		strings.Replace(good, "- Default snapshot: `gpt-5.4-mini-2026-03-17`\n", "", 1),
		strings.Replace(good, "- structured_outputs", "- streaming", 1),
		strings.Replace(good, "## Model details", "Status: Deprecated\n\n## Model details", 1),
		good + "\n## Unsupported features\n\n- structured_outputs\n",
		good + "\n## Supported features\n\n- structured_outputs\n",
	} {
		f := fixtureRate(t, "openai", model, openAIStandardFixture, doc)
		require.Zero(t, f.CommerceLimits, "%s", doc)
		require.EqualValues(t, 1_000_000_000, f.EnterpriseMaxInput, "ordinary tariff unaffected")
	}
}

// Real Markdown permits several lists in one section. An unrelated block is
// not a section boundary, and a later contradictory fact is not optional.
func TestOpenAICommerceCapacityChecksWholeRelevantSections(t *testing.T) {
	const model = "gpt-5.4-mini"
	good := modelCapacityFixture()
	beforePricing := func(extra string) string {
		return strings.Replace(good, "## Pricing", extra+"\n\n## Pricing", 1)
	}
	for _, tc := range []struct {
		name, doc string
		ready     bool
	}{
		{"split-capacity", strings.Replace(good, "- Maximum input tokens: 272,000", "\nCapacity details follow.\n\n- Maximum input tokens: 272,000", 1), true},
		{"split-supported", strings.Replace(good, "- structured_outputs", "- streaming\n\nOther features follow.\n\n- structured_outputs", 1), true},
		{"unrelated-notes", beforePricing("General availability notes.\n\n- Unrelated descriptor") + "\n## Unsupported features\n\n- fine_tuning\n\nFine tuning is not available.\n\n- image_generation\n", true},
		{"other-section-not-capacity", good + "\n## Examples\n\nFor another example the maximum input tokens can vary.\n", true},
		{"second-list-conflict", beforePricing("Notes.\n\n- Maximum input tokens: 16,000"), false},
		{"second-list-identical-duplicate", beforePricing("Notes.\n\n- Maximum input tokens: 272,000"), false},
		{"subheading-contradiction", beforePricing("### Additional limits\n\n- 16,000 context window"), false},
		{"prose-contradiction", beforePricing("Maximum input tokens: 16,000"), false},
		{"ambiguous-marked-up-fact", beforePricing("- Maximum **input** tokens: 16,000"), false},
		{"unrecognized-limit-format", beforePricing("- Context: 16,000 tokens"), false},
		{"nested-list-contradiction", beforePricing("- Additional limits\n  - Maximum input tokens: 16,000"), false},
		{"second-snapshot", beforePricing("Notes.\n\n- Default snapshot: `gpt-5.4-mini`"), false},
		{"second-modality", beforePricing("Notes.\n\n- Output modalities: image"), false},
		{"model-details-feature-contradiction", beforePricing("### Unsupported features\n\n- structured_outputs"), false},
		{"unsupported-second-list", good + "\n## Unsupported features\n\n- fine_tuning\n\nNotes.\n\n- structured_outputs\n", false},
		{"unsupported-lower-heading", good + "\n## Unsupported features\n\n- fine_tuning\n\n### Others\n\n- structured_outputs\n", false},
		{"unsupported-prose", good + "\n## Unsupported features\n\n- fine_tuning\n\nStructured outputs not available.\n", false},
		{"unsupported-schema-prose", good + "\n## Unsupported features\n\n- fine_tuning\n\nJSON **schema** not available.\n", false},
		{"supported-second-duplicate", good + "\nNotes.\n\n- structured_outputs\n", false},
		{"misleading-supported-subheading", strings.Replace(good, "- structured_outputs", "- streaming\n\n### Unsupported features\n\n- structured_outputs", 1), false},
		{"endpoint-subheading-conflict", strings.Replace(good, "## Supported features", "### Additional endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n| Responses | `v1/responses` | Unsupported |\n\n## Supported features", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixtureRate(t, "openai", model, openAIStandardFixture, tc.doc)
			if tc.ready {
				require.Equal(t, OpenAIModelLimits{400000, 272000, 128000}, f.CommerceLimits)
			} else {
				require.Zero(t, f.CommerceLimits)
			}
			require.EqualValues(t, 1_000_000_000, f.EnterpriseMaxInput, "ordinary tariff unaffected")
		})
	}
}

func TestOpenAICapacityDocumentsKnownChangeInvalidatesWithoutNewNetworkRead(t *testing.T) {
	doc, card := openAIStandardFixture, modelCapacityFixture()
	reads := 0
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		reads++
		if req.URL.String() == openAIURL {
			return publicReply(doc), nil
		}
		return publicReply(card), nil
	}))
	now := time.Now()
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	f, why := c.Resolve(t.Context(), "openai", "gpt-5.4-mini", allow)
	require.Empty(t, why)
	n := reads
	require.True(t, c.CommerceDocumentsCurrent(f.PublicModel, f.Document, f.Detail))
	cap := ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: f.PublicModel, Snapshot: f.ConfirmedSnapshot, ContextTokens: f.CommerceLimits.Context, InputTokens: f.CommerceLimits.Input, OutputTokens: f.CommerceLimits.Output, PriceDocumentSHA: hex.EncodeToString(f.Document[:]), ModelCardSHA: hex.EncodeToString(f.Detail[:]), SourceSHA: strings.Repeat("a", 64), ObservedAt: now.Unix(), ValidUntil: now.Add(ai.CommerceModelCapacityLifetime).Unix()}
	current := func(cat *Catalog) bool {
		_, ok := cat.CommerceExecutionDocumentsCurrent(f.Model, cap, f.EnterpriseMaxInput, f.Input, f.Output, f.Cached, now)
		return ok
	}
	require.True(t, current(c))
	require.False(t, current(New(nil)))
	require.Equal(t, n, reads)
	now = now.Add(2 * time.Minute)
	card = strings.Replace(card, "400,000 context window", "399,000 context window", 1)
	_, why = c.Resolve(t.Context(), "openai", "gpt-5.4-mini", allow)
	require.Empty(t, why)
	n = reads
	require.False(t, c.CommerceDocumentsCurrent(f.PublicModel, f.Document, f.Detail))
	require.False(t, current(c))
	require.Equal(t, n, reads)
	now = now.Add(2 * time.Minute)
	card = modelCapacityFixture()
	doc = strings.Replace(doc, "$0.75 |", "$0.76 |", 1)
	_, why = c.Resolve(t.Context(), "openai", "gpt-5.4-mini", allow)
	require.NotEmpty(t, why)
	n = reads
	require.False(t, c.CommerceDocumentsCurrent(f.PublicModel, f.Document, f.Detail))
	require.Equal(t, n, reads)
}
