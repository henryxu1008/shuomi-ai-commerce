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
		if !vision {
			_, why = c.ResolveAbility(t.Context(), "openai", rate.Snapshot, "vision", func(context.Context) bool { return true })
			require.NotEmpty(t, why)
		}
		got := c.LocalAbilities(t.Context(), "openai", []string{model, rate.Snapshot, "unknown"})
		require.Equal(t, DirectoryHint{Text: true, Vision: vision}, got[model])
		require.Equal(t, got[model], got[rate.Snapshot])
		require.NotContains(t, got, "unknown")
		_, ok := c.CurrentAbility("openai", model, "vision", now)
		require.False(t, ok)
		require.Equal(t, 2+i*3, calls)
		now = now.Add(2 * time.Hour)
	}
}

func TestLocalVisionFollowsPublicSpecificationNotLastQuote(t *testing.T) {
	const model = "future-qwen"
	now := time.Now()
	docs := bjVisionList
	calls := 0
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		switch req.URL.String() {
		case bailianURL:
			return publicReply(bjTable + "\n" + bjImageSheet), nil
		case bailianVisionURL:
			return publicReply(docs), nil
		default:
			t.Fatal("unexpected outbound request")
			return nil, nil
		}
	}))
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	_, why := c.ResolveAbility(t.Context(), "bailian", model, "vision", allow)
	require.Empty(t, why)
	now = now.Add(2 * time.Minute)
	_, why = c.ResolveAbility(t.Context(), "bailian", "future-output", "editing", allow)
	require.Empty(t, why)
	_, valid := c.CurrentAbility("bailian", model, "vision", now)
	require.False(t, valid)
	before := calls
	hints := c.LocalAbilities(t.Context(), "bailian", []string{model, "future-qwen-2030", "future-output"})
	require.Equal(t, before, calls)
	require.Equal(t, DirectoryHint{Text: true, Vision: true}, hints[model])
	require.NotContains(t, hints, "future-qwen-2030")
	require.Equal(t, DirectoryHint{Generation: true, Editing: true}, hints["future-output"])
	docs = strings.ReplaceAll(docs, model, "removed")
	_, why = c.ResolveAbility(t.Context(), "bailian", model, "vision", allow)
	require.NotEmpty(t, why)
	require.Equal(t, DirectoryHint{Text: true}, c.LocalAbilities(t.Context(), "bailian", []string{model})[model])
}

const verifiedPictures = "\nPrices per 1M tokens unless noted.\n\n<a id=\"image-generation\"></a>\n\nImages\n\nSpeed\n\nStandard\n\n### Grouped Pricing Table data\n\n" +
	"| Model | Modality | Input | Output | Cached input |\n|---|---|---|---|---|\n| some-picture | Image | $8.00 | $30.00 | $2.00 |\n| some-picture | Text | $5.00 | - | $1.25 |\n"

func TestLocalAbilitiesRetainVerifiedImageSnapshotButNotGuessedDates(t *testing.T) {
	const id = "some-picture-2026-01-01"
	now := time.Now()
	sheet := "# Multimodal\n" + verifiedPictures
	detail := imageDetailFixture
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == openAIURL {
			return publicReply(sheet), nil
		}
		require.Equal(t, "https://developers.openai.com/api/docs/models/some-picture.md", r.URL.String())
		return publicReply(detail), nil
	}))
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	for _, a := range []string{"generation", "editing"} {
		_, why := c.ResolveAbility(t.Context(), "openai", id, a, allow)
		require.Empty(t, why)
	}
	now = now.Add(time.Hour)
	hints := c.LocalAbilities(t.Context(), "openai", []string{id, "some-picture-2026-01-02"})
	require.Equal(t, DirectoryHint{Generation: true, Editing: true}, hints[id])
	require.NotContains(t, hints, "some-picture-2026-01-02")
	_, quoted := c.CurrentAbility("openai", id, "editing", now)
	require.False(t, quoted)
	// A verified endpoint list takes precedence over a general price
	// candidate even when the second endpoint check fails.
	detail = strings.Replace(detail, "Image edit", "Other", 1)
	_, why := c.ResolveAbility(t.Context(), "openai", id, "generation", allow)
	require.Empty(t, why)
	_, why = c.ResolveAbility(t.Context(), "openai", id, "editing", allow)
	require.Equal(t, "unsupported-protocol", why)
	hints = c.LocalAbilities(t.Context(), "openai", []string{id, "some-picture"})
	require.Equal(t, DirectoryHint{Generation: true}, hints["some-picture"])
	require.Equal(t, hints["some-picture"], hints[id])
	sheet = "# New pricing"
	c.Preview(t.Context(), "openai", []string{id}, allow)
	require.Empty(t, c.LocalAbilities(t.Context(), "openai", []string{id}))
}
