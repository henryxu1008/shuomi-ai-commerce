package testrates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func cacheFixture(slug, heading string) (string, string) {
	sheet := strings.NewReplacer("gpt-future", slug, "# Pricing", "# Pricing\n\n"+threshold+"\n\nSpeed").Replace(openAIStandardFixture)
	card := strings.NewReplacer("# Mini", "# "+heading, "gpt-5.4-mini", slug, "$0.750", "$2", "$0.075", "$0.1", "| Output | $4.5", "| Cache writes | $2.5 | 1M tokens |\n| Output | $10", "- structured_outputs", "- structured_outputs\n- prompt_caching").Replace(modelCapacityFixture())
	return sheet, card
}
func TestCommerceCacheRequiresVerifiedCardGenerationFeatureAndWritePrices(t *testing.T) {
	for _, tc := range []struct {
		slug, title, replace, with string
		allowed                    bool
	}{
		{"gpt-7-example", "GPT-7 Example", "", "", true}, {"gpt-5.6", "GPT-5.6", "", "", true},
		{"gpt-5.5", "GPT-5.5", "", "", false}, {"gpt-7-example", "GPT-7 Other", "", "", false},
		{"example-model", "Example Model", "", "", false}, {"gpt-7-example", "GPT-7 Example", "- prompt_caching", "- streaming", false},
		{"gpt-7-example", "GPT-7 Example", "- prompt_caching", "- prompt_caching\n\n## Unsupported features\n\n- prompt_caching", false},
		{"gpt-7-example", "GPT-7 Example", "| Cache writes | $2.5", "| Cache writes | $9", false},
	} {
		sheet, card := cacheFixture(tc.slug, tc.title)
		if tc.replace != "" {
			card = strings.Replace(card, tc.replace, tc.with, 1)
		}
		f := fixtureRate(t, "openai", tc.slug, sheet, card)
		require.True(t, f.cacheWriteRequired, tc)
		require.Equal(t, tc.allowed, f.explicitCacheEligible, tc)
	}
	sheet, card := cacheFixture("gpt-7-example", "GPT-7 Example")
	a := fixtureRate(t, "openai", "gpt-7-example", sheet, strings.Replace(card, "| Cache writes | $2.5 | 1M tokens |\n", "", 1))
	require.True(t, a.cacheWriteRequired)
	require.False(t, a.explicitCacheEligible)
	legacy := fixtureRate(t, "openai", "gpt-5.4-mini", openAIStandardFixture, modelCapacityFixture())
	require.False(t, legacy.cacheWriteRequired)
	require.False(t, legacy.explicitCacheEligible)
}
func TestCacheGuideEvidenceCoversReviewedSectionAndWholeDocument(t *testing.T) {
	section := "## How caching works\n\n### GPT-5.6 and later\n\nSynthetic reviewed contract."
	doc := []byte("# Prompt caching\n\n" + section + "\n\n## Other material\n\nExample.")
	sha := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	proof := cacheGuideProof(doc, sha([]byte(section)))
	require.Equal(t, sha(doc), proof)
	changed := append(append([]byte{}, doc...), []byte(" extra example")...)
	require.NotEqual(t, proof, cacheGuideProof(changed, sha([]byte(section))))
	require.Empty(t, cacheGuideProof(doc, reviewedCacheSemantics))
	for _, bad := range []string{strings.Replace(string(doc), "Synthetic", "Different", 1), string(doc) + "\n\n" + section, strings.Replace(string(doc), "# Prompt caching", "# Not the guide", 1)} {
		require.Empty(t, cacheGuideProof([]byte(bad), sha([]byte(section))))
	}
}
func TestCommerceCacheGuideMissingDoesNotDowngradeAndHandoffIsLocal(t *testing.T) {
	const slug = "gpt-7-example"
	sheet, card := cacheFixture(slug, "GPT-7 Example")
	now := time.Now().UTC()
	var reads []string
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		require.True(t, documentRequestAllowed(r))
		reads = append(reads, r.URL.String())
		switch r.URL.String() {
		case openAIURL:
			return publicReply(sheet), nil
		case openAICacheGuideURL:
			return publicReply("# Outdated guide"), nil
		default:
			return publicReply(card), nil
		}
	}))
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	c.RefreshCommerceDocuments(t.Context(), slug, func(context.Context) bool { return false })
	require.Empty(t, reads)
	c.RefreshCommerceDocuments(t.Context(), slug, allow)
	require.Equal(t, []string{openAIURL, "https://developers.openai.com/api/docs/models/" + slug + ".md", openAICacheGuideURL}, reads)
	f, ok := c.Current("openai", slug, now)
	require.True(t, ok)
	require.True(t, f.explicitCacheEligible)
	cap := ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: f.PublicModel, Snapshot: f.ConfirmedSnapshot, ContextTokens: f.CommerceLimits.Context, InputTokens: f.CommerceLimits.Input, OutputTokens: f.CommerceLimits.Output, PriceDocumentSHA: hex.EncodeToString(f.Document[:]), ModelCardSHA: hex.EncodeToString(f.Detail[:]), SourceSHA: strings.Repeat("b", 64), ObservedAt: now.Unix(), ValidUntil: now.Add(time.Hour).Unix()}
	route := func() (string, bool) {
		return c.CommerceExecutionDocumentsCurrent(slug, cap, f.EnterpriseMaxInput, f.Input, f.Output, f.Cached, now)
	}
	proof, ok := route()
	require.False(t, ok)
	require.Empty(t, proof)
	b := c.books["openai"]
	b.cacheGuideAt, b.cacheGuideSHA = now, strings.Repeat("b", 64)
	proof, ok = route()
	require.True(t, ok)
	require.Equal(t, b.cacheGuideSHA, proof)
	b.cacheGuideAt = now.Add(-ai.CommerceModelCapacityLifetime)
	_, ok = route()
	require.False(t, ok)
	b.cacheGuideAt = now
	cap.Snapshot = "wrong"
	_, ok = route()
	require.False(t, ok)
	require.Len(t, reads, 3)
	b.cacheGuideAt = now.Add(-ai.CommerceModelCapacityLifetime + 6*time.Hour)
	c.refreshCacheGuide(t.Context(), b, allow)
	require.Len(t, reads, 4, "check again before the last background interval ends")
	require.Empty(t, b.cacheGuideSHA, "a changed caching contract blocks the old terms")
	for _, url := range []string{openAICacheGuideURL + "?model=" + slug, strings.Replace(openAICacheGuideURL, "prompt-caching", "other", 1)} {
		require.False(t, documentRequestAllowed(docRequest(t, url)))
	}
}
