package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestVisionRouterLocksExactRouteAndTokenOnlyMeter(t *testing.T) {
	for _, change := range []string{"", "text", "image-price", "endpoint-price", "drift"} {
		t.Run(change, func(t *testing.T) {
			index, detail := routerIndex, routerDetail(routerEP)
			switch change {
			case "text":
				index = strings.Replace(index, `,"image"`, "", 1)
			case "image-price":
				index = strings.Replace(index, `"discount":0`, `"image":"0.01"`, 1)
			case "endpoint-price":
				detail = strings.Replace(detail, `"discount":0`, `"image":"0.01"`, 1)
			case "drift":
				detail = strings.Replace(detail, `"Seller"`, `"Other"`, 1)
			}
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				require.Empty(t, r.Header.Get("Authorization"))
				doc := index
				if strings.HasSuffix(r.URL.Path, "/endpoints") {
					doc = detail
				}
				resp := publicReply(doc)
				resp.Header.Set("Content-Type", "application/json")
				return resp, nil
			}))
			_, why := c.ResolveAbility(t.Context(), "openrouter", routerModel, "vision", func(context.Context) bool { return true })
			require.Equal(t, change == "", why == "", why)
			_, ok := c.CurrentAbility("openrouter", routerModel, "vision", time.Now())
			require.Equal(t, change == "", ok)
			_, ok = c.Current("openrouter", routerModel, time.Now())
			require.False(t, ok)
		})
	}
}

func TestColdVisionChoiceWaitsOnlyForLocalContention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const id = "saved"
		n := 0
		c := New(publicTransport(func(*http.Request) (*http.Response, error) {
			n++
			return nil, context.DeadlineExceeded
		}))
		b := c.books["openai"]
		b.rows = map[string]Observation{}
		b.fetching.Lock()
		go func() {
			time.Sleep(150 * time.Millisecond)
			b.mu.Lock()
			b.rows[rateKey(id, "vision")] = Observation{Price: Price{Model: id}, Until: time.Now().Add(time.Minute)}
			b.mu.Unlock()
			b.fetching.Unlock()
		}()
		allow := func(context.Context) bool { return true }
		r, why := c.ResolveVerifiedVision(t.Context(), "openai", id, allow)
		require.Empty(t, why)
		require.Equal(t, id, r.Model)
		require.Zero(t, n)
		// Cancellation and actual upstream failures must not be retried.
		b.fetching.Lock()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		_, why = c.ResolveVerifiedVision(ctx, "openai", "other", allow)
		require.Equal(t, "price-unavailable", why)
		require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
		b.fetching.Unlock()
		_, why = c.ResolveVerifiedVision(t.Context(), "openai", "other", allow)
		require.Equal(t, "price-unavailable", why)
		require.Equal(t, 1, n)
	})
}
