package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestLocalAbilitiesUseExistingPublicSheetWithoutFetchingOrQuoting(t *testing.T) {
	const pictures = "\nPrices per 1M tokens unless noted.\n\n<a id=\"image-generation\"></a>\n\nImages\n\nSpeed\n\nStandard\n\n### Grouped Pricing Table data\n\n" +
		"| Model | Modality | Input | Output | Cached input |\n|---|---|---|---|---|\n| gpt-image-2 | Image | $8.00 | $30.00 | $2.00 |\n| gpt-image-2 | Text | $5.00 | - | $1.25 |\n"
	bj := strings.Replace(bjImageSheet, "future-output", "qwen-image-2.1-pro", 1)
	bj = strings.Replace(bj, "</tbody>", "<tr><td>qwen-image-2.1-turbo</td><td>0.1元/张</td><td>10张</td></tr></tbody>", 1)
	for _, tc := range []struct {
		provider, url, doc, text string
		images                   []string
	}{
		{"openai", openAIURL, openAIStandardFixture + pictures, "gpt-5.4-mini", []string{"gpt-image-2"}},
		{"bailian", bailianURL, bjTable + "\n" + bj, "future-qwen", []string{"qwen-image-2.1-pro", "qwen-image-2.1-turbo"}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			calls := 0
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, tc.url, r.URL.String())
				return publicReply(tc.doc), nil
			}))
			ids := append([]string{tc.text, "unknown-image", "future-output"}, tc.images...)
			require.Empty(t, c.LocalAbilities(t.Context(), tc.provider, ids))
			require.Zero(t, calls)
			now := time.Now()
			c.now = func() time.Time { return now }
			preview := c.Preview(t.Context(), tc.provider, []string{tc.text}, func(context.Context) bool { return true })
			require.NotEmpty(t, preview)
			now = now.Add(2 * time.Hour)
			b := c.books[tc.provider]
			b.fetching.Lock()
			defer b.fetching.Unlock()
			got := c.LocalAbilities(t.Context(), tc.provider, ids)
			require.Equal(t, DirectoryHint{Text: true}, got[tc.text])
			require.Zero(t, got["unknown-image"])
			require.Zero(t, got["future-output"])
			for _, id := range tc.images {
				require.Equal(t, DirectoryHint{Generation: true, Editing: true}, got[id])
				_, ok := c.CurrentAbility(tc.provider, id, "generation", now)
				require.False(t, ok)
			}
			require.Equal(t, 1, calls)
		})
	}
}

func TestLocalAbilitiesRespectDistinctCapabilitiesAndProviders(t *testing.T) {
	c := New(publicTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("category listing must never access the network")
		return nil, nil
	}))
	b := c.books["openrouter"]
	b.hints = map[string]DirectoryHint{"vendor/model": {Text: true, Vision: true}, "other/private": {Text: true}}
	b.images.hints = map[string]DirectoryHint{"vendor/model": {Editing: true}, "another/model": {Generation: true}}
	ids := []string{"vendor/model", "another/model"}
	got := c.LocalAbilities(t.Context(), "openrouter", ids)
	require.Equal(t, DirectoryHint{Text: true, Vision: true, Editing: true}, got["vendor/model"])
	require.Equal(t, DirectoryHint{Generation: true}, got["another/model"])
	require.NotContains(t, got, "other/private")
	require.Empty(t, c.LocalAbilities(t.Context(), "openai", ids))
	require.Empty(t, c.LocalAbilities(t.Context(), "compatible", ids))
}

func TestLocalAbilitiesRetainPublicInputModalitiesWithoutVisionQuote(t *testing.T) {
	calls := 0
	const model = "gpt-5.4-mini"
	detail := openAIDetailFixture
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() == openAIURL {
			return publicReply(openAIStandardFixture), nil
		}
		require.Equal(t, "https://developers.openai.com/api/docs/models/gpt-5.4-mini.md", r.URL.String())
		return publicReply(detail), nil
	}))
	now := time.Now()
	c.now = func() time.Time { return now }
	for i, vision := range []bool{true, false} {
		if !vision {
			detail = strings.Replace(detail, "text, image", "text", 1)
		}
		rate, why := c.Resolve(t.Context(), "openai", model, func(context.Context) bool { return true })
		require.Empty(t, why)
		got := c.LocalAbilities(t.Context(), "openai", []string{model, rate.Snapshot, "unknown"})
		require.Equal(t, DirectoryHint{Text: true, Vision: vision}, got[model])
		require.Equal(t, got[model], got[rate.Snapshot])
		require.NotContains(t, got, "unknown")
		_, ok := c.CurrentAbility("openai", model, "vision", now)
		require.False(t, ok)
		require.Equal(t, (i+1)*2, calls)
		now = now.Add(2 * time.Hour)
	}
}
