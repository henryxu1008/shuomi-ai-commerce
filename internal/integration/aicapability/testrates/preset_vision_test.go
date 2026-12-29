package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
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
