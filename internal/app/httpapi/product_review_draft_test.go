package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/stretchr/testify/require"
)

const draftReadBody = `{"action":"read","product_key":"product","base_version":"1","expected_revision":"1","expected_state":"pending"}`

func TestProductReviewDraftHTTPPostgres(t *testing.T) {
	f := newTitleFixture(t)
	require.NoError(t, reviewstore.InstallDraftSchema(f.db))
	server := f.server(t)
	proposal := titleCreate(t, f, "create")
	path := titleBasePath + "/" + proposal.ID + "/draft"
	call := func(actor, body string, status int) string {
		t.Helper()
		req := reviewDraftRequest(path, body)
		req.Header.Set("Authorization", "Bearer "+actor)
		req.Header.Set("X-Expected-User-ID", actor)
		req.Header.Set("X-Expected-Member-ID", "member-B-"+actor)
		record := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(record, req)
		require.Equal(t, status, record.Code, record.Body.String())
		return record.Body.String()
	}
	const save = `{"action":"save","product_key":"product","base_version":"1","expected_revision":"1","expected_state":"pending","mutation_id":"801e6569-2913-4326-8bae-22b6e1ab6f6f","draft_version":"0","values":{"title":"   "}}`
	const saved = `{"draft_version":"1","mutation_id":"801e6569-2913-4326-8bae-22b6e1ab6f6f","values":{"title":"   "}}`
	require.JSONEq(t, `{"draft_version":"0"}`, call("operator", draftReadBody, 200))
	require.JSONEq(t, saved, call("operator", save, 200))
	require.JSONEq(t, saved, call("operator", save, 200))
	require.JSONEq(t, `{"draft_version":"0"}`, call("admin", draftReadBody, 200))
	require.JSONEq(t, `{"error":"operation_conflict"}`, call("operator", strings.Replace(save, "   ", "changed", 1), 409))
	require.JSONEq(t, saved, call("operator", draftReadBody, 200))
	require.Zero(t, f.grants.cached.Load())
	before := titleCall(t, server, "GET", titleBasePath+"/"+proposal.ID, "operator", "B", "", "", 200)
	require.Equal(t, proposal.Revision, before.Revision)
	require.Equal(t, proposal.Title, before.Title)
	titleDecision(t, server, proposal, "edit", "operator", "Committed change", 200)
	call("operator", save, 409)
	require.JSONEq(t, `{"draft_version":"1"}`, call("operator", strings.Replace(draftReadBody, `"expected_revision":"1"`, `"expected_revision":"2"`, 1), 200))
	f.grants.revoked.Store(true)
	call("operator", draftReadBody, 403)
}

func reviewDraftRequest(path, body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer operator")
	req.Header.Set("X-Requested-Organization-ID", "B")
	req.Header.Set("X-Expected-Organization-ID", "B")
	req.Header.Set("X-Expected-User-ID", "operator")
	req.Header.Set("X-Expected-Member-ID", "member-B-operator")
	return req
}

func TestProductReviewDraftHTTPGuards(t *testing.T) {
	const path = titleBasePath + "/:proposal_id/draft"
	for _, route := range trialRouteDescriptorsForAdmission() {
		require.NotEqual(t, path, route.Path)
	}
	bind := func(ctx context.Context, _ string) (context.Context, error) {
		return authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{
			UserID: "operator", TenantID: "B", EffectiveOrganizationID: "B", EffectiveMemberID: "member-B-operator",
		}), nil
	}
	var handler gin.HandlerFunc
	for _, route := range productAgentReviewRoutes(nil, bind) {
		if route.Path == path {
			require.Equal(t, http.MethodPost, route.Method)
			require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, route.OrganizationAccessPolicy)
			require.Equal(t, httproute.AuthPolicyVerifiedIdentity, route.AuthPolicy)
			require.Equal(t, authz.PermissionLocalAgentWrite, route.Permission)
			handler = route.Handler
		}
	}
	require.NotNil(t, handler)
	check := func(req *http.Request, status int) {
		t.Helper()
		record := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(record)
		c.Request = req
		c.Params = gin.Params{{Key: "proposal_id", Value: "50576531-a9f9-4314-8925-5db2fdc5bb8d"}}
		handler(c)
		require.Equal(t, status, record.Code, record.Body.String())
		require.Equal(t, "no-store", record.Header().Get("Cache-Control"))
	}
	for _, header := range []string{"X-Expected-User-ID", "X-Expected-Organization-ID", "X-Expected-Member-ID"} {
		req := reviewDraftRequest(path, draftReadBody)
		req.Header.Add(header, req.Header.Get(header))
		check(req, 409)
		req.Header.Del(header)
		check(req, 409)
		req.Header.Set(header, "old")
		check(req, 409)
	}
	for _, tail := range []string{`"actor":"admin"`, `"scope":null`, `"values":{}`, `"mutation_id":""`, `"draft_version":"0"`, `"action":"read"`} {
		check(reviewDraftRequest(path, strings.TrimSuffix(draftReadBody, "}")+","+tail+"}"), 400)
	}
	const save = `{"action":"save","product_key":"product","base_version":"1","expected_revision":"1","expected_state":"pending","mutation_id":"801e6569-2913-4326-8bae-22b6e1ab6f6f","draft_version":"0",`
	for _, tail := range []string{`"values":{"title":null}}`, `"values":{"title":"\uD800"}}`, `"values":{"title":"","title":"other"}}`, `"values":{"title":""},"scope":""}`} {
		check(reviewDraftRequest(path, save+tail), 400)
	}
	check(reviewDraftRequest(path+"?extra", draftReadBody), 400)
	check(reviewDraftRequest(path, strings.Repeat(" ", (256<<10)+1)), 413)
	for _, header := range []string{"Content-Type", "Content-Encoding", "Idempotency-Key"} {
		req := reviewDraftRequest(path, draftReadBody)
		req.Header.Set(header, "unexpected")
		check(req, 400)
	}
}
