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
			denied, _ := c.ReadPublicAbilities(t.Context(), tc.provider, ids, func(context.Context, string) bool { return false })
			require.Empty(t, denied)
			require.Empty(t, seen)
			got, complete := c.ReadPublicAbilities(t.Context(), tc.provider, ids, allow)
			require.True(t, complete)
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

func TestPublicImageFactsWithoutTextDirectory(t *testing.T) {
	const row = `{"cacheCost":0,"closeModel":false,"cost":2600,"costType":0,"errorReturn":true,"inputTokens":0,"maintenance":"","name":"gpt-image-7.4-flare","outputTokens":0,"type":"image","violationReturn":true}`

	body := consoleSample(`7:["$",{"models":[` + row + `]}]`)
	calls := 0
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		reply := publicReply(body)
		reply.Header.Set("Content-Type", documentType(r.URL.String()))
		return reply, nil
	}))
	const id = "gpt-image-7.4-flare"
	facts, _ := c.ReadPublicAbilities(t.Context(), "grsai", []string{id}, func(context.Context, string) bool { return true })
	require.Equal(t, DirectoryHint{Generation: true, Editing: true}, facts[id])
	require.Equal(t, 1, calls)
}

func TestPublicTextWithoutImageDirectory(t *testing.T) {
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == routerImageURL {
			return nil, context.DeadlineExceeded
		}
		reply := publicReply(routerIndex)
		reply.Header.Set("Content-Type", "application/json")
		return reply, nil
	}))
	facts, complete := c.ReadPublicAbilities(t.Context(), "openrouter", []string{routerModel}, func(context.Context, string) bool { return true })
	require.False(t, complete)
	require.Equal(t, DirectoryHint{Text: true, Vision: true}, facts[routerModel])
}
