package testrates

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type publicTransport func(*http.Request) (*http.Response, error)

func (f publicTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func publicReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown; charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestPublicFetchIsAnonymousAndBounded(t *testing.T) {
	for _, mode := range []string{"redirect", "oversized", "error", "wrong-type", "timeout", "ok"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "GET", r.Method)
				require.Equal(t, "https://developers.openai.com/api/docs/pricing.md", r.URL.String())
				require.Empty(t, r.Header.Get("Authorization"))
				require.Empty(t, r.Header.Get("Cookie"))
				res := publicReply("content")
				switch mode {
				case "redirect":
					res.StatusCode = 302
					res.Header.Set("Location", "https://example.invalid")
				case "oversized":
					res = publicReply(strings.Repeat("a", 256*1024+1))
				case "error":
					res.StatusCode = 429
				case "wrong-type":
					res.Header.Set("Content-Type", "text/html")
				case "timeout":
					return nil, context.DeadlineExceeded
				}
				return res, nil
			}))
			allow := func(context.Context) bool { return true }
			_, why := c.Resolve(t.Context(), "openai", "private/test", allow)
			require.Equal(t, 1, calls)
			if mode == "ok" {
				require.Equal(t, "price-missing", why)
			} else {
				require.Equal(t, "price-unavailable", why)
			}
			_, why = c.Resolve(t.Context(), "bailian", "not-public", func(context.Context) bool { return false })
			require.Equal(t, "account-changed", why)
			require.Equal(t, 1, calls)
			_, ok := c.Current("openai", "private/test", time.Now())
			require.False(t, ok)
		})
	}
}

func TestObservationBoundToOriginalDeadlineAndPublicSource(t *testing.T) {
	now := time.Now().UTC()
	docs := openAIStandardFixture
	detail := openAIDetailFixture
	calls := 0
	c := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Empty(t, req.Header.Get("Authorization"))
		require.Empty(t, req.Header.Get("Cookie"))
		switch req.URL.String() {
		case openAIURL:
			return publicReply(docs), nil
		case "https://developers.openai.com/api/docs/models/gpt-5.4-mini.md":
			return publicReply(detail), nil
		default:
			t.Fatal("unexpected public URL")
		}
		return nil, context.Canceled
	}))
	c.now = func() time.Time { return now }
	allow := func(context.Context) bool { return true }
	const alias = "gpt-5.4-mini"
	const dated = alias + "-2026-03-17"
	r, why := c.Resolve(t.Context(), "openai", dated, allow)
	require.Empty(t, why)
	require.Equal(t, dated, r.Model)
	require.Equal(t, 2, calls)
	now = now.Add(15 * time.Second)
	again, why := c.Resolve(t.Context(), "openai", dated, allow)
	require.Empty(t, why)
	require.Equal(t, r, again)
	require.Equal(t, 2, calls)
	_, ok := c.Current("openai", dated, r.Until)
	require.False(t, ok)
	docs = strings.Replace(docs, "$0.75", "$0.85", 1)
	_, why = c.Resolve(t.Context(), "openai", alias, allow)
	require.Equal(t, "price-missing", why)
	_, ok = c.Current("openai", dated, now)
	require.False(t, ok)
	detail = strings.Replace(detail, "$0.750", "$0.850", 1)
	updated, why := c.Resolve(t.Context(), "openai", alias, allow)
	require.Empty(t, why)
	require.EqualValues(t, 850000, updated.Input)
	require.NotEqual(t, r.Document, updated.Document)
	require.Equal(t, dated, updated.Snapshot)
	before := calls
	_, why = c.Resolve(t.Context(), "openai", "private/model", allow)
	require.Equal(t, "price-missing", why)
	require.Equal(t, before+1, calls)
	// Revocation between catalog and detail must stop the second HTTP request.
	before = calls
	_, why = c.Resolve(t.Context(), "openai", dated, func(context.Context) bool { return calls == before })
	require.Equal(t, "account-changed", why)
	require.Equal(t, before+1, calls)
}

func TestOneSourceReadAtATimeAndAliasInvalidation(t *testing.T) {
	const alias = "gpt-5.4-mini"
	const dated = alias + "-2026-03-17"
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan string, 1)
	detail := openAIDetailFixture
	once := true
	catalog := New(publicTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == openAIURL {
			if once {
				once = false
				close(started)
				<-release
			}
			return publicReply(openAIStandardFixture), nil
		}
		return publicReply(detail), nil
	}))
	allow := func(context.Context) bool { return true }
	go func() { _, why := catalog.Resolve(t.Context(), "openai", dated, allow); done <- why }()
	<-started
	_, why := catalog.Resolve(t.Context(), "openai", alias, allow)
	close(release)
	require.Equal(t, "price-unavailable", why)
	require.Empty(t, <-done)
	_, ok := catalog.Current("openai", dated, time.Now())
	require.True(t, ok)
	detail = strings.Replace(detail, "2026-03-17", "2026-03-18", 1)
	next, why := catalog.Resolve(t.Context(), "openai", alias, allow)
	require.Empty(t, why)
	require.Equal(t, "gpt-5.4-mini-2026-03-18", next.Snapshot)
	_, ok = catalog.Current("openai", dated, time.Now())
	require.False(t, ok)
}

func TestNoPriceForRetiredOfficialModel(t *testing.T) {
	p, ok := openAIPrice([]byte(openAIStandardFixture), "gpt-5.4-mini")
	require.True(t, ok)
	_, ok = verifyOpenAI(p, []byte(strings.Replace(openAIDetailFixture, "## Model details", "Status: Shut down\n\n## Model details", 1)), p.Model)
	require.False(t, ok)
}
