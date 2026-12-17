package listinghttp

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/stretchr/testify/require"
)

type targetDraftStub struct {
	reads, saves int
	fail         error
}

func (s *targetDraftStub) Read(_ context.Context, item, store, key string) (listingapp.TargetCopyDraftView, error) {
	s.reads++
	return listingapp.TargetCopyDraftView{ItemID: item, StoreID: store}, nil
}
func (s *targetDraftStub) Save(_ context.Context, item, store, key string, _ copydraft.SaveInput) (listingapp.TargetCopyDraftView, error) {
	s.saves++
	return listingapp.TargetCopyDraftView{ItemID: item, StoreID: store}, s.fail
}

func TestWalmartReuseDraftRejectsAuthorityAndOutputFieldsAtHTTPBoundary(t *testing.T) {
	stub := &targetDraftStub{}
	app := &listingapp.Application{WalmartDrafts: stub}
	path := ListingBasePath + "/collection-items/" + uuid.NewString() + "/walmart-us-drafts/" + uuid.NewString()
	key := uuid.NewString()
	proof := strings.Repeat("a", 64)
	body := `{"receiptId":"` + uuid.NewString() + `","originProof":"` + proof + `","targetProof":"` + proof + `","expectedRevision":0,"content":{"title":"","description":""}}`
	router := gin.New()
	count := 0
	for _, d := range ListingRoutes(app, func(ctx context.Context, auth string) (context.Context, error) { return ctx, nil }) {
		if !strings.Contains(d.Path, "/walmart-us-drafts/") || strings.Contains(d.Path, "/review") {
			continue
		}
		count++
		require.False(t, IsPreparationRoute(d.Method, d.Path))
		require.False(t, IsPrivateDraftReadRoute(d.Method, d.Path))
		if d.Method == "POST" {
			require.Equal(t, preparation.PermissionManage, d.Permission)
		} else {
			require.Equal(t, preparation.PermissionRead, d.Permission)
		}
		router.Handle(d.Method, d.Path, d.Handler)
	}
	require.Equal(t, 3, count)
	request := func(method, url, payload, key string, status int) {
		t.Helper()
		var reader io.Reader
		if payload != "" {
			reader = strings.NewReader(payload)
		}
		req := httptest.NewRequest(method, url, reader)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if payload != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
	request("GET", path, "", "", 200)
	request("GET", path+"/commands/"+key, "", "", 200)
	request("GET", path+"/commands/latest", "", "", 400)
	request("GET", path+"?organization=other", "", "", 400)
	request("GET", path, body, "", 400)
	request("GET", path, "", key, 400)
	request("POST", path, body, "", 400)
	for _, field := range []string{"productKey", "language", "sourceVersion", "approval", "price", "stock", "category", "organizationId", "publish"} {
		request("POST", path, strings.TrimSuffix(body, "}")+`,"`+field+`":"custom"}`, key, 400)
	}
	request("POST", path, strings.Replace(body, `"expectedRevision":0,`, "", 1), key, 400)
	request("POST", path, strings.Replace(body, `"content":{"title":"","description":""}`, `"content":{"title":""}`, 1), key, 400)
	request("POST", path, strings.Replace(body, `"expectedRevision":0,`, `"expectedRevision":0,"expectedRevision":1,`, 1), key, 400)
	request("POST", path, body, key, 200)
	stub.fail = copydraft.ErrUnknown
	request("POST", path, body, key, 409)
	require.Equal(t, 2, stub.reads)
	require.Equal(t, 2, stub.saves)
	app.WalmartDrafts = nil
	request("GET", path, "", "", 404)
	request("POST", path, body, key, 404)
}
