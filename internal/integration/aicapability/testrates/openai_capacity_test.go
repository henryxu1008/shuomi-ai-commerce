package testrates

import (
	"context"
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
	require.Equal(t, n, reads)
	now = now.Add(2 * time.Minute)
	card = strings.Replace(card, "400,000 context window", "399,000 context window", 1)
	_, why = c.Resolve(t.Context(), "openai", "gpt-5.4-mini", allow)
	require.Empty(t, why)
	n = reads
	require.False(t, c.CommerceDocumentsCurrent(f.PublicModel, f.Document, f.Detail))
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
