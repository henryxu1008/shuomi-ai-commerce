package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

type adviceOnlyHTTP struct {
	selectionHTTPService // Other methods (including the original mutating readback) may not be called.
	calls                int
}

func (a *adviceOnlyHTTP) listingAdvice(context.Context, string, string) (listingAdviceDTO, error) {
	a.calls++
	return listingAdviceDTO{}, collection.ErrForbidden
}

func TestListingAdviceHTTPRejectsInputAndNeverEchoesPrivateReferences(t *testing.T) {
	a := &adviceOnlyHTTP{}
	route := selectionListingAdviceRoute(a, func(ctx context.Context, _, action string) (context.Context, error) {
		require.Equal(t, "listing-advice", action)
		return ctx, nil
	})
	r := gin.New()
	r.GET(route.Path, route.Handler)
	path := productSelectionBase + "/contexts/" + uuid.NewString() + "/runs/" + uuid.NewString() + "/listing-advice"
	for _, c := range []struct {
		url, body string
		status    int
		code      string
	}{
		{path + "?other=1", "", 400, "INVALID_REQUEST"}, {path, "{}", 400, "INVALID_REQUEST"},
		{path, "", 403, "PERMISSION_DENIED"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.url, strings.NewReader(c.body)))
		require.Equal(t, c.status, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		require.JSONEq(t, `{"code":"`+c.code+`"}`, w.Body.String())
	}
	require.Equal(t, 1, a.calls)
}
