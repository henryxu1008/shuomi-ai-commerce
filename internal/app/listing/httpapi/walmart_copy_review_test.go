package listinghttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/stretchr/testify/require"
)

type walmartReviewHTTPStub struct {
	options, fields, prepares, confirms int
	fail                                error
}

func (s *walmartReviewHTTPStub) Options(context.Context, string, string) (listingapp.WalmartReviewOptions, error) {
	s.options++
	return listingapp.WalmartReviewOptions{}, s.fail
}
func (s *walmartReviewHTTPStub) Requirements(context.Context, string, string, string) (listingapp.WalmartReviewRequirements, error) {
	s.fields++
	return listingapp.WalmartReviewRequirements{}, s.fail
}
func (s *walmartReviewHTTPStub) Prepare(context.Context, string, string, copydraft.ReviewInput) (listingapp.WalmartReviewPreview, error) {
	s.prepares++
	return listingapp.WalmartReviewPreview{}, s.fail
}
func (s *walmartReviewHTTPStub) Confirm(context.Context, string, string, string, copydraft.ReviewConfirm) (listingapp.TargetCopyDraftView, error) {
	s.confirms++
	return listingapp.TargetCopyDraftView{}, s.fail
}

func TestWalmartCopyReviewOnlyAdmitsExplicitLocalManageCommands(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &walmartReviewHTTPStub{}
	app := &listingapp.Application{WalmartCopyReview: stub}
	path := ListingBasePath + "/collection-items/" + uuid.NewString() + "/walmart-us-drafts/" + uuid.NewString() + "/review"
	router := gin.New()
	var count int
	for _, route := range ListingRoutes(app, func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }) {
		if !strings.Contains(route.Path, "/walmart-us-drafts/") || !strings.Contains(route.Path, "/review") {
			continue
		}
		count++
		require.Equal(t, preparation.PermissionManage, route.Permission)
		require.False(t, IsPreparationRoute(route.Method, route.Path))
		require.False(t, IsPrivateDraftReadRoute(route.Method, route.Path))
		router.Handle(route.Method, route.Path, route.Handler)
	}
	require.Equal(t, 4, count)
	in := copydraft.ReviewInput{DraftID: uuid.NewString(), ExpectedRevision: 1, RuleRecordID: uuid.NewString(), SourceSKU: "isolated-spec",
		Identifier: walmart.Identifier{Type: "GTIN", ID: "00012345678905"}, Condition: "New", Price: "20.01", ShippingWeight: "1", MainImageID: "approved",
		Values: map[string]string{}, EnglishConfirmed: true}
	marshal := func(v any) string { data, err := json.Marshal(v); require.NoError(t, err); return string(data) }
	body := marshal(in)
	confirm := marshal(copydraft.ReviewConfirm{ReviewInput: in, Digest: strings.Repeat("3", 64)})
	key := uuid.NewString()
	call := func(method, url, payload, key string, status int, code string) {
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
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		require.Equal(t, status, out.Code, out.Body.String())
		require.Equal(t, "no-store", out.Header().Get("Cache-Control"))
		if code != "" {
			require.JSONEq(t, `{"code":"`+code+`"}`, out.Body.String())
		}
	}
	call("GET", path, "", "", 200, "")
	call("GET", path+"/rules/"+in.RuleRecordID, "", "", 200, "")
	call("GET", path+"/rules/latest", "", "", 400, "INVALID_REQUEST")
	call("GET", path+"?member=other", "", "", 400, "INVALID_REQUEST")
	call("GET", path, "", key, 400, "INVALID_REQUEST")
	call("POST", path+"/prepare", body, key, 400, "INVALID_REQUEST")
	call("POST", path+"/confirm", confirm, "", 400, "INVALID_REQUEST")
	call("POST", path+"/prepare", strings.Replace(body, `"englishConfirmed":true`, `"englishConfirmed":false`, 1), "", 400, "INVALID_REQUEST")
	for _, extra := range []string{`"outbound":true`, `"organizationId":"other"`, `"imageUrl":"https://fixture.invalid/wrong"`, `"digest":"fake"`, `"values":{}`} {
		call("POST", path+"/prepare", strings.TrimSuffix(body, "}")+","+extra+"}", "", 400, "INVALID_REQUEST")
	}
	call("POST", path+"/prepare", body, "", 200, "")
	call("POST", path+"/confirm", confirm, key, 200, "")
	stub.fail = walmart.ErrGuidedRequirementsUnsupported
	call("GET", path+"/rules/"+in.RuleRecordID, "", "", 422, "UNSUPPORTED_WALMART_FIELDS")
	stub.fail = listingapp.ErrLocalWalmartValidation
	call("POST", path+"/prepare", body, "", 422, "WALMART_LOCAL_VALIDATION_FAILED")
	stub.fail = copydraft.ErrUnknown
	call("POST", path+"/confirm", confirm, key, 409, "OUTCOME_UNKNOWN")
	stub.fail = preparation.ErrForbidden
	call("GET", path, "", "", 403, "PERMISSION_DENIED")
	app.WalmartCopyReview = nil
	call("POST", path+"/confirm", confirm, key, 404, "NOT_FOUND")
	require.Equal(t, 2, stub.options)
	require.Equal(t, 2, stub.fields)
	require.Equal(t, 2, stub.prepares)
	require.Equal(t, 2, stub.confirms)
}
