package testrates

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type imageRoundTrip func(*http.Request) (*http.Response, error)

func (f imageRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSameSourceChangeInvalidatesOppositeQuotes(t *testing.T) {
	c := New(imageRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {documentType(r.URL.String())}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	}))
	live := func(context.Context) bool { return true }
	for _, vendor := range []string{"google", "openrouter"} {
		b := c.books[vendor]
		url := providerpreset.OfficialTextPriceURL(vendor)
		if vendor == "openrouter" {
			url = routerImageURL
		}
		b.images = imageDirectory{source: url, ids: []string{"old"}, until: time.Now().Add(time.Minute)}
		b.rows = map[string]Observation{"img": {Preset: ai.PresetImage{Provider: vendor}, Source: url, Until: b.images.until}}
		c.loadPublic(t.Context(), b, vendor, live)
		require.Equal(t, vendor == "openrouter", len(b.images.ids) != 0)
		require.Equal(t, vendor == "openrouter", len(b.rows) != 0)
		b.images = imageDirectory{}
		b.digest = [32]byte{42}
		b.freshUntil = time.Now().Add(time.Minute)
		b.rows = map[string]Observation{"txt": {Source: providerpreset.OfficialTextPriceURL(vendor), Until: b.freshUntil}}
		c.loadImages(t.Context(), b, vendor, live)
		require.Equal(t, vendor == "openrouter", !b.freshUntil.IsZero())
		require.Equal(t, vendor == "openrouter", len(b.rows) != 0)
	}
}
func TestCompanionInvalidationIsScoped(t *testing.T) {
	for _, provider := range []string{"volcengine", "zhipu", "siliconflow"} {
		b := &book{images: imageDirectory{ids: []string{"old"}}, freshUntil: time.Now().Add(time.Minute), rows: map[string]Observation{"txt": {}, "img": {Preset: ai.PresetImage{Provider: provider}}}}
		source := publicIDSource(provider)
		if provider == "siliconflow" {
			source = siliconImageDoc
		}
		b.observeSchedule(provider, source, [32]byte{1})
		_, text := b.rows["txt"]
		_, img := b.rows["img"]
		require.Equal(t, provider == "siliconflow", text && !b.freshUntil.IsZero())
		require.Equal(t, provider == "zhipu", img && len(b.images.ids) > 0)
	}
}
func TestDedicatedImageDirectoryBoundaries(t *testing.T) {
	if !allowedPresetSource("https://openrouter.ai/api/v1/images/models") || !allowedPresetSource("https://openrouter.ai/api/v1/images/models/a/b/endpoints") {
		t.Fatal("image endpoints not admitted")
	}
	if allowedPresetSource("https://openrouter.ai/api/v1/images/models/a/../secret/endpoints") || allowedPresetSource("https://openrouter.ai/api/v1/images/models/a/b/endpoints?key=x") {
		t.Fatal("open path")
	}
	got := false
	c := New(imageRoundTrip(func(r *http.Request) (*http.Response, error) {
		got = true
		t.Fatal("unexpected network request")
		return nil, nil
	}))
	if _, why := c.ResolveAbility(context.Background(), "openrouter", "org/private", "editing", func(context.Context) bool { return false }); why != "account-changed" || got {
		t.Fatal(why)
	}
	if _, ok := c.CurrentAbility("openrouter", "org/private", "editing", time.Now()); ok {
		t.Fatal("unpriced")
	}
}
