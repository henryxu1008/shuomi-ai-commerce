package testrates

import (
	"context"
	"net/http"
	"testing"
	"time"
)

type imageRoundTrip func(*http.Request) (*http.Response, error)

func (f imageRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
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
