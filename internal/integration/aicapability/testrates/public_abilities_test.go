package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReadPublicAbilities(t *testing.T) {
	for _, tc := range []struct {
		provider string
		docs     map[string]string
		want     map[string]DirectoryHint
	}{
		{"openai", map[string]string{openAIURL: openAIStandardFixture + "\n# Multimodal\n" + verifiedPictures,
			"https://developers.openai.com/api/docs/models/gpt-5.4-mini.md": openAIDetailFixture,
			"https://developers.openai.com/api/docs/models/some-picture.md": strings.Replace(imageDetailFixture, "Image edit", "Other", 1)},
			map[string]DirectoryHint{"gpt-5.4-mini": {Text: true, Vision: true}, "some-picture": {Generation: true}, "some-picture-2026-01-01": {Generation: true}}},
		{"bailian", map[string]string{bailianURL: bjTable + "\n" + bjImageSheet, bailianVisionURL: bjVisionList},
			map[string]DirectoryHint{"future-qwen": {Text: true, Vision: true}, "future-output": {Generation: true, Editing: true}}},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			seen := map[string]bool{}
			c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
				url := req.URL.String()
				require.Empty(t, req.Header.Get("Authorization"))
				require.Contains(t, tc.docs, url)
				require.False(t, seen[url])
				seen[url] = true
				return publicReply(tc.docs[url]), nil
			}))
			ids := []string{"private-not-public", "some-picture-2026-01-02"}
			for id := range tc.want {
				ids = append(ids, id)
			}
			allow := func(context.Context, string) bool { return true }
			require.Empty(t, c.ReadPublicAbilities(t.Context(), tc.provider, ids, func(context.Context, string) bool { return false }))
			require.Empty(t, seen)
			got := c.ReadPublicAbilities(t.Context(), tc.provider, ids, allow)
			require.Equal(t, tc.want, got)
			require.Len(t, seen, len(tc.docs))
			require.Empty(t, c.LocalAbilities(t.Context(), tc.provider, ids))
			for _, id := range ids {
				_, ok := c.Current(tc.provider, id, time.Now())
				require.False(t, ok)
			}
		})
	}
}
