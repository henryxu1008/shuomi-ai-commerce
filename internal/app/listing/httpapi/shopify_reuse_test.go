package listinghttp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/stretchr/testify/require"
)

type testDraftReader struct{ reads int }

func (r *testDraftReader) History(_ context.Context, itemID, after string) (listingapp.ShopifyDraftHistory, error) {
	r.reads++
	return listingapp.ShopifyDraftHistory{ItemID: itemID, Next: after, Drafts: []listingapp.ShopifyDraftSummary{}}, nil
}
func (r *testDraftReader) Preview(_ context.Context, itemID, receiptID string) (listingapp.WalmartTextPreview, error) {
	r.reads++
	return listingapp.WalmartTextPreview{ItemID: itemID, Source: listingapp.ShopifyDraftSummary{ReceiptID: receiptID}}, nil
}

func TestShopifyReuseOnlyAdmitsPrivateReadAndExactPreview(t *testing.T) {
	item, receipt := uuid.NewString(), uuid.NewString()
	bind := func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }
	// Full Supply checks its route set before the trial router filters it.
	// Optional absence of the reader must not change that contract.
	disabled := gin.New()
	count := 0
	for _, r := range ListingRoutes(&listingapp.Application{}, bind) {
		if strings.Contains(r.Path, "/shopify-drafts") {
			count++
			disabled.Handle(r.Method, r.Path, r.Handler)
		}
	}
	require.Equal(t, 2, count)
	for _, suffix := range []string{"", "/" + receipt + "/walmart-us-preview"} {
		w := httptest.NewRecorder()
		disabled.ServeHTTP(w, httptest.NewRequest("GET", ListingBasePath+"/collection-items/"+item+"/shopify-drafts"+suffix, nil))
		require.Equal(t, 404, w.Code)
	}
	reader := &testDraftReader{}
	router := gin.New()
	for _, r := range ListingRoutes(&listingapp.Application{ShopifyReuse: reader}, bind) {
		if !strings.Contains(r.Path, "/shopify-drafts") {
			continue
		}
		require.Equal(t, "GET", r.Method)
		if strings.HasSuffix(r.Path, "walmart-us-preview") {
			require.Equal(t, preparation.PermissionManage, r.Permission)
		} else {
			require.Equal(t, preparation.PermissionRead, r.Permission)
		}
		require.False(t, IsPrivateDraftReadRoute(r.Method, r.Path))
		require.False(t, IsPreparationRoute(r.Method, r.Path))
		router.Handle(r.Method, r.Path, r.Handler)
	}
	path := ListingBasePath + "/collection-items/" + item + "/shopify-drafts"
	preview := path + "/" + receipt + "/walmart-us-preview"
	for _, tc := range []struct {
		path, body, header string
		status             int
	}{
		{path, "", "", 200}, {path + "?after=" + receipt, "", "", 200}, {preview, "", "", 200},
		{path + "?after=" + receipt + "&after=" + receipt, "", "", 400}, {path + "?after=", "", "", 400}, {path + "?member=other", "", "", 400},
		{path, "{}", "", 400}, {path, "", "Idempotency-Key", 400}, {preview, "", "Content-Encoding", 400},
		{preview + "?language=fr-FR", "", "", 400}, {preview, "{}", "", 400},
	} {
		req := httptest.NewRequest("GET", tc.path, strings.NewReader(tc.body))
		if tc.header != "" {
			req.Header.Set(tc.header, "not-allowed")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, tc.path)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		if tc.status == 200 {
			require.Contains(t, w.Body.String(), item)
			if tc.path != path {
				require.Contains(t, w.Body.String(), receipt)
			}
		}
	}
	require.Equal(t, 3, reader.reads)
}
